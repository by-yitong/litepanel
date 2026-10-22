package api

import "github.com/gin-gonic/gin"

func (s *Server) dashboardOverview(c *gin.Context) {
	data, err := s.Panel.Dashboard.Overview()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, data)
}

// dashboardMine 个人概览(v0.5,所有人可用:按 viewer Scope 统计)。
func (s *Server) dashboardMine(c *gin.Context) {
	data, err := s.Panel.Dashboard.Mine(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, data)
}

func (s *Server) systemInfo(c *gin.Context) {
	data, err := s.Panel.System.Info()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, data)
}

// systemSummary 系统摘要(登录即可;契约见 docs/api/system-summary.md)。
// 单项采集失败由 service 层降级零值/空串,正常不返回 5xx。
func (s *Server) systemSummary(c *gin.Context) {
	data, err := s.Panel.System.Summary()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, data)
}

func (s *Server) getSettings(c *gin.Context) {
	ok(c, s.Panel.Settings.Get())
}

func (s *Server) changePassword(c *gin.Context) {
	var req changePasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	if err := s.Panel.Settings.ChangePassword(viewer.Username, req.OldPassword, req.NewPassword); err != nil {
		respondErr(c, err)
		return
	}
	// v0.13 改密自动吊销:保留当前会话,其余设备会话全部失效
	s.Panel.Sessions.RevokeUserSessionsExcept(viewer.ID, viewer.SessionID)
	id := viewer.ID
	s.audit(c, "auth.password", "user", &id, viewer.Username, "")
	ok(c, nil)
}
