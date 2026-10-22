package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"litepanel/internal/model"
)

func newTestTaskManager(t *testing.T) *TaskManager {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { db2, _ := db.DB(); db2.Close() })
	return newTaskManager(db, dir)
}

func waitTaskStatus(t *testing.T, tm *TaskManager, id uint, want ...string) *TaskInfo {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		task, err := tm.Get(id)
		if err != nil {
			t.Fatalf("查询任务失败: %v", err)
		}
		for _, w := range want {
			if task.Status == w {
				return &TaskInfo{Status: task.Status, Err: task.Error}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	task, _ := tm.Get(id)
	t.Fatalf("任务 %d 状态超时: 期望 %v,实际 %s", id, want, task.Status)
	return nil
}

// TaskInfo 简化断言载体。
type TaskInfo struct {
	Status string
	Err    string
}

func TestTaskManagerSuccess(t *testing.T) {
	tm := newTestTaskManager(t)
	task, err := tm.Create(model.TaskTypeDependency, "成功任务", "runtime", nil)
	if err != nil {
		t.Fatal(err)
	}
	tm.Run(task, func(ctx context.Context, log *TaskLogger) error {
		log.Logf("working")
		return nil
	})
	info := waitTaskStatus(t, tm, task.ID, model.TaskStatusSuccess)
	if info.Err != "" {
		t.Fatalf("成功任务不应有错误信息: %q", info.Err)
	}
	// 日志文件应已写入
	data, err := os.ReadFile(tm.LogPath(task.ID))
	if err != nil {
		t.Fatalf("读取任务日志失败: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("任务日志为空")
	}
}

func TestTaskManagerFailed(t *testing.T) {
	tm := newTestTaskManager(t)
	task, _ := tm.Create(model.TaskTypeDependency, "失败任务", "runtime", nil)
	tm.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return errors.New("boom")
	})
	info := waitTaskStatus(t, tm, task.ID, model.TaskStatusFailed)
	if info.Err != "boom" {
		t.Fatalf("错误信息不符: %q", info.Err)
	}
}

func TestTaskManagerCancelSleepTask(t *testing.T) {
	tm := newTestTaskManager(t)
	task, _ := tm.Create(model.TaskTypeDependency, "取消任务", "runtime", nil)
	tm.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return tm.Exec(ctx, task.ID, log, "", nil, "sleep", "30")
	})
	waitTaskStatus(t, tm, task.ID, model.TaskStatusRunning)
	time.Sleep(300 * time.Millisecond) // 确保 sleep 已启动

	canceled, err := tm.Cancel(task.ID)
	if err != nil {
		t.Fatalf("取消失败: %v", err)
	}
	if canceled.Status != model.TaskStatusCanceled {
		t.Fatalf("取消后状态应为 canceled,实际 %s", canceled.Status)
	}
	waitTaskStatus(t, tm, task.ID, model.TaskStatusCanceled)
}

func TestTaskManagerCancelFinished(t *testing.T) {
	tm := newTestTaskManager(t)
	task, _ := tm.Create(model.TaskTypeDependency, "完成任务", "runtime", nil)
	tm.Run(task, func(ctx context.Context, log *TaskLogger) error { return nil })
	waitTaskStatus(t, tm, task.ID, model.TaskStatusSuccess)
	if _, err := tm.Cancel(task.ID); err == nil {
		t.Fatal("已结束任务不应可取消")
	}
}

func TestTaskManagerRecoverInterrupted(t *testing.T) {
	tm := newTestTaskManager(t)
	pending, _ := tm.Create(model.TaskTypeDependency, "遗留pending", "runtime", nil)
	running, _ := tm.Create(model.TaskTypeDependency, "遗留running", "runtime", nil)
	tm.db.Model(&model.Task{}).Where("id = ?", running.ID).Update("status", model.TaskStatusRunning)

	tm.RecoverInterrupted()

	for _, id := range []uint{pending.ID, running.ID} {
		task, err := tm.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status != model.TaskStatusFailed {
			t.Fatalf("遗留任务应标记 failed,实际 %s", task.Status)
		}
		if task.Error != "面板重启导致任务中断" {
			t.Fatalf("错误信息不符: %q", task.Error)
		}
	}
}
