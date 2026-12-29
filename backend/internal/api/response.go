// Package api 提供 gin 路由与 handler。
package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// ok 成功 envelope:HTTP 200 {"code":0,"message":"success","data":...}
func ok(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": data})
}

// created 成功 envelope:HTTP 201(资源创建类接口)。
func created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, gin.H{"code": 0, "message": "success", "data": data})
}

// accepted 成功 envelope:HTTP 202(异步任务受理类接口)。
func accepted(c *gin.Context, data any) {
	c.JSON(http.StatusAccepted, gin.H{"code": 0, "message": "success", "data": data})
}

// fail 失败 envelope:HTTP 4xx/5xx,code 同 HTTP 状态码。
// 结构化错误:在 code/message/data 基础上恒带 hint(修复提示,可空),
// 供 API/CLI/MCP 调用方据此自助修正;旧客户端忽略未知字段,兼容。
func fail(c *gin.Context, status int, msg string) {
	failHint(c, status, msg, defaultHint(status, msg))
}

// failHint 带显式修复提示的失败 envelope。
func failHint(c *gin.Context, status int, msg, hint string) {
	c.JSON(status, gin.H{"code": status, "message": msg, "hint": hint, "data": nil})
}

// defaultHint 按状态码给常见错误的修复提示(显式 hint 优先,见 failHint/ErrfHint)。
func defaultHint(status int, msg string) string {
	switch status {
	case http.StatusUnauthorized:
		return "请在 Authorization 头携带 Bearer <登录 JWT 或 lp_ 开头的 API Token>;token 可在面板「API Token」处创建"
	case http.StatusForbidden:
		if strings.Contains(msg, "管理员") {
			return "该操作需要管理员账号;普通用户请联系管理员,或改用管理员签发的 API Token"
		}
		return "当前凭据权限不足;检查 API Token 的 scope(read 只读/write 可写)与账号角色"
	case http.StatusBadRequest:
		return "检查请求参数与 JSON 结构;接口契约见 GET /api/v1/openapi.json"
	case http.StatusNotFound:
		return "资源不存在或无权访问;先用列表接口确认 id,接口契约见 GET /api/v1/openapi.json"
	case http.StatusConflict:
		return "状态冲突;刷新列表确认当前状态后再重试"
	}
	return ""
}

// respondErr 把 service 错误映射为失败 envelope(带 service 层给的 hint,缺省按状态码补)。
func respondErr(c *gin.Context, err error) {
	var he *service.HTTPError
	if errors.As(err, &he) {
		hint := he.Hint
		if hint == "" {
			hint = defaultHint(he.Code, he.Msg)
		}
		failHint(c, he.Code, he.Msg, hint)
		return
	}
	fail(c, http.StatusInternalServerError, err.Error())
}

// bindJSON 解析请求体,失败返回 400 并报告。
func bindJSON(c *gin.Context, obj any) bool {
	if err := c.ShouldBindJSON(obj); err != nil {
		failHint(c, http.StatusBadRequest, "请求参数错误: "+err.Error(), "请求体须为合法 JSON 且字段类型正确;接口契约见 GET /api/v1/openapi.json")
		return false
	}
	return true
}

// paramID 解析路径参数 id,失败返回 400。
func paramID(c *gin.Context) (uint, bool) {
	id, err := strconvParseUint(c.Param("id"))
	if err != nil {
		failHint(c, http.StatusBadRequest, "非法的 id", "路径参数 id 须为正整数;先用列表接口确认 id")
		return 0, false
	}
	return id, true
}

// queryFlag 解析布尔型 query 参数(接受 1/true,大小写不敏感;缺省 false)。
func queryFlag(c *gin.Context, key string) bool {
	switch strings.ToLower(c.Query(key)) {
	case "1", "true":
		return true
	}
	return false
}
