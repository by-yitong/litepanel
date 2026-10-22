package api

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/shirou/gopsutil/v4/process"

	"litepanel/internal/service"
)

// processKillRequest POST /processes/:pid/kill 请求体。
type processKillRequest struct {
	Signal string `json:"signal"` // term(缺省)/ kill
}

// RegisterProcessRoutes 注册进程管理路由(整组 admin-only,由调用方挂 admin 路由组)。
func RegisterProcessRoutes(admin *gin.RouterGroup, svc *service.ProcessService, audit *service.AuditService) {
	// procRecord 写操作成功后记录操作日志(失败仅记日志)。
	procRecord := func(c *gin.Context, action, targetName, detail string) {
		audit.Record(viewerFrom(c), action, "process", nil, targetName, detail)
	}

	proc := admin.Group("/processes")

	proc.GET("", func(c *gin.Context) {
		data, err := svc.List(c.Request.Context())
		if err != nil {
			respondErr(c, err)
			return
		}
		ok(c, data)
	})

	proc.POST("/:pid/kill", func(c *gin.Context) {
		pid, err := strconv.Atoi(c.Param("pid"))
		if err != nil || pid <= 0 {
			fail(c, http.StatusBadRequest, "非法的 pid")
			return
		}
		var req processKillRequest
		if !bindJSON(c, &req) {
			return
		}
		if err := svc.Kill(pid, req.Signal); err != nil {
			respondErr(c, err)
			return
		}
		procRecord(c, "process.kill", processTargetName(pid), "signal="+processKillSignalOf(req.Signal))
		ok(c, nil)
	})
}

// processKillSignalOf 请求 signal 归一(缺省/空串 → term;能走到审计说明已通过校验)。
func processKillSignalOf(signal string) string {
	if signal == service.ProcessSignalKill {
		return service.ProcessSignalKill
	}
	return service.ProcessSignalTerm
}

// processTargetName 审计目标名 "<pid>:<进程名>";名字尽力而为(进程已退出/取不到时退化为 pid)。
func processTargetName(pid int) string {
	if p, err := process.NewProcess(int32(pid)); err == nil {
		if name, err := p.Name(); err == nil && name != "" {
			return fmt.Sprintf("%d:%s", pid, name)
		}
	}
	return strconv.Itoa(pid)
}
