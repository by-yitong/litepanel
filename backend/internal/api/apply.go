package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// applyService 按请求构造 apply/deploy 编排服务(无状态,复用既有 service)。
func (s *Server) applyService() *service.ApplyService {
	return service.NewApplyService(s.Panel.Apps, s.Panel.Websites, s.Panel.Tasks, s.Panel.Runtimes, s.Panel.Audit)
}

// applyManifest POST /api/v1/apply 声明式清单收敛。
// body: {manifest:{apps:[...],sites:[...]}, dryRun:bool, prune:bool}
// 返回 {plan:[{action,kind,name,changes}], applied:bool, results:[...]}。
// dryRun 只出 plan 不执行;prune 才删除 manifest 外的本人资源。
// 审计在 service 层记录(action=apply,来源由 viewer 带)。
func (s *Server) applyManifest(c *gin.Context) {
	var req service.ApplyRequest
	if !bindJSON(c, &req) {
		return
	}
	resp, err := s.applyService().Apply(viewerFrom(c), req)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, resp)
}

// deployApp POST /api/v1/deploy 一键部署(异步任务)。
// body: {name, source:{kind,url?,path?,ref?}, runtime, domain, port, env, httpsMode, command?, workdir?}
// 参数校验同步完成(违规 400),执行走 TaskManager,返回 {taskId};
// 进度与失败步见 GET /tasks/:id 与 /tasks/:id/logs。审计在任务成功后记录(action=deploy)。
func (s *Server) deployApp(c *gin.Context) {
	var req service.DeployRequest
	if !bindJSON(c, &req) {
		return
	}
	task, err := s.applyService().Deploy(viewerFrom(c), req)
	if err != nil {
		respondErr(c, err)
		return
	}
	accepted(c, gin.H{"taskId": task.ID})
}
