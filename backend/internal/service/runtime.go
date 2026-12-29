package service

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
	"litepanel/internal/utils"
)

// runtimeNames 支持的运行环境。
var runtimeNames = map[string]bool{"node": true, "python": true, "java": true, "go": true, "php": true}

// runtimeMainBin 各环境安装目录内主可执行相对路径。
var runtimeMainBin = map[string]string{
	"node":   "bin/node",
	"python": "bin/python3",
	"java":   "bin/java",
	"go":     "bin/go",
	"php":    "bin/php",
}

// runtimePackageManager 各环境默认包管理器(java 无)。
var runtimePackageManager = map[string]string{
	"node":   "npm",
	"python": "pip3",
	"go":     "go",
}

// RuntimeService 运行环境管理:版本查询、原生安装、默认版本、依赖命令执行。
type RuntimeService struct {
	DB     *gorm.DB
	Cfg    *config.Config
	Tasks  *TaskManager
	Client *http.Client
	// PHPFPM 由 Panel 装配注入,php.ini 写入后按需重启 fpm;测试可留空。
	PHPFPM *PHPFPMService

	createMu sync.Mutex // Create/Reinstall 防重:查存在+建记录+建任务原子化
}

func newRuntimeService(db *gorm.DB, cfg *config.Config, tm *TaskManager) *RuntimeService {
	return &RuntimeService{
		DB:     db,
		Cfg:    cfg,
		Tasks:  tm,
		Client: &http.Client{},
	}
}

// List 全部运行环境。
func (s *RuntimeService) List() ([]model.Runtime, error) {
	var items []model.Runtime
	if err := s.DB.Order("id ASC").Find(&items).Error; err != nil {
		return nil, Errf(500, "查询运行环境失败: %v", err)
	}
	return items, nil
}

// Get 查询运行环境,不存在返回 404。
func (s *RuntimeService) Get(id uint) (*model.Runtime, error) {
	var rt model.Runtime
	if err := s.DB.First(&rt, id).Error; err != nil {
		return nil, Errf(404, "运行环境不存在")
	}
	return &rt, nil
}

// DefaultReady 某 name 下标记默认且 ready 的运行环境(项目站点未显式选环境时的兜底);
// 不存在返回错误,调用方按无默认处理。
func (s *RuntimeService) DefaultReady(name string) (*model.Runtime, error) {
	var rt model.Runtime
	if err := s.DB.Where("name = ? AND status = ? AND is_default = ?", name, model.RuntimeStatusReady, true).First(&rt).Error; err != nil {
		return nil, Errf(404, "无默认运行环境: %s", name)
	}
	return &rt, nil
}

// RemoteVersions 可安装版本列表:flavor 为空/static → 远程分发列表(现行为);
// php + source → 源码编译版本表;其他环境 + source → 400「该环境不支持源码编译」。
func (s *RuntimeService) RemoteVersions(ctx context.Context, name, flavor string) ([]string, error) {
	switch flavor {
	case "", model.RuntimeFlavorStatic:
		return FetchRemoteVersions(ctx, s.Client, name)
	case model.RuntimeFlavorSource:
		if name != "php" {
			return nil, Errf(400, "该环境不支持源码编译")
		}
		return PHPSourceVersions(), nil
	default:
		return nil, Errf(400, "不支持的 flavor: %s(仅支持 static/source)", flavor)
	}
}

// Create 创建 installing 记录并启动异步安装任务(viewer 为发起人,写入任务快照)。
// flavor:空/"static" → 预编译分发安装(现行为);php+"source" → 源码编译安装
// (版本须在源码编译版本表内,且要求包管理器与 root/免密 sudo);其他环境+source → 400。
func (s *RuntimeService) Create(viewer *Viewer, name, version, flavor string) (*model.Runtime, *model.Task, error) {
	s.createMu.Lock()
	defer s.createMu.Unlock()
	if !runtimeNames[name] {
		return nil, nil, Errf(400, "不支持的运行环境: %s", name)
	}
	if version == "" {
		return nil, nil, Errf(400, "必须指定版本")
	}
	isSource := false
	switch flavor {
	case "", model.RuntimeFlavorStatic:
	case model.RuntimeFlavorSource:
		isSource = true
	default:
		return nil, nil, Errf(400, "不支持的 flavor: %s(仅支持 static/source)", flavor)
	}
	if isSource {
		if name != "php" {
			return nil, nil, Errf(400, "该环境不支持源码编译")
		}
		if !phpSourceVersionSupported(version) {
			return nil, nil, Errf(400, "不支持的源码编译版本: %s", version)
		}
		// 同步前置:包管理器 + 特权(任务创建前,不通过则 400)
		if key, _ := phpBuildPM(); key == phpPMKeyNone {
			return nil, nil, Errf(400, "未检测到受支持的包管理器(dnf/yum/apt),无法源码编译安装")
		}
		if !phpBuildPrivileged(context.Background()) {
			return nil, nil, Errf(400, "源码编译安装需要 root 权限或免密 sudo")
		}
	}
	var existing model.Runtime
	if err := s.DB.Where("name = ? AND version = ?", name, version).First(&existing).Error; err == nil {
		// 重复点击安装:同版本正在安装时返回已有任务,不重复入队
		if existing.Status == model.RuntimeStatusInstalling {
			if task, terr := s.Tasks.FindActiveTask(model.TaskTypeRuntimeInstall, "runtime", &existing.ID, ""); terr == nil && task != nil {
				return &existing, task, nil
			}
		}
		return nil, nil, Errf(400, "运行环境已存在: %s %s", name, version)
	}

	rt := &model.Runtime{
		Name:    name,
		Version: version,
		Status:  model.RuntimeStatusInstalling,
	}
	if isSource {
		rt.Flavor = model.RuntimeFlavorSource
	}
	if err := s.DB.Create(rt).Error; err != nil {
		return nil, nil, Errf(500, "创建运行环境失败: %v", err)
	}
	taskName := fmt.Sprintf("安装运行环境 %s %s", name, version)
	if isSource {
		taskName = fmt.Sprintf("编译安装 PHP %s", version)
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeRuntimeInstall, taskName, "runtime", &rt.ID)
	if err != nil {
		return nil, nil, err
	}
	installRuntime := *rt
	taskID := task.ID
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.dispatchInstallTask(ctx, log, taskID, &installRuntime)
	})
	return rt, task, nil
}

// dispatchInstallTask 按 name/flavor/版本选择安装分支:php source 走源码编译;
// php 7.4(仅 static)走 legacy 安装分支(Ubuntu focal deb 提取);其余 php 版本
// 下载 cli + fpm 双包;其余环境单包通用流程。Create 与 Reinstall 共用。
func (s *RuntimeService) dispatchInstallTask(ctx context.Context, log *TaskLogger, taskID uint, rt *model.Runtime) error {
	if rt.Name == "php" {
		if rt.Flavor == model.RuntimeFlavorSource {
			return s.installPHPSource(ctx, log, taskID, rt)
		}
		if rt.Version == phpLegacyVersion {
			return s.installPHPLegacy(ctx, log, taskID, rt)
		}
		return s.installPHP(ctx, log, taskID, rt)
	}
	return s.install(ctx, log, rt)
}

// RecoverInterruptedInstalls 面板启动对账(须在 TaskManager.RecoverInterrupted 之后调):
// 遗留任务已统一判失败,此时仍处于 installing/uninstalling 的运行环境必然没有活任务
// (面板重启打断了安装/卸载),统一改判 error,解除状态卡死(此前不可卸载也不可重装),
// 交由「重新安装/卸载」接手。
func (s *RuntimeService) RecoverInterruptedInstalls() {
	err := s.DB.Model(&model.Runtime{}).
		Where("status IN ?", []string{model.RuntimeStatusInstalling, model.RuntimeStatusUninstalling}).
		Updates(map[string]interface{}{
			"status":  model.RuntimeStatusError,
			"message": "面板重启导致任务中断,请重新安装",
		}).Error
	if err != nil {
		log.Printf("[litepanel] 运行环境中断对账失败: %v", err)
	}
}

// Reinstall 一键重装:error 状态的安装失败记录按原 name/version/flavor 重跑安装任务。
// source flavor 复用 Create 的同步前置检查(包管理器 + 特权),不满足直接 400。
func (s *RuntimeService) Reinstall(viewer *Viewer, id uint) (*model.Runtime, *model.Task, error) {
	s.createMu.Lock()
	defer s.createMu.Unlock()
	rt, err := s.Get(id)
	if err != nil {
		return nil, nil, err
	}
	// 重复点击重装:已有进行中的安装任务时返回已有任务
	if task, terr := s.Tasks.FindActiveTask(model.TaskTypeRuntimeInstall, "runtime", &rt.ID, ""); terr == nil && task != nil {
		return rt, task, nil
	}
	if rt.Status != model.RuntimeStatusError {
		return nil, nil, Errf(400, "仅安装失败的运行环境可重新安装(当前状态: %s)", rt.Status)
	}
	if rt.Name == "php" && rt.Flavor == model.RuntimeFlavorSource {
		if key, _ := phpBuildPM(); key == phpPMKeyNone {
			return nil, nil, Errf(400, "未检测到受支持的包管理器(dnf/yum/apt),无法源码编译安装")
		}
		if !phpBuildPrivileged(context.Background()) {
			return nil, nil, Errf(400, "源码编译安装需要 root 权限或免密 sudo")
		}
	}
	if err := s.DB.Model(rt).Updates(map[string]interface{}{"status": model.RuntimeStatusInstalling, "message": ""}).Error; err != nil {
		return nil, nil, Errf(500, "重置运行环境状态失败: %v", err)
	}
	rt.Status = model.RuntimeStatusInstalling
	rt.Message = ""
	taskName := fmt.Sprintf("重新安装运行环境 %s %s", rt.Name, rt.Version)
	if rt.Flavor == model.RuntimeFlavorSource {
		taskName = fmt.Sprintf("重新编译安装 PHP %s", rt.Version)
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeRuntimeInstall, taskName, "runtime", &rt.ID)
	if err != nil {
		return nil, nil, err
	}
	installRuntime := *rt
	taskID := task.ID
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.dispatchInstallTask(ctx, log, taskID, &installRuntime)
	})
	return rt, task, nil
}

// resolveDownloadURL 解析安装包下载地址(python 走 release 资产)。
func (s *RuntimeService) resolveDownloadURL(ctx context.Context, name, version, arch string) (string, error) {
	if name == "python" {
		return PythonAssetURL(ctx, s.Client, version, arch)
	}
	return DownloadURL(name, version, arch)
}

// install 下载 → 解压(去顶层目录)→ 落位 → 首个版本设默认。
func (s *RuntimeService) install(ctx context.Context, log *TaskLogger, rt *model.Runtime) error {
	fail := func(err error) error {
		latest, gerr := s.Get(rt.ID)
		if gerr == nil {
			latest.Status = model.RuntimeStatusError
			latest.Message = err.Error()
			s.DB.Save(latest)
		}
		return err
	}

	arch := runtime.GOARCH
	url, err := s.resolveDownloadURL(ctx, rt.Name, rt.Version, arch)
	if err != nil {
		return fail(fmt.Errorf("解析下载地址失败: %w", err))
	}
	log.Logf("开始下载 %s", url)

	tmpFile, err := os.CreateTemp("", "litepanel-dl-*.tmp")
	if err != nil {
		return fail(fmt.Errorf("创建临时文件失败: %w", err))
	}
	tmpPath := tmpFile.Name()
	tmpFile.Close()
	defer os.Remove(tmpPath)

	var lastLoggedMB int64
	err = utils.Download(ctx, s.Client, url, tmpPath, func(total int64) {
		mb := total / (5 * 1024 * 1024) // 每 5MB 输出一次
		if mb > lastLoggedMB {
			lastLoggedMB = mb
			log.Logf("已下载 %d MB", mb*5)
		}
	})
	if err != nil {
		return fail(err)
	}
	info, _ := os.Stat(tmpPath)
	log.Logf("下载完成,共 %d MB,开始解压 ...", info.Size()/(1024*1024))

	dest := s.installPath(rt.Name, rt.Version)
	tmpDir := dest + ".downloading"
	_ = os.RemoveAll(tmpDir)
	defer os.RemoveAll(tmpDir)

	f, err := os.Open(tmpPath)
	if err != nil {
		return fail(fmt.Errorf("打开安装包失败: %w", err))
	}
	err = utils.ExtractTarGzStrip1(f, tmpDir)
	f.Close()
	if err != nil {
		return fail(err)
	}

	_ = os.RemoveAll(dest)
	if err := os.Rename(tmpDir, dest); err != nil {
		return fail(fmt.Errorf("移动安装目录失败: %w", err))
	}

	binPath := filepath.Join(dest, runtimeMainBin[rt.Name])
	if _, err := os.Stat(binPath); err != nil {
		return fail(fmt.Errorf("安装包缺少可执行文件: %s", binPath))
	}

	rt.InstallPath = dest
	rt.BinPath = binPath
	var count int64
	s.DB.Model(&model.Runtime{}).Where("name = ?", rt.Name).Count(&count)
	if count <= 1 {
		rt.IsDefault = true
		if err := s.ensureDefaultSymlink(rt.Name, binPath); err != nil {
			return fail(err)
		}
		// 同步配置到 /usr/local/bin(shell PATH;冲突 → 任务失败)
		if err := s.installCommandLineCommand(rt); err != nil {
			return fail(err)
		}
	}
	rt.Status = model.RuntimeStatusReady
	rt.Message = ""
	if err := s.DB.Save(rt).Error; err != nil {
		return fail(err)
	}
	log.Logf("安装完成: %s", binPath)
	return nil
}

// installPHP php 专用安装:static-php.dev 的 cli 与 fpm 双包下载(包内均为单个可执行文件),
// 各解出对应成员落位 dest/bin,exec -v 校验;IsDefault/状态流转/失败回写与通用 install 一致。
func (s *RuntimeService) installPHP(ctx context.Context, log *TaskLogger, taskID uint, rt *model.Runtime) error {
	fail := func(err error) error {
		latest, gerr := s.Get(rt.ID)
		if gerr == nil {
			latest.Status = model.RuntimeStatusError
			latest.Message = err.Error()
			s.DB.Save(latest)
		}
		return err
	}

	arch := runtime.GOARCH
	dest := s.installPath(rt.Name, rt.Version)
	destBin := filepath.Join(dest, "bin")
	tmpDir := dest + ".downloading"
	_ = os.RemoveAll(tmpDir)
	defer os.RemoveAll(tmpDir)
	if err := os.MkdirAll(filepath.Join(tmpDir, "bin"), 0o755); err != nil {
		return fail(fmt.Errorf("创建临时目录失败: %w", err))
	}

	for _, pkg := range []struct{ kind, member string }{{"cli", "php"}, {"fpm", "php-fpm"}} {
		url := PHPDownloadURL(rt.Version, arch, pkg.kind)
		log.Logf("开始下载 %s", url)
		tmpFile, err := os.CreateTemp("", "litepanel-php-*.tar.gz")
		if err != nil {
			return fail(fmt.Errorf("创建临时文件失败: %w", err))
		}
		tmpPath := tmpFile.Name()
		tmpFile.Close()
		var lastLoggedMB int64
		err = utils.Download(ctx, s.Client, url, tmpPath, func(total int64) {
			mb := total / (5 * 1024 * 1024) // 每 5MB 输出一次
			if mb > lastLoggedMB {
				lastLoggedMB = mb
				log.Logf("已下载 %d MB", mb*5)
			}
		})
		if err == nil {
			log.Logf("%s 包下载完成,开始解压 ...", pkg.kind)
			err = extractTarMember(tmpPath, pkg.member, filepath.Join(tmpDir, "bin", pkg.member))
		}
		os.Remove(tmpPath)
		if err != nil {
			return fail(err)
		}
	}

	for _, name := range []string{"php", "php-fpm"} {
		if err := os.Chmod(filepath.Join(tmpDir, "bin", name), 0o755); err != nil {
			return fail(fmt.Errorf("设置可执行权限失败: %w", err))
		}
	}

	_ = os.RemoveAll(dest)
	if err := os.Rename(tmpDir, dest); err != nil {
		return fail(fmt.Errorf("移动安装目录失败: %w", err))
	}

	binPath := filepath.Join(destBin, "php")
	if err := s.Tasks.Exec(ctx, taskID, log, "", nil, binPath, "-v"); err != nil {
		return fail(fmt.Errorf("php 校验失败: %w", err))
	}
	if err := s.Tasks.Exec(ctx, taskID, log, "", nil, filepath.Join(destBin, "php-fpm"), "-v"); err != nil {
		return fail(fmt.Errorf("php-fpm 校验失败: %w", err))
	}

	rt.InstallPath = dest
	rt.BinPath = binPath
	var count int64
	s.DB.Model(&model.Runtime{}).Where("name = ?", rt.Name).Count(&count)
	if count <= 1 {
		rt.IsDefault = true
		if err := s.ensureDefaultSymlink(rt.Name, binPath); err != nil {
			return fail(err)
		}
		// 同步配置到 /usr/local/bin(shell PATH;冲突 → 任务失败)
		if err := s.installCommandLineCommand(rt); err != nil {
			return fail(err)
		}
	}
	rt.Status = model.RuntimeStatusReady
	rt.Message = ""
	if err := s.DB.Save(rt).Error; err != nil {
		return fail(err)
	}
	log.Logf("安装完成: %s", binPath)
	return nil
}

func (s *RuntimeService) installPath(name, version string) string {
	return filepath.Join(s.Cfg.DataDir, "runtimes", name, version)
}

func (s *RuntimeService) binLink(name string) string {
	return filepath.Join(s.Cfg.DataDir, "bin", name)
}

func (s *RuntimeService) ensureDefaultSymlink(name, binPath string) error {
	if err := os.MkdirAll(filepath.Dir(s.binLink(name)), 0o755); err != nil {
		return fmt.Errorf("创建 bin 目录失败: %w", err)
	}
	link := s.binLink(name)
	_ = os.Remove(link)
	return os.Symlink(binPath, link)
}

// SetDefault 设置默认版本:更新 dataDir/bin/<name> symlink,并在 /usr/local/bin/<name>
// 同步提供命令(冲突 → 400,不改动任何既有状态)。
func (s *RuntimeService) SetDefault(id uint) (*model.Runtime, error) {
	rt, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if rt.Status != model.RuntimeStatusReady {
		return nil, Errf(400, "仅 ready 状态的运行环境可设为默认(当前: %s)", rt.Status)
	}
	// 先做 /usr/local/bin 冲突检查与写入,失败时不动库内默认标记与现有软链
	if err := s.installCommandLineCommand(rt); err != nil {
		return nil, err
	}
	s.DB.Model(&model.Runtime{}).Where("name = ?", rt.Name).Update("is_default", false)
	rt.IsDefault = true
	if err := s.ensureDefaultSymlink(rt.Name, rt.BinPath); err != nil {
		return nil, Errf(500, "更新默认版本失败: %v", err)
	}
	if err := s.DB.Save(rt).Error; err != nil {
		return nil, Errf(500, "保存运行环境失败: %v", err)
	}
	return rt, nil
}

// Unlink 取消配置到命令行:删除 dataDir/bin/<name> 软链与 /usr/local/bin/<name>
// 命令(不存在视为成功),并把该 name 全部版本 is_default 置 false,返回更新后的 runtime。
func (s *RuntimeService) Unlink(id uint) (*model.Runtime, error) {
	rt, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if err := s.removeCommandLineCommand(rt.Name); err != nil {
		return nil, err
	}
	if err := os.Remove(s.binLink(rt.Name)); err != nil && !os.IsNotExist(err) {
		return nil, Errf(500, "删除默认命令失败: %v", err)
	}
	if err := s.DB.Model(&model.Runtime{}).Where("name = ?", rt.Name).Update("is_default", false).Error; err != nil {
		return nil, Errf(500, "清除默认标记失败: %v", err)
	}
	return s.Get(id)
}

// hasOtherReadyPHPSource minor 是否还有 excludeID 之外的 ready php 运行环境来源
// (卸载保护:同 minor 另有来源时,站点解析规则会自然落到其余版本)。
func (s *RuntimeService) hasOtherReadyPHPSource(minor string, excludeID uint) bool {
	var rts []model.Runtime
	if err := s.DB.Where("name = ? AND status = ?", "php", model.RuntimeStatusReady).Find(&rts).Error; err != nil {
		return false
	}
	for i := range rts {
		if rts[i].ID != excludeID && MajorMinor(rts[i].Version) == minor {
			return true
		}
	}
	return false
}

// Uninstall 异步卸载:删除安装目录与记录;被应用引用时 400 拒绝。
// php 额外保护(v0.16 多实例):被卸载版本的 minor 仍是任何站点(不限 enabled)
// phpVersion 引用的唯一 ready 来源 → 400;无站点引用则放行,并停掉对应实例(若在运行)。
// 放行卸载(同 minor 另有来源且仍有站点引用)时,任务成功后用剩余来源拉回实例,避免站点 502。
func (s *RuntimeService) Uninstall(viewer *Viewer, id uint) (*model.Task, error) {
	rt, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	var count int64
	s.DB.Model(&model.App{}).Where("runtime_id = ?", id).Count(&count)
	if count > 0 {
		return nil, Errf(400, "该运行环境正被 %d 个应用引用,无法卸载", count)
	}
	keepServingMinor := ""
	if rt.Name == "php" {
		minor := MajorMinor(rt.Version)
		var refs int64
		s.DB.Model(&model.Site{}).Where("type = ? AND php_version = ?", model.SiteTypePHP, minor).Count(&refs)
		if refs > 0 && !s.hasOtherReadyPHPSource(minor, rt.ID) {
			return nil, Errf(400, "仍有站点使用 PHP %s,请先切换这些站点的版本", minor)
		}
		if refs > 0 {
			keepServingMinor = minor
		}
		if s.PHPFPM != nil {
			if err := s.PHPFPM.Stop(minor); err != nil {
				return nil, Errf(500, "停止 php-fpm(%s) 失败: %v", minor, err)
			}
		}
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeRuntimeUninstall, fmt.Sprintf("卸载运行环境 %s %s", rt.Name, rt.Version), "runtime", &rt.ID)
	if err != nil {
		return nil, err
	}
	rt.Status = model.RuntimeStatusUninstalling
	s.DB.Save(rt)
	target := *rt
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		if target.InstallPath != "" {
			log.Logf("删除安装目录 %s ...", target.InstallPath)
			if err := os.RemoveAll(target.InstallPath); err != nil {
				return fmt.Errorf("删除安装目录失败: %w", err)
			}
		}
		if target.IsDefault {
			// 默认版本切到同 name 的其他 ready 版本,否则删除两处命令入口
			var next model.Runtime
			err := s.DB.Where("name = ? AND status = ? AND id != ?", target.Name, model.RuntimeStatusReady, target.ID).First(&next).Error
			if err == nil {
				var serr error
				if serr = s.installCommandLineCommand(&next); serr == nil {
					serr = s.ensureDefaultSymlink(next.Name, next.BinPath)
				}
				if serr != nil {
					log.Logf("切换默认版本到 %s %s 失败: %v", next.Name, next.Version, serr)
				} else {
					next.IsDefault = true
					s.DB.Save(&next)
					log.Logf("默认版本切换为 %s %s", next.Name, next.Version)
				}
			} else {
				_ = os.Remove(s.binLink(target.Name))
				if rerr := s.removeCommandLineCommand(target.Name); rerr != nil {
					log.Logf("移除 %s 失败: %v", s.usrLocalBinPath(target.Name), rerr)
				}
			}
		}
		if err := s.DB.Delete(&model.Runtime{}, target.ID).Error; err != nil {
			return fmt.Errorf("删除运行环境记录失败: %w", err)
		}
		if keepServingMinor != "" && s.PHPFPM != nil {
			// 同 minor 仍有站点引用:解析规则会落到剩余来源,拉回实例(失败不判任务失败,避免记录已删却报错)
			if err := s.PHPFPM.EnsureRunning(keepServingMinor); err != nil {
				log.Logf("卸载完成,但拉起 php-fpm(%s) 失败: %v", keepServingMinor, err)
			}
		}
		log.Logf("运行环境 %s %s 已卸载", target.Name, target.Version)
		return nil
	})
	return task, nil
}

// Dependencies 在 workdir 执行依赖命令(args 或 command 模式,恰好其一)。
// v0.11 useVenv=true 时要求 <workdir>/.venv/bin 目录已存在,任务 PATH 前置该目录(优先于 runtime bin)。
func (s *RuntimeService) Dependencies(viewer *Viewer, id uint, workdir string, args []string, command string, useVenv bool) (*model.Task, error) {
	rt, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if rt.Status != model.RuntimeStatusReady {
		return nil, Errf(400, "运行环境未就绪(当前: %s)", rt.Status)
	}
	if workdir == "" {
		return nil, Errf(400, "必须指定工作目录")
	}
	if info, err := os.Stat(workdir); err != nil || !info.IsDir() {
		return nil, Errf(400, "工作目录不存在: %s", workdir)
	}
	venvBin := ""
	if useVenv {
		vb := filepath.Join(workdir, ".venv", "bin")
		if info, err := os.Stat(vb); err != nil || !info.IsDir() {
			return nil, Errf(400, "虚拟环境不存在,请先在工作目录创建 .venv")
		}
		venvBin = vb
	}
	hasArgs := len(args) > 0
	hasCommand := command != ""
	if hasArgs == hasCommand {
		return nil, Errf(400, "args 与 command 必须恰好提供其一")
	}
	var taskName string
	if hasArgs {
		pm, ok := runtimePackageManager[rt.Name]
		if !ok {
			// java/php 无默认包管理器,按环境名输出提示
			label := map[string]string{"java": "Java", "php": "PHP"}[rt.Name]
			return nil, Errf(400, "%s 无默认包管理器,请使用 command 模式", label)
		}
		taskName = fmt.Sprintf("%s %s", pm, joinArgs(args))
	} else {
		taskName = command
		if len(taskName) > 60 {
			taskName = taskName[:60] + "..."
		}
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeDependency, fmt.Sprintf("依赖命令 [%s %s] %s", rt.Name, rt.Version, taskName), "runtime", &rt.ID)
	if err != nil {
		return nil, err
	}
	taskID := task.ID
	// PATH 前置顺序:venv bin(useVenv 时,优先)→ runtime bin → $PATH
	prefix := ""
	if venvBin != "" {
		prefix += venvBin + string(os.PathListSeparator)
	}
	prefix += filepath.Dir(rt.BinPath) + string(os.PathListSeparator)
	env := append(os.Environ(), "PATH="+prefix+os.Getenv("PATH"))
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		log.Logf("工作目录: %s", workdir)
		if hasCommand {
			return s.Tasks.ExecAs(ctx, taskID, log, workdir, env, viewerID(viewer), "/bin/bash", "-lc", command)
		}
		// exec.Command 的 LookPath 按面板进程 PATH 解析,cmd.Env 不参与:
		// 裸 pm 会命中系统 pip3/npm 而非所选运行环境,优先用运行环境 bin 下的绝对路径
		pm := runtimePackageManager[rt.Name]
		full := filepath.Join(filepath.Dir(rt.BinPath), pm)
		if info, statErr := os.Stat(full); statErr == nil && !info.IsDir() {
			pm = full
		}
		return s.Tasks.ExecAs(ctx, taskID, log, workdir, env, viewerID(viewer), pm, args...)
	})
	return task, nil
}

func joinArgs(args []string) string {
	out := ""
	for i, a := range args {
		if i > 0 {
			out += " "
		}
		out += a
	}
	return out
}
