// SQLite 表级管理(v0.8):表结构/分页数据/行级增改删/导出导入。
// 结构与行写走普通 -csv 通道;数据浏览走 sqlite3 -json(需 sqlite3 ≥ 3.33,面板环境 3.40 实测通过);
// 导出走 .dump,导入走 stdin。契约见 docs/api/database-sqlite.md「表级管理」;
// 共用构件(载荷/白名单/分页/值字面量/stdin 执行器)在 database_tables.go。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// dbSqliteRaw 执行一次 sqlite3 命令返回原始 stdout(不做 CSV 解析;-json/.dump 通道用):
// 错误映射与 dbSqliteCLI 一致(stderr 首行 → 400;超时 → 400;未装 sqlite3 → 500)。
func (s *SqliteService) dbSqliteRaw(ctx context.Context, args []string) (string, error) {
	if _, err := dbSqliteLookPath("sqlite3"); err != nil {
		return "", Errf(500, "面板服务器未安装 sqlite3,请先在「系统软件商店」安装 SQLite3 或执行 apt-get install sqlite3 / dnf install sqlite")
	}
	stdout, stderr, runErr := s.run(ctx, nil, "sqlite3", args...)
	if runErr != nil || strings.TrimSpace(stderr) != "" {
		if line := dbSqliteStderrFirstLine(stderr); line != "" {
			return "", Errf(400, "SQLite 执行失败: %s", line)
		}
		if ctx.Err() != nil {
			return "", Errf(400, "SQLite 执行超时(30s)")
		}
		if runErr != nil {
			return "", Errf(400, "SQLite 执行失败: %v", runErr)
		}
	}
	return stdout, nil
}

// sqliteTableStructure 表结构(pragma_table_info + sqlite_master;归属校验在调用方)。
// dflt_value 输出已带引号文本,直存 *string(NULL → nil);pk>0 → Key="PRI",
// 主键列按 pk 值(序号)排序。
func (s *SqliteService) sqliteTableStructure(ctx context.Context, path, table string) (*DbTableStructure, error) {
	sql := fmt.Sprintf(`SELECT name,type,"notnull",dflt_value,pk FROM pragma_table_info('%s')`, table)
	rows, err := s.dbSqliteCLI(ctx, []string{"-csv", path, sql})
	if err != nil {
		return nil, err
	}
	st := &DbTableStructure{Columns: []DbColumnInfo{}, Indexes: []DbIndexInfo{}, PrimaryKey: []string{}}
	type pkCol struct {
		name string
		pos  int
	}
	var pks []pkCol
	for _, r := range rows {
		if len(r) < 5 {
			continue
		}
		col := DbColumnInfo{
			Name:     r[0],
			Type:     r[1],
			Nullable: strings.TrimSpace(r[2]) == "0",
		}
		if pos, perr := strconv.Atoi(strings.TrimSpace(r[4])); perr == nil && pos > 0 {
			col.Key = "PRI"
			pks = append(pks, pkCol{name: col.Name, pos: pos})
		}
		if def := r[3]; def != "" {
			col.Default = &def // CSV 空字段 = 无默认 → nil;非空为 SQL 文本(含引号)
		}
		st.Columns = append(st.Columns, col)
	}
	sort.Slice(pks, func(i, j int) bool { return pks[i].pos < pks[j].pos })
	for _, p := range pks {
		st.PrimaryKey = append(st.PrimaryKey, p.name)
	}
	idxSQL := fmt.Sprintf(`SELECT name,sql FROM sqlite_master WHERE type='index' AND tbl_name='%s'`, table)
	idxRows, err := s.dbSqliteCLI(ctx, []string{"-csv", path, idxSQL})
	if err != nil {
		return nil, err
	}
	for _, r := range idxRows {
		if len(r) < 2 {
			continue
		}
		def := r[1] // 自动索引 sql 为 NULL → CSV 空字段 → 空串
		st.Indexes = append(st.Indexes, DbIndexInfo{
			Name:       r[0],
			Unique:     strings.Contains(strings.ToUpper(def), "CREATE UNIQUE"),
			Columns:    []string{},
			Definition: def,
		})
	}
	return st, nil
}

// TableStructureFor 表结构(归属沿 GetFile 现口径)。
func (s *SqliteService) TableStructureFor(ctx context.Context, viewer *Viewer, id uint, table string) (*DbTableStructure, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return nil, err
	}
	return s.sqliteTableStructure(ctx, s.Path(rec.Name), table)
}

// TableRowsFor 分页浏览:结构(普通通道)→ COUNT(普通通道)→ sqlite3 -json 行查询,
// stdout 为 JSON 数组,按结构列序取值。
func (s *SqliteService) TableRowsFor(ctx context.Context, viewer *Viewer, id uint, table, pageStr, pageSizeStr, sort, order string) (*DbRowsPage, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	if err := dbPrecheckSort(sort, order); err != nil {
		return nil, err
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return nil, err
	}
	path := s.Path(rec.Name)
	st, err := s.sqliteTableStructure(ctx, path, table)
	if err != nil {
		return nil, err
	}
	columns := dbColumnNames(st)
	page, pageSize, sortCol, orderDir, err := dbRowsPageParams(pageStr, pageSizeStr, sort, order, columns)
	if err != nil {
		return nil, err
	}
	countRows, err := s.dbSqliteCLI(ctx, []string{"-csv", path,
		fmt.Sprintf("SELECT COUNT(*) FROM %s", dbQuoteIdent(table))})
	if err != nil {
		return nil, err
	}
	var total int64
	if len(countRows) > 0 && len(countRows[0]) > 0 {
		total, _ = strconv.ParseInt(strings.TrimSpace(countRows[0][0]), 10, 64)
	}
	sql := fmt.Sprintf("SELECT * FROM %s", dbQuoteIdent(table))
	if ob := dbOrderByClause(sortCol, orderDir, st.PrimaryKey, dbQuoteIdent); ob != "" {
		sql += " " + ob
	}
	sql += fmt.Sprintf(" LIMIT %d OFFSET %d", pageSize, (page-1)*pageSize)
	stdout, err := s.dbSqliteRaw(ctx, []string{"-json", path, sql})
	if err != nil {
		return nil, err
	}
	data := make([][]any, 0)
	if strings.TrimSpace(stdout) != "" {
		var maps []map[string]any
		if err := json.Unmarshal([]byte(stdout), &maps); err != nil {
			return nil, Errf(400, "行数据解析失败: %v", err)
		}
		data = make([][]any, 0, len(maps))
		for _, m := range maps {
			row := make([]any, len(columns))
			for i, c := range columns {
				row[i] = m[c] // 缺失列 → nil
			}
			data = append(data, row)
		}
	}
	return &DbRowsPage{Total: total, Page: page, PageSize: pageSize, Columns: columns, Rows: data}, nil
}

// InsertRow 插入行(空 values 400;列键白名单;SQL 服务端拼装;普通 -csv 通道)。
// 成功返回执行的 SQL 原文(与传给 CLI 的字符串逐字一致);失败返回 ("", err)。
func (s *SqliteService) InsertRow(ctx context.Context, viewer *Viewer, id uint, table string, values map[string]any) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	if len(values) == 0 {
		return "", Errf(400, "values 不能为空")
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return "", err
	}
	cols, lits, err := dbInsertParts(values, dbQuoteIdent)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", dbQuoteIdent(table), cols, lits)
	if _, err := s.dbSqliteCLI(ctx, []string{"-csv", s.Path(rec.Name), sql}); err != nil {
		return "", err
	}
	return sql, nil
}

// UpdateRow 更新行:pk/values 键白名单先于任何 CLI 调用;再查结构做主键门禁,最后拼装 UPDATE。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *SqliteService) UpdateRow(ctx context.Context, viewer *Viewer, id uint, table string, pk, values map[string]any) (string, error) {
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
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return "", err
	}
	path := s.Path(rec.Name)
	st, err := s.sqliteTableStructure(ctx, path, table)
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
	sql := fmt.Sprintf("UPDATE %s SET %s WHERE %s", dbQuoteIdent(table), setClause, where)
	if _, err := s.dbSqliteCLI(ctx, []string{"-csv", path, sql}); err != nil {
		return "", err
	}
	return sql, nil
}

// DeleteRow 删除行(pk 键白名单先于任何 CLI 调用;主键门禁同 UpdateRow)。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *SqliteService) DeleteRow(ctx context.Context, viewer *Viewer, id uint, table string, pk map[string]any) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	if _, err := dbSortedKeys(pk); err != nil {
		return "", err
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return "", err
	}
	path := s.Path(rec.Name)
	st, err := s.sqliteTableStructure(ctx, path, table)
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
	sql := fmt.Sprintf("DELETE FROM %s WHERE %s", dbQuoteIdent(table), where)
	if _, err := s.dbSqliteCLI(ctx, []string{"-csv", path, sql}); err != nil {
		return "", err
	}
	return sql, nil
}

// ExportSQL 导出 .sql(sqlite3 -batch <path> .dump[ <table>]);超 64MB → 500「导出内容过大」。
func (s *SqliteService) ExportSQL(ctx context.Context, viewer *Viewer, id uint, table string) (string, error) {
	if table != "" {
		if err := dbValidateIdent(table); err != nil {
			return "", err
		}
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return "", err
	}
	// 表名须与 .dump 同参数(dot-command 的参数不能拆成独立 argv,否则被当 SQL 执行)
	dot := ".dump"
	if table != "" {
		dot += " " + table
	}
	args := []string{"-batch", s.Path(rec.Name), dot}
	stdout, err := s.dbSqliteRaw(ctx, args)
	if err != nil {
		return "", err
	}
	if len(stdout) > dbExportMaxBytes {
		return "", Errf(500, "导出内容过大")
	}
	return stdout, nil
}

// ImportSQL 导入 .sql:内容落临时文件(>64MB 400,defer 清理),经 stdin 通道执行。
func (s *SqliteService) ImportSQL(ctx context.Context, viewer *Viewer, id uint, src io.Reader) error {
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return err
	}
	if _, err := dbSqliteLookPath("sqlite3"); err != nil {
		return Errf(500, "面板服务器未安装 sqlite3,请先在「系统软件商店」安装 SQLite3 或执行 apt-get install sqlite3 / dnf install sqlite")
	}
	f, cleanup, err := dbStageImport(src)
	if err != nil {
		return err
	}
	defer cleanup()
	_, stderr, runErr := s.runStdin(ctx, nil, f, "sqlite3", s.Path(rec.Name))
	if runErr != nil {
		if line := dbSqliteStderrFirstLine(stderr); line != "" {
			return Errf(400, "SQLite 执行失败: %s", line)
		}
		if ctx.Err() != nil {
			return Errf(400, "SQLite 执行超时(30s)")
		}
		return Errf(400, "SQLite 执行失败: %v", runErr)
	}
	return nil
}

// ---------- 新建表 / 删除表 / 清空表(v0.8.1) ----------

// sqliteQuoteIdent 双引号包裹标识符(建表 DDL 冻结模板用标准双引号;内嵌 " 翻倍,双保险)。
func sqliteQuoteIdent(v string) string {
	return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
}

// sqliteBuildCreateTableSQL 建表 SQL(单条):自增列必须同时是唯一主键列,满足时该列渲染为
// "id" INTEGER PRIMARY KEY AUTOINCREMENT(忽略 Type/Length)且不再进 PRIMARY KEY 子句;
// 其余列 双引号名 + TYPE[len] + NULL/NOT NULL + DEFAULT;剩余主键列 ≥1 才输出 PRIMARY KEY;
// 注释忽略(sqlite 无 COMMENT)。
func sqliteBuildCreateTableSQL(req *DbCreateTableRequest) (string, error) {
	pkCount := 0
	for _, c := range req.Columns {
		if c.PrimaryKey {
			pkCount++
		}
	}
	for _, c := range req.Columns {
		if c.AutoIncrement && pkCount != 1 {
			return "", Errf(400, "SQLite 自增列必须是唯一主键列")
		}
	}
	parts := make([]string, 0, len(req.Columns)+1)
	for _, c := range req.Columns {
		if c.AutoIncrement {
			parts = append(parts, sqliteQuoteIdent(c.Name)+" INTEGER PRIMARY KEY AUTOINCREMENT")
			continue
		}
		parts = append(parts, sqliteQuoteIdent(c.Name)+" "+dbCreateColType(c)+
			dbCreateNullClause(c.Nullable)+dbCreateDefaultClause(c))
	}
	// 剩余主键列(排除自增列;自增列已内联 PRIMARY KEY AUTOINCREMENT)≥1 才输出子句
	var rest []string
	for _, c := range req.Columns {
		if c.PrimaryKey && !c.AutoIncrement {
			rest = append(rest, sqliteQuoteIdent(c.Name))
		}
	}
	if len(rest) > 0 {
		parts = append(parts, "PRIMARY KEY ("+strings.Join(rest, ", ")+")")
	}
	return fmt.Sprintf("CREATE TABLE %s (%s)", sqliteQuoteIdent(req.Name), strings.Join(parts, ", ")), nil
}

// CreateTableFor 新建表:载荷校验(含 sqlite 自增唯一主键列约束)先于任何 CLI 调用;
// SQL 单条经 dbSqliteRaw 执行。成功返回执行的建表 SQL 原文;失败返回 ("", err)。
func (s *SqliteService) CreateTableFor(ctx context.Context, viewer *Viewer, id uint, req *DbCreateTableRequest) (string, error) {
	if err := dbValidateCreateTable(req, dbCreateTypesSqlite); err != nil {
		return "", err
	}
	sql, err := sqliteBuildCreateTableSQL(req)
	if err != nil {
		return "", err
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return "", err
	}
	if _, err := s.dbSqliteRaw(ctx, []string{s.Path(rec.Name), sql}); err != nil {
		return "", err
	}
	return sql, nil
}

// DropTableFor 删除表(DROP TABLE;表不存在沿 stderr→400)。
// 成功返回执行的 SQL 原文;失败返回 ("", err)。
func (s *SqliteService) DropTableFor(ctx context.Context, viewer *Viewer, id uint, table string) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("DROP TABLE %s", sqliteQuoteIdent(table))
	if _, err := s.dbSqliteRaw(ctx, []string{s.Path(rec.Name), sql}); err != nil {
		return "", err
	}
	return sql, nil
}

// TruncateTableFor 清空表:SQLite 无 TRUNCATE,等价 DELETE FROM(表不存在沿 stderr→400)。
// 行数不做预查(文案固定「已清空」)。成功返回执行的 DELETE SQL 原文;失败返回 ("", err)。
func (s *SqliteService) TruncateTableFor(ctx context.Context, viewer *Viewer, id uint, table string) (string, error) {
	if err := dbValidateIdent(table); err != nil {
		return "", err
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return "", err
	}
	sql := fmt.Sprintf("DELETE FROM %s", sqliteQuoteIdent(table))
	if _, err := s.dbSqliteRaw(ctx, []string{s.Path(rec.Name), sql}); err != nil {
		return "", err
	}
	return sql, nil
}

// ---------- 条件查询(可视化搜索) ----------

// SqliteQueryCondition 单个查询条件(column/operator 白名单校验在拼装层)。
type SqliteQueryCondition struct {
	Column   string `json:"column"`
	Operator string `json:"operator"`
	Value    any    `json:"value"`
}

// SqliteQueryRequest 条件查询请求(conditions 为空或全被跳过 = 无 WHERE 全表查询)。
type SqliteQueryRequest struct {
	Conditions []SqliteQueryCondition `json:"conditions"`
	Page       int                    `json:"page"`
	PageSize   int                    `json:"pageSize"`
}

// SqliteQueryResult 条件查询结果(sql 为值内联渲染后的实际执行语句,供前端复制)。
type SqliteQueryResult struct {
	SQL      string   `json:"sql"`
	Columns  []string `json:"columns"`
	Total    int64    `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"pageSize"`
	Rows     [][]any  `json:"rows"`
}

// sqliteQueryValueText 条件值 → 文本(value 一律按文本字面量处理;null → 空串走跳过规则)。
func sqliteQueryValueText(v any) (string, error) {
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

// sqliteQueryLiteral 文本 → SQLite 字符串字面量(单引号加倍,标准 SQLite 转义)。
func sqliteQueryLiteral(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

// sqliteQueryWhere 条件列表 → WHERE 片段(恒 AND;空值条件跳过;全跳过 → 空串=无 WHERE)。
// column 对照表结构列白名单(防注入),operator 白名单 switch,null/notNull 忽略 value。
func sqliteQueryWhere(conds []SqliteQueryCondition, columns []string) (string, error) {
	whitelist := make(map[string]bool, len(columns))
	for _, c := range columns {
		whitelist[c] = true
	}
	parts := make([]string, 0, len(conds))
	for _, cond := range conds {
		if !whitelist[cond.Column] {
			return "", Errf(400, "列不在表内: %q", cond.Column)
		}
		col := sqliteQuoteIdent(cond.Column)
		switch cond.Operator {
		case "null":
			parts = append(parts, col+" IS NULL")
		case "notNull":
			parts = append(parts, col+" IS NOT NULL")
		case "in":
			text, err := sqliteQueryValueText(cond.Value)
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
				lits = append(lits, sqliteQueryLiteral(item))
			}
			if len(lits) == 0 {
				return "", Errf(400, "in 条件按逗号拆分后为空: %q", text)
			}
			parts = append(parts, col+" IN ("+strings.Join(lits, ", ")+")")
		case "like", "contains", "startsWith", "endsWith":
			text, err := sqliteQueryValueText(cond.Value)
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(text) == "" {
				continue
			}
			esc := strings.ReplaceAll(text, "'", "''")
			switch cond.Operator {
			case "like":
				parts = append(parts, col+" LIKE '"+esc+"'")
			case "contains":
				parts = append(parts, col+" LIKE '%"+esc+"%'")
			case "startsWith":
				parts = append(parts, col+" LIKE '"+esc+"%'")
			case "endsWith":
				parts = append(parts, col+" LIKE '%"+esc+"'")
			}
		case "eq", "ne", "gt", "ge", "lt", "le":
			text, err := sqliteQueryValueText(cond.Value)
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
			parts = append(parts, col+" "+op+" "+sqliteQueryLiteral(text))
		default:
			return "", Errf(400, "不支持的操作符: %q", cond.Operator)
		}
	}
	return strings.Join(parts, " AND "), nil
}

// sqliteQueryPageParams 查询分页参数:page 从 1(缺省/小于 1 归一为 1);pageSize 缺省 20
// (0 视为缺省),负数 → 400,上限 200(超限截为 200)。
func sqliteQueryPageParams(page, pageSize int) (int, int, error) {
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

// QueryTableFor 可视化条件查询:结构取列白名单 → 条件拼 WHERE(恒 AND,值内联转义)→
// COUNT(-csv 通道)+ 分页数据(-json 通道)。默认 ORDER BY rowid;执行报错且错误信息含
// rowid(WITHOUT ROWID 表)时去掉 ORDER BY 重试一次,sql 同步为重试版本。
func (s *SqliteService) QueryTableFor(ctx context.Context, viewer *Viewer, id uint, table string, req *SqliteQueryRequest) (*SqliteQueryResult, error) {
	if err := dbValidateIdent(table); err != nil {
		return nil, err
	}
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return nil, err
	}
	path := s.Path(rec.Name)
	st, err := s.sqliteTableStructure(ctx, path, table)
	if err != nil {
		return nil, err
	}
	columns := dbColumnNames(st)
	page, pageSize, err := sqliteQueryPageParams(req.Page, req.PageSize)
	if err != nil {
		return nil, err
	}
	where, err := sqliteQueryWhere(req.Conditions, columns)
	if err != nil {
		return nil, err
	}
	quoted := sqliteQuoteIdent(table)
	selectPart := "SELECT * FROM " + quoted
	if where != "" {
		selectPart += " WHERE " + where
	}
	countSQL := "SELECT COUNT(*) FROM " + quoted
	if where != "" {
		countSQL += " WHERE " + where
	}
	countRows, err := s.dbSqliteCLI(ctx, []string{"-csv", path, countSQL})
	if err != nil {
		return nil, err
	}
	var total int64
	if len(countRows) > 0 && len(countRows[0]) > 0 {
		total, _ = strconv.ParseInt(strings.TrimSpace(countRows[0][0]), 10, 64)
	}
	sql := selectPart + fmt.Sprintf(" ORDER BY rowid LIMIT %d OFFSET %d", pageSize, (page-1)*pageSize)
	stdout, err := s.dbSqliteRaw(ctx, []string{"-json", path, sql})
	if err != nil {
		if !strings.Contains(err.Error(), "rowid") {
			return nil, err
		}
		// WITHOUT ROWID 表:去掉 ORDER BY 重试一次,sql 同步为重试版本
		sql = selectPart + fmt.Sprintf(" LIMIT %d OFFSET %d", pageSize, (page-1)*pageSize)
		if stdout, err = s.dbSqliteRaw(ctx, []string{"-json", path, sql}); err != nil {
			return nil, err
		}
	}
	rows := make([][]any, 0)
	if strings.TrimSpace(stdout) != "" {
		var maps []map[string]any
		if err := json.Unmarshal([]byte(stdout), &maps); err != nil {
			return nil, Errf(400, "行数据解析失败: %v", err)
		}
		rows = make([][]any, 0, len(maps))
		for _, m := range maps {
			row := make([]any, len(columns))
			for i, c := range columns {
				row[i] = m[c] // 缺失列 → nil
			}
			rows = append(rows, row)
		}
	}
	return &SqliteQueryResult{SQL: sql, Columns: columns, Total: total, Page: page, PageSize: pageSize, Rows: rows}, nil
}
