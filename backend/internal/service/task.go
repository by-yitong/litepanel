package service

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"os/exec"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// TaskManager 异步任务执行器:任务落库、goroutine 执行、文件日志、取消。
type TaskManager struct {
	db       *gorm.DB
	dataDir  string
	homeBase string // 用户家目录基址(/home),ExecAs 降权前同步属主用
	mu       sync.Mutex
	active   map[uint]*activeTask
	dedupMu  sync.Mutex // 防重创建:查活跃任务+建任务须原子
}

type activeTask struct {
	cancel   context.CancelFunc
	mu       sync.Mutex
	procs    []*exec.Cmd
	canceled bool
}

// TaskLogger 任务日志写入器,同时作为子进程 stdout/stderr。
type TaskLogger struct {
	mu sync.Mutex
	f  *os.File
}

func (l *TaskLogger) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return len(p), nil
	}
	return l.f.Write(p)
}

// Logf 写入一行面板生成的日志。
func (l *TaskLogger) Logf(format string, a ...any) {
	_, _ = l.Write([]byte(fmt.Sprintf(format+"\n", a...)))
}

func (l *TaskLogger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
}

func newTaskManager(db *gorm.DB, dataDir string) *TaskManager {
	return &TaskManager{db: db, dataDir: dataDir, active: map[uint]*activeTask{}}
}

// LogPath 任务日志文件路径。
func (tm *TaskManager) LogPath(id uint) string {
	return filepath.Join(tm.dataDir, "tasks", fmt.Sprintf("%d.log", id))
}

// Create 创建 pending 状态的任务记录(无发起人快照;计划任务等系统路径使用)。
func (tm *TaskManager) Create(taskType, name, targetType string, targetID *uint) (*model.Task, error) {
	return tm.CreateFor(nil, taskType, name, targetType, targetID)
}

// CreateFor 创建任务并写入发起人快照(v0.5);viewer 为 nil 时用户信息为空。
func (tm *TaskManager) CreateFor(viewer *Viewer, taskType, name, targetType string, targetID *uint) (*model.Task, error) {
	t := &model.Task{
		Type:       taskType,
		Name:       name,
		Status:     model.TaskStatusPending,
		TargetType: targetType,
		TargetID:   targetID,
	}
	if viewer != nil {
		t.UserID = viewer.ID
		t.Username = viewer.Username
	}
	if err := tm.db.Create(t).Error; err != nil {
		return nil, Errf(500, "创建任务失败: %v", err)
	}
	return t, nil
}

// activeTaskStatuses 进行中任务状态(防重/忙碌判定共用)。
var activeTaskStatuses = []string{model.TaskStatusPending, model.TaskStatusQueued, model.TaskStatusRunning}

// FindActiveTask 查同类进行中任务:targetID 非 nil 按 target_id 匹配,否则按任务名匹配
// (Nginx/Docker 等无 target 的组件安装)。无则返回 (nil, nil)。
func (tm *TaskManager) FindActiveTask(taskType, targetType string, targetID *uint, name string) (*model.Task, error) {
	q := tm.db.Model(&model.Task{}).Where("type = ? AND status IN ?", taskType, activeTaskStatuses)
	if targetType != "" {
		q = q.Where("target_type = ?", targetType)
	}
	if targetID != nil {
		q = q.Where("target_id = ?", *targetID)
	} else {
		q = q.Where("name = ?", name)
	}
	var t model.Task
	if err := q.Order("id DESC").First(&t).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, Errf(500, "查询进行中任务失败: %v", err)
	}
	return &t, nil
}

// CreateForDedup 防重创建:已有同类进行中任务时返回已有任务(existed=true),
// 不再重复入队;查+建在 dedupMu 内原子完成,防并发重复点击竞态。
func (tm *TaskManager) CreateForDedup(viewer *Viewer, taskType, name, targetType string, targetID *uint) (task *model.Task, existed bool, err error) {
	tm.dedupMu.Lock()
	defer tm.dedupMu.Unlock()
	existing, err := tm.FindActiveTask(taskType, targetType, targetID, name)
	if err != nil {
		return nil, false, err
	}
	if existing != nil {
		return existing, true, nil
	}
	task, err = tm.CreateFor(viewer, taskType, name, targetType, targetID)
	return task, false, err
}

// Get 查询任务,不存在返回 404。
func (tm *TaskManager) Get(id uint) (*model.Task, error) {
	var t model.Task
	if err := tm.db.First(&t, id).Error; err != nil {
		return nil, Errf(404, "任务不存在")
	}
	return &t, nil
}

// GetFor 按 viewer 归属过滤的任务查询(普通用户访问他人任务按 404 处理)。
func (tm *TaskManager) GetFor(viewer *Viewer, id uint) (*model.Task, error) {
	t, err := tm.Get(id)
	if err != nil {
		return nil, err
	}
	if !canAccess(viewer, t.UserID) {
		return nil, Errf(404, "任务不存在")
	}
	return t, nil
}

// List 分页查询任务(v0.5 按 viewer Scope:普通用户仅自己的任务),status/type 可选过滤,按 id 倒序。
func (tm *TaskManager) List(viewer *Viewer, status, taskType string, page, pageSize int) ([]model.Task, int64, error) {
	query := Scope(tm.db.Model(&model.Task{}), viewer)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if taskType != "" {
		query = query.Where("type = ?", taskType)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, Errf(500, "查询任务失败: %v", err)
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var items []model.Task
	err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	if err != nil {
		return nil, 0, Errf(500, "查询任务失败: %v", err)
	}
	return items, total, nil
}

// Run 启动 goroutine 执行任务 fn,结束时落库最终状态。
func (tm *TaskManager) Run(t *model.Task, fn func(ctx context.Context, log *TaskLogger) error) {
	ctx, cancel := context.WithCancel(context.Background())
	at := &activeTask{cancel: cancel}
	tm.mu.Lock()
	tm.active[t.ID] = at
	tm.mu.Unlock()

	go func() {
		defer func() {
			tm.mu.Lock()
			delete(tm.active, t.ID)
			tm.mu.Unlock()
			cancel()
		}()
		logger := tm.openLog(t.ID)
		defer logger.Close()

		now := time.Now()
		t.Status = model.TaskStatusRunning
		t.StartedAt = &now
		tm.db.Save(t)

		err := tm.runFn(ctx, logger, fn)

		finished := time.Now()
		t.FinishedAt = &finished
		switch {
		case at.isCanceled() || ctx.Err() != nil:
			t.Status = model.TaskStatusCanceled
			t.Error = "已取消"
		case err != nil:
			t.Status = model.TaskStatusFailed
			t.Error = err.Error()
		default:
			t.Status = model.TaskStatusSuccess
			t.Error = ""
		}
		tm.db.Save(t)
	}()
}

// runFn 执行任务函数并捕获 panic。
func (tm *TaskManager) runFn(ctx context.Context, log *TaskLogger, fn func(ctx context.Context, log *TaskLogger) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("任务执行异常: %v", r)
		}
	}()
	return fn(ctx, log)
}

// Exec 在任务上下文中执行外部命令:输出进 log,独立进程组,取消时杀整组。
// 系统级命令(docker pull、运行环境安装等)用此入口,保持面板身份。
func (tm *TaskManager) Exec(ctx context.Context, taskID uint, log io.Writer, dir string, env []string, name string, args ...string) error {
	return tm.exec(ctx, taskID, log, dir, env, nil, name, args...)
}

// ExecAs 执行归属用户的代码(计划任务脚本、依赖命令、venv/依赖安装):
// 普通用户以其映射身份运行,绝不以 root 代跑;管理员保持面板身份。
func (tm *TaskManager) ExecAs(ctx context.Context, taskID uint, log io.Writer, dir string, env []string, ownerID uint, name string, args ...string) error {
	cred, owner := ordinaryCredential(tm.db, ownerID)
	if cred != nil {
		homeBase := tm.homeBase
		if homeBase == "" {
			homeBase = homeBaseOf(nil)
		}
		home := UserHomeDir(homeBase, owner.Username)
		_ = EnsureUserHome(owner, homeBase)
		chownIfOwnHome(homeBase, owner, dir)
		if dir == "" {
			dir = home // 计划任务等默认在家目录执行
		}
		// 环境补 HOME/USER,避免降权进程仍指向 root 家目录
		env = append(append([]string{}, env...), "HOME="+home, "USER="+owner.Username, "LOGNAME="+owner.Username)
	}
	return tm.exec(ctx, taskID, log, dir, env, cred, name, args...)
}

func (tm *TaskManager) exec(ctx context.Context, taskID uint, log io.Writer, dir string, env []string, cred *syscall.Credential, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Credential: cred}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动命令 %s 失败: %w", name, err)
	}
	at := tm.getActive(taskID)
	if at != nil {
		at.addProc(cmd)
		defer at.removeProc(cmd)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	case <-ctx.Done():
		killProcessGroup(cmd)
		<-done
		return ctx.Err()
	}
}

// Cancel 取消任务:仅 pending/queued/running 可取消。
func (tm *TaskManager) Cancel(id uint) (*model.Task, error) {
	return tm.cancel(id)
}

// CancelFor 按 viewer 归属过滤的取消(普通用户仅可取消自己的任务)。
func (tm *TaskManager) CancelFor(viewer *Viewer, id uint) (*model.Task, error) {
	if _, err := tm.GetFor(viewer, id); err != nil {
		return nil, err
	}
	return tm.cancel(id)
}

func (tm *TaskManager) cancel(id uint) (*model.Task, error) {
	t, err := tm.Get(id)
	if err != nil {
		return nil, err
	}
	if t.Status != model.TaskStatusPending && t.Status != model.TaskStatusQueued && t.Status != model.TaskStatusRunning {
		return nil, Errf(400, "任务已结束,无法取消")
	}
	tm.mu.Lock()
	at := tm.active[id]
	tm.mu.Unlock()
	if at == nil {
		now := time.Now()
		t.Status = model.TaskStatusCanceled
		t.Error = "已取消"
		t.FinishedAt = &now
		tm.db.Save(t)
		return t, nil
	}
	at.markCanceled()
	at.killAll()
	at.cancel()
	// 等待执行 goroutine 落库最终状态(最多 3s)
	for i := 0; i < 30; i++ {
		time.Sleep(100 * time.Millisecond)
		if latest, err := tm.Get(id); err == nil {
			if latest.Status == model.TaskStatusCanceled {
				return latest, nil
			}
			if latest.Status != model.TaskStatusPending && latest.Status != model.TaskStatusQueued && latest.Status != model.TaskStatusRunning {
				return latest, nil
			}
			t = latest
		}
	}
	return t, nil
}

// RecoverInterrupted 面板启动时把遗留 pending/queued/running 任务标记失败。
func (tm *TaskManager) RecoverInterrupted() {
	now := time.Now()
	tm.db.Model(&model.Task{}).
		Where("status IN ?", activeTaskStatuses).
		Updates(map[string]any{
			"status":      model.TaskStatusFailed,
			"error":       "面板重启导致任务中断",
			"finished_at": now,
		})
}

func (tm *TaskManager) openLog(id uint) *TaskLogger {
	path := tm.LogPath(id)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return &TaskLogger{}
	}
	return &TaskLogger{f: f}
}

func (tm *TaskManager) getActive(id uint) *activeTask {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.active[id]
}

func (a *activeTask) addProc(cmd *exec.Cmd) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.procs = append(a.procs, cmd)
}

func (a *activeTask) removeProc(cmd *exec.Cmd) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, p := range a.procs {
		if p == cmd {
			a.procs = append(a.procs[:i], a.procs[i+1:]...)
			return
		}
	}
}

func (a *activeTask) markCanceled() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.canceled = true
}

func (a *activeTask) isCanceled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.canceled
}

func (a *activeTask) killAll() {
	a.mu.Lock()
	procs := make([]*exec.Cmd, len(a.procs))
	copy(procs, a.procs)
	a.mu.Unlock()
	for _, cmd := range procs {
		killProcessGroup(cmd)
	}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
