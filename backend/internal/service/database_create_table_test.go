// 建表设计器测试(v0.8.1,三引擎):CREATE argv golden(复合主键/自增/默认值/注释转义
// a'b → a”b)、类型白名单拒绝(含带空格 DOUBLE PRECISION 放行、DROP 注入拒绝)、
// Length/Default/自增非主键/sqlite 自增复合主键拒绝、drop/truncate argv golden、
// 归属隔离(非归属人 404 零调用)。
package service

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// dbCreatePostsReq 样本建表请求:自增主键 + 默认值 + 注释含单引号(转义 golden 用)。
func dbCreatePostsReq() *DbCreateTableRequest {
	return &DbCreateTableRequest{
		Name:    "posts",
		Comment: "文章'a",
		Columns: []DbColumnSpec{
			{Name: "id", Type: "bigint", PrimaryKey: true, AutoIncrement: true},
			{Name: "title", Type: "varchar", Length: "200", Nullable: true, Default: dbStrPtr("abc"), Comment: "标题'x"},
			{Name: "score", Type: "decimal", Length: "10,2"},
		},
	}
}

// ---------- MySQL:CREATE argv golden ----------

func TestDbCreateTableArgvGolden(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, nil)
	retSQL, err := svc.CreateTableFor(context.Background(), admin, 1, "blog", dbCreatePostsReq())
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("建表应恰好一次 CLI 调用,实际 %d", len(rec.calls))
	}
	call := rec.calls[0]
	want := []string{
		"exec", "-i", "mysql8", "mysql",
		"-uroot", "-psecret", "--default-character-set=utf8mb4",
		"--batch", "-N", "-D", "blog", "-e",
		"CREATE TABLE `blog`.`posts` (`id` BIGINT NOT NULL AUTO_INCREMENT, " +
			"`title` VARCHAR(200) NULL DEFAULT abc COMMENT '标题''x', " +
			"`score` DECIMAL(10,2) NOT NULL, PRIMARY KEY (`id`)) " +
			"ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='文章''a'",
	}
	if call.name != "docker" || !reflect.DeepEqual(call.args, want) {
		t.Fatalf("建表 argv 不符:\n got %v\nwant %v", call.args, want)
	}
	if retSQL != want[len(want)-1] { // 回传值与 argv 中 SQL 逐字一致
		t.Fatalf("建表回传 SQL 与 argv 不一致:\n ret=%q\nargv=%q", retSQL, want[len(want)-1])
	}
}

func TestDbCreateTableVariantsGolden(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, nil)
	ctx := context.Background()

	// 复合主键 + 自增列参与主键;默认值 CURRENT_TIMESTAMP 原样注入
	req := &DbCreateTableRequest{Name: "kv", Columns: []DbColumnSpec{
		{Name: "a", Type: "int", PrimaryKey: true, AutoIncrement: true},
		{Name: "b", Type: "char", Length: "10", PrimaryKey: true},
		{Name: "created", Type: "timestamp", Default: dbStrPtr("CURRENT_TIMESTAMP")},
	}}
	retSQL, err := svc.CreateTableFor(ctx, admin, 1, "blog", req)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got !=
		"CREATE TABLE `blog`.`kv` (`a` INT NOT NULL AUTO_INCREMENT, `b` CHAR(10) NOT NULL, "+
			"`created` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP, PRIMARY KEY (`a`, `b`)) "+
			"ENGINE=InnoDB DEFAULT CHARSET=utf8mb4" || got != retSQL {
		t.Fatalf("复合主键建表 SQL 不符: argv=%q ret=%q", got, retSQL)
	}

	// 无主键且无表注释 → 省略 PRIMARY KEY 与 COMMENT=
	req2 := &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
		{Name: "v", Type: "text", Nullable: true},
	}}
	retSQL, err = svc.CreateTableFor(ctx, admin, 1, "blog", req2)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got !=
		"CREATE TABLE `blog`.`t` (`v` TEXT NULL) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4" || got != retSQL {
		t.Fatalf("无主键建表 SQL 不符: argv=%q ret=%q", got, retSQL)
	}
}

// ---------- PostgreSQL:CREATE SQL golden(含 DOUBLE PRECISION 放行) ----------

func TestPgCreateTableSQLGolden(t *testing.T) {
	svc, rec, _, admin, _, _ := pgTablesEnv(t, nil)
	ctx := context.Background()

	req := &DbCreateTableRequest{
		Name:    "posts",
		Comment: "文章",
		Columns: []DbColumnSpec{
			{Name: "id", Type: "integer", PrimaryKey: true, AutoIncrement: true},
			{Name: "name", Type: "varchar", Length: "10", Default: dbStrPtr("0"), Comment: "名'称"},
			{Name: "rate", Type: "double precision", Nullable: true}, // 带空格类型应放行并规范化
		},
	}
	retSQL, err := svc.CreateTableFor(ctx, admin, 1, "blog", req)
	if err != nil {
		t.Fatal(err)
	}
	want := `CREATE TABLE public."posts" ("id" SERIAL NOT NULL, "name" VARCHAR(10) NOT NULL DEFAULT 0, ` +
		`"rate" DOUBLE PRECISION NULL, PRIMARY KEY ("id")); ` +
		`COMMENT ON TABLE public."posts" IS '文章'; ` +
		`COMMENT ON COLUMN public."posts"."name" IS '名''称'`
	if got := rec.lastSQL(); got != want || retSQL != want { // 回传值与 argv 逐字一致
		t.Fatalf("PG 建表 SQL 不符:\n argv=%q\n ret=%q\nwant=%q", got, retSQL, want)
	}

	// 无注释 → 单条 CREATE,无 COMMENT ON
	req2 := &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
		{Name: "k", Type: "text"},
	}}
	retSQL, err = svc.CreateTableFor(ctx, admin, 1, "blog", req2)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.lastSQL(); got != `CREATE TABLE public."t" ("k" TEXT NOT NULL)` || got != retSQL {
		t.Fatalf("PG 无注释建表 SQL 不符: argv=%q ret=%q", got, retSQL)
	}
}

// ---------- SQLite:CREATE SQL golden ----------

func TestSqliteCreateTableSQLGolden(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, nil)
	ctx := context.Background()
	path := svc.Path("blog")

	// 自增唯一主键:内联 AUTOINCREMENT,不再输出 PRIMARY KEY 子句;注释忽略
	req := &DbCreateTableRequest{
		Name:    "posts",
		Comment: "忽略",
		Columns: []DbColumnSpec{
			{Name: "id", Type: "integer", PrimaryKey: true, AutoIncrement: true, Comment: "忽略"},
			{Name: "name", Type: "text", Nullable: true, Default: dbStrPtr("x")},
		},
	}
	retSQL, err := svc.CreateTableFor(ctx, admin, 1, req)
	if err != nil {
		t.Fatal(err)
	}
	call := rec.calls[len(rec.calls)-1]
	wantArgs := []string{path, `CREATE TABLE "posts" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "name" TEXT NULL DEFAULT x)`}
	if call.name != "sqlite3" || !reflect.DeepEqual(call.args, wantArgs) {
		t.Fatalf("SQLite 建表 argv 不符:\n got %v\nwant %v", call.args, wantArgs)
	}
	if retSQL != wantArgs[1] { // 回传值与 argv 中 SQL 逐字一致
		t.Fatalf("SQLite 建表回传 SQL 与 argv 不一致:\n ret=%q\nargv=%q", retSQL, wantArgs[1])
	}

	// 复合主键(无自增)→ PRIMARY KEY ("a", "b")
	req2 := &DbCreateTableRequest{Name: "kv", Columns: []DbColumnSpec{
		{Name: "a", Type: "integer", PrimaryKey: true},
		{Name: "b", Type: "text", PrimaryKey: true},
	}}
	retSQL, err = svc.CreateTableFor(ctx, admin, 1, req2)
	if err != nil {
		t.Fatal(err)
	}
	if got := sqliteLastSQL(rec); got != `CREATE TABLE "kv" ("a" INTEGER NOT NULL, "b" TEXT NOT NULL, PRIMARY KEY ("a", "b"))` || got != retSQL {
		t.Fatalf("SQLite 复合主键 SQL 不符: argv=%q ret=%q", got, retSQL)
	}
}

// ---------- 校验拒绝(400 且零 CLI 调用) ----------

func TestDbCreateTableValidation(t *testing.T) {
	svc, rec, _, admin, _, _ := dbTablesEnv(t, nil)
	ctx := context.Background()
	base := dbCreatePostsReq()

	cases := []struct {
		name string
		req  *DbCreateTableRequest
		msg  string
	}{
		{"未知类型", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{{Name: "a", Type: "enum"}}}, "不支持的字段类型"},
		{"类型 DROP 注入", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
			{Name: "a", Type: "INT; DROP TABLE users;--"}}}, "不支持的字段类型"},
		{"长度注入", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
			{Name: "a", Type: "int", Length: "1) DROP"}}}, "长度格式应为 20 或 10,2"},
		{"默认值含引号", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
			{Name: "a", Type: "int", Default: dbStrPtr("a'b")}}}, "默认值仅支持可打印 ASCII"},
		{"默认值含分号", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
			{Name: "a", Type: "int", Default: dbStrPtr("0; DELETE FROM x")}}}, "默认值仅支持可打印 ASCII"},
		{"自增非主键", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
			{Name: "a", Type: "int", AutoIncrement: true}}}, "自增字段必须同时是主键"},
		{"字段名重复", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
			{Name: "a", Type: "int"}, {Name: "a", Type: "text"}}}, "字段名重复"},
		{"列名为空/非法", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
			{Name: "a;b", Type: "int"}}}, "标识符仅支持字母、数字与下划线"},
		{"空列集合", &DbCreateTableRequest{Name: "t"}, "至少需要 1 个字段"},
		{"超过 64 列", &DbCreateTableRequest{Name: "t", Columns: func() []DbColumnSpec {
			cols := make([]DbColumnSpec, 65)
			for i := range cols {
				cols[i] = DbColumnSpec{Name: "c" + strconv.Itoa(i), Type: "int"}
			}
			return cols
		}()}, "字段数不能超过 64"},
		{"表注释超 500 字符", &DbCreateTableRequest{Name: "t", Comment: strings.Repeat("注", 501), Columns: base.Columns}, "注释不能超过 500 字符"},
		{"表名注入", &DbCreateTableRequest{Name: "t;drop", Columns: base.Columns}, "标识符仅支持字母、数字与下划线"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var he *HTTPError
			_, err := svc.CreateTableFor(ctx, admin, 1, "blog", tc.req)
			if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, tc.msg) {
				t.Fatalf("应 400 含 %q,实际 %v", tc.msg, err)
			}
		})
	}
	// PG:DOUBLE PRECISION 放行已在 golden 覆盖;此处确认非法类型对 PG 同样拒绝
	svcPg, recPg, _, adminPg, _, _ := pgTablesEnv(t, nil)
	var he *HTTPError
	_, err := svcPg.CreateTableFor(ctx, adminPg, 1, "blog", &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
		{Name: "a", Type: "unsigned int"}}})
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "不支持的字段类型") {
		t.Fatalf("PG 非法类型应 400,实际 %v", err)
	}
	if len(rec.calls) != 0 || len(recPg.calls) != 0 {
		t.Fatalf("校验失败不应触达 CLI:mysql=%d pg=%d", len(rec.calls), len(recPg.calls))
	}

	// drop/truncate 表名注入 → 400 零调用
	for _, bad := range []string{"t;drop", "t`x", "t x"} {
		_, err := svc.DropTableFor(ctx, admin, 1, "blog", bad)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("drop 表名 %q 应 400,实际 %v", bad, err)
		}
		_, _, err = svc.TruncateTableFor(ctx, admin, 1, "blog", bad)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("truncate 表名 %q 应 400,实际 %v", bad, err)
		}
	}
	if len(rec.calls) != 0 {
		t.Fatalf("注入输入不应触达 CLI,实际 %d 次: %v", len(rec.calls), dbAllSQL(rec))
	}
}

func TestSqliteAutoIncrementCompositePK(t *testing.T) {
	svc, rec, _, admin, _, _ := sqliteTablesEnv(t, nil)
	req := &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
		{Name: "id", Type: "integer", PrimaryKey: true, AutoIncrement: true},
		{Name: "b", Type: "text", PrimaryKey: true},
	}}
	var he *HTTPError
	_, err := svc.CreateTableFor(context.Background(), admin, 1, req)
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "SQLite 自增列必须是唯一主键列") {
		t.Fatalf("sqlite 自增+复合主键应 400,实际 %v", err)
	}
	if len(rec.calls) != 1 { // sqliteTablesEnv 建库时一次 SELECT 1
		t.Fatalf("校验失败不应触达 CLI(仅建库一次),实际 %d 次", len(rec.calls))
	}
}

// ---------- drop / truncate argv golden ----------

func TestDbDropTruncateSQL(t *testing.T) {
	ctx := context.Background()
	t.Run("MySQL drop/truncate", func(t *testing.T) {
		svc, rec, _, admin, _, _ := dbTablesEnv(t, map[string]string{"COUNT(*)": "7\n"})
		retSQL, err := svc.DropTableFor(ctx, admin, 1, "blog", "posts")
		if err != nil {
			t.Fatal(err)
		}
		if got := rec.lastSQL(); got != "DROP TABLE `blog`.`posts`" || got != retSQL {
			t.Fatalf("drop SQL 不符: argv=%q ret=%q", got, retSQL)
		}
		n, retSQL, err := svc.TruncateTableFor(ctx, admin, 1, "blog", "posts")
		if err != nil || n != 7 {
			t.Fatalf("truncate 应返回 7,实际 %d (%v)", n, err)
		}
		if got := rec.lastSQL(); got != "TRUNCATE TABLE `blog`.`posts`" || got != retSQL {
			t.Fatalf("truncate SQL 不符: argv=%q ret=%q", got, retSQL)
		}
	})
	t.Run("MySQL 行数不可解析 → -1", func(t *testing.T) {
		svc, _, _, admin, _, _ := dbTablesEnv(t, map[string]string{"COUNT(*)": "NULL\n"})
		n, _, err := svc.TruncateTableFor(ctx, admin, 1, "blog", "posts")
		if err != nil || n != -1 {
			t.Fatalf("解析失败应为 -1,实际 %d (%v)", n, err)
		}
	})
	t.Run("MySQL truncate 表不存在 → 400 含 stderr", func(t *testing.T) {
		svc, _, _, admin, _, _ := dbTablesEnv(t, nil)
		svc.run = func(context.Context, []string, string, ...string) (string, string, error) {
			return "", "ERROR 1146 (42S02): Table 'blog.none' doesn't exist\n", errors.New("exit 1")
		}
		var he *HTTPError
		_, _, err := svc.TruncateTableFor(ctx, admin, 1, "blog", "none")
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "ERROR 1146") {
			t.Fatalf("表不存在应 400 含 stderr,实际 %v", err)
		}
	})
	t.Run("PG drop/truncate", func(t *testing.T) {
		svc, rec, _, admin, _, _ := pgTablesEnv(t, map[string]string{"COUNT(*)": "count\n7\n"})
		retSQL, err := svc.DropTableFor(ctx, admin, 1, "blog", "posts")
		if err != nil {
			t.Fatal(err)
		}
		if got := rec.lastSQL(); got != `DROP TABLE public."posts"` || got != retSQL {
			t.Fatalf("PG drop SQL 不符: argv=%q ret=%q", got, retSQL)
		}
		n, retSQL, err := svc.TruncateTableFor(ctx, admin, 1, "blog", "posts")
		if err != nil || n != 7 {
			t.Fatalf("PG truncate 应返回 7,实际 %d (%v)", n, err)
		}
		if got := rec.lastSQL(); got != `TRUNCATE TABLE public."posts"` || got != retSQL {
			t.Fatalf("PG truncate SQL 不符: argv=%q ret=%q", got, retSQL)
		}
	})
	t.Run("SQLite drop/truncate", func(t *testing.T) {
		svc, rec, _, admin, _, _ := sqliteTablesEnv(t, nil)
		path := svc.Path("blog")
		retSQL, err := svc.DropTableFor(ctx, admin, 1, "posts")
		if err != nil {
			t.Fatal(err)
		}
		call := rec.calls[len(rec.calls)-1]
		if call.name != "sqlite3" || !reflect.DeepEqual(call.args, []string{path, `DROP TABLE "posts"`}) {
			t.Fatalf("SQLite drop argv 不符: %v", call.args)
		}
		if retSQL != `DROP TABLE "posts"` { // 回传值与 argv 中 SQL 逐字一致
			t.Fatalf("SQLite drop 回传 SQL 与 argv 不一致: ret=%q", retSQL)
		}
		retSQL, err = svc.TruncateTableFor(ctx, admin, 1, "posts")
		if err != nil {
			t.Fatal(err)
		}
		call = rec.calls[len(rec.calls)-1]
		if call.name != "sqlite3" || !reflect.DeepEqual(call.args, []string{path, `DELETE FROM "posts"`}) {
			t.Fatalf("SQLite truncate argv 不符: %v", call.args)
		}
		if retSQL != `DELETE FROM "posts"` {
			t.Fatalf("SQLite truncate 回传 SQL 与 argv 不一致: ret=%q", retSQL)
		}
	})
}

// ---------- 归属隔离(非归属人 404 零调用) ----------

func TestDbCreateDropTruncateOwnership(t *testing.T) {
	ctx := context.Background()
	t.Run("MySQL", func(t *testing.T) {
		svc, rec, _, _, _, bob := dbTablesEnv(t, nil)
		before := len(rec.calls)
		var he *HTTPError
		_, err := svc.CreateTableFor(ctx, bob, 1, "blog", dbCreatePostsReq())
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 建表应 404,实际 %v", err)
		}
		_, err = svc.DropTableFor(ctx, bob, 1, "blog", "posts")
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 删表应 404,实际 %v", err)
		}
		_, _, err = svc.TruncateTableFor(ctx, bob, 1, "blog", "posts")
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 清空应 404,实际 %v", err)
		}
		if len(rec.calls) != before {
			t.Fatalf("404 分支不应触达 CLI")
		}
	})
	t.Run("PG", func(t *testing.T) {
		svc, rec, _, _, _, bob := pgTablesEnv(t, nil)
		before := len(rec.calls)
		var he *HTTPError
		_, err := svc.CreateTableFor(ctx, bob, 1, "blog", dbCreatePostsReq())
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 建表应 404,实际 %v", err)
		}
		_, err = svc.DropTableFor(ctx, bob, 1, "blog", "posts")
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 删表应 404,实际 %v", err)
		}
		_, _, err = svc.TruncateTableFor(ctx, bob, 1, "blog", "posts")
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 清空应 404,实际 %v", err)
		}
		if len(rec.calls) != before {
			t.Fatalf("404 分支不应触达 CLI")
		}
	})
	t.Run("SQLite", func(t *testing.T) {
		svc, rec, _, _, alice, bob := sqliteTablesEnv(t, nil)
		var rec0 model.DbSqlite
		if err := svc.DB.Where("name = ?", "blog").First(&rec0).Error; err != nil {
			t.Fatal(err)
		}
		req := &DbCreateTableRequest{Name: "posts", Columns: []DbColumnSpec{
			{Name: "id", Type: "integer", PrimaryKey: true, AutoIncrement: true},
			{Name: "title", Type: "text", Nullable: true},
		}}
		before := len(rec.calls)
		var he *HTTPError
		_, err := svc.CreateTableFor(ctx, bob, rec0.ID, req)
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 建表应 404,实际 %v", err)
		}
		_, err = svc.DropTableFor(ctx, bob, rec0.ID, "posts")
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 删表应 404,实际 %v", err)
		}
		_, err = svc.TruncateTableFor(ctx, bob, rec0.ID, "posts")
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("bob 清空应 404,实际 %v", err)
		}
		if len(rec.calls) != before {
			t.Fatalf("404 分支不应触达 CLI")
		}
		// 归属人直通
		if _, err := svc.CreateTableFor(ctx, alice, rec0.ID, &DbCreateTableRequest{Name: "t", Columns: []DbColumnSpec{
			{Name: "id", Type: "integer", PrimaryKey: true, AutoIncrement: true}}}); err != nil {
			t.Fatalf("alice 建自家库表失败: %v", err)
		}
	})
}
