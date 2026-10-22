// MySQL/MariaDB 服务器管理:统一走 mysql 客户端 CLI(docker exec 或宿主机 mysql),
// 不引入 Go MySQL 驱动。同包并行开发:本文件包级符号一律 db/Db 前缀。
package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// ---------- CLI 执行抽象 ----------

// dbExecFn 统一命令执行入口:生产用 exec.Command,测试注入假实现断言 argv。
// env 为追加的环境变量(如 PGPASSWORD/REDISCLI_AUTH,密码不进 argv 避免泄漏在 ps)。
type dbExecFn func(ctx context.Context, env []string, name string, args ...string) (stdout, stderr string, err error)

const (
	// dbQueryTimeout 单条 mysql 命令超时。
	dbQueryTimeout = 30 * time.Second
	// dbQueryMaxRows /query 接口返回行数上限(超出截断并标记 truncated)。
	dbQueryMaxRows = 500
	// dbDefaultCharset 建库默认字符集。
	dbDefaultCharset = "utf8mb4"
)

// dbMysqlLookPath 探测宿主机 mysql 客户端(包级变量,测试可注入)。
var dbMysqlLookPath = exec.LookPath

// dbRealExec 真实命令执行:合并 30s 超时(外层 ctx 已有 deadline 时取更早者)。
func dbRealExec(ctx context.Context, env []string, name string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, dbQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// ---------- 校验与转义 ----------

var (
	// dbIdentRe 库名/用户名/字符集白名单。
	dbIdentRe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	// dbHostRe 主机模式白名单(含 % 通配与 IP/域名)。
	dbHostRe = regexp.MustCompile(`^[A-Za-z0-9._%]+$`)
	// dbGrantOnRe 从 SHOW GRANTS 行提取 ON `db`.* / ON *.* 的目标库。
	dbGrantOnRe = regexp.MustCompile("ON\\s+(?:`([^`]+)`|\\*)\\.\\*")
)

// dbValidateDBName 校验库名白名单。
func dbValidateDBName(name string) error {
	if !dbIdentRe.MatchString(name) {
		return Errf(400, "库名只允许字母、数字、下划线:%q", name)
	}
	return nil
}

// dbValidateUsername 校验用户名白名单。
func dbValidateUsername(name string) error {
	if !dbIdentRe.MatchString(name) {
		return Errf(400, "用户名只允许字母、数字、下划线:%q", name)
	}
	return nil
}

// dbValidateHost 校验 host 白名单。
func dbValidateHost(host string) error {
	if !dbHostRe.MatchString(host) {
		return Errf(400, "host 只允许字母、数字、点、下划线、百分号:%q", host)
	}
	return nil
}

// dbValidateCharset 校验字符集白名单。
func dbValidateCharset(cs string) error {
	if !dbIdentRe.MatchString(cs) {
		return Errf(400, "字符集只允许字母、数字、下划线:%q", cs)
	}
	return nil
}

// dbValidateSQLPassword SQL 字面量拼接前的密码校验:
// 仅可打印 ASCII,且不含单引号/双引号/反斜杠。
func dbValidateSQLPassword(pw string) error {
	if pw == "" {
		return Errf(400, "密码不能为空")
	}
	for i := 0; i < len(pw); i++ {
		c := pw[i]
		if c == '\'' || c == '"' || c == '\\' {
			return Errf(400, "密码不能包含单引号、双引号或反斜杠,请更换密码")
		}
		if c < 0x20 || c > 0x7e {
			return Errf(400, "密码仅支持可打印 ASCII 字符,请更换密码")
		}
	}
	return nil
}

// dbQuoteIdent 反引号包裹标识符,内嵌反引号翻倍(调用前应已通过白名单校验,双保险)。
func dbQuoteIdent(v string) string {
	return "`" + strings.ReplaceAll(v, "`", "``") + "`"
}

// dbQuotePassword 密码 SQL 字面量(调用前必须先通过 dbValidateSQLPassword)。
func dbQuotePassword(pw string) string {
	return "'" + pw + "'"
}

// ---------- 每库专属账号(v0.8,MySQL/PG 共用构件)----------

// dbAccountNameMax MySQL 用户名长度上限(专属账号名 = 实际库名,超长在建库前拦截)。
const dbAccountNameMax = 32

// dbRandomPasswordLen / dbRandomPasswordChars 随机专属账号密码:16 位 [A-Za-z0-9]。
const (
	dbRandomPasswordLen   = 16
	dbRandomPasswordChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

// dbRandomPassword 随机密码生成入口(包级变量,测试注入固定源断言长度与字符集)。
var dbRandomPassword = dbGenRandomPassword

// dbGenRandomPassword crypto/rand 生成 16 位字母数字密码。
func dbGenRandomPassword() (string, error) {
	raw := make([]byte, dbRandomPasswordLen)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	out := make([]byte, dbRandomPasswordLen)
	for i, b := range raw {
		out[i] = dbRandomPasswordChars[int(b)%len(dbRandomPasswordChars)]
	}
	return string(out), nil
}

// dbResolveAccountPassword 建库密码解析:空 → 随机生成;非空 → 过 SQL 密码白名单。
func dbResolveAccountPassword(password string) (string, error) {
	if password == "" {
		pw, err := dbRandomPassword()
		if err != nil {
			return "", Errf(500, "生成随机密码失败: %v", err)
		}
		return pw, nil
	}
	if err := dbValidateSQLPassword(password); err != nil {
		return "", err
	}
	return password, nil
}

// DbCreateResult 建库结果:实际库名 + 同名专属账号凭据(密码面板记账,列表可再查)。
type DbCreateResult struct {
	Name     string `json:"name"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// dbLookupOwnedAccount 库账号改密前置:取归属行(普通用户仅限本人,与删库同口径,他人 404);
// 无归属行(admin 视角)或历史行空 Username → 404「该库没有面板创建的专属账号」。
func dbLookupOwnedAccount(gdb *gorm.DB, viewer *Viewer, id uint, name string) (*model.DbDatabase, error) {
	q := gdb.Where("server_id = ? AND name = ?", id, name)
	if viewer == nil || !viewer.IsAdmin {
		if viewer == nil {
			return nil, Errf(403, "需要管理员权限")
		}
		q = q.Where("user_id = ?", viewer.ID)
	}
	var row model.DbDatabase
	if err := q.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if viewer != nil && viewer.IsAdmin {
				return nil, Errf(404, "该库没有面板创建的专属账号")
			}
			return nil, Errf(404, "数据库不存在或无权访问")
		}
		return nil, Errf(500, "查询库归属失败: %v", err)
	}
	if row.Username == "" {
		return nil, Errf(404, "该库没有面板创建的专属账号")
	}
	return &row, nil
}

// dbNormalizeHost 空值归一为 "%",再做白名单校验。
func dbNormalizeHost(host string) (string, error) {
	if host == "" {
		host = "%"
	}
	if err := dbValidateHost(host); err != nil {
		return "", err
	}
	return host, nil
}

// ---------- --batch TSV 解析 ----------

// dbUnescapeTSVField 反转义 --batch 输出字段:\\ → \、\t → TAB、\n → 换行。
// NULL 字面量不含反斜杠,原样保留。
func dbUnescapeTSVField(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '\\':
				b.WriteByte('\\')
				i++
			case 't':
				b.WriteByte('\t')
				i++
			case 'n':
				b.WriteByte('\n')
				i++
			default:
				b.WriteByte(c)
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// dbParseBatchTSV 解析 --batch TSV 输出为二维数组(逐字段反转义)。
// 真实换行只出现在行间,字段内的换行是字面量 \n 两字符,先按行拆分是安全的。
func dbParseBatchTSV(stdout string) [][]string {
	stdout = strings.TrimSuffix(stdout, "\n")
	if stdout == "" {
		return nil
	}
	lines := strings.Split(stdout, "\n")
	rows := make([][]string, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		for i, f := range fields {
			fields[i] = dbUnescapeTSVField(f)
		}
		rows = append(rows, fields)
	}
	return rows
}

// dbFilterStderr 过滤 mysql 明文密码警告行,返回剩余的 stderr 内容。
func dbFilterStderr(stderr string) string {
	var kept []string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "mysql: [Warning] Using a password") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// ---------- 命令构造与执行 ----------

// dbListSchemasSQL 库列表查询(大小经 information_schema.TABLES 汇总)。
const dbListSchemasSQL = `SELECT s.SCHEMA_NAME, IFNULL(t.size_mb,0), s.DEFAULT_CHARACTER_SET_NAME
FROM information_schema.SCHEMATA s
LEFT JOIN (SELECT table_schema, ROUND(SUM(data_length+index_length)/1048576,1) AS size_mb FROM information_schema.TABLES GROUP BY table_schema) t
  ON t.table_schema = s.SCHEMA_NAME
ORDER BY s.SCHEMA_NAME`

// dbBuildCommand 按 kind 构造 mysql 调用(docker exec 或宿主机 mysql)。
func dbBuildCommand(srv *model.DbServer, extra []string, sql string) (string, []string, error) {
	args := append([]string{"-u" + srv.Username, "-p" + srv.Password, "--default-character-set=utf8mb4"}, extra...)
	args = append(args, "-e", sql)
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return "", nil, Errf(400, "该服务器未配置容器名")
		}
		return "docker", append([]string{"exec", "-i", srv.ContainerName, "mysql"}, args...), nil
	case "remote", "local":
		// local 完全复用 remote 路径,仅 host 固定 127.0.0.1(输入被忽略)
		host := srv.Host
		if srv.Kind == "local" {
			host = dbLocalHost
		}
		if host == "" {
			return "", nil, Errf(400, "该服务器未配置主机地址")
		}
		if _, err := dbMysqlLookPath("mysql"); err != nil {
			return "", nil, Errf(500, "面板服务器未安装 mysql 客户端,请先安装(如 apt-get install mysql-client / yum install mysql)或改用 Docker 方式接入")
		}
		port := srv.Port
		if port <= 0 {
			port = 3306
		}
		return "mysql", append([]string{"-h", host, "-P", strconv.Itoa(port)}, args...), nil
	default:
		return "", nil, Errf(400, "未知的服务器类型: %s", srv.Kind)
	}
}

// dbRunSQL 执行单条 SQL:内部查询 withHeader=false 带 -N;/query 接口 true 首行为列名。
// 失败时过滤 stderr 密码警告后拼入错误信息。
func (s *DatabaseService) dbRunSQL(ctx context.Context, srv *model.DbServer, sql string, withHeader bool) ([][]string, error) {
	extra := []string{"--batch"}
	if !withHeader {
		extra = append(extra, "-N")
	}
	name, args, err := dbBuildCommand(srv, extra, sql)
	if err != nil {
		return nil, err
	}
	stdout, stderr, runErr := s.run(ctx, nil, name, args...)
	if runErr != nil {
		if detail := dbFilterStderr(stderr); detail != "" {
			return nil, Errf(400, "MySQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return nil, Errf(400, "MySQL 执行超时(30s)")
		}
		return nil, Errf(400, "MySQL 执行失败: %v", runErr)
	}
	return dbParseBatchTSV(stdout), nil
}

// dbRunSQLDB 定库执行(v0.8 表级管理):extra 追加 ["-D", database] 限定默认库
// (extra 插在 -e 之前,合法);失败错误映射与 dbRunSQL 一致。
func (s *DatabaseService) dbRunSQLDB(ctx context.Context, srv *model.DbServer, database, sql string) ([][]string, error) {
	name, args, err := dbBuildCommand(srv, []string{"--batch", "-N", "-D", database}, sql)
	if err != nil {
		return nil, err
	}
	stdout, stderr, runErr := s.run(ctx, nil, name, args...)
	if runErr != nil {
		if detail := dbFilterStderr(stderr); detail != "" {
			return nil, Errf(400, "MySQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return nil, Errf(400, "MySQL 执行超时(30s)")
		}
		return nil, Errf(400, "MySQL 执行失败: %v", runErr)
	}
	return dbParseBatchTSV(stdout), nil
}

// ---------- 连接信息与改密(三类型共用) ----------

// dbProbeTimeout 连接信息探测命令(docker0/出口地址)超时。
const dbProbeTimeout = 3 * time.Second

// dbProbeRun 探测命令执行入口(生产用 exec.CommandContext;包级变量,测试注入假实现返回样本输出)。
var dbProbeRun = func(ctx context.Context, name string, args ...string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, dbProbeTimeout)
	defer cancel()
	var stdout bytes.Buffer
	cmd := exec.CommandContext(probeCtx, name, args...)
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return stdout.String(), nil
}

var (
	// dbDocker0InetRe 从 `ip -4 addr show docker0` 输出提取首个 inet IPv4 地址。
	dbDocker0InetRe = regexp.MustCompile(`inet\s+(\d{1,3}(?:\.\d{1,3}){3})`)
	// dbRouteSrcRe 从 `ip -4 route get 8.8.8.8` 输出提取 "src X.X.X.X" 出口地址。
	dbRouteSrcRe = regexp.MustCompile(`src\s+(\d{1,3}(?:\.\d{1,3}){3})`)
)

// dbDetectDockerHost 探测 docker0 网卡 IPv4 地址(容器内访问宿主机的入口)。
// 命令不存在/docker0 不存在/解析失败 → nil(探测失败不影响端点)。
func dbDetectDockerHost(ctx context.Context) *string {
	out, err := dbProbeRun(ctx, "ip", "-4", "addr", "show", "docker0")
	if err != nil {
		return nil
	}
	if m := dbDocker0InetRe.FindStringSubmatch(out); m != nil {
		host := m[1]
		return &host
	}
	return nil
}

// dbDetectExternalHost 探测本机出口 IPv4(`ip -4 route get 8.8.8.8` 的 src)。
// 命令不存在/无默认路由/解析失败 → nil。
func dbDetectExternalHost(ctx context.Context) *string {
	out, err := dbProbeRun(ctx, "ip", "-4", "route", "get", "8.8.8.8")
	if err != nil {
		return nil
	}
	if m := dbRouteSrcRe.FindStringSubmatch(out); m != nil {
		host := m[1]
		return &host
	}
	return nil
}

// DbConnInfo 连接信息(admin-only 端点,含明文密码;dockerHost/externalHost 为 nil 时输出 null)。
type DbConnInfo struct {
	Kind         string  `json:"kind"`
	Host         string  `json:"host"`
	Port         int     `json:"port"`
	Username     string  `json:"username"`
	Password     string  `json:"password"`
	DockerHost   *string `json:"dockerHost"`
	ExternalHost *string `json:"externalHost"`
}

// dbAssembleConnInfo 按 db_servers 行装配连接信息:字段直取行内值(local 的 host 恒 127.0.0.1);
// 仅 kind=local 时探测 docker0 与出口地址,其余类型两项为 nil。
func dbAssembleConnInfo(ctx context.Context, srv *model.DbServer) *DbConnInfo {
	info := &DbConnInfo{
		Kind:     srv.Kind,
		Host:     srv.Host,
		Port:     srv.Port,
		Username: srv.Username,
		Password: srv.Password,
	}
	if srv.Kind == "local" {
		info.Host = dbLocalHost
		info.DockerHost = dbDetectDockerHost(ctx)
		info.ExternalHost = dbDetectExternalHost(ctx)
	}
	return info
}

// dbUpdatePasswordRecords 改密成功后的双写:db_servers.Password 与 sys_apps.Password
// (app_id 命中且 status=installed 的安装记录;无记录时 RowsAffected=0,静默跳过)。
func dbUpdatePasswordRecords(gdb *gorm.DB, srv *model.DbServer, appIDs []string, password string) error {
	if err := gdb.Model(&model.DbServer{}).Where("id = ?", srv.ID).Update("password", password).Error; err != nil {
		return Errf(500, "更新面板密码记录失败: %v", err)
	}
	if err := gdb.Model(&model.SysApp{}).
		Where("app_id IN ? AND status = ?", appIDs, model.SysAppStatusInstalled).
		Update("password", password).Error; err != nil {
		return Errf(500, "更新安装记录密码失败: %v", err)
	}
	return nil
}

// ConnInfo 返回连接信息(连接信息抽屉;含明文密码,端点 admin-only)。
func (s *DatabaseService) ConnInfo(ctx context.Context, id uint) (*DbConnInfo, error) {
	srv, err := s.dbGetServer(id)
	if err != nil {
		return nil, err
	}
	return dbAssembleConnInfo(ctx, srv), nil
}

// ChangePassword 修改服务器管理账号密码:先改 'u'@'localhost' 变体,
// 再改 'u'@'%' 变体(失败仅忽略,兼容仅 localhost 账号的安装);
// 成功后双写 db_servers.Password 与 sys_apps.Password(mysql/mariadb installed 记录)。
// 已执行的部分不回滚(localhost 变体成功而 '%' 失败时密码已生效)。
func (s *DatabaseService) ChangePassword(ctx context.Context, id uint, password string) error {
	if err := dbValidateSQLPassword(password); err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sqlLocal := fmt.Sprintf("ALTER USER %s@%s IDENTIFIED BY %s",
		dbQuoteIdent(srv.Username), dbQuoteIdent("localhost"), dbQuotePassword(password))
	if _, err := s.dbRunSQL(ctx, srv, sqlLocal, false); err != nil {
		return err
	}
	sqlAny := fmt.Sprintf("ALTER USER %s@%s IDENTIFIED BY %s",
		dbQuoteIdent(srv.Username), dbQuoteIdent("%"), dbQuotePassword(password))
	_, _ = s.dbRunSQL(ctx, srv, sqlAny, false) // '%' 账号不存在时忽略失败
	return dbUpdatePasswordRecords(s.DB, srv, []string{"mysql", "mariadb"}, password)
}

// ---------- 载荷类型 ----------

// DbDatabaseInfo 库列表条目(v0.8:附每库专属账号凭据;历史库/无归属行 → 空串)。
type DbDatabaseInfo struct {
	Name     string  `json:"name"`
	SizeMB   float64 `json:"sizeMB"`
	Charset  string  `json:"charset"`
	Username string  `json:"username"`
	Password string  `json:"password"`
}

// DbUserInfo MySQL 账号。
type DbUserInfo struct {
	Username string `json:"username"`
	Host     string `json:"host"`
}

// DbGrantInfo 一条授权(database 由 `db`.* 提取,*.* → "*")。
type DbGrantInfo struct {
	Raw      string `json:"raw"`
	Database string `json:"database"`
}

// DbQueryResult SQL 控制台单条语句结果。
type DbQueryResult struct {
	Columns   []string   `json:"columns"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated"`
}

// dbSystemSchemas 不在库列表中展示的系统库。
var dbSystemSchemas = map[string]bool{
	"information_schema": true,
	"performance_schema": true,
	"mysql":              true,
	"sys":                true,
}

// dbPrivilegeSQL privilege 三档 → SQL 权限串。
var dbPrivilegeSQL = map[string]string{
	"all":   "ALL PRIVILEGES",
	"read":  "SELECT",
	"write": "SELECT,INSERT,UPDATE,DELETE",
}

// ---------- 服务 ----------

// DatabaseService MySQL 管理:服务器 CRUD + 库/用户/授权管理 + SQL 控制台 + 表级管理(v0.8)。
type DatabaseService struct {
	DB       *gorm.DB
	run      dbExecFn
	runStdin dbStdinExecFn // stdin 执行器(表级导入;database_tables.go)
}

// NewDatabaseService 构造服务(生产环境注入真实命令执行)。
func NewDatabaseService(db *gorm.DB) *DatabaseService {
	return &DatabaseService{DB: db, run: dbRealExec, runStdin: dbRealStdinExec}
}

// dbGetServer 按 id 取服务器记录。
func (s *DatabaseService) dbGetServer(id uint) (*model.DbServer, error) {
	var srv model.DbServer
	// v0.8:db_servers 三类型共用,MySQL 端点只认 mysql 行(存量空 type 视为 mysql;PG/Redis 行 → 404)
	if err := s.DB.Where("type = ? OR type = ?", "mysql", "").First(&srv, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Errf(404, "数据库服务器不存在")
		}
		return nil, Errf(500, "查询数据库服务器失败: %v", err)
	}
	return &srv, nil
}

// dbValidateServer 校验服务器输入(requirePassword:创建时必须带密码,更新时空=保留旧值)。
func dbValidateServer(srv *model.DbServer, requirePassword bool) error {
	srv.Name = strings.TrimSpace(srv.Name)
	srv.Kind = strings.TrimSpace(srv.Kind)
	srv.Host = strings.TrimSpace(srv.Host)
	srv.ContainerName = strings.TrimSpace(srv.ContainerName)
	srv.Username = strings.TrimSpace(srv.Username)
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
		if srv.Port <= 0 {
			srv.Port = 3306
		}
	case "local":
		// v0.9 本机接入:host 忽略输入、固定 127.0.0.1;containerName 忽略置空;端口缺省 3306
		srv.Host = dbLocalHost
		srv.ContainerName = ""
		if srv.Port <= 0 {
			srv.Port = dbLocalMySQLPort
		}
	default:
		return Errf(400, "kind 必须为 docker、remote 或 local")
	}
	if srv.Username == "" {
		return Errf(400, "用户名不能为空")
	}
	if requirePassword && srv.Password == "" {
		return Errf(400, "密码不能为空")
	}
	return nil
}

// dbNameTaken 同名服务器是否已存在(excludeID 用于更新时排除自身)。
func (s *DatabaseService) dbNameTaken(name string, excludeID uint) (bool, error) {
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

// ListServers 服务器列表(密码 json:"-" 不回传)。
// v0.8:db_servers 表被 MySQL/PostgreSQL/Redis 共用,本端点只返回 MySQL 接入(存量空 type 视为 mysql)。
// v0.9:列表前触发本机库同步(软件商店安装状态变化即时反映);kind=local 排最前。
func (s *DatabaseService) ListServers() ([]model.DbServer, error) {
	syncLocalServers(s.DB)
	var servers []model.DbServer
	if err := s.DB.Where("type = ? OR type = ?", "mysql", "").
		Order("CASE WHEN kind = 'local' THEN 0 ELSE 1 END").Order("id").
		Find(&servers).Error; err != nil {
		return nil, Errf(500, "查询数据库服务器列表失败: %v", err)
	}
	return servers, nil
}

// CreateServer 新增服务器(重名 400)。
func (s *DatabaseService) CreateServer(input *model.DbServer) (*model.DbServer, error) {
	if err := dbValidateServer(input, true); err != nil {
		return nil, err
	}
	if taken, err := s.dbNameTaken(input.Name, 0); err != nil {
		return nil, err
	} else if taken {
		return nil, Errf(400, "同名服务器已存在: %s", input.Name)
	}
	if err := s.DB.Create(input).Error; err != nil {
		return nil, Errf(500, "创建数据库服务器失败: %v", err)
	}
	return input, nil
}

// UpdateServer 更新服务器;password 为空字符串 = 保留旧密码。
func (s *DatabaseService) UpdateServer(id uint, input *model.DbServer) (*model.DbServer, error) {
	srv, err := s.dbGetServer(id)
	if err != nil {
		return nil, err
	}
	if err := dbValidateServer(input, false); err != nil {
		return nil, err
	}
	if taken, err := s.dbNameTaken(input.Name, id); err != nil {
		return nil, err
	} else if taken {
		return nil, Errf(400, "同名服务器已存在: %s", input.Name)
	}
	srv.Name = input.Name
	srv.Kind = input.Kind
	srv.Host = input.Host
	srv.Port = input.Port
	srv.ContainerName = input.ContainerName
	srv.Username = input.Username
	srv.Remark = input.Remark
	if input.Password != "" {
		srv.Password = input.Password
	}
	if err := s.DB.Save(srv).Error; err != nil {
		return nil, Errf(500, "保存数据库服务器失败: %v", err)
	}
	return srv, nil
}

// DeleteServer 仅删除面板记录,不动真实服务器。
func (s *DatabaseService) DeleteServer(id uint) error {
	res := s.DB.Delete(&model.DbServer{}, id)
	if res.Error != nil {
		return Errf(500, "删除数据库服务器失败: %v", res.Error)
	}
	if res.RowsAffected == 0 {
		return Errf(404, "数据库服务器不存在")
	}
	return nil
}

// TestConnection 跑 SELECT VERSION() 验证连通性,返回版本号。
func (s *DatabaseService) TestConnection(ctx context.Context, id uint) (string, error) {
	srv, err := s.dbGetServer(id)
	if err != nil {
		return "", err
	}
	rows, err := s.dbRunSQL(ctx, srv, "SELECT VERSION()", false)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 || len(rows[0]) == 0 || rows[0][0] == "" {
		return "", Errf(400, "未能获取 MySQL 版本")
	}
	return rows[0][0], nil
}

// ListDatabases 库列表(滤 information_schema/performance_schema/mysql/sys)。
func (s *DatabaseService) ListDatabases(ctx context.Context, id uint) ([]DbDatabaseInfo, error) {
	srv, err := s.dbGetServer(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.dbRunSQL(ctx, srv, dbListSchemasSQL, false)
	if err != nil {
		return nil, err
	}
	list := make([]DbDatabaseInfo, 0, len(rows))
	for _, r := range rows {
		if len(r) < 3 || dbSystemSchemas[r[0]] {
			continue
		}
		size, _ := strconv.ParseFloat(strings.TrimSpace(r[1]), 64)
		list = append(list, DbDatabaseInfo{Name: r[0], SizeMB: size, Charset: r[2]})
	}
	return list, nil
}

// CreateDatabase CREATE DATABASE `x` CHARACTER SET c(charset 缺省 utf8mb4)。
func (s *DatabaseService) CreateDatabase(ctx context.Context, id uint, name, charset string) error {
	if err := dbValidateDBName(name); err != nil {
		return err
	}
	if charset == "" {
		charset = dbDefaultCharset
	}
	if err := dbValidateCharset(charset); err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("CREATE DATABASE %s CHARACTER SET %s", dbQuoteIdent(name), charset)
	_, err = s.dbRunSQL(ctx, srv, sql, false)
	return err
}

// DropDatabase DROP DATABASE `x`。
func (s *DatabaseService) DropDatabase(ctx context.Context, id uint, name string) error {
	if err := dbValidateDBName(name); err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	_, err = s.dbRunSQL(ctx, srv, "DROP DATABASE "+dbQuoteIdent(name), false)
	return err
}

// dbCreateAccount 建库专属账号:CREATE USER `<库>`@`localhost` → GRANT ALL → FLUSH。
// 账号已存在等失败 → 400(含服务端 stderr)。
func (s *DatabaseService) dbCreateAccount(ctx context.Context, id uint, database, password string) error {
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	createSQL := fmt.Sprintf("CREATE USER %s@%s IDENTIFIED BY %s",
		dbQuoteIdent(database), dbQuoteIdent("localhost"), dbQuotePassword(password))
	if _, err := s.dbRunSQL(ctx, srv, createSQL, false); err != nil {
		return err
	}
	grantSQL := fmt.Sprintf("GRANT ALL PRIVILEGES ON %s.* TO %s@%s",
		dbQuoteIdent(database), dbQuoteIdent(database), dbQuoteIdent("localhost"))
	if _, err := s.dbRunSQL(ctx, srv, grantSQL, false); err != nil {
		return err
	}
	return s.dbFlushPrivileges(ctx, srv)
}

// dbDropAccount 删除库专属账号(DROP USER 隐含收回其全部授权)。
func (s *DatabaseService) dbDropAccount(ctx context.Context, id uint, username string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("DROP USER %s@%s", dbQuoteIdent(username), dbQuoteIdent("localhost"))
	_, err = s.dbRunSQL(ctx, srv, sql, false)
	return err
}

// dbRollbackCreated 建库流程中途失败的回滚:删除刚建的库与专属账号
// (账号未建出时 DROP USER 失败可忽略,不覆盖原始错误)。
func (s *DatabaseService) dbRollbackCreated(ctx context.Context, id uint, name string) error {
	if err := s.DropDatabase(ctx, id, name); err != nil {
		return err
	}
	_ = s.dbDropAccount(ctx, id, name)
	return nil
}

// ChangeDatabasePassword 修改库专属账号密码(归属人/admin,与删库同口径):
// ALTER USER + FLUSH,成功后更新归属行 Password。
// 无归属行/历史行空 Username/他人库 → 404。
func (s *DatabaseService) ChangeDatabasePassword(ctx context.Context, viewer *Viewer, id uint, name, password string) error {
	if err := dbValidateDBName(name); err != nil {
		return err
	}
	if err := dbValidateSQLPassword(password); err != nil {
		return err
	}
	row, err := dbLookupOwnedAccount(s.DB, viewer, id, name)
	if err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("ALTER USER %s@%s IDENTIFIED BY %s",
		dbQuoteIdent(row.Username), dbQuoteIdent("localhost"), dbQuotePassword(password))
	if _, err := s.dbRunSQL(ctx, srv, sql, false); err != nil {
		return err
	}
	if err := s.dbFlushPrivileges(ctx, srv); err != nil {
		return err
	}
	if err := s.DB.Model(&model.DbDatabase{}).Where("id = ?", row.ID).Update("password", password).Error; err != nil {
		return Errf(500, "更新面板密码记录失败: %v", err)
	}
	return nil
}

// ListUsers SELECT User,Host FROM mysql.user。
func (s *DatabaseService) ListUsers(ctx context.Context, id uint) ([]DbUserInfo, error) {
	srv, err := s.dbGetServer(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.dbRunSQL(ctx, srv, "SELECT User, Host FROM mysql.user ORDER BY User, Host", false)
	if err != nil {
		return nil, err
	}
	users := make([]DbUserInfo, 0, len(rows))
	for _, r := range rows {
		if len(r) < 2 {
			continue
		}
		users = append(users, DbUserInfo{Username: r[0], Host: r[1]})
	}
	return users, nil
}

// CreateUser CREATE USER `u`@`h` IDENTIFIED BY 'p'(密码先过白名单校验)。
func (s *DatabaseService) CreateUser(ctx context.Context, id uint, username, host, password string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	host, err := dbNormalizeHost(host)
	if err != nil {
		return err
	}
	if err := dbValidateSQLPassword(password); err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("CREATE USER %s@%s IDENTIFIED BY %s", dbQuoteIdent(username), dbQuoteIdent(host), dbQuotePassword(password))
	_, err = s.dbRunSQL(ctx, srv, sql, false)
	return err
}

// UpdateUserPassword ALTER USER `u`@`h` IDENTIFIED BY 'p'。
func (s *DatabaseService) UpdateUserPassword(ctx context.Context, id uint, username, host, password string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	host, err := dbNormalizeHost(host)
	if err != nil {
		return err
	}
	if err := dbValidateSQLPassword(password); err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("ALTER USER %s@%s IDENTIFIED BY %s", dbQuoteIdent(username), dbQuoteIdent(host), dbQuotePassword(password))
	_, err = s.dbRunSQL(ctx, srv, sql, false)
	return err
}

// DropUser DROP USER `u`@`h`。
func (s *DatabaseService) DropUser(ctx context.Context, id uint, username, host string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	host, err := dbNormalizeHost(host)
	if err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("DROP USER %s@%s", dbQuoteIdent(username), dbQuoteIdent(host))
	_, err = s.dbRunSQL(ctx, srv, sql, false)
	return err
}

// ListGrants SHOW GRANTS FOR `u`@`h`,解析出每条的授权库。
func (s *DatabaseService) ListGrants(ctx context.Context, id uint, username, host string) ([]DbGrantInfo, error) {
	if err := dbValidateUsername(username); err != nil {
		return nil, err
	}
	host, err := dbNormalizeHost(host)
	if err != nil {
		return nil, err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return nil, err
	}
	sql := fmt.Sprintf("SHOW GRANTS FOR %s@%s", dbQuoteIdent(username), dbQuoteIdent(host))
	rows, err := s.dbRunSQL(ctx, srv, sql, false)
	if err != nil {
		return nil, err
	}
	grants := make([]DbGrantInfo, 0, len(rows))
	for _, r := range rows {
		if len(r) == 0 {
			continue
		}
		grants = append(grants, DbGrantInfo{Raw: r[0], Database: dbExtractGrantDatabase(r[0])})
	}
	return grants, nil
}

// dbExtractGrantDatabase 从授权语句提取目标库:`db`.* → db,*.* → *,无法解析 → ""。
func dbExtractGrantDatabase(raw string) string {
	m := dbGrantOnRe.FindStringSubmatch(raw)
	if m == nil {
		return ""
	}
	if m[1] == "" {
		return "*"
	}
	return m[1]
}

// dbGrantTarget 授权目标:合法库名 → `x`.*;"*" → *.*。
func dbGrantTarget(database string) (string, error) {
	if database == "*" {
		return "*.*", nil
	}
	if err := dbValidateDBName(database); err != nil {
		return "", err
	}
	return dbQuoteIdent(database) + ".*", nil
}

// dbFlushPrivileges 刷新权限表。
func (s *DatabaseService) dbFlushPrivileges(ctx context.Context, srv *model.DbServer) error {
	_, err := s.dbRunSQL(ctx, srv, "FLUSH PRIVILEGES", false)
	return err
}

// GrantPrivileges privilege(all/read/write)→ GRANT ... ON `db`.* TO u@h + FLUSH。
func (s *DatabaseService) GrantPrivileges(ctx context.Context, id uint, username, host, database, privilege string) error {
	priv, ok := dbPrivilegeSQL[privilege]
	if !ok {
		return Errf(400, "privilege 只支持 all/read/write")
	}
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	host, err := dbNormalizeHost(host)
	if err != nil {
		return err
	}
	target, err := dbGrantTarget(database)
	if err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("GRANT %s ON %s TO %s@%s", priv, target, dbQuoteIdent(username), dbQuoteIdent(host))
	if _, err := s.dbRunSQL(ctx, srv, sql, false); err != nil {
		return err
	}
	return s.dbFlushPrivileges(ctx, srv)
}

// RevokeGrants REVOKE ALL PRIVILEGES ON `db`.* FROM u@h + FLUSH。
func (s *DatabaseService) RevokeGrants(ctx context.Context, id uint, username, host, database string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	host, err := dbNormalizeHost(host)
	if err != nil {
		return err
	}
	target, err := dbGrantTarget(database)
	if err != nil {
		return err
	}
	srv, err := s.dbGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("REVOKE ALL PRIVILEGES ON %s FROM %s@%s", target, dbQuoteIdent(username), dbQuoteIdent(host))
	if _, err := s.dbRunSQL(ctx, srv, sql, false); err != nil {
		return err
	}
	return s.dbFlushPrivileges(ctx, srv)
}

// RunQuery SQL 控制台:仅单条语句(去尾 ; 后仍含 ; → 400 多语句);
// 结果首行为 columns,数据行截断至 500 并标记 truncated。
func (s *DatabaseService) RunQuery(ctx context.Context, id uint, sqlText string) (*DbQueryResult, error) {
	srv, err := s.dbGetServer(id)
	if err != nil {
		return nil, err
	}
	q := strings.TrimSpace(sqlText)
	q = strings.TrimSuffix(q, ";")
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, Errf(400, "SQL 不能为空")
	}
	if strings.Contains(q, ";") {
		return nil, Errf(400, "仅支持单条语句(检测到多个分号)")
	}
	rows, err := s.dbRunSQL(ctx, srv, q, true)
	if err != nil {
		return nil, err
	}
	res := &DbQueryResult{Columns: []string{}, Rows: [][]string{}}
	if len(rows) > 0 {
		res.Columns = rows[0]
		if len(rows) > 1 {
			body := rows[1:]
			if len(body) > dbQueryMaxRows {
				body = body[:dbQueryMaxRows]
				res.Truncated = true
			}
			res.Rows = body
		}
	}
	return res, nil
}
