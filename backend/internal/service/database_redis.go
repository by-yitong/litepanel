// Redis 管理(v0.8):接入记录复用 db_servers 表(Type=redis),
// 经 redis-cli(docker exec 或宿主机)执行,契约见 docs/api/database-redis.md。
// 同包并行开发:本文件包级符号一律 redis/Redis 前缀。
package service

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// ---------- 常量与探测 ----------

const (
	// redisValueMaxBytes string 值预览截断长度。
	redisValueMaxBytes = 4096
	// redisSetMaxBytes SET 接口 value 上限。
	redisSetMaxBytes = 65536
	// redisKeyMaxBytes key 名长度上限。
	redisKeyMaxBytes = 1024
	// redisMatchMaxBytes SCAN MATCH 模式长度上限。
	redisMatchMaxBytes = 256
	// RedisScanCountDefault / redisScanCountMax SCAN COUNT 缺省与上限(缺省值供 handler 复用)。
	RedisScanCountDefault = 50
	redisScanCountMax     = 200
	// redisRemoteDefaultPort remote 接入缺省端口。
	redisRemoteDefaultPort = 6379
)

// redisCliLookPath 探测宿主机 redis-cli(包级变量,测试可注入;照抄 dbMysqlLookPath 模式)。
var redisCliLookPath = exec.LookPath

// redisCursorRe SCAN cursor 白名单:非负整数(0 表示起始/结束)。
var redisCursorRe = regexp.MustCompile(`^[0-9]+$`)

// ---------- 命令构造与执行 ----------

// redisBuildCommand 按 kind 构造 redis-cli 调用。
// docker:docker exec -i [-e REDISCLI_AUTH=<pw>] <容器> redis-cli --raw <子命令...>;
// remote:宿主机 redis-cli --raw -h <host> -p <port> <子命令...>,密码经 env 注入(不进 argv)。
// 返回 env 供两种方式统一处理(对 docker 无害,docker exec 不透传宿主环境)。
func redisBuildCommand(srv *model.DbServer, sub []string) (string, []string, []string, error) {
	var env []string
	if srv.Password != "" {
		env = []string{"REDISCLI_AUTH=" + srv.Password}
	}
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return "", nil, nil, Errf(400, "该服务器未配置容器名")
		}
		args := []string{"exec", "-i"}
		if srv.Password != "" {
			args = append(args, "-e", "REDISCLI_AUTH="+srv.Password)
		}
		args = append(args, srv.ContainerName, "redis-cli", "--raw")
		return "docker", append(args, sub...), env, nil
	case "remote", "local":
		// local 完全复用 remote 路径,仅 host 固定 127.0.0.1(输入被忽略)
		host := srv.Host
		if srv.Kind == "local" {
			host = dbLocalHost
		}
		if host == "" {
			return "", nil, nil, Errf(400, "该服务器未配置主机地址")
		}
		if _, err := redisCliLookPath("redis-cli"); err != nil {
			return "", nil, nil, Errf(500, "面板服务器未安装 redis-cli,请先安装(如 apt-get install redis-tools / dnf install redis)或改用 Docker 方式接入")
		}
		port := srv.Port
		if port <= 0 {
			port = redisRemoteDefaultPort
		}
		args := []string{"--raw", "-h", host, "-p", strconv.Itoa(port)}
		return "redis-cli", append(args, sub...), env, nil
	default:
		return "", nil, nil, Errf(400, "未知的服务器类型: %s", srv.Kind)
	}
}

// redisStderrKeyLine 取 stderr 首个非空行作为错误关键行。
func redisStderrKeyLine(stderr string) string {
	for _, line := range strings.Split(stderr, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// redisRun 执行单条 redis-cli 子命令;失败时把 stderr 关键行拼入错误信息。
func (s *RedisService) redisRun(ctx context.Context, srv *model.DbServer, sub ...string) (string, error) {
	name, args, env, err := redisBuildCommand(srv, sub)
	if err != nil {
		return "", err
	}
	stdout, stderr, runErr := s.run(ctx, env, name, args...)
	if runErr != nil {
		if detail := redisStderrKeyLine(stderr); detail != "" {
			return "", Errf(400, "Redis 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return "", Errf(400, "Redis 执行超时(30s)")
		}
		return "", Errf(400, "Redis 执行失败: %v", runErr)
	}
	return stdout, nil
}

// redisFirstLine 取 stdout 首个非空行(去 \r)。
func redisFirstLine(stdout string) string {
	for _, line := range strings.Split(stdout, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// redisLines 按行拆分 --raw 输出(兼容 \r\n / \n),丢弃空行。
func redisLines(stdout string) []string {
	stdout = strings.ReplaceAll(stdout, "\r\n", "\n")
	stdout = strings.TrimSuffix(stdout, "\n")
	if stdout == "" {
		return nil
	}
	parts := strings.Split(stdout, "\n")
	lines := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimRight(p, "\r")
		if p != "" {
			lines = append(lines, p)
		}
	}
	return lines
}

// redisAtoi 宽松整数解析(解析失败返回 0)。
func redisAtoi(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

// ---------- INFO 解析 ----------

// redisParseINFO 解析 INFO 输出为 key=value 映射(忽略 # Section 注释与空行,兼容 CRLF/LF)。
func redisParseINFO(stdout string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// redisParseKeyspace 解析 INFO keyspace 行(db0=keys=3,expires=1,avg_ttl=0)。
func redisParseKeyspace(stdout string) []RedisDbKeys {
	var dbs []RedisDbKeys
	for _, line := range redisLines(stdout) {
		if !strings.HasPrefix(line, "db") {
			continue
		}
		rest := strings.TrimPrefix(line, "db")
		dbPart, kv, ok := strings.Cut(rest, ":")
		if !ok {
			continue
		}
		dbNum, err := strconv.Atoi(strings.TrimSpace(dbPart))
		if err != nil || dbNum < 0 {
			continue
		}
		for _, item := range strings.Split(kv, ",") {
			k, v, ok := strings.Cut(item, "=")
			if ok && strings.TrimSpace(k) == "keys" {
				dbs = append(dbs, RedisDbKeys{DB: dbNum, Keys: redisAtoi(v)})
			}
		}
	}
	sort.Slice(dbs, func(i, j int) bool { return dbs[i].DB < dbs[j].DB })
	return dbs
}

// ---------- 值清洗 ----------

// redisFirstInvalidUTF8 返回首个非法 UTF-8 字节位置(无则 ok=false)。
func redisFirstInvalidUTF8(b []byte) (int, bool) {
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size <= 1 {
			return i, true
		}
		i += size
	}
	return 0, false
}

// redisSanitizeValue 预览值清洗:在首个 NUL / 非法 UTF-8 / max 字节处截断到合法前缀,
// 发生截断时以 "…" 结尾(命令行 --raw 对二进制值可能输出畸形内容)。
func redisSanitizeValue(raw string, max int) string {
	if raw == "" {
		return ""
	}
	b := []byte(raw)
	cut := len(b)
	truncated := false
	if i := bytes.IndexByte(b, 0); i >= 0 && i < cut {
		cut, truncated = i, true
	}
	if i, bad := redisFirstInvalidUTF8(b[:cut]); bad {
		cut, truncated = i, true
	}
	if cut > max {
		cut, truncated = max, true
	}
	if !truncated {
		return string(b)
	}
	for cut > 0 && !utf8.RuneStart(b[cut]) { // 回退到完整 rune 边界(cut<len(b),因发生了截断)
		cut--
	}
	return string(b[:cut]) + "…"
}

// ---------- 连接信息与改密 ----------

// redisPasswordMaxBytes 改密接口密码长度上限(CONFIG SET requirepass 单参数)。
const redisPasswordMaxBytes = 128

// redisValidatePassword 改密密码校验:空串=取消密码(合法);
// 非空时长度 1-128 字节且不含空白字符(空格/制表符/换行等)。
func redisValidatePassword(pw string) error {
	if pw == "" {
		return nil
	}
	if len(pw) > redisPasswordMaxBytes {
		return Errf(400, "密码长度不能超过 %d 字符", redisPasswordMaxBytes)
	}
	if i := strings.IndexFunc(pw, unicode.IsSpace); i >= 0 {
		return Errf(400, "密码不能包含空格或换行,请更换密码")
	}
	return nil
}

// ConnInfo 返回连接信息(连接信息抽屉;含明文密码,端点 admin-only;redis 无密码时空串)。
// 探测逻辑(docker0/出口地址)与 MySQL 模块共用,见 database.go。
func (s *RedisService) ConnInfo(ctx context.Context, id uint) (*DbConnInfo, error) {
	srv, err := s.redisGetServer(id)
	if err != nil {
		return nil, err
	}
	return dbAssembleConnInfo(ctx, srv), nil
}

// Redis 改密响应口径。
const (
	// redisPasswordPersisted CONFIG REWRITE 成功。
	redisPasswordPersisted = "密码已更新并持久化"
	// redisPasswordRewriteFailed CONFIG REWRITE 失败(密码已生效,重启后可能回退)。
	redisPasswordRewriteFailed = "密码已生效,但写入配置文件失败,重启后可能失效,请手动更新 requirepass"
)

// ChangePassword 修改实例密码:CONFIG SET requirepass <pw>(空串=取消密码),
// 随后 CONFIG REWRITE 持久化——REWRITE 失败仍算成功(message 提示手动更新);
// 成功后双写 db_servers.Password 与 sys_apps.Password(redis installed 记录)。
// 注意:改密后旧密码立即失效,REWRITE 用新密码认证(取消密码后无需认证)。
func (s *RedisService) ChangePassword(ctx context.Context, id uint, password string) (string, error) {
	if err := redisValidatePassword(password); err != nil {
		return "", err
	}
	srv, err := s.redisGetServer(id)
	if err != nil {
		return "", err
	}
	if _, err := s.redisRun(ctx, srv, "CONFIG", "SET", "requirepass", password); err != nil {
		return "", err
	}
	after := *srv
	after.Password = password
	message := redisPasswordPersisted
	if _, err := s.redisRun(ctx, &after, "CONFIG", "REWRITE"); err != nil {
		message = redisPasswordRewriteFailed
	}
	if err := dbUpdatePasswordRecords(s.DB, srv, []string{"redis"}, password); err != nil {
		return "", err
	}
	return message, nil
}

// ---------- 载荷类型 ----------

// RedisDbKeys 单个 db 的 key 数量(INFO keyspace)。
type RedisDbKeys struct {
	DB   int   `json:"db"`
	Keys int64 `json:"keys"`
}

// RedisStats INFO 概览(server/clients/memory/persistence/keyspace 汇总)。
type RedisStats struct {
	Version          string        `json:"version"`
	UptimeSeconds    int64         `json:"uptimeSeconds"`
	ConnectedClients int64         `json:"connectedClients"`
	UsedMemoryBytes  int64         `json:"usedMemoryBytes"`
	MaxMemoryBytes   int64         `json:"maxMemoryBytes"`
	MaxMemoryPolicy  string        `json:"maxMemoryPolicy"`
	TotalKeys        int64         `json:"totalKeys"`
	KeysPerDb        []RedisDbKeys `json:"keysPerDb"`
	AofEnabled       bool          `json:"aofEnabled"`
}

// RedisKeyEntry key 列表条目(SCAN + TYPE + PTTL)。
type RedisKeyEntry struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	TTLSeconds int64  `json:"ttlSeconds"` // -1 = 永久
}

// RedisScanResult SCAN 单批结果("0" cursor 表示遍历完成)。
type RedisScanResult struct {
	Cursor string          `json:"cursor"`
	Keys   []RedisKeyEntry `json:"keys"`
}

// RedisKeyDetail 单个 key 详情(value 为预览文本)。
type RedisKeyDetail struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	TTLSeconds int64  `json:"ttlSeconds"` // -1 = 永久
	Value      string `json:"value"`
}

// ---------- 校验 ----------

// redisValidateKey key 名校验:非空、≤1024 字节、不含换行符。
// argv 直传不经 shell,无注入面,仅防误操作与畸形输入。
func redisValidateKey(name string) error {
	if name == "" {
		return Errf(400, "key 名不能为空")
	}
	if len(name) > redisKeyMaxBytes {
		return Errf(400, "key 名长度不能超过 %d 字节", redisKeyMaxBytes)
	}
	if strings.ContainsAny(name, "\n\r") {
		return Errf(400, "key 名不能包含换行符")
	}
	return nil
}

// redisValidateMatch SCAN MATCH 模式校验:≤256 字节、不含换行。
func redisValidateMatch(match string) error {
	if len(match) > redisMatchMaxBytes {
		return Errf(400, "match 长度不能超过 %d 字节", redisMatchMaxBytes)
	}
	if strings.ContainsAny(match, "\n\r") {
		return Errf(400, "match 不能包含换行符")
	}
	return nil
}

// redisValidateServer 服务器输入校验(Redis 无密码是合法态;username 不用,存空)。
func redisValidateServer(srv *model.DbServer) error {
	srv.Name = strings.TrimSpace(srv.Name)
	srv.Kind = strings.TrimSpace(srv.Kind)
	srv.Host = strings.TrimSpace(srv.Host)
	srv.ContainerName = strings.TrimSpace(srv.ContainerName)
	if srv.Name == "" {
		return Errf(400, "名称不能为空")
	}
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return Errf(400, "docker 接入方式必须填写容器名")
		}
	case "remote":
		if srv.Host == "" {
			return Errf(400, "remote 接入方式必须填写主机地址")
		}
		if err := dbValidateHost(srv.Host); err != nil {
			return err
		}
		if srv.Port <= 0 {
			srv.Port = redisRemoteDefaultPort
		}
	case "local":
		// v0.9 本机接入:host 忽略输入、固定 127.0.0.1;containerName 忽略置空;端口缺省 6379
		srv.Host = dbLocalHost
		srv.ContainerName = ""
		if srv.Port <= 0 {
			srv.Port = dbLocalRedisPort
		}
	default:
		return Errf(400, "kind 必须为 docker、remote 或 local")
	}
	srv.Username = ""
	srv.Type = "redis"
	return nil
}

// ---------- 服务 ----------

// RedisService Redis 管理:实例 CRUD + INFO 概览 + Key 浏览。
type RedisService struct {
	DB  *gorm.DB
	run dbExecFn
}

// NewRedisService 构造服务(生产环境注入真实命令执行)。
func NewRedisService(db *gorm.DB) *RedisService {
	return &RedisService{DB: db, run: dbRealExec}
}

// redisGetServer 按 id 取服务器记录。
func (s *RedisService) redisGetServer(id uint) (*model.DbServer, error) {
	var srv model.DbServer
	if err := s.DB.First(&srv, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Errf(404, "数据库服务器不存在")
		}
		return nil, Errf(500, "查询数据库服务器失败: %v", err)
	}
	return &srv, nil
}

// GetServer 取服务器记录(handler 用于审计取名称)。
func (s *RedisService) GetServer(id uint) (*model.DbServer, error) {
	return s.redisGetServer(id)
}

// redisNameTaken 同名服务器是否已存在(db_servers.name 全表唯一,跨 MySQL/PG/Redis)。
func (s *RedisService) redisNameTaken(name string, excludeID uint) (bool, error) {
	q := s.DB.Model(&model.DbServer{}).Where("name = ?", name)
	if excludeID > 0 {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, Errf(500, "查询数据库服务器失败: %v", err)
	}
	return count > 0, nil
}

// ListServers 服务器列表(仅 Type=redis;密码 json:"-" 不回传)。
// v0.9:列表前触发本机库同步(软件商店安装状态变化即时反映);kind=local 排最前。
func (s *RedisService) ListServers() ([]model.DbServer, error) {
	syncLocalServers(s.DB)
	var servers []model.DbServer
	if err := s.DB.Where("type = ?", "redis").
		Order("CASE WHEN kind = 'local' THEN 0 ELSE 1 END").Order("id").
		Find(&servers).Error; err != nil {
		return nil, Errf(500, "查询数据库服务器列表失败: %v", err)
	}
	return servers, nil
}

// CreateServer 新增服务器(重名 400;Redis 无密码实例 password 可为空)。
func (s *RedisService) CreateServer(input *model.DbServer) (*model.DbServer, error) {
	if err := redisValidateServer(input); err != nil {
		return nil, err
	}
	if taken, err := s.redisNameTaken(input.Name, 0); err != nil {
		return nil, err
	} else if taken {
		return nil, Errf(400, "同名服务器已存在: %s", input.Name)
	}
	if err := s.DB.Create(input).Error; err != nil {
		return nil, Errf(500, "创建数据库服务器失败: %v", err)
	}
	return input, nil
}

// UpdateServer 更新服务器;password 为空且 !clearPassword = 保留旧密码,
// clearPassword=true 时置空密码(适配「从有密码改为无密码」场景)。
func (s *RedisService) UpdateServer(id uint, input *model.DbServer, clearPassword bool) (*model.DbServer, error) {
	srv, err := s.redisGetServer(id)
	if err != nil {
		return nil, err
	}
	if err := redisValidateServer(input); err != nil {
		return nil, err
	}
	if taken, err := s.redisNameTaken(input.Name, id); err != nil {
		return nil, err
	} else if taken {
		return nil, Errf(400, "同名服务器已存在: %s", input.Name)
	}
	srv.Name = input.Name
	srv.Type = "redis"
	srv.Kind = input.Kind
	srv.Host = input.Host
	srv.Port = input.Port
	srv.ContainerName = input.ContainerName
	srv.Username = ""
	srv.Remark = input.Remark
	switch {
	case input.Password != "":
		srv.Password = input.Password
	case clearPassword:
		srv.Password = ""
	}
	if err := s.DB.Save(srv).Error; err != nil {
		return nil, Errf(500, "保存数据库服务器失败: %v", err)
	}
	return srv, nil
}

// DeleteServer 仅删除面板记录,不动真实服务器。
func (s *RedisService) DeleteServer(id uint) error {
	res := s.DB.Delete(&model.DbServer{}, id)
	if res.Error != nil {
		return Errf(500, "删除数据库服务器失败: %v", res.Error)
	}
	if res.RowsAffected == 0 {
		return Errf(404, "数据库服务器不存在")
	}
	return nil
}

// TestConnection redis-cli PING,成功返回 "连接成功: PONG"。
// 部分错误(如 WRONGPASS)以正常退出码 + stdout 文本返回,故同时校验输出。
func (s *RedisService) TestConnection(ctx context.Context, id uint) (string, error) {
	srv, err := s.redisGetServer(id)
	if err != nil {
		return "", err
	}
	out, err := s.redisRun(ctx, srv, "PING")
	if err != nil {
		return "", err
	}
	if reply := redisFirstLine(out); reply != "PONG" {
		detail := reply
		if detail == "" {
			detail = "响应为空"
		}
		return "", Errf(400, "Redis 执行失败: %s", detail)
	}
	return "连接成功: PONG", nil
}

// redisStatsSections Stats 需要的 INFO 段:
// 契约响应含 connectedClients(clients 段)与 aofEnabled(persistence 段),
// 单靠 server/memory/keyspace 三段取不到,故按段逐一请求后合并解析。
var redisStatsSections = []string{"server", "clients", "memory", "persistence", "keyspace"}

// Stats INFO 概览:分节请求 server/clients/memory/persistence/keyspace 并汇总。
func (s *RedisService) Stats(ctx context.Context, id uint) (*RedisStats, error) {
	srv, err := s.redisGetServer(id)
	if err != nil {
		return nil, err
	}
	merged := make(map[string]string)
	var keyspaceRaw string
	for _, section := range redisStatsSections {
		out, err := s.redisRun(ctx, srv, "INFO", section)
		if err != nil {
			return nil, err
		}
		if section == "keyspace" {
			keyspaceRaw = out
			continue
		}
		for k, v := range redisParseINFO(out) {
			merged[k] = v
		}
	}
	stats := &RedisStats{
		Version:          merged["redis_version"],
		UptimeSeconds:    redisAtoi(merged["uptime_in_seconds"]),
		ConnectedClients: redisAtoi(merged["connected_clients"]),
		UsedMemoryBytes:  redisAtoi(merged["used_memory"]),
		MaxMemoryBytes:   redisAtoi(merged["maxmemory"]),
		MaxMemoryPolicy:  merged["maxmemory_policy"],
		KeysPerDb:        []RedisDbKeys{},
	}
	for _, dbk := range redisParseKeyspace(keyspaceRaw) {
		stats.KeysPerDb = append(stats.KeysPerDb, dbk)
		stats.TotalKeys += dbk.Keys
	}
	stats.AofEnabled = merged["aof_enabled"] == "1"
	return stats, nil
}

// ListKeys SCAN 单批:cursor("0"=结束)+ MATCH + COUNT;每个 key 追加 TYPE 与 PTTL。
// PTTL -2(遍历间隙被删除)的 key 跳过;PTTL -1 → ttlSeconds=-1(永久)。
func (s *RedisService) ListKeys(ctx context.Context, id uint, cursor, match string, count int) (*RedisScanResult, error) {
	srv, err := s.redisGetServer(id)
	if err != nil {
		return nil, err
	}
	if cursor = strings.TrimSpace(cursor); cursor == "" {
		cursor = "0"
	}
	if !redisCursorRe.MatchString(cursor) {
		return nil, Errf(400, "cursor 必须为非负整数")
	}
	if match = strings.TrimSpace(match); match == "" {
		match = "*"
	}
	if err := redisValidateMatch(match); err != nil {
		return nil, err
	}
	if count <= 0 {
		count = RedisScanCountDefault
	}
	if count > redisScanCountMax {
		count = redisScanCountMax
	}
	out, err := s.redisRun(ctx, srv, "SCAN", cursor, "MATCH", match, "COUNT", strconv.Itoa(count))
	if err != nil {
		return nil, err
	}
	lines := redisLines(out)
	if len(lines) == 0 {
		return nil, Errf(400, "Redis 执行失败: SCAN 输出为空")
	}
	res := &RedisScanResult{Cursor: lines[0], Keys: []RedisKeyEntry{}}
	for _, key := range lines[1:] {
		typOut, err := s.redisRun(ctx, srv, "TYPE", key)
		if err != nil {
			return nil, err
		}
		typ := strings.TrimSpace(typOut)
		pttlOut, err := s.redisRun(ctx, srv, "PTTL", key)
		if err != nil {
			return nil, err
		}
		pttl, perr := strconv.ParseInt(strings.TrimSpace(pttlOut), 10, 64)
		if perr != nil || pttl == -2 || typ == "none" {
			continue // 输出异常或 key 已在遍历间隙消失
		}
		ttl := int64(-1)
		if pttl >= 0 {
			ttl = pttl / 1000
		}
		res.Keys = append(res.Keys, RedisKeyEntry{Name: key, Type: typ, TTLSeconds: ttl})
	}
	return res, nil
}

// GetKey 单个 key 详情:TYPE 分支取值(string 截断预览;list/hash/set/zset 摘要)。
func (s *RedisService) GetKey(ctx context.Context, id uint, name string) (*RedisKeyDetail, error) {
	if err := redisValidateKey(name); err != nil {
		return nil, err
	}
	srv, err := s.redisGetServer(id)
	if err != nil {
		return nil, err
	}
	typOut, err := s.redisRun(ctx, srv, "TYPE", name)
	if err != nil {
		return nil, err
	}
	typ := strings.TrimSpace(typOut)
	if typ == "none" || typ == "" {
		return nil, Errf(404, "key 不存在")
	}
	pttlOut, err := s.redisRun(ctx, srv, "PTTL", name)
	if err != nil {
		return nil, err
	}
	ttl := int64(-1)
	if pttl := redisAtoi(pttlOut); pttl >= 0 {
		ttl = pttl / 1000
	}
	detail := &RedisKeyDetail{Name: name, Type: typ, TTLSeconds: ttl}
	switch typ {
	case "string":
		out, err := s.redisRun(ctx, srv, "GET", name)
		if err != nil {
			return nil, err
		}
		detail.Value = redisSanitizeValue(strings.TrimSuffix(out, "\n"), redisValueMaxBytes)
	case "list":
		llen, err := s.redisRun(ctx, srv, "LLEN", name)
		if err != nil {
			return nil, err
		}
		out, err := s.redisRun(ctx, srv, "LRANGE", name, "0", "9")
		if err != nil {
			return nil, err
		}
		detail.Value = redisSummarize(redisAtoi(llen), redisLines(out), "项", " | ", " | …")
	case "hash":
		hlen, err := s.redisRun(ctx, srv, "HLEN", name)
		if err != nil {
			return nil, err
		}
		out, err := s.redisRun(ctx, srv, "HKEYS", name)
		if err != nil {
			return nil, err
		}
		fields := redisLines(out)
		if len(fields) > 10 {
			fields = fields[:10]
		}
		detail.Value = redisSummarize(redisAtoi(hlen), fields, "个字段", ", ", ", …")
	case "set":
		out, err := s.redisRun(ctx, srv, "SCARD", name)
		if err != nil {
			return nil, err
		}
		detail.Value = strconv.FormatInt(redisAtoi(out), 10) + " 个成员"
	case "zset":
		out, err := s.redisRun(ctx, srv, "ZCARD", name)
		if err != nil {
			return nil, err
		}
		detail.Value = strconv.FormatInt(redisAtoi(out), 10) + " 个成员"
	default:
		detail.Value = "(暂不支持 " + typ + " 类型的预览)"
	}
	return detail, nil
}

// redisSummarize list/hash 摘要文本:"N 项: v1 | v2 | …"(超过已取条数时补省略号)。
func redisSummarize(total int64, items []string, unit, sep, more string) string {
	var b strings.Builder
	b.WriteString(strconv.FormatInt(total, 10))
	b.WriteString(" ")
	b.WriteString(unit)
	b.WriteString(": ")
	b.WriteString(strings.Join(items, sep))
	if total > int64(len(items)) {
		b.WriteString(more)
	}
	return redisSanitizeValue(b.String(), redisValueMaxBytes)
}

// SetKeyTTL 设置过期:ttlSeconds>0 → EXPIRE;<0 → PERSIST(设为永久);0 非法。
// 服务端返回 0 表示 key 不存在 → 404。
func (s *RedisService) SetKeyTTL(ctx context.Context, id uint, name string, ttlSeconds int64) error {
	if err := redisValidateKey(name); err != nil {
		return err
	}
	if ttlSeconds == 0 {
		return Errf(400, "ttlSeconds 须为非零:正数=过期秒数,负数=设为永久")
	}
	srv, err := s.redisGetServer(id)
	if err != nil {
		return err
	}
	if ttlSeconds > 0 {
		out, err := s.redisRun(ctx, srv, "EXPIRE", name, strconv.FormatInt(ttlSeconds, 10))
		if err != nil {
			return err
		}
		if strings.TrimSpace(out) == "0" {
			return Errf(404, "key 不存在")
		}
		return nil
	}
	out, err := s.redisRun(ctx, srv, "PERSIST", name)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "0" {
		return Errf(404, "key 不存在")
	}
	return nil
}

// SetKeyValue 在线改值:仅 TYPE=string 的 key(否则 400),value ≤65536 字节。
func (s *RedisService) SetKeyValue(ctx context.Context, id uint, name, value string) error {
	if err := redisValidateKey(name); err != nil {
		return err
	}
	if len(value) > redisSetMaxBytes {
		return Errf(400, "value 长度不能超过 %d 字节", redisSetMaxBytes)
	}
	srv, err := s.redisGetServer(id)
	if err != nil {
		return err
	}
	typOut, err := s.redisRun(ctx, srv, "TYPE", name)
	if err != nil {
		return err
	}
	if strings.TrimSpace(typOut) != "string" {
		return Errf(400, "仅 string 类型可在线改值")
	}
	_, err = s.redisRun(ctx, srv, "SET", name, value)
	return err
}

// DeleteKey DEL name(幂等,key 不存在也返回成功)。
func (s *RedisService) DeleteKey(ctx context.Context, id uint, name string) error {
	if err := redisValidateKey(name); err != nil {
		return err
	}
	srv, err := s.redisGetServer(id)
	if err != nil {
		return err
	}
	_, err = s.redisRun(ctx, srv, "DEL", name)
	return err
}

// ---------- 新增 key(v0.8.2)----------

// redisCreateMaxItems 集合类型(list/set/zset/hash)成员数量上限。
const redisCreateMaxItems = 1000

// RedisKeyItem 新增 key 的单个成员:zset 成员 / hash 字段 / list/set 元素。
type RedisKeyItem struct {
	Member string  `json:"member"` // zset 成员 / hash 字段名
	Value  string  `json:"value"`  // list/set 元素 / hash 字段值
	Score  float64 `json:"score"`  // zset 分数
}

// RedisCreateKeyRequest 新增 key 请求载荷(handler 直接绑定复用)。
type RedisCreateKeyRequest struct {
	Key        string         `json:"key" binding:"required"`
	Type       string         `json:"type" binding:"required"` // string|list|set|zset|hash
	TTLSeconds *int64         `json:"ttlSeconds"`              // nil 或 ≤0 = 永久;>0 = 秒
	Value      string         `json:"value"`                   // string 类型的值本体
	Items      []RedisKeyItem `json:"items"`                   // list/set/zset/hash 成员
}

// redisCreateCheckNUL 新增 key 载荷 NUL 校验:key 名与全部成员字符串(Value/Member)
// 不得包含 NUL 字符(--raw 行式输出无法承载二进制安全语义)。
func redisCreateCheckNUL(req *RedisCreateKeyRequest) error {
	if strings.ContainsRune(req.Key, 0) || strings.ContainsRune(req.Value, 0) {
		return Errf(400, "不能包含 NUL 字符")
	}
	for _, it := range req.Items {
		if strings.ContainsRune(it.Member, 0) || strings.ContainsRune(it.Value, 0) {
			return Errf(400, "不能包含 NUL 字符")
		}
	}
	return nil
}

// redisValidateCreateItems 集合类型成员校验:数量 1-1000;单项字符串 ≤64KB;
// list/set 取 Value 须非空;zset/hash 取 Member 须非空(hash 字段值可空串)。
func redisValidateCreateItems(typ string, items []RedisKeyItem) error {
	if len(items) < 1 || len(items) > redisCreateMaxItems {
		return Errf(400, "成员数量须为 1-%d", redisCreateMaxItems)
	}
	for _, it := range items {
		if len(it.Member) > redisSetMaxBytes || len(it.Value) > redisSetMaxBytes {
			return Errf(400, "值不能超过 64KB")
		}
		switch typ {
		case "list", "set":
			if it.Value == "" {
				return Errf(400, "成员值不能为空")
			}
		case "zset", "hash":
			if it.Member == "" {
				return Errf(400, "成员名不能为空")
			}
		}
	}
	return nil
}

// CreateKey 新增 key:EXISTS 预检(已存在 400 零写入)后按类型执行一条写命令
// (SET / RPUSH / SADD / ZADD / HSET);TTLSeconds 非 nil 且 >0 时补一条 EXPIRE,
// EXPIRE 失败(或返回 0)则 DEL 回滚并返回错误,不残留半成品。
// 全部经 redisRun argv 字面量传参,无注入面。
func (s *RedisService) CreateKey(ctx context.Context, id uint, req *RedisCreateKeyRequest) error {
	switch req.Type {
	case "string", "list", "set", "zset", "hash":
	default:
		return Errf(400, "类型仅支持 string/list/set/zset/hash")
	}
	if err := redisValidateKey(req.Key); err != nil {
		return err
	}
	if err := redisCreateCheckNUL(req); err != nil {
		return err
	}
	args := []string{"SET", req.Key, req.Value}
	switch req.Type {
	case "string":
		if len(req.Value) > redisSetMaxBytes {
			return Errf(400, "值不能超过 64KB")
		}
	default:
		if err := redisValidateCreateItems(req.Type, req.Items); err != nil {
			return err
		}
		cmd := map[string]string{"list": "RPUSH", "set": "SADD", "zset": "ZADD", "hash": "HSET"}[req.Type]
		args = []string{cmd, req.Key}
		for _, it := range req.Items {
			switch req.Type {
			case "list", "set":
				args = append(args, it.Value)
			case "zset":
				args = append(args, strconv.FormatFloat(it.Score, 'f', -1, 64), it.Member)
			case "hash":
				args = append(args, it.Member, it.Value)
			}
		}
	}
	srv, err := s.redisGetServer(id)
	if err != nil {
		return err
	}
	out, err := s.redisRun(ctx, srv, "EXISTS", req.Key)
	if err != nil {
		return err
	}
	if redisAtoi(out) >= 1 {
		return Errf(400, "key 已存在: %q", req.Key)
	}
	if _, err := s.redisRun(ctx, srv, args...); err != nil {
		return err
	}
	if req.TTLSeconds == nil || *req.TTLSeconds <= 0 {
		return nil
	}
	expOut, err := s.redisRun(ctx, srv, "EXPIRE", req.Key, strconv.FormatInt(*req.TTLSeconds, 10))
	if err == nil && strings.TrimSpace(expOut) != "0" {
		return nil
	}
	if err == nil { // EXPIRE 返回 0:建键后 key 已消失,视为失败
		err = Errf(400, "Redis 执行失败: EXPIRE 未生效(key 不存在)")
	}
	_, _ = s.redisRun(ctx, srv, "DEL", req.Key) // 回滚,失败仅放弃(连接级错误时 DEL 同样不可达)
	return err
}
