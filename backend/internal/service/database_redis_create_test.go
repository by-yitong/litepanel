package service

// 新增 key(v0.8.2)测试:五类型 argv golden、EXISTS 预检、输入校验、TTL 与回滚。
// 复用 database_redis_test.go 的 recorder 辅助(redisExecRecorder / redisTestService / redisMakeServer)。

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// redisCreateSubArgs 取第 i 次调用 argv 中 redis-cli 子命令段(跳过 docker exec 前缀到 --raw)。
func redisCreateSubArgs(t *testing.T, rec *redisExecRecorder, i int) []string {
	t.Helper()
	if i >= len(rec.calls) {
		t.Fatalf("第 %d 次调用不存在(共 %d 次)", i, len(rec.calls))
	}
	args := rec.calls[i].args
	for j, a := range args {
		if a == "--raw" {
			return args[j+1:]
		}
	}
	return nil
}

// redisTTLPtr int64 指针便捷构造。
func redisTTLPtr(v int64) *int64 { return &v }

// ---------- 五类型 argv golden ----------

func TestRedisCreateKeyArgvGolden(t *testing.T) {
	t.Run("string SET(允许空串)", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "OK\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.CreateKey(context.Background(), srv.ID, &RedisCreateKeyRequest{
			Key: "greet", Type: "string", Value: "hello world",
		}); err != nil {
			t.Fatal(err)
		}
		if len(rec.calls) != 2 {
			t.Fatalf("应恰好 2 次调用(EXISTS+SET),实际 %d", len(rec.calls))
		}
		if got := redisCreateSubArgs(t, rec, 0); !reflect.DeepEqual(got, []string{"EXISTS", "greet"}) {
			t.Fatalf("EXISTS argv 不符: %v", got)
		}
		if got := redisCreateSubArgs(t, rec, 1); !reflect.DeepEqual(got, []string{"SET", "greet", "hello world"}) {
			t.Fatalf("SET argv 不符: %v", got)
		}

		rec2 := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "OK\n"}}}
		svc2 := redisTestService(t, rec2.fn)
		srv2 := redisMakeServer(t, svc2)
		if err := svc2.CreateKey(context.Background(), srv2.ID, &RedisCreateKeyRequest{
			Key: "empty", Type: "string", Value: "",
		}); err != nil {
			t.Fatalf("string 空串应合法: %v", err)
		}
		if got := redisCreateSubArgs(t, rec2, 1); !reflect.DeepEqual(got, []string{"SET", "empty", ""}) {
			t.Fatalf("空串值应原样占位 argv: %v", got)
		}
	})
	t.Run("list RPUSH", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "2\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.CreateKey(context.Background(), srv.ID, &RedisCreateKeyRequest{
			Key: "queue:jobs", Type: "list",
			Items: []RedisKeyItem{{Value: "job1"}, {Value: "job2"}},
		}); err != nil {
			t.Fatal(err)
		}
		want := []string{"RPUSH", "queue:jobs", "job1", "job2"}
		if got := redisCreateSubArgs(t, rec, 1); !reflect.DeepEqual(got, want) {
			t.Fatalf("RPUSH argv 不符:\n got %v\nwant %v", got, want)
		}
	})
	t.Run("set SADD(重复成员由 Redis 去重)", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "1\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.CreateKey(context.Background(), srv.ID, &RedisCreateKeyRequest{
			Key: "tags", Type: "set",
			Items: []RedisKeyItem{{Value: "a"}, {Value: "b"}, {Value: "a"}},
		}); err != nil {
			t.Fatal(err)
		}
		want := []string{"SADD", "tags", "a", "b", "a"}
		if got := redisCreateSubArgs(t, rec, 1); !reflect.DeepEqual(got, want) {
			t.Fatalf("SADD argv 不符:\n got %v\nwant %v", got, want)
		}
	})
	t.Run("zset ZADD(分数 FormatFloat,1.5 不带尾零)", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "2\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.CreateKey(context.Background(), srv.ID, &RedisCreateKeyRequest{
			Key: "rank", Type: "zset",
			Items: []RedisKeyItem{{Member: "alice", Score: 1.5}, {Member: "bob", Score: 2}, {Member: "carol", Score: -0.25}},
		}); err != nil {
			t.Fatal(err)
		}
		want := []string{"ZADD", "rank", "1.5", "alice", "2", "bob", "-0.25", "carol"}
		if got := redisCreateSubArgs(t, rec, 1); !reflect.DeepEqual(got, want) {
			t.Fatalf("ZADD argv 不符:\n got %v\nwant %v", got, want)
		}
	})
	t.Run("hash HSET 多字段(字段值可空串)", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "2\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.CreateKey(context.Background(), srv.ID, &RedisCreateKeyRequest{
			Key: "user:1", Type: "hash",
			Items: []RedisKeyItem{{Member: "name", Value: "foo"}, {Member: "email", Value: ""}},
		}); err != nil {
			t.Fatal(err)
		}
		want := []string{"HSET", "user:1", "name", "foo", "email", ""}
		if got := redisCreateSubArgs(t, rec, 1); !reflect.DeepEqual(got, want) {
			t.Fatalf("HSET argv 不符:\n got %v\nwant %v", got, want)
		}
	})
	t.Run("恰好 1000 成员合法", func(t *testing.T) {
		items := make([]RedisKeyItem, 1000)
		for i := range items {
			items[i] = RedisKeyItem{Value: "v"}
		}
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "1000\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.CreateKey(context.Background(), srv.ID, &RedisCreateKeyRequest{
			Key: "big:list", Type: "list", Items: items,
		}); err != nil {
			t.Fatalf("1000 成员应合法: %v", err)
		}
		if got := redisCreateSubArgs(t, rec, 1); len(got) != 2+1000 {
			t.Fatalf("RPUSH 应含 1000 个成员参数,实际 %d", len(got)-2)
		}
	})
}

// ---------- EXISTS 预检 ----------

func TestRedisCreateKeyExists(t *testing.T) {
	rec := &redisExecRecorder{outs: []redisReply{{stdout: "1\n"}}}
	svc := redisTestService(t, rec.fn)
	srv := redisMakeServer(t, svc)
	var he *HTTPError
	err := svc.CreateKey(context.Background(), srv.ID, &RedisCreateKeyRequest{
		Key: "taken", Type: "string", Value: "v",
	})
	if !errors.As(err, &he) || he.Code != 400 || he.Msg != "key 已存在: \"taken\"" {
		t.Fatalf("应 400 key 已存在,实际 %v", err)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("已存在应零写入(仅 EXISTS 一次),实际 %d 次调用", len(rec.calls))
	}
	if got := redisCreateSubArgs(t, rec, 0); !reflect.DeepEqual(got, []string{"EXISTS", "taken"}) {
		t.Fatalf("EXISTS argv 不符: %v", got)
	}
}

// ---------- 输入校验(全部 400 且不触达 CLI)----------

func TestRedisCreateKeyValidation(t *testing.T) {
	big := strings.Repeat("v", 65537)
	many := make([]RedisKeyItem, 1001)
	for i := range many {
		many[i] = RedisKeyItem{Value: "v"}
	}
	bad := []struct {
		name string
		req  RedisCreateKeyRequest
		want string
	}{
		{"类型非法", RedisCreateKeyRequest{Key: "k", Type: "stream", Value: "v"}, "类型仅支持 string/list/set/zset/hash"},
		{"key 空", RedisCreateKeyRequest{Key: "", Type: "string", Value: "v"}, "key 名不能为空"},
		{"key 含换行", RedisCreateKeyRequest{Key: "a\nb", Type: "string", Value: "v"}, "key 名不能包含换行符"},
		{"key 超长", RedisCreateKeyRequest{Key: strings.Repeat("k", 1025), Type: "string", Value: "v"}, "key 名长度"},
		{"key 含 NUL", RedisCreateKeyRequest{Key: "a\x00b", Type: "string", Value: "v"}, "不能包含 NUL 字符"},
		{"string 值含 NUL", RedisCreateKeyRequest{Key: "k", Type: "string", Value: "a\x00b"}, "不能包含 NUL 字符"},
		{"成员值含 NUL", RedisCreateKeyRequest{Key: "k", Type: "hash", Items: []RedisKeyItem{{Member: "f", Value: "a\x00b"}}}, "不能包含 NUL 字符"},
		{"成员名含 NUL", RedisCreateKeyRequest{Key: "k", Type: "zset", Items: []RedisKeyItem{{Member: "m\x00", Score: 1}}}, "不能包含 NUL 字符"},
		{"string 值超 64KB", RedisCreateKeyRequest{Key: "k", Type: "string", Value: big}, "值不能超过 64KB"},
		{"list 零成员", RedisCreateKeyRequest{Key: "k", Type: "list"}, "成员数量须为 1-1000"},
		{"set 零成员", RedisCreateKeyRequest{Key: "k", Type: "set", Items: nil}, "成员数量须为 1-1000"},
		{"hash 成员越界", RedisCreateKeyRequest{Key: "k", Type: "hash", Items: many}, "成员数量须为 1-1000"},
		{"list 成员值空", RedisCreateKeyRequest{Key: "k", Type: "list", Items: []RedisKeyItem{{Value: ""}}}, "成员值不能为空"},
		{"set 成员值空", RedisCreateKeyRequest{Key: "k", Type: "set", Items: []RedisKeyItem{{Value: ""}}}, "成员值不能为空"},
		{"zset 成员名空", RedisCreateKeyRequest{Key: "k", Type: "zset", Items: []RedisKeyItem{{Member: "", Score: 1}}}, "成员名不能为空"},
		{"hash 字段名空", RedisCreateKeyRequest{Key: "k", Type: "hash", Items: []RedisKeyItem{{Member: "", Value: "v"}}}, "成员名不能为空"},
		{"成员值超 64KB", RedisCreateKeyRequest{Key: "k", Type: "list", Items: []RedisKeyItem{{Value: big}}}, "值不能超过 64KB"},
		{"成员名超 64KB", RedisCreateKeyRequest{Key: "k", Type: "hash", Items: []RedisKeyItem{{Member: big, Value: "v"}}}, "值不能超过 64KB"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			rec := &redisExecRecorder{}
			svc := redisTestService(t, rec.fn)
			srv := redisMakeServer(t, svc)
			var he *HTTPError
			err := svc.CreateKey(context.Background(), srv.ID, &tc.req)
			if !errors.As(err, &he) || he.Code != 400 {
				t.Fatalf("应 400,实际 %v", err)
			}
			if !strings.Contains(he.Msg, tc.want) {
				t.Fatalf("错误信息应含 %q,got %q", tc.want, he.Msg)
			}
			if len(rec.calls) != 0 {
				t.Fatalf("校验失败不应触达 CLI,实际 %d 次调用 %v", len(rec.calls), rec.calls[0].args)
			}
		})
	}
}

// ---------- TTL 与回滚 ----------

func TestRedisCreateKeyTTL(t *testing.T) {
	ctx := context.Background()

	t.Run("TTL>0 建键后 EXPIRE", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "OK\n"}, {stdout: "1\n"}}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		if err := svc.CreateKey(ctx, srv.ID, &RedisCreateKeyRequest{
			Key: "sess:new", Type: "string", Value: "v", TTLSeconds: redisTTLPtr(3600),
		}); err != nil {
			t.Fatal(err)
		}
		if len(rec.calls) != 3 {
			t.Fatalf("应 3 次调用(EXISTS+SET+EXPIRE),实际 %d", len(rec.calls))
		}
		want := []string{"EXPIRE", "sess:new", "3600"}
		if got := redisCreateSubArgs(t, rec, 2); !reflect.DeepEqual(got, want) {
			t.Fatalf("EXPIRE argv 不符:\n got %v\nwant %v", got, want)
		}
	})
	t.Run("TTL nil / 0 / 负数 不执行 EXPIRE", func(t *testing.T) {
		for _, ttl := range []*int64{nil, redisTTLPtr(0), redisTTLPtr(-5)} {
			rec := &redisExecRecorder{outs: []redisReply{{stdout: "0\n"}, {stdout: "OK\n"}}}
			svc := redisTestService(t, rec.fn)
			srv := redisMakeServer(t, svc)
			if err := svc.CreateKey(ctx, srv.ID, &RedisCreateKeyRequest{
				Key: "perm", Type: "string", Value: "v", TTLSeconds: ttl,
			}); err != nil {
				t.Fatal(err)
			}
			if len(rec.calls) != 2 {
				t.Fatalf("ttl=%v 不应执行 EXPIRE,调用数 %d", ttl, len(rec.calls))
			}
			for i := range rec.calls {
				if sub := redisCreateSubArgs(t, rec, i); sub[0] == "EXPIRE" {
					t.Fatalf("ttl=%v 不应出现 EXPIRE: %v", ttl, sub)
				}
			}
		}
	})
	t.Run("EXPIRE 失败 DEL 回滚", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{
			{stdout: "0\n"}, {stdout: "OK\n"},
			{stderr: "ERR invalid expire time\n", err: errors.New("exit status 1")},
			{stdout: "1\n"}, // DEL
		}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		var he *HTTPError
		err := svc.CreateKey(ctx, srv.ID, &RedisCreateKeyRequest{
			Key: "bad:ttl", Type: "string", Value: "v", TTLSeconds: redisTTLPtr(60),
		})
		if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "Redis 执行失败") {
			t.Fatalf("应 400 Redis 执行失败,实际 %v", err)
		}
		if len(rec.calls) != 4 {
			t.Fatalf("应 4 次调用(EXISTS+SET+EXPIRE+DEL),实际 %d", len(rec.calls))
		}
		if got := redisCreateSubArgs(t, rec, 3); !reflect.DeepEqual(got, []string{"DEL", "bad:ttl"}) {
			t.Fatalf("回滚 DEL argv 不符: %v", got)
		}
	})
	t.Run("EXPIRE 返回 0 同样回滚", func(t *testing.T) {
		rec := &redisExecRecorder{outs: []redisReply{
			{stdout: "0\n"}, {stdout: "OK\n"}, {stdout: "0\n"}, {stdout: "1\n"},
		}}
		svc := redisTestService(t, rec.fn)
		srv := redisMakeServer(t, svc)
		err := svc.CreateKey(ctx, srv.ID, &RedisCreateKeyRequest{
			Key: "gone", Type: "string", Value: "v", TTLSeconds: redisTTLPtr(60),
		})
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应 400,实际 %v", err)
		}
		if got := redisCreateSubArgs(t, rec, 3); !reflect.DeepEqual(got, []string{"DEL", "gone"}) {
			t.Fatalf("回滚 DEL argv 不符: %v", got)
		}
	})
}
