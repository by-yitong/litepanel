package api

import (
	"os"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"litepanel/internal/service"
)

// terminalUpgrader WebSocket 升级器(保留 gorilla 默认同源校验)。
var terminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
}

// RegisterTerminalRoutes 注册终端路由(需挂认证组,authRequired 支持 ?token=;v0.6 所有登录用户):
//
//	GET /terminal/ws  WebSocket + PTY 交互式终端(普通用户 cwd = <wwwroot>/<username>)
func RegisterTerminalRoutes(g *gin.RouterGroup, svc *service.TerminalService, audit *service.AuditService, website *service.WebsiteService) {
	g.GET("/terminal/ws", terminalWSHandler(svc, audit, website))
}

// terminalWSHandler 升级 WebSocket 后交给 TerminalService 运行 PTY 会话;
// 升级失败时 gorilla 已自动回复 HTTP 400。
func terminalWSHandler(svc *service.TerminalService, audit *service.AuditService, website *service.WebsiteService) gin.HandlerFunc {
	return func(c *gin.Context) {
		conn, err := terminalUpgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			return
		}
		viewer := viewerFrom(c)
		audit.Record(viewer, "terminal.open", "terminal", nil, viewer.Username, "")
		cwd := ""
		if !viewer.IsAdmin {
			cwd = website.WWWRootBase(viewer)
			if err := os.MkdirAll(cwd, 0o755); err != nil {
				cwd = ""
			}
		}
		svc.Start(conn, viewer.Username, cwd)
	}
}
