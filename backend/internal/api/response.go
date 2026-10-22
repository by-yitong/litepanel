// Package api 提供 gin 路由与 handler。
package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// ok 成功 envelope:HTTP 200 {"code":0,"message":"success","data":...}
func ok(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": data})
}

// fail 失败 envelope:HTTP 4xx/5xx,code 同 HTTP 状态码。
func fail(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{"code": status, "message": msg, "data": nil})
}

// respondErr 把 service 错误映射为失败 envelope。
func respondErr(c *gin.Context, err error) {
	var he *service.HTTPError
	if errors.As(err, &he) {
		fail(c, he.Code, he.Msg)
		return
	}
	fail(c, http.StatusInternalServerError, err.Error())
}

// bindJSON 解析请求体,失败返回 400 并报告。
func bindJSON(c *gin.Context, obj any) bool {
	if err := c.ShouldBindJSON(obj); err != nil {
		fail(c, http.StatusBadRequest, "请求参数错误: "+err.Error())
		return false
	}
	return true
}

// paramID 解析路径参数 id,失败返回 400。
func paramID(c *gin.Context) (uint, bool) {
	id, err := strconvParseUint(c.Param("id"))
	if err != nil {
		fail(c, http.StatusBadRequest, "非法的 id")
		return 0, false
	}
	return id, true
}
