package service

import (
	"context"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// dbOwnerEnv 注入假执行器的服务 + 服务器 + 双用户视图。
func dbOwnerEnv(t *testing.T, stdout string) (*DatabaseService, *dbExecRecorder, *Viewer, *Viewer) {
	t.Helper()
	rec := &dbExecRecorder{stdout: stdout}
	svc := dbTestService(t, rec.fn)
	srv := &model.DbServer{Name: "local", Kind: "docker", ContainerName: "mysql8", Username: "root", Password: "p"}
	if err := svc.DB.Create(srv).Error; err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	return svc, rec,
		&Viewer{ID: 1, Username: "root", Role: model.RoleAdmin, IsAdmin: true},
		&Viewer{ID: 2, Username: "alice", Role: model.RoleUser}
}

// TestDbCreateDatabaseForPrefix 普通用户建库自动加用户名前缀并落归属;admin 原样
// (v0.8 admin 建库也落归属行,记账专属账号凭据)。
func TestDbCreateDatabaseForPrefix(t *testing.T) {
	dbStubRandomPassword(t, "Rand0mPw12345678")
	svc, rec, admin, alice := dbOwnerEnv(t, "")

	if _, err := svc.CreateDatabaseFor(context.Background(), alice, 1, "blog", "utf8mb4", ""); err != nil {
		t.Fatalf("alice 建库失败: %v", err)
	}
	if sqls := strings.Join(dbAllSQL(rec), "\n"); !strings.Contains(sqls, "`alice_blog`") {
		t.Fatalf("实际库名应为 alice_blog,SQL: %s", sqls)
	}
	var owned model.DbDatabase
	if err := svc.DB.Where("server_id = ? AND name = ?", 1, "alice_blog").First(&owned).Error; err != nil {
		t.Fatalf("归属行应落库: %v", err)
	}
	if owned.UserID != alice.ID {
		t.Fatalf("归属行 user_id 应为 alice: %d", owned.UserID)
	}
	if owned.Username != "alice_blog" || owned.Password != "Rand0mPw12345678" {
		t.Fatalf("归属行应记账专属账号凭据: %+v", owned)
	}

	if _, err := svc.CreateDatabaseFor(context.Background(), admin, 1, "rawdb", "", ""); err != nil {
		t.Fatalf("admin 建库失败: %v", err)
	}
	if sqls := strings.Join(dbAllSQL(rec), "\n"); !strings.Contains(sqls, "`rawdb`") || strings.Contains(sqls, "root_rawdb") {
		t.Fatalf("admin 建库不应加前缀,SQL: %s", sqls)
	}
	var adminRow model.DbDatabase
	if err := svc.DB.Where("server_id = ? AND name = ?", 1, "rawdb").First(&adminRow).Error; err != nil {
		t.Fatalf("admin 建库也应落归属行(v0.8 凭据记账): %v", err)
	}
	if adminRow.UserID != admin.ID || adminRow.Username != "rawdb" {
		t.Fatalf("admin 归属行不符: %+v", adminRow)
	}
	var count int64
	svc.DB.Model(&model.DbDatabase{}).Where("server_id = ?", 1).Count(&count)
	if count != 2 {
		t.Fatalf("应有 2 行归属行(alice+admin),实际: %d", count)
	}

	if _, err := svc.CreateDatabaseFor(context.Background(), alice, 1, "bad name!", "", ""); err == nil {
		t.Fatal("非法库名应报错")
	}
}

// TestDbListDatabasesForScoping 普通用户仅见自己名下的库;admin 全量。
func TestDbListDatabasesForScoping(t *testing.T) {
	svc, _, admin, alice := dbOwnerEnv(t, "alice_blog\t1.5\tutf8mb4\nother_db\t2.0\tutf8mb4\nshop\t0.2\tutf8mb4\n")

	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID})

	aliceList, err := svc.ListDatabasesFor(context.Background(), alice, 1)
	if err != nil {
		t.Fatalf("alice 列表失败: %v", err)
	}
	if len(aliceList) != 1 || aliceList[0].Name != "alice_blog" {
		t.Fatalf("alice 应只见 alice_blog,实际: %+v", aliceList)
	}
	adminList, err := svc.ListDatabasesFor(context.Background(), admin, 1)
	if err != nil {
		t.Fatalf("admin 列表失败: %v", err)
	}
	if len(adminList) != 3 {
		t.Fatalf("admin 应全量 3 个库,实际: %d", len(adminList))
	}
}

// TestDbDropDatabaseForGuard 普通用户仅能删自己的库(否则 404,不触发 SQL);admin 删除清归属行。
func TestDbDropDatabaseForGuard(t *testing.T) {
	svc, rec, admin, alice := dbOwnerEnv(t, "")
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID})

	if err := svc.DropDatabaseFor(context.Background(), alice, 1, "other_db"); err == nil || !strings.Contains(err.Error(), "无权访问") {
		t.Fatalf("删除他人库应 404,实际: %v", err)
	}
	if len(rec.calls) != 0 {
		t.Fatal("越权删除不应触发 mysql 命令")
	}
	if err := svc.DropDatabaseFor(context.Background(), alice, 1, "alice_blog"); err != nil {
		t.Fatalf("删除自己的库失败: %v", err)
	}
	if sql := rec.lastSQL(); !strings.Contains(sql, "`alice_blog`") {
		t.Fatalf("DROP 库名不符,SQL: %s", sql)
	}
	var count int64
	svc.DB.Model(&model.DbDatabase{}).Where("server_id = ? AND name = ?", 1, "alice_blog").Count(&count)
	if count != 0 {
		t.Fatal("归属行应被清理")
	}

	// admin 建归属库场景:admin 删除也清归属行
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_shop", UserID: alice.ID})
	if err := svc.DropDatabaseFor(context.Background(), admin, 1, "alice_shop"); err != nil {
		t.Fatalf("admin 删除失败: %v", err)
	}
	svc.DB.Model(&model.DbDatabase{}).Where("name = ?", "alice_shop").Count(&count)
	if count != 0 {
		t.Fatal("admin 删除后归属行应清理")
	}
}
