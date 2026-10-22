// PostgreSQL 管理(v0.8):接入记录复用 db_servers 表(Type=postgres),
// 经 psql 客户端(docker exec 或宿主机)执行,契约见 docs/api/database-pg.md。
// 包级符号一律 pg/Pg 前缀;白名单/密码校验/超时/行数上限等复用 database.go 的存量定义。
package service

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// ---------- 探测与校验 ----------

// pgPsqlLookPath 探测宿主机 psql 客户端(包级变量,测试可注入,模式同 dbMysqlLookPath)。
var pgPsqlLookPath = exec.LookPath

// pgVersionRe 从 SELECT version() 结果提取 "PostgreSQL x.y" 版本号。
var pgVersionRe = regexp.MustCompile(`PostgreSQL\s+(\d+(?:\.\d+)?)`)

// pgValidateDBName 校验库名:白名单 ^[A-Za-z0-9_]+$,长度 1-64。
func pgValidateDBName(name string) error {
	if !dbIdentRe.MatchString(name) {
		return Errf(400, "库名只允许字母、数字、下划线:%q", name)
	}
	if len(name) > 64 {
		return Errf(400, "库名长度须在 1-64 字符之间:%q", name)
	}
	return nil
}

// pgAccountNameMax PostgreSQL 角色名长度上限(NAMEDATALEN-1;专属角色名 = 实际库名,
// 建库流程中实际库名超 63 → 400 拦截,原始 CreateDatabase 端点仍放行 64)。
const pgAccountNameMax = 63

// pgValidateServer 校验服务器输入(requirePassword:创建时必须带密码,更新时空=保留旧值)。
// 与 dbValidateServer 的差异:remote 端口缺省 5432(PostgreSQL 默认端口)。
func pgValidateServer(srv *model.DbServer, requirePassword bool) error {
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
			srv.Port = 5432
		}
	case "local":
		// v0.9 本机接入:host 忽略输入、固定 127.0.0.1;containerName 忽略置空;端口缺省 5432
		srv.Host = dbLocalHost
		srv.ContainerName = ""
		if srv.Port <= 0 {
			srv.Port = dbLocalPgPort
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

// pgQuoteIdent 双引号包裹标识符,内嵌 " 翻倍(调用前应已通过白名单校验,双保险)。
func pgQuoteIdent(v string) string {
	return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
}

// ---------- CSV 解析与 stderr 过滤 ----------

// pgParseCSV 解析 psql --csv 输出为二维数组(首行为列名;字段内逗号/引号由 encoding/csv 处理)。
func pgParseCSV(stdout string) [][]string {
	stdout = strings.TrimSuffix(stdout, "\n")
	if stdout == "" {
		return nil
	}
	r := csv.NewReader(strings.NewReader(stdout))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		return nil
	}
	return records
}

// pgFilterStderr 过滤空行,保留 psql 真实错误内容(密码经 env 注入,无密码警告行)。
func pgFilterStderr(stderr string) string {
	var kept []string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// ---------- 命令构造与执行 ----------

// pgBuildCommand 按 kind 构造 psql 调用(docker exec 或宿主机 psql)。
// 密码不进 argv:统一经返回的 env 注入 PGPASSWORD;
// docker 侧利用 `docker exec -e PGPASSWORD`(不带值)从客户端环境继承该变量。
func pgBuildCommand(srv *model.DbServer, sql string) (string, []string, []string, error) {
	env := []string{"PGPASSWORD=" + srv.Password}
	psqlArgs := []string{"-U", srv.Username, "-d", "postgres", "--csv", "-v", "ON_ERROR_STOP=1", "-c", sql}
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return "", nil, nil, Errf(400, "该服务器未配置容器名")
		}
		return "docker", append([]string{"exec", "-i", "-e", "PGPASSWORD", srv.ContainerName, "psql"}, psqlArgs...), env, nil
	case "remote", "local":
		// local 完全复用 remote 路径,仅 host 固定 127.0.0.1(输入被忽略)
		host := srv.Host
		if srv.Kind == "local" {
			host = dbLocalHost
		}
		if host == "" {
			return "", nil, nil, Errf(400, "该服务器未配置主机地址")
		}
		if _, err := pgPsqlLookPath("psql"); err != nil {
			return "", nil, nil, Errf(500, "面板服务器未安装 psql 客户端,请先安装(如 apt-get install postgresql-client / dnf install postgresql)或改用 Docker 方式接入")
		}
		port := srv.Port
		if port <= 0 {
			port = 5432
		}
		return "psql", append([]string{"-h", host, "-p", strconv.Itoa(port)}, psqlArgs...), env, nil
	default:
		return "", nil, nil, Errf(400, "未知的服务器类型: %s", srv.Kind)
	}
}

// pgRunSQL 执行单条 SQL:withHeader=true 时保留首行列名(/query),内部查询 false 时丢弃。
// 失败时取 stderr 关键行拼入错误信息;ctx 超时给固定提示。
func (s *PgService) pgRunSQL(ctx context.Context, srv *model.DbServer, sql string, withHeader bool) ([][]string, error) {
	name, args, env, err := pgBuildCommand(srv, sql)
	if err != nil {
		return nil, err
	}
	stdout, stderr, runErr := s.run(ctx, env, name, args...)
	if runErr != nil {
		if detail := pgFilterStderr(stderr); detail != "" {
			return nil, Errf(400, "PostgreSQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return nil, Errf(400, "PostgreSQL 执行超时(30s)")
		}
		return nil, Errf(400, "PostgreSQL 执行失败: %v", runErr)
	}
	rows := pgParseCSV(stdout)
	if !withHeader && len(rows) > 0 {
		rows = rows[1:]
	}
	return rows, nil
}

// ---------- 载荷类型 ----------

// PgService PostgreSQL 管理:服务器 CRUD + 库/角色/授权管理 + psql 控制台 + 表级管理(v0.8)。
type PgService struct {
	DB       *gorm.DB
	run      dbExecFn
	runStdin dbStdinExecFn // stdin 执行器(表级导入;database_tables.go)
}

// NewPgService 构造服务(生产环境注入真实命令执行)。
func NewPgService(db *gorm.DB) *PgService {
	return &PgService{DB: db, run: dbRealExec, runStdin: dbRealStdinExec}
}

// PgDatabaseInfo PostgreSQL 库列表条目(v0.8:附每库专属账号凭据;历史库/无归属行 → 空串)。
type PgDatabaseInfo struct {
	Name     string  `json:"name"`
	SizeMB   float64 `json:"sizeMB"`
	Encoding string  `json:"encoding"`
	Username string  `json:"username"`
	Password string  `json:"password"`
}

// PgRoleInfo PostgreSQL 角色。
type PgRoleInfo struct {
	Username  string `json:"username"`
	Superuser bool   `json:"superuser"`
	CanLogin  bool   `json:"canLogin"`
}

// ---------- 服务器 CRUD ----------

// pgGetServer 按 id 取 type=postgres 的服务器记录(其他类型视为不存在)。
func (s *PgService) pgGetServer(id uint) (*model.DbServer, error) {
	var srv model.DbServer
	if err := s.DB.Where("type = ?", "postgres").First(&srv, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Errf(404, "数据库服务器不存在")
		}
		return nil, Errf(500, "查询数据库服务器失败: %v", err)
	}
	return &srv, nil
}

// GetServer 按 id 查询服务器,不存在返回 404(api 层审计挂钩用)。
func (s *PgService) GetServer(id uint) (*model.DbServer, error) {
	return s.pgGetServer(id)
}

// ListServers 服务器列表:仅返回 type=postgres 的接入(密码 json:"-" 不回传)。
// v0.9:列表前触发本机库同步(软件商店安装状态变化即时反映);kind=local 排最前。
func (s *PgService) ListServers() ([]model.DbServer, error) {
	syncLocalServers(s.DB)
	var servers []model.DbServer
	if err := s.DB.Where("type = ?", "postgres").
		Order("CASE WHEN kind = 'local' THEN 0 ELSE 1 END").Order("id").
		Find(&servers).Error; err != nil {
		return nil, Errf(500, "查询数据库服务器列表失败: %v", err)
	}
	return servers, nil
}

// pgNameTaken 同名服务器是否已存在(db_servers.name 全局唯一,跨类型检查;excludeID 用于更新时排除自身)。
func (s *PgService) pgNameTaken(name string, excludeID uint) (bool, error) {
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

// CreateServer 新增服务器(Type 固定落 postgres;重名 400)。
func (s *PgService) CreateServer(input *model.DbServer) (*model.DbServer, error) {
	if err := pgValidateServer(input, true); err != nil {
		return nil, err
	}
	if taken, err := s.pgNameTaken(input.Name, 0); err != nil {
		return nil, err
	} else if taken {
		return nil, Errf(400, "同名服务器已存在: %s", input.Name)
	}
	input.Type = "postgres"
	if err := s.DB.Create(input).Error; err != nil {
		return nil, Errf(500, "创建数据库服务器失败: %v", err)
	}
	return input, nil
}

// UpdateServer 更新服务器;password 为空字符串 = 保留旧密码。
func (s *PgService) UpdateServer(id uint, input *model.DbServer) (*model.DbServer, error) {
	srv, err := s.pgGetServer(id)
	if err != nil {
		return nil, err
	}
	if err := pgValidateServer(input, false); err != nil {
		return nil, err
	}
	if taken, err := s.pgNameTaken(input.Name, id); err != nil {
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

// DeleteServer 删除面板记录并清理该服务器的 db_databases 归属记录(不动真实服务器)。
func (s *PgService) DeleteServer(id uint) error {
	res := s.DB.Delete(&model.DbServer{}, id)
	if res.Error != nil {
		return Errf(500, "删除数据库服务器失败: %v", res.Error)
	}
	if res.RowsAffected == 0 {
		return Errf(404, "数据库服务器不存在")
	}
	if err := s.DB.Where("server_id = ?", id).Delete(&model.DbDatabase{}).Error; err != nil {
		return Errf(500, "清理库归属记录失败: %v", err)
	}
	return nil
}

// PgTestResult 连接测试结果(Message 文案向后兼容;Version 为结构化版本号,正则未命中时
// 回退为 trim 后的 version() 原始串)。
type PgTestResult struct {
	Message string `json:"message"`
	Version string `json:"version"`
}

// TestConnection 跑 SELECT version() 验证连通性:Message 为 "连接成功: PostgreSQL x.y",
// Version 为 pgVersionRe 提取的 "x.y"(未命中时为 trim 后的 version() 原始串)。
func (s *PgService) TestConnection(ctx context.Context, id uint) (*PgTestResult, error) {
	srv, err := s.pgGetServer(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.pgRunSQL(ctx, srv, "SELECT version();", false)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || len(rows[0]) == 0 || strings.TrimSpace(rows[0][0]) == "" {
		return nil, Errf(400, "未能获取 PostgreSQL 版本")
	}
	v := strings.TrimSpace(rows[0][0])
	if m := pgVersionRe.FindStringSubmatch(v); m != nil {
		return &PgTestResult{Message: "连接成功: PostgreSQL " + m[1], Version: m[1]}, nil
	}
	return &PgTestResult{Message: "连接成功: " + v, Version: v}, nil
}

// ---------- 库管理 ----------

// pgListDatabasesSQL 库列表查询(排除模板库;大小经 pg_database_size 汇总)。
const pgListDatabasesSQL = `SELECT datname, ROUND(pg_database_size(datname)/1048576.0, 1), pg_encoding_to_char(encoding)
FROM pg_database
WHERE NOT datistemplate
ORDER BY datname`

// ListDatabases 库列表(WHERE NOT datistemplate 排除 template0/template1)。
func (s *PgService) ListDatabases(ctx context.Context, id uint) ([]PgDatabaseInfo, error) {
	srv, err := s.pgGetServer(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.pgRunSQL(ctx, srv, pgListDatabasesSQL, false)
	if err != nil {
		return nil, err
	}
	list := make([]PgDatabaseInfo, 0, len(rows))
	for _, r := range rows {
		if len(r) < 3 {
			continue
		}
		size, _ := strconv.ParseFloat(strings.TrimSpace(r[1]), 64)
		list = append(list, PgDatabaseInfo{Name: r[0], SizeMB: size, Encoding: r[2]})
	}
	return list, nil
}

// CreateDatabase CREATE DATABASE "x"。
func (s *PgService) CreateDatabase(ctx context.Context, id uint, name string) error {
	if err := pgValidateDBName(name); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	_, err = s.pgRunSQL(ctx, srv, "CREATE DATABASE "+pgQuoteIdent(name), false)
	return err
}

// DropDatabase DROP DATABASE "x"。
func (s *PgService) DropDatabase(ctx context.Context, id uint, name string) error {
	if err := pgValidateDBName(name); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	_, err = s.pgRunSQL(ctx, srv, "DROP DATABASE "+pgQuoteIdent(name), false)
	return err
}

// pgCreateAccount 建库专属角色:CREATE ROLE "<库>" LOGIN → GRANT write 档库级授权
// (CONNECT, CREATE, TEMPORARY)。角色已存在等失败 → 400(含服务端 stderr)。
func (s *PgService) pgCreateAccount(ctx context.Context, id uint, database, password string) error {
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	createSQL := fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD %s", pgQuoteIdent(database), dbQuotePassword(password))
	if _, err := s.pgRunSQL(ctx, srv, createSQL, false); err != nil {
		return err
	}
	grantSQL := fmt.Sprintf("GRANT %s ON DATABASE %s TO %s",
		pgPrivilegeSQL["write"], pgQuoteIdent(database), pgQuoteIdent(database))
	_, err = s.pgRunSQL(ctx, srv, grantSQL, false)
	return err
}

// pgDropAccount 删除库专属角色:先尽力 REVOKE 库级授权(库已删除时该语句必然报错,
// 收权已由 DROP DATABASE 隐含完成,忽略),再 DROP ROLE(失败原样 400)。
func (s *PgService) pgDropAccount(ctx context.Context, id uint, database, username string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	revokeSQL := fmt.Sprintf("REVOKE ALL PRIVILEGES ON DATABASE %s FROM %s",
		pgQuoteIdent(database), pgQuoteIdent(username))
	_, _ = s.pgRunSQL(ctx, srv, revokeSQL, false)
	_, err = s.pgRunSQL(ctx, srv, "DROP ROLE "+pgQuoteIdent(username), false)
	return err
}

// pgRollbackCreated 建库流程中途失败的回滚:删除刚建的库与专属角色
// (角色未建出时 DROP ROLE 失败可忽略,不覆盖原始错误)。
func (s *PgService) pgRollbackCreated(ctx context.Context, id uint, name string) error {
	if err := s.DropDatabase(ctx, id, name); err != nil {
		return err
	}
	_ = s.pgDropAccount(ctx, id, name, name)
	return nil
}

// ListDatabasesFor 库列表:admin 返回服务器全量;普通用户仅返回 db_databases 中归属自己的库
// (信息仍取自 pg_database,保留大小/编码;归属行对应库已在外部被删时静默跳过)。
// v0.8:条目附每库专属账号凭据(历史行/无归属行 → 空串),归属过滤口径不变。
func (s *PgService) ListDatabasesFor(ctx context.Context, viewer *Viewer, id uint) ([]PgDatabaseInfo, error) {
	all, err := s.ListDatabases(ctx, id)
	if err != nil {
		return nil, err
	}
	isAdmin := viewer == nil || viewer.IsAdmin
	var rows []model.DbDatabase
	q := s.DB.Where("server_id = ?", id)
	if !isAdmin {
		q = q.Where("user_id = ?", viewer.ID)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, Errf(500, "查询库归属失败: %v", err)
	}
	creds := make(map[string]model.DbDatabase, len(rows))
	for i := range rows {
		creds[rows[i].Name] = rows[i]
	}
	list := make([]PgDatabaseInfo, 0, len(all))
	for _, d := range all {
		row, owned := creds[d.Name]
		if !isAdmin && !owned {
			continue // 普通用户:归属行未命中的库不可见
		}
		if owned {
			d.Username = row.Username // 历史行空串原样透传
			d.Password = row.Password
		}
		list = append(list, d)
	}
	return list, nil
}

// CreateDatabaseFor 建库:admin 原样;普通用户实际库名 = <username>_<name>(仍须合法)。
// v0.8:建库后自动创建同名专属角色(CREATE ROLE LOGIN + GRANT 库级 write 档)并落归属行
// 记账凭据(admin 建库也落行,UserID=viewer.ID,保证凭据可查)。返回实际库名与凭据。
func (s *PgService) CreateDatabaseFor(ctx context.Context, viewer *Viewer, id uint, name, password string) (*DbCreateResult, error) {
	if err := pgValidateDBName(name); err != nil {
		return nil, err
	}
	actual := name
	if viewer == nil || !viewer.IsAdmin {
		if viewer == nil || viewer.Username == "" {
			return nil, Errf(403, "需要管理员权限")
		}
		actual = viewer.Username + "_" + name
	}
	if err := pgValidateDBName(actual); err != nil {
		return nil, err
	}
	if len(actual) > pgAccountNameMax {
		return nil, Errf(400, "库名过长,无法创建同名账号(≤63): %s", actual)
	}
	password, err := dbResolveAccountPassword(password)
	if err != nil {
		return nil, err
	}
	if err := s.CreateDatabase(ctx, id, actual); err != nil {
		return nil, err
	}
	if err := s.pgCreateAccount(ctx, id, actual, password); err != nil {
		// 角色已存在等失败:回滚删除刚建的库与角色(尽力),避免孤儿库
		if derr := s.pgRollbackCreated(ctx, id, actual); derr != nil {
			return nil, Errf(500, "创建专属账号失败(已建库 %s 无法回滚): %v", actual, derr)
		}
		return nil, err
	}
	row := model.DbDatabase{ServerID: id, Name: actual, UserID: viewer.ID, Username: actual, Password: password}
	if err := s.DB.Create(&row).Error; err != nil {
		if derr := s.pgRollbackCreated(ctx, id, actual); derr != nil {
			return nil, Errf(500, "记录库归属失败(已建库 %s 无法回滚): %v", actual, derr)
		}
		return nil, Errf(500, "记录库归属失败: %v", err)
	}
	return &DbCreateResult{Name: actual, Username: actual, Password: password}, nil
}

// DropDatabaseFor 删库:普通用户仅限自己名下的库(否则 404);admin 删除也清理归属行。
// v0.8:归属行有专属角色时,先 DROP DATABASE 再 REVOKE(尽力)+ DROP ROLE 同名角色;
// 角色删除失败时库已删、归属行仍删除,错误以 400 返回提示前端。
func (s *PgService) DropDatabaseFor(ctx context.Context, viewer *Viewer, id uint, name string) error {
	if err := pgValidateDBName(name); err != nil {
		return err
	}
	if viewer == nil {
		return Errf(403, "需要管理员权限")
	}
	var row model.DbDatabase
	q := s.DB.Where("server_id = ? AND name = ?", id, name)
	if !viewer.IsAdmin {
		q = q.Where("user_id = ?", viewer.ID)
	}
	if err := q.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if !viewer.IsAdmin {
				return Errf(404, "数据库不存在或无权访问")
			}
			// admin 删无归属行的库:仅删库(口径不变),row 保持零值 → 不删角色
		} else {
			return Errf(500, "查询库归属失败: %v", err)
		}
	}
	if err := s.DropDatabase(ctx, id, name); err != nil {
		return err
	}
	delErr := s.DB.Where("server_id = ? AND name = ?", id, name).Delete(&model.DbDatabase{}).Error
	if row.Username != "" {
		if aerr := s.pgDropAccount(ctx, id, name, row.Username); aerr != nil {
			return Errf(400, "数据库已删除,但专属账号删除失败: %v", aerr)
		}
	}
	if delErr != nil {
		return Errf(500, "清理库归属记录失败: %v", delErr)
	}
	return nil
}

// ChangeDatabasePassword 修改库专属角色密码(归属人/admin,与删库同口径):
// ALTER ROLE,成功后更新归属行 Password。
// 无归属行/历史行空 Username/他人库 → 404。
func (s *PgService) ChangeDatabasePassword(ctx context.Context, viewer *Viewer, id uint, name, password string) error {
	if err := pgValidateDBName(name); err != nil {
		return err
	}
	if err := dbValidateSQLPassword(password); err != nil {
		return err
	}
	row, err := dbLookupOwnedAccount(s.DB, viewer, id, name)
	if err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("ALTER ROLE %s PASSWORD %s", pgQuoteIdent(row.Username), dbQuotePassword(password))
	if _, err := s.pgRunSQL(ctx, srv, sql, false); err != nil {
		return err
	}
	if err := s.DB.Model(&model.DbDatabase{}).Where("id = ?", row.ID).Update("password", password).Error; err != nil {
		return Errf(500, "更新面板密码记录失败: %v", err)
	}
	return nil
}

// ---------- 角色管理 ----------

// pgListRolesSQL 角色列表查询(排除 pg_ 前缀系统角色;LIKE 中 \_ 转义下划线)。
const pgListRolesSQL = `SELECT rolname, rolsuper, rolcanlogin FROM pg_roles WHERE rolname NOT LIKE 'pg\_%' ORDER BY rolname`

// ListRoles 角色列表(pg_roles,排除 pg_ 前缀系统角色)。
func (s *PgService) ListRoles(ctx context.Context, id uint) ([]PgRoleInfo, error) {
	srv, err := s.pgGetServer(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.pgRunSQL(ctx, srv, pgListRolesSQL, false)
	if err != nil {
		return nil, err
	}
	roles := make([]PgRoleInfo, 0, len(rows))
	for _, r := range rows {
		if len(r) < 3 {
			continue
		}
		roles = append(roles, PgRoleInfo{Username: r[0], Superuser: r[1] == "t", CanLogin: r[2] == "t"})
	}
	return roles, nil
}

// CreateRole CREATE ROLE "u" LOGIN PASSWORD 'pw'(密码先过白名单校验)。
func (s *PgService) CreateRole(ctx context.Context, id uint, username, password string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	if err := dbValidateSQLPassword(password); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD %s", pgQuoteIdent(username), dbQuotePassword(password))
	_, err = s.pgRunSQL(ctx, srv, sql, false)
	return err
}

// UpdateRolePassword ALTER ROLE "u" PASSWORD 'pw'。
func (s *PgService) UpdateRolePassword(ctx context.Context, id uint, username, password string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	if err := dbValidateSQLPassword(password); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("ALTER ROLE %s PASSWORD %s", pgQuoteIdent(username), dbQuotePassword(password))
	_, err = s.pgRunSQL(ctx, srv, sql, false)
	return err
}

// DropRole DROP ROLE "u"(有依赖对象时 psql 报错原样 400)。
func (s *PgService) DropRole(ctx context.Context, id uint, username string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	_, err = s.pgRunSQL(ctx, srv, "DROP ROLE "+pgQuoteIdent(username), false)
	return err
}

// ---------- 授权 ----------

// pgPrivilegeSQL privilege 三档 → PostgreSQL DATABASE 级权限串。
// PG 的 DATABASE 对象只接受 CONNECT/CREATE/TEMPORARY(表级 SELECT 等不可用),
// 按读写语义分层映射:read=连接,write=连接+建模式+临时表,all=全部。
var pgPrivilegeSQL = map[string]string{
	"all":   "ALL PRIVILEGES",
	"read":  "CONNECT",
	"write": "CONNECT, CREATE, TEMPORARY",
}

// GrantPrivileges privilege(all/read/write)→ GRANT ... ON DATABASE "db" TO "u"。
func (s *PgService) GrantPrivileges(ctx context.Context, id uint, username, database, privilege string) error {
	priv, ok := pgPrivilegeSQL[privilege]
	if !ok {
		return Errf(400, "privilege 只支持 all/read/write")
	}
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	if err := pgValidateDBName(database); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("GRANT %s ON DATABASE %s TO %s", priv, pgQuoteIdent(database), pgQuoteIdent(username))
	_, err = s.pgRunSQL(ctx, srv, sql, false)
	return err
}

// RevokeGrants REVOKE ALL PRIVILEGES ON DATABASE "db" FROM "u"。
func (s *PgService) RevokeGrants(ctx context.Context, id uint, username, database string) error {
	if err := dbValidateUsername(username); err != nil {
		return err
	}
	if err := pgValidateDBName(database); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("REVOKE ALL PRIVILEGES ON DATABASE %s FROM %s", pgQuoteIdent(database), pgQuoteIdent(username))
	_, err = s.pgRunSQL(ctx, srv, sql, false)
	return err
}

// ---------- 连接信息与改密 ----------

// ConnInfo 返回连接信息(连接信息抽屉;含明文密码,端点 admin-only)。
// 探测逻辑(docker0/出口地址)与 MySQL 模块共用,见 database.go。
func (s *PgService) ConnInfo(ctx context.Context, id uint) (*DbConnInfo, error) {
	srv, err := s.pgGetServer(id)
	if err != nil {
		return nil, err
	}
	return dbAssembleConnInfo(ctx, srv), nil
}

// ChangePassword 修改服务器管理角色密码:`ALTER ROLE "u" PASSWORD 'pw'`;
// 成功后双写 db_servers.Password 与 sys_apps.Password(postgresql installed 记录)。
func (s *PgService) ChangePassword(ctx context.Context, id uint, password string) error {
	if err := dbValidateSQLPassword(password); err != nil {
		return err
	}
	srv, err := s.pgGetServer(id)
	if err != nil {
		return err
	}
	sql := fmt.Sprintf("ALTER ROLE %s PASSWORD %s", pgQuoteIdent(srv.Username), dbQuotePassword(password))
	if _, err := s.pgRunSQL(ctx, srv, sql, false); err != nil {
		return err
	}
	return dbUpdatePasswordRecords(s.DB, srv, []string{"postgresql"}, password)
}

// ---------- SQL 控制台 ----------

// RunQuery SQL 控制台:仅单条语句(去尾 ; 后仍含 ; → 400 多语句);
// 结果首行为 columns,数据行截断至 500 并标记 truncated(上限同 MySQL)。
func (s *PgService) RunQuery(ctx context.Context, id uint, sqlText string) (*DbQueryResult, error) {
	srv, err := s.pgGetServer(id)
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
	rows, err := s.pgRunSQL(ctx, srv, q, true)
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
