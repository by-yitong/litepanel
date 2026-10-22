package service

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"litepanel/internal/model"
)

// ---------- 测试辅助(包级符号 redis 前缀,与 database_test.go 的 db 前缀隔离)----------

// redisExecCall 一次 CLI 调用记录(含 env,断言 REDISCLI_AUTH 注入)。
type redisExecCall struct {
	name string
	env  []string
	args []string
}

// redisReply 单次调用的编程响应。
type redisReply struct {
	stdout string
	stderr string
	err    error
}

// redisExecRecorder 可编程假 dbExecFn:记录全部调用(含 env),按队列依次返回响应,耗尽后返回零值。
type redisExecRecorder struct {
	calls []redisExecCall
	outs  []redisReply
}

func (r *redisExecRecorder) fn(_ context.Context, _ []string, name string, args ...string) (string, string, error) {
	r.calls = append(r.calls, redisExecCall{name: name, env: nil, args: append([]string(nil), args...)})
	if len(r.outs) > 0 {
		out := r.outs[0]
		r.outs = r.outs[1:]
		return out.stdout, out.stderr, out.err
	}
	return "", "", nil
}

// redisExecRecorderEnv 同上,但额外记录 env 参数(默认假执行签名不透出 env)。
type redisExecRecorderEnv struct {
	redisExecRecorder
	envSeen [][]string
}

func (r *redisExecRecorderEnv) fn(_ context.Context, env []string, name string, args ...string) (string, string, error) {
	r.envSeen = append(r.envSeen, append([]string(nil), env...))
	r.calls = append(r.calls, redisExecCall{name: name, env: append([]string(nil), env...), args: append([]string(nil), args...)})
	if len(r.outs) > 0 {
		out := r.outs[0]
		r.outs = r.outs[1:]
		return out.stdout, out.stderr, out.err
	}
	return "", "", nil
}

// redisTestService 构造注入假执行器的服务(独立临时 SQLite)。
func redisTestService(t *testing.T, fn dbExecFn) *RedisService {
	t.Helper()
	dir := t.TempDir()
	gdb, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); sqlDB.Close() })
	return &RedisService{DB: gdb, run: fn}
}

// redisStubLookPath 注入宿主机 redis-cli 探测结果。
func redisStubLookPath(t *testing.T, found bool) {
	t.Helper()
	orig := redisCliLookPath
	if found {
		redisCliLookPath = func(string) (string, error) { return "/usr/bin/redis-cli", nil }
	} else {
		redisCliLookPath = func(string) (string, error) { return "", errors.New("executable file not found") }
	}
	t.Cleanup(func() { redisCliLookPath = orig })
}

// redisMakeServer 落库一台 docker 接入、带密码的 Redis 服务器(Type=redis)。
func redisMakeServer(t *testing.T, svc *RedisService) *model.DbServer {
	t.Helper()
	srv, err := svc.CreateServer(&model.DbServer{
		Name: "local-redis", Kind: "docker", ContainerName: "redis7", Password: "secret", Remark: "test",
	})
	if err != nil {
		t.Fatalf("创建测试服务器失败: %v", err)
	}
	return srv
}

// ---------- 命令构造(docker / remote argv 与 env 断言)----------

func TestRedisBuildCommandDocker(t *testing.T) {
	t.Run("带密码", func(t *testing.T) {
		srv := &model.DbServer{Kind: "docker", ContainerName: "redis7", Password: "secret"}
		name, args, env, err := redisBuildCommand(srv, []string{"PING"})
		if err != nil {
			t.Fatal(err)
		}
		if name != "docker" {
			t.Fatalf("命令名应为 docker,got %s", name)
		}
		want := []string{"exec", "-i", "-e", "REDISCLI_AUTH=secret", "redis7", "redis-cli", "--raw", "PING"}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("argv 不符:\n got %v\nwant %v", args, want)
		}
		if !reflect.DeepEqual(env, []string{"REDISCLI_AUTH=secret"}) {
			t.Fatalf("env 不符: %v", env)
		}
	})
	t.Run("无密码不带 REDISCLI_AUTH", func(t *testing.T) {
		srv := &model.DbServer{Kind: "docker", ContainerName: "redis7"}
		_, args, env, err := redisBuildCommand(srv, []string{"INFO", "server"})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range args {
			if strings.Contains(a, "REDISCLI_AUTH") {
				t.Fatalf("无密码时 argv 不应含 REDISCLI_AUTH: %v", args)
			}
		}
		if len(env) != 0 {
			t.Fatalf("无密码时 env 应为空: %v", env)
		}
		want := []string{"exec", "-i", "redis7", "redis-cli", "--raw", "INFO", "server"}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("argv 不符:\n got %v\nwant %v", args, want)
		}
	})
	t.Run("缺容器名 400", func(t *testing.T) {
		srv := &model.DbServer{Kind: "docker"}
		_, _, _, err := redisBuildCommand(srv, []string{"PING"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
}

func TestRedisBuildCommandRemote(t *testing.T) {
	t.Run("带密码 env 注入", func(t *testing.T) {
		redisStubLookPath(t, true)
		srv := &model.DbServer{Kind: "remote", Host: "10.0.0.5", Port: 6380, Password: "rpw"}
		name, args, env, err := redisBuildCommand(srv, []string{"PING"})
		if err != nil {
			t.Fatal(err)
		}
		if name != "redis-cli" {
			t.Fatalf("命令名应为 redis-cli,got %s", name)
		}
		want := []string{"--raw", "-h", "10.0.0.5", "-p", "6380", "PING"}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("argv 不符:\n got %v\nwant %v", args, want)
		}
		// 密码只经 env 注入,不进 argv
		if !reflect.DeepEqual(env, []string{"REDISCLI_AUTH=rpw"}) {
			t.Fatalf("env 不符: %v", env)
		}
		for _, a := range args {
			if strings.Contains(a, "rpw") {
				t.Fatalf("密码不应出现在 argv: %v", args)
			}
		}
	})
	t.Run("无密码 env 为空", func(t *testing.T) {
		redisStubLookPath(t, true)
		srv := &model.DbServer{Kind: "remote", Host: "cache.example.com", Port: 6379}
		_, _, env, err := redisBuildCommand(srv, []string{"PING"})
		if err != nil {
			t.Fatal(err)
		}
		if len(env) != 0 {
			t.Fatalf("无密码时 env 应为空: %v", env)
		}
	})
	t.Run("端口缺省 6379", func(t *testing.T) {
		redisStubLookPath(t, true)
		srv := &model.DbServer{Kind: "remote", Host: "db.example.com", Port: 0}
		_, args, _, err := redisBuildCommand(srv, []string{"PING"})
		if err != nil {
			t.Fatal(err)
		}
		if args[4] != "6379" {
			t.Fatalf("端口 0 应落 6379,got %v", args)
		}
	})
	t.Run("无 redis-cli 500", func(t *testing.T) {
		redisStubLookPath(t, false)
		srv := &model.DbServer{Kind: "remote", Host: "10.0.0.5", Port: 6379}
		_, _, _, err := redisBuildCommand(srv, []string{"PING"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 500 {
			t.Fatalf("应 500,实际 %v", err)
		}
		if !strings.Contains(he.Msg, "未安装 redis-cli") {
			t.Fatalf("错误信息应提示安装 redis-cli,got %q", he.Msg)
		}
	})
}

// ---------- 连接测试 ----------

func TestRedisTestConnection(t *testing.T) {
	t.Run("PONG 成功", func(t *testing.T) {
		rec := &redisExecRecorderEnv{redisExecRecorder: redisExecRecorder{outs: []redisReply{{stdout: "PONG\n"}}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		msg, err := svc.TestConnection(context.Background(), srv.ID)
		if err != nil {
			t.Fatal(err)
		}
		if msg != "连接成功: PONG" {
			t.Fatalf("消息不符: %q", msg)
		}
		call := rec.calls[0]
		want := []string{"exec", "-i", "-e", "REDISCLI_AUTH=secret", "redis7", "redis-cli", "--raw", "PING"}
		if !reflect.DeepEqual(call.args, want) {
			t.Fatalf("PING argv 不符:\n got %v\nwant %v", call.args, want)
		}
	})
	t.Run("错误回复在 stdout → 400", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "WRONGPASS invalid username-password pair or user is disabled.\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		_, err := svc.TestConnection(context.Background(), srv.ID)
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
		if !strings.Contains(he.Msg, "WRONGPASS") {
			t.Fatalf("错误信息应含 WRONGPASS,got %q", he.Msg)
		}
	})
	t.Run("stderr 错误 → 400 关键行", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stderr: "Could not connect to Redis at 10.0.0.5:6379: Connection refused\n", err: errors.New("exit status 1")}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		_, err := svc.TestConnection(context.Background(), srv.ID)
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
		if !strings.Contains(he.Msg, "Connection refused") {
			t.Fatalf("错误信息应含 stderr 关键行,got %q", he.Msg)
		}
	})
}

// ---------- INFO 解析 ----------

func TestRedisParseINFO(t *testing.T) {
	// CRLF 与 LF 混合、多 section 注释行、值带空格
	raw := "# Server\r\nredis_version:7.2.4\r\nuptime_in_seconds:123456\r\n\r\n" +
		"# Memory\nmaxmemory_policy:novolatile-lru\nmaxmemory:0\nused_memory:1048576\n"
	m := redisParseINFO(raw)
	want := map[string]string{
		"redis_version":     "7.2.4",
		"uptime_in_seconds": "123456",
		"maxmemory_policy":  "novolatile-lru",
		"maxmemory":         "0",
		"used_memory":       "1048576",
	}
	if !reflect.DeepEqual(m, want) {
		t.Fatalf("解析不符:\n got %#v\nwant %#v", m, want)
	}
	if got := redisParseINFO(""); len(got) != 0 {
		t.Fatalf("空输出应返回空映射,实际 %#v", got)
	}
}

func TestRedisParseKeyspace(t *testing.T) {
	raw := "# Keyspace\r\ndb0:keys=3,expires=1,avg_ttl=0\r\ndb1:keys=12,expires=0,avg_ttl=0\ndb5:keys=1,expires=1,avg_ttl=0\n"
	dbs := redisParseKeyspace(raw)
	want := []RedisDbKeys{{DB: 0, Keys: 3}, {DB: 1, Keys: 12}, {DB: 5, Keys: 1}}
	if !reflect.DeepEqual(dbs, want) {
		t.Fatalf("keyspace 解析不符:\n got %#v\nwant %#v", dbs, want)
	}
	if got := redisParseKeyspace("# Keyspace\r\n"); got != nil {
		t.Fatalf("无 db 行应返回 nil,实际 %#v", got)
	}
	// 畸形行静默跳过
	if got := redisParseKeyspace("garbage\ndbx:keys=1\n"); len(got) != 0 {
		t.Fatalf("畸形行应跳过,实际 %#v", got)
	}
}

func TestRedisStats(t *testing.T) {
	// 五条 INFO 按序返回;keyspace 三 db 求和 totalKeys=16
	rec := &redisExecRecorder{outs: []redisReply{
		{stdout: "# Server\r\nredis_version:7.2.4\r\nuptime_in_seconds:3600\r\n"},
		{stdout: "# Clients\nconnected_clients:8\n"},
		{stdout: "# Memory\nused_memory:2097152\nmaxmemory:1073741824\nmaxmemory_policy:allkeys-lru\n"},
		{stdout: "# Persistence\naof_enabled:1\n"},
		{stdout: "# Keyspace\r\ndb0:keys=3,expires=1,avg_ttl=0\r\ndb1:keys=12,expires=0,avg_ttl=0\r\ndb2:keys=1,expires=0,avg_ttl=0\r\n"},
	}}
	svc := redisTestService(t, rec.fn)
	srv := redisMakeServer(t, svc)
	stats, err := svc.Stats(context.Background(), srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := &RedisStats{
		Version: "7.2.4", UptimeSeconds: 3600, ConnectedClients: 8,
		UsedMemoryBytes: 2097152, MaxMemoryBytes: 1073741824, MaxMemoryPolicy: "allkeys-lru",
		TotalKeys: 16, KeysPerDb: []RedisDbKeys{{DB: 0, Keys: 3}, {DB: 1, Keys: 12}, {DB: 2, Keys: 1}},
		AofEnabled: true,
	}
	if !reflect.DeepEqual(stats, want) {
		t.Fatalf("stats 不符:\n got %#v\nwant %#v", stats, want)
	}
	// 五条 INFO 子命令断言
	if len(rec.calls) != 5 {
		t.Fatalf("应恰好 5 次 INFO 调用,实际 %d", len(rec.calls))
	}
	for i, section := range []string{"server", "clients", "memory", "persistence", "keyspace"} {
		args := rec.calls[i].args
		if args[len(args)-2] != "INFO" || args[len(args)-1] != section {
			t.Fatalf("第 %d 次调用应为 INFO %s,实际 %v", i+1, section, args)
		}
	}
}

// ---------- SCAN ----------

func TestRedisListKeys(t *testing.T) {
	// SCAN 首行 cursor=3,其后 3 个 key;第 2 个 PTTL=-2(间隙被删)应跳过;
	// 第 1 个 PTTL=-1(永久)→ ttlSeconds=-1;第 3 个 PTTL=1500 → 1 秒
	rec := &redisExecRecorder{outs: []redisReply{
		{stdout: "3\nuser:1\nuser:gone\nsess:abc\n"},
		{stdout: "string\n"}, {stdout: "-1\n"},
		{stdout: "string\n"}, {stdout: "-2\n"},
		{stdout: "hash\n"}, {stdout: "1500\n"},
	}}
	svc := redisTestService(t, rec.fn)
	srv := redisMakeServer(t, svc)
	res, err := svc.ListKeys(context.Background(), srv.ID, "", "*", 50)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cursor != "3" {
		t.Fatalf("cursor 应为 3,实际 %q", res.Cursor)
	}
	wantKeys := []RedisKeyEntry{
		{Name: "user:1", Type: "string", TTLSeconds: -1},
		{Name: "sess:abc", Type: "hash", TTLSeconds: 1},
	}
	if !reflect.DeepEqual(res.Keys, wantKeys) {
		t.Fatalf("keys 不符:\n got %#v\nwant %#v", res.Keys, wantKeys)
	}
	// SCAN argv 断言
	scanArgs := rec.calls[0].args
	wantScan := []string{"exec", "-i", "-e", "REDISCLI_AUTH=secret", "redis7", "redis-cli", "--raw",
		"SCAN", "0", "MATCH", "*", "COUNT", "50"}
	if !reflect.DeepEqual(scanArgs, wantScan) {
		t.Fatalf("SCAN argv 不符:\n got %v\nwant %v", scanArgs, wantScan)
	}
	// TYPE/PTTL 逐 key 组装
	if got := rec.calls[1].args[len(rec.calls[1].args)-2:]; !reflect.DeepEqual(got, []string{"TYPE", "user:1"}) {
		t.Fatalf("TYPE 调用不符: %v", got)
	}
	if got := rec.calls[2].args[len(rec.calls[2].args)-2:]; !reflect.DeepEqual(got, []string{"PTTL", "user:1"}) {
		t.Fatalf("PTTL 调用不符: %v", got)
	}
}

func TestRedisListKeysScanDone(t *testing.T) {
	rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}}} // cursor 0 = 遍历完成,无 key
	svc := redisTestService(t, rec.fn)
	srv := redisMakeServer(t, svc)
	res, err := svc.ListKeys(context.Background(), srv.ID, "17", "user:*", 20)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cursor != "0" || len(res.Keys) != 0 {
		t.Fatalf("完成态应 cursor=0 且无 key,实际 %#v", res)
	}
	wantScan := []string{"SCAN", "17", "MATCH", "user:*", "COUNT", "20"}
	if got := rec.calls[0].args[len(rec.calls[0].args)-6:]; !reflect.DeepEqual(got, wantScan) {
		t.Fatalf("SCAN argv 不符:\n got %v\nwant %v", got, wantScan)
	}
}

func TestRedisListKeysValidationAndClamp(t *testing.T) {
	rec := &redisExecRecorder{}
	svc := redisTestService(t, rec.fn)
	srv := redisMakeServer(t, svc)
	ctx := context.Background()

	// match 含换行 / 超长、cursor 非数字 → 400 且不触达 CLI
	before := len(rec.calls)
	bad := []struct {
		cursor, match string
	}{
		{"0", strings.Repeat("a", 257)},
		{"0", "user:*\nDEL x"},
		{"abc", "*"},
		{"-1", "*"},
		{"0;rm -rf", "*"},
	}
	for _, tc := range bad {
		var he *HTTPError
		_, err := svc.ListKeys(ctx, srv.ID, tc.cursor, tc.match, 50)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("cursor=%q match=%q 应 400,实际 %v", tc.cursor, tc.match, err)
		}
	}
	if len(rec.calls) != before {
		t.Fatalf("校验失败不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}

	// count 边界:0 → 缺省 50;999 → 200;负数 → 50
	for _, tc := range []struct {
		in   int
		want string
	}{
		{0, "50"}, {999, "200"}, {-5, "50"}, {200, "200"}, {1, "1"},
	} {
		rec.outs = []redisReply{{stdout: "0\n"}}
		if _, err := svc.ListKeys(ctx, srv.ID, "0", "*", tc.in); err != nil {
			t.Fatalf("count=%d 不应报错: %v", tc.in, err)
		}
		args := rec.calls[len(rec.calls)-1].args
		if got := args[len(args)-1]; got != tc.want {
			t.Fatalf("count=%d 应落 %s,实际 %s", tc.in, tc.want, got)
		}
	}

	// match 空 → "*"
	rec.outs = []redisReply{{stdout: "0\n"}}
	if _, err := svc.ListKeys(ctx, srv.ID, "0", "", 50); err != nil {
		t.Fatal(err)
	}
	args := rec.calls[len(rec.calls)-1].args
	if args[len(args)-4] != "MATCH" || args[len(args)-3] != "*" {
		t.Fatalf("空 match 应落 *,实际 %v", args)
	}
}

// ---------- key 名与 match 校验 ----------

func TestRedisValidateKey(t *testing.T) {
	okNames := []string{"user:1", "sess:abc", "缓存键", strings.Repeat("k", 1024)}
	for _, name := range okNames {
		if err := redisValidateKey(name); err != nil {
			t.Fatalf("%q 应合法,实际 %v", name, err)
		}
	}
	bad := []struct{ name, why string }{
		{"", "空"},
		{strings.Repeat("k", 1025), "超长"},
		{"a\nb", "含换行"},
		{"a\rb", "含回车"},
	}
	for _, tc := range bad {
		var he *HTTPError
		err := redisValidateKey(tc.name)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("%s key %q 应 400,实际 %v", tc.why, tc.name, err)
		}
	}
}

func TestRedisKeyValidationBlocksCLI(t *testing.T) {
	rec := &redisExecRecorder{}
	svc := redisTestService(t, rec.fn)
	srv := redisMakeServer(t, svc)
	ctx := context.Background()
	before := len(rec.calls)
	for _, fn := range []func() error{
		func() error { _, err := svc.GetKey(ctx, srv.ID, ""); return err },
		func() error { _, err := svc.GetKey(ctx, srv.ID, strings.Repeat("k", 1025)); return err },
		func() error { _, err := svc.GetKey(ctx, srv.ID, "a\nb"); return err },
		func() error { return svc.SetKeyTTL(ctx, srv.ID, "", 60) },
		func() error { return svc.SetKeyValue(ctx, srv.ID, "a\nb", "v") },
		func() error { return svc.DeleteKey(ctx, srv.ID, "") },
	} {
		if err := fn(); err == nil {
			t.Fatal("非法 key 应拒绝")
		}
	}
	if len(rec.calls) != before {
		t.Fatalf("校验失败不应执行 CLI,调用数 %d → %d", before, len(rec.calls))
	}
}

// ---------- 单 key 详情 ----------

func TestRedisGetKeyString(t *testing.T) {
	t.Run("短值原样", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{
			{stdout: "string\n"}, {stdout: "300000\n"}, {stdout: "hello world\n"},
		}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		d, err := svc.GetKey(context.Background(), srv.ID, "greet")
		if err != nil {
			t.Fatal(err)
		}
		want := &RedisKeyDetail{Name: "greet", Type: "string", TTLSeconds: 300, Value: "hello world"}
		if !reflect.DeepEqual(d, want) {
			t.Fatalf("详情不符:\n got %#v\nwant %#v", d, want)
		}
	})
	t.Run("超 4096 字节截断带省略号", func(t *testing.T) {
		long := strings.Repeat("a", 5000)
		rec := &redisExecRecorder{outs: []redisReply{
			{stdout: "string\n"}, {stdout: "-1\n"}, {stdout: long + "\n"},
		}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		d, err := svc.GetKey(context.Background(), srv.ID, "big")
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Value) != redisValueMaxBytes+len("…") {
			t.Fatalf("应截断到 4096 字节 + 省略号,实际 %d", len(d.Value))
		}
		if !strings.HasSuffix(d.Value, "…") || !strings.HasPrefix(d.Value, "aaaa") {
			t.Fatalf("截断值应以 … 结尾: %q...", d.Value[:20])
		}
	})
	t.Run("NUL 与非法 UTF-8 截断到合法前缀", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{
			{stdout: "string\n"}, {stdout: "-1\n"}, {stdout: "ab\x00cd\n"},
		}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		d, err := svc.GetKey(context.Background(), srv.ID, "bin")
		if err != nil {
			t.Fatal(err)
		}
		if d.Value != "ab…" {
			t.Fatalf("NUL 处应截断,got %q", d.Value)
		}

		rec2 := &redisExecRecorder{outs: []redisReply{
			{stdout: "string\n"}, {stdout: "-1\n"}, {stdout: "你好\xff\xffzz\n"},
		}}
		svc2 := redisTestService(t, rec2.fn)
		srv2 := redisMakeServer(t, svc2)
		d2, err := svc2.GetKey(context.Background(), srv2.ID, "bin2")
		if err != nil {
			t.Fatal(err)
		}
		if d2.Value != "你好…" {
			t.Fatalf("非法 UTF-8 处应截断到合法前缀,got %q", d2.Value)
		}
		if !utf8.ValidString(d2.Value) {
			t.Fatalf("结果必须是合法 UTF-8: %q", d2.Value)
		}
	})
}

func TestRedisGetKeyCollections(t *testing.T) {
	cases := []struct {
		name    string
		outs    []redisReply
		typed   string
		wantVal string
	}{
		{
			name:    "list 少于 10 项",
			outs:    []redisReply{{stdout: "list\n"}, {stdout: "-1\n"}, {stdout: "3\n"}, {stdout: "a\nb\nc\n"}},
			wantVal: "3 项: a | b | c",
		},
		{
			name:    "list 超过 10 项补省略号",
			outs:    []redisReply{{stdout: "list\n"}, {stdout: "-1\n"}, {stdout: "12\n"}, {stdout: "v1\nv2\nv3\nv4\nv5\nv6\nv7\nv8\nv9\nv10\n"}},
			wantVal: "12 项: v1 | v2 | v3 | v4 | v5 | v6 | v7 | v8 | v9 | v10 | …",
		},
		{
			name:    "hash 摘要",
			outs:    []redisReply{{stdout: "hash\n"}, {stdout: "-1\n"}, {stdout: "15\n"}, {stdout: "f1\nf2\nf3\nf4\nf5\nf6\nf7\nf8\nf9\nf10\nf11\nf12\n"}},
			wantVal: "15 个字段: f1, f2, f3, f4, f5, f6, f7, f8, f9, f10, …",
		},
		{
			name:    "set 摘要",
			outs:    []redisReply{{stdout: "set\n"}, {stdout: "-1\n"}, {stdout: "42\n"}},
			wantVal: "42 个成员",
		},
		{
			name:    "zset 摘要",
			outs:    []redisReply{{stdout: "zset\n"}, {stdout: "5000\n"}, {stdout: "7\n"}},
			wantVal: "7 个成员",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &redisExecRecorder{outs: tc.outs}
			svc := redisTestService(t, rec.fn)
			srv := redisMakeServer(t, svc)
			d, err := svc.GetKey(context.Background(), srv.ID, "k")
			if err != nil {
				t.Fatal(err)
			}
			if d.Value != tc.wantVal {
				t.Fatalf("value 不符:\n got %q\nwant %q", d.Value, tc.wantVal)
			}
			if d.Type == "" {
				t.Fatal("type 应保留")
			}
		})
	}
}

func TestRedisGetKeyMissing(t *testing.T) {
	rec := &redisExecRecorder{outs: []redisReply{{stdout: "none\n"}}}
	svc := redisTestService(t, rec.fn)
	srv := redisMakeServer(t, svc)
	_, err := svc.GetKey(context.Background(), srv.ID, "gone")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 404 || he.Msg != "key 不存在" {
		t.Fatalf("应 404 key 不存在,实际 %v", err)
	}
}

// ---------- TTL 分支(EXPIRE / PERSIST)----------

func TestRedisSetTTL(t *testing.T) {
	ctx := context.Background()

	t.Run("正数 EXPIRE", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "1\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.SetKeyTTL(ctx, srv.ID, "sess:abc", 3600); err != nil {
			t.Fatal(err)
		}
		want := []string{"EXPIRE", "sess:abc", "3600"}
		if got := rec.calls[0].args[len(rec.calls[0].args)-3:]; !reflect.DeepEqual(got, want) {
			t.Fatalf("EXPIRE argv 不符:\n got %v\nwant %v", got, want)
		}
	})
	t.Run("负数 PERSIST", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "1\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.SetKeyTTL(ctx, srv.ID, "sess:abc", -1); err != nil {
			t.Fatal(err)
		}
		want := []string{"PERSIST", "sess:abc"}
		if got := rec.calls[0].args[len(rec.calls[0].args)-2:]; !reflect.DeepEqual(got, want) {
			t.Fatalf("PERSIST argv 不符:\n got %v\nwant %v", got, want)
		}
	})
	t.Run("0 拒绝", func(t *testing.T) {
		rec := &redisExecRecorder{}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		var he *HTTPError
		err := svc.SetKeyTTL(ctx, srv.ID, "k", 0)
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
		if len(rec.calls) != 0 {
			t.Fatal("不应触达 CLI")
		}
	})
	t.Run("key 不存在 404", func(t *testing.T) {
		for cmd, out := range map[string]string{"EXPIRE": "0\n", "PERSIST": "0\n"} {
			rec := &redisExecRecorder{outs: []redisReply{{stdout: out}}}
			svc := redisTestService(t, rec.fn)
			srv := redisMakeServer(t, svc)
			ttl := int64(60)
			if cmd == "PERSIST" {
				ttl = -1
			}
			var he *HTTPError
			err := svc.SetKeyTTL(ctx, srv.ID, "k", ttl)
			if !errors.As(err, &he) || he.Code != 404 {
				t.Fatalf("%s 返回 0 应 404,实际 %v", cmd, err)
			}
		}
	})
}

// ---------- 在线改值 ----------

func TestRedisSetKeyValue(t *testing.T) {
	ctx := context.Background()

	t.Run("string 成功 SET", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "string\n"}, {stdout: "OK\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.SetKeyValue(ctx, srv.ID, "config:mode", "strict"); err != nil {
			t.Fatal(err)
		}
		if got := rec.calls[1].args[len(rec.calls[1].args)-3:]; !reflect.DeepEqual(got, []string{"SET", "config:mode", "strict"}) {
			t.Fatalf("SET argv 不符: %v", got)
		}
	})
	t.Run("非 string 拒绝", func(t *testing.T) {
		for _, typ := range []string{"list", "hash", "set", "zset", "none", "stream"} {
			rec := &redisExecRecorder{outs: []redisReply{{stdout: typ + "\n"}}}
			svc := redisTestService(t, rec.fn)
			srv := redisMakeServer(t, svc)
			var he *HTTPError
			err := svc.SetKeyValue(ctx, srv.ID, "k", "v")
			if !errors.As(err, &he) || he.Code != 400 || he.Msg != "仅 string 类型可在线改值" {
				t.Fatalf("type=%s 应 400 仅 string,实际 %v", typ, err)
			}
			if len(rec.calls) != 1 {
				t.Fatalf("type=%s 不应执行 SET", typ)
			}
		}
	})
	t.Run("超长 value 拒绝且不触达 CLI", func(t *testing.T) {
		rec := &redisExecRecorder{}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		var he *HTTPError
		err := svc.SetKeyValue(ctx, srv.ID, "k", strings.Repeat("v", 65537))
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
		if len(rec.calls) != 0 {
			t.Fatal("长度校验应在 CLI 之前")
		}
		// 恰好 65536 合法
		rec.outs = []redisReply{{stdout: "string\n"}, {stdout: "OK\n"}}
		if err := svc.SetKeyValue(ctx, srv.ID, "k", strings.Repeat("v", 65536)); err != nil {
			t.Fatalf("65536 字节应合法: %v", err)
		}
	})
	t.Run("值含换行与特殊字符经单 argv 透传", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "string\n"}, {stdout: "OK\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		multi := "line1\nline2\ttab \"quoted\" 'single'"
		if err := svc.SetKeyValue(ctx, srv.ID, "k", multi); err != nil {
			t.Fatal(err)
		}
		args := rec.calls[1].args
		if args[len(args)-1] != multi {
			t.Fatalf("多行值应作为单个 argv 透传: %q", args[len(args)-1])
		}
	})
}

func TestRedisDeleteKey(t *testing.T) {
	rec := &redisExecRecorder{outs: []redisReply{{stdout: "1\n"}}}
	svc := redisTestService(t, rec.fn)
	srv := redisMakeServer(t, svc)
	if err := svc.DeleteKey(context.Background(), srv.ID, "sess:abc"); err != nil {
		t.Fatal(err)
	}
	if got := rec.calls[0].args[len(rec.calls[0].args)-2:]; !reflect.DeepEqual(got, []string{"DEL", "sess:abc"}) {
		t.Fatalf("DEL argv 不符: %v", got)
	}
}

// ---------- 服务器 CRUD(Redis 语义:无密码合法、clearPassword)----------

func TestRedisServerCRUD(t *testing.T) {
	rec := &redisExecRecorder{}
	svc := redisTestService(t, rec.fn)

	t.Run("无密码创建合法", func(t *testing.T) {
		srv, err := svc.CreateServer(&model.DbServer{Name: "cache-a", Kind: "docker", ContainerName: "redis7"})
		if err != nil {
			t.Fatal(err)
		}
		if srv.Password != "" || srv.Username != "" || srv.Type != "redis" {
			t.Fatalf("Redis 服务器应无密码/无用户名/Type=redis,实际 %#v", srv)
		}
	})
	t.Run("docker 缺容器名", func(t *testing.T) {
		_, err := svc.CreateServer(&model.DbServer{Name: "x", Kind: "docker"})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
	})
	t.Run("remote 缺主机 / 非法 host / 非法 kind", func(t *testing.T) {
		for _, in := range []*model.DbServer{
			{Name: "x", Kind: "remote"},
			{Name: "x", Kind: "remote", Host: "bad host"},
			{Name: "x", Kind: "remote", Host: "a/b"},
			{Name: "x", Kind: "ssh"},
		} {
			var he *HTTPError
			_, err := svc.CreateServer(in)
			if !errors.As(err, &he) || he.Code != 400 {
				t.Fatalf("%+v 应 400,实际 %v", in, err)
			}
		}
	})
	t.Run("remote 端口缺省 6379", func(t *testing.T) {
		srv, err := svc.CreateServer(&model.DbServer{Name: "r-remote", Kind: "remote", Host: "10.0.0.9"})
		if err != nil {
			t.Fatal(err)
		}
		if srv.Port != 6379 {
			t.Fatalf("端口应缺省 6379,实际 %d", srv.Port)
		}
	})

	srv := redisMakeServer(t, svc) // local-redis / docker / redis7 / secret

	t.Run("重名拒绝(含跨类型)", func(t *testing.T) {
		var he *HTTPError
		_, err := svc.CreateServer(&model.DbServer{Name: "local-redis", Kind: "remote", Host: "h"})
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "同名") {
			t.Fatalf("应 400 重名,实际 %v", err)
		}
	})

	t.Run("更新空密码保留旧密码", func(t *testing.T) {
		updated, err := svc.UpdateServer(srv.ID, &model.DbServer{
			Name: "local-redis", Kind: "docker", ContainerName: "redis7", Password: "", Remark: "改备注",
		}, false)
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

	t.Run("clearPassword 置空密码", func(t *testing.T) {
		updated, err := svc.UpdateServer(srv.ID, &model.DbServer{
			Name: "local-redis", Kind: "docker", ContainerName: "redis7", Password: "",
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		if updated.Password != "" {
			t.Fatalf("clearPassword=true 应置空,实际 %q", updated.Password)
		}
	})

	t.Run("clearPassword 但带新密码 → 新密码优先", func(t *testing.T) {
		updated, err := svc.UpdateServer(srv.ID, &model.DbServer{
			Name: "local-redis", Kind: "docker", ContainerName: "redis7", Password: "newpw",
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		if updated.Password != "newpw" {
			t.Fatalf("带新密码时应更新为新密码,实际 %q", updated.Password)
		}
	})

	t.Run("更新不存在 404", func(t *testing.T) {
		var he *HTTPError
		_, err := svc.UpdateServer(9999, &model.DbServer{Name: "x", Kind: "docker", ContainerName: "c"}, false)
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("应 404,实际 %v", err)
		}
	})

	t.Run("列表仅含 redis 类型", func(t *testing.T) {
		// 手工落一台 mysql 类型与一台空 type(存量默认)服务器,均不应出现在 Redis 列表
		if err := svc.DB.Create(&model.DbServer{Name: "legacy-mysql", Kind: "docker", ContainerName: "m", Type: ""}).Error; err != nil {
			t.Fatal(err)
		}
		if err := svc.DB.Create(&model.DbServer{Name: "pg-server", Kind: "docker", ContainerName: "p", Type: "postgres"}).Error; err != nil {
			t.Fatal(err)
		}
		servers, err := svc.ListServers()
		if err != nil {
			t.Fatal(err)
		}
		names := make(map[string]bool, len(servers))
		for _, s := range servers {
			if s.Type != "redis" {
				t.Fatalf("Redis 列表不应含 type=%q 的服务器: %s", s.Type, s.Name)
			}
			names[s.Name] = true
		}
		if names["legacy-mysql"] || names["pg-server"] {
			t.Fatalf("非 redis 服务器不应出现在列表: %v", names)
		}
		if !names["local-redis"] || !names["cache-a"] || !names["r-remote"] {
			t.Fatalf("redis 服务器应全部在列: %v", names)
		}
	})

	t.Run("删除后不再出现", func(t *testing.T) {
		if err := svc.DeleteServer(srv.ID); err != nil {
			t.Fatal(err)
		}
		var he *HTTPError
		err := svc.DeleteServer(srv.ID)
		if !errors.As(err, &he) || he.Code != 404 {
			t.Fatalf("重复删除应 404,实际 %v", err)
		}
		servers, err := svc.ListServers()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range servers {
			if s.ID == srv.ID {
				t.Fatal("已删除的服务器不应出现在列表")
			}
		}
	})
}

// ---------- 值清洗单元 ----------

func TestRedisSanitizeValue(t *testing.T) {
	cases := []struct {
		name, in string
		max      int
		want     string
	}{
		{"空值", "", 10, ""},
		{"无需截断", "hello", 10, "hello"},
		{"恰好边界", "12345", 5, "12345"},
		{"字节截断", "abcdef", 3, "abc…"},
		{"多字节不被劈开", "你好世界", 6, "你好…"}, // 6 字节=2 个汉字,边界在第 3 字节处回退
		{"NUL 截断", "ab\x00cd", 10, "ab…"},
		{"非法 UTF-8 截断", "a\xffb", 10, "a…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := redisSanitizeValue(tc.in, tc.max); got != tc.want {
				t.Fatalf("redisSanitizeValue(%q,%d) = %q, want %q", tc.in, tc.max, got, tc.want)
			}
		})
	}
	if got := redisSanitizeValue("ok", 0); got != "…" {
		t.Fatalf("max=0 应只剩省略号,got %q", got)
	}
}

// ---------- remote 全链路 ----------

func TestRedisRemoteEndToEnd(t *testing.T) {
	redisStubLookPath(t, true)
	rec := &redisExecRecorderEnv{redisExecRecorder: redisExecRecorder{outs: []redisReply{{stdout: "PONG\n"}}}}
	svc := redisTestService(t, rec.fn)
	srv, err := svc.CreateServer(&model.DbServer{
		Name: "remote-redis", Kind: "remote", Host: "10.0.0.9", Port: 6380, Password: "rpw",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TestConnection(context.Background(), srv.ID); err != nil {
		t.Fatal(err)
	}
	call := rec.calls[0]
	if call.name != "redis-cli" {
		t.Fatalf("命令名应为 redis-cli,实际 %s", call.name)
	}
	want := []string{"--raw", "-h", "10.0.0.9", "-p", "6380", "PING"}
	if !reflect.DeepEqual(call.args, want) {
		t.Fatalf("remote argv 不符:\n got %v\nwant %v", call.args, want)
	}
	if !reflect.DeepEqual(rec.envSeen[0], []string{"REDISCLI_AUTH=rpw"}) {
		t.Fatalf("密码应经 env 注入,实际 %v", rec.envSeen[0])
	}
}

func TestRedisRemoteWithoutClient(t *testing.T) {
	redisStubLookPath(t, false)
	rec := &redisExecRecorder{}
	svc := redisTestService(t, rec.fn)
	srv, err := svc.CreateServer(&model.DbServer{
		Name: "remote-redis", Kind: "remote", Host: "10.0.0.9",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.TestConnection(context.Background(), srv.ID)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 500 {
		t.Fatalf("应 500,实际 %v", err)
	}
	if !strings.Contains(he.Msg, "未安装 redis-cli") {
		t.Fatalf("错误信息不符: %q", he.Msg)
	}
	if len(rec.calls) != 0 {
		t.Fatal("不应触达 CLI")
	}
}

// ---------- 输出工具 ----------

func TestRedisLines(t *testing.T) {
	if got := redisLines(""); got != nil {
		t.Fatalf("空输出应 nil,实际 %#v", got)
	}
	if got := redisLines("a\r\nb\nc\r\n"); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("CRLF/LF 混合拆分不符: %#v", got)
	}
	if got := redisLines("a\n\nb\n"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("空行应丢弃: %#v", got)
	}
}

func TestRedisStderrKeyLine(t *testing.T) {
	if got := redisStderrKeyLine("\n  \n"); got != "" {
		t.Fatalf("全空行应返回空,got %q", got)
	}
	stderr := "Could not connect to Redis at 127.0.0.1:6379: Connection refused\nsecond line\n"
	if got := redisStderrKeyLine(stderr); got != "Could not connect to Redis at 127.0.0.1:6379: Connection refused" {
		t.Fatalf("应取首个非空行,got %q", got)
	}
}
