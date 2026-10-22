package api

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// firewallEnableRequest POST /firewall/enable 请求体。
type firewallEnableRequest struct {
	Enabled bool `json:"enabled"`
}

// RegisterFirewallRoutes 注册防火墙路由(v0.6 读放写收:status 所有登录用户,写操作 admin-only)。
func RegisterFirewallRoutes(authed, admin *gin.RouterGroup, svc *service.FirewallService, audit *service.AuditService) {
	// fwRecord 写操作成功后记录操作日志(失败仅记日志)。
	fwRecord := func(c *gin.Context, action, targetName, detail string) {
		audit.Record(viewerFrom(c), action, "firewall", nil, targetName, detail)
	}

	fw := authed.Group("/firewall")
	fwAdmin := admin.Group("/firewall")

	fw.GET("/status", func(c *gin.Context) {
		data, err := svc.Status(c.Request.Context())
		if err != nil {
			respondErr(c, err)
			return
		}
		ok(c, data)
	})

	fwAdmin.POST("/enable", func(c *gin.Context) {
		var req firewallEnableRequest
		if !bindJSON(c, &req) {
			return
		}
		if err := svc.SetEnabled(c.Request.Context(), req.Enabled); err != nil {
			respondErr(c, err)
			return
		}
		fwRecord(c, "firewall.enable", "firewall", fmt.Sprintf("enabled=%v", req.Enabled))
		ok(c, nil)
	})

	fwAdmin.POST("/rules", func(c *gin.Context) {
		var req service.FirewallRuleSpec
		if !bindJSON(c, &req) {
			return
		}
		if err := svc.AddRule(c.Request.Context(), req); err != nil {
			respondErr(c, err)
			return
		}
		fwRecord(c, "firewall.rule.add", firewallRuleName(req), "")
		ok(c, nil)
	})

	fwAdmin.DELETE("/rules", func(c *gin.Context) {
		var req service.FirewallRuleSpec
		if !bindJSON(c, &req) {
			return
		}
		if err := svc.DeleteRule(c.Request.Context(), req); err != nil {
			respondErr(c, err)
			return
		}
		fwRecord(c, "firewall.rule.delete", firewallRuleName(req), "")
		ok(c, nil)
	})
}

// firewallRuleName 审计用规则摘要。
func firewallRuleName(req service.FirewallRuleSpec) string {
	return fmt.Sprintf("%s %d/%s", req.Action, req.Port, req.Proto)
}
