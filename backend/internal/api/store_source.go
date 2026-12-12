// 应用源路由(全部 admin-only;契约见 docs/api/store.md「应用源(外部应用商店导入)」):
// 管理员配置 1Panel 格式应用商店 git 仓库地址,面板拉取转换入库(Source=import)。
package api

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// storeSourceCreateRequest 新增应用源请求(branch 可空默认 main)。
type storeSourceCreateRequest struct {
	Name   string `json:"name" binding:"required"`
	GitURL string `json:"gitUrl" binding:"required"`
	Branch string `json:"branch"`
}

// storeSourceHandler 应用源路由 handler。
type storeSourceHandler struct {
	svc   *service.StoreSourceService
	audit *service.AuditService
}

// RegisterStoreSourceRoutes 注册应用源路由(挂 admin 组,路径前缀 /admin/store/sources)。
func RegisterStoreSourceRoutes(admin *gin.RouterGroup, svc *service.StoreSourceService, audit *service.AuditService) {
	h := &storeSourceHandler{svc: svc, audit: audit}
	admin.GET("/admin/store/sources", h.adminListSources)
	admin.POST("/admin/store/sources", h.adminCreateSource)
	admin.DELETE("/admin/store/sources/:id", h.adminDeleteSource)
	admin.POST("/admin/store/sources/:id/sync", h.adminSyncSource)
}

func (h *storeSourceHandler) adminListSources(c *gin.Context) {
	rows, err := h.svc.AdminList()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, rows)
}

func (h *storeSourceHandler) adminCreateSource(c *gin.Context) {
	var req storeSourceCreateRequest
	if !bindJSON(c, &req) {
		return
	}
	src, err := h.svc.AdminCreate(req.Name, req.GitURL, req.Branch)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.audit.Record(viewerFrom(c), "store.source.create", "store", &src.ID, src.Name, src.GitURL)
	created(c, src)
}

func (h *storeSourceHandler) adminDeleteSource(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	srcName := ""
	if src, _ := h.svc.AdminFind(id); src != nil {
		srcName = src.Name
	}
	if err := h.svc.AdminDelete(id); err != nil {
		respondErr(c, err)
		return
	}
	h.audit.Record(viewerFrom(c), "store.source.delete", "store", &id, srcName, "")
	ok(c, gin.H{"ok": true})
}

func (h *storeSourceHandler) adminSyncSource(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	task, err := h.svc.AdminSync(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.audit.Record(viewerFrom(c), "store.source.sync", "store", &id, "", "taskId="+strconv.FormatUint(uint64(task.ID), 10))
	accepted(c, gin.H{"taskId": task.ID})
}
