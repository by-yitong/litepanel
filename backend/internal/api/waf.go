// WAF API(读开放/写 admin-only;事件与统计按站点归属/共享过滤)。
package api

import (
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// wafConfigRequest PUT /waf/config 请求体。
type wafConfigRequest struct {
	Enabled     bool   `json:"enabled"`
	DefaultMode string `json:"defaultMode"` // detection | blocking
}

// wafSitesSetRequest PUT /waf/sites 请求体(批量设置站点 WAF,单站开关=批量 of 1)。
type wafSitesSetRequest struct {
	IDs []uint         `json:"ids"`
	Waf *model.SiteWaf `json:"waf"`
}

// RegisterWafRoutes 注册 WAF 路由(读接口所有登录用户;写接口 admin-only)。
func RegisterWafRoutes(authed, admin *gin.RouterGroup, waf *service.WafService, audit *service.AuditService) {
	// wafAudit 写操作成功后记录操作日志(失败仅记日志)。
	wafAudit := func(c *gin.Context, action, detail string) {
		audit.Record(viewerFrom(c), action, "waf", nil, "waf", detail)
	}

	g := authed.Group("/waf")
	gAdmin := admin.Group("/waf")

	g.GET("/status", func(c *gin.Context) {
		data, err := waf.Status()
		if err != nil {
			respondErr(c, err)
			return
		}
		ok(c, data)
	})

	g.GET("/config", func(c *gin.Context) {
		cfg, err := waf.Config()
		if err != nil {
			respondErr(c, err)
			return
		}
		ok(c, cfg)
	})

	gAdmin.PUT("/config", func(c *gin.Context) {
		var req wafConfigRequest
		if !bindJSON(c, &req) {
			return
		}
		cfg, err := waf.UpdateConfig(req.Enabled, req.DefaultMode)
		if err != nil {
			respondErr(c, err)
			return
		}
		wafAudit(c, "waf.config.update", "enabled="+strconv.FormatBool(req.Enabled)+" mode="+req.DefaultMode)
		ok(c, cfg)
	})

	g.GET("/events", func(c *gin.Context) {
		filter := service.WafEventFilter{
			Category: c.Query("category"),
			Action:   c.Query("action"),
			IP:       c.Query("ip"),
		}
		if v, err := strconv.ParseUint(c.Query("siteId"), 10, 64); err == nil {
			filter.SiteID = uint(v)
		}
		if v, err := strconv.Atoi(c.Query("page")); err == nil {
			filter.Page = v
		}
		if v, err := strconv.Atoi(c.Query("pageSize")); err == nil {
			filter.PageSize = v
		}
		items, total, err := waf.ListEvents(viewerFrom(c), filter)
		if err != nil {
			respondErr(c, err)
			return
		}
		page, pageSize := filter.Page, filter.PageSize
		if page < 1 {
			page = 1
		}
		if pageSize < 1 || pageSize > 100 {
			pageSize = 20
		}
		ok(c, gin.H{"items": items, "total": total, "page": page, "pageSize": pageSize})
	})

	gAdmin.DELETE("/events", func(c *gin.Context) {
		if err := waf.ClearEvents(); err != nil {
			respondErr(c, err)
			return
		}
		wafAudit(c, "waf.events.clear", "")
		ok(c, nil)
	})

	g.GET("/stats", func(c *gin.Context) {
		days := 7
		if v, err := strconv.Atoi(c.Query("days")); err == nil {
			days = v
		}
		data, err := waf.Stats(viewerFrom(c), days)
		if err != nil {
			respondErr(c, err)
			return
		}
		ok(c, data)
	})

	// P1.5 站点防护集中管理:一张表返回全部可见站点的 WAF 状态与拦截计数
	g.GET("/sites", func(c *gin.Context) {
		items, err := waf.ListSites(viewerFrom(c))
		if err != nil {
			respondErr(c, err)
			return
		}
		ok(c, gin.H{"items": items})
	})

	// 批量设置站点 WAF(逐站校验 manage 权限;整批只热加载一次;逐 updated 站点审计)
	g.PUT("/sites", func(c *gin.Context) {
		var req wafSitesSetRequest
		if !bindJSON(c, &req) {
			return
		}
		wafCfg := model.SiteWaf{}
		if req.Waf != nil {
			wafCfg = *req.Waf
		}
		result, updated, err := waf.SetSites(viewerFrom(c), req.IDs, wafCfg)
		if err != nil {
			respondErr(c, err)
			return
		}
		detail := fmt.Sprintf("enabled=%t,mode=%s", wafCfg.Enabled, wafCfg.Mode)
		for _, site := range updated {
			audit.Record(viewerFrom(c), "waf.site.set", "site", &site.ID, siteTargetName(site), detail)
		}
		ok(c, result)
	})
}
