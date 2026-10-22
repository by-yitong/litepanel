package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- 测试辅助(包级符号 db 前缀,避免与并行特性冲突)----------

// dbExecCall 一次 CLI 调用记录。
type dbExecCall struct {
	name string
	args []string
}

// dbExecRecorder 可编程假 dbExecFn:记录全部调用,按脚本返回。
type dbExecRecorder struct {
	calls  []dbExecCall
	stdout string
	stderr string
	err    error
}

func (r *dbExecRecorder) fn(_ context.Context, _ []string, name string, args ...string) (string, string, error) {
	r.calls = append(r.calls, dbExecCall{name: name, args: append([]string(nil), args...)})
	return r.stdout, r.stderr, r.err
}

// lastSQL 返回最近一次调用的 -e 参数。
func (r *dbExecRecorder) lastSQL() string {
	for i := len(r.calls) - 1; i >= 0; i-- {
		args := r.calls[i].args
		for j := 0; j < len(args)-1; j++ {
			if args[j] == "-e" {
				return args[j+1]
			}
		}
	}
	return ""
}

// dbTestService 构造注入假执行器的服务(独立临时 SQLite)。
func dbTestService(t *testing.T, fn dbExecFn) *DatabaseService {
	t.Helper()
	dir := t.TempDir()
	gdb, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); sqlDB.Close() })
	return &DatabaseService{DB: gdb, run: fn}
}

// dbNoopExec 万能假执行:成功、无输出。
func dbNoopExec(_ context.Context, _ []string, _ string, _ ...string) (string, string, error) {
	return "", "", nil
}

// dbStubMysqlLookPath 注入宿主机 mysql 客户端探测结果。
func dbStubMysqlLookPath(t *testing.T, found bool) {
	t.Helper()
	orig := dbMysqlLookPath
	if found {
		dbMysqlLookPath = func(string) (string, error) { return "/usr/bin/mysql", nil }
	} else {
		dbMysqlLookPath = func(string) (string, error) { return "", errors.New("executable file not found") }
	}
	t.Cleanup(func() { dbMysqlLookPath = orig })
}

// dbMakeServer 落库一台 docker 服务器。
func dbMakeServer(t *testing.T, svc *DatabaseService) *model.DbServer {
	t.Helper()
	srv, err := svc.CreateServer(&model.DbServer{
		Name: "local-mysql", Kind: "docker", ContainerName: "mysql8",
		Username: "root", Password: "secret", Remark: "test",
	})
	if err != nil {
		t.Fatalf("创建测试服务器失败: %v", err)
	}
	return srv
}

// ---------- TSV 反转义 ----------

func TestDBUnescapeTSVField(t *testing.T) {
	cases := []struct {
		name string
		raw  string // Go 源码字面量(\\ 为两个字符)
		want string
	}{
		{"无转义", "plain", "plain"},
		{"反斜杠", `a\\b`, `a\b`},
		{"制表符", `c\td`, "c\td"},
		{"换行", `e\nf`, "e\nf"},
		{"NULL 字面量保留", "NULL", "NULL"},
		{"NUL 不在处理范围", `x\0y`, `x\0y`}, // \0 非约定转义,反斜杠原样保留
		{"转义序列不误吞", `a\\tb`, `a\tb`},   // \\ → \,随后的 t 保持原样(不与 \ 组合)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := dbUnescapeTSVField(tc.raw); got != tc.want {
				t.Fatalf("dbUnescapeTSVField(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestDBParseBatchTSVMixed(t *testing.T) {
	// 一行四字段:值分别为 a\b、c<TAB>d、e<NL>f、NULL
	// mysql --batch 原始输出为:a\\b  \t  c\td  \t  e\nf  \t  NULL
	raw := "a\\\\b\tc\\td\te\\nf\tNULL\nshop\t0.0\tutf8mb4\n"
	rows := dbParseBatchTSV(raw)
	want := [][]string{
		{`a\b`, "c\td", "e\nf", "NULL"},
		{"shop", "0.0", "utf8mb4"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("解析结果不符:\n got %#v\nwant %#v", rows, want)
	}
}

func TestDBParseBatchTSVEmpty(t *testing.T) {
	if rows := dbParseBatchTSV(""); rows != nil {
		t.Fatalf("空输出应返回 nil,实际 %#v", rows)
	}
	if rows := dbParseBatchTSV("\n"); rows != nil {
		t.Fatalf("仅换行应返回 nil,实际 %#v", rows)
	}
}

// ---------- 标识符校验与转义 ----------

func TestDBValidateIdents(t *testing.T) {
	ok := []struct {
		name string
		fn   func(string) error
		v    string
	}{
		{"库名合法", dbValidateDBName, "shop_2024"},
		{"用户名合法", dbValidateUsername, "reader_1"},
		{"host 合法", dbValidateHost, "192.168.1.%"},
		{"host localhost", dbValidateHost, "localhost"},
		{"charset 合法", dbValidateCharset, "utf8mb4"},
	}
	for _, tc := range ok {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.fn(tc.v); err != nil {
				t.Fatalf("%q 应合法,实际 %v", tc.v, err)
			}
		})
	}
	bad := []struct {
		name string
		fn   func(string) error
		v    string
	}{
		{"库名含连字符", dbValidateDBName, "my-db"},
		{"库名注入反引号", dbValidateDBName, "x`y"},
		{"库名含分号", dbValidateDBName, "x;y"},
		{"库名为空", dbValidateDBName, ""},
		{"用户名带引号", dbValidateUsername, "u'p"},
		{"host 带空格", dbValidateHost, "bad host"},
		{"host 带斜杠", dbValidateHost, "a/b"},
		{"charset 带空格", dbValidateCharset, "utf8 mb4"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.fn(tc.v)
			if err == nil {
				t.Fatalf("%q 应被拒绝", tc.v)
			}
			var he *HTTPError
			if !errors.As(err, &he) || he.Code != 400 {
				t.Fatalf("%q 应返回 400,实际 %v", tc.v, err)
			}
		})
	}
}

func TestDBQuoteIdent(t *testing.T) {
	if got := dbQuoteIdent("normal"); got != "`normal`" {
		t.Fatalf("got %s", got)
	}
	if got := dbQuoteIdent("x`y"); got != "`x``y`" {
		t.Fatalf("内嵌反引号应翻倍,got %s", got)
	}
}

func TestDBValidateSQLPassword(t *testing.T) {
	ok := []string{"abc123", "p@ss!2026-", "%^&*()"}
	for _, pw := range ok {
		if err := dbValidateSQLPassword(pw); err != nil {
			t.Fatalf("%q 应合法,实际 %v", pw, err)
		}
	}
	bad := []struct{ name, pw string }{
		{"空密码", ""},
		{"单引号", "ab'cd"},
		{"双引号", `ab"cd`},
		{"反斜杠", `ab\cd`},
		{"非 ASCII 中文", "密码123"},
		{"控制字符", "ab\x01cd"},
		{"非 ASCII é", "abéc"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			var he *HTTPError
			err := dbValidateSQLPassword(tc.pw)
			if !errors.As(err, &he) || he.Code != 400 {
				t.Fatalf("%q 应返回 400,实际 %v", tc.pw, err)
			}
		})
	}
}

// ---------- stderr 警告过滤 ----------

func TestDBFilterStderr(t *testing.T) {
	const warning = "mysql: [Warning] Using a password on the command line interface can be insecure."
	if got := dbFilterStderr(warning + "\n"); got != "" {
		t.Fatalf("纯警告应过滤为空,got %q", got)
	}
	stderr := warning + "\nERROR 1064 (42000) at line 1: You have an error in your SQL syntax\n"
	got := dbFilterStderr(stderr)
	if !strings.Contains(got, "ERROR 1064") {
		t.Fatalf("真实错误应保留,got %q", got)
	}
	if strings.Contains(got, "Warning") {
		t.Fatalf("警告行不应出现在结果中,got %q", got)
	}
	if got := dbFilterStderr("\n\n"); got != "" {
		t.Fatalf("空行应被忽略,got %q", got)
	}
}

func TestDBRunSQLErrWithStderr(t *testing.T) {
	// 命令失败 + stderr 带真实错误 → 400 且信息含错误文本、不含密码警告
	rec := &dbExecRecorder{
		err:    errors.New("exit status 1"),
		stderr: "mysql: [Warning] Using a password on the command line interface can be insecure.\nERROR 1045 (28000): Access denied for user 'root'@'localhost'\n",
	}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	_, err := svc.TestConnection(context.Background(), srv.ID)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("应返回 400,实际 %v", err)
	}
	if !strings.Contains(he.Msg, "Access denied") {
		t.Fatalf("错误信息应含 stderr 内容,got %q", he.Msg)
	}
	if strings.Contains(he.Msg, "[Warning]") {
		t.Fatalf("错误信息不应含密码警告,got %q", he.Msg)
	}

	// 命令失败但仅警告 → 400 且信息不含警告
	rec2 := &dbExecRecorder{err: errors.New("exit status 1"), stderr: warningLine()}
	svc2 := dbTestService(t, rec2.fn)
	srv2 := dbMakeServer(t, svc2)
	_, err = svc2.TestConnection(context.Background(), srv2.ID)
	if !errors.As(err, &he) || he.Code != 400 || strings.Contains(he.Msg, "[Warning]") {
		t.Fatalf("仅警告时应用通用错误信息,实际 %v", err)
	}
}

func warningLine() string {
	return "mysql: [Warning] Using a password on the command line interface can be insecure.\n"
}

// ---------- 命令构造(docker / remote argv 断言)----------

func TestDBBuildCommandDocker(t *testing.T) {
	srv := &model.DbServer{Kind: "docker", ContainerName: "mysql8", Username: "root", Password: "secret"}
	name, args, err := dbBuildCommand(srv, []string{"--batch", "-N"}, "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	if name != "docker" {
		t.Fatalf("命令名应为 docker,got %s", name)
	}
	want := []string{
		"exec", "-i", "mysql8", "mysql",
		"-uroot", "-psecret", "--default-character-set=utf8mb4",
		"--batch", "-N", "-e", "SELECT 1",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("argv 不符:\n got %v\nwant %v", args, want)
	}
}

func TestDBBuildCommandRemote(t *testing.T) {
	t.Run("标准端口", func(t *testing.T) {
		dbStubMysqlLookPath(t, true)
		srv := &model.DbServer{Kind: "remote", Host: "10.0.0.5", Port: 3307, Username: "admin", Password: "pw"}
		name, args, err := dbBuildCommand(srv, []string{"--batch"}, "SELECT 1")
		if err != nil {
			t.Fatal(err)
		}
		if name != "mysql" {
			t.Fatalf("命令名应为 mysql,got %s", name)
		}
		want := []string{
			"-h", "10.0.0.5", "-P", "3307",
			"-uadmin", "-ppw", "--default-character-set=utf8mb4",
			"--batch", "-e", "SELECT 1",
		}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("argv 不符:\n got %v\nwant %v", args, want)
		}
	})
	t.Run("端口缺省 0", func(t *testing.T) {
		dbStubMysqlLookPath(t, true)
		srv := &model.DbServer{Kind: "remote", Host: "db.example.com", Port: 0, Username: "u", Password: "p"}
		_, args, err := dbBuildCommand(srv, nil, "SELECT 1")
		if err != nil {
			t.Fatal(err)
		}
		if args[3] != "3306" {
			t.Fatalf("端口 0 应落 3306,got %v", args)
		}
	})
	t.Run("无 mysql 客户端 → 500", func(t *testing.T) {
		dbStubMysqlLookPath(t, false)
		srv := &model.DbServer{Kind: "remote", Host: "10.0.0.5", Port: 3306, Username: "u", Password: "p"}
		_, _, err := dbBuildCommand(srv, nil, "SELECT 1")
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 500 {
			t.Fatalf("应返回 500,实际 %v", err)
		}
		if !strings.Contains(he.Msg, "未安装 mysql 客户端") {
			t.Fatalf("错误信息应提示安装客户端,got %q", he.Msg)
		}
	})
}

func TestDBDockerArgvEndToEnd(t *testing.T) {
	// 经 ListDatabases 全链路断言:docker 内部查询带 --batch -N 且 -e 为库列表 SQL
	rec := &dbExecRecorder{stdout: "mydb\t12.3\tutf8mb4\n"}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	list, err := svc.ListDatabases(context.Background(), srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("应恰好一次 CLI 调用,实际 %d", len(rec.calls))
	}
	call := rec.calls[0]
	if call.name != "docker" {
		t.Fatalf("命令名应为 docker,got %s", call.name)
	}
	wantPrefix := []string{"exec", "-i", "mysql8", "mysql", "-uroot", "-psecret", "--default-character-set=utf8mb4", "--batch", "-N"}
	if !reflect.DeepEqual(call.args[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("argv 前缀不符:\n got %v\nwant %v", call.args, wantPrefix)
	}
	if len(call.args) != len(wantPrefix)+2 || call.args[len(wantPrefix)] != "-e" || call.args[len(wantPrefix)+1] != dbListSchemasSQL {
		t.Fatalf("-e 应为库列表 SQL,实际 %v", call.args)
	}
	if len(list) != 1 || list[0].Name != "mydb" || list[0].SizeMB != 12.3 || list[0].Charset != "utf8mb4" {
		t.Fatalf("库列表解析不符: %#v", list)
	}
}

// ---------- 服务器 CRUD ----------

func TestDBServerCRUDValidation(t *testing.T) {
	svc := dbTestService(t, dbNoopExec)

	t.Run("docker 缺容器名", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "a", Kind: "docker", Username: "root", Password: "p"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
	t.Run("remote 缺主机", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "a", Kind: "remote", Username: "root", Password: "p"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
	t.Run("非法 kind", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "a", Kind: "ssh", Username: "root", Password: "p"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
	t.Run("创建缺密码", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "a", Kind: "docker", ContainerName: "c", Username: "root"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
	t.Run("remote 端口缺省 3306", func(t *testing.T) {
		srv, err := svc.CreateServer(&model.DbServer{Name: "remote1", Kind: "remote", Host: "h", Username: "root", Password: "p"})
		if err != nil {
			t.Fatal(err)
		}
		if srv.Port != 3306 {
			t.Fatalf("端口应缺省 3306,实际 %d", srv.Port)
		}
	})

	srv := dbMakeServer(t, svc)

	t.Run("重名拒绝", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "local-mysql", Kind: "docker", ContainerName: "c2", Username: "root", Password: "p"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "同名") {
			t.Fatalf("应 400 重名,实际 %v", err)
		}
	})

	t.Run("更新空密码保留旧密码", func(t *testing.T) {
		updated, err := svc.UpdateServer(srv.ID, &model.DbServer{
			Name: "local-mysql", Kind: "docker", ContainerName: "mysql8",
			Username: "root", Password: "", Remark: "改备注",
		})
		if err != nil {
			t.Fatal(err)
		}
		if updated.Password != "secret" {
			t.Fatalf("空密码应保留旧值,实际 %q", updated.Password)
		}
		if updated.Remark != "改备注" {
			t.Fatalf("其余字段应更新,remark=%q", updated.Remark)
		}
	})

	t.Run("更新改名撞他名拒绝", func(t *testing.T) {
		if _, err := svc.CreateServer(&model.DbServer{Name: "r1", Kind: "docker", ContainerName: "c", Username: "root", Password: "p"}); err != nil {
			t.Fatal(err)
		}
		_, err := svc.UpdateServer(srv.ID, &model.DbServer{Name: "r1", Kind: "docker", ContainerName: "c", Username: "root", Password: "x"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})

	t.Run("更新不存在 404", func(t *testing.T) {
		_, err := svc.UpdateServer(9999, &model.DbServer{Name: "x", Kind: "docker", ContainerName: "c", Username: "root", Password: "x"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("应 404,实际 %v", err)
		}
	})

	t.Run("删除后不再出现", func(t *testing.T) {
		if err := svc.DeleteServer(srv.ID); err != nil {
			t.Fatal(err)
		}
		if err := svc.DeleteServer(srv.ID); err == nil {
			t.Fatal("重复删除应 404")
		}
		servers, err := svc.ListServers()
		if err != nil {
			t.Fatal(err)
		}
		// 剩 remote1 与 r1 两台,local-mysql 已删
		if len(servers) != 2 {
			t.Fatalf("应剩 2 台,实际 %d", len(servers))
		}
		for _, s := range servers {
			if s.Name == "local-mysql" {
				t.Fatal("已删除的服务器不应出现在列表")
			}
		}
	})
}

// ---------- 库管理 ----------

func TestDBListDatabasesFiltersSystem(t *testing.T) {
	rec := &dbExecRecorder{stdout: "information_schema\t0\tutf8mb3\nmydb\t12.3\tutf8mb4\nmysql\t2.5\tutf8mb4\nperformance_schema\t0\tutf8mb4\nshop_1\t0\tutf8mb4\nsys\t0\tutf8mb4\n"}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	list, err := svc.ListDatabases(context.Background(), srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "mydb" || list[1].Name != "shop_1" {
		t.Fatalf("应只留用户库,实际 %#v", list)
	}
}

func TestDBCreateDropDatabaseSQL(t *testing.T) {
	rec := &dbExecRecorder{}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	ctx := context.Background()

	if err := svc.CreateDatabase(ctx, srv.ID, "shop_1", ""); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "CREATE DATABASE `shop_1` CHARACTER SET utf8mb4" {
		t.Fatalf("建库 SQL 不符: %q", got)
	}
	if err := svc.CreateDatabase(ctx, srv.ID, "shop_2", "utf8mb3"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "CREATE DATABASE `shop_2` CHARACTER SET utf8mb3" {
		t.Fatalf("自定义字符集 SQL 不符: %q", got)
	}
	if err := svc.DropDatabase(ctx, srv.ID, "shop_1"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "DROP DATABASE `shop_1`" {
		t.Fatalf("删库 SQL 不符: %q", got)
	}

	// 非法库名 400 且不触达 CLI
	before := len(rec.calls)
	if err := svc.CreateDatabase(ctx, srv.ID, "bad;db", ""); err == nil {
		t.Fatal("非法库名应拒绝")
	}
	if err := svc.DropDatabase(ctx, srv.ID, "x`y"); err == nil {
		t.Fatal("非法库名应拒绝")
	}
	if len(rec.calls) != before {
		t.Fatalf("校验失败不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

// ---------- 用户管理 ----------

func TestDBUsersSQL(t *testing.T) {
	rec := &dbExecRecorder{stdout: "reader\t%\nroot\tlocalhost\n"}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	ctx := context.Background()

	users, err := svc.ListUsers(ctx, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 || users[0] != (DbUserInfo{Username: "reader", Host: "%"}) || users[1] != (DbUserInfo{Username: "root", Host: "localhost"}) {
		t.Fatalf("用户列表不符: %#v", users)
	}

	if err := svc.CreateUser(ctx, srv.ID, "reader", "", "P@ss123"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "CREATE USER `reader`@`%` IDENTIFIED BY 'P@ss123'" {
		t.Fatalf("建用户 SQL 不符: %q", got)
	}
	if err := svc.CreateUser(ctx, srv.ID, "reader", "192.168.%.%", "P@ss123"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "CREATE USER `reader`@`192.168.%.%` IDENTIFIED BY 'P@ss123'" {
		t.Fatalf("指定 host SQL 不符: %q", got)
	}
	if err := svc.UpdateUserPassword(ctx, srv.ID, "reader", "%", "NewPw2026"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "ALTER USER `reader`@`%` IDENTIFIED BY 'NewPw2026'" {
		t.Fatalf("改密 SQL 不符: %q", got)
	}
	if err := svc.DropUser(ctx, srv.ID, "reader", "%"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "DROP USER `reader`@`%`" {
		t.Fatalf("删用户 SQL 不符: %q", got)
	}

	// 非法输入在 CLI 前拦截
	before := len(rec.calls)
	for _, fn := range []func() error{
		func() error { return svc.CreateUser(ctx, srv.ID, "bad-name", "", "p") },
		func() error { return svc.CreateUser(ctx, srv.ID, "ok", "bad host", "p") },
		func() error { return svc.CreateUser(ctx, srv.ID, "ok", "", "has'quote") },
		func() error { return svc.CreateUser(ctx, srv.ID, "ok", "", `has\backslash`) },
		func() error { return svc.CreateUser(ctx, srv.ID, "ok", "", "中文密码") },
		func() error { return svc.DropUser(ctx, srv.ID, "bad-name", "%") },
	} {
		if err := fn(); err == nil {
			t.Fatal("非法输入应拒绝")
		}
	}
	if len(rec.calls) != before {
		t.Fatalf("校验失败不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

// ---------- 授权 ----------

func TestDBExtractGrantDatabase(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"GRANT ALL PRIVILEGES ON *.* TO `root`@`localhost` WITH GRANT OPTION", "*"},
		{"GRANT SELECT ON `mydb`.* TO `reader`@`%`", "mydb"},
		{"GRANT SELECT, INSERT ON `shop_1`.* TO `u`@`192.168.1.%`", "shop_1"},
		{"GRANT SELECT ON `mydb`.`t1` TO `u`@`%`", ""}, // 表级授权解析不出
	}
	for _, tc := range cases {
		if got := dbExtractGrantDatabase(tc.raw); got != tc.want {
			t.Fatalf("dbExtractGrantDatabase(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestDBListGrants(t *testing.T) {
	rec := &dbExecRecorder{stdout: "GRANT ALL PRIVILEGES ON *.* TO `root`@`localhost`\nGRANT SELECT ON `mydb`.* TO `u`@`%`\n"}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	grants, err := svc.ListGrants(context.Background(), srv.ID, "u", "%")
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 2 {
		t.Fatalf("应 2 条授权,实际 %d", len(grants))
	}
	if grants[0].Database != "*" || grants[1].Database != "mydb" {
		t.Fatalf("授权库解析不符: %#v", grants)
	}
	if grants[1].Raw == "" {
		t.Fatal("raw 应保留原始语句")
	}
	if got := rec.lastSQL(); got != "SHOW GRANTS FOR `u`@`%`" {
		t.Fatalf("SHOW GRANTS SQL 不符: %q", got)
	}
}

func TestDBGrantRevokeSQL(t *testing.T) {
	rec := &dbExecRecorder{}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	ctx := context.Background()

	cases := []struct{ privilege, want string }{
		{"all", "GRANT ALL PRIVILEGES ON `mydb`.* TO `u`@`%`"},
		{"read", "GRANT SELECT ON `mydb`.* TO `u`@`%`"},
		{"write", "GRANT SELECT,INSERT,UPDATE,DELETE ON `mydb`.* TO `u`@`%`"},
	}
	for _, tc := range cases {
		before := len(rec.calls)
		if err := svc.GrantPrivileges(ctx, srv.ID, "u", "%", "mydb", tc.privilege); err != nil {
			t.Fatal(err)
		}
		calls := rec.calls[before:]
		if len(calls) != 2 {
			t.Fatalf("%s 应产生 GRANT+FLUSH 两次调用,实际 %d", tc.privilege, len(calls))
		}
		if got := calls[0].args[len(calls[0].args)-1]; got != tc.want {
			t.Fatalf("%s SQL 不符:\n got %q\nwant %q", tc.privilege, got, tc.want)
		}
		if calls[1].args[len(calls[1].args)-1] != "FLUSH PRIVILEGES" {
			t.Fatalf("%s 后应紧跟 FLUSH PRIVILEGES", tc.privilege)
		}
	}

	// 全局授权 "*" → *.*
	before := len(rec.calls)
	if err := svc.GrantPrivileges(ctx, srv.ID, "u", "%", "*", "read"); err != nil {
		t.Fatal(err)
	}
	calls := rec.calls[before:]
	if got := calls[0].args[len(calls[0].args)-1]; got != "GRANT SELECT ON *.* TO `u`@`%`" {
		t.Fatalf("全局授权 SQL 不符: %q", got)
	}

	// REVOKE + FLUSH
	before = len(rec.calls)
	if err := svc.RevokeGrants(ctx, srv.ID, "u", "%", "mydb"); err != nil {
		t.Fatal(err)
	}
	calls = rec.calls[before:]
	if len(calls) != 2 {
		t.Fatalf("REVOKE 应产生两次调用,实际 %d", len(calls))
	}
	if got := calls[0].args[len(calls[0].args)-1]; got != "REVOKE ALL PRIVILEGES ON `mydb`.* FROM `u`@`%`" {
		t.Fatalf("REVOKE SQL 不符: %q", got)
	}
	if calls[1].args[len(calls[1].args)-1] != "FLUSH PRIVILEGES" {
		t.Fatal("REVOKE 后应 FLUSH")
	}

	// 非法 privilege 400 且不触达 CLI
	before = len(rec.calls)
	if err := svc.GrantPrivileges(ctx, srv.ID, "u", "%", "mydb", "drop"); err == nil {
		t.Fatal("非法 privilege 应拒绝")
	}
	if err := svc.GrantPrivileges(ctx, srv.ID, "u", "%", "bad;db", "all"); err == nil {
		t.Fatal("非法库名应拒绝")
	}
	if len(rec.calls) != before {
		t.Fatalf("校验失败不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

// ---------- SQL 控制台 ----------

func TestDBRunQuerySingle(t *testing.T) {
	rec := &dbExecRecorder{stdout: "id\tname\n1\tfoo\n2\tbar\n"}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	ctx := context.Background()

	res, err := svc.RunQuery(ctx, srv.ID, "SELECT id, name FROM t;")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Columns, []string{"id", "name"}) {
		t.Fatalf("columns 不符: %#v", res.Columns)
	}
	if len(res.Rows) != 2 || res.Rows[0][1] != "foo" || res.Rows[1][0] != "2" {
		t.Fatalf("rows 不符: %#v", res.Rows)
	}
	if res.Truncated {
		t.Fatal("不应截断")
	}
	// /query 不带 -N(首行为列名)
	call := rec.calls[0]
	hasN := false
	for _, a := range call.args {
		if a == "-N" {
			hasN = true
		}
	}
	if hasN {
		t.Fatalf("/query 不应带 -N,argv: %v", call.args)
	}
	if call.args[len(call.args)-1] != "SELECT id, name FROM t" {
		t.Fatalf("尾部 ; 应被去掉,实际 %q", call.args[len(call.args)-1])
	}
}

func TestDBRunQueryMultiStatementRejected(t *testing.T) {
	svc := dbTestService(t, dbNoopExec)
	srv := dbMakeServer(t, svc)
	ctx := context.Background()

	bad := []string{
		"SELECT 1; SELECT 2;",
		"SELECT 1; DROP TABLE t",
		";;;",
		"SELECT ';' FROM t",
	}
	for _, sql := range bad {
		var he *HTTPError
		_, err := svc.RunQuery(ctx, srv.ID, sql)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("%q 应 400 拒绝,实际 %v", sql, err)
		}
	}
	// 空语句
	if _, err := svc.RunQuery(ctx, srv.ID, "   ;  "); err == nil {
		t.Fatal("空语句应拒绝")
	}
}

func TestDBRunQueryTruncation(t *testing.T) {
	var b strings.Builder
	b.WriteString("id\n")
	for i := 0; i < 600; i++ {
		fmt.Fprintf(&b, "%d\n", i)
	}
	rec := &dbExecRecorder{stdout: b.String()}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	res, err := svc.RunQuery(context.Background(), srv.ID, "SELECT id FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 500 {
		t.Fatalf("应截断至 500 行,实际 %d", len(res.Rows))
	}
	if !res.Truncated {
		t.Fatal("截断后应标记 truncated=true")
	}
	if res.Rows[499][0] != "499" {
		t.Fatalf("第 500 行内容不符: %#v", res.Rows[499])
	}
}

func TestDBRunQueryNoRows(t *testing.T) {
	rec := &dbExecRecorder{stdout: ""} // 非查询语句无输出
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	res, err := svc.RunQuery(context.Background(), srv.ID, "UPDATE t SET a=1")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Columns) != 0 || len(res.Rows) != 0 || res.Truncated {
		t.Fatalf("无结果应为空数组,实际 %#v", res)
	}
}

func TestDBTestConnection(t *testing.T) {
	rec := &dbExecRecorder{stdout: "8.0.36\n"}
	svc := dbTestService(t, rec.fn)
	srv := dbMakeServer(t, svc)
	v, err := svc.TestConnection(context.Background(), srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v != "8.0.36" {
		t.Fatalf("版本不符: %q", v)
	}
	if got := rec.lastSQL(); got != "SELECT VERSION()" {
		t.Fatalf("应执行 SELECT VERSION(),实际 %q", got)
	}

	rec2 := &dbExecRecorder{stdout: ""}
	svc2 := dbTestService(t, rec2.fn)
	srv2 := dbMakeServer(t, svc2)
	if _, err := svc2.TestConnection(context.Background(), srv2.ID); err == nil {
		t.Fatal("空版本应报错")
	}
}

// ---------- remote 全链路 ----------

func TestDBRemoteEndToEnd(t *testing.T) {
	dbStubMysqlLookPath(t, true)
	rec := &dbExecRecorder{stdout: "5.7.44\n"}
	svc := dbTestService(t, rec.fn)
	srv, err := svc.CreateServer(&model.DbServer{
		Name: "remote-db", Kind: "remote", Host: "10.0.0.9", Port: 3307,
		Username: "admin", Password: "rpw",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TestConnection(context.Background(), srv.ID); err != nil {
		t.Fatal(err)
	}
	call := rec.calls[0]
	if call.name != "mysql" {
		t.Fatalf("命令名应为 mysql,实际 %s", call.name)
	}
	want := []string{"-h", "10.0.0.9", "-P", "3307", "-uadmin", "-prpw", "--default-character-set=utf8mb4", "--batch", "-N", "-e", "SELECT VERSION()"}
	if !reflect.DeepEqual(call.args, want) {
		t.Fatalf("remote argv 不符:\n got %v\nwant %v", call.args, want)
	}
}

func TestDBRemoteWithoutClient(t *testing.T) {
	dbStubMysqlLookPath(t, false)
	rec := &dbExecRecorder{stdout: "8.0\n"}
	svc := dbTestService(t, rec.fn)
	srv, err := svc.CreateServer(&model.DbServer{
		Name: "remote-db", Kind: "remote", Host: "10.0.0.9", Port: 3306,
		Username: "admin", Password: "rpw",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.TestConnection(context.Background(), srv.ID)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 500 {
		t.Fatalf("应 500,实际 %v", err)
	}
	if !strings.Contains(he.Msg, "未安装 mysql 客户端") {
		t.Fatalf("错误信息不符: %q", he.Msg)
	}
	if len(rec.calls) != 0 {
		t.Fatal("不应触达 CLI")
	}
}
