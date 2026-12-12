// 表级管理路由(v0.8):MySQL/PostgreSQL/SQLite 的表清单/表结构/分页数据浏览、
// 行级增改删、导出/导入。全部挂 authed 组(归属校验在 service 层);Redis 不做。
// v0.8.3 起全部写操作成功响应回传 sql 字段(实际执行语句,与传给 CLI 的字符串逐字一致)。
// 契约见 docs/api/database.md / database-pg.md / database-sqlite.md「表级管理」。
package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// RegisterDbTablesMysql 注册 MySQL 表级管理路由(前缀 /db/servers,与既有库级路由同组)。
func RegisterDbTablesMysql(authed *gin.RouterGroup, svc *service.DatabaseService, audit *service.AuditService) {
	h := &dbTablesHandler{svc: svc, audit: audit}
	g := authed.Group("/db/servers")
	g.GET("/:id/databases/:name/tables", h.listTables)
	g.POST("/:id/databases/:name/tables", h.createTable)
	g.GET("/:id/databases/:name/tables/:table", h.tableStructure)
	g.DELETE("/:id/databases/:name/tables/:table", h.dropTable)
	g.GET("/:id/databases/:name/tables/:table/rows", h.tableRows)
	g.POST("/:id/databases/:name/tables/:table/query", h.tableQuery)
	g.POST("/:id/databases/:name/tables/:table/truncate", h.truncateTable)
	g.POST("/:id/databases/:name/rows", h.insertRow)
	g.PUT("/:id/databases/:name/rows", h.updateRow)
	g.DELETE("/:id/databases/:name/rows", h.deleteRow)
	g.GET("/:id/databases/:name/export", h.export)
	g.POST("/:id/databases/:name/import", h.importSQL)
}

// RegisterDbTablesPg 注册 PostgreSQL 表级管理路由(前缀 /db/pg/servers)。
func RegisterDbTablesPg(authed *gin.RouterGroup, svc *service.PgService, audit *service.AuditService) {
	h := &pgTablesHandler{svc: svc, audit: audit}
	g := authed.Group("/db/pg/servers")
	g.GET("/:id/databases/:name/tables", h.listTables)
	g.POST("/:id/databases/:name/tables", h.createTable)
	g.GET("/:id/databases/:name/tables/:table", h.tableStructure)
	g.DELETE("/:id/databases/:name/tables/:table", h.dropTable)
	g.GET("/:id/databases/:name/tables/:table/rows", h.tableRows)
	g.POST("/:id/databases/:name/tables/:table/query", h.tableQuery)
	g.POST("/:id/databases/:name/tables/:table/truncate", h.truncateTable)
	g.POST("/:id/databases/:name/rows", h.insertRow)
	g.PUT("/:id/databases/:name/rows", h.updateRow)
	g.DELETE("/:id/databases/:name/rows", h.deleteRow)
	g.GET("/:id/databases/:name/export", h.export)
	g.POST("/:id/databases/:name/import", h.importSQL)
}

// RegisterDbTablesSqlite 注册 SQLite 表级管理路由(前缀 /db/sqlite/files)。
// 既有 GET /files/:id/tables(表清单)保留不动,此处仅新增结构/数据/行级/导出导入。
func RegisterDbTablesSqlite(authed *gin.RouterGroup, svc *service.SqliteService, audit *service.AuditService) {
	h := &sqliteTablesHandler{svc: svc, audit: audit}
	g := authed.Group("/db/sqlite/files")
	g.POST("/:id/tables", h.createTable)
	g.GET("/:id/tables/:table", h.tableStructure)
	g.DELETE("/:id/tables/:table", h.dropTable)
	g.GET("/:id/tables/:table/rows", h.tableRows)
	g.POST("/:id/tables/:table/query", h.tableQuery)
	g.POST("/:id/tables/:table/truncate", h.truncateTable)
	g.POST("/:id/rows", h.insertRow)
	g.PUT("/:id/rows", h.updateRow)
	g.DELETE("/:id/rows", h.deleteRow)
	g.GET("/:id/export", h.export)
	g.POST("/:id/import", h.importSQL)
}

// ---------- 共用 DTO 与上传 helper ----------

// dbRowWriteRequest 行级写请求(POST 用 table+values;PUT 加 pk;DELETE 用 table+pk)。
type dbRowWriteRequest struct {
	Table  string         `json:"table" binding:"required"`
	Values map[string]any `json:"values"`
	PK     map[string]any `json:"pk"`
}

// dbImportMaxBytes 导入文件大小上限 64MB。
const dbImportMaxBytes = 64 << 20

// dbOpenUpload 解析 multipart 字段 file 并返回 io.Reader(>64MB → 400)。
// 请求体超限(MaxBytesReader)与文件超限同文案;落临时文件的职责在 service 层。
func dbOpenUpload(c *gin.Context) (io.Reader, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, dbImportMaxBytes+(1<<20))
	_, fh, err := c.Request.FormFile("file")
	if err != nil {
		if strings.Contains(err.Error(), "request body too large") {
			return nil, service.Errf(400, "导入文件不能超过 64MB")
		}
		return nil, service.Errf(400, "读取上传文件失败: %v", err)
	}
	if fh.Size > dbImportMaxBytes {
		return nil, service.Errf(400, "导入文件不能超过 64MB")
	}
	src, err := fh.Open()
	if err != nil {
		return nil, service.Errf(400, "读取上传文件失败: %v", err)
	}
	return src, nil
}

// dbSendExport 导出内容以附件下发(Content-Type application/sql)。
func dbSendExport(c *gin.Context, filename, dump string) {
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Data(http.StatusOK, "application/sql", []byte(dump))
}

// dbExportFilename 导出文件名:整库 <db>.sql;单表 <db>__<table>.sql。
func dbExportFilename(database, table string) string {
	if table != "" {
		return database + "__" + table + ".sql"
	}
	return database + ".sql"
}

// ---------- MySQL handler ----------

// dbTablesHandler MySQL 表级管理 handler(targetType=db;审计 action 用 db. 前缀)。
type dbTablesHandler struct {
	svc   *service.DatabaseService
	audit *service.AuditService
}

func (h *dbTablesHandler) record(c *gin.Context, action, targetName, detail string) {
	h.audit.Record(viewerFrom(c), action, "db", nil, targetName, detail)
}

func (h *dbTablesHandler) listTables(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name := c.Param("name")
	list, err := h.svc.ListTablesFor(c.Request.Context(), viewerFrom(c), id, name)
	if err != nil {
		respondErr(c, err)
		return
	}
	if list == nil {
		list = []service.DbTableInfo{}
	}
	h.record(c, "db.table.view", name, "")
	ok(c, list)
}

func (h *dbTablesHandler) createTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req service.DbCreateTableRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	sql, err := h.svc.CreateTableFor(c.Request.Context(), viewerFrom(c), id, name, &req)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.table.create", name+"."+req.Name, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *dbTablesHandler) dropTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	sql, err := h.svc.DropTableFor(c.Request.Context(), viewerFrom(c), id, name, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.table.drop", name+"."+table, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *dbTablesHandler) truncateTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	n, sql, err := h.svc.TruncateTableFor(c.Request.Context(), viewerFrom(c), id, name, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.table.truncate", name+"."+table, "")
	ok(c, gin.H{"ok": true, "message": fmt.Sprintf("已清空 %d 行", n), "sql": sql})
}

func (h *dbTablesHandler) tableStructure(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	st, err := h.svc.TableStructureFor(c.Request.Context(), viewerFrom(c), id, name, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.table.view", name+"."+table, "")
	ok(c, st)
}

func (h *dbTablesHandler) tableRows(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	page, err := h.svc.TableRowsFor(c.Request.Context(), viewerFrom(c), id, name, table,
		c.Query("page"), c.Query("pageSize"), c.Query("sort"), c.Query("order"))
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.table.view", name+"."+table, "")
	ok(c, page)
}

// tableQuery 可视化条件查询:返回实际执行的数据查询 SQL(供复制)与分页结果,审计沿数据查看。
func (h *dbTablesHandler) tableQuery(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req service.DbQueryRequest
	if !bindJSON(c, &req) {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	res, err := h.svc.QueryTableFor(c.Request.Context(), viewerFrom(c), id, name, table, &req)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.table.view", name+"."+table, "")
	ok(c, res)
}

func (h *dbTablesHandler) insertRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	sql, err := h.svc.InsertRow(c.Request.Context(), viewerFrom(c), id, name, req.Table, req.Values)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.rows.insert", name+"."+req.Table, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *dbTablesHandler) updateRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	sql, err := h.svc.UpdateRow(c.Request.Context(), viewerFrom(c), id, name, req.Table, req.PK, req.Values)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.rows.update", name+"."+req.Table, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *dbTablesHandler) deleteRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	sql, err := h.svc.DeleteRow(c.Request.Context(), viewerFrom(c), id, name, req.Table, req.PK)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.rows.delete", name+"."+req.Table, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *dbTablesHandler) export(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Query("table")
	dump, err := h.svc.ExportSQL(c.Request.Context(), viewerFrom(c), id, name, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.export", name, table)
	dbSendExport(c, dbExportFilename(name, table), dump)
}

func (h *dbTablesHandler) importSQL(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name := c.Param("name")
	src, err := dbOpenUpload(c)
	if err != nil {
		respondErr(c, err)
		return
	}
	if rc, ok := src.(io.Closer); ok {
		defer rc.Close()
	}
	if err := h.svc.ImportSQL(c.Request.Context(), viewerFrom(c), id, name, src); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "db.import", name, "")
	ok(c, gin.H{"ok": true, "message": "导入完成"})
}

// ---------- PostgreSQL handler ----------

// pgTablesHandler PostgreSQL 表级管理 handler(审计 action 用 pg. 前缀)。
type pgTablesHandler struct {
	svc   *service.PgService
	audit *service.AuditService
}

func (h *pgTablesHandler) record(c *gin.Context, action, targetName, detail string) {
	h.audit.Record(viewerFrom(c), action, "db", nil, targetName, detail)
}

func (h *pgTablesHandler) listTables(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name := c.Param("name")
	list, err := h.svc.ListTablesFor(c.Request.Context(), viewerFrom(c), id, name)
	if err != nil {
		respondErr(c, err)
		return
	}
	if list == nil {
		list = []service.DbTableInfo{}
	}
	h.record(c, "pg.table.view", name, "")
	ok(c, list)
}

func (h *pgTablesHandler) createTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req service.DbCreateTableRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	sql, err := h.svc.CreateTableFor(c.Request.Context(), viewerFrom(c), id, name, &req)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.table.create", name+"."+req.Name, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *pgTablesHandler) dropTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	sql, err := h.svc.DropTableFor(c.Request.Context(), viewerFrom(c), id, name, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.table.drop", name+"."+table, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *pgTablesHandler) truncateTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	n, sql, err := h.svc.TruncateTableFor(c.Request.Context(), viewerFrom(c), id, name, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.table.truncate", name+"."+table, "")
	ok(c, gin.H{"ok": true, "message": fmt.Sprintf("已清空 %d 行", n), "sql": sql})
}

func (h *pgTablesHandler) tableStructure(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	st, err := h.svc.TableStructureFor(c.Request.Context(), viewerFrom(c), id, name, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.table.view", name+"."+table, "")
	ok(c, st)
}

func (h *pgTablesHandler) tableRows(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	page, err := h.svc.TableRowsFor(c.Request.Context(), viewerFrom(c), id, name, table,
		c.Query("page"), c.Query("pageSize"), c.Query("sort"), c.Query("order"))
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.table.view", name+"."+table, "")
	ok(c, page)
}

// tableQuery 可视化条件查询:返回实际执行的数据查询 SQL(供复制)与分页结果,审计沿数据查看。
func (h *pgTablesHandler) tableQuery(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req service.DbQueryRequest
	if !bindJSON(c, &req) {
		return
	}
	name, table := c.Param("name"), c.Param("table")
	res, err := h.svc.QueryTableFor(c.Request.Context(), viewerFrom(c), id, name, table, &req)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.table.view", name+"."+table, "")
	ok(c, res)
}

func (h *pgTablesHandler) insertRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	sql, err := h.svc.InsertRow(c.Request.Context(), viewerFrom(c), id, name, req.Table, req.Values)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.rows.insert", name+"."+req.Table, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *pgTablesHandler) updateRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	sql, err := h.svc.UpdateRow(c.Request.Context(), viewerFrom(c), id, name, req.Table, req.PK, req.Values)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.rows.update", name+"."+req.Table, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *pgTablesHandler) deleteRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	sql, err := h.svc.DeleteRow(c.Request.Context(), viewerFrom(c), id, name, req.Table, req.PK)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.rows.delete", name+"."+req.Table, "")
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *pgTablesHandler) export(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name, table := c.Param("name"), c.Query("table")
	dump, err := h.svc.ExportSQL(c.Request.Context(), viewerFrom(c), id, name, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.export", name, table)
	dbSendExport(c, dbExportFilename(name, table), dump)
}

func (h *pgTablesHandler) importSQL(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name := c.Param("name")
	src, err := dbOpenUpload(c)
	if err != nil {
		respondErr(c, err)
		return
	}
	if rc, ok := src.(io.Closer); ok {
		defer rc.Close()
	}
	if err := h.svc.ImportSQL(c.Request.Context(), viewerFrom(c), id, name, src); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "pg.import", name, "")
	ok(c, gin.H{"ok": true, "message": "导入完成"})
}

// ---------- SQLite handler ----------

// sqliteTablesHandler SQLite 表级管理 handler(沿 sqlite 模块审计风格 sqlite.file.*)。
type sqliteTablesHandler struct {
	svc   *service.SqliteService
	audit *service.AuditService
}

func (h *sqliteTablesHandler) record(c *gin.Context, action, targetName, detail string) {
	h.audit.Record(viewerFrom(c), action, "db", nil, targetName, detail)
}

func (h *sqliteTablesHandler) createTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req service.DbCreateTableRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	sql, err := h.svc.CreateTableFor(c.Request.Context(), viewer, id, &req)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.table.create", rec.Name, req.Name)
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *sqliteTablesHandler) dropTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	table := c.Param("table")
	sql, err := h.svc.DropTableFor(c.Request.Context(), viewer, id, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.table.drop", rec.Name, table)
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *sqliteTablesHandler) truncateTable(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	table := c.Param("table")
	sql, err := h.svc.TruncateTableFor(c.Request.Context(), viewer, id, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.table.truncate", rec.Name, table)
	ok(c, gin.H{"ok": true, "message": "已清空", "sql": sql})
}

func (h *sqliteTablesHandler) tableStructure(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	st, err := h.svc.TableStructureFor(c.Request.Context(), viewer, id, c.Param("table"))
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.table.view", rec.Name, c.Param("table"))
	ok(c, st)
}

func (h *sqliteTablesHandler) tableRows(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	table := c.Param("table")
	page, err := h.svc.TableRowsFor(c.Request.Context(), viewer, id, table,
		c.Query("page"), c.Query("pageSize"), c.Query("sort"), c.Query("order"))
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.table.view", rec.Name, table)
	ok(c, page)
}

// tableQuery 可视化条件查询:返回实际执行的 SQL(供复制)与分页结果,审计沿数据查看。
func (h *sqliteTablesHandler) tableQuery(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req service.SqliteQueryRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	table := c.Param("table")
	res, err := h.svc.QueryTableFor(c.Request.Context(), viewer, id, table, &req)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.table.view", rec.Name, table)
	ok(c, res)
}

func (h *sqliteTablesHandler) insertRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	sql, err := h.svc.InsertRow(c.Request.Context(), viewer, id, req.Table, req.Values)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.rows.insert", rec.Name, req.Table)
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *sqliteTablesHandler) updateRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	sql, err := h.svc.UpdateRow(c.Request.Context(), viewer, id, req.Table, req.PK, req.Values)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.rows.update", rec.Name, req.Table)
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *sqliteTablesHandler) deleteRow(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbRowWriteRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	sql, err := h.svc.DeleteRow(c.Request.Context(), viewer, id, req.Table, req.PK)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.rows.delete", rec.Name, req.Table)
	ok(c, gin.H{"ok": true, "sql": sql})
}

func (h *sqliteTablesHandler) export(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	table := c.Query("table")
	dump, err := h.svc.ExportSQL(c.Request.Context(), viewer, id, table)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.export", rec.Name, table)
	dbSendExport(c, dbExportFilename(rec.Name, table), dump)
}

func (h *sqliteTablesHandler) importSQL(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	src, err := dbOpenUpload(c)
	if err != nil {
		respondErr(c, err)
		return
	}
	if rc, ok := src.(io.Closer); ok {
		defer rc.Close()
	}
	if err := h.svc.ImportSQL(c.Request.Context(), viewer, id, src); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.import", rec.Name, "")
	ok(c, gin.H{"ok": true, "message": "导入完成"})
}
