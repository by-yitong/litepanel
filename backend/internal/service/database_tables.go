// 表级管理(v0.8):MySQL/PG/SQLite 共用载荷类型、值字面量与 stdin 执行器 + MySQL 实现。
// 行浏览/结构查询全部由服务端拼装 SQL,不接受用户原始 SQL 片段;标识符一律白名单后引用。
// 同包并行开发:共用符号仍走 db/Db 前缀,MySQL 私有 helper 落本文件。
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"litepanel/internal/model"
)

// ---------- stdin 执行器(导入通道) ----------

// dbStdinExecFn stdin 命令执行入口:生产用 exec.Command + Stdin(导入 .sql 文件),
// 测试注入假实现断言 argv/env/stdin 内容;env 语义同 dbExecFn(密码只走 env)。
type dbStdinExecFn func(ctx context.Context, env []string, stdin io.Reader, name string, args ...string) (stdout, stderr string, err error)

// dbRealStdinExec 真实 stdin 命令执行:30s 超时(外层 ctx 已有 deadline 时取更早者)。
var dbRealStdinExec dbStdinExecFn = func(ctx context.Context, env []string, stdin io.Reader, name string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, dbQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// ---------- 载荷类型(三引擎共用) ----------

// DbTableInfo 表清单条目(Rows 近似值:mysql TABLE_ROWS / pg reltuples,未知 → nil)。
type DbTableInfo struct {
	Name    string   `json:"name"`
	Rows    *int64   `json:"rows"`   // mysql=TABLE_ROWS(近似)/pg=reltuples(-1→nil)/sqlite=nil
	SizeKB  *float64 `json:"sizeKB"` // pg=pg_total_relation_size/1024;sqlite=nil
	Comment string   `json:"comment"`
}

// DbColumnInfo 表结构列条目(Default 为 SQL 文本,NULL → nil)。
type DbColumnInfo struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Nullable bool    `json:"nullable"`
	Key      string  `json:"key"`     // 主键列 "PRI",否则 ""
	Default  *string `json:"default"` // SQL 文本;NULL → nil
	Extra    string  `json:"extra"`   // mysql EXTRA;pg/sqlite 空串
	Comment  string  `json:"comment"`
}

// DbIndexInfo 表结构索引条目。
type DbIndexInfo struct {
	Name       string   `json:"name"`
	Unique     bool     `json:"unique"`
	Columns    []string `json:"columns"`    // mysql 填;pg/sqlite 空数组
	Definition string   `json:"definition"` // pg=indexdef 原文/sqlite=sqlite_master.sql;mysql 空串
}

// DbTableStructure 表结构(无主键 = 空数组,非 nil)。
type DbTableStructure struct {
	Columns    []DbColumnInfo `json:"columns"`
	Indexes    []DbIndexInfo  `json:"indexes"`
	PrimaryKey []string       `json:"primaryKey"` // 无主键 = 空数组(非 nil)
}

// DbRowsPage 分页数据页(元素仅 string|float64|bool|nil)。
type DbRowsPage struct {
	Total    int64    `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"pageSize"`
	Columns  []string `json:"columns"` // 结构列序
	Rows     [][]any  `json:"rows"`    // 元素仅 string|float64|bool|nil
}

// DbColumnSpec 建表设计器列规格(v0.8.1,三引擎共用;契约冻结,字段不得增删改语义)。
type DbColumnSpec struct {
	Name          string  `json:"name" binding:"required"`
	Type          string  `json:"type" binding:"required"`
	Length        string  `json:"length"` // "" 或 "10" 或 "10,2"
	Nullable      bool    `json:"nullable"`
	PrimaryKey    bool    `json:"primaryKey"`
	AutoIncrement bool    `json:"autoIncrement"`
	Default       *string `json:"default"` // nil = 无默认;SQL 文本如 CURRENT_TIMESTAMP
	Comment       string  `json:"comment"`
}

// DbCreateTableRequest 建表请求(表注释 sqlite 忽略)。
type DbCreateTableRequest struct {
	Name    string         `json:"name" binding:"required"`
	Comment string         `json:"comment"` // 表注释;sqlite 忽略
	Columns []DbColumnSpec `json:"columns" binding:"required"`
}

// ---------- 校验与拼装 helper(三引擎共用) ----------

const (
	// dbExportMaxBytes 导出内容上限(超出 500)。
	dbExportMaxBytes = 64 << 20
	// dbImportMaxBytes 导入文件上限(超出 400)。
	dbImportMaxBytes = 64 << 20
)

// dbValidateIdent 表级端点标识符白名单(库名/表名/列键/sort 共用文案)。
func dbValidateIdent(v string) error {
	if !dbIdentRe.MatchString(v) {
		return Errf(400, "标识符仅支持字母、数字与下划线:%q", v)
	}
	return nil
}

// dbSQLLiteral 值 → SQL 字面量:nil→NULL、bool→TRUE/FALSE、float64→最短十进制
// (整数值渲染 "1" 而非 "1.0")、string→单引号包裹并把 ' 加倍为 ”(标准 SQL,三引擎通用);
// 其余类型 400。字符串值不做其他转义。
func dbSQLLiteral(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "NULL", nil
	case bool:
		if x {
			return "TRUE", nil
		}
		return "FALSE", nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case string:
		return "'" + strings.ReplaceAll(x, "'", "''") + "'", nil
	default:
		return "", Errf(400, "不支持的值类型: %T", v)
	}
}

// dbRowsPageParams 分页与排序参数公共校验:page 缺省/非法/小于 1 归一为 1;
// pageSize 缺省 20,非整数或超出 1..200 → 400;sort/order 必须成对出现,
// order 仅 asc|desc(大小写不敏感);sort 须过标识符白名单并命中结构列集合。
// sortCol 为空表示未指定排序(由调用方按主键兜底)。
func dbRowsPageParams(pageStr, pageSizeStr, sort, order string, columns []string) (page, pageSize int, sortCol, orderDir string, err error) {
	page = 1
	if n, perr := strconv.Atoi(strings.TrimSpace(pageStr)); perr == nil && n > 1 {
		page = n
	}
	pageSize = 20
	if s := strings.TrimSpace(pageSizeStr); s != "" {
		n, perr := strconv.Atoi(s)
		if perr != nil || n < 1 || n > 200 {
			return 0, 0, "", "", Errf(400, "pageSize 须为 1-200 之间的整数")
		}
		pageSize = n
	}
	if sort == "" && order == "" {
		return page, pageSize, "", "", nil
	}
	if sort == "" || order == "" {
		return 0, 0, "", "", Errf(400, "sort 与 order 必须同时提供")
	}
	if err := dbValidateIdent(sort); err != nil {
		return 0, 0, "", "", err
	}
	orderDir = strings.ToLower(strings.TrimSpace(order))
	if orderDir != "asc" && orderDir != "desc" {
		return 0, 0, "", "", Errf(400, "order 仅支持 asc 或 desc")
	}
	for _, c := range columns {
		if c == sort {
			return page, pageSize, sort, orderDir, nil
		}
	}
	return 0, 0, "", "", Errf(400, "排序字段不在表结构中: %q", sort)
}

// dbPrecheckSort 排序参数纯语法预检(任何 CLI 调用前拒绝注入与非法组合;
// 列集合命中校验在取得表结构后由 dbRowsPageParams 完成)。
func dbPrecheckSort(sort, order string) error {
	if sort == "" && order == "" {
		return nil
	}
	if sort == "" || order == "" {
		return Errf(400, "sort 与 order 必须同时提供")
	}
	if err := dbValidateIdent(sort); err != nil {
		return err
	}
	if dir := strings.ToLower(strings.TrimSpace(order)); dir != "asc" && dir != "desc" {
		return Errf(400, "order 仅支持 asc 或 desc")
	}
	return nil
}

// dbOrderByClause 排序子句:指定 sort → 该列 asc/desc;未指定但有主键 → 主键 ASC;无主键 → 空串。
func dbOrderByClause(sortCol, orderDir string, primaryKey []string, quote func(string) string) string {
	if sortCol != "" {
		return "ORDER BY " + quote(sortCol) + " " + strings.ToUpper(orderDir)
	}
	if len(primaryKey) == 0 {
		return ""
	}
	quoted := make([]string, len(primaryKey))
	for i, k := range primaryKey {
		quoted[i] = quote(k)
	}
	return "ORDER BY " + strings.Join(quoted, ", ") + " ASC"
}

// dbSortedKeys 校验 map 键全部为合法标识符,返回排序后的键(确定性 SQL 拼装)。
func dbSortedKeys(m map[string]any) ([]string, error) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := dbValidateIdent(k); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// dbCheckPK update/delete 行门禁:表无主键 → 400;pk 键集合必须与实际主键集合完全一致。
func dbCheckPK(pk map[string]any, primaryKey []string) error {
	if len(primaryKey) == 0 {
		return Errf(400, "该表没有主键,无法定位行")
	}
	if len(pk) != len(primaryKey) {
		return Errf(400, "pk 字段必须与表主键完全一致")
	}
	want := append([]string(nil), primaryKey...)
	sort.Strings(want)
	got := make([]string, 0, len(pk))
	for k := range pk {
		got = append(got, k)
	}
	sort.Strings(got)
	for i := range want {
		if want[i] != got[i] {
			return Errf(400, "pk 字段必须与表主键完全一致")
		}
	}
	return nil
}

// dbInsertParts INSERT 列清单与值字面量(键确定性排序)。
func dbInsertParts(values map[string]any, quote func(string) string) (cols, lits string, err error) {
	keys, err := dbSortedKeys(values)
	if err != nil {
		return "", "", err
	}
	c := make([]string, 0, len(keys))
	l := make([]string, 0, len(keys))
	for _, k := range keys {
		lit, err := dbSQLLiteral(values[k])
		if err != nil {
			return "", "", err
		}
		c = append(c, quote(k))
		l = append(l, lit)
	}
	return strings.Join(c, ", "), strings.Join(l, ", "), nil
}

// dbSetClause UPDATE SET 片段(键确定性排序)。
func dbSetClause(values map[string]any, quote func(string) string) (string, error) {
	keys, err := dbSortedKeys(values)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		lit, err := dbSQLLiteral(values[k])
		if err != nil {
			return "", err
		}
		parts = append(parts, quote(k)+"="+lit)
	}
	return strings.Join(parts, ", "), nil
}

// dbWherePK 主键 WHERE 片段(键确定性排序,AND 连接)。
func dbWherePK(pk map[string]any, quote func(string) string) (string, error) {
	keys, err := dbSortedKeys(pk)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		lit, err := dbSQLLiteral(pk[k])
		if err != nil {
			return "", err
		}
		parts = append(parts, quote(k)+"="+lit)
	}
	return strings.Join(parts, " AND "), nil
}

// dbColumnNames 结构列名按序提取(分页校验与数据装配共用)。
func dbColumnNames(st *DbTableStructure) []string {
	names := make([]string, len(st.Columns))
	for i := range st.Columns {
		names[i] = st.Columns[i].Name
	}
	return names
}

// dbStageImport 把导入内容落临时文件(>64MB → 400);返回文件(已回绕到开头)与清理函数。
func dbStageImport(src io.Reader) (*os.File, func(), error) {
	f, err := os.CreateTemp("", "litepanel-import-*.sql")
	if err != nil {
		return nil, nil, Errf(500, "创建临时文件失败: %v", err)
	}
	cleanup := func() { f.Close(); os.Remove(f.Name()) }
	n, err := io.Copy(f, io.LimitReader(src, dbImportMaxBytes+1))
	if err != nil {
		cleanup()
		return nil, nil, Errf(400, "读取导入文件失败: %v", err)
	}
	if n > dbImportMaxBytes {
		cleanup()
		return nil, nil, Errf(400, "导入文件不能超过 64MB")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, nil, Errf(500, "回读导入文件失败: %v", err)
	}
	return f, cleanup, nil
}

// dbParseJSONArrayLines 把 JSON_ARRAY 每行输出解析为 [][]any(元素 string|float64|bool|nil)。
func dbParseJSONArrayLines(rows [][]string) ([][]any, error) {
	out := make([][]any, 0, len(rows))
	for _, r := range rows {
		if len(r) == 0 {
			continue
		}
		var arr []any
		if err := json.Unmarshal([]byte(r[0]), &arr); err != nil {
			return nil, Errf(400, "行数据解析失败: %v", err)
		}
		out = append(out, arr)
	}
	return out, nil
}

// ---------- MySQL:归属与结构 ----------

// dbTablesAccess 表级端点归属校验 + 取服务器:非 admin 要求 db_databases 命中
// (server_id, name) 且归属本人(未命中 404,与删库同口径);admin 直通(可管任意库)。
func (s *DatabaseService) dbTablesAccess(viewer *Viewer, id uint, database string) (*model.DbServer, error) {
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
	return s.dbGetServer(id)
}

// ListTablesFor 表清单:information_schema.TABLES(行数为近似值,SizeKB 四舍五入 1 位小数)。
func (s *DatabaseService) ListTablesFor(ctx context.Context, viewer *Viewer, id uint, database string) ([]DbTableInfo, error) {
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return nil, err
	}
	sql := fmt.Sprintf(`SELECT TABLE_NAME, TABLE_ROWS, ROUND((DATA_LENGTH+INDEX_LENGTH)/1024,1), TABLE_COMMENT
FROM information_schema.TABLES
WHERE TABLE_SCHEMA='%s' AND TABLE_TYPE='BASE TABLE' ORDER BY TABLE_NAME`, database)
	rows, err := s.dbRunSQLDB(ctx, srv, database, sql)
	if err != nil {
		return nil, err
	}
	list := make([]DbTableInfo, 0, len(rows))
	for _, r := range rows {
		if len(r) < 4 {
			continue
		}
		info := DbTableInfo{Name: r[0], Comment: r[3]}
		if v := strings.TrimSpace(r[1]); v != "" && v != "NULL" {
			if n, perr := strconv.ParseInt(v, 10, 64); perr == nil {
				info.Rows = &n
			}
		}
		if v := strings.TrimSpace(r[2]); v != "" && v != "NULL" {
			if f, perr := strconv.ParseFloat(v, 64); perr == nil {
				info.SizeKB = &f
			}
		}
		list = append(list, info)
	}
	return list, nil
}

// dbTableStructure 表结构(information_schema.COLUMNS + STATISTICS;不含归属校验)。
// COLUMN_DEFAULT 在 --batch TSV 下 "NULL" 字面量视为无默认(nil),空字段为空串默认。
func (s *DatabaseService) dbTableStructure(ctx context.Context, srv *model.DbServer, database, table string) (*DbTableStructure, error) {
	colsSQL := fmt.Sprintf(`SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_KEY, COLUMN_DEFAULT, EXTRA, COLUMN_COMMENT
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA='%s' AND TABLE_NAME='%s' ORDER BY ORDINAL_POSITION`, database, table)
	rows, err := s.dbRunSQLDB(ctx, srv, database, colsSQL)
	if err != nil {
		return nil, err
	}
	st := &DbTableStructure{Columns: []DbColumnInfo{}, Indexes: []DbIndexInfo{}, PrimaryKey: []string{}}
	for _, r := range rows {
		if len(r) < 7 {
			continue
		}
		col := DbColumnInfo{
			Name:     r[0],
			Type:     r[1],
			Nullable: strings.TrimSpace(r[2]) == "YES",
			Extra:    r[5],
			Comment:  r[6],
		}
		if strings.TrimSpace(r[3]) == "PRI" {
			col.Key = "PRI"
			st.PrimaryKey = append(st.PrimaryKey, col.Name)
		}
		if def := r[4]; def != "NULL" {
			col.Default = &def // 空字段 = 空串默认;非空 = SQL 文本
		}
		st.Columns = append(st.Columns, col)
	}
	idxSQL := fmt.Sprintf(`SELECT INDEX_NAME, NON_UNIQUE, SEQ_IN_INDEX, COLUMN_NAME
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA='%s' AND TABLE_NAME='%s' ORDER BY INDEX_NAME, SEQ_IN_INDEX`, database, table)
	idxRows, err := s.dbRunSQLDB(ctx, srv, database, idxSQL)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]*DbIndexInfo, len(idxRows))
	var order []string
	for _, r := range idxRows {
		if len(r) < 4 {
			continue
		}
		idx, ok := byName[r[0]]
		if !ok {
			idx = &DbIndexInfo{Name: r[0], Unique: strings.TrimSpace(r[1]) == "0", Columns: []string{}}
			byName[r[0]] = idx
			order = append(order, r[0])
		}
		idx.Columns = append(idx.Columns, r[3])
	}
	for _, n := range order {
		st.Indexes = append(st.Indexes, *byName[n])
	}
	return st, nil
}

// TableStructureFor 表结构(归属校验后走 dbTableStructure)。
func (s *DatabaseService) TableStructureFor(ctx context.Context, viewer *Viewer, id uint, database, table string) (*DbTableStructure, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return nil, err
	}
	return s.dbTableStructure(ctx, srv, database, table)
}

// ---------- MySQL:数据浏览与行级写 ----------

// TableRowsFor 分页浏览:先查结构(列序/主键/排序白名单),COUNT(*) 单查,
// 行查询 SELECT JSON_ARRAY(...)(要求 MySQL≥5.7 / MariaDB≥10.2)逐行 JSON 解析。
func (s *DatabaseService) TableRowsFor(ctx context.Context, viewer *Viewer, id uint, database, table, pageStr, pageSizeStr, sort, order string) (*DbRowsPage, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	if err := dbPrecheckSort(sort, order); err != nil {
		return nil, err
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return nil, err
	}
	st, err := s.dbTableStructure(ctx, srv, database, table)
	if err != nil {
		return nil, err
	}
	columns := dbColumnNames(st)
	page, pageSize, sortCol, orderDir, err := dbRowsPageParams(pageStr, pageSizeStr, sort, order, columns)
	if err != nil {
		return nil, err
	}
	countRows, err := s.dbRunSQLDB(ctx, srv, database,
		fmt.Sprintf("SELECT COUNT(*) FROM %s.%s", dbQuoteIdent(database), dbQuoteIdent(table)))
	if err != nil {
		return nil, err
	}
	var total int64
	if len(countRows) > 0 && len(countRows[0]) > 0 {
		total, _ = strconv.ParseInt(strings.TrimSpace(countRows[0][0]), 10, 64)
	}
	sel := make([]string, len(columns))
	for i, c := range columns {
		sel[i] = dbQuoteIdent(c)
	}
	sql := fmt.Sprintf("SELECT JSON_ARRAY(%s) FROM %s.%s", strings.Join(sel, ", "),
		dbQuoteIdent(database), dbQuoteIdent(table))
	if ob := dbOrderByClause(sortCol, orderDir, st.PrimaryKey, dbQuoteIdent); ob != "" {
		sql += " " + ob
	}
	sql += fmt.Sprintf(" LIMIT %d OFFSET %d", pageSize, (page-1)*pageSize)
	rows, err := s.dbRunSQLDB(ctx, srv, database, sql)
	if err != nil {
		return nil, err
	}
	data, err := dbParseJSONArrayLines(rows)
	if err != nil {
		return nil, err
	}
	return &DbRowsPage{Total: total, Page: page, PageSize: pageSize, Columns: columns, Rows: data}, nil
}

// InsertRow 插入行(空 values 400;列键白名单;SQL 服务端拼装)。
// 成功返回执行的 SQL 原文(与传给 CLI 的字符串逐字一致);失败返回 ("", err)。
func (s *DatabaseService) InsertRow(ctx context.Context, viewer *Viewer, id uint, database, table string, values map[string]any) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	if len(values) == 0 {
		return "", Errf(400, "values 不能为空")
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	cols, lits, err := dbInsertParts(values, dbQuoteIdent)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("INSERT INTO %s.%s (%s) VALUES (%s)",
		dbQuoteIdent(database), dbQuoteIdent(table), cols, lits)
	if _, err := s.dbRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// UpdateRow 更新行:pk/values 键白名单先于任何 CLI 调用;再查结构做主键门禁
// (pk 集合须与实际主键完全一致;无主键 400),最后拼装 UPDATE。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *DatabaseService) UpdateRow(ctx context.Context, viewer *Viewer, id uint, database, table string, pk, values map[string]any) (string, error) {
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
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	st, err := s.dbTableStructure(ctx, srv, database, table)
	if err != nil {
		return "", err
	}
	if err := dbCheckPK(pk, st.PrimaryKey); err != nil {
		return "", err
	}
	setClause, err := dbSetClause(values, dbQuoteIdent)
	if err != nil {
		return "", err
	}
	where, err := dbWherePK(pk, dbQuoteIdent)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("UPDATE %s.%s SET %s WHERE %s",
		dbQuoteIdent(database), dbQuoteIdent(table), setClause, where)
	if _, err := s.dbRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// DeleteRow 删除行(pk 键白名单先于任何 CLI 调用;主键门禁同 UpdateRow)。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *DatabaseService) DeleteRow(ctx context.Context, viewer *Viewer, id uint, database, table string, pk map[string]any) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	if _, err := dbSortedKeys(pk); err != nil {
		return "", err
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	st, err := s.dbTableStructure(ctx, srv, database, table)
	if err != nil {
		return "", err
	}
	if err := dbCheckPK(pk, st.PrimaryKey); err != nil {
		return "", err
	}
	where, err := dbWherePK(pk, dbQuoteIdent)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("DELETE FROM %s.%s WHERE %s", dbQuoteIdent(database), dbQuoteIdent(table), where)
	if _, err := s.dbRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// ---------- MySQL:导出 / 导入 ----------

// dbMysqldumpLookPath 探测宿主机 mysqldump(包级变量,测试可注入)。
var dbMysqldumpLookPath = exec.LookPath

// dbBuildDumpCommand 构造 mysqldump 调用(docker exec 或宿主机 mysqldump)。
// 密码绝不进 argv:统一经 env MYSQL_PWD(docker 侧利用 docker exec -e MYSQL_PWD 从客户端环境继承)。
func dbBuildDumpCommand(srv *model.DbServer, database, table string) (string, []string, []string, error) {
	env := []string{"MYSQL_PWD=" + srv.Password}
	dump := []string{"--single-transaction", "--default-character-set=utf8mb4", "-u" + srv.Username}
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return "", nil, nil, Errf(400, "该服务器未配置容器名")
		}
		args := append([]string{"exec", "-i", "-e", "MYSQL_PWD", srv.ContainerName, "mysqldump"}, dump...)
		args = append(args, database)
		if table != "" {
			args = append(args, table)
		}
		return "docker", args, env, nil
	case "remote", "local":
		host := srv.Host
		if srv.Kind == "local" {
			host = dbLocalHost
		}
		if host == "" {
			return "", nil, nil, Errf(400, "该服务器未配置主机地址")
		}
		if _, err := dbMysqldumpLookPath("mysqldump"); err != nil {
			return "", nil, nil, Errf(500, "面板服务器未安装 mysqldump 客户端,请先安装(如 apt-get install mysql-client / yum install mysql)或改用 Docker 方式接入")
		}
		port := srv.Port
		if port <= 0 {
			port = 3306
		}
		args := append([]string{"--single-transaction", "--default-character-set=utf8mb4", "-h", host, "-P", strconv.Itoa(port), "-u" + srv.Username}, database)
		if table != "" {
			args = append(args, table)
		}
		return "mysqldump", args, env, nil
	default:
		return "", nil, nil, Errf(400, "未知的服务器类型: %s", srv.Kind)
	}
}

// dbBuildStdinCommand 构造 mysql 定库 stdin 导入命令(不带 -e,SQL 从 stdin 读入;
// 密码经 env MYSQL_PWD 注入,不进 argv)。
func dbBuildStdinCommand(srv *model.DbServer, database string) (string, []string, []string, error) {
	env := []string{"MYSQL_PWD=" + srv.Password}
	base := []string{"-u" + srv.Username, "--default-character-set=utf8mb4", "-D", database}
	switch srv.Kind {
	case "docker":
		if srv.ContainerName == "" {
			return "", nil, nil, Errf(400, "该服务器未配置容器名")
		}
		return "docker", append([]string{"exec", "-i", "-e", "MYSQL_PWD", srv.ContainerName, "mysql"}, base...), env, nil
	case "remote", "local":
		host := srv.Host
		if srv.Kind == "local" {
			host = dbLocalHost
		}
		if host == "" {
			return "", nil, nil, Errf(400, "该服务器未配置主机地址")
		}
		if _, err := dbMysqlLookPath("mysql"); err != nil {
			return "", nil, nil, Errf(500, "面板服务器未安装 mysql 客户端,请先安装(如 apt-get install mysql-client / yum install mysql)或改用 Docker 方式接入")
		}
		port := srv.Port
		if port <= 0 {
			port = 3306
		}
		return "mysql", append([]string{"-h", host, "-P", strconv.Itoa(port)}, base...), env, nil
	default:
		return "", nil, nil, Errf(400, "未知的服务器类型: %s", srv.Kind)
	}
}

// ExportSQL 导出 .sql(mysqldump;table 空 = 整库);超 64MB → 500「导出内容过大」。
func (s *DatabaseService) ExportSQL(ctx context.Context, viewer *Viewer, id uint, database, table string) (string, error) {
	if table != "" {
		if err := dbValidateIdent(table); err != nil {
			return "", err
		}
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	name, args, env, err := dbBuildDumpCommand(srv, database, table)
	if err != nil {
		return "", err
	}
	stdout, stderr, runErr := s.run(ctx, env, name, args...)
	if runErr != nil {
		if detail := dbFilterStderr(stderr); detail != "" {
			return "", Errf(400, "MySQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return "", Errf(400, "MySQL 执行超时(30s)")
		}
		return "", Errf(400, "MySQL 执行失败: %v", runErr)
	}
	if len(stdout) > dbExportMaxBytes {
		return "", Errf(500, "导出内容过大")
	}
	return stdout, nil
}

// ImportSQL 导入 .sql:内容落临时文件(>64MB 400,defer 清理),经 stdin 通道执行。
func (s *DatabaseService) ImportSQL(ctx context.Context, viewer *Viewer, id uint, database string, src io.Reader) error {
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return err
	}
	f, cleanup, err := dbStageImport(src)
	if err != nil {
		return err
	}
	defer cleanup()
	name, args, env, err := dbBuildStdinCommand(srv, database)
	if err != nil {
		return err
	}
	_, stderr, runErr := s.runStdin(ctx, env, f, name, args...)
	if runErr != nil {
		if detail := dbFilterStderr(stderr); detail != "" {
			return Errf(400, "MySQL 执行失败: %s", detail)
		}
		if ctx.Err() != nil {
			return Errf(400, "MySQL 执行超时(30s)")
		}
		return Errf(400, "MySQL 执行失败: %v", runErr)
	}
	return nil
}

// ---------- 建表设计器(v0.8.1):共用校验与 SQL 生成 ----------

const (
	// dbCreateMaxColumns 单表字段数上限。
	dbCreateMaxColumns = 64
	// dbCreateMaxComment 表/列注释长度上限(字符)。
	dbCreateMaxComment = 500
)

var (
	// dbCreateLenRe 字段长度:空 或 ^\d{1,4}(,\d{1,4})?$。
	dbCreateLenRe = regexp.MustCompile(`^\d{1,4}(,\d{1,4})?$`)
	// dbCreateDefaultRe 默认值:至少 1 个可打印 ASCII(引号/反斜杠/分号另行拒绝)。
	dbCreateDefaultRe = regexp.MustCompile(`^[\x20-\x7E]+$`)
	// 三引擎类型白名单(比对前 ToUpper+TrimSpace;大小写不敏感,DOUBLE PRECISION 含空格)。
	dbCreateTypesMysql = dbCreateTypeSet(
		"TINYINT", "SMALLINT", "INT", "BIGINT", "DECIMAL", "FLOAT", "DOUBLE",
		"CHAR", "VARCHAR", "TEXT", "DATE", "DATETIME", "TIMESTAMP", "TIME",
		"BLOB", "JSON", "BOOLEAN")
	dbCreateTypesPg = dbCreateTypeSet(
		"SMALLINT", "INTEGER", "BIGINT", "DECIMAL", "NUMERIC", "REAL", "DOUBLE PRECISION",
		"CHAR", "VARCHAR", "TEXT", "DATE", "TIME", "TIMESTAMP", "TIMESTAMPTZ",
		"BOOLEAN", "JSON", "JSONB", "BYTEA", "SERIAL", "BIGSERIAL")
	dbCreateTypesSqlite = dbCreateTypeSet(
		"INTEGER", "REAL", "TEXT", "BLOB", "NUMERIC", "BOOLEAN", "DATE", "DATETIME")
)

// dbCreateTypeSet 构造类型白名单集合。
func dbCreateTypeSet(types ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(types))
	for _, t := range types {
		m[t] = struct{}{}
	}
	return m
}

// dbValidateCreateTable 建表载荷校验(三引擎共用,任何 CLI 调用之前完成):
// 表名/列名白名单、列名去重、列数 1..64、类型白名单(ToUpper+TrimSpace 比对)、
// 长度格式、默认值可打印 ASCII 且不含引号/反斜杠/分号(渲染原样注入)、
// 自增必须同时是主键、表/列注释 ≤500 字符。
func dbValidateCreateTable(req *DbCreateTableRequest, allowed map[string]struct{}) error {
	if err := dbValidateIdent(req.Name); err != nil {
		return err
	}
	if utf8.RuneCountInString(req.Comment) > dbCreateMaxComment {
		return Errf(400, "注释不能超过 %d 字符", dbCreateMaxComment)
	}
	if len(req.Columns) == 0 {
		return Errf(400, "至少需要 1 个字段")
	}
	if len(req.Columns) > dbCreateMaxColumns {
		return Errf(400, "字段数不能超过 %d", dbCreateMaxColumns)
	}
	seen := make(map[string]struct{}, len(req.Columns))
	for i := range req.Columns {
		c := &req.Columns[i]
		if err := dbValidateIdent(c.Name); err != nil {
			return err
		}
		if _, dup := seen[c.Name]; dup {
			return Errf(400, "字段名重复:%q", c.Name)
		}
		seen[c.Name] = struct{}{}
		if _, ok := allowed[strings.ToUpper(strings.TrimSpace(c.Type))]; !ok {
			return Errf(400, "不支持的字段类型:%q", strings.TrimSpace(c.Type))
		}
		if c.Length != "" && !dbCreateLenRe.MatchString(c.Length) {
			return Errf(400, "长度格式应为 20 或 10,2")
		}
		if c.Default != nil {
			if d := *c.Default; !dbCreateDefaultRe.MatchString(d) || strings.ContainsAny(d, "'\"\\;") {
				return Errf(400, "默认值仅支持可打印 ASCII,不能包含引号、反斜杠与分号")
			}
		}
		if c.AutoIncrement && !c.PrimaryKey {
			return Errf(400, "自增字段必须同时是主键")
		}
		if utf8.RuneCountInString(c.Comment) > dbCreateMaxComment {
			return Errf(400, "注释不能超过 %d 字符", dbCreateMaxComment)
		}
	}
	return nil
}

// dbCreateColType 列类型渲染:规范化大写类型 + 可选 (len) / (p,s)。
func dbCreateColType(c DbColumnSpec) string {
	t := strings.ToUpper(strings.TrimSpace(c.Type))
	if c.Length != "" {
		return t + "(" + c.Length + ")"
	}
	return t
}

// dbCreateNullClause NULL / NOT NULL 子句。
func dbCreateNullClause(nullable bool) string {
	if nullable {
		return " NULL"
	}
	return " NOT NULL"
}

// dbCreateDefaultClause DEFAULT 子句(默认值已过白名单,原样注入,不加引号;nil = 无)。
func dbCreateDefaultClause(c DbColumnSpec) string {
	if c.Default == nil {
		return ""
	}
	return " DEFAULT " + *c.Default
}

// dbCreateEscapeComment 注释文本 ' 加倍为 ”(表/列注释共用)。
func dbCreateEscapeComment(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// dbCreatePrimaryKeyClause PRIMARY KEY 子句(按列定义顺序;无主键列 → 空串省略)。
func dbCreatePrimaryKeyClause(cols []DbColumnSpec, quote func(string) string) string {
	var pk []string
	for _, c := range cols {
		if c.PrimaryKey {
			pk = append(pk, quote(c.Name))
		}
	}
	if len(pk) == 0 {
		return ""
	}
	return "PRIMARY KEY (" + strings.Join(pk, ", ") + ")"
}

// dbBuildCreateTableSQL MySQL 建表 SQL(单条):每列 反引号名 + TYPE[len] + NULL/NOT NULL
// + DEFAULT expr + AUTO_INCREMENT + COMMENT;有主键列才输出 PRIMARY KEY(列序);
// 表注释非空才输出 COMMENT='...'( ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 固定)。
func dbBuildCreateTableSQL(database string, req *DbCreateTableRequest) string {
	parts := make([]string, 0, len(req.Columns)+1)
	for _, c := range req.Columns {
		def := dbQuoteIdent(c.Name) + " " + dbCreateColType(c) +
			dbCreateNullClause(c.Nullable) + dbCreateDefaultClause(c)
		if c.AutoIncrement {
			def += " AUTO_INCREMENT"
		}
		if c.Comment != "" {
			def += " COMMENT '" + dbCreateEscapeComment(c.Comment) + "'"
		}
		parts = append(parts, def)
	}
	if pk := dbCreatePrimaryKeyClause(req.Columns, dbQuoteIdent); pk != "" {
		parts = append(parts, pk)
	}
	sql := fmt.Sprintf("CREATE TABLE %s.%s (%s) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4",
		dbQuoteIdent(database), dbQuoteIdent(req.Name), strings.Join(parts, ", "))
	if req.Comment != "" {
		sql += " COMMENT='" + dbCreateEscapeComment(req.Comment) + "'"
	}
	return sql
}

// ---------- MySQL:新建表 / 删除表 / 清空表(v0.8.1) ----------

// CreateTableFor 新建表:载荷校验先于任何 CLI 调用;SQL 服务端拼装,单条 -e 定库执行。
// 成功返回执行的建表 SQL 原文;失败返回 ("", err)。
func (s *DatabaseService) CreateTableFor(ctx context.Context, viewer *Viewer, id uint, database string, req *DbCreateTableRequest) (string, error) {
	if err := dbValidateCreateTable(req, dbCreateTypesMysql); err != nil {
		return "", err
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	sql := dbBuildCreateTableSQL(database, req)
	if _, err := s.dbRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// DropTableFor 删除表(DROP TABLE;表不存在沿 stderr→400)。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *DatabaseService) DropTableFor(ctx context.Context, viewer *Viewer, id uint, database, table string) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("DROP TABLE %s.%s", dbQuoteIdent(database), dbQuoteIdent(table))
	if _, err := s.dbRunSQLDB(ctx, srv, database, sql); err != nil {
		return "", err
	}
	return sql, nil
}

// TruncateTableFor 清空表:先 COUNT(*) 取行数(表不存在沿 stderr→400;解析失败 → -1 未知),
// 再 TRUNCATE TABLE;返回清空前行数供「已清空 N 行」文案与执行的 TRUNCATE SQL 原文。
func (s *DatabaseService) TruncateTableFor(ctx context.Context, viewer *Viewer, id uint, database, table string) (int64, string, error) {
	if err := dbValidateIdent(table); err != nil {
		return 0, "", err
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return 0, "", err
	}
	rows, err := s.dbRunSQLDB(ctx, srv, database,
		fmt.Sprintf("SELECT COUNT(*) FROM %s.%s", dbQuoteIdent(database), dbQuoteIdent(table)))
	if err != nil {
		return 0, "", err
	}
	n := int64(-1)
	if len(rows) > 0 && len(rows[0]) > 0 {
		if v, perr := strconv.ParseInt(strings.TrimSpace(rows[0][0]), 10, 64); perr == nil {
			n = v
		}
	}
	sql := fmt.Sprintf("TRUNCATE TABLE %s.%s", dbQuoteIdent(database), dbQuoteIdent(table))
	if _, err := s.dbRunSQLDB(ctx, srv, database, sql); err != nil {
		return 0, "", err
	}
	return n, sql, nil
}

// ---------- 条件查询(可视化搜索,MySQL/PG 共用构件) ----------

// DbQueryCondition 单个查询条件(column/operator 白名单校验在拼装层)。
type DbQueryCondition struct {
	Column   string `json:"column"`
	Operator string `json:"operator"`
	Value    any    `json:"value"`
}

// DbQueryRequest 条件查询请求(conditions 为空或全被跳过 = 无 WHERE 全表查询)。
type DbQueryRequest struct {
	Conditions []DbQueryCondition `json:"conditions"`
	Page       int                `json:"page"`
	PageSize   int                `json:"pageSize"`
}

// DbTableQueryResult 条件查询结果(sql 为值内联渲染后的实际数据查询语句,不含 COUNT,供前端复制;
// 命名避开 database.go 的 SQL 控制台载荷 DbQueryResult,JSON 契约与 SQLite 版一致)。
type DbTableQueryResult struct {
	SQL      string   `json:"sql"`
	Columns  []string `json:"columns"`
	Total    int64    `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"pageSize"`
	Rows     [][]any  `json:"rows"`
}

// dbQueryValueText 条件值 → 文本(value 一律按文本字面量处理;null → 空串走跳过规则)。
func dbQueryValueText(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case bool:
		if x {
			return "true", nil
		}
		return "false", nil
	default:
		return "", Errf(400, "不支持的值类型: %T", v)
	}
}

// dbQueryLiteral 文本 → SQL 字符串字面量(单引号加倍,MySQL/PG 均按标准 SQL 转义)。
func dbQueryLiteral(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

// dbQueryPageParams 条件查询分页参数:page 从 1(缺省/小于 1 归一为 1);pageSize 缺省 20
// (0 视为缺省),负数 → 400,上限 200(超限截为 200)。
func dbQueryPageParams(page, pageSize int) (int, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize == 0 {
		pageSize = 20
	}
	if pageSize < 1 {
		return 0, 0, Errf(400, "pageSize 须为正整数")
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize, nil
}

// dbQueryLikeOperand like 族左侧操作数:PG 模式下非字符列(类型不含 char/text 子串)
// 渲染 "col"::text 强转,否则 PG 报 operator 不存在;MySQL 隐式转换,恒为列名本身。
func dbQueryLikeOperand(name, colType string, quote func(string) string, pgLikeCast bool) string {
	id := quote(name)
	if !pgLikeCast {
		return id
	}
	if t := strings.ToLower(colType); strings.Contains(t, "char") || strings.Contains(t, "text") {
		return id
	}
	return id + "::text"
}

// dbQueryWhere 条件列表 → WHERE 片段(恒 AND;空值条件跳过;全跳过 → 空串=无 WHERE)。
// column 对照表结构列白名单(防注入),operator 白名单 switch,null/notNull 忽略 value;
// pgLikeCast=true 时 PG 对非字符列的 like 族左侧加 ::text 强转。
func dbQueryWhere(conds []DbQueryCondition, columns []DbColumnInfo, quote func(string) string, pgLikeCast bool) (string, error) {
	byName := make(map[string]DbColumnInfo, len(columns))
	for _, c := range columns {
		byName[c.Name] = c
	}
	parts := make([]string, 0, len(conds))
	for _, cond := range conds {
		col, ok := byName[cond.Column]
		if !ok {
			return "", Errf(400, "列不在表内: %q", cond.Column)
		}
		id := quote(cond.Column)
		switch cond.Operator {
		case "null":
			parts = append(parts, id+" IS NULL")
		case "notNull":
			parts = append(parts, id+" IS NOT NULL")
		case "in":
			text, err := dbQueryValueText(cond.Value)
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(text) == "" {
				continue // 空值条件跳过
			}
			lits := make([]string, 0)
			for _, item := range strings.Split(text, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				lits = append(lits, dbQueryLiteral(item))
			}
			if len(lits) == 0 {
				return "", Errf(400, "in 条件按逗号拆分后为空: %q", text)
			}
			parts = append(parts, id+" IN ("+strings.Join(lits, ", ")+")")
		case "like", "contains", "startsWith", "endsWith":
			text, err := dbQueryValueText(cond.Value)
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(text) == "" {
				continue
			}
			like := dbQueryLikeOperand(cond.Column, col.Type, quote, pgLikeCast)
			esc := strings.ReplaceAll(text, "'", "''")
			switch cond.Operator {
			case "like":
				parts = append(parts, like+" LIKE '"+esc+"'")
			case "contains":
				parts = append(parts, like+" LIKE '%"+esc+"%'")
			case "startsWith":
				parts = append(parts, like+" LIKE '"+esc+"%'")
			case "endsWith":
				parts = append(parts, like+" LIKE '%"+esc+"'")
			}
		case "eq", "ne", "gt", "ge", "lt", "le":
			text, err := dbQueryValueText(cond.Value)
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(text) == "" {
				continue
			}
			var op string
			switch cond.Operator {
			case "eq":
				op = "="
			case "ne":
				op = "<>"
			case "gt":
				op = ">"
			case "ge":
				op = ">="
			case "lt":
				op = "<"
			case "le":
				op = "<="
			}
			parts = append(parts, id+" "+op+" "+dbQueryLiteral(text))
		default:
			return "", Errf(400, "不支持的操作符: %q", cond.Operator)
		}
	}
	return strings.Join(parts, " AND "), nil
}

// ---------- MySQL:条件查询(可视化搜索) ----------

// QueryTableFor 可视化条件查询:结构取列白名单 → 条件拼 WHERE(恒 AND,值按文本字面量内联,
// MySQL 隐式类型转换兜底)→ COUNT 单查 total + JSON_ARRAY 分页数据。默认排序走主键 ASC
// (无主键无 ORDER BY,不用 rowid);sql 回显实际执行的数据查询语句(不含 COUNT)。
func (s *DatabaseService) QueryTableFor(ctx context.Context, viewer *Viewer, id uint, database, table string, req *DbQueryRequest) (*DbTableQueryResult, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	srv, err := s.dbTablesAccess(viewer, id, database)
	if err != nil {
		return nil, err
	}
	st, err := s.dbTableStructure(ctx, srv, database, table)
	if err != nil {
		return nil, err
	}
	columns := dbColumnNames(st)
	page, pageSize, err := dbQueryPageParams(req.Page, req.PageSize)
	if err != nil {
		return nil, err
	}
	where, err := dbQueryWhere(req.Conditions, st.Columns, dbQuoteIdent, false)
	if err != nil {
		return nil, err
	}
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM %s.%s", dbQuoteIdent(database), dbQuoteIdent(table))
	if where != "" {
		countSQL += " WHERE " + where
	}
	countRows, err := s.dbRunSQLDB(ctx, srv, database, countSQL)
	if err != nil {
		return nil, err
	}
	var total int64
	if len(countRows) > 0 && len(countRows[0]) > 0 {
		total, _ = strconv.ParseInt(strings.TrimSpace(countRows[0][0]), 10, 64)
	}
	sel := make([]string, len(columns))
	for i, c := range columns {
		sel[i] = dbQuoteIdent(c)
	}
	sql := fmt.Sprintf("SELECT JSON_ARRAY(%s) FROM %s.%s", strings.Join(sel, ", "),
		dbQuoteIdent(database), dbQuoteIdent(table))
	if where != "" {
		sql += " WHERE " + where
	}
	if ob := dbOrderByClause("", "", st.PrimaryKey, dbQuoteIdent); ob != "" {
		sql += " " + ob
	}
	sql += fmt.Sprintf(" LIMIT %d OFFSET %d", pageSize, (page-1)*pageSize)
	rows, err := s.dbRunSQLDB(ctx, srv, database, sql)
	if err != nil {
		return nil, err
	}
	data, err := dbParseJSONArrayLines(rows)
	if err != nil {
		return nil, err
	}
	return &DbTableQueryResult{SQL: sql, Columns: columns, Total: total, Page: page, PageSize: pageSize, Rows: data}, nil
}
