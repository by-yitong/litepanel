// 表级管理测试(SQLite):结构解析(pragma_table_info/sqlite_master)、
// -json 行浏览 argv golden(ORDER BY 主键/LIMIT/OFFSET)、行级写 SQL golden 与主键门禁、
// 归属隔离、.dump 导出 argv、stdin 导入内容 golden 与 64MB 拒绝。
package service

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- 测试辅助 ----------

// sqliteTablesScript 按「末位 SQL 含关键子串 → stdout」脚本返回的假 sqlite3 执行器。
func sqliteTablesScript(rec *dbExecRecorder, script map[string]string) dbExecFn {
	return func(_ context.Context, _ []string, name string, args ...string) (string, string, error) {
		rec.calls = append(rec.calls, dbExecCall{name: name, args: append([]string(nil), args...)})
		sql := ""
		if len(args) > 0 {
			sql = args[len(args)-1]
		}
		for k, v := range script {
			if strings.Contains(sql, k) {
				return v, "", nil
			}
		}
		return "", "", nil
	}
}

// sqliteTablesEnv 注入脚本执行器与 stdin 记录器的服务 + 文件库记录(blog 归 alice)。
func sqliteTablesEnv(t *testing.T, script map[string]string) (*SqliteService, *dbExecRecorder, *dbStdinRecorder, *Viewer, *Viewer, *Viewer) {
	t.Helper()
	sqliteStubLookPath(t, true)
	rec := &dbExecRecorder{}
	stdinRec := &dbStdinRecorder{}
	svc, admin, alice := sqliteTestEnv(t, rec)
	svc.run = sqliteTablesScript(rec, script)
	svc.runStdin = stdinRec.fn
	bob := &Viewer{ID: 3, Username: "bob", Role: model.RoleUser}
	if _, err := svc.CreateFile(context.Background(), alice, "blog"); err != nil {
		t.Fatalf("创建文件库失败: %v", err)
	}
	if err := os.MkdirAll(svc.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svc.Path("blog"), []byte("sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	return svc, rec, stdinRec, admin, alice, bob
}

// sqliteStructureSample blog.posts 结构样本:pk=1(id 主键)、title 默认 'hi'、views 默认 0;
// 索引:自动索引(sql 为 NULL)+ idx_title。
var sqliteStructureSample = map[string]string{
	"pragma_table_info": "id,INTEGER,1,,1\r\n" +
		"title,TEXT,0,'hi',0\r\n" +
		"views,INTEGER,0,0,0\r\n",
	"sqlite_master": "sqlite_autoindex_posts_1,\r\n" +
		"idx_title,CREATE INDEX idx_title ON posts(title)\r\n",
	"COUNT(*)": "3\r\n",
	"__json_rows__": `[{"id":1,"title":"hello","views":3.5},` +
		`{"id":2,"title":"world","views":42},` +
		`{"id":3,"title":null,"views":null}]`,
}

// sqliteNoPKSample 无主键表结构样本。
var sqliteNoPKSample = map[string]string{
	"pragma_table_info": "k,TEXT,1,,0\r\n" +
		"v,INTEGER,0,,0\r\n",
	"sqlite_master": "",
}

// sqliteRowsScript 行查询(-json)返回 JSON 数组,其余按子串脚本。
func sqliteRowsScript(rec *dbExecRecorder, script map[string]string) dbExecFn {
	base := sqliteTablesScript(rec, script)
	return func(ctx context.Context, env []string, name string, args ...string) (string, string, error) {
		if len(args) > 2 && args[0] == "-json" {
			rec.calls = append(rec.calls, dbExecCall{name: name, args: append([]string(nil), args...)})
			return script["__json_rows__"], "", nil
		}
		return base(ctx, env, name, args...)
	}
}

// sqliteLastSQL 最近一次调用的末位参数(sqlite3 的 SQL 恒为最后一个 argv)。
func sqliteLastSQL(rec *dbExecRecorder) string {
	if len(rec.calls) == 0 {
		return ""
	}
	args := rec.calls[len(rec.calls)-1].args
	if len(args) == 0 {
		return ""
	}
	return args[len(args)-1]
}

// ---------- 结构解析 ----------

func TestSqliteTableStructureFor(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, sqliteStructureSample)
	st, err := svc.TableStructureFor(context.Background(), admin, 1, "posts")
	if err != nil {
		t.Fatal(err)
	}
	call := rec.calls[len(rec.calls)-2] // 末两次为结构查询:pragma + sqlite_master
	want := []string{"-csv", svc.Path("blog"), `SELECT name,type,"notnull",dflt_value,pk FROM pragma_table_info('posts')`}
	if call.name != "sqlite3" || !reflect.DeepEqual(call.args, want) {
		t.Fatalf("结构查询 argv 不符:\n got %v\nwant %v", call.args, want)
	}
	if len(st.Columns) != 3 || len(st.Indexes) != 2 || !reflect.DeepEqual(st.PrimaryKey, []string{"id"}) {
		t.Fatalf("结构骨架不符: %+v", st)
	}
	id, title, views := st.Columns[0], st.Columns[1], st.Columns[2]
	if id.Key != "PRI" || id.Nullable || id.Default != nil {
		t.Fatalf("id 列不符: %+v", id)
	}
	if !title.Nullable || title.Default == nil || *title.Default != "'hi'" {
		t.Fatalf("title 默认应保留带引号文本: %+v", title)
	}
	if views.Default == nil || *views.Default != "0" {
		t.Fatalf("views 默认 0: %+v", views)
	}
	if st.Indexes[0].Name != "sqlite_autoindex_posts_1" || st.Indexes[0].Definition != "" || st.Indexes[0].Unique {
		t.Fatalf("自动索引 sql 为 NULL → Definition 空且 Unique 无法判定为 false: %+v", st.Indexes[0])
	}
	if st.Indexes[1].Name != "idx_title" || st.Indexes[1].Unique || st.Indexes[1].Definition == "" {
		t.Fatalf("idx_title 应为普通索引且带定义: %+v", st.Indexes[1])
	}

	// 表名注入 → 400 零调用
	before := len(rec.calls)
	var he *HTTPError
	_, err = svc.TableStructureFor(context.Background(), admin, 1, "t;drop")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "标识符仅支持字母、数字与下划线") {
		t.Fatalf("注入表名应 400,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatal("注入表名不应触达 CLI")
	}
}

// ---------- 数据浏览:-json argv golden + 行解析 ----------

func TestSqliteTableRowsForArgvAndParse(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, sqliteStructureSample)
	svc.run = sqliteRowsScript(rec, sqliteStructureSample)
	ctx := context.Background()

	page, err := svc.TableRowsFor(ctx, admin, 1, "posts", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// 调用序列:建库 SELECT 1 → 结构(pragma + sqlite_master)→ COUNT → -json 行查询
	if len(rec.calls) != 5 {
		t.Fatalf("应共 5 次 CLI 调用,实际 %d", len(rec.calls))
	}
	rowCall := rec.calls[4]
	want := []string{"-json", svc.Path("blog"), "SELECT * FROM `posts` ORDER BY `id` ASC LIMIT 20 OFFSET 0"}
	if rowCall.name != "sqlite3" || !reflect.DeepEqual(rowCall.args, want) {
		t.Fatalf("-json 行查询 argv 不符:\n got %v\nwant %v", rowCall.args, want)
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
	if _, err := svc.TableRowsFor(ctx, admin, 1, "posts", "2", "10", "views", "desc"); err != nil {
		t.Fatal(err)
	}
	last := rec.calls[len(rec.calls)-1].args
	if len(last) < 3 || !strings.HasSuffix(last[2], "ORDER BY `views` DESC LIMIT 10 OFFSET 10") {
		t.Fatalf("排序/分页子句不符: %v", last)
	}

	// pageSize 越界 / 注入 sort → 400(注入分支零调用)
	var he *HTTPError
	_, err = svc.TableRowsFor(ctx, admin, 1, "posts", "", "999", "", "")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pageSize") {
		t.Fatalf("pageSize=999 应 400,实际 %v", err)
	}
	before := len(rec.calls)
	_, err = svc.TableRowsFor(ctx, admin, 1, "posts", "", "", "id;--", "asc")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "标识符仅支持字母、数字与下划线") {
		t.Fatalf("注入 sort 应 400,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatal("注入 sort 不应触达 CLI")
	}
}

// ---------- 行级写:SQL golden 与主键门禁 ----------

func TestSqliteRowsWriteSQL(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, sqliteStructureSample)
	ctx := context.Background()

	insertSQL, err := svc.InsertRow(ctx, admin, 1, "posts", map[string]any{"title": "a'b", "views": float64(1)})
	if err != nil {
		t.Fatal(err)
	}
	if got := sqliteLastSQL(rec); got != "INSERT INTO `posts` (`title`, `views`) VALUES ('a''b', 1)" || got != insertSQL {
		t.Fatalf("INSERT SQL 不符: argv=%q ret=%q", got, insertSQL)
	}

	updateSQL, err := svc.UpdateRow(ctx, admin, 1, "posts", map[string]any{"id": float64(3)}, map[string]any{"title": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got := sqliteLastSQL(rec); got != "UPDATE `posts` SET `title`='x' WHERE `id`=3" || got != updateSQL {
		t.Fatalf("UPDATE SQL 不符: argv=%q ret=%q", got, updateSQL)
	}

	deleteSQL, err := svc.DeleteRow(ctx, admin, 1, "posts", map[string]any{"id": float64(3)})
	if err != nil {
		t.Fatal(err)
	}
	if got := sqliteLastSQL(rec); got != "DELETE FROM `posts` WHERE `id`=3" || got != deleteSQL {
		t.Fatalf("DELETE SQL 不符: argv=%q ret=%q", got, deleteSQL)
	}

	// 无主键 / pk 不匹配 / 空 values / 值键注入 → 400 且无写 SQL
	svcNP, recNP, _, adminNP, _, _ := sqliteTablesEnv(t, sqliteNoPKSample)
	var he *HTTPError
	_, err = svcNP.UpdateRow(ctx, adminNP, 1, "kv", map[string]any{"k": "a"}, map[string]any{"v": float64(1)})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "该表没有主键,无法定位行") {
		t.Fatalf("无主键更新应 400,实际 %v", err)
	}
	_, err = svc.UpdateRow(ctx, admin, 1, "posts", map[string]any{"title": "x"}, map[string]any{"title": "x"})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pk 字段必须与表主键完全一致") {
		t.Fatalf("pk 不匹配应 400,实际 %v", err)
	}
	_, err = svc.InsertRow(ctx, admin, 1, "posts", map[string]any{})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "values 不能为空") {
		t.Fatalf("空 values 应 400,实际 %v", err)
	}
	before := len(rec.calls)
	_, err = svc.InsertRow(ctx, admin, 1, "posts", map[string]any{"a;b": 1})
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("值键注入应 400,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatal("值键注入不应触达 CLI")
	}
	for _, sql := range append(dbAllSQL(rec), dbAllSQL(recNP)...) {
		if strings.HasPrefix(sql, "UPDATE") || strings.HasPrefix(sql, "DELETE") {
			t.Fatalf("门禁失败不应产生写 SQL: %v", sql)
		}
	}
}

// ---------- 条件查询(可视化搜索) ----------

// sqliteQueryScript 以结构样本为底,覆盖 COUNT 结果与 -json 行数据(条件查询脚本)。
func sqliteQueryScript(count, rows string) map[string]string {
	m := make(map[string]string, len(sqliteStructureSample)+2)
	for k, v := range sqliteStructureSample {
		m[k] = v
	}
	m["COUNT(*)"] = count
	m["__json_rows__"] = rows
	return m
}

func TestSqliteQueryTableForContains(t *testing.T) {
	svc, rec, _, admin, _, bob := sqliteTablesEnv(t, sqliteStructureSample)
	svc.run = sqliteRowsScript(rec, sqliteQueryScript("2\r\n",
		`[{"id":1,"title":"hello","views":3.5},{"id":3,"title":null,"views":null}]`))
	ctx := context.Background()

	res, err := svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{
		Conditions: []SqliteQueryCondition{
			{Column: "title", Operator: "contains", Value: "a'b"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := `SELECT * FROM "posts" WHERE "title" LIKE '%a''b%' ORDER BY rowid LIMIT 20 OFFSET 0`
	if res.SQL != wantSQL {
		t.Fatalf("SQL 不符:\n got %s\nwant %s", res.SQL, wantSQL)
	}
	call := rec.calls[len(rec.calls)-1]
	wantArgs := []string{"-json", svc.Path("blog"), wantSQL}
	if call.name != "sqlite3" || !reflect.DeepEqual(call.args, wantArgs) {
		t.Fatalf("-json argv 不符:\n got %v\nwant %v", call.args, wantArgs)
	}
	wantRes := &SqliteQueryResult{
		SQL: wantSQL, Columns: []string{"id", "title", "views"},
		Total: 2, Page: 1, PageSize: 20,
		Rows: [][]any{{float64(1), "hello", 3.5}, {float64(3), nil, nil}},
	}
	if !reflect.DeepEqual(res, wantRes) {
		t.Fatalf("结果不符:\n got %#v\nwant %#v", res, wantRes)
	}

	// 归属隔离:bob 访问他人库 → 404 且零 CLI 调用
	var rec0 model.DbSqlite
	if err := svc.DB.Where("name = ?", "blog").First(&rec0).Error; err != nil {
		t.Fatal(err)
	}
	before := len(rec.calls)
	var he *HTTPError
	if _, err := svc.QueryTableFor(ctx, bob, rec0.ID, "posts", &SqliteQueryRequest{}); !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 查询应 404,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatal("404 分支不应触达 CLI")
	}
}

func TestSqliteQueryTableForInSplit(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, sqliteStructureSample)
	svc.run = sqliteRowsScript(rec, sqliteQueryScript("0\r\n", `[]`))
	ctx := context.Background()

	res, err := svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{
		Conditions: []SqliteQueryCondition{
			{Column: "id", Operator: "in", Value: " 1 , 3 ,"},
			{Column: "title", Operator: "startsWith", Value: "he"},
			{Column: "views", Operator: "le", Value: "99"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := `SELECT * FROM "posts" WHERE "id" IN ('1', '3') AND "title" LIKE 'he%' AND "views" <= '99' ORDER BY rowid LIMIT 20 OFFSET 0`
	if got := sqliteLastSQL(rec); got != wantSQL || res.SQL != wantSQL {
		t.Fatalf("in/startsWith/le SQL 不符:\n argv=%q\n ret =%q\nwant %s", sqliteLastSQL(rec), res.SQL, wantSQL)
	}

	// 值非空但拆分后全为空项 → 400
	var he *HTTPError
	_, err = svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{
		Conditions: []SqliteQueryCondition{{Column: "id", Operator: "in", Value: ",,,"}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "拆分后为空") {
		t.Fatalf("in 全空拆分应 400,实际 %v", err)
	}
}

func TestSqliteQueryTableForNullAndSkip(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, sqliteStructureSample)
	svc.run = sqliteRowsScript(rec, sqliteQueryScript("3\r\n", `[]`))
	ctx := context.Background()

	// null/notNull 忽略 value;空值条件跳过,其余恒 AND
	res, err := svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{
		Conditions: []SqliteQueryCondition{
			{Column: "views", Operator: "null", Value: "ignored"},
			{Column: "title", Operator: "notNull"},
			{Column: "title", Operator: "contains", Value: "   "}, // 仅空白 → 跳过
			{Column: "views", Operator: "gt", Value: ""},          // 空串 → 跳过
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := `SELECT * FROM "posts" WHERE "views" IS NULL AND "title" IS NOT NULL ORDER BY rowid LIMIT 20 OFFSET 0`
	if res.SQL != wantSQL {
		t.Fatalf("null/notNull SQL 不符:\n got %s\nwant %s", res.SQL, wantSQL)
	}

	// 全部条件被跳过 = 无 WHERE 全表查询
	res, err = svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{
		Conditions: []SqliteQueryCondition{{Column: "title", Operator: "contains", Value: " "}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSQL = `SELECT * FROM "posts" ORDER BY rowid LIMIT 20 OFFSET 0`
	if got := sqliteLastSQL(rec); got != wantSQL || res.SQL != wantSQL {
		t.Fatalf("无 WHERE SQL 不符:\n got %q\nwant %s", res.SQL, wantSQL)
	}
}

func TestSqliteQueryTableForValidation(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, sqliteStructureSample)
	svc.run = sqliteRowsScript(rec, sqliteStructureSample)
	ctx := context.Background()
	var he *HTTPError

	// 非法 column(防注入)→ 400,不触发 COUNT/数据查询(仅结构 2 次调用)
	before := len(rec.calls)
	_, err := svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{
		Conditions: []SqliteQueryCondition{{Column: "id; DROP TABLE posts--", Operator: "eq", Value: "1"}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "列不在表内") {
		t.Fatalf("非法 column 应 400,实际 %v", err)
	}
	if len(rec.calls) != before+2 {
		t.Fatalf("非法 column 不应触发 COUNT/数据查询,新增调用 %d", len(rec.calls)-before)
	}

	// 非法 operator → 400(优先于空值跳过)
	_, err = svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{
		Conditions: []SqliteQueryCondition{{Column: "title", Operator: "regex", Value: ""}},
	})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "不支持的操作符") {
		t.Fatalf("非法 operator 应 400,实际 %v", err)
	}

	// pageSize 负数 → 400
	_, err = svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{PageSize: -1})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pageSize") {
		t.Fatalf("pageSize=-1 应 400,实际 %v", err)
	}

	// pageSize 超限截断 200;page 归一为 1
	res, err := svc.QueryTableFor(ctx, admin, 1, "posts", &SqliteQueryRequest{Page: -3, PageSize: 500})
	if err != nil {
		t.Fatal(err)
	}
	if res.Page != 1 || res.PageSize != 200 {
		t.Fatalf("分页归一/截断不符: page=%d pageSize=%d", res.Page, res.PageSize)
	}
	if want := "ORDER BY rowid LIMIT 200 OFFSET 0"; !strings.HasSuffix(sqliteLastSQL(rec), want) {
		t.Fatalf("截断后 SQL 不符: %q", sqliteLastSQL(rec))
	}
}

func TestSqliteQueryTableForWithoutRowidFallback(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, sqliteNoPKSample)
	jsonCalls := 0
	svc.run = func(_ context.Context, _ []string, name string, args ...string) (string, string, error) {
		rec.calls = append(rec.calls, dbExecCall{name: name, args: append([]string(nil), args...)})
		sql := args[len(args)-1]
		switch {
		case len(args) > 2 && args[0] == "-json":
			jsonCalls++
			if jsonCalls == 1 { // 首次:模拟 WITHOUT ROWID 表报错含 rowid
				return "", "Error: in prepare, no such column: rowid\n", errors.New("exit status 1")
			}
			return `[{"k":"a","v":1}]`, "", nil
		case strings.Contains(sql, "pragma_table_info"):
			return "k,TEXT,1,,0\r\nv,INTEGER,0,,0\r\n", "", nil
		case strings.Contains(sql, "sqlite_master"):
			return "", "", nil
		case strings.Contains(sql, "COUNT(*)"):
			return "5\r\n", "", nil
		}
		return "", "", nil
	}
	ctx := context.Background()

	res, err := svc.QueryTableFor(ctx, admin, 1, "kv", &SqliteQueryRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if jsonCalls != 2 {
		t.Fatalf("应重试一次 -json 查询,实际 %d 次", jsonCalls)
	}
	wantSQL := `SELECT * FROM "kv" LIMIT 20 OFFSET 0`
	if res.SQL != wantSQL {
		t.Fatalf("回退 SQL 不符:\n got %s\nwant %s", res.SQL, wantSQL)
	}
	if res.Total != 5 || !reflect.DeepEqual(res.Rows, [][]any{{"a", float64(1)}}) {
		t.Fatalf("回退结果不符: total=%d rows=%#v", res.Total, res.Rows)
	}
}

// ---------- 归属隔离 ----------

func TestSqliteTablesOwnership(t *testing.T) {
	svc, rec, _, _, alice, bob := sqliteTablesEnv(t, sqliteStructureSample)
	ctx := context.Background()

	// alice 的文件库在 sqliteTablesEnv 中创建(归属 alice);bob 访问 → 404 零调用
	var rec0 model.DbSqlite
	if err := svc.DB.Where("name = ?", "blog").First(&rec0).Error; err != nil {
		t.Fatal(err)
	}
	fileID := rec0.ID
	if rec0.UserID != alice.ID {
		t.Fatalf("blog 应归 alice: %+v", rec0)
	}
	before := len(rec.calls)
	var he *HTTPError
	_, err := svc.TableStructureFor(ctx, bob, fileID, "posts")
	if !errors.As(err, &he) || he.Code != 404 || !strings.Contains(he.Msg, "文件库不存在或无权访问") {
		t.Fatalf("bob 访问他人库应 404,实际 %v", err)
	}
	_, err = svc.TableRowsFor(ctx, bob, fileID, "posts", "", "", "", "")
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 浏览应 404,实际 %v", err)
	}
	_, err = svc.InsertRow(ctx, bob, fileID, "posts", map[string]any{"id": float64(1)})
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("bob 插入应 404,实际 %v", err)
	}
	if len(rec.calls) != before {
		t.Fatalf("404 分支不应触达 CLI,调用数 %d → %d", before, len(rec.calls))
	}
	// 归属人与 admin 直通
	if _, err := svc.TableStructureFor(ctx, alice, fileID, "posts"); err != nil {
		t.Fatalf("alice 访问自家库失败: %v", err)
	}
}

// ---------- 导出:.dump argv golden ----------

func TestSqliteExportSQLArgv(t *testing.T) {
	t.Run("整库 .dump", func(t *testing.T) {
		svc, rec, _, _, alice, _ := sqliteTablesEnv(t, nil)
		var rec0 model.DbSqlite
		svc.DB.Where("name = ?", "blog").First(&rec0)
		dump, err := svc.ExportSQL(context.Background(), alice, rec0.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		if dump != "" {
			t.Fatalf("脚本执行器返回空 dump,实际 %q", dump)
		}
		// 首次调用是建库 SELECT 1;,.dump 为最后一次
		call := rec.calls[len(rec.calls)-1]
		want := []string{"-batch", svc.Path("blog"), ".dump"}
		if call.name != "sqlite3" || !reflect.DeepEqual(call.args, want) {
			t.Fatalf(".dump argv 不符:\n got %v\nwant %v", call.args, want)
		}
	})
	t.Run("单表 .dump + 导出内容", func(t *testing.T) {
		svc, rec, _, _, alice, _ := sqliteTablesEnv(t, map[string]string{
			"__none__": "", // 脚本未命中时返回空
		})
		svc.run = func(_ context.Context, _ []string, name string, args ...string) (string, string, error) {
			rec.calls = append(rec.calls, dbExecCall{name: name, args: append([]string(nil), args...)})
			return "BEGIN TRANSACTION;\nCOMMIT;\n", "", nil
		}
		var rec0 model.DbSqlite
		svc.DB.Where("name = ?", "blog").First(&rec0)
		dump, err := svc.ExportSQL(context.Background(), alice, rec0.ID, "posts")
		if err != nil {
			t.Fatal(err)
		}
		if dump != "BEGIN TRANSACTION;\nCOMMIT;\n" {
			t.Fatalf("导出内容不符: %q", dump)
		}
		call := rec.calls[len(rec.calls)-1]
		want := []string{"-batch", svc.Path("blog"), ".dump posts"}
		if !reflect.DeepEqual(call.args, want) {
			t.Fatalf("单表 .dump argv 不符:\n got %v\nwant %v", call.args, want)
		}
	})
	t.Run("超 64MB → 500", func(t *testing.T) {
		svc, _, _, _, alice, _ := sqliteTablesEnv(t, nil)
		var rec0 model.DbSqlite
		svc.DB.Where("name = ?", "blog").First(&rec0)
		svc.run = func(context.Context, []string, string, ...string) (string, string, error) {
			return strings.Repeat("x", dbExportMaxBytes+1), "", nil
		}
		var he *HTTPError
		_, err := svc.ExportSQL(context.Background(), alice, rec0.ID, "")
		if !errors.As(err, &he) || he.Code != 500 || !strings.Contains(he.Msg, "导出内容过大") {
			t.Fatalf("应 500 导出内容过大,实际 %v", err)
		}
	})
}

// ---------- 导入:stdin 内容 golden + 64MB 拒绝 ----------

func TestSqliteImportSQLStdin(t *testing.T) {
	t.Run("stdin 内容与 argv golden", func(t *testing.T) {
		svc, _, stdinRec, _, alice, _ := sqliteTablesEnv(t, nil)
		var rec0 model.DbSqlite
		svc.DB.Where("name = ?", "blog").First(&rec0)
		content := "CREATE TABLE t (id INTEGER PRIMARY KEY);\n"
		if err := svc.ImportSQL(context.Background(), alice, rec0.ID, strings.NewReader(content)); err != nil {
			t.Fatal(err)
		}
		if len(stdinRec.calls) != 1 {
			t.Fatalf("应恰好一次 stdin 调用,实际 %d", len(stdinRec.calls))
		}
		call := stdinRec.calls[0]
		if call.stdin != content {
			t.Fatalf("stdin 内容不符:\n got %q\nwant %q", call.stdin, content)
		}
		if call.name != "sqlite3" || !reflect.DeepEqual(call.args, []string{svc.Path("blog")}) || call.env != nil {
			t.Fatalf("导入 argv/env 不符: name=%s args=%v env=%v", call.name, call.args, call.env)
		}
	})
	t.Run("超 64MB → 400 且不触达 stdin 通道", func(t *testing.T) {
		svc, _, stdinRec, _, alice, _ := sqliteTablesEnv(t, nil)
		var rec0 model.DbSqlite
		svc.DB.Where("name = ?", "blog").First(&rec0)
		var he *HTTPError
		err := svc.ImportSQL(context.Background(), alice, rec0.ID,
			strings.NewReader(strings.Repeat("x", dbImportMaxBytes+1)))
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "导入文件不能超过 64MB") {
			t.Fatalf("应 400 64MB 拒绝,实际 %v", err)
		}
		if len(stdinRec.calls) != 0 {
			t.Fatalf("超限不应触达 stdin 通道,实际 %d 次", len(stdinRec.calls))
		}
	})
	t.Run("执行失败含 stderr 首行", func(t *testing.T) {
		svc, _, stdinRec, _, alice, _ := sqliteTablesEnv(t, nil)
		var rec0 model.DbSqlite
		svc.DB.Where("name = ?", "blog").First(&rec0)
		stdinRec.err = errors.New("exit status 1")
		stdinRec.stderr = "Error: near line 1: near \"bad\": syntax error\n"
		var he *HTTPError
		err := svc.ImportSQL(context.Background(), alice, rec0.ID, strings.NewReader("bad"))
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "syntax error") {
			t.Fatalf("应 400 含 stderr 首行,实际 %v", err)
		}
	})
}
