// 表级管理测试(PostgreSQL):定库 -d argv golden(-d/ORDER BY 主键/LIMIT/OFFSET)、
// to_json 行解析、标识符/主键门禁、归属隔离、export argv golden(PGPASSWORD 在 env)、
// import stdin golden 与 64MB 拒绝、pg_dump 未装 500。
package service

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- 测试辅助 ----------

// pgTablesScript 按「SQL 含关键子串 → stdout」脚本返回的假 psql 执行器(-c 取 SQL;记录 env)。
func pgTablesScript(rec *pgExecRecorder, script map[string]string) dbExecFn {
	return func(_ context.Context, env []string, name string, args ...string) (string, string, error) {
		rec.calls = append(rec.calls, pgExecCall{
			name: name,
			args: append([]string(nil), args...),
			env:  append([]string(nil), env...),
		})
		sql := dbArgAfter(args, "-c")
		for k, v := range script {
			if strings.Contains(sql, k) {
				return v, "", nil
			}
		}
		return "", "", nil
	}
}

// pgTablesEnv 注入脚本执行器与 stdin 记录器的 PG 服务 + docker 服务器 + 三视图(blog 归 alice)。
func pgTablesEnv(t *testing.T, script map[string]string) (*PgService, *pgExecRecorder, *dbStdinRecorder, *Viewer, *Viewer, *Viewer) {
	t.Helper()
	rec := &pgExecRecorder{}
	stdinRec := &dbStdinRecorder{}
	svc := pgTestService(t, pgTablesScript(rec, script))
	svc.runStdin = stdinRec.fn
	srv := &model.DbServer{Name: "local", Type: "postgres", Kind: "docker", ContainerName: "pg16", Username: "postgres", Password: "secret"}
	if err := svc.DB.Create(srv).Error; err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	admin := &Viewer{ID: 1, Username: "root", Role: model.RoleAdmin, IsAdmin: true}
	alice := &Viewer{ID: 2, Username: "alice", Role: model.RoleUser}
	bob := &Viewer{ID: 3, Username: "bob", Role: model.RoleUser}
	if err := svc.DB.Create(&model.DbDatabase{ServerID: srv.ID, Name: "blog", UserID: alice.ID, Username: "blog", Password: "p"}).Error; err != nil {
		t.Fatalf("创建归属行失败: %v", err)
	}
	return svc, rec, stdinRec, admin, alice, bob
}

// pgCSVQuote 构造 psql --csv 的带引号字段(内嵌引号翻倍)。
func pgCSVQuote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// pgStructureSample blog.posts 结构样本(PK id;两个索引:唯一主键索引 + 普通索引)。
// psql --csv 首行为列名,pgRunSQLDB 丢弃。
var pgStructureSample = map[string]string{
	"information_schema.columns": "column_name,data_type,is_nullable,column_default\n" +
		"id,integer,NO,\n" +
		"title,character varying,YES,\n" +
		"views,integer,YES,0\n",
	"PRIMARY KEY": "column_name\nid\n",
	"pg_indexes": "indexname,indexdef\n" +
		pgCSVQuote("posts_pkey") + "," + pgCSVQuote("CREATE UNIQUE INDEX posts_pkey ON public.posts USING btree (id)") + "\n" +
		pgCSVQuote("idx_views") + "," + pgCSVQuote("CREATE INDEX idx_views ON public.posts USING btree (views)") + "\n",
	"COUNT(*)": "count\n3\n",
	// psql --csv 首行为列名(pgRunSQLDB 丢弃),故样本带 to_json 表头
	"to_json": "to_json\n" +
		pgCSVQuote(`{"id":1,"title":"hello","views":3.5}`) + "\n" +
		pgCSVQuote(`{"id":2,"title":"world","views":42}`) + "\n" +
		pgCSVQuote(`{"id":3,"title":null,"views":null}`) + "\n",
}

// pgNoPKSample 无主键表结构样本。
var pgNoPKSample = map[string]string{
	"information_schema.columns": "column_name,data_type,is_nullable,column_default\n" +
		"k,text,NO,\n" +
		"v,integer,YES,\n",
	"PRIMARY KEY": "column_name\n",
	"pg_indexes":  "indexname,indexdef\n",
}

// ---------- 表清单与结构解析 ----------

func TestPgListTablesFor(t *testing.T) {
	svc, _, _, admin, _, _ := pgTablesEnv(t, map[string]string{
		"pg_class": "relname,reltuples,size,comment\n" +
			"posts,42,20480,文章表\n" +
			"logs,-1,0,\n",
	})
	list, err := svc.ListTablesFor(context.Background(), admin, 1, "blog")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("应 2 张表,实际 %#v", list)
	}
	if list[0].Name != "posts" || *list[0].Rows != 42 || *list[0].SizeKB != 20 || list[0].Comment != "文章表" {
		t.Fatalf("posts 条目不符: %+v", list[0])
	}
	if list[1].Rows != nil { // reltuples=-1 → nil
		t.Fatalf("logs Rows 应为 nil: %+v", list[1])
	}
	if *list[1].SizeKB != 0 {
		t.Fatalf("logs SizeKB 应为 0: %+v", list[1])
	}
}

func TestPgTableStructureFor(t *testing.T) {
	svc, _, _, admin, _, _ := pgTablesEnv(t, pgStructureSample)
	st, err := svc.TableStructureFor(context.Background(), admin, 1, "blog", "posts")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Columns) != 3 || len(st.Indexes) != 2 || !reflect.DeepEqual(st.PrimaryKey, []string{"id"}) {
		t.Fatalf("结构骨架不符: %+v", st)
	}
	if st.Columns[0].Key != "PRI" || st.Columns[0].Nullable || st.Columns[0].Default != nil {
		t.Fatalf("id 列不符: %+v", st.Columns[0])
	}
	if st.Columns[2].Default == nil || *st.Columns[2].Default != "0" {
		t.Fatalf("views 默认 0 应保留文本: %+v", st.Columns[2])
	}
	if !st.Indexes[0].Unique || st.Indexes[0].Definition == "" || len(st.Indexes[0].Columns) != 0 {
		t.Fatalf("posts_pkey 应为唯一索引且 Columns 空数组: %+v", st.Indexes[0])
	}
	if st.Indexes[1].Unique {
		t.Fatalf("idx_views 应为普通索引: %+v", st.Indexes[1])
	}
}

// ---------- 数据浏览:argv golden + to_json 行解析 ----------

func TestPgTableRowsForArgvAndParse(t *testing.T) {
	svc, rec, _, admin, _, _ := pgTablesEnv(t, pgStructureSample)
	ctx := context.Background()

	page, err := svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 5 { // 列 + 主键 + 索引 + COUNT + 行查询
		t.Fatalf("应共 5 次 CLI 调用,实际 %d: %v", len(rec.calls), pgAllSQL(rec))
	}
	rowCall := rec.calls[4]
	want := []string{
		"exec", "-i", "-e", "PGPASSWORD", "pg16", "psql",
		"-U", "postgres", "-d", "blog", "--csv", "-v", "ON_ERROR_STOP=1", "-c",
		`SELECT to_json(x) FROM (SELECT * FROM public."posts") x ORDER BY "id" ASC LIMIT 20 OFFSET 0`,
	}
	if rowCall.name != "docker" || !reflect.DeepEqual(rowCall.args, want) {
		t.Fatalf("行查询 argv 不符:\n got %v\nwant %v", rowCall.args, want)
	}
	wantPage := &DbRowsPage{
		Total: 3, Page: 1, PageSize: 20,
		Columns: []string{"id", "title", "views"},
		Rows: [][]any{
			{float64(1), "hello", 3.5},
			{float64(2), "world", float64(42)},
			{float64(3), nil, nil},
		},
	}
	if !reflect.DeepEqual(page, wantPage) {
		t.Fatalf("数据页不符:\n got %#v\nwant %#v", page, wantPage)
	}

	// 排序 + 分页子句
	if _, err := svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "3", "50", "views", "DESC"); err != nil {
		t.Fatal(err)
	}
	got := pgAllSQL(rec)[len(pgAllSQL(rec))-1]
	if !strings.HasSuffix(got, `ORDER BY "views" DESC LIMIT 50 OFFSET 100`) {
		t.Fatalf("排序/分页子句不符: %q", got)
	}

	// pageSize 越界 → 400
	var he *HTTPError
	_, err = svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "", "0", "", "")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pageSize") {
		t.Fatalf("pageSize=0 应 400,实际 %v", err)
	}
	// sort 未命中结构列 → 400
	_, err = svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "", "", "nope", "asc")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "排序字段不在表结构中") {
		t.Fatalf("未知排序列应 400,实际 %v", err)
	}
	// 标识符注入(sort;precheck 在 CLI 前)→ 400 零调用
	before := len(rec.calls)
	_, err = svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "", "", "id;--", "asc")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "标识符仅支持字母、数字与下划线") {
		t.Fatalf("注入 sort 应 400,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatalf("注入 sort 不应触达 CLI")
	}
}

// ---------- 行级写:SQL golden 与主键门禁 ----------

func TestPgRowsWriteSQL(t *testing.T) {
	svc, rec, _, admin, _, _ := pgTablesEnv(t, pgStructureSample)
	ctx := context.Background()

	insertSQL, err := svc.InsertRow(ctx, admin, 1, "blog", "posts", map[string]any{"title": "a'b", "views": float64(1)})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `INSERT INTO public."posts" ("title", "views") VALUES ('a''b', 1)` || got != insertSQL {
		t.Fatalf("INSERT SQL 不符: argv=%q ret=%q", got, insertSQL)
	}

	updateSQL, err := svc.UpdateRow(ctx, admin, 1, "blog", "posts", map[string]any{"id": float64(3)}, map[string]any{"title": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `UPDATE public."posts" SET "title"='x' WHERE "id"=3` || got != updateSQL {
		t.Fatalf("UPDATE SQL 不符: argv=%q ret=%q", got, updateSQL)
	}

	deleteSQL, err := svc.DeleteRow(ctx, admin, 1, "blog", "posts", map[string]any{"id": float64(3)})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `DELETE FROM public."posts" WHERE "id"=3` || got != deleteSQL {
		t.Fatalf("DELETE SQL 不符: argv=%q ret=%q", got, deleteSQL)
	}

	// 空 values / 无主键 / pk 不匹配 → 400
	svcNP, recNP, _, adminNP, _, _ := pgTablesEnv(t, pgNoPKSample)
	var he *HTTPError
	_, err = svcNP.UpdateRow(ctx, adminNP, 1, "blog", "kv", map[string]any{"k": "a"}, map[string]any{"v": float64(1)})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "该表没有主键,无法定位行") {
		t.Fatalf("无主键更新应 400,实际 %v", err)
	}
	// pk 不匹配(有主键结构,但 pk 传了非主键列)→ 400,无写 SQL
	before := len(rec.calls)
	_, err = svc.UpdateRow(ctx, admin, 1, "blog", "posts", map[string]any{"title": "x"}, map[string]any{"title": "x"})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pk 字段必须与表主键完全一致") {
		t.Fatalf("pk 不匹配应 400,实际 %v", err)
	}
	for _, sql := range pgAllSQL(rec)[before:] {
		if strings.HasPrefix(sql, "UPDATE") || strings.HasPrefix(sql, "DELETE") {
			t.Fatalf("门禁失败不应产生写 SQL: %v", pgAllSQL(rec)[before:])
		}
	}
	_, err = svc.InsertRow(ctx, admin, 1, "blog", "posts", map[string]any{})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "values 不能为空") {
		t.Fatalf("空 values 应 400,实际 %v", err)
	}
	for _, sql := range pgAllSQL(recNP) {
		if strings.HasPrefix(sql, "UPDATE") || strings.HasPrefix(sql, "DELETE") {
			t.Fatalf("门禁失败不应产生写 SQL: %v", pgAllSQL(recNP))
		}
	}
}

// ---------- 归属隔离 ----------

func TestPgTablesOwnership(t *testing.T) {
	svc, rec, _, _, alice, bob := pgTablesEnv(t, pgStructureSample)
	ctx := context.Background()

	before := len(rec.calls)
	var he *HTTPError
	_, err := svc.ListTablesFor(ctx, bob, 1, "blog")
	if !errors.As(err, &he) || he.Code != 404 || !strings.Contains(he.Msg, "数据库不存在或无权访问") {
		t.Fatalf("bob 访问 alice 库应 404,实际 %v", err)
	}
	_, err = svc.InsertRow(ctx, bob, 1, "blog", "posts", map[string]any{"id": float64(1)})
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 插入应 404,实际 %v", err)
	}
	err = svc.ImportSQL(ctx, bob, 1, "blog", strings.NewReader("x"))
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 导入应 404,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatalf("404 分支不应触达 CLI")
	}
	if _, err := svc.ListTablesFor(ctx, alice, 1, "blog"); err != nil {
		t.Fatalf("alice 访问自家库失败: %v", err)
	}
	if _, err := svc.ListTablesFor(ctx, &Viewer{ID: 1, IsAdmin: true}, 1, "ghost"); err != nil {
		t.Fatalf("admin 直通失败: %v", err)
	}
}

// ---------- 导出:argv golden(PGPASSWORD 在 env、argv 无密码) ----------

func TestPgExportSQLArgv(t *testing.T) {
	t.Run("docker 单表", func(t *testing.T) {
		svc, rec, _, admin, _, _ := pgTablesEnv(t, nil)
		if _, err := svc.ExportSQL(context.Background(), admin, 1, "blog", "posts"); err != nil {
			t.Fatal(err)
		}
		call := rec.calls[0]
		want := []string{
			"exec", "-i", "-e", "PGPASSWORD", "pg16", "pg_dump",
			"--no-owner", "--no-privileges", "-U", "postgres", "-t", "public.posts", "blog",
		}
		if call.name != "docker" || !reflect.DeepEqual(call.args, want) {
			t.Fatalf("pg_dump argv 不符:\n got %v\nwant %v", call.args, want)
		}
		if !reflect.DeepEqual(call.env, []string{"PGPASSWORD=secret"}) {
			t.Fatalf("密码应经 env PGPASSWORD 注入,实际 env=%v", call.env)
		}
		for _, a := range call.args {
			if strings.Contains(a, "secret") {
				t.Fatalf("密码不得出现在 argv: %v", call.args)
			}
		}
	})
	t.Run("remote 整库", func(t *testing.T) {
		pgStubPsqlLookPath(t, true)
		orig := pgDumpLookPath
		pgDumpLookPath = func(string) (string, error) { return "/usr/bin/pg_dump", nil }
		t.Cleanup(func() { pgDumpLookPath = orig })
		rec := &pgExecRecorder{}
		svc := pgTestService(t, rec.fn)
		srv := &model.DbServer{Type: "postgres", Kind: "remote", Host: "10.0.0.5", Port: 5433, Username: "admin", Password: "rpw"}
		svc.DB.Create(srv)
		if _, err := svc.ExportSQL(context.Background(), &Viewer{ID: 1, IsAdmin: true}, srv.ID, "shop", ""); err != nil {
			t.Fatal(err)
		}
		call := rec.calls[0]
		want := []string{
			"--no-owner", "--no-privileges", "-h", "10.0.0.5", "-p", "5433", "-U", "admin", "shop",
		}
		if call.name != "pg_dump" || !reflect.DeepEqual(call.args, want) || !reflect.DeepEqual(call.env, []string{"PGPASSWORD=rpw"}) {
			t.Fatalf("remote pg_dump 不符:\n name=%s\n got %v\n env=%v", call.name, call.args, call.env)
		}
	})
	t.Run("未装 pg_dump → 500", func(t *testing.T) {
		pgStubPsqlLookPath(t, true)
		orig := pgDumpLookPath
		pgDumpLookPath = func(string) (string, error) { return "", errors.New("not found") }
		t.Cleanup(func() { pgDumpLookPath = orig })
		rec := &pgExecRecorder{}
		svc := pgTestService(t, rec.fn)
		srv := &model.DbServer{Type: "postgres", Kind: "remote", Host: "10.0.0.5", Port: 5432, Username: "admin", Password: "p"}
		svc.DB.Create(srv)
		var he *HTTPError
		_, err := svc.ExportSQL(context.Background(), &Viewer{ID: 1, IsAdmin: true}, srv.ID, "shop", "")
		if !errors.As(err, &he) || he.Code != 500 || !strings.Contains(he.Msg, "未安装 pg_dump") {
			t.Fatalf("应 500 提示安装,实际 %v", err)
		}
		if len(rec.calls) != 0 {
			t.Fatal("未装客户端不应触达 CLI")
		}
	})
	t.Run("超 64MB → 500", func(t *testing.T) {
		svc, _, _, admin, _, _ := pgTablesEnv(t, nil)
		svc.run = func(context.Context, []string, string, ...string) (string, string, error) {
			return strings.Repeat("x", dbExportMaxBytes+1), "", nil
		}
		var he *HTTPError
		_, err := svc.ExportSQL(context.Background(), admin, 1, "blog", "")
		if !errors.As(err, &he) || he.Code != 500 || !strings.Contains(he.Msg, "导出内容过大") {
			t.Fatalf("应 500 导出内容过大,实际 %v", err)
		}
	})
}

// ---------- 导入:stdin 内容 golden + 64MB 拒绝 ----------

func TestPgImportSQLStdin(t *testing.T) {
	t.Run("stdin 内容与 argv golden", func(t *testing.T) {
		svc, _, stdinRec, admin, _, _ := pgTablesEnv(t, nil)
		content := "CREATE TABLE t (id int);\n"
		if err := svc.ImportSQL(context.Background(), admin, 1, "blog", strings.NewReader(content)); err != nil {
			t.Fatal(err)
		}
		if len(stdinRec.calls) != 1 {
			t.Fatalf("应恰好一次 stdin 调用,实际 %d", len(stdinRec.calls))
		}
		call := stdinRec.calls[0]
		if call.stdin != content {
			t.Fatalf("stdin 内容不符:\n got %q\nwant %q", call.stdin, content)
		}
		want := []string{
			"exec", "-i", "-e", "PGPASSWORD", "pg16", "psql",
			"-U", "postgres", "-d", "blog", "-v", "ON_ERROR_STOP=1", "-f", "-",
		}
		if call.name != "docker" || !reflect.DeepEqual(call.args, want) || !reflect.DeepEqual(call.env, []string{"PGPASSWORD=secret"}) {
			t.Fatalf("导入 argv/env 不符:\n name=%s\n got %v\n env=%v", call.name, call.args, call.env)
		}
		for _, a := range call.args {
			if strings.Contains(a, "secret") {
				t.Fatalf("密码不得出现在 argv: %v", call.args)
			}
		}
	})
	t.Run("超 64MB → 400 且不触达 stdin 通道", func(t *testing.T) {
		svc, _, stdinRec, admin, _, _ := pgTablesEnv(t, nil)
		var he *HTTPError
		err := svc.ImportSQL(context.Background(), admin, 1, "blog",
			strings.NewReader(strings.Repeat("x", dbImportMaxBytes+1)))
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "导入文件不能超过 64MB") {
			t.Fatalf("应 400 64MB 拒绝,实际 %v", err)
		}
		if len(stdinRec.calls) != 0 {
			t.Fatalf("超限不应触达 stdin 通道,实际 %d 次", len(stdinRec.calls))
		}
	})
}

// ---------- 条件查询(可视化搜索) ----------

// pgQueryScript 以结构样本为底,覆盖 COUNT 结果与 to_json 行数据(条件查询脚本)。
func pgQueryScript(count, rows string) map[string]string {
	m := make(map[string]string, len(pgStructureSample)+2)
	for k, v := range pgStructureSample {
		m[k] = v
	}
	m["COUNT(*)"] = count
	m["to_json"] = rows
	return m
}

func TestPgQueryTableForContains(t *testing.T) {
	svc, rec, _, admin, _, bob := pgTablesEnv(t, pgQueryScript("count\n2\n",
		"to_json\n"+pgCSVQuote(`{"id":1,"title":"hello","views":3.5}`)+"\n"+
			pgCSVQuote(`{"id":3,"title":null,"views":null}`)+"\n"))
	ctx := context.Background()

	// 字符列(character varying)contains → 直接 LIKE
	res, err := svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "title", Operator: "contains", Value: "a'b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := `SELECT to_json(x) FROM (SELECT * FROM public."posts" WHERE "title" LIKE '%a''b%') x ORDER BY "id" ASC LIMIT 20 OFFSET 0`
	if res.SQL != wantSQL {
		t.Fatalf("SQL 不符:\n got %s\nwant %s", res.SQL, wantSQL)
	}
	// 调用序列:结构(列+主键+索引)→ COUNT → 数据查询;sql 回显与 argv 逐字一致
	if len(rec.calls) != 5 {
		t.Fatalf("应共 5 次 CLI 调用,实际 %d: %v", len(rec.calls), pgAllSQL(rec))
	}
	rowCall := rec.calls[4]
	want := []string{
		"exec", "-i", "-e", "PGPASSWORD", "pg16", "psql",
		"-U", "postgres", "-d", "blog", "--csv", "-v", "ON_ERROR_STOP=1", "-c",
		wantSQL,
	}
	if rowCall.name != "docker" || !reflect.DeepEqual(rowCall.args, want) {
		t.Fatalf("数据查询 argv 不符:\n got %v\nwant %v", rowCall.args, want)
	}
	wantRes := &DbTableQueryResult{
		SQL: wantSQL, Columns: []string{"id", "title", "views"},
		Total: 2, Page: 1, PageSize: 20,
		Rows: [][]any{{float64(1), "hello", 3.5}, {float64(3), nil, nil}},
	}
	if !reflect.DeepEqual(res, wantRes) {
		t.Fatalf("结果不符:\n got %#v\nwant %#v", res, wantRes)
	}

	// 归属隔离:bob 访问他人库 → 404 且零 CLI 调用
	before := len(rec.calls)
	var he *HTTPError
	if _, err := svc.QueryTableFor(ctx, bob, 1, "blog", "posts", &DbQueryRequest{}); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 查询应 404,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatal("404 分支不应触达 CLI")
	}
}

func TestPgQueryTableForNumericLikeCast(t *testing.T) {
	svc, rec, _, admin, _, _ := pgTablesEnv(t, pgQueryScript("count\n0\n", "to_json\n"))
	ctx := context.Background()

	// 数值列 like 族 → "col"::text 强转;字符列直接 LIKE;比较族不加 cast(文本字面量由 PG 按列类型解析)
	res, err := svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{
			{Column: "views", Operator: "contains", Value: "9"},
			{Column: "title", Operator: "like", Value: "a%"},
			{Column: "views", Operator: "eq", Value: "42"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := `SELECT to_json(x) FROM (SELECT * FROM public."posts" WHERE "views"::text LIKE '%9%' AND "title" LIKE 'a%' AND "views" = '42') x ORDER BY "id" ASC LIMIT 20 OFFSET 0`
	if got := rec.lastSQL(); got != wantSQL || res.SQL != wantSQL {
		t.Fatalf("数值列 LIKE cast SQL 不符:\n argv=%q\n ret =%q\nwant %s", got, res.SQL, wantSQL)
	}
}

func TestPgQueryTableForInNullValidation(t *testing.T) {
	svc, rec, _, admin, _, _ := pgTablesEnv(t, pgQueryScript("count\n3\n", "to_json\n"))
	ctx := context.Background()
	var he *HTTPError

	// in 拆分(trim、去空项)+ null/notNull 忽略 value + 空值条件跳过
	res, err := svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{
			{Column: "id", Operator: "in", Value: " 1 , 3 ,"},
			{Column: "views", Operator: "null", Value: "ignored"},
			{Column: "title", Operator: "notNull"},
			{Column: "title", Operator: "contains", Value: "   "}, // 仅空白 → 跳过
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := `SELECT to_json(x) FROM (SELECT * FROM public."posts" WHERE "id" IN ('1', '3') AND "views" IS NULL AND "title" IS NOT NULL) x ORDER BY "id" ASC LIMIT 20 OFFSET 0`
	if res.SQL != wantSQL {
		t.Fatalf("in/null SQL 不符:\n got %s\nwant %s", res.SQL, wantSQL)
	}

	// 值非空但拆分后全为空项 → 400
	_, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "id", Operator: "in", Value: ",,,"}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "拆分后为空") {
		t.Fatalf("in 全空拆分应 400,实际 %v", err)
	}

	// 非法 column → 400,不触发 COUNT/数据查询(仅结构 3 次调用)
	before := len(rec.calls)
	_, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "id; DROP TABLE posts--", Operator: "eq", Value: "1"}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "列不在表内") {
		t.Fatalf("非法 column 应 400,实际 %v", err)
	}
	if len(rec.calls) != before+3 {
		t.Fatalf("非法 column 不应触发 COUNT/数据查询,新增调用 %d", len(rec.calls)-before)
	}

	// 非法 operator → 400;pageSize 负数 → 400
	_, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "title", Operator: "regex", Value: ""}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "不支持的操作符") {
		t.Fatalf("非法 operator 应 400,实际 %v", err)
	}
	_, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{PageSize: -1})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pageSize") {
		t.Fatalf("pageSize=-1 应 400,实际 %v", err)
	}

	// pageSize 超限截 200;page 归一 1
	res, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{Page: 0, PageSize: 500})
	if err != nil {
		t.Fatal(err)
	}
	if res.Page != 1 || res.PageSize != 200 {
		t.Fatalf("分页归一/截断不符: page=%d pageSize=%d", res.Page, res.PageSize)
	}
	if want := `ORDER BY "id" ASC LIMIT 200 OFFSET 0`; !strings.HasSuffix(rec.lastSQL(), want) {
		t.Fatalf("截断后 SQL 不符: %q", rec.lastSQL())
	}

	// 无主键 → 无 ORDER BY;text 列直接 LIKE
	svcNP, recNP, _, adminNP, _, _ := pgTablesEnv(t, pgNoPKSample)
	res, err = svcNP.QueryTableFor(ctx, adminNP, 1, "blog", "kv", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "k", Operator: "endsWith", Value: "x"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL = `SELECT to_json(x) FROM (SELECT * FROM public."kv" WHERE "k" LIKE '%x') x LIMIT 20 OFFSET 0`
	if res.SQL != wantSQL || recNP.lastSQL() != wantSQL {
		t.Fatalf("无主键 SQL 不符:\n ret=%q\n argv=%q\nwant %s", res.SQL, recNP.lastSQL(), wantSQL)
	}
	if strings.Contains(res.SQL, "ORDER BY") {
		t.Fatalf("无主键不应有 ORDER BY: %q", res.SQL)
	}
}
