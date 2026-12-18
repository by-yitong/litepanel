// 回收站路由 /api/v1/trash:文件与数据库条目的列表/恢复/彻底删/清空 + 保留期配置。
// 契约见 docs/api/trash.md。文件恢复的 jail 校验在本层完成(复用 files.go 帮手),service 收绝对路径。
// 同包并行开发:包级符号一律 trash 前缀,handler 方法挂 trashHandlers。
package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// trashHandlers 回收站 handler 集合。
type trashHandlers struct {
	svc     *service.TrashService
	audit   *service.AuditService
	website *service.WebsiteService // 文件恢复的 jail 构建(普通用户视角)
}

// RegisterTrashRoutes 注册 /api/v1/trash 路由:条目操作登录即可(归属隔离在 service 层);
// PUT /trash/config 为 admin-only。
func RegisterTrashRoutes(authed, admin *gin.RouterGroup, svc *service.TrashService, audit *service.AuditService, website *service.WebsiteService) {
	h := &trashHandlers{svc: svc, audit: audit, website: website}
	g := authed.Group("/trash")
	g.GET("/files", h.listFiles)
	g.POST("/files/:id/restore", h.restoreFile)
	g.DELETE("/files/:id", h.purgeFile)
	g.DELETE("/files", h.clearFiles)
	g.GET("/databases", h.listDatabases)
	g.POST("/databases/:id/restore", h.restoreDatabase)
	g.DELETE("/databases/:id", h.purgeDatabase)
	g.DELETE("/databases", h.clearDatabases)
	g.GET("/config", h.getConfig)
	// 配置写入走 admin 组(路径与 authed 组的 GET 同名不同方法,不冲突)
	ag := admin.Group("/trash")
	ag.PUT("/config", h.putConfig)
}

// record 写操作成功后记录操作日志(失败仅记日志)。targetName 记用户视角路径/库名。
func (h *trashHandlers) record(c *gin.Context, action, targetType, targetName, detail string) {
	h.audit.Record(viewerFrom(c), action, targetType, nil, targetName, detail)
}

// ---------- 文件回收站 ----------

func (h *trashHandlers) listFiles(c *gin.Context) {
	entries, err := h.svc.ListFiles(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"items": entries})
}

// restoreFile 恢复到原路径。普通用户先做 jail 校验(可解析 + 挂载可写),admin 直通。
func (h *trashHandlers) restoreFile(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	item, err := h.svc.GetFileItem(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	jail, ready := filesJailFor(c, h.website)
	if !ready {
		return
	}
	dst := item.OrigPath
	if jail != nil {
		// 原路径须落在用户牢笼/挂载内且可写,否则 403(只读共享含固定文案)
		if !jail.Writable(item.OrigPathView) {
			fail(c, http.StatusForbidden, "该目录为只读共享")
			return
		}
		resolved, rerr := jail.Resolve(item.OrigPathView)
		if rerr != nil {
			respondErr(c, rerr)
			return
		}
		dst = resolved
	}
	if err := h.svc.RestoreFile(viewer, id, dst); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewer.ID, dst)
	path := dst
	if jail != nil {
		path = filesRestore(jail, dst)
	}
	h.record(c, "trash.file.restore", "file", item.OrigPathView, "")
	ok(c, gin.H{"ok": true, "path": path})
}

func (h *trashHandlers) purgeFile(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	item, err := h.svc.GetFileItem(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if err := h.svc.PurgeFile(viewer, id); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "trash.file.purge", "file", item.OrigPathView, "")
	ok(c, gin.H{"ok": true})
}

func (h *trashHandlers) clearFiles(c *gin.Context) {
	n, err := h.svc.ClearFiles(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "trash.file.clear", "file", "", strconv.FormatInt(n, 10)+" 条")
	ok(c, gin.H{"ok": true})
}

// ---------- 数据库回收站 ----------

func (h *trashHandlers) listDatabases(c *gin.Context) {
	entries, err := h.svc.ListDatabases(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"items": entries})
}

func (h *trashHandlers) restoreDatabase(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	name, err := h.svc.RestoreDatabase(c.Request.Context(), viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "trash.db.restore", "db", name, "")
	ok(c, gin.H{"ok": true, "name": name})
}

func (h *trashHandlers) purgeDatabase(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	item, err := h.svc.GetDbItem(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if err := h.svc.PurgeDatabase(viewer, id); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "trash.db.purge", "db", item.Name, "")
	ok(c, gin.H{"ok": true})
}

func (h *trashHandlers) clearDatabases(c *gin.Context) {
	n, err := h.svc.ClearDatabases(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "trash.db.clear", "db", "", strconv.FormatInt(n, 10)+" 条")
	ok(c, gin.H{"ok": true})
}

// ---------- 配置 ----------

// trashConfigRequest 保留期配置请求(不做 binding:0/缺省交由 service 校验,错误文案与文档一致)。
type trashConfigRequest struct {
	RetainDays int `json:"retainDays"`
}

func (h *trashHandlers) getConfig(c *gin.Context) {
	ok(c, gin.H{"retainDays": h.svc.RetainDays()})
}

// putConfig 更新保留期(admin-only);只影响之后入站的条目,已入站条目不重算。
func (h *trashHandlers) putConfig(c *gin.Context) {
	var req trashConfigRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.SetRetainDays(req.RetainDays); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "trash.config.update", "settings", "", strconv.Itoa(req.RetainDays))
	ok(c, gin.H{"ok": true})
}
