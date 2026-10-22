package service

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- 测试辅助(包级符号 pg 前缀,env 断言为本模块新增)----------

// pgExecCall 一次 CLI 调用记录(含 env,密码注入断言用)。
type pgExecCall struct {
	name string
	args []string
	env  []string
}

// pgExecRecorder 可编程假 dbExecFn:记录全部调用(含 env),按脚本返回。
type pgExecRecorder struct {
	calls  []pgExecCall
	stdout string
	stderr string
	err    error
}

func (r *pgExecRecorder) fn(_ context.Context, env []string, name string, args ...string) (string, string, error) {
	r.calls = append(r.calls, pgExecCall{
		name: name,
		args: append([]string(nil), args...),
		env:  append([]string(nil), env...),
	})
	return r.stdout, r.stderr, r.err
}

// lastSQL 返回最近一次调用的 -c 参数。
func (r *pgExecRecorder) lastSQL() string {
	for i := len(r.calls) - 1; i >= 0; i-- {
		args := r.calls[i].args
		for j := 0; j < len(args)-1; j++ {
			if args[j] == "-c" {
				return args[j+1]
			}
		}
	}
	return ""
}

// pgTestService 构造注入假执行器的服务(独立临时 SQLite)。
func pgTestService(t *testing.T, fn dbExecFn) *PgService {
	t.Helper()
	dir := t.TempDir()
	gdb, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); sqlDB.Close() })
	return &PgService{DB: gdb, run: fn}
}

// pgNoopExec 万能假执行:成功、无输出。
func pgNoopExec(_ context.Context, _ []string, _ string, _ ...string) (string, string, error) {
	return "", "", nil
}

// pgStubPsqlLookPath 注入宿主机 psql 客户端探测结果。
func pgStubPsqlLookPath(t *testing.T, found bool) {
	t.Helper()
	orig := pgPsqlLookPath
	if found {
		pgPsqlLookPath = func(string) (string, error) { return "/usr/bin/psql", nil }
	} else {
		pgPsqlLookPath = func(string) (string, error) { return "", errors.New("executable file not found") }
	}
	t.Cleanup(func() { pgPsqlLookPath = orig })
}

// pgMakeServer 落库一台 docker 服务器(type=postgres)。
func pgMakeServer(t *testing.T, svc *PgService) *model.DbServer {
	t.Helper()
	srv, err := svc.CreateServer(&model.DbServer{
		Name: "local-pg", Kind: "docker", ContainerName: "pg16",
		Username: "postgres", Password: "secret", Remark: "test",
	})
	if err != nil {
		t.Fatalf("创建测试服务器失败: %v", err)
	}
	return srv
}

// ---------- CSV 解析 ----------

func TestPgParseCSV(t *testing.T) {
	t.Run("字段内逗号与引号", func(t *testing.T) {
		raw := "id,name,note\n1,\"foo, bar\",\"say \"\"hi\"\"\"\n2,plain,ok\n"
		rows := pgParseCSV(raw)
		want := [][]string{
			{"id", "name", "note"},
			{"1", "foo, bar", `say "hi"`},
			{"2", "plain", "ok"},
		}
		if !reflect.DeepEqual(rows, want) {
			t.Fatalf("解析结果不符:\n got %#v\nwant %#v", rows, want)
		}
	})
	t.Run("空输出返回 nil", func(t *testing.T) {
		if rows := pgParseCSV(""); rows != nil {
			t.Fatalf("空输出应返回 nil,实际 %#v", rows)
		}
		if rows := pgParseCSV("\n"); rows != nil {
			t.Fatalf("仅换行应返回 nil,实际 %#v", rows)
		}
	})
	t.Run("pgFilterStderr 滤空行保留错误", func(t *testing.T) {
		stderr := "\npsql: error: connection to server at \"10.0.0.5\" failed: FATAL:  password authentication failed\n\n"
		got := pgFilterStderr(stderr)
		if strings.Contains(got, "\n") || !strings.Contains(got, "password authentication failed") {
			t.Fatalf("应只剩关键行,got %q", got)
		}
	})
}

// ---------- 命令构造(docker / remote argv 与 env 断言)----------

func TestPgBuildCommandDocker(t *testing.T) {
	srv := &model.DbServer{Kind: "docker", ContainerName: "pg16", Username: "postgres", Password: "secret"}
	name, args, env, err := pgBuildCommand(srv, "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	if name != "docker" {
		t.Fatalf("命令名应为 docker,got %s", name)
	}
	want := []string{
		"exec", "-i", "-e", "PGPASSWORD", "pg16", "psql",
		"-U", "postgres", "-d", "postgres", "--csv", "-v", "ON_ERROR_STOP=1", "-c", "SELECT 1",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("argv 不符:\n got %v\nwant %v", args, want)
	}
	// 密码只能出现在 env,不进 argv
	if !reflect.DeepEqual(env, []string{"PGPASSWORD=secret"}) {
		t.Fatalf("env 不符: %v", env)
	}
	for _, a := range args {
		if strings.Contains(a, "secret") {
			t.Fatalf("密码泄漏进 argv: %v", args)
		}
	}
}

func TestPgBuildCommandRemote(t *testing.T) {
	t.Run("标准端口", func(t *testing.T) {
		pgStubPsqlLookPath(t, true)
		srv := &model.DbServer{Kind: "remote", Host: "10.0.0.5", Port: 5433, Username: "admin", Password: "pw"}
		name, args, env, err := pgBuildCommand(srv, "SELECT 1")
		if err != nil {
			t.Fatal(err)
		}
		if name != "psql" {
			t.Fatalf("命令名应为 psql,got %s", name)
		}
		want := []string{
			"-h", "10.0.0.5", "-p", "5433",
			"-U", "admin", "-d", "postgres", "--csv", "-v", "ON_ERROR_STOP=1", "-c", "SELECT 1",
		}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("argv 不符:\n got %v\nwant %v", args, want)
		}
		if !reflect.DeepEqual(env, []string{"PGPASSWORD=pw"}) {
			t.Fatalf("env 不符: %v", env)
		}
	})
	t.Run("端口缺省 5432", func(t *testing.T) {
		pgStubPsqlLookPath(t, true)
		srv := &model.DbServer{Kind: "remote", Host: "db.example.com", Port: 0, Username: "u", Password: "p"}
		_, args, _, err := pgBuildCommand(srv, "SELECT 1")
		if err != nil {
			t.Fatal(err)
		}
		if args[3] != "5432" {
			t.Fatalf("端口 0 应落 5432,got %v", args)
		}
	})
	t.Run("无 psql 客户端 → 500", func(t *testing.T) {
		pgStubPsqlLookPath(t, false)
		srv := &model.DbServer{Kind: "remote", Host: "10.0.0.5", Port: 5432, Username: "u", Password: "p"}
		_, _, _, err := pgBuildCommand(srv, "SELECT 1")
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 500 {
			t.Fatalf("应返回 500,实际 %v", err)
		}
		if !strings.Contains(he.Msg, "未安装 psql 客户端") {
			t.Fatalf("错误信息应提示安装客户端,got %q", he.Msg)
		}
	})
}

func TestPgDockerArgvEndToEnd(t *testing.T) {
	// 经 ListDatabases 全链路断言:docker argv 完整、-c 为库列表 SQL、结果解析正确
	// (psql --csv 输出首行为列名,内部查询丢弃首行)
	rec := &pgExecRecorder{stdout: "datname,size_mb,encoding\nmydb,12.3,UTF8\n"}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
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
	if !reflect.DeepEqual(call.env, []string{"PGPASSWORD=secret"}) {
		t.Fatalf("env 不符: %v", call.env)
	}
	want := []string{
		"exec", "-i", "-e", "PGPASSWORD", "pg16", "psql",
		"-U", "postgres", "-d", "postgres", "--csv", "-v", "ON_ERROR_STOP=1", "-c", pgListDatabasesSQL,
	}
	if !reflect.DeepEqual(call.args, want) {
		t.Fatalf("argv 不符:\n got %v\nwant %v", call.args, want)
	}
	if !strings.Contains(pgListDatabasesSQL, "NOT datistemplate") {
		t.Fatal("库列表 SQL 应排除模板库")
	}
	if len(list) != 1 || list[0].Name != "mydb" || list[0].SizeMB != 12.3 || list[0].Encoding != "UTF8" {
		t.Fatalf("库列表解析不符: %#v", list)
	}
}

// ---------- 库管理 ----------

func TestPgCreateDropDatabaseSQL(t *testing.T) {
	rec := &pgExecRecorder{}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
	ctx := context.Background()

	if err := svc.CreateDatabase(ctx, srv.ID, "shop_1"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `CREATE DATABASE "shop_1"` {
		t.Fatalf("建库 SQL 不符: %q", got)
	}
	if err := svc.DropDatabase(ctx, srv.ID, "shop_1"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `DROP DATABASE "shop_1"` {
		t.Fatalf("删库 SQL 不符: %q", got)
	}

	// 非法/超长库名 400 且不触达 CLI
	before := len(rec.calls)
	if err := svc.CreateDatabase(ctx, srv.ID, "bad;db"); err == nil {
		t.Fatal("非法库名应拒绝")
	}
	if err := svc.CreateDatabase(ctx, srv.ID, `x"y`); err == nil {
		t.Fatal("含引号库名应拒绝")
	}
	if err := svc.CreateDatabase(ctx, srv.ID, strings.Repeat("a", 65)); err == nil {
		t.Fatal("超长库名应拒绝")
	}
	if err := svc.DropDatabase(ctx, srv.ID, "bad-db"); err == nil {
		t.Fatal("非法库名应拒绝")
	}
	if len(rec.calls) != before {
		t.Fatalf("校验失败不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}
	// 64 字符合法边界
	if err := svc.CreateDatabase(ctx, srv.ID, strings.Repeat("a", 64)); err != nil {
		t.Fatalf("64 字符库名应放行: %v", err)
	}
}

func TestPgDuplicateDatabaseRejected(t *testing.T) {
	// 重名:psql stderr 原样 → 400 且含错误文本
	rec := &pgExecRecorder{
		err:    errors.New("exit status 1"),
		stderr: "psql: error: ERROR:  database \"shop_1\" already exists\n",
	}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
	var he *HTTPError
	err := svc.CreateDatabase(context.Background(), srv.ID, "shop_1")
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("重名应 400,实际 %v", err)
	}
	if !strings.Contains(he.Msg, "already exists") || !strings.HasPrefix(he.Msg, "PostgreSQL 执行失败") {
		t.Fatalf("错误信息不符: %q", he.Msg)
	}
}

// ---------- 角色管理 ----------

func TestPgRoles(t *testing.T) {
	rec := &pgExecRecorder{stdout: "rolname,rolsuper,rolcanlogin\npostgres,t,t\nreader,f,t\nbackup,f,f\n"}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
	ctx := context.Background()

	roles, err := svc.ListRoles(ctx, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	// SQL 层排除 pg_ 前缀;解析 t/f 为布尔
	if !strings.Contains(rec.lastSQL(), `NOT LIKE 'pg\_%'`) {
		t.Fatalf("角色列表 SQL 应排除 pg_ 前缀系统角色,got %q", rec.lastSQL())
	}
	want := []PgRoleInfo{
		{Username: "postgres", Superuser: true, CanLogin: true},
		{Username: "reader", Superuser: false, CanLogin: true},
		{Username: "backup", Superuser: false, CanLogin: false},
	}
	if !reflect.DeepEqual(roles, want) {
		t.Fatalf("角色列表不符:\n got %#v\nwant %#v", roles, want)
	}

	if err := svc.CreateRole(ctx, srv.ID, "reader", "P@ss123"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `CREATE ROLE "reader" LOGIN PASSWORD 'P@ss123'` {
		t.Fatalf("建角色 SQL 不符: %q", got)
	}
	if err := svc.UpdateRolePassword(ctx, srv.ID, "reader", "NewPw2026"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `ALTER ROLE "reader" PASSWORD 'NewPw2026'` {
		t.Fatalf("改密 SQL 不符: %q", got)
	}
	if err := svc.DropRole(ctx, srv.ID, "reader"); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `DROP ROLE "reader"` {
		t.Fatalf("删角色 SQL 不符: %q", got)
	}

	// 角色名白名单 / 密码校验在 CLI 前拦截
	before := len(rec.calls)
	for _, fn := range []func() error{
		func() error { return svc.CreateRole(ctx, srv.ID, "bad-name", "p") },
		func() error { return svc.CreateRole(ctx, srv.ID, "ok", "has'quote") },
		func() error { return svc.CreateRole(ctx, srv.ID, "ok", "中文密码") },
		func() error { return svc.UpdateRolePassword(ctx, srv.ID, "bad name", "p") },
		func() error { return svc.DropRole(ctx, srv.ID, "bad;name") },
	} {
		if err := fn(); err == nil {
			t.Fatal("非法输入应拒绝")
		}
	}
	if len(rec.calls) != before {
		t.Fatalf("校验失败不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

func TestPgDropRoleDependency(t *testing.T) {
	// 有依赖对象时 psql 报错原样 400
	rec := &pgExecRecorder{
		err:    errors.New("exit status 1"),
		stderr: "psql: error: ERROR:  role \"reader\" cannot be dropped because some objects depend on it\nDETAIL:  privileges for database mydb\n",
	}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
	var he *HTTPError
	err := svc.DropRole(context.Background(), srv.ID, "reader")
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("依赖报错应 400,实际 %v", err)
	}
	if !strings.Contains(he.Msg, "cannot be dropped") {
		t.Fatalf("错误信息应含 psql 原文,got %q", he.Msg)
	}
}

// ---------- 授权 ----------

func TestPgGrantRevokeSQL(t *testing.T) {
	rec := &pgExecRecorder{}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
	ctx := context.Background()

	cases := []struct{ privilege, want string }{
		{"all", `GRANT ALL PRIVILEGES ON DATABASE "mydb" TO "u"`},
		{"read", `GRANT CONNECT ON DATABASE "mydb" TO "u"`},
		{"write", `GRANT CONNECT, CREATE, TEMPORARY ON DATABASE "mydb" TO "u"`},
	}
	for _, tc := range cases {
		before := len(rec.calls)
		if err := svc.GrantPrivileges(ctx, srv.ID, "u", "mydb", tc.privilege); err != nil {
			t.Fatal(err)
		}
		calls := rec.calls[before:]
		if len(calls) != 1 {
			t.Fatalf("%s 应恰好一次 GRANT 调用(PostgreSQL 无 FLUSH),实际 %d", tc.privilege, len(calls))
		}
		if got := calls[0].args[len(calls[0].args)-1]; got != tc.want {
			t.Fatalf("%s SQL 不符:\n got %q\nwant %q", tc.privilege, got, tc.want)
		}
	}

	// REVOKE
	before := len(rec.calls)
	if err := svc.RevokeGrants(ctx, srv.ID, "u", "mydb"); err != nil {
		t.Fatal(err)
	}
	calls := rec.calls[before:]
	if len(calls) != 1 {
		t.Fatalf("REVOKE 应恰好一次调用,实际 %d", len(calls))
	}
	if got := calls[0].args[len(calls[0].args)-1]; got != `REVOKE ALL PRIVILEGES ON DATABASE "mydb" FROM "u"` {
		t.Fatalf("REVOKE SQL 不符: %q", got)
	}

	// 非法 privilege / 库名 / 角色名 400 且不触达 CLI
	before = len(rec.calls)
	if err := svc.GrantPrivileges(ctx, srv.ID, "u", "mydb", "drop"); err == nil {
		t.Fatal("非法 privilege 应拒绝")
	}
	if err := svc.GrantPrivileges(ctx, srv.ID, "u", "bad;db", "all"); err == nil {
		t.Fatal("非法库名应拒绝")
	}
	if err := svc.GrantPrivileges(ctx, srv.ID, "bad user", "mydb", "all"); err == nil {
		t.Fatal("非法角色名应拒绝")
	}
	if err := svc.RevokeGrants(ctx, srv.ID, "u", "bad-db"); err == nil {
		t.Fatal("非法库名应拒绝")
	}
	if len(rec.calls) != before {
		t.Fatalf("校验失败不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

// ---------- SQL 控制台 ----------

func TestPgRunQuerySingle(t *testing.T) {
	rec := &pgExecRecorder{stdout: "id,name,note\n1,foo,\"a,b\"\n2,bar,\"say \"\"hi\"\"\"\n"}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)

	res, err := svc.RunQuery(context.Background(), srv.ID, "SELECT id, name, note FROM t;")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Columns, []string{"id", "name", "note"}) {
		t.Fatalf("columns 不符: %#v", res.Columns)
	}
	if len(res.Rows) != 2 || res.Rows[0][2] != "a,b" || res.Rows[1][2] != `say "hi"` {
		t.Fatalf("rows 不符: %#v", res.Rows)
	}
	if res.Truncated {
		t.Fatal("不应截断")
	}
	// 尾部 ; 应被去掉
	call := rec.calls[0]
	if call.args[len(call.args)-1] != "SELECT id, name, note FROM t" {
		t.Fatalf("尾部 ; 应被去掉,实际 %q", call.args[len(call.args)-1])
	}
}

func TestPgRunQueryMultiStatementRejected(t *testing.T) {
	svc := pgTestService(t, pgNoopExec)
	srv := pgMakeServer(t, svc)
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
	if _, err := svc.RunQuery(ctx, srv.ID, "   ;  "); err == nil {
		t.Fatal("空语句应拒绝")
	}
}

func TestPgRunQueryTruncation(t *testing.T) {
	var b strings.Builder
	b.WriteString("id\n")
	for i := 0; i < 600; i++ {
		b.WriteString(strconv.Itoa(i) + "\n")
	}
	rec := &pgExecRecorder{stdout: b.String()}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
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

func TestPgRunQueryNoRows(t *testing.T) {
	rec := &pgExecRecorder{stdout: ""} // 非查询语句无输出
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
	res, err := svc.RunQuery(context.Background(), srv.ID, "UPDATE t SET a=1")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Columns) != 0 || len(res.Rows) != 0 || res.Truncated {
		t.Fatalf("无结果应为空数组,实际 %#v", res)
	}
}

// ---------- 连接测试 ----------

func TestPgTestConnection(t *testing.T) {
	cases := []struct {
		name    string
		stdout  string
		wantMsg string
		wantVer string
	}{
		{
			"正则命中 x.y",
			"version\nPostgreSQL 16.4 (Debian 16.4-1.pgdg120+1) on x86_64-pc-linux-gnu, compiled by gcc\n",
			"连接成功: PostgreSQL 16.4", "16.4",
		},
		{
			"正则未命中回退原始串",
			"version\nsome unexpected version output\n",
			"连接成功: some unexpected version output", "some unexpected version output",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &pgExecRecorder{stdout: tc.stdout}
			svc := pgTestService(t, rec.fn)
			srv := pgMakeServer(t, svc)
			res, err := svc.TestConnection(context.Background(), srv.ID)
			if err != nil {
				t.Fatal(err)
			}
			if res.Message != tc.wantMsg || res.Version != tc.wantVer {
				t.Fatalf("结果不符:\n got {message: %q, version: %q}\nwant {message: %q, version: %q}",
					res.Message, res.Version, tc.wantMsg, tc.wantVer)
			}
			if got := rec.lastSQL(); got != "SELECT version();" {
				t.Fatalf("应执行 SELECT version();,实际 %q", got)
			}
		})
	}

	// 空版本应报错
	rec2 := &pgExecRecorder{stdout: ""}
	svc2 := pgTestService(t, rec2.fn)
	srv2 := pgMakeServer(t, svc2)
	if _, err := svc2.TestConnection(context.Background(), srv2.ID); err == nil {
		t.Fatal("空版本应报错")
	}
}

func TestPgRunSQLTimeout(t *testing.T) {
	rec := &pgExecRecorder{err: context.DeadlineExceeded}
	svc := pgTestService(t, rec.fn)
	srv := pgMakeServer(t, svc)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 外层 ctx 已超时/取消
	var he *HTTPError
	_, err := svc.ListDatabases(ctx, srv.ID)
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "PostgreSQL 执行超时(30s)") {
		t.Fatalf("ctx 取消应 400 超时提示,实际 %v", err)
	}
}

// ---------- 服务器 CRUD ----------

func TestPgServerCRUD(t *testing.T) {
	svc := pgTestService(t, pgNoopExec)
	ctx := context.Background()

	t.Run("docker 缺容器名", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "a", Kind: "docker", Username: "u", Password: "p"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
	t.Run("remote 缺主机", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "a", Kind: "remote", Username: "u", Password: "p"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
	t.Run("创建缺密码", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "a", Kind: "docker", ContainerName: "c", Username: "u"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
	t.Run("remote 端口缺省 5432", func(t *testing.T) {
		srv, err := svc.CreateServer(&model.DbServer{Name: "remote1", Kind: "remote", Host: "h", Username: "u", Password: "p"})
		if err != nil {
			t.Fatal(err)
		}
		if srv.Port != 5432 {
			t.Fatalf("端口应缺省 5432,实际 %d", srv.Port)
		}
	})

	srv := pgMakeServer(t, svc)
	if srv.Type != "postgres" {
		t.Fatalf("Type 应落 postgres,实际 %q", srv.Type)
	}

	t.Run("ListServers 只返回 postgres 接入", func(t *testing.T) {
		if err := svc.DB.Create(&model.DbServer{Name: "my-mysql", Type: "mysql", Kind: "docker", ContainerName: "mysql8", Username: "root", Password: "p"}).Error; err != nil {
			t.Fatal(err)
		}
		servers, err := svc.ListServers()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range servers {
			if s.Type != "postgres" {
				t.Fatalf("不应返回非 postgres 接入: %+v", s)
			}
		}
	})
	t.Run("重名拒绝(跨类型,db_servers.name 全局唯一)", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "my-mysql", Kind: "docker", ContainerName: "c2", Username: "u", Password: "p"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "同名") {
			t.Fatalf("应 400 重名,实际 %v", err)
		}
	})
	t.Run("更新空密码保留旧密码", func(t *testing.T) {
		updated, err := svc.UpdateServer(srv.ID, &model.DbServer{
			Name: "local-pg", Kind: "docker", ContainerName: "pg16",
			Username: "postgres", Password: "", Remark: "改备注",
		})
		if err != nil {
			t.Fatal(err)
		}
		if updated.Password != "secret" {
			t.Fatalf("空密码应保留旧值,实际 %q", updated.Password)
		}
		if updated.Type != "postgres" {
			t.Fatalf("Type 应保持 postgres,实际 %q", updated.Type)
		}
	})
	t.Run("更新不存在 404", func(t *testing.T) {
		_, err := svc.UpdateServer(9999, &model.DbServer{Name: "x", Kind: "docker", ContainerName: "c", Username: "u", Password: "x"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("应 404,实际 %v", err)
		}
	})
	t.Run("非 postgres 服务器对 PG 模块不可见", func(t *testing.T) {
		mysqlSrv := &model.DbServer{Name: "another-mysql", Type: "mysql", Kind: "docker", ContainerName: "m", Username: "root", Password: "p"}
		if err := svc.DB.Create(mysqlSrv).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.GetServer(mysqlSrv.ID); err == nil {
			t.Fatal("mysql 类型服务器应 404")
		}
	})
	t.Run("删除同时清理归属记录", func(t *testing.T) {
		if err := svc.DB.Create(&model.DbDatabase{ServerID: srv.ID, Name: "alice_blog", UserID: 2}).Error; err != nil {
			t.Fatal(err)
		}
		if err := svc.DeleteServer(srv.ID); err != nil {
			t.Fatal(err)
		}
		var count int64
		svc.DB.Model(&model.DbDatabase{}).Where("server_id = ?", srv.ID).Count(&count)
		if count != 0 {
			t.Fatal("归属记录应被清理")
		}
		if err := svc.DeleteServer(srv.ID); err == nil {
			t.Fatal("重复删除应 404")
		}
	})
	_ = ctx
}

// ---------- 普通用户库归属隔离(仿 database_owner_test.go)----------

// pgOwnerEnv 注入假执行器的服务 + 服务器 + 双用户视图。
func pgOwnerEnv(t *testing.T, stdout string) (*PgService, *pgExecRecorder, *Viewer, *Viewer) {
	t.Helper()
	rec := &pgExecRecorder{stdout: stdout}
	svc := pgTestService(t, rec.fn)
	srv := &model.DbServer{Name: "local", Type: "postgres", Kind: "docker", ContainerName: "pg16", Username: "postgres", Password: "p"}
	if err := svc.DB.Create(srv).Error; err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	return svc, rec,
		&Viewer{ID: 1, Username: "root", Role: model.RoleAdmin, IsAdmin: true},
		&Viewer{ID: 2, Username: "alice", Role: model.RoleUser}
}

// TestPgCreateDatabaseForPrefix 普通用户建库自动加用户名前缀并落归属;admin 原样
// (v0.8 admin 建库也落归属行,记账专属账号凭据)。
func TestPgCreateDatabaseForPrefix(t *testing.T) {
	dbStubRandomPassword(t, "Rand0mPw12345678")
	svc, rec, admin, alice := pgOwnerEnv(t, "")

	if _, err := svc.CreateDatabaseFor(context.Background(), alice, 1, "blog", ""); err != nil {
		t.Fatalf("alice 建库失败: %v", err)
	}
	if sql := rec.lastSQL(); !strings.Contains(sql, `"alice_blog"`) {
		t.Fatalf("实际库名应为 alice_blog,SQL: %s", sql)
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

	if _, err := svc.CreateDatabaseFor(context.Background(), admin, 1, "rawdb", ""); err != nil {
		t.Fatalf("admin 建库失败: %v", err)
	}
	if sql := rec.lastSQL(); !strings.Contains(sql, `"rawdb"`) || strings.Contains(sql, "root_rawdb") {
		t.Fatalf("admin 建库不应加前缀,SQL: %s", sql)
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

	if _, err := svc.CreateDatabaseFor(context.Background(), alice, 1, "bad name!", ""); err == nil {
		t.Fatal("非法库名应报错")
	}
	if _, err := svc.CreateDatabaseFor(context.Background(), alice, 1, strings.Repeat("x", 65), ""); err == nil {
		t.Fatal("超长库名应报错")
	}
}

// TestPgListDatabasesForScoping 普通用户仅见自己名下的库;admin 全量。
func TestPgListDatabasesForScoping(t *testing.T) {
	svc, _, admin, alice := pgOwnerEnv(t, "datname,size_mb,encoding\nalice_blog,1.5,UTF8\nother_db,2.0,UTF8\nshop,0.2,UTF8\n")

	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID})

	aliceList, err := svc.ListDatabasesFor(context.Background(), alice, 1)
	if err != nil {
		t.Fatalf("alice 列表失败: %v", err)
	}
	if len(aliceList) != 1 || aliceList[0].Name != "alice_blog" || aliceList[0].Encoding != "UTF8" {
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

// TestPgDropDatabaseForGuard 普通用户仅能删自己的库(否则 404,不触发 SQL);admin 删除清归属行。
func TestPgDropDatabaseForGuard(t *testing.T) {
	svc, rec, admin, alice := pgOwnerEnv(t, "")
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID})

	if err := svc.DropDatabaseFor(context.Background(), alice, 1, "other_db"); err == nil || !strings.Contains(err.Error(), "无权访问") {
		t.Fatalf("删除他人库应 404,实际: %v", err)
	}
	if len(rec.calls) != 0 {
		t.Fatal("越权删除不应触发 psql 命令")
	}
	if err := svc.DropDatabaseFor(context.Background(), alice, 1, "alice_blog"); err != nil {
		t.Fatalf("删除自己的库失败: %v", err)
	}
	if sql := rec.lastSQL(); !strings.Contains(sql, `"alice_blog"`) {
		t.Fatalf("DROP 库名不符,SQL: %s", sql)
	}
	var count int64
	svc.DB.Model(&model.DbDatabase{}).Where("server_id = ? AND name = ?", 1, "alice_blog").Count(&count)
	if count != 0 {
		t.Fatal("归属行应被清理")
	}

	// admin 删除也清归属行
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_shop", UserID: alice.ID})
	if err := svc.DropDatabaseFor(context.Background(), admin, 1, "alice_shop"); err != nil {
		t.Fatalf("admin 删除失败: %v", err)
	}
	svc.DB.Model(&model.DbDatabase{}).Where("name = ?", "alice_shop").Count(&count)
	if count != 0 {
		t.Fatal("admin 删除后归属行应清理")
	}
}
