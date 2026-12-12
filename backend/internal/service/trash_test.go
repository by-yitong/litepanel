package service

// 回收站单测:配置读写与范围校验、文件入站/恢复(目标占用 400、归属 404、EXDEV 跨设备模拟)、
// 彻底删/清空、过期清理(固定时钟)、库条目生命周期(dump 落盘与重放走可注入执行器,不起真实数据库)。

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// ---------- 测试辅助(包级符号 trash 前缀)----------

// trashStdinCall 一次 stdin 通道调用记录(重放 dump 断言 argv 与 stdin 内容)。
type trashStdinCall struct {
	name  string
	args  []string
	stdin string
}

// trashStdinRecorder 可编程假 dbStdinExecFn:记录 argv 与 stdin 内容,按脚本返回。
type trashStdinRecorder struct {
	calls  []trashStdinCall
	err    error
	stderr string
}

func (r *trashStdinRecorder) fn(_ context.Context, _ []string, stdin io.Reader, name string, args ...string) (string, string, error) {
	data, _ := io.ReadAll(stdin)
	r.calls = append(r.calls, trashStdinCall{name: name, args: append([]string(nil), args...), stdin: string(data)})
	return "", r.stderr, r.err
}

// trashDumpCall 一次 dump 落盘调用记录。
type trashDumpCall struct {
	name string
	args []string
	env  []string
	dst  string
}

// trashDumpRecorder 可编程假 trashDumpFn:把 content 写入 dst,记录 argv;err 非空时模拟 dump 失败。
type trashDumpRecorder struct {
	calls   []trashDumpCall
	content string
	err     error
}

func (r *trashDumpRecorder) fn(_ context.Context, env []string, dst, name string, args ...string) (string, error) {
	r.calls = append(r.calls, trashDumpCall{name: name, args: append([]string(nil), args...), env: env, dst: dst})
	if r.err != nil {
		return "dump: connection refused", r.err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	return "", os.WriteFile(dst, []byte(r.content), 0o644)
}

// trashTestEnv 独立临时目录 + 假执行器构造完整回收站环境(root=admin,alice=user,bob=他人)。
func trashTestEnv(t *testing.T, rec *dbExecRecorder, stdin *trashStdinRecorder, dump *trashDumpRecorder) (*TrashService, *Viewer, *Viewer, *Viewer) {
	t.Helper()
	dir := t.TempDir()
	gdb, err := OpenDB(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); sqlDB.Close() })
	for _, u := range []model.User{
		{Username: "root", Password: "x", Role: model.RoleAdmin, Status: model.UserStatusEnabled},
		{Username: "alice", Password: "x", Role: model.RoleUser, Status: model.UserStatusEnabled},
		{Username: "bob", Password: "x", Role: model.RoleUser, Status: model.UserStatusEnabled},
	} {
		if err := gdb.Create(&u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}
	var root, alice, bob model.User
	gdb.Where("username = ?", "root").First(&root)
	gdb.Where("username = ?", "alice").First(&alice)
	gdb.Where("username = ?", "bob").First(&bob)
	if stdin == nil {
		stdin = &trashStdinRecorder{}
	}
	if dump == nil {
		dump = &trashDumpRecorder{}
	}
	cfg := &config.Config{DataDir: dir, Port: "8899"}
	svc := NewTrashService(gdb, cfg,
		&DatabaseService{DB: gdb, run: rec.fn, runStdin: stdin.fn},
		&PgService{DB: gdb, run: rec.fn, runStdin: stdin.fn},
		&SqliteService{DB: gdb, run: rec.fn, dir: filepath.Join(dir, "sqlite")},
	)
	svc.runStdin = stdin.fn
	svc.dumpTo = dump.fn
	svc.now = func() time.Time { return time.Now().Truncate(time.Second) } // 去掉单调钟与精度噪声
	return svc,
		&Viewer{ID: root.ID, Username: "root", Role: model.RoleAdmin, IsAdmin: true},
		&Viewer{ID: alice.ID, Username: "alice", Role: model.RoleUser},
		&Viewer{ID: bob.ID, Username: "bob", Role: model.RoleUser}
}

// trashWriteFile 建文件(含父目录)并返回路径。
func trashWriteFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// trashInjectEXDEV 注入恒 EXDEV 的 rename(模拟跨设备;测后还原)。
func trashInjectEXDEV(t *testing.T) {
	t.Helper()
	orig := filesRenameFunc
	filesRenameFunc = func(string, string) error { return syscall.EXDEV }
	t.Cleanup(func() { filesRenameFunc = orig })
}

// ---------- 配置 ----------

// TestTrashRetainDays 默认 30;合法值持久化;越界 400;已入站条目的 expiresAt 不随配置重算。
func TestTrashRetainDays(t *testing.T) {
	svc, _, alice, _ := trashTestEnv(t, &dbExecRecorder{}, nil, nil)

	if got := svc.RetainDays(); got != trashDefaultRetainDays {
		t.Fatalf("缺省应 %d,实际 %d", trashDefaultRetainDays, got)
	}
	for _, bad := range []int{0, -1, 366, 1000} {
		var he *HTTPError
		if err := svc.SetRetainDays(bad); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("retainDays=%d 应 400,实际 %v", bad, err)
		}
	}
	if err := svc.SetRetainDays(7); err != nil {
		t.Fatal(err)
	}
	if got := svc.RetainDays(); got != 7 {
		t.Fatalf("保存后应 7,实际 %d", got)
	}

	src := trashWriteFile(t, filepath.Join(t.TempDir(), "a.txt"), "x")
	if err := svc.AddFile(alice, src, "/a.txt"); err != nil {
		t.Fatal(err)
	}
	item, err := svc.GetFileItem(alice, 1)
	if err != nil {
		t.Fatal(err)
	}
	wantExpiry := item.DeletedAt.AddDate(0, 0, 7)
	if !item.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("expiresAt 应按入站时配置(7 天)固化:%v vs %v", item.ExpiresAt, wantExpiry)
	}
	if err := svc.SetRetainDays(30); err != nil {
		t.Fatal(err)
	}
	again, _ := svc.GetFileItem(alice, item.ID)
	if !again.ExpiresAt.Equal(item.ExpiresAt) {
		t.Fatal("配置变更不应重算已入站条目的 expiresAt")
	}
}

// ---------- 文件入站 / 列表 / 归属 ----------

// TestTrashAddFile 入站:校验沿用(相对路径/顶层系统目录 400)、不存在跳过、
// 文件与目录(size=递归字节)入站字段快照、归属列表隔离。
func TestTrashAddFile(t *testing.T) {
	svc, _, alice, bob := trashTestEnv(t, &dbExecRecorder{}, nil, nil)
	base := t.TempDir()

	// 相对路径 → 400
	var he *HTTPError
	if err := svc.AddFile(alice, "rel/a.txt", "/a.txt"); !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("相对路径应 400,实际 %v", err)
	}
	// 顶层系统目录 → 400
	if err := svc.AddFile(alice, "/etc", "/etc"); !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("顶层系统目录应 400,实际 %v", err)
	}
	// 不存在 → 跳过
	if err := svc.AddFile(alice, filepath.Join(base, "gone"), "/gone"); err != nil {
		t.Fatalf("不存在路径应跳过: %v", err)
	}

	filePath := trashWriteFile(t, filepath.Join(base, "a.txt"), "hello")
	dirPath := filepath.Join(base, "site")
	trashWriteFile(t, filepath.Join(dirPath, "index.html"), "<html></html>") // 13 字节
	trashWriteFile(t, filepath.Join(dirPath, "sub", "b.txt"), "0123456789")  // 10 字节

	if err := svc.AddFile(alice, filePath, "/a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddFile(alice, dirPath, "/site"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("入站后原文件应消失")
	}

	var items []model.FileTrashItem
	svc.DB.Order("id").Find(&items)
	if len(items) != 2 {
		t.Fatalf("应 2 条,实际 %d", len(items))
	}
	f, d := items[0], items[1]
	if f.Name != "a.txt" || f.IsDir || f.Size != 5 || f.OrigPathView != "/a.txt" ||
		f.UserID != alice.ID || f.OwnerUsername != "alice" || f.OrigPath != filePath {
		t.Fatalf("文件条目不符: %+v", f)
	}
	if !d.IsDir || d.Size != 23 || d.Name != "site" {
		t.Fatalf("目录条目不符(含递归 size): %+v", d)
	}
	// 存储目录保原名,便于人工找回
	if _, err := os.Stat(filepath.Join(d.StorePath, "site")); err != nil {
		t.Fatalf("存储目录应保原名: %v", err)
	}

	// 归属列表隔离
	aliceList, _ := svc.ListFiles(alice)
	bobList, _ := svc.ListFiles(bob)
	rootList, _ := svc.ListFiles(&Viewer{ID: alice.ID + 100, Username: "root", IsAdmin: true})
	if len(aliceList) != 2 || len(bobList) != 0 || len(rootList) != 2 {
		t.Fatalf("列表归属不符: alice=%d bob=%d admin=%d", len(aliceList), len(bobList), len(rootList))
	}
}

// ---------- 文件恢复 ----------

// TestTrashRestoreFile 恢复:目标占用 400(文案用用户视角路径)、成功移回并清行、非本人 404。
func TestTrashRestoreFile(t *testing.T) {
	svc, _, alice, bob := trashTestEnv(t, &dbExecRecorder{}, nil, nil)
	base := t.TempDir()
	src := trashWriteFile(t, filepath.Join(base, "a.txt"), "body")

	if err := svc.AddFile(alice, src, "/view/a.txt"); err != nil {
		t.Fatal(err)
	}
	// 非本人恢复 → 404
	var he *HTTPError
	if err := svc.RestoreFile(bob, 1, src); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("他人恢复应 404,实际 %v", err)
	}
	// 原路径被占用 → 400,文案为用户视角路径
	trashWriteFile(t, src, "occupied")
	err := svc.RestoreFile(alice, 1, src)
	if !errors.As(err, &he) || he.Code != 400 || he.Msg != "原路径已被占用: /view/a.txt" {
		t.Fatalf("占用应 400(用户视角路径),实际 %v", err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	// 正常恢复:文件回到原路径、行清理
	if err := svc.RestoreFile(alice, 1, src); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(src)
	if err != nil || string(data) != "body" {
		t.Fatalf("恢复后内容不符: %q (%v)", data, err)
	}
	var count int64
	svc.DB.Model(&model.FileTrashItem{}).Count(&count)
	if count != 0 {
		t.Fatal("恢复后行应清理")
	}
}

// TestTrashRestoreFileStoreMissing 存储文件丢失 → 404 并自动清行。
func TestTrashRestoreFileStoreMissing(t *testing.T) {
	svc, _, alice, _ := trashTestEnv(t, &dbExecRecorder{}, nil, nil)
	src := trashWriteFile(t, filepath.Join(t.TempDir(), "a.txt"), "x")
	if err := svc.AddFile(alice, src, "/a.txt"); err != nil {
		t.Fatal(err)
	}
	item, _ := svc.GetFileItem(alice, 1)
	if err := os.RemoveAll(item.StorePath); err != nil {
		t.Fatal(err)
	}
	var he *HTTPError
	if err := svc.RestoreFile(alice, 1, src); !errors.As(err, &he) || he.Code != 404 || he.Msg != "回收站文件已丢失" {
		t.Fatalf("存储丢失应 404 固定文案,实际 %v", err)
	}
	var count int64
	svc.DB.Model(&model.FileTrashItem{}).Count(&count)
	if count != 0 {
		t.Fatal("存储丢失应自动清行")
	}
}

// TestTrashFileEXDEV rename 恒 EXDEV 时入站与恢复均回退 复制+删源。
func TestTrashFileEXDEV(t *testing.T) {
	trashInjectEXDEV(t)
	svc, _, alice, _ := trashTestEnv(t, &dbExecRecorder{}, nil, nil)
	base := t.TempDir()
	src := trashWriteFile(t, filepath.Join(base, "dir", "a.txt"), "exdev-body")

	if err := svc.AddFile(alice, filepath.Dir(src), "/dir"); err != nil {
		t.Fatalf("跨设备入站失败: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(src)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("回退复制后源应删除")
	}
	if err := svc.RestoreFile(alice, 1, filepath.Dir(src)); err != nil {
		t.Fatalf("跨设备恢复失败: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil || string(data) != "exdev-body" {
		t.Fatalf("恢复内容不符: %q (%v)", data, err)
	}
}

// ---------- 彻底删 / 清空 ----------

// TestTrashPurgeAndClearFiles purge 删存储+行;清空只影响可见范围(bob 的条目保留),admin 清全量。
func TestTrashPurgeAndClearFiles(t *testing.T) {
	svc, _, alice, bob := trashTestEnv(t, &dbExecRecorder{}, nil, nil)
	base := t.TempDir()

	for _, owner := range []*Viewer{alice, bob} {
		for i := 0; i < 2; i++ {
			p := trashWriteFile(t, filepath.Join(base, owner.Username, string(rune('a'+i))+".txt"), "x")
			if err := svc.AddFile(owner, p, "/"+owner.Username); err != nil {
				t.Fatal(err)
			}
		}
	}
	// alice 清空:仅自己的 2 条
	n, err := svc.ClearFiles(alice)
	if err != nil || n != 2 {
		t.Fatalf("alice 清空应 2 条,实际 %d (%v)", n, err)
	}
	var bobItems []model.FileTrashItem
	svc.DB.Find(&bobItems)
	if len(bobItems) != 2 {
		t.Fatalf("bob 条目应保留 2 条,实际 %d", len(bobItems))
	}
	for _, it := range bobItems {
		if it.UserID == alice.ID {
			t.Fatal("alice 条目应已清空")
		}
	}
	// admin 彻底删单条(含存储)
	item, _ := svc.GetFileItem(bob, bobItems[0].ID)
	if err := svc.PurgeFile(bob, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(item.StorePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("purge 应删除存储目录")
	}
	// admin 清全量
	n, err = svc.ClearFiles(&Viewer{ID: alice.ID + 100, Username: "root", IsAdmin: true})
	if err != nil || n != 1 {
		t.Fatalf("admin 清空应 1 条,实际 %d (%v)", n, err)
	}
	svc.DB.Model(&model.FileTrashItem{}).Count(&n)
	if n != 0 {
		t.Fatal("admin 清空后应无残留")
	}
}

// ---------- 过期清理(固定时钟)----------

// TestTrashCleanupExpired 到期条目(文件+库)存储与行一并清理,未到期保留。
func TestTrashCleanupExpired(t *testing.T) {
	svc, _, alice, _ := trashTestEnv(t, &dbExecRecorder{}, nil, nil)
	base := t.TempDir()
	fresh := trashWriteFile(t, filepath.Join(base, "fresh.txt"), "x")
	if err := svc.AddFile(alice, fresh, "/fresh.txt"); err != nil {
		t.Fatal(err)
	}
	// 手工落一条已过期的文件条目与库条目(过期时间相对当前时钟)
	now := svc.now()
	expiredFile := trashWriteFile(t, filepath.Join(base, "old.txt"), "old")
	storeDir := filepath.Join(svc.filesDir, "manual")
	_ = os.Rename(expiredFile, filepath.Join(storeDir, "old.txt"))
	svc.DB.Create(&model.FileTrashItem{
		Name: "old.txt", OrigPath: expiredFile, OrigPathView: "/old.txt", StorePath: storeDir,
		UserID: alice.ID, OwnerUsername: "alice", DeletedAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour),
	})
	svc.DB.Create(&model.DbTrashItem{
		DbType: trashDbTypeSqlite, Name: "oldblog", StorePath: filepath.Join(svc.dbDir, "old-key"),
		UserID: alice.ID, OwnerUsername: "alice", DeletedAt: now.Add(-48 * time.Hour), ExpiresAt: now.Add(-time.Hour),
	})

	if got := svc.CleanupExpired(); got != 2 {
		t.Fatalf("应清理 2 条,实际 %d", got)
	}
	var files, dbs int64
	svc.DB.Model(&model.FileTrashItem{}).Count(&files)
	svc.DB.Model(&model.DbTrashItem{}).Count(&dbs)
	if files != 1 || dbs != 0 {
		t.Fatalf("清理后残留不符: files=%d dbs=%d", files, dbs)
	}
	if _, err := os.Stat(storeDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("过期文件条目存储应删除")
	}
}

// ---------- MySQL 生命周期 ----------

// trashMysqlEnv 落一台 docker 接入的 MySQL 服务器与 alice 名下的库(含专属账号快照)。
func trashMysqlEnv(t *testing.T, rec *dbExecRecorder, stdin *trashStdinRecorder, dump *trashDumpRecorder) (*TrashService, *Viewer, *Viewer, *model.DbServer, *model.DbDatabase) {
	t.Helper()
	svc, root, alice, _ := trashTestEnv(t, rec, stdin, dump)
	srv := &model.DbServer{Name: "srv-mysql", Type: "mysql", Kind: "docker", ContainerName: "mysql1", Username: "root", Password: "mpw"}
	if err := svc.DB.Create(srv).Error; err != nil {
		t.Fatal(err)
	}
	row := &model.DbDatabase{ServerID: srv.ID, Name: "alice_shop", UserID: alice.ID, Username: "alice_shop", Password: "Pw123456"}
	if err := svc.DB.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	return svc, root, alice, srv, row
}

// TestTrashMysqlDropAndRestore 删库入站(dump 落盘→DROP→删行→写条目)与恢复全流程:
// 重建库/账号(快照凭据)→重放 dump→重建归属行(ownerId=原条目 UserID)→清条目。
func TestTrashMysqlDropAndRestore(t *testing.T) {
	rec := &dbExecRecorder{}
	stdin := &trashStdinRecorder{}
	dump := &trashDumpRecorder{content: "-- mysqldump alice_shop\n"}
	svc, _, alice, srv, row := trashMysqlEnv(t, rec, stdin, dump)
	ctx := context.Background()

	if err := svc.DropMysqlToTrash(ctx, alice, srv.ID, row.Name); err != nil {
		t.Fatalf("删库入站失败: %v", err)
	}
	// dump 命令构造复用 dbBuildDumpCommand:docker exec mysqldump ... alice_shop
	if len(dump.calls) != 1 || dump.calls[0].name != "docker" {
		t.Fatalf("应一次 docker dump,实际 %+v", dump.calls)
	}
	dargs := dump.calls[0].args
	if dargs[len(dargs)-1] != row.Name || !contains(dargs, "mysqldump") {
		t.Fatalf("dump argv 应以库名结尾且含 mysqldump: %v", dargs)
	}
	// 归属行已删、回收站条目已写(快照账号/密码/服务器名/归属)
	var rows int64
	svc.DB.Model(&model.DbDatabase{}).Where("server_id = ? AND name = ?", srv.ID, row.Name).Count(&rows)
	if rows != 0 {
		t.Fatal("归属行应已删除")
	}
	var item model.DbTrashItem
	if err := svc.DB.First(&item).Error; err != nil {
		t.Fatal(err)
	}
	if item.DbType != trashDbTypeMysql || item.Account != "alice_shop" || item.Password != "Pw123456" ||
		item.ServerName != "srv-mysql" || item.UserID != alice.ID || item.OwnerUsername != "alice" ||
		item.Size != int64(len(dump.content)) {
		t.Fatalf("库条目不符: %+v", item)
	}
	if _, err := os.Stat(filepath.Join(item.StorePath, trashDumpFileName)); err != nil {
		t.Fatalf("dump 应落盘: %v", err)
	}
	// DROP DATABASE / DROP USER 已触达(账号删除在 DROP 之后执行)
	dropped := false
	for _, call := range rec.calls {
		for i := 0; i < len(call.args)-1; i++ {
			if call.args[i] == "-e" && strings.Contains(call.args[i+1], "DROP DATABASE") {
				dropped = true
			}
		}
	}
	if !dropped {
		t.Fatalf("应执行 DROP DATABASE,实际调用: %+v", rec.calls)
	}

	// 恢复:SHOW DATABASES(空)→ CREATE DATABASE → CREATE USER/GRANT/FLUSH → stdin 重放 → 归属行
	name, err := svc.RestoreDatabase(ctx, alice, item.ID)
	if err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	if name != row.Name {
		t.Fatalf("恢复返回名不符: %s", name)
	}
	if len(stdin.calls) != 1 || stdin.calls[0].stdin != dump.content {
		t.Fatalf("应重放 dump 内容,实际 %+v", stdin.calls)
	}
	if !contains(stdin.calls[0].args, "-D") {
		t.Fatalf("重放应定库执行(-D),实际 %v", stdin.calls[0].args)
	}
	var restored model.DbDatabase
	if err := svc.DB.Where("server_id = ? AND name = ?", srv.ID, row.Name).First(&restored).Error; err != nil {
		t.Fatalf("归属行应重建: %v", err)
	}
	if restored.UserID != alice.ID || restored.Username != "alice_shop" || restored.Password != "Pw123456" {
		t.Fatalf("归属行快照不符: %+v", restored)
	}
	var count int64
	svc.DB.Model(&model.DbTrashItem{}).Count(&count)
	if count != 0 {
		t.Fatal("恢复后回收站条目应清理")
	}
	if _, err := os.Stat(item.StorePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("恢复后存储目录应清理")
	}
}

// TestTrashMysqlDropDumpFails dump 失败 → 整个请求失败,库与归属行不动,不留存储与条目。
func TestTrashMysqlDropDumpFails(t *testing.T) {
	rec := &dbExecRecorder{}
	dump := &trashDumpRecorder{err: errors.New("exit status 1")}
	svc, _, alice, srv, row := trashMysqlEnv(t, rec, nil, dump)

	var he *HTTPError
	err := svc.DropMysqlToTrash(context.Background(), alice, srv.ID, row.Name)
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "dump: connection refused") {
		t.Fatalf("dump 失败应 400 含 stderr,实际 %v", err)
	}
	var rows, items int64
	svc.DB.Model(&model.DbDatabase{}).Count(&rows)
	svc.DB.Model(&model.DbTrashItem{}).Count(&items)
	if rows != 1 || items != 0 {
		t.Fatalf("dump 失败库不动: rows=%d items=%d", rows, items)
	}
	if len(rec.calls) != 0 {
		t.Fatalf("dump 失败不应触达 mysql CLI,实际 %d 次", len(rec.calls))
	}
}

// TestTrashMysqlRestoreGuards 恢复前置:服务器已删 → 400 固定文案;库已存在 → 400。
func TestTrashMysqlRestoreGuards(t *testing.T) {
	t.Run("服务器已被删除", func(t *testing.T) {
		rec := &dbExecRecorder{}
		dump := &trashDumpRecorder{content: "-- dump\n"}
		svc, _, alice, srv, row := trashMysqlEnv(t, rec, nil, dump)
		ctx := context.Background()
		if err := svc.DropMysqlToTrash(ctx, alice, srv.ID, row.Name); err != nil {
			t.Fatal(err)
		}
		svc.DB.Delete(&model.DbServer{}, srv.ID)
		var item model.DbTrashItem
		svc.DB.First(&item)
		var he *HTTPError
		_, err := svc.RestoreDatabase(ctx, alice, item.ID)
		if !errors.As(err, &he) || he.Code != 400 || he.Msg != "服务器已被删除,无法恢复" {
			t.Fatalf("应 400 固定文案,实际 %v", err)
		}
	})
	t.Run("同名库已存在", func(t *testing.T) {
		rec := &dbExecRecorder{stdout: "alice_shop\n"} // SHOW DATABASES LIKE 命中
		dump := &trashDumpRecorder{content: "-- dump\n"}
		svc, _, alice, srv, row := trashMysqlEnv(t, rec, nil, dump)
		ctx := context.Background()
		if err := svc.DropMysqlToTrash(ctx, alice, srv.ID, row.Name); err != nil {
			t.Fatal(err)
		}
		var item model.DbTrashItem
		svc.DB.First(&item)
		var he *HTTPError
		_, err := svc.RestoreDatabase(ctx, alice, item.ID)
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "同名数据库已存在") {
			t.Fatalf("重名应 400,实际 %v", err)
		}
	})
}

// TestTrashDbOwnership 库条目归属:非本人不可见/不可恢复(404),admin 全量。
func TestTrashDbOwnership(t *testing.T) {
	rec := &dbExecRecorder{}
	dump := &trashDumpRecorder{content: "-- dump\n"}
	svc, root, alice, srv, row := trashMysqlEnv(t, rec, nil, dump)
	ctx := context.Background()
	if err := svc.DropMysqlToTrash(ctx, alice, srv.ID, row.Name); err != nil {
		t.Fatal(err)
	}
	bob := &Viewer{ID: alice.ID + 1, Username: "bob", Role: model.RoleUser}
	if len(mustListDb(t, svc, bob)) != 0 {
		t.Fatal("bob 应看不到 alice 的条目")
	}
	var he *HTTPError
	if _, err := svc.RestoreDatabase(ctx, bob, 1); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 恢复应 404,实际 %v", err)
	}
	if err := svc.PurgeDatabase(bob, 1); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 彻底删应 404,实际 %v", err)
	}
	if len(mustListDb(t, svc, root)) != 1 {
		t.Fatal("admin 应全量可见")
	}
}

// mustListDb ListDatabases 断言无错并返回条目。
func mustListDb(t *testing.T, svc *TrashService, viewer *Viewer) []TrashDbEntry {
	t.Helper()
	entries, err := svc.ListDatabases(viewer)
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	return entries
}

// contains 切片包含断言帮手。
func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// ---------- PostgreSQL 生命周期 ----------

// TestTrashPgDropAndRestore pg_dump 落盘入站 + 恢复(psql stdin 重放)。
func TestTrashPgDropAndRestore(t *testing.T) {
	rec := &dbExecRecorder{}
	stdin := &trashStdinRecorder{}
	dump := &trashDumpRecorder{content: "-- pg_dump shop\n"}
	svc, _, alice, _ := trashTestEnv(t, rec, stdin, dump)
	srv := &model.DbServer{Name: "srv-pg", Type: "postgres", Kind: "docker", ContainerName: "pg1", Username: "postgres", Password: "ppw"}
	svc.DB.Create(srv)
	row := &model.DbDatabase{ServerID: srv.ID, Name: "alice_shop", UserID: alice.ID, Username: "alice_shop", Password: "Pw123456"}
	svc.DB.Create(row)
	ctx := context.Background()

	if err := svc.DropPgToTrash(ctx, alice, srv.ID, row.Name); err != nil {
		t.Fatalf("PG 删库入站失败: %v", err)
	}
	if len(dump.calls) != 1 || dump.calls[0].name != "docker" || !contains(dump.calls[0].args, "pg_dump") {
		t.Fatalf("应一次 docker pg_dump,实际 %+v", dump.calls)
	}
	var item model.DbTrashItem
	svc.DB.First(&item)
	if item.DbType != trashDbTypePg || item.Account != "alice_shop" || item.ServerName != "srv-pg" {
		t.Fatalf("PG 条目不符: %+v", item)
	}

	// 恢复:存在性查询空(psql --csv 无命中)→ 建库/角色 → stdin 重放 → 归属行
	name, err := svc.RestoreDatabase(ctx, alice, item.ID)
	if err != nil {
		t.Fatalf("PG 恢复失败: %v", err)
	}
	if name != "alice_shop" {
		t.Fatalf("恢复名不符: %s", name)
	}
	if len(stdin.calls) != 1 || stdin.calls[0].stdin != "-- pg_dump shop\n" {
		t.Fatalf("应经 stdin 重放 dump,实际 %+v", stdin.calls)
	}
	if !contains(stdin.calls[0].args, "-f") {
		t.Fatalf("psql 重放应 -f - 读 stdin,实际 %v", stdin.calls[0].args)
	}
	var restored model.DbDatabase
	svc.DB.Where("server_id = ? AND name = ?", srv.ID, row.Name).First(&restored)
	if restored.UserID != alice.ID || restored.Username != "alice_shop" {
		t.Fatalf("PG 归属行不符: %+v", restored)
	}
}

// ---------- SQLite 生命周期 ----------

// trashSqliteMake 落一条文件库记录并写磁盘文件(.db 与 -wal)。
func trashSqliteMake(t *testing.T, svc *TrashService, name string, userID uint) *model.DbSqlite {
	t.Helper()
	rec := &model.DbSqlite{Name: name, UserID: userID}
	if err := svc.DB.Create(rec).Error; err != nil {
		t.Fatal(err)
	}
	base := svc.sqlite.Path(name)
	trashWriteFile(t, base, "sqlite-bytes")
	trashWriteFile(t, base+"-wal", "wal-bytes")
	return rec
}

// TestTrashSqliteLifecycle 入站(.db/-wal 移入存储、记录删除、条目快照)→ 恢复(移回+重建行)→ 重名 400。
func TestTrashSqliteLifecycle(t *testing.T) {
	svc, _, alice, _ := trashTestEnv(t, &dbExecRecorder{}, nil, nil)
	rec := trashSqliteMake(t, svc, "blog", alice.ID)

	if err := svc.DropSqliteToTrash(alice, rec.ID); err != nil {
		t.Fatalf("SQLite 入站失败: %v", err)
	}
	base := svc.sqlite.Path("blog")
	for _, p := range []string{base, base + "-wal"} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s 应已移入回收站", p)
		}
	}
	var count int64
	svc.DB.Model(&model.DbSqlite{}).Count(&count)
	if count != 0 {
		t.Fatal("DbSqlite 行应已删除")
	}
	var item model.DbTrashItem
	svc.DB.First(&item)
	if item.DbType != trashDbTypeSqlite || item.Name != "blog" || item.Size != int64(len("sqlite-bytes")+len("wal-bytes")) ||
		item.UserID != alice.ID || item.OwnerUsername != "alice" || item.ServerID != 0 || item.ServerName != "" {
		t.Fatalf("SQLite 条目不符: %+v", item)
	}

	// 恢复:文件移回(含 -wal)+ 行重建(归属原用户)
	if _, err := svc.RestoreDatabase(context.Background(), alice, item.ID); err != nil {
		t.Fatalf("SQLite 恢复失败: %v", err)
	}
	if data, err := os.ReadFile(base); err != nil || string(data) != "sqlite-bytes" {
		t.Fatalf("主库文件应移回: %q (%v)", data, err)
	}
	if _, err := os.Stat(base + "-wal"); err != nil {
		t.Fatalf("-wal 应一并移回: %v", err)
	}
	var restored model.DbSqlite
	svc.DB.Where("name = ?", "blog").First(&restored)
	if restored.UserID != alice.ID {
		t.Fatalf("重建行归属不符: %+v", restored)
	}

	// 重名拦截:面板行或磁盘文件已存在 → 400(恢复出的 blog 行已占名,再造一条同名回收站条目)
	if err := svc.DB.Create(&model.DbTrashItem{
		DbType: trashDbTypeSqlite, Name: "blog", StorePath: filepath.Join(svc.dbDir, "k"),
		UserID: alice.ID, OwnerUsername: "alice", DeletedAt: svc.now(), ExpiresAt: svc.now().AddDate(0, 0, 30),
	}).Error; err != nil {
		t.Fatal(err)
	}
	var he *HTTPError
	_, err := svc.RestoreDatabase(context.Background(), alice, 2)
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "同名文件库已存在") {
		t.Fatalf("重名恢复应 400,实际 %v", err)
	}
}

// TestTrashSqliteDropMissingFile 主库文件缺失 → 退化为直删口径(删行+清残留),不写回收站条目。
func TestTrashSqliteDropMissingFile(t *testing.T) {
	svc, _, alice, _ := trashTestEnv(t, &dbExecRecorder{}, nil, nil)
	rec := &model.DbSqlite{Name: "ghost", UserID: alice.ID}
	svc.DB.Create(rec)

	if err := svc.DropSqliteToTrash(alice, rec.ID); err != nil {
		t.Fatal(err)
	}
	var files, items int64
	svc.DB.Model(&model.DbSqlite{}).Count(&files)
	svc.DB.Model(&model.DbTrashItem{}).Count(&items)
	if files != 0 || items != 0 {
		t.Fatalf("缺文件应直删不入站: files=%d items=%d", files, items)
	}
}

// TestTrashDbPurgeAndClear 库条目彻底删与清空的可见范围口径。
func TestTrashDbPurgeAndClear(t *testing.T) {
	rec := &dbExecRecorder{}
	dump := &trashDumpRecorder{content: "-- dump\n"}
	svc, _, alice, srv, row := trashMysqlEnv(t, rec, nil, dump)
	if err := svc.DropMysqlToTrash(context.Background(), alice, srv.ID, row.Name); err != nil {
		t.Fatal(err)
	}
	var item model.DbTrashItem
	svc.DB.First(&item)

	if err := svc.PurgeDatabase(alice, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(item.StorePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("purge 应删除存储目录")
	}
	var count int64
	svc.DB.Model(&model.DbTrashItem{}).Count(&count)
	if count != 0 {
		t.Fatal("purge 应删行")
	}

	// 清空:再造两条(alice/bob 各一),alice 清空只动自己的
	svc.DB.Create(&model.DbTrashItem{DbType: trashDbTypeSqlite, Name: "a", StorePath: filepath.Join(svc.dbDir, "ka"), UserID: alice.ID, OwnerUsername: "alice", ExpiresAt: svc.now().AddDate(0, 0, 1)})
	svc.DB.Create(&model.DbTrashItem{DbType: trashDbTypeSqlite, Name: "b", StorePath: filepath.Join(svc.dbDir, "kb"), UserID: alice.ID + 1, OwnerUsername: "bob", ExpiresAt: svc.now().AddDate(0, 0, 1)})
	n, err := svc.ClearDatabases(alice)
	if err != nil || n != 1 {
		t.Fatalf("alice 清空应 1 条,实际 %d (%v)", n, err)
	}
	svc.DB.Model(&model.DbTrashItem{}).Count(&count)
	if count != 1 {
		t.Fatalf("bob 条目应保留,实际 %d", count)
	}
}
