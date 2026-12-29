package service

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// v0.12 守护模式参数(包级 var,测试可覆盖)。
var (
	autoRestartDelay       = 5 * time.Second  // 进程退出后延迟拉起
	autoRestartMinRuntime  = 10 * time.Second // 存活低于该值视为快速失败
	autoRestartFastFailMax = 5                // 连续快速失败上限,达到后停止拉起
)

// LocalManager 托管本地进程模式应用:启动/停止/重启、PID 管理、日志落盘、异常退出监控。
type LocalManager struct {
	db        *gorm.DB
	dataDir   string
	homeBase  string // 用户家目录基址(/home),降权时同步属主
	mu        sync.Mutex
	procs     map[uint]*localProc
	fastFails map[uint]int // v0.12 守护模式连续快速失败计数(进程存活 < autoRestartMinRuntime)
}

type localProc struct {
	cmd      *exec.Cmd
	done     chan struct{}
	stopping bool
}

func newLocalManager(db *gorm.DB, dataDir string) *LocalManager {
	return &LocalManager{db: db, dataDir: dataDir, homeBase: homeBaseOf(nil), procs: map[uint]*localProc{}, fastFails: map[uint]int{}}
}

// AppLogPath 本地应用日志文件路径:归属用户家目录 ~/logs/app-<id>.log;
// 归属未知(系统应用)回退面板数据目录。
func (lm *LocalManager) AppLogPath(app *model.App) string {
	if app != nil && app.UserID != 0 && lm.db != nil {
		var owner model.User
		if err := lm.db.First(&owner, app.UserID).Error; err == nil && safeHomeSegment(owner.Username) {
			return filepath.Join(UserHomeDir(lm.homeBase, owner.Username), "logs", fmt.Sprintf("app-%d.log", app.ID))
		}
	}
	return filepath.Join(lm.dataDir, "apps", fmt.Sprintf("%d", app.ID), "app.log")
}

// IsRunning 应用进程是否在运行。
func (lm *LocalManager) IsRunning(id uint) bool {
	lm.mu.Lock()
	defer lm.mu.Unlock()
	_, ok := lm.procs[id]
	return ok
}

// Start 启动本地应用进程并落库 running 状态。
// 校验与 procs 登记全程持有 lm.mu(原子 check-then-act):防止守护延迟拉起与用户
// 手动 start/restart 撞车时双进程拉起(败者进程脱离监控)。Start 非热路径,可接受。
func (lm *LocalManager) Start(app *model.App) error {
	lm.mu.Lock()
	defer lm.mu.Unlock()
	if _, ok := lm.procs[app.ID]; ok {
		return nil // 已在运行,幂等
	}
	if info, err := os.Stat(app.Workdir); err != nil || !info.IsDir() {
		return Errf(400, "工作目录不存在: %s", app.Workdir)
	}
	pathExtra := ""
	if app.RuntimeID != nil {
		var rt model.Runtime
		if err := lm.db.First(&rt, *app.RuntimeID).Error; err != nil {
			return Errf(400, "运行环境不存在")
		}
		if rt.Status != model.RuntimeStatusReady {
			return Errf(400, "运行环境未就绪: %s %s(%s)", rt.Name, rt.Version, rt.Status)
		}
		pathExtra = filepath.Dir(rt.BinPath) + string(os.PathListSeparator)
	}
	// v0.11 Python 虚拟环境:bin 目录必须已创建(venv),PATH 前置顺序 venv bin 优先于 runtime bin
	venvExtra := ""
	if app.VenvPath != "" {
		venvBin := filepath.Join(app.VenvPath, "bin")
		if info, err := os.Stat(venvBin); err != nil || !info.IsDir() {
			return Errf(400, "虚拟环境不存在,请先创建: %s", app.VenvPath)
		}
		venvExtra = venvBin + string(os.PathListSeparator)
	}
	// v0.12 环境变量文件:不存在 → 400;逐行解析为 KEY=VALUE 切片(优先级低于 app.Env)
	envFileEntries := []string{}
	if app.EnvFile != "" {
		entries, err := parseEnvFile(app.EnvFile)
		if err != nil {
			return err
		}
		envFileEntries = entries
	}
	// 运行身份:普通用户创建的应用强制映射普通身份(100000+用户ID),绝不 root,
	// 且忽略其自设 RunUser(防填 root 提权);管理员创建的保持可配置 RunUser,
	// 未设置时以面板进程用户运行。root 面板下普通身份经 Credential 真降权,
	// 本人目录属主同步交给映射身份保证可写;非 root 面板无法降权,保持面板用户。
	var credential *syscall.Credential
	ownerIsAdmin := true
	if app.UserID != 0 {
		var owner model.User
		if err := lm.db.First(&owner, app.UserID).Error; err == nil {
			ownerIsAdmin = owner.Role == model.RoleAdmin
		}
	}
	if !ownerIsAdmin {
		uid := PanelUID(app.UserID)
		if os.Geteuid() == 0 {
			var owner model.User
			if err := lm.db.First(&owner, app.UserID).Error; err == nil && owner.Username != "" {
				home := UserHomeDir(lm.homeBase, owner.Username)
				_ = EnsureUserHome(&owner, lm.homeBase)
				ensureOrdinaryOwnership(home, uid, nil)
			}
			credential = &syscall.Credential{Uid: uid, Gid: uid}
		}
	} else if app.RunUser != "" {
		u, err := user.Lookup(app.RunUser)
		if err != nil {
			return Errf(400, "运行用户不存在: %s", app.RunUser)
		}
		if os.Geteuid() != 0 {
			return Errf(400, "设置运行用户需要面板以 root 运行")
		}
		uid, err := strconv.ParseUint(u.Uid, 10, 32)
		if err != nil {
			return Errf(500, "解析运行用户 UID 失败: %v", err)
		}
		gid, err := strconv.ParseUint(u.Gid, 10, 32)
		if err != nil {
			return Errf(500, "解析运行用户 GID 失败: %v", err)
		}
		credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
		// 补充组:与 su 语义对齐;查询失败仅降级为主组
		if gids, gerr := u.GroupIds(); gerr == nil {
			for _, g := range gids {
				if gv, perr := strconv.ParseUint(g, 10, 32); perr == nil {
					credential.Groups = append(credential.Groups, uint32(gv))
				}
			}
		}
	}

	logPath := lm.AppLogPath(app)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return Errf(500, "创建应用目录失败: %v", err)
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return Errf(500, "打开日志文件失败: %v", err)
	}

	cmd := exec.Command("/bin/bash", "-c", app.Command)
	cmd.Dir = app.Workdir
	// env 同名变量优先级(后者覆盖前者):系统 < PATH 前置 < envFile < app.Env;
	// 去重保证覆盖语义对所有子进程一致(execve 重复项的读取顺序依 libc 实现而异)
	env := os.Environ()
	if pathExtra != "" || venvExtra != "" {
		env = append(env, "PATH="+venvExtra+pathExtra+os.Getenv("PATH"))
	}
	env = append(env, envFileEntries...)
	for _, e := range app.Env {
		env = append(env, e.Name+"="+e.Value)
	}
	cmd.Env = dedupeEnv(env)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if credential != nil && runtime.GOOS == "linux" {
		cmd.SysProcAttr.Credential = credential
	}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return Errf(500, "进程启动失败: %v", err)
	}

	proc := &localProc{cmd: cmd, done: make(chan struct{})}
	lm.procs[app.ID] = proc

	app.Status = model.AppStatusRunning
	app.Pid = cmd.Process.Pid
	app.Message = ""
	lm.db.Save(app)

	go lm.monitor(app.ID, proc)
	return nil
}

// monitor 等待进程退出:正常退出(主动停止)→ stopped;异常退出 → error + message。
// v0.12 守护模式:非主动退出且应用 AutoRestart=true 时,延迟 autoRestartDelay 后重读该应用
// 最新 DB 行——仅当 auto_restart=true 且 status 为 running/error 时拉起(已删除或被显式停止
// 则不再拉起);连续快速失败(存活 < autoRestartMinRuntime)达 autoRestartFastFailMax 次 →
// 置 error「守护拉起连续失败,已停止自动拉起」并停止拉起,存活达标时计数复位。
func (lm *LocalManager) monitor(appID uint, proc *localProc) {
	startAt := time.Now()
	err := proc.cmd.Wait()
	close(proc.done)

	lm.mu.Lock()
	current, ok := lm.procs[appID]
	stopping := ok && current == proc && proc.stopping
	if ok && current == proc {
		delete(lm.procs, appID)
	}
	lm.mu.Unlock()
	if !ok || current != proc {
		return // Stop 已接管状态落库
	}

	var app model.App
	if err := lm.db.First(&app, appID).Error; err != nil {
		return
	}
	app.Pid = 0
	if stopping {
		app.Status = model.AppStatusStopped
	} else if err != nil {
		app.Status = model.AppStatusError
		app.Message = fmt.Sprintf("进程异常退出: %v", err)
	} else {
		app.Status = model.AppStatusStopped
	}
	lm.db.Save(&app)

	if stopping || !app.AutoRestart {
		return
	}
	// 连续快速失败保护:存活达标复位计数,未达标递增
	lm.mu.Lock()
	if time.Since(startAt) >= autoRestartMinRuntime {
		delete(lm.fastFails, appID)
	} else {
		lm.fastFails[appID]++
	}
	fails := lm.fastFails[appID]
	lm.mu.Unlock()
	if fails >= autoRestartFastFailMax {
		app.Status = model.AppStatusError
		app.Message = "守护拉起连续失败,已停止自动拉起"
		lm.db.Save(&app)
		lm.mu.Lock()
		delete(lm.fastFails, appID)
		lm.mu.Unlock()
		return
	}
	log.Printf("[litepanel] 应用 %d(%s)进程退出(守护模式),%d 秒后自动拉起", appID, app.Name, int(autoRestartDelay.Seconds()))
	time.Sleep(autoRestartDelay)
	// 以 DB 最新行为准:已删除 / 显式置为 stopped / 关闭守护 → 不再拉起
	var latest model.App
	if err := lm.db.First(&latest, appID).Error; err != nil {
		return
	}
	if !latest.AutoRestart || (latest.Status != model.AppStatusRunning && latest.Status != model.AppStatusError) {
		lm.mu.Lock()
		delete(lm.fastFails, appID)
		lm.mu.Unlock()
		return
	}
	if err := lm.Start(&latest); err != nil {
		log.Printf("[litepanel] 应用 %d 守护拉起失败: %v", appID, err)
		// 拉起失败(工作目录/venv/运行环境等问题):落库 error + 原因,不留陈旧 running
		lm.mu.Lock()
		delete(lm.fastFails, appID)
		lm.mu.Unlock()
		var fresh model.App
		if gerr := lm.db.First(&fresh, appID).Error; gerr == nil {
			fresh.Status = model.AppStatusError
			fresh.Pid = 0
			fresh.Message = fmt.Sprintf("守护拉起失败: %v", err)
			lm.db.Save(&fresh)
		}
	}
}

// Stop 停止本地应用:SIGTERM 进程组,10s 未退出则 SIGKILL;未运行时幂等(但仍落库
// stopped:封住守护模式 5s 延迟窗口——monitor 醒来以 DB status∈{running,error} 决定
// 是否拉起,显式停止必须能阻断它)。人为停止同时清理守护拉起的连续快速失败计数(v0.12)。
func (lm *LocalManager) Stop(app *model.App) error {
	lm.mu.Lock()
	proc, ok := lm.procs[app.ID]
	if ok {
		proc.stopping = true
		delete(lm.procs, app.ID)
	}
	delete(lm.fastFails, app.ID)
	lm.mu.Unlock()
	if !ok {
		// 无进程(含守护延迟窗口内):落库 stopped 阻断 pending 的自动拉起(以 DB 最新行为准)
		var latest model.App
		if err := lm.db.First(&latest, app.ID).Error; err == nil &&
			(latest.Status != model.AppStatusStopped || latest.Pid != 0) {
			lm.db.Model(&model.App{}).Where("id = ?", app.ID).
				Updates(map[string]any{"status": model.AppStatusStopped, "pid": 0, "message": ""})
		}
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
	app.Status = model.AppStatusStopped
	app.Pid = 0
	lm.db.Save(app)
	return nil
}

// Restart 重启本地应用。
func (lm *LocalManager) Restart(app *model.App) error {
	if err := lm.Stop(app); err != nil {
		return err
	}
	return lm.Start(app)
}

// Cleanup 卸载清理:停止进程并删除应用日志与旧 dataDir/apps/<id>。
func (lm *LocalManager) Cleanup(app *model.App) error {
	if err := lm.Stop(app); err != nil {
		return err
	}
	_ = os.Remove(lm.AppLogPath(app))
	return os.RemoveAll(filepath.Join(lm.dataDir, "apps", fmt.Sprintf("%d", app.ID)))
}

// Recover 面板启动恢复:mode=local 且 status=running 的应用,autostart 重新拉起,否则标记 stopped。
// 面板异常退出遗留的孤儿进程(记录 pid 仍存活且 cmdline 匹配)先杀进程组再拉起,避免重复进程。
func (lm *LocalManager) Recover() {
	var apps []model.App
	lm.db.Where("mode = ? AND status = ?", model.AppModeLocal, model.AppStatusRunning).Find(&apps)
	for i := range apps {
		app := &apps[i]
		lm.killOrphan(app)
		if app.Autostart {
			if err := lm.Start(app); err != nil {
				app.Status = model.AppStatusError
				app.Message = fmt.Sprintf("自动拉起失败: %v", err)
				lm.db.Save(app)
			}
		} else {
			app.Status = model.AppStatusStopped
			app.Pid = 0
			lm.db.Save(app)
		}
	}
}

// killOrphan 若记录的 pid 仍存活且 cmdline 含应用命令,视为上次异常退出的孤儿,杀其进程组。
func (lm *LocalManager) killOrphan(app *model.App) {
	if app.Pid <= 0 {
		return
	}
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", app.Pid))
	if err != nil {
		return // 进程已不存在
	}
	sig := app.Command
	if i := strings.IndexAny(sig, " \t;|&"); i > 0 {
		sig = sig[:i]
	}
	if sig != "" && !strings.Contains(string(cmdline), sig) {
		return // pid 已被其他进程复用,不动
	}
	_ = syscall.Kill(-app.Pid, syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
}

// StopAll 面板退出时停止全部本地应用进程,防止孤儿进程。
func (lm *LocalManager) StopAll() {
	lm.mu.Lock()
	ids := make([]uint, 0, len(lm.procs))
	for id := range lm.procs {
		ids = append(ids, id)
	}
	lm.mu.Unlock()
	for _, id := range ids {
		var app model.App
		if err := lm.db.First(&app, id).Error; err == nil {
			_ = lm.Stop(&app)
		}
	}
}

// parseEnvFile 解析 KEY=VALUE 格式环境文件(v0.12;纯 Go 实现,不经 shell source,防注入):
// 每行 TrimSpace 后空行与 # 开头注释行跳过;无 "=" 的行 → 400「环境文件格式错误」;
// 键两侧空白去除且须匹配 ^[A-Za-z_][A-Za-z0-9_]*$(拒绝 export FOO、空键等);
// 值 TrimSpace 后可被成对单/双引号包裹(剥离,保留引号内原样);
// 文件不存在 → 400「环境文件不存在」。返回 "KEY=VALUE" 切片,可直接追加进进程环境。
func parseEnvFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, Errf(400, "环境文件不存在: %s", path)
	}
	validKey := regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	out := []string{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.IndexByte(line, '=')
		if i < 0 {
			return nil, Errf(400, "环境文件格式错误: %s", line)
		}
		key := strings.TrimSpace(line[:i])
		if !validKey.MatchString(key) {
			return nil, Errf(400, "环境文件格式错误(键名不合法): %s", line)
		}
		val := strings.TrimSpace(line[i+1:])
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		out = append(out, key+"="+val)
	}
	return out, nil
}

// dedupeEnv 环境去重:同名变量保留最后一次出现的值与位置,保证「后者覆盖前者」的
// 注入优先级对所有子进程一致(shell 与非 shell 子程序对 execve 重复项的读取顺序不同)。
func dedupeEnv(env []string) []string {
	keyOf := func(e string) string {
		if i := strings.IndexByte(e, '='); i >= 0 {
			return e[:i]
		}
		return e
	}
	last := make(map[string]int, len(env))
	for i, e := range env {
		last[keyOf(e)] = i
	}
	out := make([]string, 0, len(last))
	for i, e := range env {
		if last[keyOf(e)] == i {
			out = append(out, e)
		}
	}
	return out
}
