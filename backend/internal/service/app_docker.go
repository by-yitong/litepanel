package service

import (
	"fmt"
	"os/user"
	"path/filepath"
	"strings"
	"unicode"

	"litepanel/internal/model"
)

// ContainerNameForApp 容器命名规则:lp-<id>-<name>。
func ContainerNameForApp(app *model.App) string {
	return fmt.Sprintf("lp-%d-%s", app.ID, app.Name)
}

// BuildRunArgs 构造 `docker run` 参数(纯函数,便于单测):
// docker run -d --name <name> --restart unless-stopped [--label litepanel.owner=<owner>]
//
//	[-p host:container[/udp]]... [-v host:container]... [-e name=value]... <image>
//
// ownerUsername 为归属用户名(v0.5 容器标签 litepanel.owner),为空时不输出 label。
func BuildRunArgs(containerName string, app *model.App, ownerUsername string) []string {
	return buildRunArgs(containerName, app, ownerUsername, "")
}

// buildRunArgs runUser 非空时追加 --user <uid:gid>(普通用户应用强制映射普通身份)。
func buildRunArgs(containerName string, app *model.App, ownerUsername, runUser string) []string {
	args := []string{"run", "-d", "--name", containerName, "--restart", "unless-stopped"}
	if runUser != "" {
		args = append(args, "--user", runUser)
	}
	if ownerUsername != "" {
		args = append(args, "--label", "litepanel.owner="+ownerUsername)
	}
	for _, p := range app.Ports {
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		mapping := fmt.Sprintf("%d:%d", p.Host, p.Container)
		if proto == "udp" {
			mapping += "/udp"
		}
		args = append(args, "-p", mapping)
	}
	for _, v := range app.Volumes {
		args = append(args, "-v", v.Host+":"+v.Container)
	}
	for _, e := range app.Env {
		args = append(args, "-e", e.Name+"="+e.Value)
	}
	args = append(args, app.Image)
	if app.Command != "" {
		args = append(args, dockerSplitCommand(app.Command)...)
	}
	return args
}

// dockerSplitCommand 按空白切分 command,支持单/双引号包裹的参数(如 minio 的 --console-address ":9001")。
func dockerSplitCommand(s string) []string {
	var parts []string
	var cur strings.Builder
	var quote rune
	flush := func() {
		if cur.Len() > 0 {
			parts = append(parts, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case unicode.IsSpace(r):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return parts
}

// dockerStart 启动 docker 应用:旧容器存在则先 rm -f,再用当前配置 run。
func (s *AppService) dockerStart(app *model.App, logWriter *TaskLogger) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	name := app.ContainerName
	if name == "" {
		name = ContainerNameForApp(app)
		app.ContainerName = name
	}
	if s.Docker.Exists(name) {
		if err := s.Docker.RemoveForce(name); err != nil {
			return Errf(500, "删除旧容器失败: %v", err)
		}
	}
	// 运行身份:普通用户创建的容器强制映射普通身份;管理员可配 RunUser(系统用户),
	// 未设置时保持镜像默认用户。
	runUser := ""
	var owner model.User
	if app.UserID != 0 && s.DB.First(&owner, app.UserID).Error == nil && owner.Role != model.RoleAdmin {
		uid := PanelUID(app.UserID)
		runUser = fmt.Sprintf("%d:%d", uid, uid)
		ensureOrdinaryOwnership(filepath.Join(s.Cfg.WWWRoot, owner.Username), uid, nil)
	} else if app.RunUser != "" {
		if u, err := user.Lookup(app.RunUser); err == nil {
			runUser = u.Uid + ":" + u.Gid
		}
	}
	args := buildRunArgs(name, app, s.ownerUsername(app), runUser)
	var out *TaskLogger
	if logWriter != nil {
		out = logWriter
	} else {
		out = &TaskLogger{}
	}
	if err := s.Docker.Run(args, out); err != nil {
		app.Status = model.AppStatusError
		app.Message = fmt.Sprintf("容器启动失败: %v", err)
		s.DB.Save(app)
		return Errf(500, "容器启动失败: %v", err)
	}
	app.Status = model.AppStatusRunning
	app.Message = ""
	s.DB.Save(app)
	return nil
}

// dockerStop 停止 docker 应用容器。
func (s *AppService) dockerStop(app *model.App) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	if app.ContainerName != "" && s.Docker.Exists(app.ContainerName) {
		if err := s.Docker.Operate(app.ContainerName, "stop"); err != nil {
			return err
		}
	}
	app.Status = model.AppStatusStopped
	s.DB.Save(app)
	return nil
}

// dockerRestart 重启 docker 应用;容器不存在时等价于 start。
func (s *AppService) dockerRestart(app *model.App) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	if app.ContainerName != "" && s.Docker.Exists(app.ContainerName) {
		if err := s.Docker.Operate(app.ContainerName, "restart"); err != nil {
			return err
		}
		app.Status = model.AppStatusRunning
		s.DB.Save(app)
		return nil
	}
	return s.dockerStart(app, nil)
}
