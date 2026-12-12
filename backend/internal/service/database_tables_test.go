// 表级管理测试(MySQL + 共用构件):标识符注入拒绝(零调用)、dbSQLLiteral golden、
// rows argv golden(-D/ORDER BY 主键/LIMIT/OFFSET)、主键门禁、归属隔离、
// export argv golden(MYSQL_PWD 在 env)、import stdin golden 与 64MB 拒绝、分页校验。
package service

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- 测试辅助 ----------

// dbStdinCall 一次 stdin 执行记录(含 env 与 stdin 内容)。
type dbStdinCall struct {
	env   []string
	name  string
	args  []string
	stdin string
}

// dbStdinRecorder 可编程假 dbStdinExecFn:记录全部调用,按脚本返回。
type dbStdinRecorder struct {
	calls  []dbStdinCall
	stdout string
	stderr string
	err    error
}

func (r *dbStdinRecorder) fn(_ context.Context, env []string, stdin io.Reader, name string, args ...string) (string, string, error) {
	b, _ := io.ReadAll(stdin)
	r.calls = append(r.calls, dbStdinCall{
		env:   append([]string(nil), env...),
		name:  name,
		args:  append([]string(nil), args...),
		stdin: string(b),
	})
	return r.stdout, r.stderr, r.err
}

// dbTablesScript 按「SQL 含关键子串 → stdout」脚本返回的假 mysql 执行器(未命中返回空)。
func dbTablesScript(rec *dbExecRecorder, script map[string]string) dbExecFn {
	return func(_ context.Context, _ []string, name string, args ...string) (string, string, error) {
		rec.calls = append(rec.calls, dbExecCall{name: name, args: append([]string(nil), args...)})
		sql := dbArgAfter(args, "-e")
		for k, v := range script {
			if strings.Contains(sql, k) {
				return v, "", nil
			}
		}
		return "", "", nil
	}
}

// dbTablesEnv 注入脚本执行器与 stdin 记录器的 MySQL 服务 + docker 服务器 + 三视图。
// 归属:blog 库落在 alice 名下。
func dbTablesEnv(t *testing.T, script map[string]string) (*DatabaseService, *dbExecRecorder, *dbStdinRecorder, *Viewer, *Viewer, *Viewer) {
	t.Helper()
	rec := &dbExecRecorder{}
	stdinRec := &dbStdinRecorder{}
	svc := dbTestService(t, dbTablesScript(rec, script))
	svc.runStdin = stdinRec.fn
	srv := &model.DbServer{Name: "local", Kind: "docker", ContainerName: "mysql8", Username: "root", Password: "secret"}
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

// dbMysqlStructureSample blog.posts 结构样本:id PRI 自增、title 默认 NULL、views 默认 0;
// 索引 PRIMARY(id) + idx_views(views,非唯一)。
var dbMysqlStructureSample = map[string]string{
	"information_schema.COLUMNS": "id\tint unsigned\tNO\tPRI\tNULL\tauto_increment\t\n" +
		"title\tvarchar(200)\tYES\t\tNULL\t\t标题\n" +
		"views\tint\tYES\t\t0\t\t\n",
	"information_schema.STATISTICS": "PRIMARY\t0\t1\tid\nidx_views\t1\t1\tviews\n",
	"COUNT(*)":                      "3\n",
	"JSON_ARRAY":                    "[1, \"hello\", 3.5]\n[2, \"world\", 42]\n[3, null, null]\n",
}

// dbMysqlNoPKSample 无主键表结构样本(STATISTICS 空)。
var dbMysqlNoPKSample = map[string]string{
	"information_schema.COLUMNS": "k\tvarchar(10)\tNO\t\tNULL\t\t\n" +
		"v\tint\tYES\t\tNULL\t\t\n",
	"information_schema.STATISTICS": "",
}

// ---------- 共用构件 ----------

func TestDbSQLLiteralGolden(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"nil → NULL", nil, "NULL"},
		{"true → TRUE", true, "TRUE"},
		{"false → FALSE", false, "FALSE"},
		{"整数浮点 1 → 1", float64(1), "1"},
		{"小数 1.5 → 1.5", 1.5, "1.5"},
		{"字符串单引号加倍", "a'b", "'a''b'"},
		{"普通字符串", "hello", "'hello'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := dbSQLLiteral(tc.in)
			if err != nil {
				t.Fatalf("dbSQLLiteral(%v) 报错: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("dbSQLLiteral(%v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
	t.Run("不支持的值类型 → 400", func(t *testing.T) {
		var he *HTTPError
		_, err := dbSQLLiteral(map[string]any{"a": 1})
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "不支持的值类型") {
			t.Fatalf("map 值应 400,实际 %v", err)
		}
	})
}

func TestDbRowsPageParams(t *testing.T) {
	cols := []string{"id", "title"}
	t.Run("缺省值", func(t *testing.T) {
		page, size, sort, dir, err := dbRowsPageParams("", "", "", "", cols)
		if err != nil || page != 1 || size != 20 || sort != "" || dir != "" {
			t.Fatalf("缺省应 page=1 size=20 无排序,实际 %d/%d/%q/%q (%v)", page, size, sort, dir, err)
		}
	})
	t.Run("page 小于 1 归一为 1", func(t *testing.T) {
		page, _, _, _, err := dbRowsPageParams("0", "", "", "", cols)
		if err != nil || page != 1 {
			t.Fatalf("page=0 应归一为 1,实际 %d (%v)", page, err)
		}
	})
	t.Run("pageSize 越界 400", func(t *testing.T) {
		for _, s := range []string{"0", "201", "-5", "abc"} {
			var he *HTTPError
			_, _, _, _, err := dbRowsPageParams("", s, "", "", cols)
			if !errors.As(err, &he) || he.Code != 400 {
				t.Fatalf("pageSize=%q 应 400,实际 %v", s, err)
			}
		}
	})
	t.Run("边界 1 与 200 放行", func(t *testing.T) {
		if _, size, _, _, err := dbRowsPageParams("", "1", "", "", cols); err != nil || size != 1 {
			t.Fatalf("pageSize=1 应放行: %v", err)
		}
		if _, size, _, _, err := dbRowsPageParams("", "200", "", "", cols); err != nil || size != 200 {
			t.Fatalf("pageSize=200 应放行: %v", err)
		}
	})
	t.Run("sort/order 只传一个 → 400", func(t *testing.T) {
		var he *HTTPError
		_, _, _, _, err := dbRowsPageParams("", "", "id", "", cols)
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "必须同时提供") {
			t.Fatalf("只传 sort 应 400,实际 %v", err)
		}
		_, _, _, _, err = dbRowsPageParams("", "", "", "asc", cols)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("只传 order 应 400,实际 %v", err)
		}
	})
	t.Run("order 非法值 → 400", func(t *testing.T) {
		var he *HTTPError
		_, _, _, _, err := dbRowsPageParams("", "", "id", "random", cols)
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "asc 或 desc") {
			t.Fatalf("非法 order 应 400,实际 %v", err)
		}
	})
	t.Run("sort 不在列集合 → 400", func(t *testing.T) {
		var he *HTTPError
		_, _, _, _, err := dbRowsPageParams("", "", "nope", "asc", cols)
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "排序字段不在表结构中") {
			t.Fatalf("未知列应 400,实际 %v", err)
		}
	})
	t.Run("正常排序", func(t *testing.T) {
		page, size, sort, dir, err := dbRowsPageParams("2", "50", "title", "DESC", cols)
		if err != nil || page != 2 || size != 50 || sort != "title" || dir != "desc" {
			t.Fatalf("排序参数解析不符: %d/%d/%q/%q (%v)", page, size, sort, dir, err)
		}
	})
}

// ---------- 标识符注入拒绝(零调用) ----------

func TestDbTablesIdentifierInjection(t *testing.T) {
	svc, rec, stdinRec, admin, _, _ := dbTablesEnv(t, dbMysqlStructureSample)
	ctx := context.Background()
	bad := []string{"t;drop", "t`x", "t x", "t--", `"t"`, "t(x"}
	badKeys := []map[string]any{{"a;b": 1}, {"a`b": 1}, {"a b": 1}}

	for _, v := range bad {
		var he *HTTPError
		if _, err := svc.ListTablesFor(ctx, admin, 1, v); !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "标识符仅支持字母、数字与下划线") {
			t.Fatalf("表清单库名 %q 应 400,实际 %v", v, err)
		}
		if _, err := svc.TableStructureFor(ctx, admin, 1, "blog", v); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("结构表名 %q 应 400,实际 %v", v, err)
		}
		if _, err := svc.TableRowsFor(ctx, admin, 1, "blog", v, "", "", "", ""); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("浏览表名 %q 应 400,实际 %v", v, err)
		}
		if _, err := svc.InsertRow(ctx, admin, 1, "blog", v, map[string]any{"a": 1}); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("插入表名 %q 应 400,实际 %v", v, err)
		}
		if _, err := svc.UpdateRow(ctx, admin, 1, "blog", v, map[string]any{"id": 1}, map[string]any{"a": 1}); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("更新表名 %q 应 400,实际 %v", v, err)
		}
		if _, err := svc.DeleteRow(ctx, admin, 1, "blog", v, map[string]any{"id": 1}); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("删除表名 %q 应 400,实际 %v", v, err)
		}
		if _, err := svc.ExportSQL(ctx, admin, 1, "blog", v); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("导出表名 %q 应 400,实际 %v", v, err)
		}
		if _, err := svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "", "", v, "asc"); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("sort=%q 应 400,实际 %v", v, err)
		}
	}
	for _, keys := range badKeys {
		var he *HTTPError
		if _, err := svc.InsertRow(ctx, admin, 1, "blog", "posts", keys); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("values 键 %v 应 400,实际 %v", keys, err)
		}
		if _, err := svc.UpdateRow(ctx, admin, 1, "blog", "posts", keys, map[string]any{"a": 1}); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("pk 键 %v 应 400,实际 %v", keys, err)
		}
		if _, err := svc.UpdateRow(ctx, admin, 1, "blog", "posts", map[string]any{"id": 1}, keys); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("values 键 %v 应 400,实际 %v", keys, err)
		}
		if _, err := svc.DeleteRow(ctx, admin, 1, "blog", "posts", keys); !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("pk 键 %v 应 400,实际 %v", keys, err)
		}
	}
	if n := len(rec.calls); n != 0 {
		t.Fatalf("注入输入不应触达 CLI,实际 %d 次: %v", n, dbAllSQL(rec))
	}
	if n := len(stdinRec.calls); n != 0 {
		t.Fatalf("注入输入不应触达 stdin 通道,实际 %d 次", n)
	}
}

// ---------- 归属隔离 ----------

func TestDbTablesOwnership(t *testing.T) {
	svc, rec, _, _, alice, bob := dbTablesEnv(t, dbMysqlStructureSample)
	ctx := context.Background()

	// 他人库 → 404(与删库同口径),不触达 CLI
	before := len(rec.calls)
	var he *HTTPError
	_, err := svc.ListTablesFor(ctx, bob, 1, "blog")
	if !errors.As(err, &he) || he.Code != 404 || !strings.Contains(he.Msg, "数据库不存在或无权访问") {
		t.Fatalf("bob 访问 alice 库应 404,实际 %v", err)
	}
	_, err = svc.TableRowsFor(ctx, bob, 1, "blog", "posts", "", "", "", "")
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 浏览应 404,实际 %v", err)
	}
	_, err = svc.InsertRow(ctx, bob, 1, "blog", "posts", map[string]any{"id": 1})
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 插入应 404,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatalf("404 分支不应触达 CLI,调用数 %d → %d", before, len(rec.calls))
	}

	// 归属人 alice 直通
	if _, err := svc.ListTablesFor(ctx, alice, 1, "blog"); err != nil {
		t.Fatalf("alice 访问自家库失败: %v", err)
	}
	// admin 直通:库无归属行也可管(ghost 库仅 admin 可见)
	if _, err := svc.ListTablesFor(ctx, &Viewer{ID: 1, IsAdmin: true}, 1, "ghost"); err != nil {
		t.Fatalf("admin 直通失败: %v", err)
	}
	var he2 *HTTPError
	_, err = svc.ListTablesFor(ctx, alice, 1, "ghost")
	if !errors.As(err, &he2) || he2.Code != 404 {
		t.Fatalf("alice 访问 ghost 库应 404,实际 %v", err)
	}
}

// ---------- 表清单与结构解析 ----------

func TestDbListTablesFor(t *testing.T) {
	svc, _, _, admin, _, _ := dbTablesEnv(t, map[string]string{
		"information_schema.TABLES": "posts\t42\t12.5\t文章表\nusers\tNULL\tNULL\t\n",
	})
	list, err := svc.ListTablesFor(context.Background(), admin, 1, "blog")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("应 2 张表,实际 %#v", list)
	}
	if list[0].Name != "posts" || *list[0].Rows != 42 || *list[0].SizeKB != 12.5 || list[0].Comment != "文章表" {
		t.Fatalf("posts 条目不符: %+v", list[0])
	}
	if list[1].Rows != nil || list[1].SizeKB != nil || list[1].Comment != "" {
		t.Fatalf("users NULL 字段应为 nil: %+v", list[1])
	}
}

func TestDbTableStructureFor(t *testing.T) {
	svc, _, _, admin, _, _ := dbTablesEnv(t, dbMysqlStructureSample)
	st, err := svc.TableStructureFor(context.Background(), admin, 1, "blog", "posts")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Columns) != 3 || len(st.Indexes) != 2 || !reflect.DeepEqual(st.PrimaryKey, []string{"id"}) {
		t.Fatalf("结构骨架不符: %+v", st)
	}
	id, title, views := st.Columns[0], st.Columns[1], st.Columns[2]
	if id.Key != "PRI" || id.Nullable || id.Default != nil || id.Extra != "auto_increment" {
		t.Fatalf("id 列不符: %+v", id)
	}
	if title.Key != "" || !title.Nullable || title.Default != nil || title.Comment != "标题" {
		t.Fatalf("title 列不符: %+v", title)
	}
	if views.Default == nil || *views.Default != "0" {
		t.Fatalf("views 默认 0 应为指向 \"0\" 的指针: %+v", views.Default)
	}
	if !st.Indexes[0].Unique || st.Indexes[0].Name != "PRIMARY" || !reflect.DeepEqual(st.Indexes[0].Columns, []string{"id"}) {
		t.Fatalf("PRIMARY 索引不符: %+v", st.Indexes[0])
	}
	if st.Indexes[1].Unique || st.Indexes[1].Name != "idx_views" {
		t.Fatalf("idx_views 应为非唯一索引: %+v", st.Indexes[1])
	}
}

// ---------- 数据浏览:argv golden + JSON 行解析 ----------

func TestDbTableRowsForArgvAndParse(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, dbMysqlStructureSample)
	ctx := context.Background()

	page, err := svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// 调用序列:结构(列+索引)→ COUNT → 行查询
	if len(rec.calls) != 4 {
		t.Fatalf("应共 4 次 CLI 调用,实际 %d: %v", len(rec.calls), dbAllSQL(rec))
	}
	rowCall := rec.calls[3]
	if rowCall.name != "docker" {
		t.Fatalf("行查询命令名应为 docker,实际 %s", rowCall.name)
	}
	want := []string{
		"exec", "-i", "mysql8", "mysql",
		"-uroot", "-psecret", "--default-character-set=utf8mb4",
		"--batch", "-N", "-D", "blog", "-e",
		"SELECT JSON_ARRAY(`id`, `title`, `views`) FROM `blog`.`posts` ORDER BY `id` ASC LIMIT 20 OFFSET 0",
	}
	if !reflect.DeepEqual(rowCall.args, want) {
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

	// 排序 + 分页:sort=views desc、page=2 pageSize=10 → ORDER BY `views` DESC LIMIT 10 OFFSET 10
	if _, err := svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "2", "10", "views", "desc"); err != nil {
		t.Fatal(err)
	}
	got := dbAllSQL(rec)[len(dbAllSQL(rec))-1]
	if !strings.HasSuffix(got, "ORDER BY `views` DESC LIMIT 10 OFFSET 10") {
		t.Fatalf("排序/分页子句不符: %q", got)
	}

	// pageSize 越界 → 400(结构查询后校验,不产生行查询)
	before := len(rec.calls)
	var he *HTTPError
	_, err = svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "", "500", "", "")
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("pageSize=500 应 400,实际 %v", err)
	}
	if len(rec.calls) != before+2 { // 结构两查(列+索引)
		t.Fatalf("pageSize 校验失败应只多出结构查询,调用数 %d → %d", before, len(rec.calls))
	}

	// sort 未命中结构列(合法标识符)→ 400
	_, err = svc.TableRowsFor(ctx, admin, 1, "blog", "posts", "", "", "nope", "asc")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "排序字段不在表结构中") {
		t.Fatalf("未知排序列应 400,实际 %v", err)
	}
}

// ---------- 行级写:SQL golden 与主键门禁 ----------

func TestDbRowsWriteSQL(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, dbMysqlStructureSample)
	ctx := context.Background()

	insertSQL, err := svc.InsertRow(ctx, admin, 1, "blog", "posts", map[string]any{"title": "a'b", "views": float64(1), "draft": true})
	if err != nil {
		t.Fatal(err)
	}
	if insertSQL != "INSERT INTO `blog`.`posts` (`draft`, `title`, `views`) VALUES (TRUE, 'a''b', 1)" {
		t.Fatalf("INSERT 返回 SQL 不符: %q", insertSQL)
	}
	if got := rec.lastSQL(); got != "INSERT INTO `blog`.`posts` (`draft`, `title`, `views`) VALUES (TRUE, 'a''b', 1)" {
		t.Fatalf("INSERT SQL 不符: %q", got)
	}
	if got := rec.lastSQL(); got != insertSQL { // 回传值与 argv 中 SQL 逐字一致
		t.Fatalf("INSERT 回传 SQL 与 argv 不一致: ret=%q argv=%q", insertSQL, got)
	}

	// insert 空 values → 400 且零调用
	before := len(rec.calls)
	var he *HTTPError
	_, err = svc.InsertRow(ctx, admin, 1, "blog", "posts", map[string]any{})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "values 不能为空") {
		t.Fatalf("空 values 应 400,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatalf("空 values 不应触达 CLI")
	}

	updateSQL, err := svc.UpdateRow(ctx, admin, 1, "blog", "posts", map[string]any{"id": float64(3)}, map[string]any{"title": "x", "deleted": true})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "UPDATE `blog`.`posts` SET `deleted`=TRUE, `title`='x' WHERE `id`=3" || got != updateSQL {
		t.Fatalf("UPDATE SQL 不符: argv=%q ret=%q", got, updateSQL)
	}

	deleteSQL, err := svc.DeleteRow(ctx, admin, 1, "blog", "posts", map[string]any{"id": float64(3)})
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != "DELETE FROM `blog`.`posts` WHERE `id`=3" || got != deleteSQL {
		t.Fatalf("DELETE SQL 不符: argv=%q ret=%q", got, deleteSQL)
	}
}

func TestDbUpdateRowPKGate(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, dbMysqlNoPKSample)
	ctx := context.Background()

	// 无主键 → 400,且只发生结构查询、无写 SQL
	before := len(rec.calls)
	var he *HTTPError
	_, err := svc.UpdateRow(ctx, admin, 1, "blog", "kv", map[string]any{"k": "a"}, map[string]any{"v": 1})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "该表没有主键,无法定位行") {
		t.Fatalf("无主键更新应 400,实际 %v", err)
	}
	_, err = svc.DeleteRow(ctx, admin, 1, "blog", "kv", map[string]any{"k": "a"})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "该表没有主键,无法定位行") {
		t.Fatalf("无主键删除应 400,实际 %v", err)
	}
	for _, sql := range dbAllSQL(rec)[before:] {
		if strings.HasPrefix(sql, "UPDATE") || strings.HasPrefix(sql, "DELETE") {
			t.Fatalf("无主键不应产生写 SQL: %v", dbAllSQL(rec)[before:])
		}
	}

	// pk 集合不匹配 → 400,无写 SQL
	svc2, rec2, _, admin2, _, _ := dbTablesEnv(t, dbMysqlStructureSample)
	before = len(rec2.calls)
	_, err = svc2.UpdateRow(ctx, admin2, 1, "blog", "posts", map[string]any{"title": "x"}, map[string]any{"title": "x"})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pk 字段必须与表主键完全一致") {
		t.Fatalf("pk 不匹配应 400,实际 %v", err)
	}
	_, err = svc2.UpdateRow(ctx, admin2, 1, "blog", "posts", map[string]any{"id": 1, "title": "x"}, map[string]any{"title": "x"})
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("pk 多列不匹配应 400,实际 %v", err)
	}
	_, err = svc2.DeleteRow(ctx, admin2, 1, "blog", "posts", map[string]any{})
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("空 pk 删除应 400,实际 %v", err)
	}
	for _, sql := range dbAllSQL(rec2)[before:] {
		if strings.HasPrefix(sql, "UPDATE") || strings.HasPrefix(sql, "DELETE") {
			t.Fatalf("pk 不匹配不应产生写 SQL: %v", dbAllSQL(rec2)[before:])
		}
	}
}

// ---------- 导出:argv golden(MYSQL_PWD 在 env、argv 无密码) ----------

func TestDbExportSQLArgv(t *testing.T) {
	t.Run("docker 整库", func(t *testing.T) {
		svc, rec, _, admin, _, _ := dbTablesEnv(t, nil)
		if _, err := svc.ExportSQL(context.Background(), admin, 1, "blog", ""); err != nil {
			t.Fatal(err)
		}
		call := rec.calls[0]
		want := []string{
			"exec", "-i", "-e", "MYSQL_PWD", "mysql8", "mysqldump",
			"--single-transaction", "--default-character-set=utf8mb4", "-uroot", "blog",
		}
		if call.name != "docker" || !reflect.DeepEqual(call.args, want) {
			t.Fatalf("mysqldump argv 不符:\n got %v\nwant %v", call.args, want)
		}
	})
	t.Run("docker 单表 + env 断言", func(t *testing.T) {
		recEnv := &pgExecRecorder{stdout: "-- dump\n"} // 复用含 env 记录的执行器
		svc := dbTestService(t, recEnv.fn)
		srv := &model.DbServer{Kind: "docker", ContainerName: "mysql8", Username: "root", Password: "secret"}
		svc.DB.Create(srv)
		svc.DB.Create(&model.DbDatabase{ServerID: srv.ID, Name: "blog", UserID: 2})
		alice := &Viewer{ID: 2, Role: model.RoleUser}
		dump, err := svc.ExportSQL(context.Background(), alice, srv.ID, "blog", "posts")
		if err != nil {
			t.Fatal(err)
		}
		if dump != "-- dump\n" {
			t.Fatalf("导出内容不符: %q", dump)
		}
		call := recEnv.calls[0]
		if !reflect.DeepEqual(call.env, []string{"MYSQL_PWD=secret"}) {
			t.Fatalf("密码应经 env MYSQL_PWD 注入,实际 env=%v", call.env)
		}
		for _, a := range call.args {
			if strings.Contains(a, "secret") {
				t.Fatalf("密码不得出现在 argv: %v", call.args)
			}
		}
		want := []string{
			"exec", "-i", "-e", "MYSQL_PWD", "mysql8", "mysqldump",
			"--single-transaction", "--default-character-set=utf8mb4", "-uroot", "blog", "posts",
		}
		if !reflect.DeepEqual(call.args, want) {
			t.Fatalf("单表 mysqldump argv 不符:\n got %v\nwant %v", call.args, want)
		}
	})
	t.Run("remote 整库(缺省端口 3306)", func(t *testing.T) {
		orig := dbMysqldumpLookPath
		dbMysqldumpLookPath = func(string) (string, error) { return "/usr/bin/mysqldump", nil }
		t.Cleanup(func() { dbMysqldumpLookPath = orig })
		recEnv := &pgExecRecorder{}
		svc := dbTestService(t, recEnv.fn)
		srv := &model.DbServer{Kind: "remote", Host: "10.0.0.5", Port: 3307, Username: "admin", Password: "rpw"}
		svc.DB.Create(srv)
		if _, err := svc.ExportSQL(context.Background(), &Viewer{ID: 1, IsAdmin: true}, srv.ID, "shop", ""); err != nil {
			t.Fatal(err)
		}
		call := recEnv.calls[0]
		want := []string{
			"--single-transaction", "--default-character-set=utf8mb4",
			"-h", "10.0.0.5", "-P", "3307", "-uadmin", "shop",
		}
		if call.name != "mysqldump" || !reflect.DeepEqual(call.args, want) || !reflect.DeepEqual(call.env, []string{"MYSQL_PWD=rpw"}) {
			t.Fatalf("remote mysqldump 不符:\n name=%s\n got %v\n env=%v", call.name, call.args, call.env)
		}
	})
	t.Run("未装 mysqldump → 500", func(t *testing.T) {
		orig := dbMysqldumpLookPath
		dbMysqldumpLookPath = func(string) (string, error) { return "", errors.New("not found") }
		t.Cleanup(func() { dbMysqldumpLookPath = orig })
		rec := &dbExecRecorder{}
		svc := dbTestService(t, rec.fn)
		srv := &model.DbServer{Kind: "remote", Host: "10.0.0.5", Port: 3306, Username: "root", Password: "p"}
		svc.DB.Create(srv)
		var he *HTTPError
		_, err := svc.ExportSQL(context.Background(), &Viewer{ID: 1, IsAdmin: true}, srv.ID, "blog", "")
		if !errors.As(err, &he) || he.Code != 500 || !strings.Contains(he.Msg, "未安装 mysqldump") {
			t.Fatalf("应 500 提示安装,实际 %v", err)
		}
		if len(rec.calls) != 0 {
			t.Fatal("未装客户端不应触达 CLI")
		}
	})
	t.Run("超 64MB → 500 导出内容过大", func(t *testing.T) {
		svc, _, _, admin, _, _ := dbTablesEnv(t, nil)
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

func TestDbImportSQLStdin(t *testing.T) {
	t.Run("stdin 内容与 argv golden", func(t *testing.T) {
		svc, _, stdinRec, admin, _, _ := dbTablesEnv(t, nil)
		content := "CREATE TABLE t (id INT);\nINSERT INTO t VALUES (1);\n"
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
			"exec", "-i", "-e", "MYSQL_PWD", "mysql8", "mysql",
			"-uroot", "--default-character-set=utf8mb4", "-D", "blog",
		}
		if call.name != "docker" || !reflect.DeepEqual(call.args, want) || !reflect.DeepEqual(call.env, []string{"MYSQL_PWD=secret"}) {
			t.Fatalf("导入 argv/env 不符:\n name=%s\n got %v\n env=%v", call.name, call.args, call.env)
		}
		for _, a := range call.args {
			if strings.Contains(a, "secret") {
				t.Fatalf("密码不得出现在 argv: %v", call.args)
			}
		}
	})
	t.Run("超 64MB → 400 且不触达 stdin 通道", func(t *testing.T) {
		svc, _, stdinRec, admin, _, _ := dbTablesEnv(t, nil)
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
	t.Run("执行失败含 stderr", func(t *testing.T) {
		svc, _, stdinRec, admin, _, _ := dbTablesEnv(t, nil)
		stdinRec.err = errors.New("exit status 1")
		stdinRec.stderr = "ERROR 1064 (42000): You have an error in your SQL syntax\n"
		var he *HTTPError
		err := svc.ImportSQL(context.Background(), admin, 1, "blog", strings.NewReader("bad"))
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "ERROR 1064") {
			t.Fatalf("应 400 含 stderr,实际 %v", err)
		}
	})
}

// ---------- 条件查询(可视化搜索) ----------

// dbMysqlQueryScript 以结构样本为底,覆盖 COUNT 结果与 JSON_ARRAY 行数据(条件查询脚本)。
func dbMysqlQueryScript(count, rows string) map[string]string {
	m := make(map[string]string, len(dbMysqlStructureSample)+2)
	for k, v := range dbMysqlStructureSample {
		m[k] = v
	}
	m["COUNT(*)"] = count
	m["JSON_ARRAY"] = rows
	return m
}

func TestDbQueryTableForContains(t *testing.T) {
	svc, rec, _, admin, _, bob := dbTablesEnv(t, dbMysqlQueryScript("2\n",
		"[1, \"hello\", 3.5]\n[3, null, null]\n"))
	ctx := context.Background()

	res, err := svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "title", Operator: "contains", Value: "a'b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := "SELECT JSON_ARRAY(`id`, `title`, `views`) FROM `blog`.`posts` WHERE `title` LIKE '%a''b%' ORDER BY `id` ASC LIMIT 20 OFFSET 0"
	if res.SQL != wantSQL {
		t.Fatalf("SQL 不符:\n got %s\nwant %s", res.SQL, wantSQL)
	}
	// 调用序列:结构(列+索引)→ COUNT → 数据查询;sql 回显与 argv 逐字一致
	if len(rec.calls) != 4 {
		t.Fatalf("应共 4 次 CLI 调用,实际 %d: %v", len(rec.calls), dbAllSQL(rec))
	}
	rowCall := rec.calls[3]
	want := []string{
		"exec", "-i", "mysql8", "mysql",
		"-uroot", "-psecret", "--default-character-set=utf8mb4",
		"--batch", "-N", "-D", "blog", "-e",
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

func TestDbQueryTableForInSplit(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, dbMysqlQueryScript("0\n", ""))
	ctx := context.Background()

	// in 按逗号拆分(trim、去空项);number 值先转文本;sql 回显与实际执行语句逐字一致
	res, err := svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{
			{Column: "id", Operator: "in", Value: " 1 , 3 ,"},
			{Column: "title", Operator: "startsWith", Value: "he"},
			{Column: "views", Operator: "le", Value: float64(99)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := "SELECT JSON_ARRAY(`id`, `title`, `views`) FROM `blog`.`posts` WHERE `id` IN ('1', '3') AND `title` LIKE 'he%' AND `views` <= '99' ORDER BY `id` ASC LIMIT 20 OFFSET 0"
	if got := rec.lastSQL(); got != wantSQL || res.SQL != wantSQL {
		t.Fatalf("in/startsWith/le SQL 不符:\n argv=%q\n ret =%q\nwant %s", got, res.SQL, wantSQL)
	}

	// 值非空但拆分后全为空项 → 400
	var he *HTTPError
	_, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "id", Operator: "in", Value: ",,,"}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "拆分后为空") {
		t.Fatalf("in 全空拆分应 400,实际 %v", err)
	}
}

func TestDbQueryTableForNullAndSkip(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, dbMysqlQueryScript("3\n", ""))
	ctx := context.Background()

	// null/notNull 忽略 value;空值条件(仅空白)跳过,其余恒 AND
	res, err := svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{
			{Column: "views", Operator: "null", Value: "ignored"},
			{Column: "title", Operator: "notNull"},
			{Column: "title", Operator: "contains", Value: "   "}, // 仅空白 → 跳过
			{Column: "views", Operator: "gt", Value: ""},          // 空串 → 跳过
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := "SELECT JSON_ARRAY(`id`, `title`, `views`) FROM `blog`.`posts` WHERE `views` IS NULL AND `title` IS NOT NULL ORDER BY `id` ASC LIMIT 20 OFFSET 0"
	if res.SQL != wantSQL {
		t.Fatalf("null/notNull SQL 不符:\n got %s\nwant %s", res.SQL, wantSQL)
	}

	// 全部条件被跳过 = 无 WHERE 全表查询
	res, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "title", Operator: "contains", Value: " "}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL = "SELECT JSON_ARRAY(`id`, `title`, `views`) FROM `blog`.`posts` ORDER BY `id` ASC LIMIT 20 OFFSET 0"
	if got := rec.lastSQL(); got != wantSQL || res.SQL != wantSQL {
		t.Fatalf("无 WHERE SQL 不符:\n got %q\nwant %s", res.SQL, wantSQL)
	}
}

func TestDbQueryTableForValidation(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, dbMysqlQueryScript("3\n", ""))
	ctx := context.Background()
	var he *HTTPError

	// 非法 column(防注入)→ 400,不触发 COUNT/数据查询(仅结构 2 次调用)
	before := len(rec.calls)
	_, err := svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "id; DROP TABLE posts--", Operator: "eq", Value: "1"}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "列不在表内") {
		t.Fatalf("非法 column 应 400,实际 %v", err)
	}
	if len(rec.calls) != before+2 {
		t.Fatalf("非法 column 不应触发 COUNT/数据查询,新增调用 %d", len(rec.calls)-before)
	}

	// 非法 operator → 400(优先于空值跳过)
	_, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "title", Operator: "regex", Value: ""}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "不支持的操作符") {
		t.Fatalf("非法 operator 应 400,实际 %v", err)
	}

	// 不支持的值类型 → 400
	_, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "title", Operator: "eq", Value: map[string]any{"a": 1}}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "不支持的值类型") {
		t.Fatalf("map 值应 400,实际 %v", err)
	}

	// pageSize 负数 → 400
	_, err = svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{PageSize: -1})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pageSize") {
		t.Fatalf("pageSize=-1 应 400,实际 %v", err)
	}

	// pageSize 超限截断 200;page 归一为 1
	res, err := svc.QueryTableFor(ctx, admin, 1, "blog", "posts", &DbQueryRequest{Page: -3, PageSize: 500})
	if err != nil {
		t.Fatal(err)
	}
	if res.Page != 1 || res.PageSize != 200 {
		t.Fatalf("分页归一/截断不符: page=%d pageSize=%d", res.Page, res.PageSize)
	}
	if want := "ORDER BY `id` ASC LIMIT 200 OFFSET 0"; !strings.HasSuffix(rec.lastSQL(), want) {
		t.Fatalf("截断后 SQL 不符: %q", rec.lastSQL())
	}
}

func TestDbQueryTableForNoPKNoOrder(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, dbMysqlNoPKSample)
	ctx := context.Background()

	// 无主键 → 无 ORDER BY(不用 rowid,那是 SQLite 特有)
	res, err := svc.QueryTableFor(ctx, admin, 1, "blog", "kv", &DbQueryRequest{
		Conditions: []DbQueryCondition{{Column: "v", Operator: "gt", Value: "5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := "SELECT JSON_ARRAY(`k`, `v`) FROM `blog`.`kv` WHERE `v` > '5' LIMIT 20 OFFSET 0"
	if res.SQL != wantSQL || rec.lastSQL() != wantSQL {
		t.Fatalf("无主键 SQL 不符:\n ret=%q\n argv=%q\nwant %s", res.SQL, rec.lastSQL(), wantSQL)
	}
	if strings.Contains(res.SQL, "ORDER BY") {
		t.Fatalf("无主键不应有 ORDER BY: %q", res.SQL)
	}
}
