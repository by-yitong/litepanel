package api

import "github.com/gin-gonic/gin"

// systemResources 系统资源详情(admin-only;契约见 docs/api/system-resources.md)。
// 单项采集失败由 service 层降级零值,正常不返回 5xx。
func (s *Server) systemResources(c *gin.Context) {
	data, err := s.Panel.Resources.Resources()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, data)
}
