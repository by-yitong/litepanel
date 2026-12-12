package api

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// phpConfigMaxBytes php.ini / php-fpm.conf 原文写入上限(512KB)。
const phpConfigMaxBytes = 512 * 1024

// runtimePHPModules GET /runtimes/:id/php/modules:php -m 已加载模块。
func (s *Server) runtimePHPModules(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, err := s.Panel.Runtimes.PHPRuntime(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	modules, err := s.Panel.Runtimes.PHPModules(c.Request.Context(), rt)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"modules": modules})
}

// runtimePHPInfo GET /runtimes/:id/php/info:php -i 原文。
func (s *Server) runtimePHPInfo(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, err := s.Panel.Runtimes.PHPRuntime(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	raw, err := s.Panel.Runtimes.PHPInfoRaw(c.Request.Context(), rt)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"raw": raw})
}

// runtimePHPIni GET /runtimes/:id/php/ini:php.ini 路径/原文/结构化 sections(GET 不落盘)。
func (s *Server) runtimePHPIni(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, err := s.Panel.Runtimes.PHPRuntime(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	file, err := s.Panel.Runtimes.PHPIni(rt)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, file)
}

// updateRuntimePHPIniSections PUT /runtimes/:id/php/ini/sections:结构化部分更新。
func (s *Server) updateRuntimePHPIniSections(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req service.PHPIniSectionsUpdate
	if !bindJSON(c, &req) {
		return
	}
	rt, err := s.Panel.Runtimes.PHPRuntime(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	restarted, err := s.Panel.Runtimes.UpdatePHPIniSections(rt, &req)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.phpIni", "runtime", &id, rt.Name+" "+rt.Version, "sections")
	ok(c, gin.H{"restarted": restarted, "iniPath": s.Panel.Runtimes.PHPIniPath(rt)})
}

// updateRuntimePHPIniRaw PUT /runtimes/:id/php/ini/raw:php.ini 原文整文件写入。
func (s *Server) updateRuntimePHPIniRaw(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req textContentRequest
	if !bindJSON(c, &req) {
		return
	}
	if len(req.Raw) > phpConfigMaxBytes {
		fail(c, http.StatusBadRequest, "raw 超过 512KB 限制")
		return
	}
	rt, err := s.Panel.Runtimes.PHPRuntime(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	restarted, err := s.Panel.Runtimes.UpdatePHPIniRaw(rt, req.Raw)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.phpIniRaw", "runtime", &id, rt.Name+" "+rt.Version, fmt.Sprintf("%d bytes", len(req.Raw)))
	ok(c, gin.H{"restarted": restarted, "iniPath": s.Panel.Runtimes.PHPIniPath(rt)})
}

// runtimePHPFPMConfig GET /runtimes/:id/php/fpm-config:该 runtime major.minor 实例的
// php-fpm.conf 路径与原文(缺失先按引导模板落盘;path 为实例 conf 路径)。
func (s *Server) runtimePHPFPMConfig(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, err := s.Panel.Runtimes.PHPRuntime(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	minor := service.MajorMinor(rt.Version)
	raw, err := s.Panel.PHPFPM.FPMConfigRaw(minor)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"path": s.Panel.PHPFPM.ConfigPath(minor), "raw": raw})
}

// updateRuntimePHPFPMConfig PUT /runtimes/:id/php/fpm-config:该 runtime major.minor
// 实例的 conf --test 通过后写入,该实例运行中只重启它。
func (s *Server) updateRuntimePHPFPMConfig(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	rt, err := s.Panel.Runtimes.PHPRuntime(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	var req textContentRequest
	if !bindJSON(c, &req) {
		return
	}
	if len(req.Raw) > phpConfigMaxBytes {
		fail(c, http.StatusBadRequest, "raw 超过 512KB 限制")
		return
	}
	minor := service.MajorMinor(rt.Version)
	restarted, err := s.Panel.PHPFPM.UpdateFPMConfig(minor, req.Raw)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "runtime.phpFpmConfig", "runtime", &id, "php-fpm", fmt.Sprintf("%d bytes", len(req.Raw)))
	ok(c, gin.H{"path": s.Panel.PHPFPM.ConfigPath(minor), "restarted": restarted})
}
