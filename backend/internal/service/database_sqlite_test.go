package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- 测试辅助(包级符号 sqlite 前缀,复用 dbExecRecorder)----------

// sqliteStubLookPath 注入宿主机 sqlite3 探测结果。
func sqliteStubLookPath(t *testing.T, found bool) {
	t.Helper()
	orig := dbSqliteLookPath
	if found {
		dbSqliteLookPath = func(string) (string, error) { return "/usr/bin/sqlite3", nil }
	} else {
		dbSqliteLookPath = func(string) (string, error) { return "", errors.New("executable file not found") }
	}
	t.Cleanup(func() { dbSqliteLookPath = orig })
}

// sqliteTestEnv 注入假执行器的服务 + 双用户视图(默认 sqlite3 可用;dir 为独立临时目录)。
func sqliteTestEnv(t *testing.T, rec *dbExecRecorder) (*SqliteService, *Viewer, *Viewer) {
	t.Helper()
	sqliteStubLookPath(t, true)
	dir := t.TempDir()
	gdb, err := OpenDB(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); sqlDB.Close() })
	svc := &SqliteService{DB: gdb, run: rec.fn, dir: filepath.Join(dir, "sqlite")}
	return svc,
		&Viewer{ID: 1, Username: "root", Role: model.RoleAdmin, IsAdmin: true},
		&Viewer{ID: 2, Username: "alice", Role: model.RoleUser}
}

// sqliteMakeFile 落一条文件库记录并写好磁盘文件(内容可选)。
func sqliteMakeFile(t *testing.T, svc *SqliteService, name string, userID uint, content string) *model.DbSqlite {
	t.Helper()
	rec := &model.DbSqlite{Name: name, UserID: userID}
	if err := svc.DB.Create(rec).Error; err != nil {
		t.Fatalf("创建测试文件库记录失败: %v", err)
	}
	if content != "" {
		if err := os.MkdirAll(svc.dir, 0o755); err != nil {
			t.Fatalf("创建 sqlite 目录失败: %v", err)
		}
		if err := os.WriteFile(svc.Path(name), []byte(content), 0o644); err != nil {
			t.Fatalf("写入测试库文件失败: %v", err)
		}
	}
	return rec
}

// ---------- argv 断言 ----------

// TestSqliteCreateFileArgv 建库 argv:sqlite3 <path> "SELECT 1;"(无 -csv);并校验目录创建与归属落库。
func TestSqliteCreateFileArgv(t *testing.T) {
	rec := &dbExecRecorder{}
	svc, _, alice := sqliteTestEnv(t, rec)

	created, err := svc.CreateFile(context.Background(), alice, "blog")
	if err != nil {
		t.Fatalf("建库失败: %v", err)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("应恰好一次 CLI 调用,实际 %d", len(rec.calls))
	}
	call := rec.calls[0]
	if call.name != "sqlite3" {
		t.Fatalf("命令名应为 sqlite3,got %s", call.name)
	}
	want := []string{svc.Path("blog"), "SELECT 1;"}
	if !reflect.DeepEqual(call.args, want) {
		t.Fatalf("argv 不符:\n got %v\nwant %v", call.args, want)
	}
	if created.UserID != alice.ID || created.Name != "blog" {
		t.Fatalf("归属/名称不符: %+v", created)
	}
	if st, err := os.Stat(svc.dir); err != nil || !st.IsDir() {
		t.Fatalf("sqlite 目录应被创建: %v", err)
	}
}

// TestSqliteQueryArgvAndResult 控制台 argv:sqlite3 -csv -header <path> <sql>(尾部 ; 去除);
// CSV 解析含字段内逗号与引号翻倍。
func TestSqliteQueryArgvAndResult(t *testing.T) {
	rec := &dbExecRecorder{stdout: "id,name\r\n1,foo\r\n2,\"bar,baz\"\r\n3,\"say \"\"hi\"\"\"\r\n"}
	svc, _, alice := sqliteTestEnv(t, rec)
	file := sqliteMakeFile(t, svc, "blog", alice.ID, "x")

	res, err := svc.RunQuery(context.Background(), alice, file.ID, "SELECT id, name FROM t;")
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	call := rec.calls[0]
	if call.name != "sqlite3" {
		t.Fatalf("命令名应为 sqlite3,got %s", call.name)
	}
	want := []string{"-csv", "-header", svc.Path("blog"), "SELECT id, name FROM t"}
	if !reflect.DeepEqual(call.args, want) {
		t.Fatalf("argv 不符:\n got %v\nwant %v", call.args, want)
	}
	if !reflect.DeepEqual(res.Columns, []string{"id", "name"}) {
		t.Fatalf("columns 不符: %#v", res.Columns)
	}
	wantRows := [][]string{{"1", "foo"}, {"2", "bar,baz"}, {"3", `say "hi"`}}
	if !reflect.DeepEqual(res.Rows, wantRows) {
		t.Fatalf("rows 不符:\n got %#v\nwant %#v", res.Rows, wantRows)
	}
	if res.Truncated {
		t.Fatal("不应截断")
	}
}

// TestSqliteTablesArgv 表清单 argv 与解析。
func TestSqliteTablesArgv(t *testing.T) {
	rec := &dbExecRecorder{stdout: "posts,5\r\nusers,3\r\n"}
	svc, _, alice := sqliteTestEnv(t, rec)
	file := sqliteMakeFile(t, svc, "blog", alice.ID, "x")

	tables, err := svc.ListTables(context.Background(), alice, file.ID)
	if err != nil {
		t.Fatalf("表清单失败: %v", err)
	}
	call := rec.calls[0]
	if call.name != "sqlite3" {
		t.Fatalf("命令名应为 sqlite3,got %s", call.name)
	}
	want := []string{"-csv", svc.Path("blog"), dbSqliteListTablesSQL}
	if !reflect.DeepEqual(call.args, want) {
		t.Fatalf("argv 不符:\n got %v\nwant %v", call.args, want)
	}
	if !reflect.DeepEqual(tables, []SqliteTableInfo{{Name: "posts", Columns: 5}, {Name: "users", Columns: 3}}) {
		t.Fatalf("表清单不符: %#v", tables)
	}
}

// TestSqliteVacuumArgv VACUUM argv:sqlite3 <path> "VACUUM;"(无 -csv)。
func TestSqliteVacuumArgv(t *testing.T) {
	rec := &dbExecRecorder{}
	svc, _, alice := sqliteTestEnv(t, rec)
	file := sqliteMakeFile(t, svc, "blog", alice.ID, "x")

	if err := svc.Vacuum(context.Background(), alice, file.ID); err != nil {
		t.Fatalf("VACUUM 失败: %v", err)
	}
	call := rec.calls[0]
	if call.name != "sqlite3" {
		t.Fatalf("命令名应为 sqlite3,got %s", call.name)
	}
	want := []string{svc.Path("blog"), "VACUUM;"}
	if !reflect.DeepEqual(call.args, want) {
		t.Fatalf("argv 不符:\n got %v\nwant %v", call.args, want)
	}
}

// ---------- 名称校验与重名 ----------

// TestSqliteCreateFileNameValidation 白名单外名称 400 且不触达 CLI。
func TestSqliteCreateFileNameValidation(t *testing.T) {
	rec := &dbExecRecorder{}
	svc, _, alice := sqliteTestEnv(t, rec)
	ctx := context.Background()

	bad := []string{"", "bad name", "a;b", "x`y", "my-db", "中文", strings.Repeat("a", 65), "a/b"}
	for _, name := range bad {
		var he *HTTPError
		_, err := svc.CreateFile(ctx, alice, name)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("%q 应 400 拒绝,实际 %v", name, err)
		}
	}
	if len(rec.calls) != 0 {
		t.Fatalf("校验失败不应执行 CLI,实际 %d 次", len(rec.calls))
	}
	if _, err := svc.CreateFile(ctx, alice, "a"); err != nil { // 64 字符边界合法
		t.Fatalf("64 字符名称应合法: %v", err)
	}
}

// TestSqliteCreateFileDuplicate 重名 400:面板记录与磁盘文件均算。
func TestSqliteCreateFileDuplicate(t *testing.T) {
	rec := &dbExecRecorder{}
	svc, _, alice := sqliteTestEnv(t, rec)
	ctx := context.Background()

	if _, err := svc.CreateFile(ctx, alice, "blog"); err != nil {
		t.Fatal(err)
	}
	before := len(rec.calls)
	var he *HTTPError
	_, err := svc.CreateFile(ctx, alice, "blog")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "同名文件库已存在") {
		t.Fatalf("记录重名应 400,实际 %v", err)
	}

	// 无记录但磁盘文件已存在(如手工放置/历史残留)→ 400
	if err := os.MkdirAll(svc.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svc.Path("ghost"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateFile(ctx, alice, "ghost")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "磁盘文件已存在") {
		t.Fatalf("磁盘重名应 400,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatalf("重名拒绝不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

// ---------- 单条语句校验 ----------

// TestSqliteRunQueryMultiStatementRejected 多语句/空语句 400 且不触达 CLI(规则同 MySQL)。
func TestSqliteRunQueryMultiStatementRejected(t *testing.T) {
	rec := &dbExecRecorder{}
	svc, _, alice := sqliteTestEnv(t, rec)
	file := sqliteMakeFile(t, svc, "blog", alice.ID, "x")
	ctx := context.Background()

	bad := []string{
		"SELECT 1; SELECT 2;",
		"SELECT 1; DROP TABLE t",
		";;;",
		"SELECT ';' FROM t",
		"   ;  ",
	}
	for _, sql := range bad {
		var he *HTTPError
		_, err := svc.RunQuery(ctx, alice, file.ID, sql)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("%q 应 400 拒绝,实际 %v", sql, err)
		}
	}
	if len(rec.calls) != 0 {
		t.Fatalf("校验失败不应执行 CLI,实际 %d 次", len(rec.calls))
	}
}

// ---------- 行截断与非查询语句 ----------

func TestSqliteRunQueryTruncation(t *testing.T) {
	var b strings.Builder
	b.WriteString("id\r\n")
	for i := 0; i < 600; i++ {
		fmt.Fprintf(&b, "%d\r\n", i)
	}
	rec := &dbExecRecorder{stdout: b.String()}
	svc, _, alice := sqliteTestEnv(t, rec)
	file := sqliteMakeFile(t, svc, "blog", alice.ID, "x")

	res, err := svc.RunQuery(context.Background(), alice, file.ID, "SELECT id FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 500 || !res.Truncated {
		t.Fatalf("应截断至 500 行并标记,实际 %d 行 truncated=%v", len(res.Rows), res.Truncated)
	}
	if res.Rows[499][0] != "499" {
		t.Fatalf("第 500 行内容不符: %#v", res.Rows[499])
	}
}

func TestSqliteRunQueryNoOutput(t *testing.T) {
	rec := &dbExecRecorder{stdout: ""} // 非 SELECT 语句无输出
	svc, _, alice := sqliteTestEnv(t, rec)
	file := sqliteMakeFile(t, svc, "blog", alice.ID, "x")

	res, err := svc.RunQuery(context.Background(), alice, file.ID, "UPDATE t SET a=1")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Columns) != 0 || len(res.Rows) != 0 || res.Truncated {
		t.Fatalf("无结果应为空数组,实际 %#v", res)
	}
}

// ---------- CSV 解析 ----------

func TestSqliteParseCSV(t *testing.T) {
	cases := []struct {
		name  string
		stdin string
		want  [][]string
	}{
		{"普通行", "a,b\r\nc,d\r\n", [][]string{{"a", "b"}, {"c", "d"}}},
		{"字段内逗号", `1,"a,b"` + "\r\n", [][]string{{"1", "a,b"}}},
		{"内嵌引号翻倍", `1,"say ""hi"""` + "\r\n", [][]string{{"1", `say "hi"`}}},
		{"字段内换行", "1,\"a\nb\"\r\n", [][]string{{"1", "a\nb"}}},
		{"数值不引", "8\n", [][]string{{"8"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := dbSqliteParseCSV(tc.stdin)
			if err != nil {
				t.Fatalf("解析失败: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("解析结果不符:\n got %#v\nwant %#v", got, tc.want)
			}
		})
	}
	t.Run("空输出", func(t *testing.T) {
		for _, in := range []string{"", "\r\n", "  \n"} {
			if got, err := dbSqliteParseCSV(in); err != nil || got != nil {
				t.Fatalf("%q 应返回 nil,实际 %#v (%v)", in, got, err)
			}
		}
	})
}

// ---------- 归属隔离(仿 database_owner_test.go)----------

// TestSqliteOwnershipScoping admin 全量 vs 普通用户仅自己;ownerName 填充;
// 磁盘大小/表数来自 os.Stat + count 查询,文件缺失 → -1 且不触发 CLI。
func TestSqliteOwnershipScoping(t *testing.T) {
	rec := &dbExecRecorder{stdout: "8\r\n"}
	svc, admin, alice := sqliteTestEnv(t, rec)
	ctx := context.Background()

	// 落两个真实用户(ownerName 填充依赖 users 表;id 与 Viewer 对齐)
	svc.DB.Create(&model.User{Username: "root", Password: "x", Role: model.RoleAdmin, Status: model.UserStatusEnabled})
	svc.DB.Create(&model.User{Username: "alice", Password: "x", Role: model.RoleUser, Status: model.UserStatusEnabled})

	aliceFile, err := svc.CreateFile(ctx, alice, "blog")
	if err != nil {
		t.Fatal(err)
	}
	adminFile, err := svc.CreateFile(ctx, admin, "shop")
	if err != nil {
		t.Fatal(err)
	}
	// blog 落磁盘文件(内容定长,便于断言 sizeBytes);shop 无文件
	if err := os.WriteFile(svc.Path("blog"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}

	aliceList, err := svc.ListFiles(ctx, alice)
	if err != nil {
		t.Fatalf("alice 列表失败: %v", err)
	}
	// 列表统计:仅为存在磁盘文件的 blog 执行一次 count 查询(shop 缺文件跳过 CLI)
	if want := 3; len(rec.calls) != want { // 2 次建库 + blog 统计 1 次
		t.Fatalf("建库+alice 列表应共 %d 次 CLI 调用,实际 %d", want, len(rec.calls))
	}
	statCall := rec.calls[len(rec.calls)-1]
	if !reflect.DeepEqual(statCall.args, []string{"-csv", svc.Path("blog"), dbSqliteCountTablesSQL}) {
		t.Fatalf("统计 argv 不符: %v", statCall.args)
	}
	if len(aliceList) != 1 {
		t.Fatalf("alice 应只见自己的 1 个库,实际: %+v", aliceList)
	}
	a := aliceList[0]
	if a.Name != "blog" || a.OwnerID != alice.ID || a.OwnerName != "alice" || a.SizeBytes != 10 || a.Tables != 8 {
		t.Fatalf("alice 条目不符: %+v", a)
	}

	adminList, err := svc.ListFiles(ctx, admin)
	if err != nil {
		t.Fatalf("admin 列表失败: %v", err)
	}
	if len(adminList) != 2 {
		t.Fatalf("admin 应全量 2 个库,实际: %d", len(adminList))
	}
	for _, f := range adminList {
		if f.Name == "shop" && (f.SizeBytes != dbSqliteMissing || f.Tables != dbSqliteMissing) {
			t.Fatalf("文件缺失应 sizeBytes/tables=-1,实际: %+v", f)
		}
	}
	// admin 列表同样只统计存在的 blog 文件(shop 缺文件跳过 CLI)
	if want := 4; len(rec.calls) != want {
		t.Fatalf("admin 列表后应共 %d 次 CLI 调用,实际 %d", want, len(rec.calls))
	}

	// 普通用户删除他人文件库 → 404,记录保留
	var he *HTTPError
	err = svc.DeleteFile(alice, adminFile.ID)
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("删除他人库应 404,实际 %v", err)
	}
	var count int64
	svc.DB.Model(&model.DbSqlite{}).Where("id = ?", adminFile.ID).Count(&count)
	if count != 1 {
		t.Fatal("越权删除不应动记录")
	}

	// 删除自己的 → 记录清理
	if err := svc.DeleteFile(alice, aliceFile.ID); err != nil {
		t.Fatalf("删除自己的库失败: %v", err)
	}
	svc.DB.Model(&model.DbSqlite{}).Where("id = ?", aliceFile.ID).Count(&count)
	if count != 0 {
		t.Fatal("删除后记录应清理")
	}

	// 表清单/控制台/VACUUM 同样受归属限制
	if _, err := svc.ListTables(ctx, alice, adminFile.ID); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("他人表清单应 404,实际 %v", err)
	}
	if _, err := svc.RunQuery(ctx, alice, adminFile.ID, "SELECT 1"); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("他人控制台应 404,实际 %v", err)
	}
	if err := svc.Vacuum(ctx, alice, adminFile.ID); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("他人 VACUUM 应 404,实际 %v", err)
	}
	// admin 可操作普通用户的库
	if err := svc.Vacuum(ctx, admin, adminFile.ID); err != nil {
		t.Fatalf("admin VACUUM 失败: %v", err)
	}
}

// ---------- 删除清理 -wal/-shm ----------

// TestSqliteDeleteCleansSidecarFiles 删除推导 <name>.db / <name>.db-wal / <name>.db-shm 三个路径,
// 同目录其他文件不受影响;重复删除 404。
func TestSqliteDeleteCleansSidecarFiles(t *testing.T) {
	rec := &dbExecRecorder{}
	svc, admin, _ := sqliteTestEnv(t, rec)
	file := sqliteMakeFile(t, svc, "blog", admin.ID, "x")

	if err := os.MkdirAll(svc.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := svc.Path("blog")
	for _, p := range []string{base, base + "-wal", base + "-shm"} {
		if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	other := svc.Path("other")
	if err := os.WriteFile(other, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := svc.DeleteFile(admin, file.ID); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	for _, p := range []string{base, base + "-wal", base + "-shm"} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s 应被删除,stat err=%v", p, err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("无关文件不应被删除: %v", err)
	}
	var count int64
	svc.DB.Model(&model.DbSqlite{}).Count(&count)
	if count != 0 {
		t.Fatal("记录应被删除")
	}
	var he *HTTPError
	if err := svc.DeleteFile(admin, file.ID); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("重复删除应 404,实际 %v", err)
	}
}

// ---------- 错误映射 ----------

// TestSqliteWithoutClient 未装 sqlite3 → 500,且不触达 CLI。
func TestSqliteWithoutClient(t *testing.T) {
	rec := &dbExecRecorder{stdout: "1\r\n"}
	svc, _, alice := sqliteTestEnv(t, rec)
	sqliteStubLookPath(t, false) // 覆盖默认注入:模拟未安装

	_, err := svc.CreateFile(context.Background(), alice, "blog")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 500 {
		t.Fatalf("应 500,实际 %v", err)
	}
	if !strings.Contains(he.Msg, "未安装 sqlite3") {
		t.Fatalf("错误信息应提示安装 sqlite3,got %q", he.Msg)
	}
	if len(rec.calls) != 0 {
		t.Fatal("不应触达 CLI")
	}
}

// TestSqliteExecErrorMapping stderr 首行 → 400;超时 → 400 超时文案。
func TestSqliteExecErrorMapping(t *testing.T) {
	t.Run("stderr 首行进错误信息", func(t *testing.T) {
		rec := &dbExecRecorder{err: errors.New("exit status 1"), stderr: "Runtime error: database is locked\nsecond line\n"}
		svc, _, alice := sqliteTestEnv(t, rec)
		file := sqliteMakeFile(t, svc, "blog", alice.ID, "x")

		_, err := svc.RunQuery(context.Background(), alice, file.ID, "SELECT 1")
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
		if !strings.Contains(he.Msg, "SQLite 执行失败: Runtime error: database is locked") {
			t.Fatalf("错误信息应含 stderr 首行,got %q", he.Msg)
		}
		if strings.Contains(he.Msg, "second line") {
			t.Fatalf("错误信息不应含 stderr 第二行,got %q", he.Msg)
		}
	})
	t.Run("ctx 超时", func(t *testing.T) {
		rec := &dbExecRecorder{err: errors.New("signal: killed")}
		svc, _, alice := sqliteTestEnv(t, rec)
		file := sqliteMakeFile(t, svc, "blog", alice.ID, "x")

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var he *HTTPError
		_, err := svc.RunQuery(ctx, alice, file.ID, "SELECT slow()")
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "SQLite 执行超时(30s)") {
			t.Fatalf("应 400 超时文案,实际 %v", err)
		}
	})
}
