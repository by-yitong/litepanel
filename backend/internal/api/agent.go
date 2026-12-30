package api

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/agentcore"
)

// 内置 server-agent 路由(全部挂 admin 组:等同 root,普通用户 403):
//   GET  /agent/tools        工具清单
//   POST /agent/tools/:name  执行工具,请求体为参数对象(或 {"args":{...}})
//   GET  /agent/config       当前配置(settings 存量+默认值)
//   PUT  /agent/config       保存配置到 settings
// 每次调用落 LP 审计(action=agent.<工具名>),detail 只记路径/命令摘要不记文件内容。

func (s *Server) agentTools(c *gin.Context) {
	tools := s.Panel.Agent.Tools()
	out := make([]gin.H, 0, len(tools))
	for _, t := range tools {
		out = append(out, gin.H{"name": t.Name, "description": t.Description, "inputSchema": t.InputSchema})
	}
	ok(c, gin.H{"tools": out})
}

func (s *Server) agentCall(c *gin.Context) {
	name := c.Param("name")
	var body map[string]any
	if c.Request.ContentLength != 0 {
		if !bindJSON(c, &body) {
			return
		}
	}
	args := body
	if inner, isMap := body["args"].(map[string]any); isMap && len(body) == 1 {
		args = inner
	}
	result, err := s.Panel.Agent.Call(name, args)
	detail := agentAuditDetail(name, args)
	if err != nil {
		s.audit(c, "agent."+name, "agent", nil, name, detail+" 失败: "+err.Error())
		respondErr(c, err)
		return
	}
	s.audit(c, "agent."+name, "agent", nil, name, detail)
	ok(c, result)
}

func (s *Server) agentGetConfig(c *gin.Context) {
	ok(c, s.Panel.Agent.Config())
}

func (s *Server) agentPutConfig(c *gin.Context) {
	var cfg agentcore.Config
	if !bindJSON(c, &cfg) {
		return
	}
	saved, err := s.Panel.Agent.UpdateConfig(cfg)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "agent.config", "agent", nil, "config",
		fmt.Sprintf("allowedRoots=%v workdir=%s", saved.AllowedRoots, saved.DefaultWorkdir))
	ok(c, saved)
}

// agentAuditDetail 审计摘要:只取 path/command/pattern/id,不落文件内容与密钥类参数。
func agentAuditDetail(name string, args map[string]any) string {
	for _, k := range []string{"command", "path", "pattern", "id", "filter"} {
		if v, isStr := args[k].(string); isStr && v != "" {
			v = strings.ReplaceAll(v, "\n", " ")
			if len([]rune(v)) > 200 {
				v = string([]rune(v)[:200])
			}
			return k + "=" + v
		}
	}
	return name
}
