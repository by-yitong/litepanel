package api

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
)

func (s *Server) listTasks(c *gin.Context) {
	page := 1
	pageSize := 20
	if v, err := strconv.Atoi(c.Query("page")); err == nil && v > 0 {
		page = v
	}
	if v, err := strconv.Atoi(c.Query("pageSize")); err == nil && v > 0 {
		pageSize = v
	}
	items, total, err := s.Panel.Tasks.List(viewerFrom(c), c.Query("status"), c.Query("type"), page, pageSize)
	if err != nil {
		respondErr(c, err)
		return
	}
	if items == nil {
		items = []model.Task{}
	}
	ok(c, gin.H{"items": items, "total": total})
}

func (s *Server) getTask(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	task, err := s.Panel.Tasks.GetFor(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, task)
}

func (s *Server) taskLogs(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	if _, err := s.Panel.Tasks.GetFor(viewerFrom(c), id); err != nil {
		respondErr(c, err)
		return
	}
	path := s.Panel.Tasks.LogPath(id)
	if queryFollow(c) {
		streamTextFile(c, path, queryTail(c))
		return
	}
	plainTextFile(c, path, queryTail(c))
}

func (s *Server) cancelTask(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	task, err := s.Panel.Tasks.CancelFor(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, task)
}
