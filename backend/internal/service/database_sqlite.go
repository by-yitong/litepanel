// SQLite 管理(v0.8):文件库 <DataDir>/sqlite/<name>.db,经宿主机 sqlite3 CLI 执行,
// 契约见 docs/api/database-sqlite.md。同包并行开发:本文件包级符号一律 dbSqlite 前缀。
package service

import (
	"context"
	"encoding/csv"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// dbSqliteLookPath 探测宿主机 sqlite3(包级变量,测试可注入;模式同 dbMysqlLookPath)。
var dbSqliteLookPath = exec.LookPath

// 内部查询 SQL:表数统计与表清单。
// dbSqliteListTablesSQL 单条 SQL 汇总表名+列数,依赖表值函数 pragma_table_info(sqlite3 >= 3.16,
// 2017 年起各发行版均满足);更旧的 sqlite3 会经 stderr 报错返回 400,不做两步退化。
const (
	dbSqliteCountTablesSQL = `SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%';`
	dbSqliteListTablesSQL  = `SELECT m.name, count(p.cid) FROM sqlite_master m LEFT JOIN pragma_table_info(m.name) p ON 1=1 GROUP BY m.name HAVING m.type='table' AND m.name NOT LIKE 'sqlite_%';`
)

// dbSqliteMissing 列表页取不到磁盘大小/表数时的占位值(-1,文件缺失或查询失败)。
const dbSqliteMissing = -1

// SqliteService SQLite 文件库管理:建/删/表清单/控制台/VACUUM + 表级管理(v0.8)。
type SqliteService struct {
	DB       *gorm.DB
	run      dbExecFn
	runStdin dbStdinExecFn // stdin 执行器(表级导入;database_tables.go)
	dir      string        // sqlite 文件库基目录 <DataDir>/sqlite
}

// NewSqliteService 构造服务(生产环境注入真实命令执行)。
func NewSqliteService(db *gorm.DB, cfg *config.Config) *SqliteService {
	return &SqliteService{DB: db, run: dbRealExec, runStdin: dbRealStdinExec, dir: filepath.Join(cfg.DataDir, "sqlite")}
}

// Path 文件库绝对路径(按名字推导)。
func (s *SqliteService) Path(name string) string {
	return filepath.Join(s.dir, name+".db")
}

// ---------- 载荷类型 ----------

// SqliteFileInfo 文件库列表条目(磁盘文件缺失或统计失败时 sizeBytes/tables 为 -1)。
type SqliteFileInfo struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	SizeBytes int64     `json:"sizeBytes"`
	Tables    int       `json:"tables"`
	OwnerID   uint      `json:"ownerId"`
	OwnerName string    `json:"ownerName"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// SqliteTableInfo 表清单条目。
type SqliteTableInfo struct {
	Name    string `json:"name"`
	Columns int    `json:"columns"`
}

// ---------- 校验与 CSV 解析 ----------

// dbSqliteValidateName 文件库名白名单 ^[A-Za-z0-9_]+$、长度 1-64(与模型列宽一致)。
func dbSqliteValidateName(name string) error {
	if name == "" || len(name) > 64 || !dbIdentRe.MatchString(name) {
		return Errf(400, "文件库名只允许 1-64 个字母、数字、下划线:%q", name)
	}
	return nil
}

// dbSqliteParseCSV 解析 sqlite3 -csv 输出为二维数组(RFC 4180:字段含逗号/引号/换行时
// 双引号包裹、内嵌引号翻倍,行尾 \r\n);空输出返回 nil。
func dbSqliteParseCSV(stdout string) ([][]string, error) {
	if strings.TrimSpace(stdout) == "" {
		return nil, nil
	}
	r := csv.NewReader(strings.NewReader(stdout))
	r.FieldsPerRecord = -1 // 各行字段数不一致时宽容处理
	rows, err := r.ReadAll()
	if err != nil {
		return nil, Errf(400, "SQLite 输出解析失败: %v", err)
	}
	return rows, nil
}

// dbSqliteStderrFirstLine 取 stderr 首个非空行(错误信息只保留第一行)。
func dbSqliteStderrFirstLine(stderr string) string {
	for _, line := range strings.Split(stderr, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// ---------- 命令执行 ----------

// dbSqliteCLI 执行一次 sqlite3 命令并解析 CSV 输出(sqlite 不需要附加环境变量,env 恒 nil):
// 宿主机未装 sqlite3 → 500;stderr 非空或执行失败 → 400(stderr 首行);ctx 超时 → 400 超时。
func (s *SqliteService) dbSqliteCLI(ctx context.Context, args []string) ([][]string, error) {
	if _, err := dbSqliteLookPath("sqlite3"); err != nil {
		return nil, Errf(500, "面板服务器未安装 sqlite3,请先在「系统软件商店」安装 SQLite3 或执行 apt-get install sqlite3 / dnf install sqlite")
	}
	stdout, stderr, runErr := s.run(ctx, nil, "sqlite3", args...)
	if runErr != nil || strings.TrimSpace(stderr) != "" {
		if line := dbSqliteStderrFirstLine(stderr); line != "" {
			return nil, Errf(400, "SQLite 执行失败: %s", line)
		}
		if ctx.Err() != nil {
			return nil, Errf(400, "SQLite 执行超时(30s)")
		}
		if runErr != nil {
			return nil, Errf(400, "SQLite 执行失败: %v", runErr)
		}
	}
	return dbSqliteParseCSV(stdout)
}

// ---------- 归属 ----------

// GetFile 取文件库记录并做归属判定(他人资源与不存在同文案 404,仿 MySQL 库归属)。
func (s *SqliteService) GetFile(viewer *Viewer, id uint) (*model.DbSqlite, error) {
	var rec model.DbSqlite
	if err := s.DB.First(&rec, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Errf(404, "文件库不存在或无权访问")
		}
		return nil, Errf(500, "查询文件库失败: %v", err)
	}
	if !canAccess(viewer, rec.UserID) {
		return nil, Errf(404, "文件库不存在或无权访问")
	}
	return &rec, nil
}

// ---------- 业务方法 ----------

// ListFiles 文件库列表:admin 返回全部,普通用户仅自己的;ownerName 按 user_id 批量填充。
// sizeBytes 取 os.Stat;tables 逐文件执行 count 查询;文件缺失或统计失败 → -1(不报错)。
func (s *SqliteService) ListFiles(ctx context.Context, viewer *Viewer) ([]SqliteFileInfo, error) {
	var recs []model.DbSqlite
	if err := Scope(s.DB, viewer).Order("id").Find(&recs).Error; err != nil {
		return nil, Errf(500, "查询文件库列表失败: %v", err)
	}
	ids := make([]uint, 0, len(recs))
	for i := range recs {
		ids = append(ids, recs[i].UserID)
	}
	names := usernamesByIDs(s.DB, ids)
	list := make([]SqliteFileInfo, 0, len(recs))
	for i := range recs {
		rec := &recs[i]
		info := SqliteFileInfo{
			ID:        rec.ID,
			Name:      rec.Name,
			SizeBytes: dbSqliteMissing,
			Tables:    dbSqliteMissing,
			OwnerID:   rec.UserID,
			OwnerName: names[rec.UserID],
			CreatedAt: rec.CreatedAt,
			UpdatedAt: rec.UpdatedAt,
		}
		path := s.Path(rec.Name)
		if st, err := os.Stat(path); err == nil {
			info.SizeBytes = st.Size()
			rows, err := s.dbSqliteCLI(ctx, []string{"-csv", path, dbSqliteCountTablesSQL})
			if err == nil && len(rows) > 0 && len(rows[0]) > 0 {
				if n, perr := strconv.Atoi(strings.TrimSpace(rows[0][0])); perr == nil {
					info.Tables = n
				}
			}
		}
		list = append(list, info)
	}
	return list, nil
}

// CreateFile 建库:名字过白名单、查重(面板记录与磁盘文件均算重名);
// MkdirAll 后用 sqlite3 "SELECT 1;" 生成空库文件,再落面板记录(落库失败回滚删除文件)。
func (s *SqliteService) CreateFile(ctx context.Context, viewer *Viewer, name string) (*model.DbSqlite, error) {
	if err := dbSqliteValidateName(name); err != nil {
		return nil, err
	}
	var count int64
	if err := s.DB.Model(&model.DbSqlite{}).Where("name = ?", name).Count(&count).Error; err != nil {
		return nil, Errf(500, "查询文件库失败: %v", err)
	}
	if count > 0 {
		return nil, Errf(400, "同名文件库已存在: %s", name)
	}
	path := s.Path(name)
	if _, err := os.Stat(path); err == nil {
		return nil, Errf(400, "同名文件库已存在: %s(磁盘文件已存在)", name)
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return nil, Errf(500, "创建 sqlite 目录失败: %v", err)
	}
	if _, err := s.dbSqliteCLI(ctx, []string{path, "SELECT 1;"}); err != nil {
		return nil, err
	}
	rec := &model.DbSqlite{Name: name}
	if viewer != nil {
		rec.UserID = viewer.ID
	}
	if err := s.DB.Create(rec).Error; err != nil {
		os.Remove(path) // 回滚:避免留下无记录的孤儿文件挡住后续重名检查
		return nil, Errf(500, "创建文件库失败: %v", err)
	}
	return rec, nil
}

// DeleteFile 删库:归属人/admin(他人 404);删面板记录后清理磁盘文件
// (<name>.db 与伴生的 <name>.db-wal / <name>.db-shm);文件不存在忽略,其余清理失败也容忍
// (记录已删,残留文件由创建时的磁盘查重拦截)。
func (s *SqliteService) DeleteFile(viewer *Viewer, id uint) error {
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return err
	}
	if err := s.DB.Delete(&model.DbSqlite{}, rec.ID).Error; err != nil {
		return Errf(500, "删除文件库失败: %v", err)
	}
	base := s.Path(rec.Name)
	for _, p := range []string{base, base + "-wal", base + "-shm"} {
		_ = os.Remove(p)
	}
	return nil
}

// ListTables 表清单:表名 + 列数(单条 SQL 汇总,需 sqlite3 >= 3.16)。
func (s *SqliteService) ListTables(ctx context.Context, viewer *Viewer, id uint) ([]SqliteTableInfo, error) {
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.dbSqliteCLI(ctx, []string{"-csv", s.Path(rec.Name), dbSqliteListTablesSQL})
	if err != nil {
		return nil, err
	}
	tables := make([]SqliteTableInfo, 0, len(rows))
	for _, r := range rows {
		if len(r) < 2 {
			continue
		}
		cols, _ := strconv.Atoi(strings.TrimSpace(r[1]))
		tables = append(tables, SqliteTableInfo{Name: r[0], Columns: cols})
	}
	return tables, nil
}

// RunQuery SQL 控制台:仅单条语句(去尾 ; 后仍含 ; → 400,规则同 MySQL);
// sqlite3 -csv -header 输出首行为列名(-header 为输出列名所必需,契约要求 columns 取首行),
// 数据行截断至 500 并标记 truncated;非 SELECT 语句无输出,返回空 columns/rows。
func (s *SqliteService) RunQuery(ctx context.Context, viewer *Viewer, id uint, sqlText string) (*DbQueryResult, error) {
	rec, err := s.GetFile(viewer, id)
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
	rows, err := s.dbSqliteCLI(ctx, []string{"-csv", "-header", s.Path(rec.Name), q})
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

// Vacuum 压缩文件库(sqlite3 <path> "VACUUM;")。
func (s *SqliteService) Vacuum(ctx context.Context, viewer *Viewer, id uint) error {
	rec, err := s.GetFile(viewer, id)
	if err != nil {
		return err
	}
	_, err = s.dbSqliteCLI(ctx, []string{s.Path(rec.Name), "VACUUM;"})
	return err
}
