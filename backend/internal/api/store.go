package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// storeInstallRequest 软件商店安装请求(契约字段,不得增删改名)。
type storeInstallRequest struct {
	AppID   string              `json:"appId" binding:"required"`
	Version string              `json:"version" binding:"required"`
	Name    string              `json:"name" binding:"required"`
	Env     map[string]string   `json:"env"`
	Ports   []model.PortMapping `json:"ports"`
}

// storeHandler 软件商店路由 handler。
type storeHandler struct {
	svc   *service.StoreService
	audit *service.AuditService
}

// RegisterStoreRoutes 注册软件商店路由(挂载在已认证分组 /api/v1 下;v0.5 三端点对所有登录用户开放,
// install 归属当前用户,installed 按当前用户计算)。
func RegisterStoreRoutes(g *gin.RouterGroup, svc *service.StoreService, audit *service.AuditService) {
	h := &storeHandler{svc: svc, audit: audit}
	g.GET("/store/apps", h.storeListApps)
	g.GET("/store/apps/:id", h.storeGetApp)
	g.POST("/store/install", h.storeInstall)
}

func (h *storeHandler) storeListApps(c *gin.Context) {
	summaries, err := h.svc.StoreListAs(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, summaries)
}

func (h *storeHandler) storeGetApp(c *gin.Context) {
	def, err := h.svc.Get(c.Param("id"))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, def)
}

func (h *storeHandler) storeInstall(c *gin.Context) {
	var req storeInstallRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	app, task, err := h.svc.StoreInstallAs(viewer, service.StoreInstallInput{
		AppID:   req.AppID,
		Version: req.Version,
		Name:    req.Name,
		Env:     req.Env,
		Ports:   req.Ports,
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	h.audit.Record(viewer, "store.install", "app", &app.ID, app.Name, req.AppID+"@"+req.Version)
	if task != nil {
		ok(c, gin.H{"app": app, "taskId": task.ID})
		return
	}
	ok(c, gin.H{"app": app})
}
