// 连接信息 + 改密测试(三类型共用一个文件):conn-info 装配(local 探测 / 非 local 两项 null)、
// docker0 与 route 出口解析(注入假 exec 样本:正常 / 无 docker0 / 无 src)、
// 改密 argv 断言(mysql 双变体、pg 引号转义、redis CONFIG SET+REWRITE 与空密码取消)、
// REWRITE 失败 message 分支、双写 db_servers+sys_apps(含无 sys_apps 记录时跳过)、404。
package service

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// ---------- 探测注入辅助 ----------

// dbProbeStub 假 dbProbeRun:按子命令(route → 出口地址样本,其余 → docker0 样本)返回,并记录调用。
type dbProbeStub struct {
	calls     []string
	dockerOut string
	dockerErr error
	routeOut  string
	routeErr  error
}

func (p *dbProbeStub) fn(_ context.Context, name string, args ...string) (string, error) {
	p.calls = append(p.calls, name+" "+strings.Join(args, " "))
	// 两种探测的 argv:ip -4 addr show docker0 / ip -4 route get 8.8.8.8(args[0] 恒为 "-4")
	if len(args) > 1 && args[1] == "route" {
		return p.routeOut, p.routeErr
	}
	return p.dockerOut, p.dockerErr
}

// dbStubProbeRun 注入假探测执行器(沿用 dbStubMysqlLookPath 的包级变量交换模式)。
func dbStubProbeRun(t *testing.T, s *dbProbeStub) {
	t.Helper()
	orig := dbProbeRun
	dbProbeRun = s.fn
	t.Cleanup(func() { dbProbeRun = orig })
}

// dbProbeSamples 真实 `ip` 命令样本输出。
const (
	dbSampleDocker0 = "4: docker0: <NO-BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc noqueue state UP group default\n" +
		"    inet 172.17.0.1/16 brd 172.17.255.255 scope global docker0\n" +
		"       valid_lft forever preferred_lft forever\n"
	dbSampleRoute = "8.8.8.8 via 192.168.1.1 dev eth0 src 192.168.1.5 uid 0\n    cache\n"
)

// dbPasswordOf 取 db_servers 行当前密码。
func dbPasswordOf(t *testing.T, gdb *gorm.DB, id uint) string {
	t.Helper()
	var srv model.DbServer
	if err := gdb.First(&srv, id).Error; err != nil {
		t.Fatalf("查询 db_servers 失败: %v", err)
	}
	return srv.Password
}

// dbConnInfoMakeSysApp 落一条 sys_apps 记录(直连 *gorm.DB,适配 Pg/RedisService 的测试服务)。
func dbConnInfoMakeSysApp(t *testing.T, gdb *gorm.DB, appID, status, password string) {
	t.Helper()
	if err := gdb.Create(&model.SysApp{AppID: appID, Name: appID, Status: status, Password: password}).Error; err != nil {
		t.Fatalf("造 sys_apps 记录失败: %v", err)
	}
}

// ---------- 探测解析 ----------

func TestDBDetectHostsParsing(t *testing.T) {
	t.Run("正常样本", func(t *testing.T) {
		stub := &dbProbeStub{dockerOut: dbSampleDocker0, routeOut: dbSampleRoute}
		dbStubProbeRun(t, stub)
		ctx := context.Background()
		if got := dbDetectDockerHost(ctx); got == nil || *got != "172.17.0.1" {
			t.Fatalf("docker0 应解析 172.17.0.1,实际 %v", got)
		}
		if got := dbDetectExternalHost(ctx); got == nil || *got != "192.168.1.5" {
			t.Fatalf("出口应解析 192.168.1.5,实际 %v", got)
		}
	})
	t.Run("无 docker0(命令失败)→ nil", func(t *testing.T) {
		stub := &dbProbeStub{dockerErr: errors.New(`Device "docker0" does not exist.`), routeOut: dbSampleRoute}
		dbStubProbeRun(t, stub)
		if got := dbDetectDockerHost(context.Background()); got != nil {
			t.Fatalf("无 docker0 应返回 nil,实际 %v", *got)
		}
	})
	t.Run("route 输出无 src → nil", func(t *testing.T) {
		stub := &dbProbeStub{dockerOut: dbSampleDocker0, routeOut: "8.8.8.8 via 192.168.1.1 dev eth0\n"}
		dbStubProbeRun(t, stub)
		if got := dbDetectExternalHost(context.Background()); got != nil {
			t.Fatalf("无 src 应返回 nil,实际 %v", *got)
		}
	})
	t.Run("探测失败不影响另一项", func(t *testing.T) {
		stub := &dbProbeStub{dockerErr: errors.New("exec: ip: not found"), routeOut: dbSampleRoute}
		dbStubProbeRun(t, stub)
		if got := dbDetectDockerHost(context.Background()); got != nil {
			t.Fatal("docker0 探测失败应 nil")
		}
		if got := dbDetectExternalHost(context.Background()); got == nil || *got != "192.168.1.5" {
			t.Fatal("route 探测应不受 docker0 失败影响")
		}
	})
}

// ---------- conn-info 装配(三类型)----------

func TestDBConnInfoAssembly(t *testing.T) {
	ctx := context.Background()

	t.Run("mysql local:探测生效且 host 恒 127.0.0.1", func(t *testing.T) {
		stub := &dbProbeStub{dockerOut: dbSampleDocker0, routeOut: dbSampleRoute}
		dbStubProbeRun(t, stub)
		svc := dbTestService(t, dbNoopExec)
		srv, err := svc.CreateServer(&model.DbServer{Name: "本机 MySQL", Kind: "local", Host: "9.9.9.9", Username: "root", Password: "LocalPw"})
		if err != nil {
			t.Fatal(err)
		}
		info, err := svc.ConnInfo(ctx, srv.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := &DbConnInfo{
			Kind: "local", Host: "127.0.0.1", Port: 3306,
			Username: "root", Password: "LocalPw",
			DockerHost:   dbStrPtr("172.17.0.1"),
			ExternalHost: dbStrPtr("192.168.1.5"),
		}
		if !reflect.DeepEqual(info, want) {
			t.Fatalf("conn-info 不符:\n got %#v\nwant %#v", info, want)
		}
		if len(stub.calls) != 2 {
			t.Fatalf("local 应恰好两次探测(docker0+route),实际 %v", stub.calls)
		}
	})
	t.Run("mysql 非 local:两项 null 且不触发探测", func(t *testing.T) {
		stub := &dbProbeStub{dockerOut: dbSampleDocker0, routeOut: dbSampleRoute}
		dbStubProbeRun(t, stub)
		svc := dbTestService(t, dbNoopExec)
		srv := dbMakeServer(t, svc) // docker 接入
		info, err := svc.ConnInfo(ctx, srv.ID)
		if err != nil {
			t.Fatal(err)
		}
		if info.Kind != "docker" || info.DockerHost != nil || info.ExternalHost != nil {
			t.Fatalf("非 local 应 dockerHost/externalHost 均为 null,实际 %#v", info)
		}
		if info.Username != "root" || info.Password != "secret" {
			t.Fatalf("kind/host/port/username/password 应取行内值,实际 %#v", info)
		}
		if len(stub.calls) != 0 {
			t.Fatalf("非 local 不应触发探测,实际 %v", stub.calls)
		}
	})
	t.Run("postgres local 与非 local", func(t *testing.T) {
		stub := &dbProbeStub{dockerOut: dbSampleDocker0, routeOut: dbSampleRoute}
		dbStubProbeRun(t, stub)
		svc := pgTestService(t, pgNoopExec)
		local, err := svc.CreateServer(&model.DbServer{Name: "本机 PG", Kind: "local", Username: "postgres", Password: "PgPw"})
		if err != nil {
			t.Fatal(err)
		}
		info, err := svc.ConnInfo(ctx, local.ID)
		if err != nil {
			t.Fatal(err)
		}
		if info.Host != "127.0.0.1" || info.Port != 5432 || info.Password != "PgPw" ||
			info.DockerHost == nil || *info.DockerHost != "172.17.0.1" || info.ExternalHost == nil || *info.ExternalHost != "192.168.1.5" {
			t.Fatalf("pg local conn-info 不符: %#v", info)
		}
		remote, err := svc.CreateServer(&model.DbServer{Name: "远程 PG", Kind: "remote", Host: "10.0.0.5", Username: "postgres", Password: "p"})
		if err != nil {
			t.Fatal(err)
		}
		info, err = svc.ConnInfo(ctx, remote.ID)
		if err != nil {
			t.Fatal(err)
		}
		if info.Host != "10.0.0.5" || info.DockerHost != nil || info.ExternalHost != nil {
			t.Fatalf("pg 非 local 两项应为 null,实际 %#v", info)
		}
	})
	t.Run("redis local:无密码时空串", func(t *testing.T) {
		stub := &dbProbeStub{dockerErr: errors.New("no ip"), routeErr: errors.New("no ip")}
		dbStubProbeRun(t, stub)
		svc := redisTestService(t, func(context.Context, []string, string, ...string) (string, string, error) {
			return "", "", nil
		})
		local, err := svc.CreateServer(&model.DbServer{Name: "本机 Redis", Kind: "local"})
		if err != nil {
			t.Fatal(err)
		}
		info, err := svc.ConnInfo(ctx, local.ID)
		if err != nil {
			t.Fatal(err)
		}
		if info.Password != "" || info.Port != 6379 || info.Username != "" {
			t.Fatalf("redis local 无密码应空串: %#v", info)
		}
		if info.DockerHost != nil || info.ExternalHost != nil {
			t.Fatalf("探测失败应返回 null,实际 %#v", info)
		}
	})
}

// dbStrPtr 字符串指针(测试构造用;与 siteconf_test 的 strPtr 隔离)。
func dbStrPtr(s string) *string { return &s }

// ---------- MySQL 改密 ----------

func TestDBChangePasswordMySQL(t *testing.T) {
	ctx := context.Background()

	t.Run("双变体 SQL 与双写", func(t *testing.T) {
		rec := &dbExecRecorder{}
		svc := dbTestService(t, rec.fn)
		srv := dbMakeServer(t, svc)
		dbConnInfoMakeSysApp(t, svc.DB, "mysql", model.SysAppStatusInstalled, "OldRootPw")
		dbConnInfoMakeSysApp(t, svc.DB, "mariadb", model.SysAppStatusInstalling, "MariaOld")

		if err := svc.ChangePassword(ctx, srv.ID, "NewPw123"); err != nil {
			t.Fatal(err)
		}
		if len(rec.calls) != 2 {
			t.Fatalf("应恰好两次 CLI 调用(localhost + %% 变体),实际 %d", len(rec.calls))
		}
		if got := rec.calls[0].args[len(rec.calls[0].args)-1]; got != "ALTER USER `root`@`localhost` IDENTIFIED BY 'NewPw123'" {
			t.Fatalf("localhost 变体 SQL 不符: %q", got)
		}
		if got := rec.calls[1].args[len(rec.calls[1].args)-1]; got != "ALTER USER `root`@`%` IDENTIFIED BY 'NewPw123'" {
			t.Fatalf("%% 变体 SQL 不符: %q", got)
		}
		// 双写:db_servers + sys_apps(installed 的 mysql 记录;installing 的 mariadb 不动)
		var row model.DbServer
		svc.DB.First(&row, srv.ID)
		if row.Password != "NewPw123" {
			t.Fatalf("db_servers.Password 应更新,实际 %q", row.Password)
		}
		var app model.SysApp
		svc.DB.Where("app_id = ?", "mysql").First(&app)
		if app.Password != "NewPw123" {
			t.Fatalf("sys_apps(mysql/installed)应更新,实际 %q", app.Password)
		}
		var maria model.SysApp
		svc.DB.Where("app_id = ?", "mariadb").First(&maria)
		if maria.Password != "MariaOld" {
			t.Fatalf("非 installed 的 mariadb 记录不应更新,实际 %q", maria.Password)
		}
	})
	t.Run("%变体失败仅忽略", func(t *testing.T) {
		var sqls []string
		fn := func(_ context.Context, _ []string, _ string, args ...string) (string, string, error) {
			sql := args[len(args)-1]
			sqls = append(sqls, sql)
			if strings.Contains(sql, "`%`") {
				return "", "ERROR 1396 (HY000): Operation ALTER USER failed for 'root'@'%'", errors.New("exit status 1")
			}
			return "", "", nil
		}
		svc := dbTestService(t, fn)
		srv := dbMakeServer(t, svc)
		if err := svc.ChangePassword(ctx, srv.ID, "NewPw123"); err != nil {
			t.Fatalf("'%%' 变体失败应忽略: %v", err)
		}
		if len(sqls) != 2 {
			t.Fatalf("两个变体都应执行,实际 %v", sqls)
		}
		if got := dbPasswordOf(t, svc.DB, srv.ID); got != "NewPw123" {
			t.Fatalf("面板记录仍应更新,实际 %q", got)
		}
	})
	t.Run("无 sys_apps 记录时跳过", func(t *testing.T) {
		svc := dbTestService(t, dbNoopExec)
		srv := dbMakeServer(t, svc)
		if err := svc.ChangePassword(ctx, srv.ID, "NewPw123"); err != nil {
			t.Fatalf("无 sys_apps 记录应直接跳过: %v", err)
		}
		if got := dbPasswordOf(t, svc.DB, srv.ID); got != "NewPw123" {
			t.Fatalf("db_servers.Password 应更新,实际 %q", got)
		}
		var count int64
		svc.DB.Model(&model.SysApp{}).Count(&count)
		if count != 0 {
			t.Fatalf("不应产生 sys_apps 记录,实际 %d 条", count)
		}
	})
	t.Run("非法密码 400 且不触达 CLI", func(t *testing.T) {
		rec := &dbExecRecorder{}
		svc := dbTestService(t, rec.fn)
		srv := dbMakeServer(t, svc)
		var he *HTTPError
		err := svc.ChangePassword(ctx, srv.ID, "has'quote")
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("非法密码应 400,实际 %v", err)
		}
		if len(rec.calls) != 0 {
			t.Fatal("校验失败不应执行 CLI")
		}
	})
}

// ---------- PostgreSQL 改密 ----------

func TestDBChangePasswordPg(t *testing.T) {
	ctx := context.Background()
	t.Run("ALTER ROLE 引号与双写", func(t *testing.T) {
		rec := &pgExecRecorder{}
		svc := pgTestService(t, rec.fn)
		srv := pgMakeServer(t, svc) // username=postgres
		dbConnInfoMakeSysApp(t, svc.DB, "postgresql", model.SysAppStatusInstalled, "PgOld")

		if err := svc.ChangePassword(ctx, srv.ID, "NewPw2026"); err != nil {
			t.Fatal(err)
		}
		if len(rec.calls) != 1 {
			t.Fatalf("应恰好一次 CLI 调用,实际 %d", len(rec.calls))
		}
		if got := rec.calls[0].args[len(rec.calls[0].args)-1]; got != `ALTER ROLE "postgres" PASSWORD 'NewPw2026'` {
			t.Fatalf("ALTER ROLE SQL 不符(角色名应双引号包裹): %q", got)
		}
		var row model.DbServer
		svc.DB.First(&row, srv.ID)
		if row.Password != "NewPw2026" {
			t.Fatalf("db_servers.Password 应更新,实际 %q", row.Password)
		}
		var app model.SysApp
		svc.DB.Where("app_id = ?", "postgresql").First(&app)
		if app.Password != "NewPw2026" {
			t.Fatalf("sys_apps(postgresql)应更新,实际 %q", app.Password)
		}
	})
	t.Run("mysql 的 sys_apps 记录不受影响", func(t *testing.T) {
		svc := pgTestService(t, pgNoopExec)
		srv := pgMakeServer(t, svc)
		dbConnInfoMakeSysApp(t, svc.DB, "mysql", model.SysAppStatusInstalled, "MyOld")
		if err := svc.ChangePassword(ctx, srv.ID, "NewPw2026"); err != nil {
			t.Fatal(err)
		}
		var app model.SysApp
		svc.DB.Where("app_id = ?", "mysql").First(&app)
		if app.Password != "MyOld" {
			t.Fatalf("pg 改密不应动 mysql 记录,实际 %q", app.Password)
		}
	})
}

// ---------- Redis 改密 ----------

func TestDBChangePasswordRedis(t *testing.T) {
	ctx := context.Background()

	t.Run("CONFIG SET + REWRITE 成功且换新密码认证", func(t *testing.T) {
		rec := &redisExecRecorder{}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc) // docker, password=secret
		dbConnInfoMakeSysApp(t, svc.DB, "redis", model.SysAppStatusInstalled, "RedisOld")

		msg, err := svc.ChangePassword(ctx, srv.ID, "NewPw123")
		if err != nil {
			t.Fatal(err)
		}
		if msg != "密码已更新并持久化" {
			t.Fatalf("message 不符: %q", msg)
		}
		if len(rec.calls) != 2 {
			t.Fatalf("应恰好两次调用(CONFIG SET + REWRITE),实际 %d", len(rec.calls))
		}
		wantSet := []string{"exec", "-i", "-e", "REDISCLI_AUTH=secret", "redis7", "redis-cli", "--raw", "CONFIG", "SET", "requirepass", "NewPw123"}
		if !reflect.DeepEqual(rec.calls[0].args, wantSet) {
			t.Fatalf("CONFIG SET argv 不符:\n got %v\nwant %v", rec.calls[0].args, wantSet)
		}
		wantRewrite := []string{"exec", "-i", "-e", "REDISCLI_AUTH=NewPw123", "redis7", "redis-cli", "--raw", "CONFIG", "REWRITE"}
		if !reflect.DeepEqual(rec.calls[1].args, wantRewrite) {
			t.Fatalf("REWRITE 应以新密码认证:\n got %v\nwant %v", rec.calls[1].args, wantRewrite)
		}
		var row model.DbServer
		svc.DB.First(&row, srv.ID)
		if row.Password != "NewPw123" {
			t.Fatalf("db_servers.Password 应更新,实际 %q", row.Password)
		}
		var app model.SysApp
		svc.DB.Where("app_id = ?", "redis").First(&app)
		if app.Password != "NewPw123" {
			t.Fatalf("sys_apps(redis)应更新,实际 %q", app.Password)
		}
	})
	t.Run("空密码=取消且无需认证", func(t *testing.T) {
		rec := &redisExecRecorder{}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		msg, err := svc.ChangePassword(ctx, srv.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		if msg != "密码已更新并持久化" {
			t.Fatalf("message 不符: %q", msg)
		}
		wantSet := []string{"exec", "-i", "-e", "REDISCLI_AUTH=secret", "redis7", "redis-cli", "--raw", "CONFIG", "SET", "requirepass", ""}
		if !reflect.DeepEqual(rec.calls[0].args, wantSet) {
			t.Fatalf("空密码应以空串传参:\n got %v\nwant %v", rec.calls[0].args, wantSet)
		}
		wantRewrite := []string{"exec", "-i", "redis7", "redis-cli", "--raw", "CONFIG", "REWRITE"}
		if !reflect.DeepEqual(rec.calls[1].args, wantRewrite) {
			t.Fatalf("取消密码后 REWRITE 不应带认证:\n got %v\nwant %v", rec.calls[1].args, wantRewrite)
		}
		if got := dbPasswordOf(t, svc.DB, srv.ID); got != "" {
			t.Fatalf("取消密码应清空面板记录,实际 %q", got)
		}
	})
	t.Run("REWRITE 失败仍算成功", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{
			{stdout: "OK\n"},
			{stderr: "ERR Unknown subcommand or wrong number of arguments", err: errors.New("exit status 1")},
		}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		msg, err := svc.ChangePassword(ctx, srv.ID, "NewPw123")
		if err != nil {
			t.Fatalf("REWRITE 失败不应报错: %v", err)
		}
		if msg != "密码已生效,但写入配置文件失败,重启后可能失效,请手动更新 requirepass" {
			t.Fatalf("REWRITE 失败 message 不符: %q", msg)
		}
		if got := dbPasswordOf(t, svc.DB, srv.ID); got != "NewPw123" {
			t.Fatalf("密码已生效,面板记录应更新,实际 %q", got)
		}
	})
	t.Run("remote 接入:REWRITE 经 env 注入新密码", func(t *testing.T) {
		redisStubLookPath(t, true)
		rec := &redisExecRecorderEnv{}
		svc := redisTestService(t, rec.fn)
		srv, err := svc.CreateServer(&model.DbServer{Name: "远程缓存", Kind: "remote", Host: "10.0.0.5", Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ChangePassword(ctx, srv.ID, "NewPw123"); err != nil {
			t.Fatal(err)
		}
		if len(rec.envSeen) != 2 {
			t.Fatalf("应两次调用,实际 %d", len(rec.envSeen))
		}
		if !reflect.DeepEqual(rec.envSeen[0], []string{"REDISCLI_AUTH=secret"}) {
			t.Fatalf("首次调用应以旧密码认证,实际 %v", rec.envSeen[0])
		}
		if !reflect.DeepEqual(rec.envSeen[1], []string{"REDISCLI_AUTH=NewPw123"}) {
			t.Fatalf("REWRITE 应以新密码认证,实际 %v", rec.envSeen[1])
		}
	})
	t.Run("非法密码 400 且不触达 CLI", func(t *testing.T) {
		rec := &redisExecRecorder{}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		for _, pw := range []string{"has space", "has\ttab", "has\nnewline", strings.Repeat("x", 129)} {
			var he *HTTPError
			_, err := svc.ChangePassword(ctx, srv.ID, pw)
			if !errors.As(err, &he) || he.Code != 400 {
				t.Fatalf("%q 应 400,实际 %v", pw, err)
			}
		}
		if len(rec.calls) != 0 {
			t.Fatal("校验失败不应执行 CLI")
		}
	})
}

// ---------- 404 ----------

func TestDBConnInfoAndChangePasswordNotFound(t *testing.T) {
	ctx := context.Background()
	assert404 := func(t *testing.T, err error) {
		t.Helper()
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("应 404,实际 %v", err)
		}
	}
	t.Run("mysql", func(t *testing.T) {
		svc := dbTestService(t, dbNoopExec)
		_, err := svc.ConnInfo(ctx, 9999)
		assert404(t, err)
		err = svc.ChangePassword(ctx, 9999, "NewPw123")
		assert404(t, err)
	})
	t.Run("postgres", func(t *testing.T) {
		svc := pgTestService(t, pgNoopExec)
		_, err := svc.ConnInfo(ctx, 9999)
		assert404(t, err)
		err = svc.ChangePassword(ctx, 9999, "NewPw2026")
		assert404(t, err)
	})
	t.Run("redis", func(t *testing.T) {
		svc := redisTestService(t, func(context.Context, []string, string, ...string) (string, string, error) {
			return "", "", nil
		})
		_, err := svc.ConnInfo(ctx, 9999)
		assert404(t, err)
		_, err = svc.ChangePassword(ctx, 9999, "NewPw123")
		assert404(t, err)
	})
}
