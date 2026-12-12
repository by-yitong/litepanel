// PostgreSQL 表级管理(v0.8):表清单/表结构/分页数据/行级增改删/导出导入,
// 全部经 psql CLI(定库 -d <database> 替换硬编码 postgres),仅 public schema。
// 契约见 docs/api/database-pg.md「表级管理」;共用构件在 database_tables.go。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"litepanel/internal/model"
)

// ---------- 定库命令构造与执行 ----------

// pgBuildCommandDB 定库命令构造:-d <database> 替换 pgBuildCommand 硬编码的 postgres,
// 其余逻辑复用同风格(密码经 env PGPASSWORD;docker 侧 docker exec -e PGPASSWORD 继承)。
func pgBuildCommandDB(srv *model.DbServer, database, sql string) (string, []string, []string, error) {
	env := []string{"PGPASSWORD=" + srv.Password}
	psqlArgs := []string{"-U", srv.Username, "-d", database, "--csv", "-v", "ON_ERROR_STOP=1", "-c", sql}
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return "", nil, nil, Errf(400, "该服务器未配置容器名")
		}
		return "docker", append([]string{"exec", "-i", "-e", "PGPASSWORD", srv.ContainerName, "psql"}, psqlArgs...), env, nil
	case "remote", "local":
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

// pgRunSQLDB 定库执行(内部查询:丢首行列名;失败错误映射与 pgRunSQL 一致)。
func (s *PgService) pgRunSQLDB(ctx context.Context, srv *model.DbServer, database, sql string) ([][]string, error) {
	name, args, env, err := pgBuildCommandDB(srv, database, sql)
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
	if len(rows) > 0 {
		rows = rows[1:]
	}
	return rows, nil
}

// ---------- 归属与结构 ----------

// pgTablesAccess 表级端点归属校验 + 取服务器:非 admin 要求 db_databases 命中
// (server_id, name) 且归属本人(未命中 404);admin 直通。
func (s *PgService) pgTablesAccess(viewer *Viewer, id uint, database string) (*model.DbServer, error) {
	if err := dbValidateIdent(database); err != nil {
		return nil, err
	}
	if viewer == nil || !viewer.IsAdmin {
		if viewer == nil {
			return nil, Errf(403, "需要管理员权限")
		}
		var count int64
		if err := s.DB.Model(&model.DbDatabase{}).
			Where("server_id = ? AND name = ? AND user_id = ?", id, database, viewer.ID).
			Count(&count).Error; err != nil {
			return nil, Errf(500, "查询库归属失败: %v", err)
		}
		if count == 0 {
			return nil, Errf(404, "数据库不存在或无权访问")
		}
	}
	return s.pgGetServer(id)
}

// ListTablesFor 表清单(仅 public schema;reltuples<0 → Rows=nil;SizeKB=总关系大小/1024)。
func (s *PgService) ListTablesFor(ctx context.Context, viewer *Viewer, id uint, database string) ([]DbTableInfo, error) {
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return nil, err
	}
	const listSQL = `SELECT c.relname, c.reltuples::bigint, pg_total_relation_size(c.oid), obj_description(c.oid,'pg_class')
FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname='public' AND c.relkind='r' ORDER BY 1`
	rows, err := s.pgRunSQLDB(ctx, srv, database, listSQL)
	if err != nil {
		return nil, err
	}
	list := make([]DbTableInfo, 0, len(rows))
	for _, r := range rows {
		if len(r) < 4 {
			continue
		}
		info := DbTableInfo{Name: r[0], Comment: r[3]}
		if n, perr := strconv.ParseInt(strings.TrimSpace(r[1]), 10, 64); perr == nil && n >= 0 {
			info.Rows = &n
		}
		if v := strings.TrimSpace(r[2]); v != "" {
			if bytes_, perr := strconv.ParseFloat(v, 64); perr == nil {
				kb := bytes_ / 1024
				info.SizeKB = &kb
			}
		}
		list = append(list, info)
	}
	return list, nil
}

// pgTableStructure 表结构(information_schema.columns + 主键约束 + pg_indexes;不含归属校验)。
func (s *PgService) pgTableStructure(ctx context.Context, srv *model.DbServer, database, table string) (*DbTableStructure, error) {
	colsSQL := fmt.Sprintf(`SELECT column_name, data_type, is_nullable, column_default
FROM information_schema.columns
WHERE table_schema='public' AND table_name='%s' ORDER BY ordinal_position`, table)
	rows, err := s.pgRunSQLDB(ctx, srv, database, colsSQL)
	if err != nil {
		return nil, err
	}
	st := &DbTableStructure{Columns: []DbColumnInfo{}, Indexes: []DbIndexInfo{}, PrimaryKey: []string{}}
	for _, r := range rows {
		if len(r) < 4 {
			continue
		}
		col := DbColumnInfo{Name: r[0], Type: r[1], Nullable: strings.TrimSpace(r[2]) == "YES"}
		if def := r[3]; def != "" {
			col.Default = &def // CSV 空字段 = NULL 默认 → nil
		}
		st.Columns = append(st.Columns, col)
	}
	pkSQL := fmt.Sprintf(`SELECT kcu.column_name
FROM information_schema.table_constraints tc
JOIN information_schema.key_column_usage kcu
  ON kcu.constraint_name = tc.constraint_name AND kcu.constraint_schema = tc.constraint_schema
WHERE tc.constraint_type='PRIMARY KEY' AND tc.table_schema='public' AND tc.table_name='%s'
  AND kcu.table_schema='public'
ORDER BY kcu.ordinal_position`, table)
	pkRows, err := s.pgRunSQLDB(ctx, srv, database, pkSQL)
	if err != nil {
		return nil, err
	}
	for _, r := range pkRows {
		if len(r) == 0 {
			continue
		}
		st.PrimaryKey = append(st.PrimaryKey, r[0])
		for i := range st.Columns {
			if st.Columns[i].Name == r[0] {
				st.Columns[i].Key = "PRI"
			}
		}
	}
	idxSQL := fmt.Sprintf(`SELECT indexname, indexdef FROM pg_indexes WHERE schemaname='public' AND tablename='%s' ORDER BY indexname`, table)
	idxRows, err := s.pgRunSQLDB(ctx, srv, database, idxSQL)
	if err != nil {
		return nil, err
	}
	for _, r := range idxRows {
		if len(r) < 2 {
			continue
		}
		def := strings.TrimSpace(r[1])
		st.Indexes = append(st.Indexes, DbIndexInfo{
			Name:       r[0],
			Unique:     strings.Contains(strings.ToUpper(def), "CREATE UNIQUE"),
			Columns:    []string{},
			Definition: def,
		})
	}
	return st, nil
}

// TableStructureFor 表结构(归属校验后走 pgTableStructure)。
func (s *PgService) TableStructureFor(ctx context.Context, viewer *Viewer, id uint, database, table string) (*DbTableStructure, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return nil, err
	}
	return s.pgTableStructure(ctx, srv, database, table)
}

// ---------- 数据浏览与行级写 ----------

// TableRowsFor 分页浏览:结构 → COUNT(*) 单查 → SELECT to_json(x) 逐行 JSON 解析按列序取值。
func (s *PgService) TableRowsFor(ctx context.Context, viewer *Viewer, id uint, database, table, pageStr, pageSizeStr, sort, order string) (*DbRowsPage, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	if err := dbPrecheckSort(sort, order); err != nil {
		return nil, err
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return nil, err
	}
	st, err := s.pgTableStructure(ctx, srv, database, table)
	if err != nil {
		return nil, err
	}
	columns := dbColumnNames(st)
	page, pageSize, sortCol, orderDir, err := dbRowsPageParams(pageStr, pageSizeStr, sort, order, columns)
	if err != nil {
		return nil, err
	}
	countRows, err := s.pgRunSQLDB(ctx, srv, database,
		fmt.Sprintf("SELECT COUNT(*) FROM public.%s", pgQuoteIdent(table)))
	if err != nil {
		return nil, err
	}
	var total int64
	if len(countRows) > 0 && len(countRows[0]) > 0 {
		total, _ = strconv.ParseInt(strings.TrimSpace(countRows[0][0]), 10, 64)
	}
	sql := fmt.Sprintf("SELECT to_json(x) FROM (SELECT * FROM public.%s) x", pgQuoteIdent(table))
	if ob := dbOrderByClause(sortCol, orderDir, st.PrimaryKey, pgQuoteIdent); ob != "" {
		sql += " " + ob
	}
	sql += fmt.Sprintf(" LIMIT %d OFFSET %d", pageSize, (page-1)*pageSize)
	rows, err := s.pgRunSQLDB(ctx, srv, database, sql)
	if err != nil {
		return nil, err
	}
	data := make([][]any, 0, len(rows))
	for _, r := range rows {
		if len(r) == 0 {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(r[0]), &m); err != nil {
			return nil, Errf(400, "行数据解析失败: %v", err)
		}
		row := make([]any, len(columns))
		for i, c := range columns {
			row[i] = m[c] // 缺失列 → nil
		}
		data = append(data, row)
	}
	return &DbRowsPage{Total: total, Page: page, PageSize: pageSize, Columns: columns, Rows: data}, nil
}

// InsertRow 插入行(空 values 400;列键白名单;SQL 服务端拼装)。
// 成功返回执行的 SQL 原文(与传给 CLI 的字符串逐字一致);失败返回 ("", err)。
func (s *PgService) InsertRow(ctx context.Context, viewer *Viewer, id uint, database, table string, values map[string]any) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	if len(values) == 0 {
		return "", Errf(400, "values 不能为空")
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	cols, lits, err := dbInsertParts(values, pgQuoteIdent)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("INSERT INTO public.%s (%s) VALUES (%s)", pgQuoteIdent(table), cols, lits)
	if _, err := s.pgRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// UpdateRow 更新行:pk/values 键白名单先于任何 CLI 调用;再查结构做主键门禁,最后拼装 UPDATE。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *PgService) UpdateRow(ctx context.Context, viewer *Viewer, id uint, database, table string, pk, values map[string]any) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	if len(values) == 0 {
		return "", Errf(400, "values 不能为空")
	}
	if _, err := dbSortedKeys(pk); err != nil {
		return "", err
	}
	if _, err := dbSortedKeys(values); err != nil {
		return "", err
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	st, err := s.pgTableStructure(ctx, srv, database, table)
	if err != nil {
		return "", err
	}
	if err := dbCheckPK(pk, st.PrimaryKey); err != nil {
		return "", err
	}
	setClause, err := dbSetClause(values, pgQuoteIdent)
	if err != nil {
		return "", err
	}
	where, err := dbWherePK(pk, pgQuoteIdent)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("UPDATE public.%s SET %s WHERE %s", pgQuoteIdent(table), setClause, where)
	if _, err := s.pgRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// DeleteRow 删除行(pk 键白名单先于任何 CLI 调用;主键门禁同 UpdateRow)。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *PgService) DeleteRow(ctx context.Context, viewer *Viewer, id uint, database, table string, pk map[string]any) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	if _, err := dbSortedKeys(pk); err != nil {
		return "", err
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	st, err := s.pgTableStructure(ctx, srv, database, table)
	if err != nil {
		return "", err
	}
	if err := dbCheckPK(pk, st.PrimaryKey); err != nil {
		return "", err
	}
	where, err := dbWherePK(pk, pgQuoteIdent)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("DELETE FROM public.%s WHERE %s", pgQuoteIdent(table), where)
	if _, err := s.pgRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// ---------- 导出 / 导入 ----------

// pgDumpLookPath 探测宿主机 pg_dump(包级变量,测试可注入)。
var pgDumpLookPath = exec.LookPath

// pgBuildDumpCommand 构造 pg_dump 调用(--no-owner --no-privileges;表导出加 -t public.<table>;
// 密码经 env PGPASSWORD,docker 侧 docker exec -e PGPASSWORD 继承)。
func pgBuildDumpCommand(srv *model.DbServer, database, table string) (string, []string, []string, error) {
	env := []string{"PGPASSWORD=" + srv.Password}
	tableArgs := []string(nil)
	if table != "" {
		tableArgs = []string{"-t", "public." + table}
	}
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return "", nil, nil, Errf(400, "该服务器未配置容器名")
		}
		args := append([]string{"exec", "-i", "-e", "PGPASSWORD", srv.ContainerName, "pg_dump",
			"--no-owner", "--no-privileges", "-U", srv.Username}, tableArgs...)
		return "docker", append(args, database), env, nil
	case "remote", "local":
		host := srv.Host
		if srv.Kind == "local" {
			host = dbLocalHost
		}
		if host == "" {
			return "", nil, nil, Errf(400, "该服务器未配置主机地址")
		}
		if _, err := pgDumpLookPath("pg_dump"); err != nil {
			return "", nil, nil, Errf(500, "面板服务器未安装 pg_dump 客户端,请先安装(如 apt-get install postgresql-client / dnf install postgresql)或改用 Docker 方式接入")
		}
		port := srv.Port
		if port <= 0 {
			port = 5432
		}
		args := append([]string{"--no-owner", "--no-privileges", "-h", host, "-p", strconv.Itoa(port), "-U", srv.Username}, tableArgs...)
		return "pg_dump", append(args, database), env, nil
	default:
		return "", nil, nil, Errf(400, "未知的服务器类型: %s", srv.Kind)
	}
}

// pgBuildStdinCommand 构造 psql 定库 stdin 导入命令(-f - 从 stdin 读 SQL;
// 密码经 env PGPASSWORD,不进 argv)。
func pgBuildStdinCommand(srv *model.DbServer, database string) (string, []string, []string, error) {
	env := []string{"PGPASSWORD=" + srv.Password}
	psqlArgs := []string{"-U", srv.Username, "-d", database, "-v", "ON_ERROR_STOP=1", "-f", "-"}
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return "", nil, nil, Errf(400, "该服务器未配置容器名")
		}
		return "docker", append([]string{"exec", "-i", "-e", "PGPASSWORD", srv.ContainerName, "psql"}, psqlArgs...), env, nil
	case "remote", "local":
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

// ExportSQL 导出 .sql(pg_dump;table 空 = 整库);超 64MB → 500「导出内容过大」。
func (s *PgService) ExportSQL(ctx context.Context, viewer *Viewer, id uint, database, table string) (string, error) {
	if table != "" {
		if err := dbValidateIdent(table); err != nil {
			return "", err
		}
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	name, args, env, err := pgBuildDumpCommand(srv, database, table)
	if err != nil {
		return "", err
	}
	stdout, stderr, runErr := s.run(ctx, env, name, args...)
	if runErr != nil {
		if detail := pgFilterStderr(stderr); detail != "" {
			return "", Errf(400, "PostgreSQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return "", Errf(400, "PostgreSQL 执行超时(30s)")
		}
		return "", Errf(400, "PostgreSQL 执行失败: %v", runErr)
	}
	if len(stdout) > dbExportMaxBytes {
		return "", Errf(500, "导出内容过大")
	}
	return stdout, nil
}

// ImportSQL 导入 .sql:内容落临时文件(>64MB 400,defer 清理),经 stdin 通道执行。
func (s *PgService) ImportSQL(ctx context.Context, viewer *Viewer, id uint, database string, src io.Reader) error {
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return err
	}
	f, cleanup, err := dbStageImport(src)
	if err != nil {
		return err
	}
	defer cleanup()
	name, args, env, err := pgBuildStdinCommand(srv, database)
	if err != nil {
		return err
	}
	_, stderr, runErr := s.runStdin(ctx, env, f, name, args...)
	if runErr != nil {
		if detail := pgFilterStderr(stderr); detail != "" {
			return Errf(400, "PostgreSQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return Errf(400, "PostgreSQL 执行超时(30s)")
		}
		return Errf(400, "PostgreSQL 执行失败: %v", runErr)
	}
	return nil
}

// ---------- 新建表 / 删除表 / 清空表(v0.8.1) ----------

// pgBuildCreateTableSQL PG 建表语句(-c 单次多语句,"; " 分隔):自增列渲染为 SERIAL
// (忽略其 Type/Length 与 Default);非自增列 双引号名 + TYPE[len] + NULL/NOT NULL + DEFAULT;
// COMMENT ON 仅对非空注释输出(表 + 每列,注释 ' 加倍为 ”)。
func pgBuildCreateTableSQL(req *DbCreateTableRequest) string {
	parts := make([]string, 0, len(req.Columns)+1)
	for _, c := range req.Columns {
		def := pgQuoteIdent(c.Name) + " "
		if c.AutoIncrement {
			// PG 自增主键整数:SERIAL(int4);选 BIGSERIAL 按所选渲染(int8),与前端预览一致
			serial := "SERIAL"
			if strings.ToUpper(strings.TrimSpace(c.Type)) == "BIGSERIAL" {
				serial = "BIGSERIAL"
			}
			def += serial
		} else {
			def += dbCreateColType(c)
		}
		def += dbCreateNullClause(c.Nullable)
		if !c.AutoIncrement {
			def += dbCreateDefaultClause(c)
		}
		parts = append(parts, def)
	}
	if pk := dbCreatePrimaryKeyClause(req.Columns, pgQuoteIdent); pk != "" {
		parts = append(parts, pk)
	}
	stmts := []string{fmt.Sprintf("CREATE TABLE public.%s (%s)",
		pgQuoteIdent(req.Name), strings.Join(parts, ", "))}
	if req.Comment != "" {
		stmts = append(stmts, fmt.Sprintf("COMMENT ON TABLE public.%s IS '%s'",
			pgQuoteIdent(req.Name), dbCreateEscapeComment(req.Comment)))
	}
	for _, c := range req.Columns {
		if c.Comment != "" {
			stmts = append(stmts, fmt.Sprintf("COMMENT ON COLUMN public.%s.%s IS '%s'",
				pgQuoteIdent(req.Name), pgQuoteIdent(c.Name), dbCreateEscapeComment(c.Comment)))
		}
	}
	return strings.Join(stmts, "; ")
}

// CreateTableFor 新建表:载荷校验先于任何 CLI 调用;语句经 psql -c 定库执行。
// 成功返回执行的建表 SQL 原文(COMMENT ON 多语句 "; " 连接的同一字符串);失败返回 ("", err)。
func (s *PgService) CreateTableFor(ctx context.Context, viewer *Viewer, id uint, database string, req *DbCreateTableRequest) (string, error) {
	if err := dbValidateCreateTable(req, dbCreateTypesPg); err != nil {
		return "", err
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	sql := pgBuildCreateTableSQL(req)
	if _, err := s.pgRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// DropTableFor 删除表(DROP TABLE;表不存在沿 stderr→400)。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *PgService) DropTableFor(ctx context.Context, viewer *Viewer, id uint, database, table string) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("DROP TABLE public.%s", pgQuoteIdent(table))
	if _, err := s.pgRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// TruncateTableFor 清空表:先 COUNT(*) 取行数(表不存在沿 stderr→400;解析失败 → -1 未知),
// 再 TRUNCATE TABLE;返回清空前行数供「已清空 N 行」文案与执行的 TRUNCATE SQL 原文。
func (s *PgService) TruncateTableFor(ctx context.Context, viewer *Viewer, id uint, database, table string) (int64, string, error) {
	if err := dbValidateIdent(table); err != nil {
		return 0, "", err
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return 0, "", err
	}
	rows, err := s.pgRunSQLDB(ctx, srv, database,
		fmt.Sprintf("SELECT COUNT(*) FROM public.%s", pgQuoteIdent(table)))
	if err != nil {
		return 0, "", err
	}
	n := int64(-1)
	if len(rows) > 0 && len(rows[0]) > 0 {
		if v, perr := strconv.ParseInt(strings.TrimSpace(rows[0][0]), 10, 64); perr == nil {
			n = v
		}
	}
	sql := fmt.Sprintf("TRUNCATE TABLE public.%s", pgQuoteIdent(table))
	if _, err := s.pgRunSQLDB(ctx, srv, database, sql); err != nil {
		return 0, "", err
	}
	return n, sql, nil
}

// ---------- 条件查询(可视化搜索) ----------

// QueryTableFor 可视化条件查询:结构取列白名单 → 条件拼 WHERE(恒 AND;比较/in 用文本字面量,
// 未知字面量由 PG 按列类型解析,非法值服务端报错沿 stderr→400;like 族对非字符列左侧加
// ::text 强转,共用构件见 database_tables.go)→ COUNT 单查 + to_json 分页数据逐行解析。
// 默认排序走主键 ASC(无主键无 ORDER BY);sql 回显实际执行的数据查询语句(不含 COUNT)。
func (s *PgService) QueryTableFor(ctx context.Context, viewer *Viewer, id uint, database, table string, req *DbQueryRequest) (*DbTableQueryResult, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	srv, err := s.pgTablesAccess(viewer, id, database)
	if err != nil {
		return nil, err
	}
	st, err := s.pgTableStructure(ctx, srv, database, table)
	if err != nil {
		return nil, err
	}
	columns := dbColumnNames(st)
	page, pageSize, err := dbQueryPageParams(req.Page, req.PageSize)
	if err != nil {
		return nil, err
	}
	where, err := dbQueryWhere(req.Conditions, st.Columns, pgQuoteIdent, true)
	if err != nil {
		return nil, err
	}
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM public.%s", pgQuoteIdent(table))
	if where != "" {
		countSQL += " WHERE " + where
	}
	countRows, err := s.pgRunSQLDB(ctx, srv, database, countSQL)
	if err != nil {
		return nil, err
	}
	var total int64
	if len(countRows) > 0 && len(countRows[0]) > 0 {
		total, _ = strconv.ParseInt(strings.TrimSpace(countRows[0][0]), 10, 64)
	}
	sql := fmt.Sprintf("SELECT to_json(x) FROM (SELECT * FROM public.%s", pgQuoteIdent(table))
	if where != "" {
		sql += " WHERE " + where
	}
	sql += ") x"
	if ob := dbOrderByClause("", "", st.PrimaryKey, pgQuoteIdent); ob != "" {
		sql += " " + ob
	}
	sql += fmt.Sprintf(" LIMIT %d OFFSET %d", pageSize, (page-1)*pageSize)
	rows, err := s.pgRunSQLDB(ctx, srv, database, sql)
	if err != nil {
		return nil, err
	}
	data := make([][]any, 0, len(rows))
	for _, r := range rows {
		if len(r) == 0 {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(r[0]), &m); err != nil {
			return nil, Errf(400, "行数据解析失败: %v", err)
		}
		row := make([]any, len(columns))
		for i, c := range columns {
			row[i] = m[c] // 缺失列 → nil
		}
		data = append(data, row)
	}
	return &DbTableQueryResult{SQL: sql, Columns: columns, Total: total, Page: page, PageSize: pageSize, Rows: data}, nil
}
