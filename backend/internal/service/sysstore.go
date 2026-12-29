// 系统软件商店:原生安装系统软件(dnf/yum/microdnf/apt-get/apt + systemd),
// 与 Docker 软件商店(StoreService)互补;安装的软件全机共用,不按用户归属。
package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

//go:embed syscatalog.json
var sysCatalogJSON []byte

// 包管理器内部键(目录 packages/service/preStart/postInstall/dataDirs 的键域)。
const (
	sysPmKeyDnf  = "dnf"  // dnf / yum / microdnf 归并
	sysPmKeyApt  = "apt"  // apt-get / apt 归并
	sysPmKeyNone = "none" // 未检测到受支持的包管理器
)

// sysPasswordToken postInstall 命令中的密码占位符。
const sysPasswordToken = "{{password}}"

// sysPasswordMaxLength 用户自定义密码长度上限(SysApp.Password 列宽 128,留余量)。
const sysPasswordMaxLength = 64

// 超时与缓存常量。
const (
	sysSudoCacheTTL    = 30 * time.Second  // sudo -n true 结果缓存时长
	sysQueryTimeout    = 3 * time.Second   // 查询类命令(is-active/is-enabled/rpm -q/dpkg-query)
	sysActionTimeout   = 15 * time.Second  // systemctl 启停(service 接口 / disable --now)
	sysEnableTimeout   = 120 * time.Second // systemctl enable --now(首次启动可能初始化数据目录)
	sysUpdateTimeout   = 300 * time.Second // apt-get update
	sysInstallTimeout  = 600 * time.Second // 包安装/卸载
	sysCmdTimeout      = 300 * time.Second // preStart/postInstall/rm 数据目录
	sysSimulateTimeout = 60 * time.Second  // apt install -s 安装候选模拟探测
)

// sysPMProbeOrder 包管理器探测顺序:先前端发行版(dnf 系)后 Debian 系。
var sysPMProbeOrder = []struct{ bin, key string }{
	{"dnf", sysPmKeyDnf},
	{"yum", sysPmKeyDnf},
	{"microdnf", sysPmKeyDnf},
	{"apt-get", sysPmKeyApt},
	{"apt", sysPmKeyApt},
}

// sysExecFn 命令执行抽象:env 为附加环境变量(如 DEBIAN_FRONTEND),便于测试注入假实现。
type sysExecFn func(ctx context.Context, env []string, name string, args ...string) (string, error)

// sysExecCommand 生产实现:CombinedOutput,env 附加到继承环境上。
func sysExecCommand(ctx context.Context, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// SysPortDef 目录模板中的端口定义(区别于 Docker 应用的 PortMapping)。
type SysPortDef struct {
	Port  int    `json:"port"`
	Proto string `json:"proto"`
	Note  string `json:"note"`
}

// SysAptFallback apt 专用回退定义:主包无安装候选时改用的备用安装方案。
type SysAptFallback struct {
	Package     string   `json:"package"`
	Service     string   `json:"service"`
	PostInstall []string `json:"postInstall"`
	Reason      string   `json:"reason"`
}

// SysAppDef 系统软件目录中的单个应用定义。
type SysAppDef struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Category      string              `json:"category"`
	Description   string              `json:"description"`
	Ports         []SysPortDef        `json:"ports"`
	Packages      map[string]string   `json:"packages"`      // 键 dnf/apt → 包名
	Service       map[string]string   `json:"service"`       // 键 dnf/apt → systemd unit 名
	PasswordLabel string              `json:"passwordLabel"` // 空 = 无密码概念
	Note          string              `json:"note"`
	PreStart      map[string][]string `json:"preStart"`    // enable --now 前执行,失败仅告警
	PostInstall   map[string][]string `json:"postInstall"` // 安装完成后执行,支持 {{password}}
	AptFallback   *SysAptFallback     `json:"aptFallback,omitempty"`
	DataDirs      map[string][]string `json:"dataDirs"` // purge 时清除的硬编码数据目录
}

// SysCatalog 完整系统软件目录(syscatalog.json 反序列化)。
type SysCatalog struct {
	Apps []SysAppDef `json:"apps"`
}

// SysCapability 环境探测结果。
type SysCapability struct {
	PM         string `json:"pm"`         // dnf / yum / apt / none(microdnf 归 dnf、apt-get 归 apt)
	Privileged bool   `json:"privileged"` // euid==0 或 sudo -n true 可用
	Warning    string `json:"warning"`    // 有缺陷时非空说明原因
}

// SysAppInstalledView 已安装信息(未安装时 installed 为 null)。
type SysAppInstalledView struct {
	ID             uint   `json:"id"`
	Status         string `json:"status"`
	Version        string `json:"version"`
	ServiceActive  bool   `json:"serviceActive"`
	ServiceEnabled bool   `json:"serviceEnabled"`
	Password       string `json:"password"`
	Message        string `json:"message"`
	Package        string `json:"package"` // 实际安装的包名;空 = 沿用目录默认(apt 回退时与目录不同)
}

// SysAppView 目录条目视图(目录字段 + 已安装状态)。
type SysAppView struct {
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Category      string               `json:"category"`
	Description   string               `json:"description"`
	Service       string               `json:"service"` // 按探测到的 pm 解析出的 systemd unit 名
	Ports         []SysPortDef         `json:"ports"`
	PasswordLabel string               `json:"passwordLabel"`
	Note          string               `json:"note"`
	Installed     *SysAppInstalledView `json:"installed"`
}

// SysServiceResult service 接口返回的服务状态。
type SysServiceResult struct {
	ServiceActive  bool `json:"serviceActive"`
	ServiceEnabled bool `json:"serviceEnabled"`
}

// SysInstallInput 安装请求参数。
type SysInstallInput struct {
	AppID    string
	Password string
}

// SysStoreService 系统软件商店:目录浏览 + 原生包管理器安装 + systemd 服务管理。
type SysStoreService struct {
	DB         *gorm.DB
	Tasks      *TaskManager
	execFn     sysExecFn
	lookPathFn func(name string) (string, error)
	geteuidFn  func() int

	sudoMu sync.Mutex
	sudoOK bool
	sudoAt time.Time

	installMu sync.Mutex // 安装/卸载入口防重:查状态+建记录+建任务原子化

	catalog *SysCatalog
}

// NewSysStoreService 构建系统软件商店服务;syscatalog.json 随二进制内嵌,解析失败属程序错误直接 panic。
func NewSysStoreService(db *gorm.DB, tasks *TaskManager) *SysStoreService {
	catalog, err := sysLoadCatalog()
	if err != nil {
		panic("litepanel: 解析系统软件商店目录失败: " + err.Error())
	}
	return &SysStoreService{
		DB:         db,
		Tasks:      tasks,
		execFn:     sysExecCommand,
		lookPathFn: exec.LookPath,
		geteuidFn:  syscall.Geteuid,
		catalog:    catalog,
	}
}

// sysLoadCatalog 解析并校验内嵌目录:id 唯一、packages 覆盖 dnf 与 apt 两键;
// service 可选(CLI 工具型软件如 sqlite3 无后台服务)。
func sysLoadCatalog() (*SysCatalog, error) {
	var catalog SysCatalog
	if err := json.Unmarshal(sysCatalogJSON, &catalog); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i := range catalog.Apps {
		def := &catalog.Apps[i]
		if def.ID == "" || def.Name == "" {
			return nil, fmt.Errorf("第 %d 个应用缺少 id/name", i+1)
		}
		if seen[def.ID] {
			return nil, fmt.Errorf("目录 id 重复: %s", def.ID)
		}
		seen[def.ID] = true
		if def.Packages[sysPmKeyDnf] == "" || def.Packages[sysPmKeyApt] == "" {
			return nil, fmt.Errorf("%s: packages 需包含 dnf 与 apt 两个键", def.ID)
		}
	}
	return &catalog, nil
}

// sysPMReportName capability 展示名:microdnf 归 dnf、apt-get 归 apt,其余用二进制原名。
func sysPMReportName(bin string) string {
	switch bin {
	case "microdnf":
		return sysPmKeyDnf
	case "apt-get":
		return sysPmKeyApt
	default:
		return bin // dnf / yum / apt
	}
}

// detectPM 探测包管理器,返回(内部键 dnf/apt/none, 实际二进制名)。
func (s *SysStoreService) detectPM() (string, string) {
	for _, p := range sysPMProbeOrder {
		if _, err := s.lookPathFn(p.bin); err == nil {
			return p.key, p.bin
		}
	}
	return sysPmKeyNone, ""
}

// privileged 是否具备安装权限:euid==0 直接为真;否则 sudo -n true(3s 超时),结果缓存 30s。
func (s *SysStoreService) privileged(ctx context.Context) bool {
	if s.geteuidFn() == 0 {
		return true
	}
	s.sudoMu.Lock()
	defer s.sudoMu.Unlock()
	if !s.sudoAt.IsZero() && time.Since(s.sudoAt) < sysSudoCacheTTL {
		return s.sudoOK
	}
	cctx, cancel := context.WithTimeout(ctx, sysQueryTimeout)
	defer cancel()
	_, err := s.execFn(cctx, nil, "sudo", "-n", "true")
	s.sudoOK = err == nil
	s.sudoAt = time.Now()
	return s.sudoOK
}

// exec 特权命令执行:euid!=0 时前缀 sudo -n;apt 系命令附加 DEBIAN_FRONTEND=noninteractive。
func (s *SysStoreService) exec(ctx context.Context, log *TaskLogger, timeout time.Duration, name string, args ...string) (string, error) {
	var env []string
	if name == "apt-get" || name == "apt" {
		env = append(env, "DEBIAN_FRONTEND=noninteractive")
	}
	args = withPkgLockWait(name, args)
	if s.geteuidFn() != 0 {
		args = append([]string{"-n", name}, args...)
		name = "sudo"
	}
	return s.run(ctx, log, timeout, env, name, args...)
}

// execQuery 查询类命令(is-active/is-enabled/rpm -q/dpkg-query):不走 sudo,固定短超时,不写日志。
func (s *SysStoreService) execQuery(ctx context.Context, name string, args ...string) (string, error) {
	return s.run(ctx, nil, sysQueryTimeout, nil, name, args...)
}

// run 统一执行入口:超时控制 + 输出按行写任务日志(log 非 nil 时;不回显命令行,避免密码进日志)。
func (s *SysStoreService) run(ctx context.Context, log *TaskLogger, timeout time.Duration, env []string, name string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := s.execFn(cctx, env, name, args...)
	if log != nil {
		for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if strings.TrimSpace(line) != "" {
				log.Logf("%s", line)
			}
		}
		if err != nil {
			log.Logf("命令退出失败: %v", err)
		}
	}
	return out, err
}

// sysErrText 拼接命令错误文本(输出 + exit 错误)。
func sysErrText(out string, err error) string {
	msg := strings.TrimSpace(out)
	if msg == "" {
		return err.Error()
	}
	return msg + " (" + err.Error() + ")"
}

// sysMaskCommand 日志展示用:遮蔽命令中的密码占位符。
func sysMaskCommand(cmd string) string {
	return strings.ReplaceAll(cmd, sysPasswordToken, "******")
}

// sysPurgeDirAllowed purge 目录白名单校验:仅允许 /var/lib/ 下的规范绝对路径。
// 绝对路径 + Clean 后不变(杜绝 ../、尾斜杠、连续斜杠等逃逸写法)+ /var/lib/ 前缀(带分隔符边界)。
func sysPurgeDirAllowed(dir string) bool {
	if !strings.HasPrefix(dir, "/") {
		return false
	}
	if filepath.Clean(dir) != dir {
		return false
	}
	return strings.HasPrefix(dir, "/var/lib/")
}

// getDef 按 id 查找目录应用,不存在返回 404。
func (s *SysStoreService) getDef(id string) (*SysAppDef, error) {
	for i := range s.catalog.Apps {
		if s.catalog.Apps[i].ID == id {
			return &s.catalog.Apps[i], nil
		}
	}
	return nil, Errf(404, "目录中不存在应用: %s", id)
}

// Capability 环境探测:包管理器 + 安装权限 + 缺陷说明。
func (s *SysStoreService) Capability(ctx context.Context) *SysCapability {
	key, bin := s.detectPM()
	priv := s.privileged(ctx)
	c := &SysCapability{Privileged: priv}
	if key == sysPmKeyNone {
		c.PM = sysPmKeyNone
	} else {
		c.PM = sysPMReportName(bin)
	}
	switch {
	case key == sysPmKeyNone && !priv:
		c.Warning = "未检测到受支持的包管理器(dnf/yum/apt),且需要 root 权限或免密 sudo"
	case key == sysPmKeyNone:
		c.Warning = "未检测到受支持的包管理器(dnf/yum/apt)"
	case !priv:
		c.Warning = "需要 root 权限或免密 sudo 才能安装系统软件"
	}
	return c
}

// List 返回目录视图列表(目录顺序;installed 关联 SysApp 记录)。
func (s *SysStoreService) List(ctx context.Context) ([]*SysAppView, error) {
	var recs []model.SysApp
	if err := s.DB.Find(&recs).Error; err != nil {
		return nil, Errf(500, "查询已安装系统软件失败: %v", err)
	}
	byApp := make(map[string]*model.SysApp, len(recs))
	for i := range recs {
		byApp[recs[i].AppID] = &recs[i]
	}
	views := make([]*SysAppView, 0, len(s.catalog.Apps))
	for i := range s.catalog.Apps {
		def := &s.catalog.Apps[i]
		views = append(views, s.viewOf(ctx, def, byApp[def.ID]))
	}
	return views, nil
}

// Get 查询单个目录应用视图,目录不存在返回 404。
func (s *SysStoreService) Get(ctx context.Context, id string) (*SysAppView, error) {
	def, err := s.getDef(id)
	if err != nil {
		return nil, err
	}
	var rec model.SysApp
	if err := s.DB.Where("app_id = ?", id).First(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return s.viewOf(ctx, def, nil), nil
		}
		return nil, Errf(500, "查询安装状态失败: %v", err)
	}
	return s.viewOf(ctx, def, &rec), nil
}

// viewOf 组装视图:service 按当前探测到的 pm 键解析(安装记录带实际服务名时优先);
// installed 且 installed 状态时查服务状态。
func (s *SysStoreService) viewOf(ctx context.Context, def *SysAppDef, rec *model.SysApp) *SysAppView {
	key, _ := s.detectPM()
	svc := ""
	if key == sysPmKeyDnf || key == sysPmKeyApt {
		svc = def.Service[key]
	}
	if rec != nil && rec.Service != "" {
		svc = rec.Service // apt 回退等场景落库的实际 systemd unit
	}
	ports := def.Ports
	if ports == nil {
		ports = []SysPortDef{}
	}
	v := &SysAppView{
		ID:            def.ID,
		Name:          def.Name,
		Category:      def.Category,
		Description:   def.Description,
		Service:       svc,
		Ports:         ports,
		PasswordLabel: def.PasswordLabel,
		Note:          def.Note,
	}
	if rec == nil {
		return v
	}
	installed := &SysAppInstalledView{
		ID:       rec.ID,
		Status:   rec.Status,
		Version:  rec.Version,
		Password: rec.Password,
		Message:  rec.Message,
		Package:  rec.Package,
	}
	// installing/error 不回查服务状态;出错按 false 处理
	if rec.Status == model.SysAppStatusInstalled {
		installed.ServiceActive = s.serviceState(ctx, "is-active", svc) == "active"
		installed.ServiceEnabled = s.serviceState(ctx, "is-enabled", svc) == "enabled"
	}
	v.Installed = installed
	return v
}

// serviceState 查询 systemctl is-active/is-enabled 输出,失败返回空串(按 false/未知处理)。
func (s *SysStoreService) serviceState(ctx context.Context, verb, svc string) string {
	if svc == "" {
		return ""
	}
	out, err := s.execQuery(ctx, "systemctl", verb, svc)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// Install 创建 installing 记录并启动异步安装任务;返回视图与任务。
// 同步前置校验:目录存在(400)、未安装(409)、环境可用(500)、密码参数(400)。
func (s *SysStoreService) Install(ctx context.Context, viewer *Viewer, input SysInstallInput) (*SysAppView, *model.Task, error) {
	s.installMu.Lock()
	defer s.installMu.Unlock()
	def, err := s.getDef(input.AppID)
	if err != nil {
		return nil, nil, Errf(400, "目录中不存在应用: %s", input.AppID)
	}
	if len(input.Password) > sysPasswordMaxLength {
		return nil, nil, Errf(400, "密码长度不能超过 %d 位", sysPasswordMaxLength)
	}

	// 已安装 → 409;安装中(重复点击)→ 返回已有安装任务,不重复入队;
	// 上次安装失败的记录允许复用重装
	var existing model.SysApp
	err = s.DB.Where("app_id = ?", input.AppID).First(&existing).Error
	if err == nil {
		if existing.Status == model.SysAppStatusInstalling {
			if task, terr := s.Tasks.FindActiveTask(model.TaskTypeSysAppInstall, "sysapp", &existing.ID, ""); terr == nil && task != nil {
				return s.viewOf(ctx, def, &existing), task, nil
			}
			return nil, nil, Errf(409, "%s 正在安装,请勿重复操作", def.Name)
		}
		if existing.Status != model.SysAppStatusError {
			return nil, nil, Errf(409, "%s 已安装或正在安装(状态: %s)", def.Name, existing.Status)
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, Errf(500, "查询安装状态失败: %v", err)
	}

	// 同步环境检查(异步任务内会复检兜底),给出明确的 500 提示
	if key, _ := s.detectPM(); key == sysPmKeyNone {
		return nil, nil, Errf(500, "未检测到受支持的包管理器(dnf/yum/apt)")
	}
	if !s.privileged(ctx) {
		return nil, nil, Errf(500, "需要 root 权限或免密 sudo")
	}

	// 有密码概念且未提供 → 服务端生成 16 位随机密码(复用 Docker 商店的字符集,无 shell 特殊字符)
	password := ""
	if def.PasswordLabel != "" {
		password = input.Password
		if password == "" {
			password, err = storeRandomPassword(storePasswordLength)
			if err != nil {
				return nil, nil, Errf(500, "生成随机密码失败: %v", err)
			}
		}
	}

	rec := &model.SysApp{AppID: def.ID, Name: def.Name, Status: model.SysAppStatusInstalling, Password: password}
	if existing.ID != 0 {
		rec = &existing
		rec.Status = model.SysAppStatusInstalling
		rec.Version = ""
		rec.Message = ""
		rec.Password = password
		if err := s.DB.Save(rec).Error; err != nil {
			return nil, nil, Errf(500, "更新安装记录失败: %v", err)
		}
	} else if err := s.DB.Create(rec).Error; err != nil {
		return nil, nil, Errf(500, "创建安装记录失败: %v", err)
	}

	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeSysAppInstall, "安装系统软件 "+def.Name, "sysapp", &rec.ID)
	if err != nil {
		// 任务创建失败回写 error,避免记录卡在 installing
		s.DB.Model(&model.SysApp{}).Where("id = ?", rec.ID).
			Updates(map[string]any{"status": model.SysAppStatusError, "message": err.Error()})
		return nil, nil, err
	}
	targetID := rec.ID
	taskID := task.ID
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.runInstall(ctx, log, taskID, def, targetID, password)
	})
	return s.viewOf(ctx, def, rec), task, nil
}

// runInstall 安装任务主体:环境复检 → (apt)update → (apt,定义了回退时)模拟探测回退 →
// install → preStart(容错)→ enable --now → postInstall(密码替换)→ 版本查询 → 回写 installed;
// 任一关键步失败回写 error。
func (s *SysStoreService) runInstall(ctx context.Context, log *TaskLogger, taskID uint, def *SysAppDef, recID uint, password string) error {
	fail := func(err error) error {
		err = pkgLockReadableError(err, "")
		s.DB.Model(&model.SysApp{}).Where("id = ?", recID).
			Updates(map[string]any{"status": model.SysAppStatusError, "message": err.Error()})
		return err
	}
	// 全局包管理器队列:与 Nginx/Docker/运行时等安装串行,排队不失败
	release, err := s.Tasks.AcquirePkg(ctx, taskID, log)
	if err != nil {
		return fail(err)
	}
	defer release()

	key, bin := s.detectPM()
	if key == sysPmKeyNone {
		return fail(errors.New("未检测到受支持的包管理器(dnf/yum/apt)"))
	}
	if !s.privileged(ctx) {
		return fail(errors.New("需要 root 权限或免密 sudo"))
	}
	pkg := def.Packages[key]
	svc := def.Service[key]
	postInstall := def.PostInstall[key]

	if key == sysPmKeyApt {
		log.Logf("更新软件源(%s update)...", bin)
		if out, err := s.exec(ctx, log, sysUpdateTimeout, bin, "update"); err != nil {
			return fail(fmt.Errorf("%s update 失败: %s", bin, sysErrText(out, err)))
		}
	}

	// apt 系且定义了回退方案:真实安装前先模拟探测主包是否有安装候选
	// (log 传 nil,探测输出不写任务日志);主包不可装且备用包可装时整体切换备用方案。
	if key == sysPmKeyApt && def.AptFallback != nil {
		if _, err := s.exec(ctx, nil, sysSimulateTimeout, bin, "install", "-y", "-s", pkg); err != nil {
			if _, fbErr := s.exec(ctx, nil, sysSimulateTimeout, bin, "install", "-y", "-s", def.AptFallback.Package); fbErr == nil {
				pkg = def.AptFallback.Package
				svc = def.AptFallback.Service
				postInstall = def.AptFallback.PostInstall
				log.Logf("%s", def.AptFallback.Reason)
				// 立即落库实际包名/服务名,卸载与服务管理按实际值走
				if err := s.DB.Model(&model.SysApp{}).Where("id = ?", recID).
					Updates(map[string]any{"package": pkg, "service": svc}).Error; err != nil {
					return fail(fmt.Errorf("回写实际安装包名失败: %w", err))
				}
			}
			// 主包与备用包均无候选 → 维持主包继续,让真实安装输出原始错误
		}
	}

	log.Logf("安装软件包 %s ...", pkg)
	if out, err := s.exec(ctx, log, sysInstallTimeout, bin, "install", "-y", pkg); err != nil {
		msg := fmt.Sprintf("安装软件包 %s 失败: %s", pkg, sysErrText(out, err))
		if key == sysPmKeyApt {
			combined := out + err.Error()
			if strings.Contains(combined, "no installation candidate") || strings.Contains(combined, "is not available") {
				msg += ";提示:Debian 系官方源可能不收录该软件或软件源未配置,可在终端执行 apt-cache policy <包名> 排查"
			}
		}
		return fail(errors.New(msg))
	}

	for i, cmd := range def.PreStart[key] {
		log.Logf("执行预启动命令 %d/%d: %s", i+1, len(def.PreStart[key]), sysMaskCommand(cmd))
		if out, err := s.exec(ctx, log, sysCmdTimeout, "/bin/bash", "-c", strings.ReplaceAll(cmd, sysPasswordToken, password)); err != nil {
			// preStart 失败仅告警继续(如 postgresql-setup --initdb 对已初始化库会报错)
			log.Logf("预启动命令失败(忽略继续): %s", sysErrText(out, err))
		}
	}

	if svc != "" { // CLI 工具型软件(sqlite3 等)无后台服务,跳过启停
		log.Logf("启用服务 %s ...", svc)
		if out, err := s.exec(ctx, log, sysEnableTimeout, "systemctl", "enable", "--now", svc); err != nil {
			return fail(fmt.Errorf("启用服务 %s 失败: %s", svc, sysErrText(out, err)))
		}
	}

	for i, cmd := range postInstall {
		log.Logf("执行初始化命令 %d/%d ...", i+1, len(def.PostInstall[key]))
		// 密码字符集为字母数字,内联进 shell 命令安全
		if out, err := s.exec(ctx, log, sysCmdTimeout, "/bin/bash", "-c", strings.ReplaceAll(cmd, sysPasswordToken, password)); err != nil {
			return fail(fmt.Errorf("初始化命令失败: %s", sysErrText(out, err)))
		}
	}

	version := s.installedVersion(ctx, key, pkg)
	if err := s.DB.Model(&model.SysApp{}).Where("id = ?", recID).Updates(map[string]any{
		"status":   model.SysAppStatusInstalled,
		"version":  version,
		"password": password,
		"message":  "",
	}).Error; err != nil {
		return fail(fmt.Errorf("回写安装状态失败: %w", err))
	}
	log.Logf("安装完成: %s %s", def.Name, version)
	return nil
}

// installedVersion 查询已安装包版本(rpm/dpkg),失败留空不算失败。
func (s *SysStoreService) installedVersion(ctx context.Context, key, pkg string) string {
	var out string
	var err error
	if key == sysPmKeyApt {
		out, err = s.execQuery(ctx, "dpkg-query", "-W", "-f=${Version}", pkg)
	} else {
		out, err = s.execQuery(ctx, "rpm", "-q", "--qf", "%{VERSION}", pkg)
	}
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// Uninstall 创建异步卸载任务:disable --now(容错)→ remove 包 → purge 清数据目录 → 删记录。
func (s *SysStoreService) Uninstall(ctx context.Context, viewer *Viewer, appID string, purge bool) (*model.Task, error) {
	s.installMu.Lock()
	defer s.installMu.Unlock()
	def, err := s.getDef(appID)
	if err != nil {
		return nil, Errf(400, "目录中不存在应用: %s", appID)
	}
	var rec model.SysApp
	if err := s.DB.Where("app_id = ?", appID).First(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Errf(404, "未安装: %s", def.Name)
		}
		return nil, Errf(500, "查询安装状态失败: %v", err)
	}
	// 防重:同软件已有进行中的卸载任务 → 返回已有任务;安装进行中 → 409
	if existing, terr := s.Tasks.FindActiveTask(model.TaskTypeSysAppUninstall, "sysapp", &rec.ID, ""); terr == nil && existing != nil {
		return existing, nil
	}
	if installing, terr := s.Tasks.FindActiveTask(model.TaskTypeSysAppInstall, "sysapp", &rec.ID, ""); terr == nil && installing != nil {
		return nil, Errf(409, "%s 正在安装,无法卸载", def.Name)
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeSysAppUninstall, "卸载系统软件 "+def.Name, "sysapp", &rec.ID)
	if err != nil {
		return nil, err
	}
	targetID := rec.ID
	taskID := task.ID
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.runUninstall(ctx, log, taskID, def, targetID, purge)
	})
	return task, nil
}

// runUninstall 卸载任务主体。包名/服务名优先取安装记录落库的实际值(apt 回退场景),
// 为空时沿用目录默认。
func (s *SysStoreService) runUninstall(ctx context.Context, log *TaskLogger, taskID uint, def *SysAppDef, recID uint, purge bool) error {
	release, err := s.Tasks.AcquirePkg(ctx, taskID, log)
	if err != nil {
		return err
	}
	defer release()
	key, bin := s.detectPM()
	if key == sysPmKeyNone {
		return errors.New("未检测到受支持的包管理器(dnf/yum/apt)")
	}
	var rec model.SysApp
	if err := s.DB.First(&rec, "id = ?", recID).Error; err != nil {
		return fmt.Errorf("查询安装记录失败: %w", err)
	}
	pkg := def.Packages[key]
	svc := def.Service[key]
	if rec.Package != "" {
		pkg = rec.Package
	}
	if rec.Service != "" {
		svc = rec.Service
	}

	// 服务停用失败仅告警继续(可能已不存在);无服务软件跳过
	if svc != "" {
		if out, err := s.exec(ctx, log, sysActionTimeout, "systemctl", "disable", "--now", svc); err != nil {
			log.Logf("停用服务 %s 失败(忽略继续): %s", svc, sysErrText(out, err))
		}
	}

	log.Logf("卸载软件包 %s ...", pkg)
	if out, err := s.exec(ctx, log, sysInstallTimeout, bin, "remove", "-y", pkg); err != nil {
		return pkgLockReadableError(fmt.Errorf("卸载软件包 %s 失败: %s", pkg, sysErrText(out, err)), out)
	}

	if purge {
		for _, dir := range def.DataDirs[key] {
			// 双重防线:目录路径为内嵌硬编码;此处再校验绝对路径 + Clean 不变 + /var/lib/ 前缀
			if !sysPurgeDirAllowed(dir) {
				log.Logf("拒绝删除数据目录(仅允许 /var/lib/ 下的规范绝对路径): %s", dir)
				continue
			}
			log.Logf("清除数据目录 %s ...", dir)
			if out, err := s.exec(ctx, log, sysCmdTimeout, "rm", "-rf", "--", dir); err != nil {
				return fmt.Errorf("删除数据目录 %s 失败: %s", dir, sysErrText(out, err))
			}
		}
	}

	if err := s.DB.Delete(&model.SysApp{}, recID).Error; err != nil {
		return fmt.Errorf("删除安装记录失败: %w", err)
	}
	log.Logf("%s 已卸载", def.Name)
	return nil
}

// ServiceAction 服务启停(同步执行,15s 超时),回查 is-active/is-enabled 返回。
func (s *SysStoreService) ServiceAction(ctx context.Context, appID, action string) (*SysServiceResult, error) {
	switch action {
	case "start", "stop", "restart":
	default:
		return nil, Errf(400, "action 仅支持 start/stop/restart")
	}
	var rec model.SysApp
	if err := s.DB.Where("app_id = ?", appID).First(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Errf(404, "未安装: %s", appID)
		}
		return nil, Errf(500, "查询安装状态失败: %v", err)
	}
	def, err := s.getDef(appID)
	if err != nil {
		return nil, Errf(404, "未安装: %s", appID)
	}
	key, _ := s.detectPM()
	svc := ""
	if key == sysPmKeyDnf || key == sysPmKeyApt {
		svc = def.Service[key]
	}
	if rec.Service != "" {
		svc = rec.Service // apt 回退等场景落库的实际 systemd unit
	}
	if svc == "" {
		return nil, Errf(400, "该软件无后台服务(CLI 工具型)")
	}
	if out, err := s.exec(ctx, nil, sysActionTimeout, "systemctl", action, svc); err != nil {
		return nil, Errf(500, "执行 systemctl 失败: %s", sysErrText(out, err))
	}
	return &SysServiceResult{
		ServiceActive:  s.serviceState(ctx, "is-active", svc) == "active",
		ServiceEnabled: s.serviceState(ctx, "is-enabled", svc) == "enabled",
	}, nil
}
