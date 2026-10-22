// 每库专属账号(v0.8)测试:MySQL/PG 建库自动建同名账号并授权、随机/自定密码、
// 库名超长与账号已存在 400、admin 落归属行、列表透传凭据、库账号改密、删库连账号删。
package service

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- 测试辅助 ----------

// dbStubRandomPassword 注入固定随机密码源(断言 argv 与归属行记账)。
func dbStubRandomPassword(t *testing.T, pw string) {
	t.Helper()
	orig := dbRandomPassword
	dbRandomPassword = func() (string, error) { return pw, nil }
	t.Cleanup(func() { dbRandomPassword = orig })
}

// dbArgAfter 返回 args 中 flag 后的首个参数(mysql -e / psql -c 通用)。
func dbArgAfter(args []string, flags ...string) string {
	for _, f := range flags {
		for i := 0; i < len(args)-1; i++ {
			if args[i] == f {
				return args[i+1]
			}
		}
	}
	return ""
}

// dbAllSQL 依序返回全部调用执行的 SQL。
func dbAllSQL(rec *dbExecRecorder) []string {
	out := make([]string, 0, len(rec.calls))
	for _, c := range rec.calls {
		if s := dbArgAfter(c.args, "-e", "-c"); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// pgAllSQL 依序返回全部调用执行的 SQL(只认 psql 的 -c 参数;
// docker argv 中的 `-e PGPASSWORD` 不是 SQL)。
func pgAllSQL(rec *pgExecRecorder) []string {
	out := make([]string, 0, len(rec.calls))
	for _, c := range rec.calls {
		if s := dbArgAfter(c.args, "-c"); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// dbScriptExec 记录调用并按 fail 匹配 SQL 返回 stderr 使该条命令失败的假执行器(mysql)。
func dbScriptExec(rec *dbExecRecorder, fail func(sql string) string) dbExecFn {
	return func(_ context.Context, _ []string, name string, args ...string) (string, string, error) {
		rec.calls = append(rec.calls, dbExecCall{name: name, args: append([]string(nil), args...)})
		if fail != nil {
			if stderr := fail(dbArgAfter(args, "-e")); stderr != "" {
				return "", stderr, errors.New("exit status 1")
			}
		}
		return "", "", nil
	}
}

// pgScriptExec 同 dbScriptExec(PostgreSQL,SQL 在 -c 参数)。
func pgScriptExec(rec *pgExecRecorder, fail func(sql string) string) dbExecFn {
	return func(_ context.Context, _ []string, name string, args ...string) (string, string, error) {
		rec.calls = append(rec.calls, pgExecCall{name: name, args: append([]string(nil), args...)})
		if fail != nil {
			if stderr := fail(dbArgAfter(args, "-c")); stderr != "" {
				return "", stderr, errors.New("exit status 1")
			}
		}
		return "", "", nil
	}
}

// dbAcctEnv 注入脚本执行器的 MySQL 服务 + 服务器 + admin/alice/bob 视图。
// fail 为 nil 时全部命令成功;否则匹配 SQL 返回 stderr 使该条失败。
func dbAcctEnv(t *testing.T, fail func(sql string) string) (*DatabaseService, *dbExecRecorder, *Viewer, *Viewer, *Viewer) {
	t.Helper()
	rec := &dbExecRecorder{}
	svc := dbTestService(t, dbScriptExec(rec, fail))
	srv := &model.DbServer{Name: "local", Kind: "docker", ContainerName: "mysql8", Username: "root", Password: "p"}
	if err := svc.DB.Create(srv).Error; err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	return svc, rec,
		&Viewer{ID: 1, Username: "root", Role: model.RoleAdmin, IsAdmin: true},
		&Viewer{ID: 2, Username: "alice", Role: model.RoleUser},
		&Viewer{ID: 3, Username: "bob", Role: model.RoleUser}
}

// pgAcctEnv 同 dbAcctEnv(PostgreSQL)。
func pgAcctEnv(t *testing.T, fail func(sql string) string) (*PgService, *pgExecRecorder, *Viewer, *Viewer, *Viewer) {
	t.Helper()
	rec := &pgExecRecorder{}
	svc := pgTestService(t, pgScriptExec(rec, fail))
	srv := &model.DbServer{Name: "local", Type: "postgres", Kind: "docker", ContainerName: "pg16", Username: "postgres", Password: "p"}
	if err := svc.DB.Create(srv).Error; err != nil {
		t.Fatalf("创建服务器失败: %v", err)
	}
	return svc, rec,
		&Viewer{ID: 1, Username: "root", Role: model.RoleAdmin, IsAdmin: true},
		&Viewer{ID: 2, Username: "alice", Role: model.RoleUser},
		&Viewer{ID: 3, Username: "bob", Role: model.RoleUser}
}

// dbWantHTTPError 断言 err 为指定状态码的 HTTPError,且信息含给定子串。
func dbWantHTTPError(t *testing.T, err error, code int, contains ...string) {
	t.Helper()
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != code {
		t.Fatalf("应返回 %d,实际: %v", code, err)
	}
	for _, s := range contains {
		if !strings.Contains(he.Msg, s) {
			t.Fatalf("错误信息应含 %q,实际: %q", s, he.Msg)
		}
	}
}

// ---------- 随机密码生成 ----------

func TestDbGenRandomPassword(t *testing.T) {
	re := regexp.MustCompile(`^[A-Za-z0-9]{16}$`)
	seen := map[string]bool{}
	for i := 0; i < 32; i++ {
		pw, err := dbGenRandomPassword()
		if err != nil {
			t.Fatalf("生成失败: %v", err)
		}
		if len(pw) != dbRandomPasswordLen || !re.MatchString(pw) {
			t.Fatalf("应为 16 位 [A-Za-z0-9],实际: %q", pw)
		}
		if seen[pw] {
			t.Fatalf("随机密码不应重复: %q", pw)
		}
		seen[pw] = true
	}
}

// ---------- MySQL:建库自动建同名账号 ----------

// TestDbCreateDatabaseAccountArgv 建库完整 argv:建库 → 建账号 → 授权 → FLUSH;
// 前缀库名同步用于账号名;随机密码注入断言;归属行记账凭据。
func TestDbCreateDatabaseAccountArgv(t *testing.T) {
	dbStubRandomPassword(t, "Rand0mAbCdEf1234")
	svc, rec, _, alice, _ := dbAcctEnv(t, nil)

	res, err := svc.CreateDatabaseFor(context.Background(), alice, 1, "blog", "utf8mb4", "")
	if err != nil {
		t.Fatalf("alice 建库失败: %v", err)
	}
	want := []string{
		"CREATE DATABASE `alice_blog` CHARACTER SET utf8mb4",
		"CREATE USER `alice_blog`@`localhost` IDENTIFIED BY 'Rand0mAbCdEf1234'",
		"GRANT ALL PRIVILEGES ON `alice_blog`.* TO `alice_blog`@`localhost`",
		"FLUSH PRIVILEGES",
	}
	if got := dbAllSQL(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("SQL 序列不符:\n got %v\nwant %v", got, want)
	}
	if *res != (DbCreateResult{Name: "alice_blog", Username: "alice_blog", Password: "Rand0mAbCdEf1234"}) {
		t.Fatalf("建库结果不符: %+v", res)
	}
	var row model.DbDatabase
	if err := svc.DB.Where("server_id = ? AND name = ?", 1, "alice_blog").First(&row).Error; err != nil {
		t.Fatalf("归属行应落库: %v", err)
	}
	if row.UserID != alice.ID || row.Username != "alice_blog" || row.Password != "Rand0mAbCdEf1234" {
		t.Fatalf("归属行应记账专属账号凭据: %+v", row)
	}
}

// TestDbCreateDatabaseCustomPassword 自定密码:argv 使用传入密码,admin 建库也落归属行含凭据。
func TestDbCreateDatabaseCustomPassword(t *testing.T) {
	svc, rec, admin, _, _ := dbAcctEnv(t, nil)

	res, err := svc.CreateDatabaseFor(context.Background(), admin, 1, "shop", "utf8mb3", "P@ss2026x")
	if err != nil {
		t.Fatalf("admin 建库失败: %v", err)
	}
	if res.Name != "shop" || res.Username != "shop" || res.Password != "P@ss2026x" {
		t.Fatalf("建库结果不符: %+v", res)
	}
	sqls := strings.Join(dbAllSQL(rec), "\n")
	if !strings.Contains(sqls, "CREATE USER `shop`@`localhost` IDENTIFIED BY 'P@ss2026x'") {
		t.Fatalf("应使用自定密码建账号,SQL: %s", sqls)
	}
	if !strings.Contains(sqls, "CREATE DATABASE `shop` CHARACTER SET utf8mb3") {
		t.Fatalf("自定字符集应生效,SQL: %s", sqls)
	}
	var row model.DbDatabase
	if err := svc.DB.Where("server_id = ? AND name = ?", 1, "shop").First(&row).Error; err != nil {
		t.Fatalf("admin 建库应落归属行: %v", err)
	}
	if row.UserID != admin.ID || row.Username != "shop" || row.Password != "P@ss2026x" {
		t.Fatalf("admin 归属行应含凭据: %+v", row)
	}

	// 非法自定密码 → 400 且不触达 CLI
	if _, err := svc.CreateDatabaseFor(context.Background(), admin, 1, "bad1", "", "has'quote"); err == nil {
		t.Fatal("非法密码应拒绝")
	}
	if n := len(rec.calls); n != 4 {
		t.Fatalf("密码校验失败不应执行 CLI,调用数: %d", n)
	}
}

// TestDbCreateDatabaseNameTooLong 实际库名超 MySQL 账号 32 字符上限 → 400,不触达 CLI;边界 32 放行。
func TestDbCreateDatabaseNameTooLong(t *testing.T) {
	svc, rec, _, alice, _ := dbAcctEnv(t, nil)

	// alice(5)+_(1)+27 = 33 字符
	long := strings.Repeat("d", 27)
	_, err := svc.CreateDatabaseFor(context.Background(), alice, 1, long, "", "")
	dbWantHTTPError(t, err, 400, "库名过长,无法创建同名账号(≤32)")
	if len(rec.calls) != 0 {
		t.Fatalf("超长库名不应执行 CLI,实际: %v", dbAllSQL(rec))
	}

	// 边界:admin 建恰好 32 字符库名应放行
	if _, err := svc.CreateDatabaseFor(context.Background(), &Viewer{ID: 1, IsAdmin: true}, 1, strings.Repeat("e", 32), "", ""); err != nil {
		t.Fatalf("32 字符库名应放行: %v", err)
	}
}

// TestDbCreateDatabaseAccountExists 账号已存在 → 400 原样含 stderr,回滚删除刚建的库与账号。
func TestDbCreateDatabaseAccountExists(t *testing.T) {
	dbStubRandomPassword(t, "Rand0mPw12345678")
	svc, rec, _, alice, _ := dbAcctEnv(t, func(sql string) string {
		if strings.HasPrefix(sql, "CREATE USER") {
			return "ERROR 1396 (HY000) Operation CREATE USER failed for 'alice_blog'@'localhost'"
		}
		return ""
	})

	_, err := svc.CreateDatabaseFor(context.Background(), alice, 1, "blog", "", "")
	dbWantHTTPError(t, err, 400, "Operation CREATE USER failed")
	want := []string{
		"CREATE DATABASE `alice_blog` CHARACTER SET utf8mb4",
		"CREATE USER `alice_blog`@`localhost` IDENTIFIED BY 'Rand0mPw12345678'",
		"DROP DATABASE `alice_blog`",
		"DROP USER `alice_blog`@`localhost`",
	}
	if got := dbAllSQL(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("失败后应回滚删库+删账号:\n got %v\nwant %v", got, want)
	}
	var count int64
	svc.DB.Model(&model.DbDatabase{}).Where("server_id = ?", 1).Count(&count)
	if count != 0 {
		t.Fatalf("回滚后不应残留归属行,实际: %d", count)
	}
}

// ---------- MySQL:列表透传凭据 ----------

func TestDbListDatabasesCredentials(t *testing.T) {
	svc, _, admin, alice, _ := dbAcctEnv(t, nil)
	// 归属行:alice 的库(含凭据)+ 历史行(空 Username)
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID, Username: "alice_blog", Password: "Rand0mPw12345678"})
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "legacy", UserID: alice.ID})

	// stdout:历史库 legacy 仍在服务器上(无归属行凭据 → 空串)
	rec := &dbExecRecorder{stdout: "alice_blog\t1.5\tutf8mb4\nlegacy\t0.2\tutf8mb4\nplain\t3.0\tutf8mb4\n"}
	svc.run = rec.fn

	adminList, err := svc.ListDatabasesFor(context.Background(), admin, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(adminList) != 3 {
		t.Fatalf("admin 应全量 3 库,实际: %+v", adminList)
	}
	if adminList[0].Username != "alice_blog" || adminList[0].Password != "Rand0mPw12345678" {
		t.Fatalf("归属行凭据应透传: %+v", adminList[0])
	}
	if adminList[1].Username != "" || adminList[1].Password != "" {
		t.Fatalf("历史行凭据应为空串: %+v", adminList[1])
	}
	if adminList[2].Username != "" || adminList[2].Password != "" {
		t.Fatalf("无归属行库凭据应为空串: %+v", adminList[2])
	}

	aliceList, err := svc.ListDatabasesFor(context.Background(), alice, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(aliceList) != 2 || aliceList[0].Name != "alice_blog" || aliceList[1].Name != "legacy" {
		t.Fatalf("alice 应只见归属库: %+v", aliceList)
	}
	if aliceList[0].Password != "Rand0mPw12345678" {
		t.Fatalf("alice 自家库凭据应透传: %+v", aliceList[0])
	}
}

// ---------- MySQL:库账号改密 ----------

func TestDbChangeDatabasePassword(t *testing.T) {
	svc, rec, admin, alice, bob := dbAcctEnv(t, nil)
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID, Username: "alice_blog", Password: "OldPw123"})

	if err := svc.ChangeDatabasePassword(context.Background(), alice, 1, "alice_blog", "New2026pass"); err != nil {
		t.Fatalf("改密失败: %v", err)
	}
	want := []string{
		"ALTER USER `alice_blog`@`localhost` IDENTIFIED BY 'New2026pass'",
		"FLUSH PRIVILEGES",
	}
	if got := dbAllSQL(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("改密 SQL 序列不符:\n got %v\nwant %v", got, want)
	}
	var row model.DbDatabase
	svc.DB.Where("server_id = ? AND name = ?", 1, "alice_blog").First(&row)
	if row.Password != "New2026pass" {
		t.Fatalf("归属行密码应更新,实际: %q", row.Password)
	}

	// 他人(bob)→ 404 与删库同口径,不触达 CLI
	before := len(rec.calls)
	err := svc.ChangeDatabasePassword(context.Background(), bob, 1, "alice_blog", "x")
	dbWantHTTPError(t, err, 404, "数据库不存在或无权访问")
	// 历史行空 Username → 404 专属账号提示
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "legacy", UserID: admin.ID})
	err = svc.ChangeDatabasePassword(context.Background(), admin, 1, "legacy", "x")
	dbWantHTTPError(t, err, 404, "该库没有面板创建的专属账号")
	// 无归属行(admin)→ 404 专属账号提示
	err = svc.ChangeDatabasePassword(context.Background(), admin, 1, "ghost", "x")
	dbWantHTTPError(t, err, 404, "该库没有面板创建的专属账号")
	// 非法密码 → 400
	err = svc.ChangeDatabasePassword(context.Background(), alice, 1, "alice_blog", "bad'pw")
	dbWantHTTPError(t, err, 400)
	if len(rec.calls) != before {
		t.Fatalf("404/400 分支不应触达 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

// ---------- MySQL:删库连账号 ----------

func TestDbDropDatabaseWithAccount(t *testing.T) {
	svc, rec, _, alice, _ := dbAcctEnv(t, nil)
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID, Username: "alice_blog", Password: "p"})

	if err := svc.DropDatabaseFor(context.Background(), alice, 1, "alice_blog"); err != nil {
		t.Fatalf("删库失败: %v", err)
	}
	want := []string{
		"DROP DATABASE `alice_blog`",
		"DROP USER `alice_blog`@`localhost`",
	}
	if got := dbAllSQL(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("删库应连账号删:\n got %v\nwant %v", got, want)
	}
	var count int64
	svc.DB.Model(&model.DbDatabase{}).Where("server_id = ?", 1).Count(&count)
	if count != 0 {
		t.Fatal("归属行应清理")
	}

	// 账号删除失败 → 库已删、归属行仍删除,400 提示
	svc2, rec2, _, alice2, _ := dbAcctEnv(t, func(sql string) string {
		if strings.HasPrefix(sql, "DROP USER") {
			return "ERROR 1396 (HY000) Operation DROP USER failed for 'alice_shop'@'localhost'"
		}
		return ""
	})
	svc2.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_shop", UserID: alice2.ID, Username: "alice_shop", Password: "p"})
	err := svc2.DropDatabaseFor(context.Background(), alice2, 1, "alice_shop")
	dbWantHTTPError(t, err, 400, "数据库已删除,但专属账号删除失败", "Operation DROP USER failed")
	if got := dbAllSQL(rec2); len(got) != 2 || got[0] != "DROP DATABASE `alice_shop`" {
		t.Fatalf("删库应先执行,SQL: %v", got)
	}
	svc2.DB.Model(&model.DbDatabase{}).Where("server_id = ?", 1).Count(&count)
	if count != 0 {
		t.Fatal("账号删除失败时归属行仍应删除")
	}

	// 历史行(空 Username)删库:仅 DROP DATABASE
	svc3, rec3, _, alice3, _ := dbAcctEnv(t, nil)
	svc3.DB.Create(&model.DbDatabase{ServerID: 1, Name: "legacy", UserID: alice3.ID})
	if err := svc3.DropDatabaseFor(context.Background(), alice3, 1, "legacy"); err != nil {
		t.Fatalf("历史行删库失败: %v", err)
	}
	if got := dbAllSQL(rec3); len(got) != 1 || got[0] != "DROP DATABASE `legacy`" {
		t.Fatalf("历史行删库不应动账号,SQL: %v", got)
	}
}

// ---------- PostgreSQL:建库自动建同名角色 ----------

// TestPgCreateDatabaseAccountArgv 建库完整 argv:建库 → 建角色 → 授权(write 档);
// 随机密码注入断言;归属行记账凭据。
func TestPgCreateDatabaseAccountArgv(t *testing.T) {
	dbStubRandomPassword(t, "Rand0mAbCdEf1234")
	svc, rec, _, alice, _ := pgAcctEnv(t, nil)

	res, err := svc.CreateDatabaseFor(context.Background(), alice, 1, "blog", "")
	if err != nil {
		t.Fatalf("alice 建库失败: %v", err)
	}
	want := []string{
		`CREATE DATABASE "alice_blog"`,
		`CREATE ROLE "alice_blog" LOGIN PASSWORD 'Rand0mAbCdEf1234'`,
		`GRANT CONNECT, CREATE, TEMPORARY ON DATABASE "alice_blog" TO "alice_blog"`,
	}
	if got := pgAllSQL(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("SQL 序列不符:\n got %v\nwant %v", got, want)
	}
	if *res != (DbCreateResult{Name: "alice_blog", Username: "alice_blog", Password: "Rand0mAbCdEf1234"}) {
		t.Fatalf("建库结果不符: %+v", res)
	}
	var row model.DbDatabase
	if err := svc.DB.Where("server_id = ? AND name = ?", 1, "alice_blog").First(&row).Error; err != nil {
		t.Fatalf("归属行应落库: %v", err)
	}
	if row.UserID != alice.ID || row.Username != "alice_blog" || row.Password != "Rand0mAbCdEf1234" {
		t.Fatalf("归属行应记账专属账号凭据: %+v", row)
	}
}

// TestPgCreateDatabaseCustomPassword 自定密码:argv 使用传入密码,admin 建库也落归属行含凭据。
func TestPgCreateDatabaseCustomPassword(t *testing.T) {
	svc, rec, admin, _, _ := pgAcctEnv(t, nil)

	res, err := svc.CreateDatabaseFor(context.Background(), admin, 1, "shop", "P@ss2026x")
	if err != nil {
		t.Fatalf("admin 建库失败: %v", err)
	}
	if res.Name != "shop" || res.Username != "shop" || res.Password != "P@ss2026x" {
		t.Fatalf("建库结果不符: %+v", res)
	}
	sqls := strings.Join(pgAllSQL(rec), "\n")
	if !strings.Contains(sqls, `CREATE ROLE "shop" LOGIN PASSWORD 'P@ss2026x'`) {
		t.Fatalf("应使用自定密码建角色,SQL: %s", sqls)
	}
	var row model.DbDatabase
	if err := svc.DB.Where("server_id = ? AND name = ?", 1, "shop").First(&row).Error; err != nil {
		t.Fatalf("admin 建库应落归属行: %v", err)
	}
	if row.UserID != admin.ID || row.Username != "shop" || row.Password != "P@ss2026x" {
		t.Fatalf("admin 归属行应含凭据: %+v", row)
	}

	// 非法自定密码 → 400 且不触达 CLI
	if _, err := svc.CreateDatabaseFor(context.Background(), admin, 1, "bad1", "中文密码"); err == nil {
		t.Fatal("非法密码应拒绝")
	}
	if n := len(rec.calls); n != 3 {
		t.Fatalf("密码校验失败不应执行 CLI,调用数: %d", n)
	}
}

// TestPgCreateDatabaseNameTooLong 实际库名超 PG 角色 63 字符上限 → 400,不触达 CLI;边界 63 放行。
func TestPgCreateDatabaseNameTooLong(t *testing.T) {
	svc, rec, _, _, _ := pgAcctEnv(t, nil)

	// admin 原样建 64 字符库名:pgValidateDBName 放行,但角色名限 63 → 400
	_, err := svc.CreateDatabaseFor(context.Background(), &Viewer{ID: 1, IsAdmin: true}, 1, strings.Repeat("d", 64), "")
	dbWantHTTPError(t, err, 400, "库名过长,无法创建同名账号(≤63)")
	if len(rec.calls) != 0 {
		t.Fatalf("超长库名不应执行 CLI,实际: %v", pgAllSQL(rec))
	}

	// 边界:63 字符放行
	if _, err := svc.CreateDatabaseFor(context.Background(), &Viewer{ID: 1, IsAdmin: true}, 1, strings.Repeat("e", 63), ""); err != nil {
		t.Fatalf("63 字符库名应放行: %v", err)
	}
}

// TestPgCreateDatabaseAccountExists 角色已存在 → 400 原样含 stderr,回滚删除刚建的库与角色。
func TestPgCreateDatabaseAccountExists(t *testing.T) {
	dbStubRandomPassword(t, "Rand0mPw12345678")
	svc, rec, _, alice, _ := pgAcctEnv(t, func(sql string) string {
		if strings.HasPrefix(sql, "CREATE ROLE") {
			return "psql: error: ERROR:  role \"alice_blog\" already exists"
		}
		return ""
	})

	_, err := svc.CreateDatabaseFor(context.Background(), alice, 1, "blog", "")
	dbWantHTTPError(t, err, 400, "role \"alice_blog\" already exists")
	want := []string{
		`CREATE DATABASE "alice_blog"`,
		`CREATE ROLE "alice_blog" LOGIN PASSWORD 'Rand0mPw12345678'`,
		`DROP DATABASE "alice_blog"`,
		// 回滚中对已删库 REVOKE、对未建出角色 DROP ROLE 在真实环境必然失败,
		// 尽力执行且失败不覆盖原始错误(此处 mock 对二者返回成功)
		`REVOKE ALL PRIVILEGES ON DATABASE "alice_blog" FROM "alice_blog"`,
		`DROP ROLE "alice_blog"`,
	}
	if got := pgAllSQL(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("失败后应回滚删库+删角色:\n got %v\nwant %v", got, want)
	}
	var count int64
	svc.DB.Model(&model.DbDatabase{}).Where("server_id = ?", 1).Count(&count)
	if count != 0 {
		t.Fatalf("回滚后不应残留归属行,实际: %d", count)
	}
}

// ---------- PostgreSQL:列表透传凭据 ----------

func TestPgListDatabasesCredentials(t *testing.T) {
	svc, _, admin, alice, _ := pgAcctEnv(t, nil)
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID, Username: "alice_blog", Password: "Rand0mPw12345678"})
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "legacy", UserID: alice.ID})

	rec := &pgExecRecorder{stdout: "datname,size_mb,encoding\nalice_blog,1.5,UTF8\nlegacy,0.2,UTF8\nplain,3.0,UTF8\n"}
	svc.run = rec.fn

	adminList, err := svc.ListDatabasesFor(context.Background(), admin, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(adminList) != 3 {
		t.Fatalf("admin 应全量 3 库,实际: %+v", adminList)
	}
	if adminList[0].Username != "alice_blog" || adminList[0].Password != "Rand0mPw12345678" {
		t.Fatalf("归属行凭据应透传: %+v", adminList[0])
	}
	if adminList[1].Username != "" || adminList[1].Password != "" {
		t.Fatalf("历史行凭据应为空串: %+v", adminList[1])
	}
	if adminList[2].Username != "" || adminList[2].Password != "" {
		t.Fatalf("无归属行库凭据应为空串: %+v", adminList[2])
	}

	aliceList, err := svc.ListDatabasesFor(context.Background(), alice, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(aliceList) != 2 || aliceList[0].Name != "alice_blog" || aliceList[1].Name != "legacy" {
		t.Fatalf("alice 应只见归属库: %+v", aliceList)
	}
}

// ---------- PostgreSQL:库账号改密 ----------

func TestPgChangeDatabasePassword(t *testing.T) {
	svc, rec, admin, alice, bob := pgAcctEnv(t, nil)
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID, Username: "alice_blog", Password: "OldPw123"})

	if err := svc.ChangeDatabasePassword(context.Background(), alice, 1, "alice_blog", "New2026pass"); err != nil {
		t.Fatalf("改密失败: %v", err)
	}
	want := []string{`ALTER ROLE "alice_blog" PASSWORD 'New2026pass'`}
	if got := pgAllSQL(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("改密 SQL 不符:\n got %v\nwant %v", got, want)
	}
	var row model.DbDatabase
	svc.DB.Where("server_id = ? AND name = ?", 1, "alice_blog").First(&row)
	if row.Password != "New2026pass" {
		t.Fatalf("归属行密码应更新,实际: %q", row.Password)
	}

	before := len(rec.calls)
	err := svc.ChangeDatabasePassword(context.Background(), bob, 1, "alice_blog", "x")
	dbWantHTTPError(t, err, 404, "数据库不存在或无权访问")
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "legacy", UserID: admin.ID})
	err = svc.ChangeDatabasePassword(context.Background(), admin, 1, "legacy", "x")
	dbWantHTTPError(t, err, 404, "该库没有面板创建的专属账号")
	err = svc.ChangeDatabasePassword(context.Background(), admin, 1, "ghost", "x")
	dbWantHTTPError(t, err, 404, "该库没有面板创建的专属账号")
	err = svc.ChangeDatabasePassword(context.Background(), alice, 1, "alice_blog", "bad'pw")
	dbWantHTTPError(t, err, 400)
	if len(rec.calls) != before {
		t.Fatalf("404/400 分支不应触达 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

// ---------- PostgreSQL:删库连角色 ----------

func TestPgDropDatabaseWithAccount(t *testing.T) {
	svc, rec, _, alice, _ := pgAcctEnv(t, nil)
	svc.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_blog", UserID: alice.ID, Username: "alice_blog", Password: "p"})

	if err := svc.DropDatabaseFor(context.Background(), alice, 1, "alice_blog"); err != nil {
		t.Fatalf("删库失败: %v", err)
	}
	want := []string{
		`DROP DATABASE "alice_blog"`,
		`REVOKE ALL PRIVILEGES ON DATABASE "alice_blog" FROM "alice_blog"`,
		`DROP ROLE "alice_blog"`,
	}
	if got := pgAllSQL(rec); !reflect.DeepEqual(got, want) {
		t.Fatalf("删库应连角色删(REVOKE 尽力 + DROP ROLE):\n got %v\nwant %v", got, want)
	}
	var count int64
	svc.DB.Model(&model.DbDatabase{}).Where("server_id = ?", 1).Count(&count)
	if count != 0 {
		t.Fatal("归属行应清理")
	}

	// REVOKE 失败(库已删时必然)不影响删角色:忽略继续
	svc2, rec2, _, alice2, _ := pgAcctEnv(t, func(sql string) string {
		if strings.HasPrefix(sql, "REVOKE") {
			return "psql: error: ERROR:  database \"alice_shop\" does not exist"
		}
		return ""
	})
	svc2.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_shop", UserID: alice2.ID, Username: "alice_shop", Password: "p"})
	if err := svc2.DropDatabaseFor(context.Background(), alice2, 1, "alice_shop"); err != nil {
		t.Fatalf("REVOKE 失败应忽略继续删角色: %v", err)
	}
	if got := pgAllSQL(rec2); len(got) != 3 || got[2] != `DROP ROLE "alice_shop"` {
		t.Fatalf("应继续 DROP ROLE,SQL: %v", got)
	}

	// 角色删除失败 → 库已删、归属行仍删除,400 提示
	svc3, rec3, _, alice3, _ := pgAcctEnv(t, func(sql string) string {
		if strings.HasPrefix(sql, "DROP ROLE") {
			return "psql: error: ERROR:  role \"alice_svc\" cannot be dropped because some objects depend on it"
		}
		return ""
	})
	svc3.DB.Create(&model.DbDatabase{ServerID: 1, Name: "alice_svc", UserID: alice3.ID, Username: "alice_svc", Password: "p"})
	err := svc3.DropDatabaseFor(context.Background(), alice3, 1, "alice_svc")
	dbWantHTTPError(t, err, 400, "数据库已删除,但专属账号删除失败", "cannot be dropped")
	if got := pgAllSQL(rec3); len(got) != 3 || got[0] != `DROP DATABASE "alice_svc"` || got[2] != `DROP ROLE "alice_svc"` {
		t.Fatalf("删库应先执行且最后尝试 DROP ROLE,SQL: %v", got)
	}
	svc3.DB.Model(&model.DbDatabase{}).Where("server_id = ?", 1).Count(&count)
	if count != 0 {
		t.Fatal("角色删除失败时归属行仍应删除")
	}

	// 历史行(空 Username)删库:仅 DROP DATABASE
	svc4, rec4, _, alice4, _ := pgAcctEnv(t, nil)
	svc4.DB.Create(&model.DbDatabase{ServerID: 1, Name: "legacy", UserID: alice4.ID})
	if err := svc4.DropDatabaseFor(context.Background(), alice4, 1, "legacy"); err != nil {
		t.Fatalf("历史行删库失败: %v", err)
	}
	if got := pgAllSQL(rec4); len(got) != 1 || got[0] != `DROP DATABASE "legacy"` {
		t.Fatalf("历史行删库不应动角色,SQL: %v", got)
	}
}
