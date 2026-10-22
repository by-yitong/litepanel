package service

import (
	"fmt"
	"path/filepath"
	"testing"

	"litepanel/internal/model"
)

// TestMigrateV05Backfill 旧库升级:首个用户提权 admin;存量 App/Site/Task user_id=0 回填为该 admin;
// apps 旧的单列 name 唯一索引被删除(不同用户可同名应用),复合唯一仍拦截同用户同名。
func TestMigrateV05Backfill(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	db, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	// 模拟 v0.4 旧库:手工补建 name 单列唯一索引(AutoMigrate 已不会生成它),写入无归属数据
	if err := db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_apps_name_legacy ON apps(name)").Error; err != nil {
		t.Fatalf("建旧索引失败: %v", err)
	}
	legacyAdmin := model.User{Username: "oldadmin", Password: "hash"}
	if err := db.Create(&legacyAdmin).Error; err != nil {
		t.Fatal(err)
	}
	other := model.User{Username: "other", Password: "hash"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.App{Name: "legacy-app", Mode: model.AppModeLocal, Command: "sleep 1", Workdir: dir}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Site{Domains: []string{"legacy.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy, Upstream: "127.0.0.1:1", HTTPSMode: model.SiteHTTPSModeAuto}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{Type: model.TaskTypeDependency, Name: "遗留任务", Status: model.TaskStatusSuccess}).Error; err != nil {
		t.Fatal(err)
	}
	// 模拟真实旧库:AutoMigrate 新增的归属列对存量行为 NULL(GORM 建行为显式 0,这里手动置 NULL)
	for _, table := range []string{"apps", "sites", "tasks"} {
		if err := db.Exec(fmt.Sprintf("UPDATE %s SET user_id = NULL", table)).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`UPDATE users SET role = NULL, status = NULL`).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.Close()

	// 重新打开 → v0.5 迁移执行
	db2, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("重开数据库失败: %v", err)
	}
	t.Cleanup(func() { s, _ := db2.DB(); s.Close() })

	var promoted model.User
	if err := db2.Where("username = ?", "oldadmin").First(&promoted).Error; err != nil {
		t.Fatal(err)
	}
	if promoted.Role != model.RoleAdmin {
		t.Fatalf("首个用户应被提升为 admin,实际 %q", promoted.Role)
	}
	if promoted.Status != model.UserStatusEnabled {
		t.Fatalf("NULL status 应规范化为 enabled,实际 %q", promoted.Status)
	}
	var app model.App
	if err := db2.Where("name = ?", "legacy-app").First(&app).Error; err != nil {
		t.Fatal(err)
	}
	if app.UserID != promoted.ID {
		t.Fatalf("存量应用应归属首个 admin(%d),实际 %d", promoted.ID, app.UserID)
	}
	var site model.Site
	if err := db2.First(&site, 1).Error; err != nil {
		t.Fatal(err)
	}
	if site.UserID != promoted.ID {
		t.Fatalf("存量站点应归属首个 admin,实际 %d", site.UserID)
	}
	var task model.Task
	if err := db2.First(&task, 1).Error; err != nil {
		t.Fatal(err)
	}
	if task.UserID != promoted.ID || task.Username != "oldadmin" {
		t.Fatalf("存量任务应回填归属与快照,实际 user_id=%d username=%q", task.UserID, task.Username)
	}

	// 旧单列唯一索引已删除:不同用户可以创建同名应用
	dup := model.App{Name: "legacy-app", UserID: other.ID + 1000, Mode: model.AppModeLocal, Command: "sleep 1", Workdir: dir}
	if err := db2.Create(&dup).Error; err != nil {
		t.Fatalf("不同用户同名应用应可创建(旧唯一索引应已删除): %v", err)
	}
	// 复合唯一仍生效:同用户同名 → 唯一冲突
	same := model.App{Name: "legacy-app", UserID: promoted.ID, Mode: model.AppModeLocal, Command: "sleep 1", Workdir: dir}
	if err := db2.Create(&same).Error; err == nil {
		t.Fatal("同用户同名应用应触发唯一约束")
	}
}

// TestUserServiceUpdateProtections 用户更新保护:不能禁用/降级自己;最后一个启用的管理员不可失权。
func TestUserServiceUpdateProtections(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { s, _ := db.DB(); s.Close() })
	us := newUserService(db, newSessionService(db))

	// 唯一 admin(未在 users 表中的合成 viewer 触发最后管理员保护分支)
	admin, err := us.Create("root", "passw0rd123", model.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	selfViewer := &Viewer{ID: admin.ID, Username: "root", Role: model.RoleAdmin, IsAdmin: true}

	disabled := model.UserStatusDisabled
	if _, err := us.Update(selfViewer, admin.ID, UserUpdate{Status: &disabled}); err == nil || err.Error() != "不能禁用或降级当前登录的管理员" {
		t.Fatalf("禁用自己应 400 固定文案,实际: %v", err)
	}
	userRole := model.RoleUser
	if _, err := us.Update(selfViewer, admin.ID, UserUpdate{Role: &userRole}); err == nil || err.Error() != "不能禁用或降级当前登录的管理员" {
		t.Fatalf("降级自己应 400 固定文案,实际: %v", err)
	}

	// 合成另一 admin viewer(不在 users 表)禁用 root:无其他启用 admin → 最后管理员保护
	ghost := &Viewer{ID: 9999, Username: "ghost", Role: model.RoleAdmin, IsAdmin: true}
	if _, err := us.Update(ghost, admin.ID, UserUpdate{Status: &disabled}); err == nil || err.Error() != "系统至少需要保留一个启用的管理员" {
		t.Fatalf("最后一个启用的管理员失权应 400 固定文案,实际: %v", err)
	}

	// 存在其他启用 admin 后可禁用(root 禁用 root2,root 自身仍在位)
	second, err := us.Create("root2", "passw0rd123", model.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := us.Update(selfViewer, second.ID, UserUpdate{Status: &disabled}); err != nil {
		t.Fatalf("存在其他启用 admin 时应可禁用: %v", err)
	}

	// 删除保护
	if err := db.Create(&model.App{Name: "owned", UserID: second.ID, Mode: model.AppModeLocal, Command: "x", Workdir: dir}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Site{UserID: second.ID, Domains: []string{"owned.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy, Upstream: "127.0.0.1:1", HTTPSMode: model.SiteHTTPSModeAuto}).Error; err != nil {
		t.Fatal(err)
	}
	want := "该用户名下仍有 1 个应用、1 个站点,请先清理后再删除"
	if err := us.Delete(selfViewer, second.ID); err == nil || err.Error() != want {
		t.Fatalf("有资源删除应 400 固定文案,实际: %v", err)
	}
	if err := us.Delete(selfViewer, selfViewer.ID); err == nil || err.Error() != "不能删除当前登录用户" {
		t.Fatalf("删除自己应 400 固定文案,实际: %v", err)
	}
}

// TestScopeAndCanAccess viewer 查询过滤与归属判定的纯逻辑。
func TestScopeAndCanAccess(t *testing.T) {
	if canAccess(&Viewer{ID: 2}, 1) {
		t.Fatal("普通用户不应访问他人资源")
	}
	if canAccess(&Viewer{ID: 2}, 2) == false {
		t.Fatal("本人资源应可访问")
	}
	if canAccess(&Viewer{ID: 2, IsAdmin: true}, 1) == false {
		t.Fatal("admin 应可访问任意资源")
	}
	if canAccess(&Viewer{ID: 2}, 0) {
		t.Fatal("user_id=0 的历史行不算任何普通用户的资源")
	}
}
