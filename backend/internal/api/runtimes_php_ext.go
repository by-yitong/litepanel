package api

import (
	"github.com/gin-gonic/gin"
)

// PHP 扩展在线安装端点(phpize 机制;仅 flavor=source 的 PHP 运行环境,全部 admin-only)。

// runtimePHPExtensions GET /runtimes/:id/php/extensions:扩展注册表 + 已装状态 + 自定义已装扩展。
func (s *Server) runtimePHPExtensions(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	list, err := s.Panel.Runtimes.PHPExtensions(c.Request.Context(), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, list)
}

// installRuntimePHPExtension POST /runtimes/:id/php/extensions:安装注册表扩展(异步任务)。
func (s *Server) installRuntimePHPExtension(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req phpExtInstallRequest
	if !bindJSON(c, &req) {
		return
	}
	rt, task, err := s.Panel.Runtimes.InstallPHPExtension(viewerFrom(c), id, req.Name)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.phpExtInstall", "runtime", &id, rt.Name+" "+rt.Version, req.Name)
	ok(c, gin.H{"taskId": task.ID})
}

// installRuntimePHPExtensionPecl POST /runtimes/:id/php/extensions/pecl:安装自定义 pecl 包(异步任务)。
func (s *Server) installRuntimePHPExtensionPecl(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req phpExtPeclRequest
	if !bindJSON(c, &req) {
		return
	}
	rt, task, err := s.Panel.Runtimes.InstallPHPExtensionPecl(viewerFrom(c), id, req.Package, req.Version)
	if err != nil {
		respondErr(c, err)
		return
	}
	detail := req.Package
	if req.Version != "" {
		detail += "@" + req.Version
	}
	s.audit(c, "runtime.phpExtInstallPecl", "runtime", &id, rt.Name+" "+rt.Version, detail)
	ok(c, gin.H{"taskId": task.ID})
}

// uninstallRuntimePHPExtension DELETE /runtimes/:id/php/extensions/:name:卸载扩展(异步任务)。
func (s *Server) uninstallRuntimePHPExtension(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name := c.Param("name")
	rt, task, err := s.Panel.Runtimes.UninstallPHPExtension(viewerFrom(c), id, name)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.phpExtUninstall", "runtime", &id, rt.Name+" "+rt.Version, name)
	ok(c, gin.H{"taskId": task.ID})
}
