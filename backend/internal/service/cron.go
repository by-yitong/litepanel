package service

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// CronService 计划任务:5 字段 cron 调度(20s tick,漏跑不补、运行中不重入),
// 执行复用任务中心 TaskManager。
type CronService struct {
	db      *gorm.DB
	dataDir string
	tasks   *TaskManager
	client  *http.Client

	mu      sync.Mutex
	scheds  map[uint]*CronSchedule // enabled 任务的表达式解析结果
	nextAt  map[uint]time.Time     // jobID -> 下次触发时间(仅 enabled 任务)
	running map[uint]bool          // 正在执行中的 job(不重入标记)
}

// NewCronService 构造并立即启动调度 goroutine(20s tick);面板退出随进程结束。
func NewCronService(db *gorm.DB, dataDir string, tasks *TaskManager) *CronService {
	s := &CronService{
		db:      db,
		dataDir: dataDir,
		tasks:   tasks,
		client:  &http.Client{Timeout: 30 * time.Second},
		scheds:  map[uint]*CronSchedule{},
		nextAt:  map[uint]time.Time{},
		running: map[uint]bool{},
	}
	// 面板重启恢复:上次执行中被打断的任务标记失败(与 TaskManager.RecoverInterrupted 同策略),
	// 避免 last_status 永久停留在 running 导致前端无限轮询。
	s.db.Model(&model.CronJob{}).
		Where("last_status = ?", "running").
		Updates(map[string]any{"last_status": "failed"})
	s.cronReload()
	go s.cronLoop()
	return s
}

// NextRunAt 任务下次触发时间;禁用或表达式不可解析时返回 nil。
func (s *CronService) NextRunAt(id uint) *time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at, ok := s.nextAt[id]; ok && !at.IsZero() {
		return &at
	}
	return nil
}

// List 按当前用户返回计划任务(admin 全量,普通用户仅自己的;按 id 正序),并填充归属用户名。
func (s *CronService) List(viewer *Viewer) ([]model.CronJob, error) {
	var jobs []model.CronJob
	if err := Scope(s.db, viewer).Order("id ASC").Find(&jobs).Error; err != nil {
		return nil, Errf(500, "查询计划任务失败: %v", err)
	}
	cronFillOwners(s.db, jobs)
	return jobs, nil
}

// GetFor 按 id 查询任务并做归属校验(普通用户访问他人任务 → 404)。
func (s *CronService) GetFor(viewer *Viewer, id uint) (*model.CronJob, error) {
	var job model.CronJob
	if err := Scope(s.db, viewer).First(&job, id).Error; err != nil {
		return nil, Errf(404, "计划任务不存在")
	}
	return &job, nil
}

// cronFillOwners 批量填充 OwnerUsername(避免 N+1)。
func cronFillOwners(db *gorm.DB, jobs []model.CronJob) {
	ids := make([]uint, 0, len(jobs))
	for i := range jobs {
		ids = append(ids, jobs[i].UserID)
	}
	for id, name := range usernamesByIDs(db, ids) {
		for i := range jobs {
			if jobs[i].UserID == id {
				jobs[i].OwnerUsername = name
			}
		}
	}
}

// Create 校验并新建计划任务(归属 viewer),成功后立即纳入调度。
func (s *CronService) Create(viewer *Viewer, name, spec, typ, command string, enabled bool) (*model.CronJob, error) {
	if _, err := cronValidateInput(name, spec, typ, command); err != nil {
		return nil, err
	}
	uid := uint(0)
	if viewer != nil {
		uid = viewer.ID
	}
	var dup int64
	s.db.Model(&model.CronJob{}).Where("name = ? AND user_id = ?", name, uid).Count(&dup)
	if dup > 0 {
		return nil, Errf(400, "任务名称已存在: %s", name)
	}
	job := &model.CronJob{UserID: uid, Name: name, Spec: spec, Type: typ, Command: command, Enabled: enabled}
	if err := s.db.Create(job).Error; err != nil {
		return nil, Errf(500, "创建计划任务失败: %v", err)
	}
	s.cronRefresh(job.ID)
	return job, nil
}

// Update 全量更新任务定义并立即刷新调度。
func (s *CronService) Update(id uint, name, spec, typ, command string, enabled bool) (*model.CronJob, error) {
	job, err := s.cronGet(id)
	if err != nil {
		return nil, err
	}
	if _, err := cronValidateInput(name, spec, typ, command); err != nil {
		return nil, err
	}
	var dup int64
	s.db.Model(&model.CronJob{}).Where("name = ? AND user_id = ? AND id <> ?", name, job.UserID, id).Count(&dup)
	if dup > 0 {
		return nil, Errf(400, "任务名称已存在: %s", name)
	}
	job.Name, job.Spec, job.Type, job.Command, job.Enabled = name, spec, typ, command, enabled
	if err := s.db.Save(job).Error; err != nil {
		return nil, Errf(500, "保存计划任务失败: %v", err)
	}
	s.cronRefresh(id)
	return job, nil
}

// Delete 删除任务定义(历史 Task 记录保留)。
func (s *CronService) Delete(id uint) error {
	if _, err := s.cronGet(id); err != nil {
		return err
	}
	if err := s.db.Delete(&model.CronJob{}, id).Error; err != nil {
		return Errf(500, "删除计划任务失败: %v", err)
	}
	s.cronRefresh(id) // job 已不存在 → 调度表移除
	return nil
}

// SetEnabled 启停任务并立即刷新调度。
func (s *CronService) SetEnabled(id uint, enabled bool) (*model.CronJob, error) {
	job, err := s.cronGet(id)
	if err != nil {
		return nil, err
	}
	if err := s.db.Model(job).Update("enabled", enabled).Error; err != nil {
		return nil, Errf(500, "更新计划任务失败: %v", err)
	}
	job.Enabled = enabled
	s.cronRefresh(id)
	return job, nil
}

// RunNow 立即执行任务(忽略 enabled);同一任务上一次执行未结束时返回 400。
func (s *CronService) RunNow(id uint) (uint, error) {
	job, err := s.cronGet(id)
	if err != nil {
		return 0, err
	}
	if !s.cronMarkRunning(job.ID) {
		return 0, Errf(400, "上一次执行尚未结束")
	}
	task, err := s.tasks.CreateFor(s.cronOwner(job), model.TaskTypeCron, "计划任务: "+job.Name, model.TaskTypeCron, &job.ID)
	if err != nil {
		s.cronClearRunning(job.ID)
		return 0, err
	}
	now := time.Now()
	if err := s.db.Model(&model.CronJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"last_run_at":  now,
		"last_status":  model.TaskStatusRunning,
		"last_task_id": task.ID,
	}).Error; err != nil {
		log.Printf("[litepanel][cron] 更新任务执行状态失败 job=%d: %v", job.ID, err)
	}
	s.tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		err := s.cronExec(ctx, task, log, job)
		s.cronFinish(job.ID, task.ID, ctx, err)
		return err
	})
	return task.ID, nil
}

// ListRuns 最近 20 条执行记录(Task 按 targetType=cron + targetId 过滤,id 倒序)。
func (s *CronService) ListRuns(id uint) ([]model.Task, error) {
	if _, err := s.cronGet(id); err != nil {
		return nil, err
	}
	var tasks []model.Task
	if err := s.db.Where("target_type = ? AND target_id = ?", model.TaskTypeCron, id).
		Order("id DESC").Limit(20).Find(&tasks).Error; err != nil {
		return nil, Errf(500, "查询执行记录失败: %v", err)
	}
	return tasks, nil
}

// ValidateSpec 校验表达式并返回接下来 3 次触发时间;非法时返回 400 错误。
func (s *CronService) ValidateSpec(spec string) ([]time.Time, error) {
	sched, err := ParseCronSpec(spec)
	if err != nil {
		return nil, err
	}
	runs := []time.Time{}
	t := time.Now()
	for len(runs) < 3 {
		t = sched.Next(t)
		if t.IsZero() {
			break
		}
		runs = append(runs, t)
	}
	return runs, nil
}

// ---------- 调度内部实现 ----------

// cronLoop 20s tick 主循环。
func (s *CronService) cronLoop() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.cronTick()
	}
}

// cronTick 触发所有到点任务,然后全量重算 enabled 任务的下次时间(漏跑不补)。
func (s *CronService) cronTick() {
	now := time.Now()
	s.mu.Lock()
	due := make([]uint, 0, 4)
	for id, at := range s.nextAt {
		if !at.After(now) {
			due = append(due, id)
		}
	}
	s.mu.Unlock()
	for _, id := range due {
		if _, err := s.RunNow(id); err != nil {
			log.Printf("[litepanel][cron] 触发计划任务 %d 失败: %v", id, err)
		}
	}
	s.cronReload()
}

// cronReload 从数据库全量重建调度表(仅 enabled 且表达式可解析的任务;脏数据跳过)。
func (s *CronService) cronReload() {
	var jobs []model.CronJob
	if err := s.db.Find(&jobs).Error; err != nil {
		log.Printf("[litepanel][cron] 加载计划任务失败: %v", err)
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scheds = map[uint]*CronSchedule{}
	s.nextAt = map[uint]time.Time{}
	for i := range jobs {
		if !jobs[i].Enabled {
			continue
		}
		sched, err := ParseCronSpec(jobs[i].Spec)
		if err != nil {
			continue
		}
		s.scheds[jobs[i].ID] = sched
		s.nextAt[jobs[i].ID] = sched.Next(now)
	}
}

// cronRefresh CRUD 后同步刷新单条调度,使更新/启停立即生效。
func (s *CronService) cronRefresh(id uint) {
	var job model.CronJob
	err := s.db.First(&job, id).Error
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.scheds, id)
	delete(s.nextAt, id)
	if err != nil || !job.Enabled {
		return
	}
	sched, perr := ParseCronSpec(job.Spec)
	if perr != nil {
		return
	}
	s.scheds[id] = sched
	s.nextAt[id] = sched.Next(time.Now())
}

// cronExec 按任务类型执行:shell 写脚本后经 TaskManager 运行 bash;url 发起 30s 超时 GET。
func (s *CronService) cronExec(ctx context.Context, task *model.Task, log *TaskLogger, job *model.CronJob) error {
	switch job.Type {
	case model.CronTypeShell:
		return s.cronExecShell(ctx, task, log, job)
	case model.CronTypeURL:
		return s.cronExecURL(ctx, log, job)
	default:
		return Errf(500, "未知计划任务类型: %s", job.Type)
	}
}

func (s *CronService) cronExecShell(ctx context.Context, task *model.Task, log *TaskLogger, job *model.CronJob) error {
	dir := filepath.Join(s.dataDir, "crons")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Errf(500, "创建脚本目录失败: %v", err)
	}
	path := filepath.Join(dir, fmt.Sprintf("%d.sh", job.ID))
	if err := os.WriteFile(path, []byte(job.Command), 0o755); err != nil {
		return Errf(500, "写入脚本失败: %v", err)
	}
	log.Logf("执行脚本: bash %s", path)
	return s.tasks.ExecAs(ctx, task.ID, log, "", nil, job.UserID, "bash", path)
}

func (s *CronService) cronExecURL(ctx context.Context, log *TaskLogger, job *model.CronJob) error {
	log.Logf("请求 URL: %s", job.Command)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, job.Command, nil)
	if err != nil {
		return Errf(400, "URL 非法: %v", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	log.Logf("HTTP 状态码: %d", resp.StatusCode)
	if len(body) > 0 {
		log.Logf("响应内容(前 1KB):\n%s", body)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP 状态码 %d", resp.StatusCode)
	}
	return nil
}

// cronFinish 执行结束:更新 LastStatus(success/failed)并解除不重入占用。
func (s *CronService) cronFinish(jobID, taskID uint, ctx context.Context, err error) {
	status := model.TaskStatusSuccess
	if err != nil || ctx.Err() != nil {
		status = model.TaskStatusFailed
	}
	if dbErr := s.db.Model(&model.CronJob{}).Where("id = ?", jobID).Updates(map[string]any{
		"last_status":  status,
		"last_task_id": taskID,
	}).Error; dbErr != nil {
		log.Printf("[litepanel][cron] 更新任务状态失败 job=%d: %v", jobID, dbErr)
	}
	s.cronClearRunning(jobID)
}

// cronOwner 任务的归属用户视图(Task 发起人快照用);用户已删除时仅带 id。
func (s *CronService) cronOwner(job *model.CronJob) *Viewer {
	viewer := &Viewer{ID: job.UserID}
	if job.UserID != 0 {
		var user model.User
		if err := s.db.First(&user, job.UserID).Error; err == nil {
			viewer.Username = user.Username
			viewer.Role = user.Role
			viewer.IsAdmin = user.Role == model.RoleAdmin
		}
	}
	return viewer
}

func (s *CronService) cronGet(id uint) (*model.CronJob, error) {
	var job model.CronJob
	if err := s.db.First(&job, id).Error; err != nil {
		return nil, Errf(404, "计划任务不存在")
	}
	return &job, nil
}

func (s *CronService) cronMarkRunning(id uint) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[id] {
		return false
	}
	s.running[id] = true
	return true
}

func (s *CronService) cronClearRunning(id uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, id)
}

// cronValidateInput 新建/更新共用输入校验。
func cronValidateInput(name, spec, typ, command string) (*CronSchedule, error) {
	if strings.TrimSpace(name) == "" {
		return nil, Errf(400, "任务名称不能为空")
	}
	sched, err := ParseCronSpec(spec)
	if err != nil {
		return nil, err
	}
	if typ != model.CronTypeShell && typ != model.CronTypeURL {
		return nil, Errf(400, "任务类型非法: %s(仅支持 shell / url)", typ)
	}
	if strings.TrimSpace(command) == "" {
		return nil, Errf(400, "命令不能为空")
	}
	return sched, nil
}
