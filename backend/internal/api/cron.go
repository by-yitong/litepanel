package api

import (
	"time"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// cronJobView 计划任务视图:任务定义 + 计算出的下次触发时间(禁用时为 null)。
type cronJobView struct {
	model.CronJob
	NextRunAt *time.Time `json:"nextRunAt"`
}

type cronSaveRequest struct {
	Name    string `json:"name"`
	Spec    string `json:"spec"`
	Type    string `json:"type"`
	Command string `json:"command"`
	Enabled bool   `json:"enabled"`
}

type cronEnabledRequest struct {
	Enabled *bool `json:"enabled" binding:"required"`
}

type cronValidateRequest struct {
	Spec string `json:"spec"`
}

// RegisterCronRoutes 注册计划任务路由(挂认证组;v0.6 所有登录用户,按归属隔离,写操作记审计)。
func RegisterCronRoutes(g *gin.RouterGroup, svc *service.CronService, audit *service.AuditService) {
	h := &cronHandler{svc: svc, audit: audit}
	g.GET("/crons", h.cronList)
	g.POST("/crons", h.cronCreate)
	g.POST("/crons/validate", h.cronValidate)
	g.PUT("/crons/:id", h.cronUpdate)
	g.DELETE("/crons/:id", h.cronDelete)
	g.POST("/crons/:id/run", h.cronRun)
	g.POST("/crons/:id/enabled", h.cronSetEnabled)
	g.GET("/crons/:id/runs", h.cronListRuns)
}

type cronHandler struct {
	svc   *service.CronService
	audit *service.AuditService
}

// record 写操作成功后记录操作日志(v0.5;失败仅记日志)。
func (h *cronHandler) record(c *gin.Context, action string, targetID uint, targetName string) {
	h.audit.Record(viewerFrom(c), action, "cron", &targetID, targetName, "")
}

func (h *cronHandler) cronView(job model.CronJob) cronJobView {
	return cronJobView{CronJob: job, NextRunAt: h.svc.NextRunAt(job.ID)}
}

func (h *cronHandler) cronList(c *gin.Context) {
	jobs, err := h.svc.List(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	items := make([]cronJobView, 0, len(jobs))
	for i := range jobs {
		items = append(items, h.cronView(jobs[i]))
	}
	ok(c, items)
}

func (h *cronHandler) cronCreate(c *gin.Context) {
	var req cronSaveRequest
	if !bindJSON(c, &req) {
		return
	}
	job, err := h.svc.Create(viewerFrom(c), req.Name, req.Spec, req.Type, req.Command, req.Enabled)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "cron.create", job.ID, job.Name)
	job.OwnerUsername = viewerFrom(c).Username
	ok(c, h.cronView(*job))
}

func (h *cronHandler) cronUpdate(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req cronSaveRequest
	if !bindJSON(c, &req) {
		return
	}
	if _, err := h.svc.GetFor(viewerFrom(c), id); err != nil {
		respondErr(c, err)
		return
	}
	job, err := h.svc.Update(id, req.Name, req.Spec, req.Type, req.Command, req.Enabled)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "cron.update", job.ID, job.Name)
	job.OwnerUsername = viewerFrom(c).Username
	ok(c, h.cronView(*job))
}

func (h *cronHandler) cronDelete(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	job, err := h.svc.GetFor(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if err := h.svc.Delete(id); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "cron.delete", id, job.Name)
	ok(c, gin.H{"ok": true})
}

func (h *cronHandler) cronRun(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	job, err := h.svc.GetFor(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	taskID, err := h.svc.RunNow(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "cron.run", id, job.Name)
	ok(c, gin.H{"taskId": taskID})
}

func (h *cronHandler) cronSetEnabled(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req cronEnabledRequest
	if !bindJSON(c, &req) {
		return
	}
	if _, err := h.svc.GetFor(viewerFrom(c), id); err != nil {
		respondErr(c, err)
		return
	}
	job, err := h.svc.SetEnabled(id, *req.Enabled)
	if err != nil {
		respondErr(c, err)
		return
	}
	action := "cron.disable"
	if job.Enabled {
		action = "cron.enable"
	}
	h.record(c, action, job.ID, job.Name)
	ok(c, h.cronView(*job))
}

func (h *cronHandler) cronListRuns(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	if _, err := h.svc.GetFor(viewerFrom(c), id); err != nil {
		respondErr(c, err)
		return
	}
	tasks, err := h.svc.ListRuns(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if tasks == nil {
		tasks = []model.Task{}
	}
	ok(c, tasks)
}

func (h *cronHandler) cronValidate(c *gin.Context) {
	var req cronValidateRequest
	if !bindJSON(c, &req) {
		return
	}
	runs, err := h.svc.ValidateSpec(req.Spec)
	if err != nil {
		ok(c, gin.H{"valid": false, "error": err.Error(), "nextRuns": []time.Time{}})
		return
	}
	ok(c, gin.H{"valid": true, "nextRuns": runs})
}
