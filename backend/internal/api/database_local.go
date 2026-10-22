// 本机数据库探测路由(v0.9):GET /api/v1/db/detect-local,所有登录用户可用,
// TCP 探测 127.0.0.1 的 3306/5432/6379,供前端提示用户接入手动安装在本机的库。
package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// RegisterDbLocalRoutes 注册本机数据库探测路由(纯探测,无状态,不依赖具体服务实例)。
func RegisterDbLocalRoutes(authed *gin.RouterGroup) {
	authed.GET("/db/detect-local", dbLocalDetectHandler)
}

// dbLocalDetectHandler TCP 探测本机数据库默认端口,单口 500ms 超时。
func dbLocalDetectHandler(c *gin.Context) {
	ok(c, service.DetectLocalDatabases())
}
