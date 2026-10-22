package service

import (
	"path/filepath"
	"testing"

	"litepanel/internal/model"
)

// cronOwnershipEnv 双用户环境:返回服务与 admin/alice 视图。
func cronOwnershipEnv(t *testing.T) (*CronService, *Viewer, *Viewer) {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	admin := &model.User{Username: "root", Password: "x", Role: model.RoleAdmin, Status: model.UserStatusEnabled}
	alice := &model.User{Username: "alice", Password: "x", Role: model.RoleUser, Status: model.UserStatusEnabled}
	db.Create(admin)
	db.Create(alice)
	s := NewCronService(db, dir, newTaskManager(db, dir))
	return s,
		&Viewer{ID: admin.ID, Username: admin.Username, Role: model.RoleAdmin, IsAdmin: true},
		&Viewer{ID: alice.ID, Username: alice.Username, Role: model.RoleUser}
}

// TestCronOwnershipScoping 列表按归属过滤;每用户内重名允许;跨用户访问 404。
func TestCronOwnershipScoping(t *testing.T) {
	s, admin, alice := cronOwnershipEnv(t)

	a1, err := s.Create(admin, "backup", "*/5 * * * *", model.CronTypeShell, "echo a", true)
	if err != nil {
		t.Fatalf("admin 创建失败: %v", err)
	}
	b1, err := s.Create(alice, "backup", "*/5 * * * *", model.CronTypeShell, "echo b", true)
	if err != nil {
		t.Fatalf("alice 重名创建应允许: %v", err)
	}
	if _, err := s.Create(alice, "backup", "*/5 * * * *", model.CronTypeShell, "echo b2", true); err == nil {
		t.Fatal("同用户重名应 400")
	}

	adminJobs, _ := s.List(admin)
	aliceJobs, _ := s.List(alice)
	if len(adminJobs) != 2 || len(aliceJobs) != 1 {
		t.Fatalf("列表应按归属过滤(admin 全量 2): admin=%d alice=%d", len(adminJobs), len(aliceJobs))
	}
	if aliceJobs[0].OwnerUsername != "alice" {
		t.Fatalf("OwnerUsername 应填充: %q", aliceJobs[0].OwnerUsername)
	}

	if _, err := s.GetFor(alice, a1.ID); err == nil {
		t.Fatal("alice 访问 admin 任务应 404")
	}
	if _, err := s.GetFor(alice, b1.ID); err != nil {
		t.Fatalf("alice 访问自己任务不应报错: %v", err)
	}
	if _, err := s.GetFor(admin, a1.ID); err != nil {
		t.Fatalf("admin 访问任意任务不应报错: %v", err)
	}
}

// TestCronRunNowTaskOwnership 立即执行产生的 Task 归属任务所有者(而非触发者)。
func TestCronRunNowTaskOwnership(t *testing.T) {
	s, admin, alice := cronOwnershipEnv(t)

	job, err := s.Create(alice, "tick", "* * * * *", model.CronTypeShell, "echo hi", true)
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	taskID, err := s.RunNow(job.ID) // 由调度内部路径触发(无 viewer 上下文)
	if err != nil {
		t.Fatalf("RunNow 失败: %v", err)
	}
	var task model.Task
	if err := s.db.First(&task, taskID).Error; err != nil {
		t.Fatalf("查询任务失败: %v", err)
	}
	if task.UserID != alice.ID || task.Username != "alice" {
		t.Fatalf("任务应归属 alice,实际: userID=%d username=%q", task.UserID, task.Username)
	}
	_ = admin
}
