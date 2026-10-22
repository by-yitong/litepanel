package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
)

func (s *Server) listRuntimes(c *gin.Context) {
	items, err := s.Panel.Runtimes.List()
	if err != nil {
		respondErr(c, err)
		return
	}
	if items == nil {
		items = []model.Runtime{}
	}
	ok(c, items)
}

func (s *Server) remoteRuntimeVersions(c *gin.Context) {
	name := c.Query("name")
	flavor := c.Query("flavor")
	versions, err := s.Panel.Runtimes.RemoteVersions(c.Request.Context(), name, flavor)
	if err != nil {
		respondErr(c, err)
		return
	}
	items := make([]gin.H, 0, len(versions))
	for _, v := range versions {
		items = append(items, gin.H{"version": v})
	}
	ok(c, items)
}

func (s *Server) createRuntime(c *gin.Context) {
	var req createRuntimeRequest
	if !bindJSON(c, &req) {
		return
	}
	rt, task, err := s.Panel.Runtimes.Create(viewerFrom(c), req.Name, req.Version, req.Flavor)
	if err != nil {
		respondErr(c, err)
		return
	}
	detail := ""
	if req.Flavor != "" && req.Flavor != "static" {
		detail = req.Flavor
	}
	s.audit(c, "runtime.install", "runtime", &rt.ID, rt.Name+" "+rt.Version, detail)
	ok(c, gin.H{"runtime": rt, "taskId": task.ID})
}

func (s *Server) setRuntimeDefault(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, err := s.Panel.Runtimes.SetDefault(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.default", "runtime", &id, rt.Name+" "+rt.Version, "")
	ok(c, rt)
}

// unlinkRuntime 取消配置到命令行:删除 dataDir/bin/<name> 软链并清除该 name 全部默认标记。
func (s *Server) unlinkRuntime(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, err := s.Panel.Runtimes.Unlink(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.unlink", "runtime", &id, rt.Name+" "+rt.Version, "")
	ok(c, rt)
}

// reinstallRuntime 一键重装:error 状态的运行环境按原 name/version/flavor 重跑安装任务。
func (s *Server) reinstallRuntime(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, task, err := s.Panel.Runtimes.Reinstall(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.reinstall", "runtime", &id, rt.Name+" "+rt.Version, "")
	ok(c, gin.H{"runtime": rt, "taskId": task.ID})
}

func (s *Server) uninstallRuntime(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, err := s.Panel.Runtimes.Get(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	task, err := s.Panel.Runtimes.Uninstall(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.uninstall", "runtime", &id, rt.Name+" "+rt.Version, "")
	ok(c, gin.H{"taskId": task.ID})
}

func (s *Server) runtimeDependencies(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dependenciesRequest
	if !bindJSON(c, &req) {
		return
	}
	rt, err := s.Panel.Runtimes.Get(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	task, err := s.Panel.Runtimes.Dependencies(viewerFrom(c), id, req.Workdir, req.Args, req.Command, req.UseVenv)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.dependencies", "runtime", &id, rt.Name+" "+rt.Version, req.Workdir)
	ok(c, gin.H{"taskId": task.ID})
}
