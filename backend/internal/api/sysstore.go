package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// sysInstallRequest 系统软件商店安装请求(契约字段,不得增删改名)。
type sysInstallRequest struct {
	AppID    string `json:"appId" binding:"required"`
	Password string `json:"password"`
}

// sysUninstallRequest 系统软件商店卸载请求。
type sysUninstallRequest struct {
	AppID string `json:"appId" binding:"required"`
	Purge bool   `json:"purge"`
}

// sysServiceRequest 系统软件服务启停请求。
type sysServiceRequest struct {
	AppID  string `json:"appId" binding:"required"`
	Action string `json:"action" binding:"required"`
}

// sysStoreHandler 系统软件商店路由 handler。
type sysStoreHandler struct {
	svc   *service.SysStoreService
	audit *service.AuditService
}

// RegisterSysStoreRoutes 注册系统软件商店路由:读接口挂 authed,写接口挂 admin
// (原生安装全机共用,属系统级变更)。
func RegisterSysStoreRoutes(authed, admin *gin.RouterGroup, svc *service.SysStoreService, audit *service.AuditService) {
	h := &sysStoreHandler{svc: svc, audit: audit}
	authed.GET("/sysstore/capability", h.sysCapability)
	authed.GET("/sysstore/apps", h.sysListApps)
	authed.GET("/sysstore/apps/:id", h.sysGetApp)
	admin.POST("/sysstore/install", h.sysInstall)
	admin.POST("/sysstore/uninstall", h.sysUninstall)
	admin.POST("/sysstore/service", h.sysService)
}

func (h *sysStoreHandler) sysCapability(c *gin.Context) {
	ok(c, h.svc.Capability(c.Request.Context()))
}

func (h *sysStoreHandler) sysListApps(c *gin.Context) {
	views, err := h.svc.List(c.Request.Context())
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, views)
}

func (h *sysStoreHandler) sysGetApp(c *gin.Context) {
	view, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, view)
}

func (h *sysStoreHandler) sysInstall(c *gin.Context) {
	var req sysInstallRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	view, task, err := h.svc.Install(c.Request.Context(), viewer, service.SysInstallInput{
		AppID:    req.AppID,
		Password: req.Password,
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	if view != nil && view.Installed != nil {
		id := view.Installed.ID
		h.audit.Record(viewer, "sysstore.install", "sysapp", &id, view.Name, req.AppID)
	}
	ok(c, gin.H{"sysApp": view, "taskId": task.ID})
}

func (h *sysStoreHandler) sysUninstall(c *gin.Context) {
	var req sysUninstallRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	task, err := h.svc.Uninstall(c.Request.Context(), viewer, req.AppID, req.Purge)
	if err != nil {
		respondErr(c, err)
		return
	}
	detail := req.AppID
	if req.Purge {
		detail += " purge=true"
	}
	h.audit.Record(viewer, "sysstore.uninstall", "sysapp", nil, req.AppID, detail)
	ok(c, gin.H{"taskId": task.ID})
}

func (h *sysStoreHandler) sysService(c *gin.Context) {
	var req sysServiceRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	result, err := h.svc.ServiceAction(c.Request.Context(), req.AppID, req.Action)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.audit.Record(viewer, "sysstore.service", "sysapp", nil, req.AppID, req.AppID+" "+req.Action)
	ok(c, result)
}
