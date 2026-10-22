// 本机数据库自动接入(v0.9)测试:同步创建/更新、非 installed 不动、无记录不删、
// local 校验(host 强制/端口默认/密码必填)、命令构造 local=remote 同款 argv、
// 端口探测(net.Listen 起真端口)、ListServers 触发同步且 local 排最前。
package service

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"
	"time"

	"litepanel/internal/model"
)

// ---------- 测试辅助 ----------

// dbLocalTestDB 独立临时 SQLite(复用存量 dbTestService 的注入模式)。
func dbLocalTestDB(t *testing.T) *DatabaseService {
	t.Helper()
	return dbTestService(t, dbNoopExec)
}

// dbLocalMakeSysApp 落一条 sys_apps 记录。
func dbLocalMakeSysApp(t *testing.T, svc *DatabaseService, appID, status, password string) {
	t.Helper()
	if err := svc.DB.Create(&model.SysApp{AppID: appID, Name: appID, Status: status, Password: password}).Error; err != nil {
		t.Fatalf("造 sys_apps 记录失败: %v", err)
	}
}

// dbLocalGetServer 按 type+kind 取 DbServer,不存在时 ok=false。
func dbLocalGetServer(t *testing.T, svc *DatabaseService, dbType, kind string) (model.DbServer, bool) {
	t.Helper()
	var srv model.DbServer
	err := svc.DB.Where("type = ? AND kind = ?", dbType, kind).First(&srv).Error
	if err != nil {
		return srv, false
	}
	return srv, true
}

// ---------- syncLocalServers ----------

func TestSyncLocalServersCreates(t *testing.T) {
	svc := dbLocalTestDB(t)
	dbLocalMakeSysApp(t, svc, "mysql", model.SysAppStatusInstalled, "MyRootPw")
	dbLocalMakeSysApp(t, svc, "postgresql", model.SysAppStatusInstalled, "PgRootPw")
	dbLocalMakeSysApp(t, svc, "redis", model.SysAppStatusInstalled, "")

	syncLocalServers(svc.DB)

	cases := []struct {
		dbType, name, username, password string
		port                             int
	}{
		{"mysql", "本机 MySQL", "root", "MyRootPw", 3306},
		{"postgres", "本机 PostgreSQL", "postgres", "PgRootPw", 5432},
		{"redis", "本机 Redis", "", "", 6379},
	}
	for _, tc := range cases {
		srv, ok := dbLocalGetServer(t, svc, tc.dbType, "local")
		if !ok {
			t.Fatalf("%s 应创建 local 行", tc.dbType)
		}
		if srv.Host != "127.0.0.1" || srv.Port != tc.port || srv.ContainerName != "" ||
			srv.Name != tc.name || srv.Username != tc.username || srv.Password != tc.password {
			t.Fatalf("%s local 行字段不符: %+v", tc.dbType, srv)
		}
	}
	// 幂等:重复同步不新增行
	syncLocalServers(svc.DB)
	for _, tc := range cases {
		var count int64
		svc.DB.Model(&model.DbServer{}).Where("type = ? AND kind = ?", tc.dbType, "local").Count(&count)
		if count != 1 {
			t.Fatalf("%s local 行应恰有 1 条,实际 %d", tc.dbType, count)
		}
	}
}

func TestSyncLocalServersMysqlPrefersMysqlOverMariadb(t *testing.T) {
	svc := dbLocalTestDB(t)
	// 两者均 installed:按口径顺序取 mysql(app_id 先命中)
	dbLocalMakeSysApp(t, svc, "mariadb", model.SysAppStatusInstalled, "MariaPw")
	dbLocalMakeSysApp(t, svc, "mysql", model.SysAppStatusInstalled, "MyPw")

	syncLocalServers(svc.DB)

	srv, ok := dbLocalGetServer(t, svc, "mysql", "local")
	if !ok {
		t.Fatal("应创建 local 行")
	}
	if srv.Username != "root" || srv.Password != "MyPw" || srv.Port != 3306 {
		t.Fatalf("应取 mysql 口径(root/MyPw/3306),实际 %+v", srv)
	}
	// 仅 mariadb 时同样接入(root + mariadb 密码)
	svc2 := dbLocalTestDB(t)
	dbLocalMakeSysApp(t, svc2, "mariadb", model.SysAppStatusInstalled, "MariaPw")
	syncLocalServers(svc2.DB)
	srv2, ok := dbLocalGetServer(t, svc2, "mysql", "local")
	if !ok || srv2.Password != "MariaPw" || srv2.Username != "root" {
		t.Fatalf("mariadb 单独安装应建 local 行(root/MariaPw),实际 %+v ok=%v", srv2, ok)
	}
}

func TestSyncLocalServersUpdatesStandardValues(t *testing.T) {
	svc := dbLocalTestDB(t)
	dbLocalMakeSysApp(t, svc, "postgresql", model.SysAppStatusInstalled, "OldPw")

	syncLocalServers(svc.DB)
	srv, _ := dbLocalGetServer(t, svc, "postgres", "local")
	if srv.Password != "OldPw" {
		t.Fatalf("首次同步密码应为 OldPw,实际 %q", srv.Password)
	}

	// 用户改动 remark / sys_apps 密码变化 → 再同步:name/username/password/port 归标准值,remark 保留
	svc.DB.Model(&model.DbServer{}).Where("id = ?", srv.ID).
		Updates(map[string]any{"remark": "我的备注", "host": "10.0.0.9", "port": 15432, "name": "改名了", "username": "other"})
	svc.DB.Model(&model.SysApp{}).Where("app_id = ?", "postgresql").
		Update("password", "NewPw")

	syncLocalServers(svc.DB)

	updated, _ := dbLocalGetServer(t, svc, "postgres", "local")
	if updated.Name != "本机 PostgreSQL" || updated.Username != "postgres" || updated.Password != "NewPw" ||
		updated.Port != 5432 || updated.Host != "127.0.0.1" || updated.Remark != "我的备注" {
		t.Fatalf("再同步应归标准值且保留 remark,实际 %+v", updated)
	}
}

func TestSyncLocalServersSkipsNotInstalled(t *testing.T) {
	svc := dbLocalTestDB(t)
	// installing / error 状态:不创建
	dbLocalMakeSysApp(t, svc, "mysql", model.SysAppStatusInstalling, "pw")
	dbLocalMakeSysApp(t, svc, "postgresql", model.SysAppStatusError, "pw")
	syncLocalServers(svc.DB)

	for _, dbType := range []string{"mysql", "postgres", "redis"} {
		if _, ok := dbLocalGetServer(t, svc, dbType, "local"); ok {
			t.Fatalf("%s 状态非 installed 不应创建 local 行", dbType)
		}
	}

	// 已有 local 行(用户手动接入)且 sys_apps 变为 installing:不覆盖已有行
	dbLocalMakeSysApp(t, svc, "redis", model.SysAppStatusInstalled, "")
	syncLocalServers(svc.DB)
	svc.DB.Model(&model.SysApp{}).Where("app_id = ?", "redis").
		Update("status", model.SysAppStatusInstalling)
	svc.DB.Model(&model.DbServer{}).Where("type = ? AND kind = ?", "redis", "local").
		Update("password", "UserPw")

	syncLocalServers(svc.DB)

	srv, _ := dbLocalGetServer(t, svc, "redis", "local")
	if srv.Password != "UserPw" {
		t.Fatalf("sys_apps 非 installed 时不应同步密码,实际 %q", srv.Password)
	}
}

func TestSyncLocalServersNoRecordKeepsExisting(t *testing.T) {
	svc := dbLocalTestDB(t)
	// 用户手动接入的 local 行;sys_apps 无任何记录 → 不创建也不删除
	manual, err := svc.CreateServer(&model.DbServer{
		Name: "我的本机库", Kind: "local", Host: "whatever", Port: 13306,
		Username: "root", Password: "ManualPw",
	})
	if err != nil {
		t.Fatalf("kind=local 创建应成功: %v", err)
	}

	syncLocalServers(svc.DB)

	var count int64
	svc.DB.Model(&model.DbServer{}).Where("id = ?", manual.ID).Count(&count)
	if count != 1 {
		t.Fatal("无 sys_apps 记录时不应删除已有 local 行")
	}
	var srv model.DbServer
	svc.DB.First(&srv, manual.ID)
	if srv.Password != "ManualPw" || srv.Name != "我的本机库" {
		t.Fatalf("无 sys_apps 记录时不应改动已有 local 行,实际 %+v", srv)
	}
}

func TestListServersTriggersSyncAndLocalFirst(t *testing.T) {
	svc := dbLocalTestDB(t)
	// 先有一条存量 docker 接入(id 更小)
	if _, err := svc.CreateServer(&model.DbServer{
		Name: "远程库", Kind: "remote", Host: "10.0.0.5", Username: "root", Password: "p",
	}); err != nil {
		t.Fatal(err)
	}
	// ListServers 触发同步
	dbLocalMakeSysApp(t, svc, "mysql", model.SysAppStatusInstalled, "SyncPw")
	servers, err := svc.ListServers()
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 {
		t.Fatalf("应有 2 条记录,实际 %d", len(servers))
	}
	if servers[0].Kind != "local" || servers[0].Name != "本机 MySQL" || servers[0].Password != "SyncPw" {
		t.Fatalf("local 行应排最前且已同步,实际 %+v", servers[0])
	}
	if servers[1].Kind != "remote" {
		t.Fatalf("存量行应保持其后,实际 %+v", servers[1])
	}
}

// ---------- local 校验 ----------

func TestDBValidateServerLocal(t *testing.T) {
	t.Run("mysql: host 强制/端口默认/容器名清空", func(t *testing.T) {
		svc := dbLocalTestDB(t)
		srv, err := svc.CreateServer(&model.DbServer{
			Name: "本机测试", Kind: "local", Host: "9.9.9.9", ContainerName: "c", Username: "root", Password: "p",
		})
		if err != nil {
			t.Fatal(err)
		}
		if srv.Host != "127.0.0.1" || srv.Port != 3306 || srv.ContainerName != "" {
			t.Fatalf("local 输入应被归一(127.0.0.1/3306/空容器名),实际 %+v", srv)
		}
	})
	t.Run("mysql: create 缺密码 400", func(t *testing.T) {
		svc := dbLocalTestDB(t)
		_, err := svc.CreateServer(&model.DbServer{Name: "x", Kind: "local", Username: "root"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("local create 缺密码应 400,实际 %v", err)
		}
	})
	t.Run("mysql: update 空密码保留旧值", func(t *testing.T) {
		svc := dbLocalTestDB(t)
		created, err := svc.CreateServer(&model.DbServer{Name: "x", Kind: "local", Username: "root", Password: "old"})
		if err != nil {
			t.Fatal(err)
		}
		updated, err := svc.UpdateServer(created.ID, &model.DbServer{Name: "x", Kind: "local", Username: "root"})
		if err != nil {
			t.Fatal(err)
		}
		if updated.Password != "old" {
			t.Fatalf("update 空密码应保留旧值,实际 %q", updated.Password)
		}
	})
	t.Run("postgres: 端口默认 5432", func(t *testing.T) {
		input := &model.DbServer{Name: "pg-local", Kind: "local", Host: "ignored", Username: "postgres", Password: "p"}
		if err := pgValidateServer(input, true); err != nil {
			t.Fatal(err)
		}
		if input.Host != "127.0.0.1" || input.Port != 5432 || input.ContainerName != "" {
			t.Fatalf("pg local 输入应被归一,实际 %+v", input)
		}
	})
	t.Run("redis: 无密码合法、username 存空、端口默认 6379", func(t *testing.T) {
		input := &model.DbServer{Name: "redis-local", Kind: "local", Host: "ignored", Username: "nobody"}
		if err := redisValidateServer(input); err != nil {
			t.Fatal(err)
		}
		if input.Host != "127.0.0.1" || input.Port != 6379 || input.ContainerName != "" || input.Username != "" {
			t.Fatalf("redis local 输入应被归一,实际 %+v", input)
		}
	})
}

// ---------- 命令构造:local = remote 同款 argv ----------

func TestBuildCommandLocalEqualsRemote(t *testing.T) {
	t.Run("mysql", func(t *testing.T) {
		dbStubMysqlLookPath(t, true)
		localSrv := &model.DbServer{Kind: "local", Host: "不可信输入", Port: 3307, Username: "root", Password: "p"}
		remoteSrv := &model.DbServer{Kind: "remote", Host: "127.0.0.1", Port: 3307, Username: "root", Password: "p"}
		ln, lr, lerr := dbBuildCommand(localSrv, []string{"--batch"}, "SELECT 1")
		rn, rr, rerr := dbBuildCommand(remoteSrv, []string{"--batch"}, "SELECT 1")
		if lerr != nil || rerr != nil {
			t.Fatalf("构造失败: %v / %v", lerr, rerr)
		}
		if ln != rn || !reflect.DeepEqual(lr, rr) {
			t.Fatalf("local 与 remote argv 应一致:\nlocal  %s %v\nremote %s %v", ln, lr, rn, rr)
		}
	})
	t.Run("postgres", func(t *testing.T) {
		pgStubPsqlLookPath(t, true)
		localSrv := &model.DbServer{Kind: "local", Host: "不可信输入", Port: 0, Username: "postgres", Password: "p", Type: "postgres"}
		remoteSrv := &model.DbServer{Kind: "remote", Host: "127.0.0.1", Port: 5432, Username: "postgres", Password: "p", Type: "postgres"}
		ln, la, le, lerr := pgBuildCommand(localSrv, "SELECT 1")
		rn, ra, re, rerr := pgBuildCommand(remoteSrv, "SELECT 1")
		if lerr != nil || rerr != nil {
			t.Fatalf("构造失败: %v / %v", lerr, rerr)
		}
		if ln != rn || !reflect.DeepEqual(la, ra) || !reflect.DeepEqual(le, re) {
			t.Fatalf("local 与 remote 应一致:\nlocal  %s %v %v\nremote %s %v %v", ln, la, le, rn, ra, re)
		}
	})
	t.Run("redis", func(t *testing.T) {
		redisStubLookPath(t, true)
		localSrv := &model.DbServer{Kind: "local", Host: "不可信输入", Port: 0, Password: "p", Type: "redis"}
		remoteSrv := &model.DbServer{Kind: "remote", Host: "127.0.0.1", Port: 6379, Password: "p", Type: "redis"}
		ln, la, le, lerr := redisBuildCommand(localSrv, []string{"PING"})
		rn, ra, re, rerr := redisBuildCommand(remoteSrv, []string{"PING"})
		if lerr != nil || rerr != nil {
			t.Fatalf("构造失败: %v / %v", lerr, rerr)
		}
		if ln != rn || !reflect.DeepEqual(la, ra) || !reflect.DeepEqual(le, re) {
			t.Fatalf("local 与 remote 应一致:\nlocal  %s %v %v\nremote %s %v %v", ln, la, le, rn, ra, re)
		}
	})
}

// ---------- 端口探测(net.Listen 起真端口)----------

func TestDBProbeLocalPort(t *testing.T) {
	// 起真监听:探测为 true
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("起监听失败: %v", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	if !dbProbeLocalPort(addr.Port) {
		t.Fatalf("端口 %d 监听中,探测应返回 true", addr.Port)
	}
	_ = ln.Close()
	// 关闭后:探测为 false
	if dbProbeLocalPort(addr.Port) {
		t.Fatalf("端口 %d 已关闭,探测应返回 false", addr.Port)
	}
	// DetectLocalDatabases 仅断言可调用与字段完整性(固定端口在本机的真实状态不可控,不断言取值)
	detected := DetectLocalDatabases()
	_ = detected.Mysql
	_ = detected.Postgres
	_ = detected.Redis
}

// dbProbeLocalPort 超时路径兜底:注入假拨号器验证「错误即 false」分支。
func TestDBProbeLocalPortDialError(t *testing.T) {
	orig := dbLocalDialTimeout
	dbLocalDialTimeout = func(_, _ string, _ time.Duration) (net.Conn, error) {
		return nil, context.DeadlineExceeded
	}
	t.Cleanup(func() { dbLocalDialTimeout = orig })
	if dbProbeLocalPort(12345) {
		t.Fatal("拨号失败应返回 false")
	}
}
