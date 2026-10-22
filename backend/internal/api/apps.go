package api

import (
	"fmt"
	"net/http"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

func (s *Server) listApps(c *gin.Context) {
	apps, err := s.Panel.Apps.List(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	if apps == nil {
		apps = []model.App{}
	}
	ok(c, apps)
}

func (s *Server) createApp(c *gin.Context) {
	var req createAppRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	spec := service.AppSpec{
		Name:        req.Name,
		Description: req.Description,
		Mode:        req.Mode,
		Image:       req.Image,
		Command:     req.Command,
		Workdir:     req.Workdir,
		RuntimeID:   req.RuntimeID,
	}
	if req.Ports != nil {
		spec.Ports = *req.Ports
	}
	if req.Volumes != nil {
		spec.Volumes = *req.Volumes
	}
	if req.Env != nil {
		spec.Env = *req.Env
	}
	// docker 默认 autoStart=true,local 默认 autostart=false
	if req.AutoStart != nil {
		spec.AutoStart = *req.AutoStart
	} else if req.Mode == model.AppModeDocker {
		spec.AutoStart = true
	}
	// v0.11 local 应用可选 Python 虚拟环境:runtimeId 须指向 ready 的 python 环境,
	// venvPath 约定 <workdir>/.venv;创建成功后发起 project_init 任务(装依赖,不自动启动)
	useVenv := req.Mode == model.AppModeLocal && req.UseVenv != nil && *req.UseVenv
	if useVenv {
		if req.RuntimeID == nil {
			fail(c, http.StatusBadRequest, "使用虚拟环境必须指定 Python 运行环境")
			return
		}
		if msg := s.validatePythonRuntime(req.RuntimeID); msg != "" {
			fail(c, http.StatusBadRequest, msg)
			return
		}
		spec.VenvPath = filepath.Join(req.Workdir, ".venv")
	}
	// v0.12 仅 mode=local 读取:运行用户 / 环境变量文件 / 守护模式
	if req.Mode == model.AppModeLocal {
		runUser, envFile := "", ""
		if req.RunUser != nil {
			runUser = strings.TrimSpace(*req.RunUser)
		}
		if req.EnvFile != nil {
			envFile = strings.TrimSpace(*req.EnvFile)
		}
		if msg := validateRunUserEnvFile(runUser, envFile); msg != "" {
			fail(c, http.StatusBadRequest, msg)
			return
		}
		spec.RunUser = runUser
		spec.EnvFile = envFile
		spec.AutoRestart = req.AutoRestart != nil && *req.AutoRestart
	}

	app, task, err := s.Panel.Apps.CreateFor(viewer, spec)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "app.create", "app", &app.ID, app.Name, "")
	if useVenv {
		initTask, err := s.Panel.Apps.StartProjectInit(viewer, app, service.ProjectInitOptions{
			CreateVenv:  true,
			InstallDeps: true,
			AutoStart:   false,
		})
		if err != nil {
			respondErr(c, err)
			return
		}
		ok(c, gin.H{"app": app, "taskId": initTask.ID})
		return
	}
	if task != nil {
		ok(c, gin.H{"app": app, "taskId": task.ID})
		return
	}
	ok(c, gin.H{"app": app})
}

// validatePythonRuntime v0.11:runtimeId 须存在且为 ready 状态的 python 运行环境,否则返回错误文案。
func (s *Server) validatePythonRuntime(runtimeID *uint) string {
	rt, err := s.Panel.Runtimes.Get(*runtimeID)
	if err != nil {
		return "运行环境不存在"
	}
	if rt.Status != model.RuntimeStatusReady {
		return fmt.Sprintf("运行环境未就绪: %s %s(%s)", rt.Name, rt.Version, rt.Status)
	}
	if rt.Name != "python" {
		return "仅 Python 运行环境支持虚拟环境"
	}
	return ""
}

// validateRunUserEnvFile v0.12:runUser 非空时须 ≤64 字符且为存在的系统用户;envFile 非空时
// 须绝对路径且 ≤512 字符。违规返回 400 错误文案,合法返回空串(root 要求在进程启动时校验)。
func validateRunUserEnvFile(runUser, envFile string) string {
	if runUser != "" {
		if len(runUser) > 64 {
			return "运行用户不能超过 64 个字符"
		}
		if _, err := user.Lookup(runUser); err != nil {
			return "运行用户不存在: " + runUser
		}
	}
	if envFile != "" {
		if !filepath.IsAbs(envFile) {
			return "环境文件必须为绝对路径"
		}
		if len(envFile) > 512 {
			return "环境文件不能超过 512 个字符"
		}
	}
	return ""
}

// createAppVenv 为本地应用创建 Python 虚拟环境并发起依赖安装(v0.11):
// 权限=归属人或 admin;仅 local 模式、进程未运行、runtimeId 指向 ready python 环境时可用;
// venvPath 空时按 <workdir>/.venv 兜底回填;任务内 venv → requirements.txt 存在则装进 venv,不自动启动。
func (s *Server) createAppVenv(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	app, err := s.Panel.Apps.Get(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if app.Mode != model.AppModeLocal {
		fail(c, http.StatusBadRequest, "仅本地应用支持虚拟环境")
		return
	}
	if app.Status == model.AppStatusRunning {
		fail(c, http.StatusBadRequest, "应用运行中,无法创建虚拟环境")
		return
	}
	if app.RuntimeID == nil {
		fail(c, http.StatusBadRequest, "使用虚拟环境必须指定 Python 运行环境")
		return
	}
	if msg := s.validatePythonRuntime(app.RuntimeID); msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	venvPath := s.Panel.Apps.EnsureVenvPath(app)
	task, err := s.Panel.Apps.StartProjectInit(viewer, app, service.ProjectInitOptions{
		CreateVenv:  true,
		InstallDeps: true,
		AutoStart:   false,
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "app.venv", "app", &app.ID, app.Name, venvPath)
	ok(c, gin.H{"taskId": task.ID})
}

func (s *Server) getApp(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	app, err := s.Panel.Apps.Get(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, app)
}

func (s *Server) updateApp(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req updateAppRequest
	if !bindJSON(c, &req) {
		return
	}
	app, err := s.Panel.Apps.Get(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	upd := service.AppUpdate{
		Description: req.Description,
		Image:       req.Image,
		Ports:       req.Ports,
		Volumes:     req.Volumes,
		Env:         req.Env,
		Command:     req.Command,
		Workdir:     req.Workdir,
		Autostart:   req.Autostart,
	}
	// v0.12 仅 local 应用生效(nil=不修改;运行中修改下次启动生效)
	if app.Mode == model.AppModeLocal {
		runUser, envFile := "", ""
		if req.RunUser != nil {
			runUser = strings.TrimSpace(*req.RunUser)
		}
		if req.EnvFile != nil {
			envFile = strings.TrimSpace(*req.EnvFile)
		}
		if msg := validateRunUserEnvFile(runUser, envFile); msg != "" {
			fail(c, http.StatusBadRequest, msg)
			return
		}
		if req.RunUser != nil {
			upd.RunUser = &runUser
		}
		if req.EnvFile != nil {
			upd.EnvFile = &envFile
		}
		upd.AutoRestart = req.AutoRestart
	}
	updated, err := s.Panel.Apps.Update(app, upd)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "app.update", "app", &updated.ID, updated.Name, "")
	ok(c, updated)
}

func (s *Server) operateApp(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req appOperationRequest
	if !bindJSON(c, &req) {
		return
	}
	viewer := viewerFrom(c)
	app, err := s.Panel.Apps.Get(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	result, task, err := s.Panel.Apps.Operate(viewer, app, req.Operation)
	if err != nil {
		respondErr(c, err)
		return
	}
	switch req.Operation {
	case "start", "stop", "restart":
		s.audit(c, "app."+req.Operation, "app", &id, app.Name, "")
	case "uninstall":
		s.audit(c, "app.delete", "app", &id, app.Name, "")
	}
	if task != nil {
		ok(c, gin.H{"taskId": task.ID})
		return
	}
	ok(c, result)
}

func (s *Server) appLogs(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	app, err := s.Panel.Apps.Get(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	tail := queryTail(c)
	follow := queryFollow(c)

	if app.Mode == model.AppModeDocker {
		if !s.Panel.Docker.Info().Installed {
			fail(c, http.StatusBadRequest, "未安装 Docker")
			return
		}
		name := app.ContainerName
		if name == "" {
			name = service.ContainerNameForApp(app)
		}
		if follow {
			streamCommand(c, func(w *lineWriter) error {
				return s.Panel.Docker.Logs(c.Request.Context(), name, tail, true, w)
			})
			return
		}
		text, err := s.Panel.Docker.LogsText(name, tail)
		if err != nil {
			respondErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(text))
		return
	}

	path := s.Panel.Apps.LocalLogPath(app)
	if follow {
		streamTextFile(c, path, tail)
		return
	}
	plainTextFile(c, path, tail)
}
