package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"litepanel/internal/model"
)

// cronTestService 构造带独立 SQLite 与临时目录的 CronService(自带 20s 调度循环)。
func cronTestService(t *testing.T) *CronService {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	return NewCronService(db, dir, newTaskManager(db, dir))
}

// cronWaitFinished 等待指定数量的任务到达终态。
func cronWaitFinished(t *testing.T, s *CronService, jobID uint, want int) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var count int64
		s.db.Model(&model.Task{}).
			Where("target_type = ? AND target_id = ? AND status IN ?", model.TaskTypeCron, jobID,
				[]string{model.TaskStatusSuccess, model.TaskStatusFailed, model.TaskStatusCanceled}).
			Count(&count)
		if int(count) >= want {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("任务执行超时: 期望 %d 个完成", want)
}

func cronFinishedCount(s *CronService, jobID uint) int64 {
	var count int64
	s.db.Model(&model.Task{}).
		Where("target_type = ? AND target_id = ? AND status IN ?", model.TaskTypeCron, jobID,
			[]string{model.TaskStatusSuccess, model.TaskStatusFailed, model.TaskStatusCanceled}).
		Count(&count)
	return count
}

func cronTotalTasks(s *CronService, jobID uint) int64 {
	var count int64
	s.db.Model(&model.Task{}).
		Where("target_type = ? AND target_id = ?", model.TaskTypeCron, jobID).
		Count(&count)
	return count
}

func cronErrCode(t *testing.T, err error) int {
	t.Helper()
	var he *HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("应返回 HTTPError,实际 %T: %v", err, err)
	}
	return he.Code
}

func TestCronCreateValidation(t *testing.T) {
	s := cronTestService(t)
	if _, err := s.Create(nil, "t1", "bad spec", model.CronTypeShell, "echo hi", true); err == nil {
		t.Fatal("非法 spec 应报错")
	} else if cronErrCode(t, err) != 400 {
		t.Fatal("非法 spec 应为 400")
	}
	if _, err := s.Create(nil, "t1", "* * * * *", "wrong", "echo hi", true); err == nil {
		t.Fatal("非法 type 应报错")
	}
	if _, err := s.Create(nil, "t1", "* * * * *", model.CronTypeShell, "   ", true); err == nil {
		t.Fatal("空 command 应报错")
	}
	if _, err := s.Create(nil, "", "* * * * *", model.CronTypeShell, "echo hi", true); err == nil {
		t.Fatal("空 name 应报错")
	}

	job, err := s.Create(nil, "t1", "*/5 * * * *", model.CronTypeShell, "echo hi", true)
	if err != nil {
		t.Fatal(err)
	}
	if job.ID == 0 {
		t.Fatal("任务应已落库")
	}
	if at := s.NextRunAt(job.ID); at == nil {
		t.Fatal("enabled 任务应计算 nextRunAt")
	} else if !at.After(time.Now().Add(-time.Minute)) || at.After(time.Now().Add(6*time.Minute)) {
		t.Fatalf("*/5 的下次触发应在未来 5 分钟内,实际 %v", at)
	}
	if _, err := s.Create(nil, "t1", "*/5 * * * *", model.CronTypeShell, "echo hi", true); err == nil {
		t.Fatal("重名应报错")
	}
}

func TestCronDisabledNoNextRun(t *testing.T) {
	s := cronTestService(t)
	job, err := s.Create(nil, "off", "* * * * *", model.CronTypeShell, "echo off", false)
	if err != nil {
		t.Fatal(err)
	}
	if at := s.NextRunAt(job.ID); at != nil {
		t.Fatalf("禁用任务 nextRunAt 应为 nil,实际 %v", at)
	}
	s.mu.Lock()
	_, inSched := s.scheds[job.ID]
	s.mu.Unlock()
	if inSched {
		t.Fatal("禁用任务不应进入调度表")
	}
}

// TestCronSetEnabledRefresh 启停后调度表应立即刷新。
func TestCronSetEnabledRefresh(t *testing.T) {
	s := cronTestService(t)
	job, err := s.Create(nil, "e1", "*/10 * * * *", model.CronTypeShell, "echo e", true)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.SetEnabled(job.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled {
		t.Fatal("停用后 Enabled 应为 false")
	}
	if at := s.NextRunAt(job.ID); at != nil {
		t.Fatalf("停用后 nextRunAt 应为 nil,实际 %v", at)
	}
	s.mu.Lock()
	_, inSched := s.scheds[job.ID]
	s.mu.Unlock()
	if inSched {
		t.Fatal("停用后不应在调度表内")
	}

	if _, err := s.SetEnabled(job.ID, true); err != nil {
		t.Fatal(err)
	}
	if at := s.NextRunAt(job.ID); at == nil {
		t.Fatal("启用后应重新计算 nextRunAt")
	}
	s.mu.Lock()
	_, inSched = s.scheds[job.ID]
	s.mu.Unlock()
	if !inSched {
		t.Fatal("启用后应在调度表内")
	}
	if _, err := s.SetEnabled(9999, true); err == nil {
		t.Fatal("不存在的任务应返回 404")
	}
}

// TestCronTickFiresDueJob 到点任务应触发一次,且触发后下次时间重算到未来。
func TestCronTickFiresDueJob(t *testing.T) {
	s := cronTestService(t)
	job, err := s.Create(nil, "tick", "* * * * *", model.CronTypeShell, "echo tick", true)
	if err != nil {
		t.Fatal(err)
	}
	// 手动把下次时间拨到过去,模拟到点
	s.mu.Lock()
	s.nextAt[job.ID] = time.Now().Add(-time.Minute)
	s.mu.Unlock()

	s.cronTick()

	cronWaitFinished(t, s, job.ID, 1)
	if got := cronTotalTasks(s, job.ID); got != 1 {
		t.Fatalf("应恰好创建 1 个任务,实际 %d", got)
	}
	if at := s.NextRunAt(job.ID); at == nil || !at.After(time.Now()) {
		t.Fatalf("触发后 nextRunAt 应重算到未来,实际 %v", at)
	}
	var after model.CronJob
	if err := s.db.First(&after, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.LastRunAt == nil || after.LastTaskID == nil || after.LastStatus != model.TaskStatusSuccess {
		t.Fatalf("执行元数据应更新: lastRunAt=%v lastStatus=%s", after.LastRunAt, after.LastStatus)
	}
	// shell 脚本应写入 <dataDir>/crons/<id>.sh
	if _, err := os.Stat(filepath.Join(s.dataDir, "crons", fmt.Sprintf("%d.sh", job.ID))); err != nil {
		t.Fatalf("脚本文件应存在: %v", err)
	}
}

// TestCronTickSkipsNotDueAndDisabled 未到点与禁用任务在 tick 时都不应触发。
func TestCronTickSkipsNotDueAndDisabled(t *testing.T) {
	s := cronTestService(t)
	// future 自然到期时间在未来;off2 禁用,不进入调度表
	future, err := s.Create(nil, "future", "*/10 * * * *", model.CronTypeShell, "echo f", true)
	if err != nil {
		t.Fatal(err)
	}
	off, err := s.Create(nil, "off2", "* * * * *", model.CronTypeShell, "echo o", false)
	if err != nil {
		t.Fatal(err)
	}

	s.cronTick()

	time.Sleep(300 * time.Millisecond)
	if got := cronTotalTasks(s, future.ID); got != 0 {
		t.Fatalf("未到点任务不应触发,实际 %d", got)
	}
	if got := cronTotalTasks(s, off.ID); got != 0 {
		t.Fatalf("禁用任务不应触发,实际 %d", got)
	}
	// tick 后重建的调度表仍不应包含禁用任务
	s.mu.Lock()
	_, inSched := s.nextAt[off.ID]
	s.mu.Unlock()
	if inSched {
		t.Fatal("重建后禁用任务不应进入调度表")
	}
}

// TestCronRunNowNonReentry 执行中的任务不允许重入,结束后恢复。
func TestCronRunNowNonReentry(t *testing.T) {
	s := cronTestService(t)
	job, err := s.Create(nil, "sleepy", "* * * * *", model.CronTypeShell, "echo start\nsleep 2\necho end", true)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.RunNow(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunNow(job.ID); err == nil {
		t.Fatal("执行中重入应返回 400")
	} else if cronErrCode(t, err) != 400 {
		t.Fatal("重入应为 400")
	}
	cronWaitFinished(t, s, job.ID, 1)

	var after model.CronJob
	if err := s.db.First(&after, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.LastStatus != model.TaskStatusSuccess || after.LastTaskID == nil || *after.LastTaskID != first {
		t.Fatalf("首次执行应成功并记录 lastTaskId=%d: %+v", first, after)
	}
	// 结束后应可再次执行
	if _, err := s.RunNow(job.ID); err != nil {
		t.Fatalf("执行结束后应可再次运行: %v", err)
	}
	cronWaitFinished(t, s, job.ID, 2)
}

func TestCronRunNowNotFound(t *testing.T) {
	s := cronTestService(t)
	if _, err := s.RunNow(9999); err == nil {
		t.Fatal("不存在的任务应返回 404")
	} else if cronErrCode(t, err) != 404 {
		t.Fatal("应为 404")
	}
}

func TestCronURLRun(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("pong"))
	}))
	t.Cleanup(srv.Close)
	s := cronTestService(t)
	job, err := s.Create(nil, "url-ok", "*/5 * * * *", model.CronTypeURL, srv.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := s.RunNow(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	cronWaitFinished(t, s, job.ID, 1)
	task, err := s.tasks.Get(taskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != model.TaskStatusSuccess {
		t.Fatalf("URL 任务应成功,实际 %s(%s)", task.Status, task.Error)
	}
	var after model.CronJob
	s.db.First(&after, job.ID)
	if after.LastStatus != model.TaskStatusSuccess {
		t.Fatalf("LastStatus 应为 success,实际 %s", after.LastStatus)
	}
}

func TestCronURLRunFailedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	s := cronTestService(t)
	job, err := s.Create(nil, "url-bad", "*/5 * * * *", model.CronTypeURL, srv.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := s.RunNow(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	cronWaitFinished(t, s, job.ID, 1)
	task, _ := s.tasks.Get(taskID)
	if task.Status != model.TaskStatusFailed {
		t.Fatalf("HTTP 500 应判失败,实际 %s", task.Status)
	}
}

func TestCronListRuns(t *testing.T) {
	s := cronTestService(t)
	job, err := s.Create(nil, "history", "*/5 * * * *", model.CronTypeShell, "echo h", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunNow(job.ID); err != nil {
		t.Fatal(err)
	}
	cronWaitFinished(t, s, job.ID, 1)
	// 上一次结束后再触发第二次(执行中会因不重入被拒)
	if _, err := s.RunNow(job.ID); err != nil {
		t.Fatal(err)
	}
	cronWaitFinished(t, s, job.ID, 2)

	runs, err := s.ListRuns(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("应返回 2 条执行记录,实际 %d", len(runs))
	}
	if runs[0].ID <= runs[1].ID {
		t.Fatal("执行记录应按 id 倒序")
	}
	for _, task := range runs {
		if task.TargetType != model.TaskTypeCron || task.TargetID == nil || *task.TargetID != job.ID {
			t.Fatalf("执行记录归属错误: %+v", task)
		}
	}
	if _, err := s.ListRuns(9999); err == nil {
		t.Fatal("不存在的任务应返回 404")
	}
}

func TestCronUpdateRefreshesSchedule(t *testing.T) {
	s := cronTestService(t)
	job, err := s.Create(nil, "u1", "*/5 * * * *", model.CronTypeShell, "echo u", true)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.Update(job.ID, "u1", "0 0 * * *", model.CronTypeURL, "http://example.com", true)
	if err != nil {
		t.Fatal(err)
	}
	if at := s.NextRunAt(job.ID); at == nil {
		t.Fatal("更新后应有 nextRunAt")
	} else if at.Hour() != 0 || at.Minute() != 0 {
		t.Fatalf("0 0 * * * 的下次触发应在 00:00,实际 %v", at)
	}
	if updated.Type != model.CronTypeURL {
		t.Fatal("类型应已更新")
	}
	if _, err := s.Update(job.ID, "u1", "oops", model.CronTypeShell, "echo", true); err == nil {
		t.Fatal("更新非法 spec 应报错")
	}
}

func TestCronDeleteKeepsTasks(t *testing.T) {
	s := cronTestService(t)
	job, err := s.Create(nil, "d1", "*/5 * * * *", model.CronTypeShell, "echo d", true)
	if err != nil {
		t.Fatal(err)
	}
	taskID, err := s.RunNow(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	cronWaitFinished(t, s, job.ID, 1)

	if err := s.Delete(job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.cronGet(job.ID); err == nil {
		t.Fatal("删除后应 404")
	}
	if at := s.NextRunAt(job.ID); at != nil {
		t.Fatalf("删除后 nextRunAt 应为 nil,实际 %v", at)
	}
	s.mu.Lock()
	_, inSched := s.scheds[job.ID]
	s.mu.Unlock()
	if inSched {
		t.Fatal("删除后不应在调度表内")
	}
	// 历史 Task 记录保留
	if _, err := s.tasks.Get(taskID); err != nil {
		t.Fatalf("历史任务应保留: %v", err)
	}
	if _, err := s.ListRuns(job.ID); err == nil {
		t.Fatal("任务已删除,查询执行记录应 404")
	}
}

func TestCronValidateSpec(t *testing.T) {
	s := cronTestService(t)
	runs, err := s.ValidateSpec("*/10 * * * *")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 {
		t.Fatalf("应预览 3 次触发,实际 %d", len(runs))
	}
	for i := 1; i < len(runs); i++ {
		if !runs[i].After(runs[i-1]) {
			t.Fatalf("预览时间应递增: %v -> %v", runs[i-1], runs[i])
		}
	}
	if _, err := s.ValidateSpec("bad"); err == nil {
		t.Fatal("非法 spec 应报错")
	}
}
