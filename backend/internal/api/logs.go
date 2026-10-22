// Logs 操作日志 API(v0.5:普通用户仅见自己,admin 全量可筛)。
package api

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
)

func (s *Server) listLogs(c *gin.Context) {
	page := 1
	pageSize := 20
	if v, err := strconv.Atoi(c.Query("page")); err == nil && v > 0 {
		page = v
	}
	if v, err := strconv.Atoi(c.Query("pageSize")); err == nil && v > 0 {
		pageSize = v
	}
	var userID uint
	if v, err := strconv.Atoi(c.Query("userId")); err == nil && v > 0 {
		userID = uint(v)
	}
	items, total, err := s.Panel.Audit.List(viewerFrom(c), page, pageSize, userID, c.Query("action"))
	if err != nil {
		respondErr(c, err)
		return
	}
	if items == nil {
		items = []model.AuditLog{}
	}
	ok(c, gin.H{"items": items, "total": total})
}
