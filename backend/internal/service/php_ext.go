// PHP 扩展在线安装/卸载(phpize 机制,宝塔式;仅 flavor=source 的 PHP 运行环境)。
// 注册表见 php_ext_data.go;pecl/config/copy 三种安装方式,卸载按 ini + so 文件清理。
package service

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"litepanel/internal/model"
	"litepanel/internal/utils"
)

// ---------- 可注入包级变量(测试替换;生产实现见下) ----------

// phpPeclTarballURL pecl 源码包下载地址。
var phpPeclTarballURL = func(pkg, ver string) string {
	return "https://pecl.php.net/get/" + pkg + "-" + ver + ".tgz"
}

// phpPeclLatestURL pecl 包最新稳定版查询地址(text/plain 版本号)。
var phpPeclLatestURL = func(pkg string) string {
	return "https://pecl.php.net/rest/r/" + pkg + "/latest.txt"
}

// phpIoncubeTarballURL ionCube Loader 下载地址(amd64 → x86-64,arm64 → aarch64)。
var phpIoncubeTarballURL = func(arch string) string {
	if arch == "arm64" {
		return "https://downloads.ioncube.com/loader_downloads/ioncube_loaders_lin_aarch64.tar.gz"
	}
	return "https://downloads.ioncube.com/loader_downloads/ioncube_loaders_lin_x86-64.tar.gz"
}

// phpExtInstallSysDeps 系统依赖安装(幂等;生产实现走包管理器,测试注入 no-op)。
var phpExtInstallSysDeps = func(s *RuntimeService, ctx context.Context, taskID uint, log *TaskLogger, deps phpExtSysDeps) error {
	key, bin := phpBuildPM()
	if key == phpPMKeyNone {
		return fmt.Errorf("未检测到受支持的包管理器(dnf/yum/apt)")
	}
	var pkgs []string
	switch key {
	case phpPMKeyApt:
		pkgs = deps.Apt
	case phpPMKeyDnf:
		pkgs = deps.Dnf
	}
	if len(pkgs) == 0 {
		return nil
	}
	// 全局包管理器队列:与系统软件/Nginx/Docker 等安装串行,排队不失败
	release, err := s.Tasks.AcquirePkg(ctx, taskID, log)
	if err != nil {
		return err
	}
	defer release()
	if key == phpPMKeyApt {
		if err := s.phpBuildPMExec(ctx, taskID, log, bin, "update"); err != nil {
			return fmt.Errorf("%s update 失败: %w", bin, err)
		}
	}
	return s.phpBuildPMExec(ctx, taskID, log, bin, append([]string{"install", "-y"}, pkgs...)...)
}

// phpExtTaskEnv 任务内命令环境:PATH 前置 <InstallPath>/bin(使 make 内 $(shell php-config)
// 与 phpize 解析到该运行环境的假身/真身)。包级变量,测试可注入。
var phpExtTaskEnv = func(rt *model.Runtime) []string {
	return append(os.Environ(), "PATH="+filepath.Dir(rt.BinPath)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// ---------- 通用小工具 ----------

// phpExtPkgNameRe 自定义 pecl 包名:^ [a-z][a-z0-9_]*$,≤64。
var phpExtPkgNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// phpMainVersion 取 PHP 主.次版本前缀,如 "8.4.26" → "8.4"。
func phpMainVersion(version string) string {
	parts := strings.Split(version, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return version
}

// phpPeclLatestVersion 查询 pecl 包最新稳定版;非 200/空 → 400「pecl 上不存在该包」。
func phpPeclLatestVersion(client *http.Client, pkg string) (string, error) {
	body, err := httpGetAll(context.Background(), client, phpPeclLatestURL(pkg))
	if err != nil {
		return "", Errf(400, "pecl 上不存在该包: %s(%v)", pkg, err)
	}
	ver := strings.TrimSpace(string(body))
	if ver == "" || len(ver) > 64 {
		return "", Errf(400, "pecl 上不存在该包: %s", pkg)
	}
	return ver, nil
}

// phpExtCheckEnv 扩展任务同步前置(同源码编译):包管理器 + 特权。
func phpExtCheckEnv(ctx context.Context) error {
	if key, _ := phpBuildPM(); key == phpPMKeyNone {
		return Errf(400, "未检测到受支持的包管理器(dnf/yum/apt)")
	}
	if !phpBuildPrivileged(ctx) {
		return Errf(400, "需要 root 权限或免密 sudo")
	}
	return nil
}

// phpExtTaskBusy 该 runtime 是否存在进行中的扩展任务(pending/running)。
func (s *RuntimeService) phpExtTaskBusy(rtID uint) bool {
	var count int64
	s.DB.Model(&model.Task{}).
		Where("type IN ? AND target_id = ? AND status IN ?",
			[]string{model.TaskTypePhpExtInstall, model.TaskTypePhpExtUninstall}, rtID,
			activeTaskStatuses).
		Count(&count)
	return count > 0
}

// phpExtActiveTask 查同名进行中扩展任务(重复点击防重:返回已有任务)。
func (s *RuntimeService) phpExtActiveTask(rtID uint, taskType, taskName string) *model.Task {
	var t model.Task
	err := s.DB.Where("type = ? AND target_id = ? AND name = ? AND status IN ?",
		taskType, rtID, taskName, activeTaskStatuses).Order("id DESC").First(&t).Error
	if err != nil {
		return nil
	}
	return &t
}

// phpExtModuleLoaded php -m 模块名(小写)集合中是否包含 name(模块名含 name 子串,
// 不区分大小写;如 ionCube 装载后模块名为 "the ionCube Loader")。
func phpExtModuleLoaded(set map[string]bool, name string) bool {
	if set == nil {
		return false
	}
	needle := strings.ToLower(name)
	for module := range set {
		if strings.Contains(module, needle) {
			return true
		}
	}
	return false
}

// phpExtInstalledSet php -m 已加载模块名集合(小写);执行失败返回错误。
func (s *RuntimeService) phpExtInstalledSet(ctx context.Context, rt *model.Runtime) (map[string]bool, error) {
	raw, err := s.runPHPCapture(ctx, rt, "php -m", "-m")
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool)
	for _, m := range filterPHPModules(raw) {
		set[strings.ToLower(m)] = true
	}
	return set, nil
}

// runPHPBinCapture 执行 <InstallPath>/bin/<name> 子命令(10s 超时,PATH 前置 bin 目录),
// 返回 trim 后的 stdout。
func (s *RuntimeService) runPHPBinCapture(ctx context.Context, rt *model.Runtime, name, label string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(rt.InstallPath, "bin", name), args...)
	cmd.Env = phpExtTaskEnv(rt)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		return "", Errf(500, "%s 失败: %v %s", label, err, detail)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// phpExtensionDir php-config --extension-dir(runPHPCapture 风格,10s 超时)。
func (s *RuntimeService) phpExtensionDir(ctx context.Context, rt *model.Runtime) (string, error) {
	return s.runPHPBinCapture(ctx, rt, "php-config", "php-config --extension-dir", "--extension-dir")
}

// ---------- 安装(注册表 / 自定义 pecl) ----------

// InstallPHPExtension 安装注册表扩展(POST /runtimes/:id/php/extensions)。
// 同步校验:PHPRuntime(404/400)→ flavor=source → 注册表存在 → 未已安装 → 无进行中扩展任务 → 环境。
// 扩展版本不在表内等任务体错误 → 任务失败(不阻塞 200 返回 taskId)。
func (s *RuntimeService) InstallPHPExtension(viewer *Viewer, id uint, name string) (*model.Runtime, *model.Task, error) {
	rt, err := s.PHPRuntime(id)
	if err != nil {
		return nil, nil, err
	}
	if rt.Flavor != model.RuntimeFlavorSource {
		return nil, nil, Errf(400, "静态编译 PHP 不支持在线安装扩展")
	}
	def := phpExtDefByName(name)
	if def == nil {
		return nil, nil, Errf(400, "不支持的扩展: %s", name)
	}
	if set, err := s.phpExtInstalledSet(context.Background(), rt); err == nil && phpExtModuleLoaded(set, name) {
		return nil, nil, Errf(400, "扩展已安装: %s", name)
	}
	if s.phpExtTaskBusy(rt.ID) {
		if existing := s.phpExtActiveTask(rt.ID, model.TaskTypePhpExtInstall, fmt.Sprintf("安装扩展 %s PHP %s", name, rt.Version)); existing != nil {
			return rt, existing, nil // 重复点击:返回已有任务,不重复入队
		}
		return nil, nil, Errf(400, "有扩展任务进行中")
	}
	if err := phpExtCheckEnv(context.Background()); err != nil {
		return nil, nil, err
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypePhpExtInstall, fmt.Sprintf("安装扩展 %s PHP %s", name, rt.Version), "runtime", &rt.ID)
	if err != nil {
		return nil, nil, err
	}
	target := *rt
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.runPHPExtInstall(ctx, log, task.ID, &target, def)
	})
	return rt, task, nil
}

// InstallPHPExtensionPecl 安装自定义 pecl 包(POST /runtimes/:id/php/extensions/pecl)。
// package 须匹配 ^[a-z][a-z0-9_]*$(≤64);version 为空时取 pecl 最新稳定版。
func (s *RuntimeService) InstallPHPExtensionPecl(viewer *Viewer, id uint, pkg, version string) (*model.Runtime, *model.Task, error) {
	rt, err := s.PHPRuntime(id)
	if err != nil {
		return nil, nil, err
	}
	if rt.Flavor != model.RuntimeFlavorSource {
		return nil, nil, Errf(400, "静态编译 PHP 不支持在线安装扩展")
	}
	if len(pkg) > 64 || !phpExtPkgNameRe.MatchString(pkg) {
		return nil, nil, Errf(400, "非法的 pecl 包名: %s(须匹配 ^[a-z][a-z0-9_]*$,≤64 字符)", pkg)
	}
	if version == "" {
		if version, err = phpPeclLatestVersion(s.Client, pkg); err != nil {
			return nil, nil, err
		}
	}
	if set, err := s.phpExtInstalledSet(context.Background(), rt); err == nil && phpExtModuleLoaded(set, pkg) {
		return nil, nil, Errf(400, "扩展已安装: %s", pkg)
	}
	if s.phpExtTaskBusy(rt.ID) {
		if existing := s.phpExtActiveTask(rt.ID, model.TaskTypePhpExtInstall, fmt.Sprintf("安装扩展 %s PHP %s", pkg, rt.Version)); existing != nil {
			return rt, existing, nil // 重复点击:返回已有任务,不重复入队
		}
		return nil, nil, Errf(400, "有扩展任务进行中")
	}
	if err := phpExtCheckEnv(context.Background()); err != nil {
		return nil, nil, err
	}
	// 动态条目(不进注册表):主版本键 → 指定版本,其余同 pecl 流程
	def := &phpExtDef{
		Name:        pkg,
		Type:        "自定义(pecl)",
		Kind:        phpExtKindPecl,
		PeclPkg:     pkg,
		ExtVersions: map[string]string{phpMainVersion(rt.Version): version},
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypePhpExtInstall, fmt.Sprintf("安装扩展 %s PHP %s", pkg, rt.Version), "runtime", &rt.ID)
	if err != nil {
		return nil, nil, err
	}
	target := *rt
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.runPHPExtInstall(ctx, log, task.ID, &target, def)
	})
	return rt, task, nil
}

// runPHPExtInstall 安装任务体:系统依赖(幂等)→ 按 Kind 分支。
func (s *RuntimeService) runPHPExtInstall(ctx context.Context, log *TaskLogger, taskID uint, rt *model.Runtime, def *phpExtDef) error {
	if len(def.SysDeps.Apt) > 0 || len(def.SysDeps.Dnf) > 0 {
		log.Logf("安装系统依赖 ...")
		if err := phpExtInstallSysDeps(s, ctx, taskID, log, def.SysDeps); err != nil {
			return fmt.Errorf("安装系统依赖失败: %w", err)
		}
	}
	switch def.Kind {
	case phpExtKindPecl:
		return s.runPHPExtInstallPecl(ctx, log, taskID, rt, def)
	case phpExtKindConfig:
		return s.runPHPExtInstallConfig(ctx, log, taskID, rt, def)
	case phpExtKindCopy:
		return s.runPHPExtInstallCopy(ctx, log, taskID, rt, def)
	}
	return fmt.Errorf("未知的扩展安装方式: %s", def.Kind)
}

// runPHPExtInstallPecl pecl 分支:下载 tgz → 解压 → phpize → configure → make →
// make install → 写 ini → php -m 校验 → 按需重启 fpm。
func (s *RuntimeService) runPHPExtInstallPecl(ctx context.Context, log *TaskLogger, taskID uint, rt *model.Runtime, def *phpExtDef) error {
	major := phpMainVersion(rt.Version)
	ver, ok := def.ExtVersions[major]
	if !ok || ver == "" {
		return Errf(400, "不支持的 PHP 版本: %s", rt.Version)
	}
	pkg := def.peclPkg()

	// 下载 + 解压(开始时清理残留)
	extDir := filepath.Join(s.Cfg.DataDir, "source", "php", "ext", pkg+"-"+ver)
	_ = os.RemoveAll(extDir)
	if err := os.MkdirAll(filepath.Dir(extDir), 0o755); err != nil {
		return fmt.Errorf("创建扩展源码目录失败: %w", err)
	}
	url := phpPeclTarballURL(pkg, ver)
	log.Logf("开始下载 %s", url)
	tmpFile, err := os.CreateTemp("", "litepanel-pecl-*.tgz")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	err = utils.Download(ctx, s.Client, url, tmpPath, nil)
	if err == nil {
		log.Logf("下载完成,解压到 %s ...", extDir)
		var f *os.File
		f, err = os.Open(tmpPath)
		if err == nil {
			err = utils.ExtractTarGzStrip1(f, extDir)
			f.Close()
		}
	}
	_ = os.Remove(tmpPath)
	if err != nil {
		return fmt.Errorf("获取 pecl 包 %s-%s 失败: %w", pkg, ver, err)
	}

	// phpize → configure → make → make install(env PATH 前置 <InstallPath>/bin)
	env := phpExtTaskEnv(rt)
	log.Logf("执行 phpize ...")
	if err := s.Tasks.Exec(ctx, taskID, log, extDir, env, filepath.Join(rt.InstallPath, "bin", "phpize")); err != nil {
		return fmt.Errorf("phpize 失败: %w", err)
	}
	log.Logf("执行 configure ...")
	if err := s.Tasks.Exec(ctx, taskID, log, extDir, env, "./configure", "--with-php-config="+filepath.Join(rt.InstallPath, "bin", "php-config")); err != nil {
		return fmt.Errorf("configure 失败: %w", err)
	}
	jobs := phpBuildJobs()
	log.Logf("执行 make -j%d ...", jobs)
	if err := s.Tasks.Exec(ctx, taskID, log, extDir, env, "make", "-j"+strconv.Itoa(jobs)); err != nil {
		return fmt.Errorf("make 失败: %w", err)
	}
	log.Logf("执行 make install ...")
	if err := s.Tasks.Exec(ctx, taskID, log, extDir, env, "make", "install"); err != nil {
		return fmt.Errorf("make install 失败: %w", err)
	}

	if err := s.phpExtUpsertIni(rt, def, log); err != nil {
		return err
	}
	return s.phpExtVerifyAndRestart(ctx, rt, def)
}

// runPHPExtInstallConfig config 分支:校验扩展目录存在 <so>.so(php-config --extension-dir)→ 写 ini → 重启。
func (s *RuntimeService) runPHPExtInstallConfig(ctx context.Context, log *TaskLogger, taskID uint, rt *model.Runtime, def *phpExtDef) error {
	extDir, err := s.phpExtensionDir(ctx, rt)
	if err != nil {
		return err
	}
	soPath := filepath.Join(extDir, def.soName()+".so")
	if _, err := os.Stat(soPath); err != nil {
		return fmt.Errorf("扩展目录 %s 中未找到 %s.so(该 PHP 未内置此扩展)", extDir, def.soName())
	}
	log.Logf("扩展目录校验通过: %s", soPath)
	if err := s.phpExtUpsertIni(rt, def, log); err != nil {
		return err
	}
	if _, err := s.restartFPMForRuntime(rt); err != nil {
		return err
	}
	log.Logf("扩展 %s 已启用", def.Name)
	return nil
}

// runPHPExtInstallCopy copy 分支(ionCube):下载官方 loader 包 → 解包取
// ioncube/ioncube_loader_lin_<主.次>.so 拷为扩展目录 ioncube.so → 写 ini → 重启。
func (s *RuntimeService) runPHPExtInstallCopy(ctx context.Context, log *TaskLogger, taskID uint, rt *model.Runtime, def *phpExtDef) error {
	url := phpIoncubeTarballURL(runtime.GOARCH)
	log.Logf("开始下载 %s", url)
	tmpFile, err := os.CreateTemp("", "litepanel-ioncube-*.tar.gz")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	err = utils.Download(ctx, s.Client, url, tmpPath, nil)

	extractDir := filepath.Join(s.Cfg.DataDir, "source", "php", "ext", "ioncube-loaders")
	_ = os.RemoveAll(extractDir)
	if err == nil {
		log.Logf("下载完成,解压到 %s ...", extractDir)
		var f *os.File
		f, err = os.Open(tmpPath)
		if err == nil {
			err = utils.ExtractTarGzStrip1(f, extractDir)
			f.Close()
		}
	}
	_ = os.Remove(tmpPath)
	if err != nil {
		return fmt.Errorf("获取 ionCube Loader 失败: %w", err)
	}
	loader := filepath.Join(extractDir, "ioncube", "ioncube_loader_lin_"+phpMainVersion(rt.Version)+".so")
	if _, err := os.Stat(loader); err != nil {
		return Errf(400, "ionCube 暂不支持 PHP %s", rt.Version)
	}
	extDir, err := s.phpExtensionDir(ctx, rt)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		return fmt.Errorf("创建扩展目录失败: %w", err)
	}
	target := filepath.Join(extDir, def.soName()+".so")
	if err := copyFile(loader, target); err != nil {
		return fmt.Errorf("安装 %s 失败: %w", target, err)
	}
	log.Logf("已安装 %s", target)
	if err := s.phpExtUpsertIni(rt, def, log); err != nil {
		return err
	}
	if _, err := s.restartFPMForRuntime(rt); err != nil {
		return err
	}
	log.Logf("扩展 %s 已安装", def.Name)
	return nil
}

// phpExtIniHasLine ini 中是否存在激活的 key 行且值(去行内注释/引号后)精确等于 value。
func phpExtIniHasLine(raw, key, value string) bool {
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.Index(trimmed, "=")
		if eq <= 0 {
			continue
		}
		if strings.TrimSpace(trimmed[:eq]) != key {
			continue
		}
		val := strings.TrimSpace(trimmed[eq+1:])
		if idx := strings.Index(val, " ;"); idx >= 0 {
			val = strings.TrimSpace(val[:idx])
		}
		if strings.Trim(val, `"'`) == value {
			return true
		}
	}
	return false
}

// phpExtUpsertIni 写 ini:Zend → zend_extension,否则 extension,值 <SoName>.so(文件缺失先创建)。
// 注意 extension=/zend_extension= 为多值键(多扩展共存):键值对已存在 → no-op,不存在 →
// 文件尾追加一行。不用 utils.IniUpsert——其按同名激活键去重,会把既有其他扩展行替换/删除。
func (s *RuntimeService) phpExtUpsertIni(rt *model.Runtime, def *phpExtDef, log *TaskLogger) error {
	iniPath, err := s.ensurePHPIni(rt)
	if err != nil {
		return err
	}
	key := "extension"
	if def.Zend {
		key = "zend_extension"
	}
	value := def.soName() + ".so"
	data, err := os.ReadFile(iniPath)
	if err != nil {
		return Errf(500, "读取 %s 失败: %v", iniPath, err)
	}
	if phpExtIniHasLine(string(data), key, value) {
		log.Logf("%s 已含 %s = %s,跳过写入", iniPath, key, value)
		return nil
	}
	content := string(data)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += key + " = " + value + "\n"
	if err := os.WriteFile(iniPath, []byte(content), 0o644); err != nil {
		return Errf(500, "写入 %s 失败: %v", iniPath, err)
	}
	log.Logf("已写入 %s: %s = %s", iniPath, key, value)
	return nil
}

// phpExtVerifyAndRestart php -m 校验(输出含模块名,不区分大小写;缺失提示检查系统依赖)→
// 按需重启 php-fpm。
func (s *RuntimeService) phpExtVerifyAndRestart(ctx context.Context, rt *model.Runtime, def *phpExtDef) error {
	set, err := s.phpExtInstalledSet(ctx, rt)
	if err != nil {
		return fmt.Errorf("php -m 校验失败: %w", err)
	}
	if !phpExtModuleLoaded(set, def.soName()) {
		return fmt.Errorf("扩展 %s 安装后未在 php -m 中出现,请检查系统依赖与编译日志", def.soName())
	}
	if _, err := s.restartFPMForRuntime(rt); err != nil {
		return err
	}
	return nil
}

// copyFile 拷贝文件(0644)。
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// ---------- 卸载 ----------

// UninstallPHPExtension 卸载扩展(DELETE /runtimes/:id/php/extensions/:name)。
// 同步校验:已安装判定通过,否则 400「未安装该扩展」;无进行中扩展任务。
func (s *RuntimeService) UninstallPHPExtension(viewer *Viewer, id uint, name string) (*model.Runtime, *model.Task, error) {
	rt, err := s.PHPRuntime(id)
	if err != nil {
		return nil, nil, err
	}
	if set, err := s.phpExtInstalledSet(context.Background(), rt); err == nil && !phpExtModuleLoaded(set, name) {
		return nil, nil, Errf(400, "未安装该扩展: %s", name)
	}
	if s.phpExtTaskBusy(rt.ID) {
		if existing := s.phpExtActiveTask(rt.ID, model.TaskTypePhpExtUninstall, fmt.Sprintf("卸载扩展 %s PHP %s", name, rt.Version)); existing != nil {
			return rt, existing, nil // 重复点击:返回已有任务,不重复入队
		}
		return nil, nil, Errf(400, "有扩展任务进行中")
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypePhpExtUninstall, fmt.Sprintf("卸载扩展 %s PHP %s", name, rt.Version), "runtime", &rt.ID)
	if err != nil {
		return nil, nil, err
	}
	target := *rt
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.runPHPExtUninstall(ctx, log, &target, name)
	})
	return rt, task, nil
}

// runPHPExtUninstall 卸载任务体:删 ini 行(extension 与 zend_extension 两种 key,值含
// <name>.so / <SoName>.so)→ 删扩展目录内 <name>.so 与 <SoName>.so(存在才删)→ 按需重启 fpm。
func (s *RuntimeService) runPHPExtUninstall(ctx context.Context, log *TaskLogger, rt *model.Runtime, name string) error {
	soNames := []string{name}
	if def := phpExtDefByName(name); def != nil && def.soName() != name {
		soNames = append(soNames, def.soName())
	}
	iniPath := s.phpIniPath(rt)
	if _, err := os.Stat(iniPath); err == nil {
		for _, so := range soNames {
			for _, key := range []string{"extension", "zend_extension"} {
				if err := utils.IniRemoveMatching(iniPath, key, so+".so"); err != nil {
					return fmt.Errorf("清理 %s 失败: %w", iniPath, err)
				}
			}
		}
		log.Logf("已清理 %s 中的扩展加载行", iniPath)
	} else {
		log.Logf("php.ini 不存在(跳过 ini 清理): %s", iniPath)
	}
	if extDir, err := s.phpExtensionDir(ctx, rt); err == nil {
		for _, so := range soNames {
			p := filepath.Join(extDir, so+".so")
			if err := os.Remove(p); err == nil {
				log.Logf("已删除 %s", p)
			}
		}
	} else {
		log.Logf("获取扩展目录失败(跳过 so 清理): %v", err)
	}
	if _, err := s.restartFPMForRuntime(rt); err != nil {
		return err
	}
	log.Logf("扩展 %s 已卸载", name)
	return nil
}

// ---------- 列表(GET) ----------

// PHPExtView 扩展条目视图。
type PHPExtView struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Desc      string `json:"desc"`
	Installed bool   `json:"installed"`
	Supported bool   `json:"supported"`
}

// PHPExtensionsList GET /runtimes/:id/php/extensions 响应。
type PHPExtensionsList struct {
	Flavor     string       `json:"flavor"`
	Busy       bool         `json:"busy"`
	Extensions []PHPExtView `json:"extensions"`
}

// phpExtIniLoaders 从 ini 文本提取全部激活的 extension=/zend_extension= 值(保序,
// 去行内注释与成对引号)。
func phpExtIniLoaders(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.Index(trimmed, "=")
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:eq])
		if key != "extension" && key != "zend_extension" {
			continue
		}
		val := strings.TrimSpace(trimmed[eq+1:])
		if idx := strings.Index(val, " ;"); idx >= 0 {
			val = strings.TrimSpace(val[:idx])
		}
		val = strings.Trim(val, `"'`)
		if val != "" {
			out = append(out, val)
		}
	}
	return out
}

// PHPExtensions 扩展列表:注册表全量 + 自定义已装扩展(ini 中 .so 名不在注册表)。
// installed:source 实测 php -m(模块名含 name,不区分大小写);static 直接全 false。
// supported:pecl 按主版本键;config/copy 内置 true(ionCube 精确校验延迟到安装任务内 400)。
func (s *RuntimeService) PHPExtensions(ctx context.Context, id uint) (*PHPExtensionsList, error) {
	rt, err := s.PHPRuntime(id)
	if err != nil {
		return nil, err
	}
	flavor := rt.Flavor
	if flavor == "" {
		flavor = model.RuntimeFlavorStatic
	}
	list := &PHPExtensionsList{Flavor: flavor, Busy: s.phpExtTaskBusy(rt.ID), Extensions: []PHPExtView{}}

	var installed map[string]bool
	if flavor == model.RuntimeFlavorSource {
		// 执行失败按全 false 处理,不阻塞列表
		if set, err := s.phpExtInstalledSet(ctx, rt); err == nil {
			installed = set
		}
	}
	major := phpMainVersion(rt.Version)
	majorNum, _ := strconv.Atoi(strings.SplitN(major, ".", 2)[0])
	registryNames := make(map[string]bool, len(phpExtRegistry))
	for i := range phpExtRegistry {
		def := &phpExtRegistry[i]
		registryNames[def.Name] = true
		v := PHPExtView{Name: def.Name, Type: def.Type, Desc: def.Desc, Installed: phpExtModuleLoaded(installed, def.Name)}
		switch def.Kind {
		case phpExtKindPecl:
			_, v.Supported = def.ExtVersions[major]
		default:
			// opcache:PHP 内置恒可用;ionCube:主版本 ≥7 即在列表内置 true,精确校验在安装任务内
			v.Supported = majorNum >= 7
		}
		list.Extensions = append(list.Extensions, v)
	}
	// 自定义已装扩展:ini 加载行中 .so 名不在注册表 → 追加
	if raw, rerr := os.ReadFile(s.phpIniPath(rt)); rerr == nil {
		for _, val := range phpExtIniLoaders(string(raw)) {
			name := strings.TrimSuffix(val, ".so")
			if name == "" || registryNames[name] {
				continue
			}
			list.Extensions = append(list.Extensions, PHPExtView{Name: name, Type: "自定义(pecl)", Desc: "", Installed: true, Supported: true})
		}
	}
	return list, nil
}
