package service

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// phpFPMDefaultAddr php-fpm 默认 FastCGI 监听地址(LITEPANEL_PHP_FPM_ADDR 可覆盖)。
const phpFPMDefaultAddr = "127.0.0.1:9000"

// PHPFPMStatus /api/v1/websites/php-fpm/status 载荷。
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

// PHPFPMService php-fpm 进程托管:最小配置生成、启停、状态查询。
// 二进制来自运行环境体系内 ready 状态的 php 安装(installPHP 落位的 bin/php-fpm)。
type PHPFPMService struct {
	DB         *gorm.DB
	Cfg        *config.Config
	dir        string
	configPath string
	logPath    string
	listenAddr string
	mu         sync.Mutex
	proc       *phpFPMProc
}

func newPHPFPMService(db *gorm.DB, cfg *config.Config) *PHPFPMService {
	addr := os.Getenv("LITEPANEL_PHP_FPM_ADDR")
	if addr == "" {
		addr = phpFPMDefaultAddr
	}
	dir := filepath.Join(cfg.DataDir, "php-fpm")
	return &PHPFPMService{
		DB:         db,
		Cfg:        cfg,
		dir:        dir,
		configPath: filepath.Join(dir, "php-fpm.conf"),
		logPath:    filepath.Join(dir, "php-fpm.log"),
		listenAddr: addr,
	}
}

// ListenAddr FastCGI 监听地址(Caddyfile php_fastcgi 指向该地址)。
func (s *PHPFPMService) ListenAddr() string { return s.listenAddr }

// LogPath php-fpm 日志文件路径(API 层读取用)。
func (s *PHPFPMService) LogPath() string { return s.logPath }

// SlowLogPath 慢请求日志路径(request_slowlog_timeout 触发时写入)。
func (s *PHPFPMService) SlowLogPath() string { return filepath.Join(s.dir, "slow.log") }

// ConfigPath php-fpm 配置文件路径。
func (s *PHPFPMService) ConfigPath() string { return s.configPath }

// currentRuntime 当前生效的 php 运行环境记录:优先 is_default,其次 id 最小;无则 nil。
func (s *PHPFPMService) currentRuntime() *model.Runtime {
	var rts []model.Runtime
	err := s.DB.Where("name = ? AND status = ?", "php", model.RuntimeStatusReady).
		Order("is_default DESC, id ASC").Find(&rts).Error
	if err != nil || len(rts) == 0 {
		return nil
	}
	return &rts[0]
}

// BinPath 当前使用的 php-fpm 二进制路径(<InstallPath>/bin/php-fpm);无 ready 版本返回空串。
func (s *PHPFPMService) BinPath() string {
	rt := s.currentRuntime()
	if rt == nil || rt.InstallPath == "" {
		return ""
	}
	return filepath.Join(rt.InstallPath, "bin", "php-fpm")
}

// IsInstalled php-fpm 二进制是否已落盘(存在 ready 的 php 运行环境且文件存在)。
func (s *PHPFPMService) IsInstalled() bool {
	bin := s.BinPath()
	if bin == "" {
		return false
	}
	info, err := os.Stat(bin)
	return err == nil && !info.IsDir()
}

// IsRunning php-fpm 进程是否在运行(内存句柄判定)。
func (s *PHPFPMService) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc != nil
}

// Status php-fpm 当前状态(version 取 DB 记录,不执行子进程)。
func (s *PHPFPMService) Status() PHPFPMStatus {
	bin := s.BinPath()
	installed := false
	version := ""
	if bin != "" {
		if info, err := os.Stat(bin); err == nil && !info.IsDir() {
			installed = true
		}
		if rt := s.currentRuntime(); rt != nil {
			version = rt.Version
		}
	}
	return PHPFPMStatus{
		Installed:  installed,
		Version:    version,
		Running:    s.IsRunning(),
		ListenAddr: s.listenAddr,
		BinaryPath: bin,
		ConfigPath: s.configPath,
	}
}

// writeConfig 生成并写入引导用最小 php-fpm.conf;worker 以面板当前用户运行。
// user/group 必须显式写出:php-fpm 8.x 起缺省不再回退当前用户,会直接
// "user has not been defined" 初始化失败(实测 php-fpm 8.4)。
// [global] 段含慢日志(slow.log,request_slowlog_timeout=3s);仅应在配置缺失时
// 经 ensureConfig 调用,不覆盖已有配置(可能含用户经 API 的修改)。
func (s *PHPFPMService) writeConfig() error {
	uname, gname := phpFPMUserGroup()
	content := fmt.Sprintf(`[global]
pid = %s
error_log = %s
daemonize = no
slowlog = %s
request_slowlog_timeout = 3

[www]
user = %s
group = %s
listen = %s
pm = dynamic
pm.max_children = 8
pm.start_servers = 2
pm.min_spare_servers = 1
pm.max_spare_servers = 4
`, filepath.Join(s.dir, "php-fpm.pid"), s.logPath, s.SlowLogPath(), uname, gname, s.listenAddr)
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return Errf(500, "创建 php-fpm 目录失败: %v", err)
	}
	if err := os.WriteFile(s.configPath, []byte(content), 0o644); err != nil {
		return Errf(500, "写入 php-fpm 配置失败: %v", err)
	}
	return nil
}

// ensureConfig 配置文件缺失时按引导模板落盘;已有配置(含用户经 API 的修改)不覆盖。
// 已有站点的旧配置(无 slowlog 行)不强制迁移,需要慢日志时可经
// GET /runtimes/:id/php/fpm-config 取引导模板后重新保存。
func (s *PHPFPMService) ensureConfig() error {
	if _, err := os.Stat(s.configPath); err == nil {
		return nil
	}
	return s.writeConfig()
}

// FPMConfigRaw 读取 php-fpm.conf(缺失时先按引导模板落盘再返回)。
func (s *PHPFPMService) FPMConfigRaw() (string, error) {
	if err := s.ensureConfig(); err != nil {
		return "", err
	}
	data, err := os.ReadFile(s.configPath)
	if err != nil {
		return "", Errf(500, "读取 php-fpm 配置失败: %v", err)
	}
	return string(data), nil
}

// UpdateFPMConfig 测试并写入 php-fpm.conf:先写临时文件执行 <fpmBin> --test,
// 测试失败 → 400 附测试输出;通过后写入正式路径,fpm 运行中则自动重启。
// 返回是否触发重启。
func (s *PHPFPMService) UpdateFPMConfig(raw string) (bool, error) {
	bin := s.BinPath()
	if bin == "" {
		return false, Errf(400, "PHP 运行环境未安装")
	}
	if info, err := os.Stat(bin); err != nil || info.IsDir() {
		return false, Errf(400, "PHP 运行环境未安装")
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
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return false, Errf(500, "创建 php-fpm 目录失败: %v", err)
	}
	if err := os.WriteFile(s.configPath, []byte(raw), 0o644); err != nil {
		return false, Errf(500, "写入 php-fpm 配置失败: %v", err)
	}
	if s.IsRunning() {
		if err := s.Operate("restart"); err != nil {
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

// Operate php-fpm 生命周期:start/stop/restart。
func (s *PHPFPMService) Operate(operation string) error {
	switch operation {
	case "start":
		return s.Start()
	case "stop":
		return s.Stop()
	case "restart":
		if err := s.Stop(); err != nil {
			return err
		}
		return s.Start()
	default:
		return Errf(400, "不支持的操作: %s", operation)
	}
}

// Start 启动 php-fpm 子进程(配置缺失时先落盘引导配置;已在运行时幂等)。
func (s *PHPFPMService) Start() error {
	// BinPath 只取一次,避免两次 DB 查询间状态变化
	bin := s.BinPath()
	if bin == "" {
		return Errf(400, "PHP 运行环境未安装")
	}
	if info, err := os.Stat(bin); err != nil || info.IsDir() {
		return Errf(400, "PHP 运行环境未安装")
	}
	if err := s.ensureConfig(); err != nil {
		return err
	}
	if s.IsRunning() {
		return nil
	}
	logFile, err := os.OpenFile(s.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return Errf(500, "打开 php-fpm 日志文件失败: %v", err)
	}
	cmd := exec.Command(bin, "--nodaemonize", "--fpm-config", s.configPath)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return Errf(500, "php-fpm 启动失败: %v", err)
	}
	proc := &phpFPMProc{cmd: cmd, done: make(chan struct{})}
	s.mu.Lock()
	s.proc = proc
	s.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		close(proc.done)
		s.mu.Lock()
		if s.proc == proc {
			s.proc = nil
		}
		s.mu.Unlock()
		logFile.Close()
	}()
	return nil
}

// Stop 停止 php-fpm:SIGTERM 进程组,10s 未退出 SIGKILL;未运行时幂等。
func (s *PHPFPMService) Stop() error {
	s.mu.Lock()
	proc := s.proc
	s.proc = nil
	s.mu.Unlock()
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

// Recover 面板启动恢复:已安装且存在 enabled 的 php 站点则自动拉起。
func (s *PHPFPMService) Recover() {
	if !s.IsInstalled() {
		return
	}
	var count int64
	s.DB.Model(&model.Site{}).Where("enabled = ? AND type = ?", true, model.SiteTypePHP).Count(&count)
	if count == 0 {
		return
	}
	if err := s.Start(); err != nil {
		log.Printf("[litepanel] 自动拉起 php-fpm 失败: %v", err)
	}
}
