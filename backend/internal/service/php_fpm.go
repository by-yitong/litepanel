package service

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// phpFPMDefaultAddr 无任何 ready php 运行环境时的占位 FastCGI 地址
// (实例起不来,仅保持 Caddyfile 输出形态;v0.16 起多实例监听改用 unix socket,
// LITEPANEL_PHP_FPM_ADDR 已废弃)。
const phpFPMDefaultAddr = "127.0.0.1:9000"

// phpfpmMultiSetting Setting 键:存量 php 站点 phpVersion 一次性回填标记(v0.16)。
const phpfpmMultiSetting = "phpfpm_multi"

// minorRe 合法 minor 形态:major.minor 两段数字(如 8.2、7.4)。
var minorRe = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)

// ValidMinor 是否为合法 minor(major.minor);用于 API 层 version 参数校验。
func ValidMinor(v string) bool { return minorRe.MatchString(v) }

// MajorMinor 版本号的 major.minor 前缀:按 "." 切前两段("8.2.29" → "8.2","7.4" → "7.4")。
func MajorMinor(version string) string {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return version
}

// PHPFPMStatus /api/v1/websites/php-fpm/status 数组元素(v0.16 起为多实例数组):
// version 为 minor(如 "8.2");installed 由二进制落盘判定,running 由面板进程句柄判定。
type PHPFPMStatus struct {
	Installed  bool   `json:"installed"`
	Version    string `json:"version"`
	Running    bool   `json:"running"`
	ListenAddr string `json:"listenAddr"`
	BinaryPath string `json:"binaryPath"`
	ConfigPath string `json:"configPath"`
}

// phpFPMProc php-fpm 子进程句柄(同 caddyProc 模式)。
type phpFPMProc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

// phpFPMInstance 单个 minor 的 php-fpm 实例:目录 <DataDir>/php-fpm/<minor>/,
// 含 php-fpm.conf、php-fpm.log、slow.log、php-fpm.pid 与 fpm.sock(unix socket 监听)。
type phpFPMInstance struct {
	minor       string
	dir         string
	configPath  string
	logPath     string
	slowLogPath string
	socketPath  string
	pidPath     string
	mu          sync.Mutex
	proc        *phpFPMProc
}

func (in *phpFPMInstance) isRunning() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.proc != nil
}

// writeConfig 生成并写入该实例的引导用最小 php-fpm.conf;worker 以面板当前用户运行。
// user/group 必须显式写出:php-fpm 8.x 起缺省不再回退当前用户,会直接
// "user has not been defined" 初始化失败(实测 php-fpm 8.4)。
// 慢日志(slowlog/request_slowlog_timeout)必须写在池段:7.4 的 fpm 拒绝 [global] 段的
// slowlog(unknown entry,实测 php-fpm 7.4),池段写法 7.x/8.x 均合法。
// 仅应在配置缺失时经 ensureConfig 调用,不覆盖已有配置(可能含用户经 API 的修改)。
func (in *phpFPMInstance) writeConfig() error {
	uname, gname := phpFPMUserGroup()
	content := fmt.Sprintf(`[global]
pid = %s
error_log = %s
daemonize = no

[www]
user = %s
group = %s
listen = %s
slowlog = %s
request_slowlog_timeout = 3
pm = dynamic
pm.max_children = 8
pm.start_servers = 2
pm.min_spare_servers = 1
pm.max_spare_servers = 4
`, in.pidPath, in.logPath, uname, gname, in.socketPath, in.slowLogPath)
	if err := os.MkdirAll(in.dir, 0o755); err != nil {
		return Errf(500, "创建 php-fpm 目录失败: %v", err)
	}
	if err := os.WriteFile(in.configPath, []byte(content), 0o644); err != nil {
		return Errf(500, "写入 php-fpm 配置失败: %v", err)
	}
	return nil
}

// ensureConfig 配置文件缺失时按引导模板落盘;已有配置(含用户经 API 的修改)不覆盖。
func (in *phpFPMInstance) ensureConfig() error {
	if _, err := os.Stat(in.configPath); err == nil {
		return nil
	}
	return in.writeConfig()
}

// start 启动该实例(配置须已落盘;已在运行时幂等)。
func (in *phpFPMInstance) start(bin string) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.proc != nil {
		return nil
	}
	logFile, err := os.OpenFile(in.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return Errf(500, "打开 php-fpm 日志文件失败: %v", err)
	}
	cmd := exec.Command(bin, "--nodaemonize", "--fpm-config", in.configPath)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return Errf(500, "php-fpm 启动失败: %v", err)
	}
	proc := &phpFPMProc{cmd: cmd, done: make(chan struct{})}
	in.proc = proc
	go func() {
		_ = cmd.Wait()
		close(proc.done)
		in.mu.Lock()
		if in.proc == proc {
			in.proc = nil
		}
		in.mu.Unlock()
		logFile.Close()
	}()
	return nil
}

// stop 停止该实例:SIGTERM 进程组,10s 未退出 SIGKILL;未运行时幂等。
func (in *phpFPMInstance) stop() error {
	in.mu.Lock()
	proc := in.proc
	in.proc = nil
	in.mu.Unlock()
	if proc == nil {
		return nil
	}
	if proc.cmd.Process != nil {
		_ = syscall.Kill(-proc.cmd.Process.Pid, syscall.SIGTERM)
	}
	select {
	case <-proc.done:
	case <-time.After(10 * time.Second):
		if proc.cmd.Process != nil {
			_ = syscall.Kill(-proc.cmd.Process.Pid, syscall.SIGKILL)
		}
		<-proc.done
	}
	return nil
}

// PHPFPMService php-fpm 多实例管理器(v0.16):每个 minor 一个实例,懒创建;
// 二进制来自运行环境体系内 ready 状态的 php 安装(installPHP 落位的 bin/php-fpm)。
// 遗留单文件布局 <DataDir>/php-fpm/php-fpm.conf 不删除不迁移,新实例全部写在子目录。
type PHPFPMService struct {
	DB  *gorm.DB
	Cfg *config.Config
	dir string // <DataDir>/php-fpm(各实例目录的父目录)

	mu        sync.Mutex
	instances map[string]*phpFPMInstance
}

func newPHPFPMService(db *gorm.DB, cfg *config.Config) *PHPFPMService {
	return &PHPFPMService{
		DB:  db,
		Cfg: cfg,
		dir: filepath.Join(cfg.DataDir, "php-fpm"),
	}
}

// instance 取(懒创建)minor 对应实例句柄;仅派生路径,无磁盘副作用。
func (s *PHPFPMService) instance(minor string) *phpFPMInstance {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.instances == nil {
		s.instances = map[string]*phpFPMInstance{}
	}
	if inst, ok := s.instances[minor]; ok {
		return inst
	}
	dir := filepath.Join(s.dir, minor)
	inst := &phpFPMInstance{
		minor:       minor,
		dir:         dir,
		configPath:  filepath.Join(dir, "php-fpm.conf"),
		logPath:     filepath.Join(dir, "php-fpm.log"),
		slowLogPath: filepath.Join(dir, "slow.log"),
		socketPath:  filepath.Join(dir, "fpm.sock"),
		pidPath:     filepath.Join(dir, "php-fpm.pid"),
	}
	s.instances[minor] = inst
	return inst
}

// readyPHPRuntimes 全部 ready 状态的 php 运行环境(id 升序)。
func (s *PHPFPMService) readyPHPRuntimes() []model.Runtime {
	var rts []model.Runtime
	if err := s.DB.Where("name = ? AND status = ?", "php", model.RuntimeStatusReady).
		Order("id ASC").Find(&rts).Error; err != nil {
		return nil
	}
	return rts
}

// runtimeForMinor minor → 二进制来源运行环境(冻结规则):version 前两段 == 该 minor
// 的 ready php 集合内,is_default 优先,其余取 version 字典序最大;无 → nil。
func (s *PHPFPMService) runtimeForMinor(minor string) *model.Runtime {
	var candidates []model.Runtime
	for _, rt := range s.readyPHPRuntimes() {
		if MajorMinor(rt.Version) == minor {
			candidates = append(candidates, rt)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].IsDefault != candidates[j].IsDefault {
			return candidates[i].IsDefault
		}
		return candidates[i].Version > candidates[j].Version
	})
	return &candidates[0]
}

// currentRuntime 默认 php 运行环境记录:优先 is_default,其次 id 最小;无则 nil。
func (s *PHPFPMService) currentRuntime() *model.Runtime {
	rts := s.readyPHPRuntimes()
	for i := range rts {
		if rts[i].IsDefault {
			return &rts[i]
		}
	}
	if len(rts) > 0 {
		return &rts[0]
	}
	return nil
}

// DefaultMinor 默认 php 运行环境的 minor;无 ready php 运行环境 → 空串。
func (s *PHPFPMService) DefaultMinor() string {
	rt := s.currentRuntime()
	if rt == nil {
		return ""
	}
	return MajorMinor(rt.Version)
}

// HasReadyRuntime 是否存在任意 ready 状态的 php 运行环境。
func (s *PHPFPMService) HasReadyRuntime() bool { return s.currentRuntime() != nil }

// MinorReady minor 是否存在可用的 ready php 运行环境(按 runtimeForMinor 规则)。
func (s *PHPFPMService) MinorReady(minor string) bool { return s.runtimeForMinor(minor) != nil }

// binPathForMinor minor 对应实例的 php-fpm 二进制路径(<InstallPath>/bin/php-fpm);
// 无可用二进制(未安装/未就绪/文件缺失)→ 400「PHP x.y 未安装或未就绪」。
func (s *PHPFPMService) binPathForMinor(minor string) (string, error) {
	if !ValidMinor(minor) {
		return "", Errf(400, "PHP %s 未安装或未就绪", minor)
	}
	rt := s.runtimeForMinor(minor)
	if rt == nil || rt.InstallPath == "" {
		return "", Errf(400, "PHP %s 未安装或未就绪", minor)
	}
	bin := filepath.Join(rt.InstallPath, "bin", "php-fpm")
	if info, err := os.Stat(bin); err != nil || info.IsDir() {
		return "", Errf(400, "PHP %s 未安装或未就绪", minor)
	}
	return bin, nil
}

// userSocketPath 普通用户专属 pool 的 socket 路径。
func (in *phpFPMInstance) userSocketPath(userID uint) string {
	return filepath.Join(in.dir, fmt.Sprintf("fpm-%d.sock", userID))
}

// syncUserPools 生成每普通用户一个 pool 的配置(pools.d/user-<id>.conf,
// user/group 为映射 uid/gid 数字,PHP 程序以本人身份运行),并确保主配置
// include 该目录;管理员站点仍走 [www] 池。仅 root 面板生成(非 root 无法
// setuid 到映射身份,保持 www 池)。返回是否有变化(需重启实例生效)。
func (s *PHPFPMService) syncUserPools(inst *phpFPMInstance) bool {
	if os.Geteuid() != 0 || s.DB == nil {
		return false
	}
	var users []model.User
	if err := s.DB.Where("role <> ?", model.RoleAdmin).Order("id ASC").Find(&users).Error; err != nil {
		return false
	}
	poolsDir := filepath.Join(inst.dir, "pools.d")
	if err := os.MkdirAll(poolsDir, 0o755); err != nil {
		return false
	}
	changed := false
	want := map[string]bool{}
	for _, u := range users {
		uid := PanelUID(u.ID)
		name := fmt.Sprintf("user-%d.conf", u.ID)
		want[name] = true
		content := fmt.Sprintf(`[user-%d]
user = %d
group = %d
listen = %s
listen.mode = 0660
slowlog = %s
request_slowlog_timeout = 3
pm = dynamic
pm.max_children = 4
pm.start_servers = 1
pm.min_spare_servers = 1
pm.max_spare_servers = 2
`, u.ID, uid, uid, inst.userSocketPath(u.ID), inst.slowLogPath)
		path := filepath.Join(poolsDir, name)
		if old, err := os.ReadFile(path); err != nil || string(old) != content {
			if err := os.WriteFile(path, []byte(content), 0o644); err == nil {
				changed = true
			}
		}
		// 本人目录属主同步,PHP 以本人身份能写站点文件
		ensureOrdinaryOwnership(filepath.Join(s.Cfg.WWWRoot, u.Username), uid, nil)
	}
	if entries, err := os.ReadDir(poolsDir); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "user-") && !want[e.Name()] {
				_ = os.Remove(filepath.Join(poolsDir, e.Name()))
				changed = true
			}
		}
	}
	// 主配置确保 include pools.d(已有用户配置只追加一行,不覆盖)
	if raw, err := os.ReadFile(inst.configPath); err == nil {
		include := "include=" + filepath.Join(poolsDir, "*.conf")
		if !strings.Contains(string(raw), include) {
			if f, err := os.OpenFile(inst.configPath, os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
				_, _ = f.WriteString("\n; litepanel: 每普通用户专属 pool\n" + include + "\n")
				_ = f.Close()
				changed = true
			}
		}
	}
	return changed
}

// AddrFor 站点的 FastCGI 监听地址(Caddyfile php_fastcgi 指向):
// php 站点 → unix/<socket>;phpVersion 空 → 默认运行环境的 minor;
// 无任何 ready php 运行环境 → 返回旧默认占位 127.0.0.1:9000(实例起不来);
// 非 php 站点同样返回占位(不应被使用)。
func (s *PHPFPMService) AddrFor(site *model.Site) string {
	if site == nil || site.Type != model.SiteTypePHP {
		return phpFPMDefaultAddr
	}
	minor := s.MinorFor(site)
	if minor == "" {
		return phpFPMDefaultAddr
	}
	inst := s.instance(minor)
	// 普通用户站点走本人 pool(本人身份运行);管理员/系统站点走 www 池
	if os.Geteuid() == 0 && site.UserID != 0 && s.DB != nil {
		var owner model.User
		if err := s.DB.First(&owner, site.UserID).Error; err == nil && owner.Role != model.RoleAdmin {
			return "unix/" + inst.userSocketPath(site.UserID)
		}
	}
	return "unix/" + inst.socketPath
}

// MinorFor 站点使用的 minor:phpVersion 非空原样返回(不校验安装),
// 空 → 默认运行环境的 minor;非 php 站点或无 ready 运行环境 → 空串。
func (s *PHPFPMService) MinorFor(site *model.Site) string {
	if site == nil || site.Type != model.SiteTypePHP {
		return ""
	}
	if site.PHPVersion != "" {
		return site.PHPVersion
	}
	return s.DefaultMinor()
}

// IsRunning minor 实例是否在运行(内存句柄判定)。
func (s *PHPFPMService) IsRunning(minor string) bool {
	s.mu.Lock()
	inst := s.instances[minor]
	s.mu.Unlock()
	return inst != nil && inst.isRunning()
}

// EnsureRunning 拉起 minor 实例(已在运行时幂等);无该 minor 的可用二进制 →
// 400「PHP x.y 未安装或未就绪」。
func (s *PHPFPMService) EnsureRunning(minor string) error {
	bin, err := s.binPathForMinor(minor)
	if err != nil {
		return err
	}
	inst := s.instance(minor)
	if err := inst.ensureConfig(); err != nil {
		return err
	}
	if s.syncUserPools(inst) && inst.isRunning() {
		// pool 配置变化需重启实例生效(新用户/用户删除)
		_ = inst.stop()
	}
	return inst.start(bin)
}

// Operate 实例生命周期:start/stop/restart;stop 对未运行实例幂等(不要求已安装)。
func (s *PHPFPMService) Operate(minor, operation string) error {
	switch operation {
	case "start":
		return s.EnsureRunning(minor)
	case "stop":
		return s.Stop(minor)
	case "restart":
		if err := s.Stop(minor); err != nil {
			return err
		}
		return s.EnsureRunning(minor)
	default:
		return Errf(400, "不支持的操作: %s", operation)
	}
}

// Stop 停止 minor 实例;无实例/未运行时幂等。
func (s *PHPFPMService) Stop(minor string) error {
	s.mu.Lock()
	inst := s.instances[minor]
	s.mu.Unlock()
	if inst == nil {
		return nil
	}
	return inst.stop()
}

// StopAll 停止全部运行中的实例(面板退出清理)。
func (s *PHPFPMService) StopAll() {
	s.mu.Lock()
	insts := make([]*phpFPMInstance, 0, len(s.instances))
	for _, inst := range s.instances {
		insts = append(insts, inst)
	}
	s.mu.Unlock()
	for _, inst := range insts {
		if err := inst.stop(); err != nil {
			log.Printf("[litepanel] 停止 php-fpm(%s) 失败: %v", inst.minor, err)
		}
	}
}

// StatusAll 全部已装(ready php 运行环境)minor 的实例状态;minor 升序,无则空数组。
func (s *PHPFPMService) StatusAll() []PHPFPMStatus {
	rts := s.readyPHPRuntimes()
	seen := map[string]bool{}
	minors := make([]string, 0, len(rts))
	for i := range rts {
		minor := MajorMinor(rts[i].Version)
		if !seen[minor] {
			seen[minor] = true
			minors = append(minors, minor)
		}
	}
	sort.Strings(minors)
	out := make([]PHPFPMStatus, 0, len(minors))
	for _, minor := range minors {
		st := PHPFPMStatus{
			Version:    minor,
			Running:    s.IsRunning(minor),
			ListenAddr: "unix/" + s.instance(minor).socketPath,
			ConfigPath: s.instance(minor).configPath,
		}
		if rt := s.runtimeForMinor(minor); rt != nil && rt.InstallPath != "" {
			st.BinaryPath = filepath.Join(rt.InstallPath, "bin", "php-fpm")
			if info, err := os.Stat(st.BinaryPath); err == nil && !info.IsDir() {
				st.Installed = true
			}
		}
		out = append(out, st)
	}
	return out
}

// LogPath minor 实例的 php-fpm 日志文件路径(API 层读取用)。
func (s *PHPFPMService) LogPath(minor string) string { return s.instance(minor).logPath }

// SlowLogPath minor 实例的慢请求日志路径(request_slowlog_timeout 触发时写入)。
func (s *PHPFPMService) SlowLogPath(minor string) string { return s.instance(minor).slowLogPath }

// ConfigPath minor 实例的 php-fpm 配置文件路径。
func (s *PHPFPMService) ConfigPath(minor string) string { return s.instance(minor).configPath }

// FPMConfigRaw 读取 minor 实例的 php-fpm.conf(缺失时先按引导模板落盘再返回)。
func (s *PHPFPMService) FPMConfigRaw(minor string) (string, error) {
	if !ValidMinor(minor) {
		return "", Errf(400, "PHP 版本不合法: %s", minor)
	}
	inst := s.instance(minor)
	if err := inst.ensureConfig(); err != nil {
		return "", err
	}
	data, err := os.ReadFile(inst.configPath)
	if err != nil {
		return "", Errf(500, "读取 php-fpm 配置失败: %v", err)
	}
	return string(data), nil
}

// UpdateFPMConfig 测试并写入 minor 实例的 php-fpm.conf:先写临时文件执行
// <fpmBin> --test,测试失败 → 400 附测试输出;通过后写入正式路径,
// 该实例运行中则只重启它。返回是否触发重启。
func (s *PHPFPMService) UpdateFPMConfig(minor, raw string) (bool, error) {
	if !ValidMinor(minor) {
		return false, Errf(400, "PHP 版本不合法: %s", minor)
	}
	bin, err := s.binPathForMinor(minor)
	if err != nil {
		return false, err
	}
	tmpFile, err := os.CreateTemp("", "litepanel-fpm-test-*.conf")
	if err != nil {
		return false, Errf(500, "创建临时文件失败: %v", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)
	if _, err := tmpFile.WriteString(raw); err != nil {
		tmpFile.Close()
		return false, Errf(500, "写临时配置失败: %v", err)
	}
	tmpFile.Close()

	var out bytes.Buffer
	cmd := exec.Command(bin, "--test", "--fpm-config", tmpPath)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(out.String())
		if detail == "" {
			detail = err.Error()
		}
		return false, Errf(400, "php-fpm 配置测试失败: %s", detail)
	}
	inst := s.instance(minor)
	if err := os.MkdirAll(inst.dir, 0o755); err != nil {
		return false, Errf(500, "创建 php-fpm 目录失败: %v", err)
	}
	if err := os.WriteFile(inst.configPath, []byte(raw), 0o644); err != nil {
		return false, Errf(500, "写入 php-fpm 配置失败: %v", err)
	}
	if s.IsRunning(minor) {
		if err := s.Operate(minor, "restart"); err != nil {
			return false, Errf(500, "配置已写入,但重启 php-fpm 失败: %v", err)
		}
		return true, nil
	}
	return false, nil
}

// phpFPMUserGroup 取 php-fpm pool 的 user/group:
//   - 面板非 root 运行 → 当前用户/组(worker 与面板同身份,可写站点文件);
//   - 面板以 root 运行 → 挑非特权用户(php-fpm 拒绝 root worker,"please specify
//     user and group other than root"),优先 www-data(Debian 系标配),回退 nobody。
func phpFPMUserGroup() (string, string) {
	usr, err := user.Current()
	if err == nil && usr.Username != "" && usr.Uid != "0" {
		gname := usr.Username
		if g, err := user.LookupGroupId(usr.Gid); err == nil && g.Name != "" {
			gname = g.Name
		}
		return usr.Username, gname
	}
	for _, name := range []string{"www-data", "nobody"} {
		if u, err := user.Lookup(name); err == nil {
			gname := name
			if g, err := user.LookupGroupId(u.Gid); err == nil && g.Name != "" {
				gname = g.Name
			}
			return u.Username, gname
		}
	}
	return "nobody", "nogroup"
}

// Recover 面板启动恢复:enabled 的 php 站点 distinct phpVersion(空按默认 minor 归并)
// 逐个拉起;失败仅记日志。
func (s *PHPFPMService) Recover() {
	var sites []model.Site
	if err := s.DB.Where("enabled = ? AND type = ?", true, model.SiteTypePHP).Find(&sites).Error; err != nil {
		return
	}
	if len(sites) == 0 {
		return
	}
	def := s.DefaultMinor()
	seen := map[string]bool{}
	for i := range sites {
		minor := sites[i].PHPVersion
		if minor == "" {
			minor = def
		}
		if minor == "" || seen[minor] {
			continue
		}
		seen[minor] = true
		if err := s.EnsureRunning(minor); err != nil {
			log.Printf("[litepanel] 自动拉起 php-fpm(%s) 失败: %v", minor, err)
		}
	}
}

// BackfillSiteVersions v0.16 一次性回填:存量 type=php 且 phpVersion 为空的站点 →
// 当前默认 php 运行环境的 minor。无 ready php 运行环境时本次跳过(不写标记,
// 下次启动重试,兜住升级首启时运行环境恰好 error 的场景);执行后写 Setting
// phpfpm_multi=v1,仅首次执行。
func (s *PHPFPMService) BackfillSiteVersions() {
	var count int64
	s.DB.Model(&model.Setting{}).Where("key = ?", phpfpmMultiSetting).Count(&count)
	if count > 0 {
		return
	}
	minor := s.DefaultMinor()
	if minor == "" {
		return
	}
	res := s.DB.Model(&model.Site{}).
		Where("type = ? AND (php_version IS NULL OR php_version = '')", model.SiteTypePHP).
		Update("php_version", minor)
	if res.Error != nil {
		log.Printf("[litepanel] 站点 PHP 版本回填失败: %v", res.Error)
		return
	}
	if res.RowsAffected > 0 {
		log.Printf("[litepanel] 已回填 %d 个 PHP 站点的版本为 %s", res.RowsAffected, minor)
	}
	setting := model.Setting{Key: phpfpmMultiSetting, Value: "v1"}
	if err := s.DB.Where("key = ?", phpfpmMultiSetting).Assign(setting).FirstOrCreate(&setting).Error; err != nil {
		log.Printf("[litepanel] 记录 PHP 多实例迁移标记失败: %v", err)
	}
}
