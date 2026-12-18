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
//	GET /terminal/ws  WebSocket + PTY 交互式终端(普通用户 bubblewrap 隔离,仅本人目录可写)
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
		if viewer.IsAdmin {
			svc.Start(conn, viewer.Username, "")
			return
		}
		// 普通用户:bubblewrap 隔离,只能操作本人目录与被共享目录。
		home := website.WWWRootBase(viewer)
		_ = os.MkdirAll(home, 0o755)
		svc.StartSandboxed(conn, &service.TerminalSandbox{
			UserID:   viewer.ID,
			Username: viewer.Username,
			Home:     home,
			Shared:   website.SharedSiteMounts(viewer),
		})
	}
}
