// SQLite 文件库管理路由(v0.8):契约见 docs/api/database-sqlite.md(冻结)。
// 文件库的建/看/删/表清单/控制台/VACUUM 对所有登录用户开放(归属隔离在 service 层)。
package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// RegisterSqliteRoutes 注册 /api/v1/db/sqlite 路由(v0.8 多类型数据库管理)。
func RegisterSqliteRoutes(authed *gin.RouterGroup, svc *service.SqliteService, trash *service.TrashService, audit *service.AuditService) {
	h := &sqliteHandler{svc: svc, trash: trash, audit: audit}
	g := authed.Group("/db/sqlite")
	g.GET("/files", h.listFiles)
	g.POST("/files", h.createFile)
	g.DELETE("/files/:id", h.deleteFile)
	g.GET("/files/:id/tables", h.listTables)
	g.POST("/files/:id/query", h.query)
	g.POST("/files/:id/vacuum", h.vacuum)
}

// sqliteHandler sqlite 模块 handler(方法不与包级函数冲突)。
type sqliteHandler struct {
	svc   *service.SqliteService
	trash *service.TrashService // 删库入回收站编排(permanent 缺省 false)
	audit *service.AuditService
}

// record 写操作成功后记录操作日志(与 MySQL db 模块同风格,targetType=db)。
func (h *sqliteHandler) record(c *gin.Context, action, targetName, detail string) {
	h.audit.Record(viewerFrom(c), action, "db", nil, targetName, detail)
}

// ---------- 请求 DTO ----------

// sqliteCreateRequest 建文件库请求。
type sqliteCreateRequest struct {
	Name string `json:"name" binding:"required"`
}

// sqliteQueryRequest SQL 控制台请求(单条语句)。
type sqliteQueryRequest struct {
	SQL string `json:"sql" binding:"required"`
}

// ---------- handler ----------

func (h *sqliteHandler) listFiles(c *gin.Context) {
	list, err := h.svc.ListFiles(c.Request.Context(), viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	if list == nil {
		list = []service.SqliteFileInfo{}
	}
	ok(c, list)
}

func (h *sqliteHandler) createFile(c *gin.Context) {
	var req sqliteCreateRequest
	if !bindJSON(c, &req) {
		return
	}
	created, err := h.svc.CreateFile(c.Request.Context(), viewerFrom(c), req.Name)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.create", created.Name, "")
	ok(c, created)
}

// deleteFile 删库:permanent=1 维持直删;缺省把 <name>.db 及伴生 -wal/-shm 移入回收站。
func (h *sqliteHandler) deleteFile(c *gin.Context) {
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
	if queryFlag(c, "permanent") {
		if err := h.svc.DeleteFile(viewer, id); err != nil {
			respondErr(c, err)
			return
		}
		h.record(c, "sqlite.file.delete", rec.Name, "永久删除")
		ok(c, gin.H{"ok": true})
		return
	}
	if err := h.trash.DropSqliteToTrash(viewer, id); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.delete", rec.Name, "")
	ok(c, gin.H{"ok": true})
}

func (h *sqliteHandler) listTables(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	tables, err := h.svc.ListTables(c.Request.Context(), viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if tables == nil {
		tables = []service.SqliteTableInfo{}
	}
	ok(c, tables)
}

func (h *sqliteHandler) query(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req sqliteQueryRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	rec, err := h.svc.GetFile(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	res, err := h.svc.RunQuery(c.Request.Context(), viewer, id, req.SQL)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.query", rec.Name, req.SQL)
	ok(c, res)
}

func (h *sqliteHandler) vacuum(c *gin.Context) {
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
	if err := h.svc.Vacuum(c.Request.Context(), viewer, id); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "sqlite.file.vacuum", rec.Name, "")
	ok(c, gin.H{"ok": true})
}
