package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// AppSpec 创建应用的完整参数(由 API 层解析默认值后传入)。
type AppSpec struct {
	Name        string
	Description string
	Mode        string
	Image       string
	Ports       []model.PortMapping
	Volumes     []model.VolumeMapping
	Env         []model.EnvVar
	AutoStart   bool
	Command     string
	Workdir     string
	RuntimeID   *uint
	VenvPath    string // v0.11 Python 虚拟环境绝对路径(空=不使用)
	RunUser     string // v0.12 运行用户(空=面板进程用户;设置需面板以 root 运行)
	EnvFile     string // v0.12 环境变量文件绝对路径(空=无;KEY=VALUE 格式)
	AutoRestart bool   // v0.12 守护模式:进程非人为退出时自动拉起
}

// AppUpdate 更新应用的可选字段(nil 表示不修改)。
type AppUpdate struct {
	Description *string
	Image       *string
	Ports       *[]model.PortMapping
	Volumes     *[]model.VolumeMapping
	Env         *[]model.EnvVar
	Command     *string
	Workdir     *string
	Autostart   *bool
	RunUser     *string // v0.12 运行用户(nil=不修改;仅 local 生效,运行中修改下次启动生效)
	EnvFile     *string // v0.12 环境变量文件绝对路径(nil=不修改;仅 local 生效)
	AutoRestart *bool   // v0.12 守护模式(nil=不修改;仅 local 生效)
}

// AppService 应用管理编排:CRUD、生命周期操作、异步安装/卸载。
type AppService struct {
	DB     *gorm.DB
	Cfg    *config.Config
	Tasks  *TaskManager
	Docker *DockerService
	Local  *LocalManager
}

func newAppService(db *gorm.DB, cfg *config.Config, tm *TaskManager, docker *DockerService, local *LocalManager) *AppService {
	return &AppService{DB: db, Cfg: cfg, Tasks: tm, Docker: docker, Local: local}
}

// Get 查询应用(v0.5 归属校验:普通用户访问他人应用按 404 处理),不存在返回 404。
func (s *AppService) Get(viewer *Viewer, id uint) (*model.App, error) {
	var app model.App
	if err := s.DB.First(&app, id).Error; err != nil {
		return nil, Errf(404, "应用不存在")
	}
	if !canAccess(viewer, app.UserID) {
		return nil, Errf(404, "应用不存在")
	}
	s.fillOwner(&app)
	return &app, nil
}

// List 应用列表(v0.5 按 viewer Scope:普通用户仅自己的应用);
// docker 应用在 docker 可用时用容器实际状态校正。
func (s *AppService) List(viewer *Viewer) ([]model.App, error) {
	var apps []model.App
	if err := Scope(s.DB, viewer).Order("id ASC").Find(&apps).Error; err != nil {
		return nil, Errf(500, "查询应用失败: %v", err)
	}
	correctable := func(st string) bool {
		return st == model.AppStatusRunning || st == model.AppStatusStopped || st == model.AppStatusUnknown
	}
	if s.Docker.Info().Installed {
		states := s.Docker.StateByName()
		for i := range apps {
			app := &apps[i]
			if app.Mode != model.AppModeDocker || app.ContainerName == "" || !correctable(app.Status) {
				continue
			}
			state, ok := states[app.ContainerName]
			if !ok {
				continue
			}
			if state == "running" {
				app.Status = model.AppStatusRunning
			} else {
				app.Status = model.AppStatusStopped
			}
		}
	}
	s.fillOwners(apps)
	return apps, nil
}

// fillOwners 批量填充归属用户名(内存 map,避免 N+1)。
func (s *AppService) fillOwners(apps []model.App) {
	ids := make([]uint, 0, len(apps))
	for i := range apps {
		ids = append(ids, apps[i].UserID)
	}
	names := usernamesByIDs(s.DB, ids)
	for i := range apps {
		apps[i].OwnerUsername = names[apps[i].UserID]
	}
}

func (s *AppService) fillOwner(app *model.App) {
	names := usernamesByIDs(s.DB, []uint{app.UserID})
	app.OwnerUsername = names[app.UserID]
}

// ownerUsername 应用归属用户名(容器标签 litepanel.owner 用);查不到为空。
func (s *AppService) ownerUsername(app *model.App) string {
	if app == nil || app.UserID == 0 {
		return ""
	}
	var user model.User
	if err := s.DB.First(&user, app.UserID).Error; err != nil {
		return ""
	}
	return user.Username
}

// Create 创建应用(兼容入口,无归属;软件商店等历史调用方使用)。
func (s *AppService) Create(spec AppSpec) (*model.App, *model.Task, error) {
	return s.CreateFor(nil, spec)
}

// CreateFor 创建应用并归属 viewer(v0.5)。docker 模式返回安装任务;local 模式任务为 nil。
func (s *AppService) CreateFor(viewer *Viewer, spec AppSpec) (*model.App, *model.Task, error) {
	uid := uint(0)
	if viewer != nil {
		uid = viewer.ID
	}
	// 同名校验仅限本人范围(admin 亦按自己的名下应用校验)
	var count int64
	s.DB.Model(&model.App{}).Where("user_id = ? AND name = ?", uid, spec.Name).Count(&count)
	if count > 0 {
		return nil, nil, Errf(400, "应用名称已存在: %s", spec.Name)
	}
	if spec.Mode == model.AppModeDocker {
		if spec.Image == "" {
			return nil, nil, Errf(400, "Docker 应用必须指定镜像")
		}
		if !s.Docker.Info().Installed {
			return nil, nil, ErrDockerNotInstalled
		}
	} else if spec.Mode == model.AppModeLocal {
		if spec.Command == "" {
			return nil, nil, Errf(400, "本地应用必须指定启动命令")
		}
		if spec.Workdir == "" {
			return nil, nil, Errf(400, "本地应用必须指定工作目录")
		}
	} else {
		return nil, nil, Errf(400, "不支持的应用模式: %s", spec.Mode)
	}

	app := &model.App{
		Name:        spec.Name,
		UserID:      uid,
		Description: spec.Description,
		Mode:        spec.Mode,
		Image:       spec.Image,
		Ports:       spec.Ports,
		Volumes:     spec.Volumes,
		Env:         spec.Env,
		Autostart:   spec.AutoStart,
		Command:     spec.Command,
		Workdir:     spec.Workdir,
		RuntimeID:   spec.RuntimeID,
		VenvPath:    spec.VenvPath,
		RunUser:     spec.RunUser,
		EnvFile:     spec.EnvFile,
		AutoRestart: spec.AutoRestart,
	}
	if viewer != nil {
		app.OwnerUsername = viewer.Username
	}
	if spec.Mode == model.AppModeDocker {
		app.Status = model.AppStatusInstalling
	} else {
		app.Status = model.AppStatusStopped
	}
	if err := s.DB.Create(app).Error; err != nil {
		return nil, nil, Errf(500, "创建应用失败: %v", err)
	}

	if spec.Mode == model.AppModeLocal {
		return app, nil, nil
	}

	app.ContainerName = ContainerNameForApp(app)
	s.DB.Save(app)

	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeAppInstall, fmt.Sprintf("安装应用 %s", app.Name), "app", &app.ID)
	if err != nil {
		return nil, nil, err
	}
	installApp := *app
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.installDockerApp(ctx, log, task.ID, &installApp)
	})
	return app, task, nil
}

// installDockerApp 异步安装:docker pull → docker run。
func (s *AppService) installDockerApp(ctx context.Context, log *TaskLogger, taskID uint, app *model.App) error {
	fail := func(err error) error {
		var latest model.App
		if gerr := s.DB.First(&latest, app.ID).Error; gerr == nil {
			latest.Status = model.AppStatusError
			latest.Message = err.Error()
			s.DB.Save(&latest)
		}
		return err
	}
	log.Logf("拉取镜像 %s ...", app.Image)
	if err := s.Tasks.Exec(ctx, taskID, log, "", nil, "docker", "pull", app.Image); err != nil {
		if ctx.Err() != nil {
			return err
		}
		return fail(fmt.Errorf("镜像拉取失败: %w", err))
	}
	log.Logf("启动容器 %s ...", app.ContainerName)
	if err := s.dockerStart(app, log); err != nil {
		return fail(err)
	}
	log.Logf("应用 %s 安装完成", app.Name)
	return nil
}

// Update 更新应用配置;docker 应用仅 stopped 状态可改。
func (s *AppService) Update(app *model.App, req AppUpdate) (*model.App, error) {
	if app.Mode == model.AppModeDocker && app.Status != model.AppStatusStopped {
		return nil, Errf(400, "Docker 应用仅停止状态可修改(当前: %s)", app.Status)
	}
	if req.Description != nil {
		app.Description = *req.Description
	}
	if req.Image != nil {
		if app.Mode == model.AppModeDocker && *req.Image == "" {
			return nil, Errf(400, "Docker 应用必须指定镜像")
		}
		app.Image = *req.Image
	}
	if req.Ports != nil {
		app.Ports = *req.Ports
	}
	if req.Volumes != nil {
		app.Volumes = *req.Volumes
	}
	if req.Env != nil {
		app.Env = *req.Env
	}
	if req.Command != nil {
		if app.Mode == model.AppModeLocal && *req.Command == "" {
			return nil, Errf(400, "本地应用必须指定启动命令")
		}
		app.Command = *req.Command
	}
	if req.Workdir != nil {
		if app.Mode == model.AppModeLocal && *req.Workdir == "" {
			return nil, Errf(400, "本地应用必须指定工作目录")
		}
		app.Workdir = *req.Workdir
	}
	if req.Autostart != nil {
		app.Autostart = *req.Autostart
	}
	if req.RunUser != nil {
		app.RunUser = *req.RunUser
	}
	if req.EnvFile != nil {
		app.EnvFile = *req.EnvFile
	}
	if req.AutoRestart != nil {
		app.AutoRestart = *req.AutoRestart
	}
	if err := s.DB.Save(app).Error; err != nil {
		return nil, Errf(500, "保存应用失败: %v", err)
	}
	return app, nil
}

// Operate 生命周期操作(v0.5 viewer 用于任务发起人快照)。
// start/stop/restart 同步返回应用;uninstall 返回异步任务。
func (s *AppService) Operate(viewer *Viewer, app *model.App, operation string) (*model.App, *model.Task, error) {
	switch operation {
	case "start":
		switch app.Mode {
		case model.AppModeDocker:
			return app, nil, s.dockerStart(app, nil)
		default:
			if err := s.Local.Start(app); err != nil {
				return nil, nil, err
			}
			return app, nil, nil
		}
	case "stop":
		switch app.Mode {
		case model.AppModeDocker:
			return app, nil, s.dockerStop(app)
		default:
			if err := s.Local.Stop(app); err != nil {
				return nil, nil, err
			}
			return app, nil, nil
		}
	case "restart":
		switch app.Mode {
		case model.AppModeDocker:
			return app, nil, s.dockerRestart(app)
		default:
			if err := s.Local.Restart(app); err != nil {
				return nil, nil, err
			}
			return app, nil, nil
		}
	case "uninstall":
		task, err := s.Tasks.CreateFor(viewer, model.TaskTypeAppUninstall, fmt.Sprintf("卸载应用 %s", app.Name), "app", &app.ID)
		if err != nil {
			return nil, nil, err
		}
		uninstallApp := *app
		app.Status = model.AppStatusUninstalling
		s.DB.Save(app)
		s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
			return s.uninstallApp(ctx, log, task.ID, &uninstallApp)
		})
		return nil, task, nil
	default:
		return nil, nil, Errf(400, "不支持的操作: %s", operation)
	}
}

// uninstallApp 异步卸载:docker 删容器保留镜像;local 停进程删目录;最后删除记录。
func (s *AppService) uninstallApp(ctx context.Context, log *TaskLogger, taskID uint, app *model.App) error {
	if app.Mode == model.AppModeDocker {
		if s.Docker.Info().Installed && app.ContainerName != "" {
			log.Logf("删除容器 %s ...", app.ContainerName)
			if err := s.Docker.RemoveForce(app.ContainerName); err != nil {
				log.Logf("删除容器失败(忽略): %v", err)
			}
		}
	} else {
		log.Logf("停止进程并清理应用目录 ...")
		if err := s.Local.Cleanup(app); err != nil {
			return fmt.Errorf("清理应用目录失败: %w", err)
		}
	}
	if err := s.DB.Delete(&model.App{}, app.ID).Error; err != nil {
		return fmt.Errorf("删除应用记录失败: %w", err)
	}
	log.Logf("应用 %s 已卸载", app.Name)
	return nil
}

// LocalLogPath 本地应用日志路径(API 层读取用)。
func (s *AppService) LocalLogPath(app *model.App) string {
	return s.Local.AppLogPath(app)
}

// ProjectInitOptions 项目环境初始化选项(v0.11,project_init 任务)。
type ProjectInitOptions struct {
	CreateVenv  bool   // 创建 Python 虚拟环境(app.VenvPath,空则约定 <workdir>/.venv)
	InstallDeps bool   // 按清单安装依赖(node: package.json→npm install;python: requirements.txt→pip3 install;go/java 无清单跳过)
	AutoStart   bool   // 全部成功后启动应用(启动失败仅记日志,任务仍算成功,状态由 Start 错误路径落库)
	RuntimeName string // 项目类型名(node/go/python/java;app.RuntimeID 为空时用于推断依赖清单)
}

// StartProjectInit 发起异步项目环境初始化任务(v0.11):venv 创建 → 依赖安装 →(可选)启动应用。
// 任务名「初始化项目环境 <应用名>」,targetType=app。
func (s *AppService) StartProjectInit(viewer *Viewer, app *model.App, opts ProjectInitOptions) (*model.Task, error) {
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeProjectInit, fmt.Sprintf("初始化项目环境 %s", app.Name), "app", &app.ID)
	if err != nil {
		return nil, err
	}
	snapshot := *app
	taskID := task.ID
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.runProjectInit(ctx, log, taskID, &snapshot, opts)
	})
	return task, nil
}

// runProjectInit project_init 任务体:依次创建 venv、按清单安装依赖,全部成功后按需启动应用。
// 任一步骤失败 → 返回错误(任务 failed,应用保持 stopped,已建站点不受影响)。
func (s *AppService) runProjectInit(ctx context.Context, log *TaskLogger, taskID uint, app *model.App, opts ProjectInitOptions) error {
	runtimeBin := ""
	rtName := opts.RuntimeName // 项目类型名兜底:app 未关联运行环境时仍能推断依赖清单
	if app.RuntimeID != nil {
		var rt model.Runtime
		if err := s.DB.First(&rt, *app.RuntimeID).Error; err != nil {
			return Errf(400, "运行环境不存在")
		}
		runtimeBin = filepath.Dir(rt.BinPath)
		rtName = rt.Name
	}

	venvBin := ""
	if opts.CreateVenv {
		if rtName != "python" {
			return Errf(400, "仅 Python 运行环境支持虚拟环境")
		}
		venvPath := app.VenvPath
		if venvPath == "" {
			venvPath = filepath.Join(app.Workdir, ".venv")
		}
		log.Logf("创建虚拟环境 %s ...", venvPath)
		env := append(os.Environ(), "PATH="+runtimeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
		python3 := filepath.Join(runtimeBin, "python3")
		if err := s.Tasks.ExecAs(ctx, taskID, log, app.Workdir, env, app.UserID, python3, "-m", "venv", venvPath); err != nil {
			return fmt.Errorf("创建虚拟环境失败: %w", err)
		}
		venvBin = filepath.Join(venvPath, "bin")
	}

	if opts.InstallDeps {
		// PATH 前置顺序:venv bin(优先)→ runtime bin → $PATH
		prefix := ""
		if venvBin != "" {
			prefix += venvBin + string(os.PathListSeparator)
		}
		if runtimeBin != "" {
			prefix += runtimeBin + string(os.PathListSeparator)
		}
		env := append(os.Environ(), "PATH="+prefix+os.Getenv("PATH"))
		var manifest string
		switch rtName {
		case "node":
			manifest = "package.json"
		case "python":
			manifest = "requirements.txt"
		}
		if manifest == "" {
			log.Logf("跳过依赖安装:%s 项目类型无默认依赖清单", rtName)
		} else if _, err := os.Stat(filepath.Join(app.Workdir, manifest)); err != nil {
			log.Logf("跳过依赖安装:未找到 %s", filepath.Join(app.Workdir, manifest))
		} else {
			log.Logf("安装依赖 %s ...", manifest)
			if runtimeBin == "" {
				log.Logf("未关联面板运行环境,使用系统 PATH 中的包管理器")
			}
			// 经 /bin/bash -c 执行:让上面前置的 PATH(venv bin 优先)真正决定 npm/pip3 的解析,
			// 确保 venv 场景依赖装进 venv(Tasks.Exec 裸命令名按面板进程 PATH 解析,不吃注入的 env)
			var cmdStr string
			if rtName == "node" {
				cmdStr = "npm install"
			} else {
				cmdStr = "pip3 install -r requirements.txt"
			}
			if err := s.Tasks.ExecAs(ctx, taskID, log, app.Workdir, env, app.UserID, "/bin/bash", "-c", cmdStr); err != nil {
				return fmt.Errorf("依赖安装失败: %w", err)
			}
		}
	}

	if opts.AutoStart {
		// 任务执行期间记录可能已被其他路径更新,重读最新行再启动
		var latest model.App
		if err := s.DB.First(&latest, app.ID).Error; err == nil {
			app = &latest
		}
		log.Logf("启动应用 %s ...", app.Name)
		if err := s.Local.Start(app); err != nil {
			log.Logf("启动应用失败(忽略,可稍后手动启动): %v", err)
		}
	}
	log.Logf("项目环境初始化完成")
	return nil
}

// EnsureVenvPath venvPath 兜底与落库:空时按约定 <workdir>/.venv 回填并保存,返回生效路径。
func (s *AppService) EnsureVenvPath(app *model.App) string {
	if app.VenvPath == "" {
		app.VenvPath = filepath.Join(app.Workdir, ".venv")
		s.DB.Save(app)
	}
	return app.VenvPath
}

// DataDir 数据目录(设置页展示)。
func (s *AppService) DataDir() string {
	return s.Cfg.DataDir
}
