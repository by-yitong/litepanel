package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// openAPI GET /api/v1/openapi.json:OpenAPI 3 描述(authed,API Token 可读)。
// 静态生成,路径与真实路由对齐;/apply、/deploy 为声明式部署接口(另一条线实现)。
// 返回裸 OpenAPI JSON,不套 envelope。
func (s *Server) openAPI(c *gin.Context) {
	c.JSON(http.StatusOK, openAPIDoc())
}

func op(summary string, write bool) gin.H {
	responses := gin.H{
		"200": gin.H{"description": "成功,envelope {code:0,message:\"success\",data:...}"},
		"401": gin.H{"description": "未认证/凭据无效", "content": errContent()},
		"403": gin.H{"description": "权限不足(只读 token 写操作/需要管理员)", "content": errContent()},
	}
	o := gin.H{"summary": summary, "security": []gin.H{{"bearerAuth": []string{}}}, "responses": responses}
	if write {
		o["requestBody"] = gin.H{
			"required": true,
			"content": gin.H{"application/json": gin.H{
				"schema": gin.H{"type": "object", "description": "字段见面板对应表单;未知字段忽略"},
			}},
		}
		// requireApproval 的 token 写请求返回 202 待审批,不直接执行。
		responses["202"] = gin.H{"description": "已提交写审批(requireApproval token),data 含 approvalId;批准后自动重放执行"}
	}
	return o
}

func errContent() gin.H {
	return gin.H{"application/json": gin.H{"schema": gin.H{"$ref": "#/components/schemas/Error"}}}
}

func idParam() gin.H {
	return gin.H{"name": "id", "in": "path", "required": true, "schema": gin.H{"type": "integer"}}
}

func withID(summary string, write bool) gin.H {
	o := op(summary, write)
	o["parameters"] = []gin.H{idParam()}
	return o
}

func openAPIDoc() gin.H {
	paths := gin.H{
		"/openapi.json": gin.H{"get": op("本 OpenAPI 描述", false)},
		"/auth/me":      gin.H{"get": op("当前用户", false)},
		"/logs":         gin.H{"get": op("操作日志(普通用户仅自己,admin 全部;含 source/tokenName)", false)},

		"/sites": gin.H{
			"get":  op("站点列表", false),
			"post": op("创建站点(type: static|php|node|go|python|java|docker|proxy|binary)", true),
		},
		"/sites/{id}": gin.H{
			"get":    withID("站点详情", false),
			"put":    withID("更新站点", true),
			"delete": withID("删除站点", true),
		},
		"/sites/{id}/operations": gin.H{"post": withID("站点操作(enable|disable|restart 等)", true)},
		"/sites/{id}/config": gin.H{
			"get": withID("站点 Nginx 配置", false),
			"put": withID("更新站点 Nginx 配置", true),
		},
		"/websites/status": gin.H{"get": op("Nginx 运行状态", false)},

		"/apps": gin.H{
			"get":  op("应用列表(docker/本地进程)", false),
			"post": op("创建应用", true),
		},
		"/apps/{id}": gin.H{
			"get": withID("应用详情", false),
			"put": withID("更新应用", true),
		},
		"/apps/{id}/operations": gin.H{"post": withID("应用操作(start|stop|restart|uninstall 等)", true)},
		"/apps/{id}/logs":       gin.H{"get": withID("应用日志", false)},

		"/docker/status":              gin.H{"get": op("Docker 可用性", false)},
		"/containers":                 gin.H{"get": op("容器列表", false)},
		"/containers/{id}/operations": gin.H{"post": withID("容器操作(start|stop|restart|remove 等)", true)},
		"/containers/{id}/logs":       gin.H{"get": withID("容器日志", false)},
		"/docker/images": gin.H{
			"get":  op("镜像列表(admin)", false),
			"post": op("拉取镜像(admin,异步任务)", true),
		},
		"/docker/compose/projects": gin.H{"get": op("Compose 项目列表(admin)", false)},
		"/docker/compose":          gin.H{"post": op("创建 Compose 项目(admin)", true)},
		"/docker/compose/{name}/operations": gin.H{"post": func() gin.H {
			o := op("Compose 操作(up|stop|down 等,admin)", true)
			o["parameters"] = []gin.H{{"name": "name", "in": "path", "required": true, "schema": gin.H{"type": "string"}}}
			return o
		}()},

		"/crons": gin.H{
			"get":  op("计划任务列表", false),
			"post": op("创建计划任务(spec 为 5 字段 cron 表达式)", true),
		},
		"/crons/{id}": gin.H{
			"put":    withID("更新计划任务", true),
			"delete": withID("删除计划任务", true),
		},
		"/crons/{id}/run":     gin.H{"post": withID("立即运行计划任务", true)},
		"/crons/{id}/enabled": gin.H{"post": withID("启用/停用计划任务", true)},
		"/crons/{id}/runs":    gin.H{"get": withID("计划任务运行记录", false)},

		"/tasks":             gin.H{"get": op("异步任务列表(page/pageSize)", false)},
		"/tasks/{id}":        gin.H{"get": withID("任务详情", false)},
		"/tasks/{id}/logs":   gin.H{"get": withID("任务日志", false)},
		"/tasks/{id}/cancel": gin.H{"post": withID("取消任务", true)},

		"/api-tokens": gin.H{
			"get":  op("我的 API Token 列表(仅 prefix,不含明文)", false),
			"post": op("创建 API Token {name,scope:read|write,requireApproval,expiresInDays?};明文 token 仅此响应返回一次", true),
		},
		"/api-tokens/{id}": gin.H{"delete": withID("吊销 API Token(立即失效)", true)},

		"/approvals":              gin.H{"get": op("写审批列表(本人;admin 全部;?status=pending 过滤)", false)},
		"/approvals/{id}/approve": gin.H{"post": withID("批准并重放执行原写请求(仅网页登录态)", true)},
		"/approvals/{id}/reject":  gin.H{"post": withID("拒绝待批写请求(仅网页登录态)", true)},

		"/apply":       gin.H{"post": op("声明式清单 apply:dryRun=true 预演看差异(只读 token 可用),dryRun=false 执行", true)},
		"/deploy":      gin.H{"post": op("一键部署(站点/应用/反代声明式部署)", true)},
		"/agent/tools": gin.H{"get": op("内置 server-agent 工具清单(仅管理员)", false)},
		"/agent/tools/{name}": gin.H{"post": gin.H{
			"summary":     "执行 server-agent 工具:read_file/write_file/edit_file/list_dir/exec/grep/job_start/job_status/job_list/job_kill/system_info/process_list(仅管理员,等同 root,落审计);请求体为工具参数对象",
			"security":    []gin.H{{"bearerAuth": []string{}}},
			"parameters":  []gin.H{{"name": "name", "in": "path", "required": true, "schema": gin.H{"type": "string"}}},
			"requestBody": gin.H{"required": false, "content": gin.H{"application/json": gin.H{"schema": gin.H{"type": "object"}}}},
			"responses":   gin.H{"200": gin.H{"description": "成功,envelope data 为工具结果"}, "401": gin.H{"description": "未认证"}, "403": gin.H{"description": "需要管理员/只读 token"}, "404": gin.H{"description": "未知工具"}},
		}},
		"/agent/config": gin.H{
			"get": op("server-agent 当前配置(仅管理员)", false),
			"put": op("保存 server-agent 配置到 settings(仅管理员)", true),
		},
	}
	// /docker/images/pull 真实路径单独列出(上面 /docker/images 的 post 为示意入口时以此为准)。
	paths["/docker/images/pull"] = gin.H{"post": op("拉取镜像(admin,异步任务)", true)}
	delete(paths["/docker/images"].(gin.H), "post")

	return gin.H{
		"openapi": "3.0.3",
		"info": gin.H{
			"title":   "LitePanel API",
			"version": "1.0",
			"description": "LitePanel 服务器管理面板 API。鉴权:Authorization: Bearer <JWT 或 lp_ 开头的 API Token>;" +
				"API Token 在面板创建,scope=read 只读(写请求 403,POST /apply dryRun 预演除外)," +
				"requireApproval=true 时写请求返回 202 进入审批队列,批准后自动重放执行。" +
				"调用方可带 X-LitePanel-Source: cli|mcp 声明来源(审计日志据此记录)。" +
				"成功响应 envelope {code:0,message:\"success\",data:...};错误 {code,message,hint,data:null},hint 为修复提示。",
		},
		"servers": []gin.H{{"url": "/api/v1"}},
		"paths":   paths,
		"components": gin.H{
			"securitySchemes": gin.H{
				"bearerAuth": gin.H{
					"type":         "http",
					"scheme":       "bearer",
					"description":  "登录 JWT,或 lp_ 开头的 API Token(POST /api-tokens 创建,明文仅显示一次)",
					"bearerFormat": "JWT / lp_<48 hex>",
				},
			},
			"schemas": gin.H{
				"Error": gin.H{
					"type": "object",
					"properties": gin.H{
						"code":    gin.H{"type": "integer", "description": "同 HTTP 状态码"},
						"message": gin.H{"type": "string"},
						"hint":    gin.H{"type": "string", "description": "修复提示,可空"},
						"data":    gin.H{"nullable": true},
					},
				},
			},
		},
	}
}
