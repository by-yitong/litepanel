package service

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"litepanel/internal/model"
)

// Install 异步安装 Docker Engine + Compose 插件(仅管理员,路由层 admin-only)。
// 已可用时报错;CLI 已装但 daemon 未起时只启动服务并校验。
func (s *DockerExtraService) Install(viewer *Viewer) (*model.Task, error) {
	if s.Docker.Info().Installed {
		return nil, Errf(400, "Docker 已安装")
	}
	// 防重:重复点击返回已有安装任务,不重复入队
	task, existed, err := s.Tasks.CreateForDedup(viewer, model.TaskTypeComponentInstall, "安装 Docker", "component", nil)
	if err != nil {
		return nil, err
	}
	if existed {
		return task, nil
	}
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.installDocker(ctx, log, task.ID)
	})
	return task, nil
}

// osRelease 读取 /etc/os-release 的 ID / ID_LIKE / VERSION_CODENAME。
func osRelease() map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return out
}

// dockerInstallScript 按包管理器生成安装脚本:官方 Docker 仓库优先,不可达时回退发行版包。
// 脚本输出全部进任务日志;任一路线成功后统一启动服务并校验版本。
func dockerInstallScript() (string, error) {
	rel := osRelease()
	id, like, codename := rel["ID"], rel["ID_LIKE"], rel["VERSION_CODENAME"]
	switch {
	case lookPathOK("apt-get"):
		distro := "debian"
		if id == "ubuntu" || strings.Contains(like, "ubuntu") {
			distro = "ubuntu"
		}
		if codename == "" {
			codename = "$(. /etc/os-release && echo $VERSION_CODENAME)"
		} else {
			codename = "'" + codename + "'"
		}
		return fmt.Sprintf(`set -u
export DEBIAN_FRONTEND=noninteractive
if command -v docker >/dev/null 2>&1; then
  echo "已检测到 docker CLI,跳过安装,直接启动服务"
else
  echo "路线:官方 Docker 仓库 (%s)"
  apt-get -o DPkg::Lock::Timeout=600 update && apt-get -o DPkg::Lock::Timeout=600 install -y ca-certificates curl gnupg
  install -m 0755 -d /etc/apt/keyrings
  if curl -fsSL https://download.docker.com/linux/%s/gpg -o /etc/apt/keyrings/docker.asc \
     && chmod a+r /etc/apt/keyrings/docker.asc \
     && echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/%s %s stable" > /etc/apt/sources.list.d/docker.list \
     && apt-get -o DPkg::Lock::Timeout=600 update \
     && apt-get -o DPkg::Lock::Timeout=600 install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin; then
    echo "官方仓库安装成功"
  else
    echo "官方仓库不可达或安装失败,回退发行版包 docker.io"
    rm -f /etc/apt/sources.list.d/docker.list
    apt-get -o DPkg::Lock::Timeout=600 update || true
    apt-get -o DPkg::Lock::Timeout=600 install -y docker.io docker-compose-v2 || apt-get -o DPkg::Lock::Timeout=600 install -y docker.io docker-compose
  fi
fi
`, distro, distro, distro, codename), nil
	case lookPathOK("dnf") || lookPathOK("yum"):
		pm := "dnf"
		if !lookPathOK("dnf") {
			pm = "yum"
		}
		repoDistro := "centos"
		if id == "fedora" {
			repoDistro = "fedora"
		} else if id == "rhel" || strings.Contains(like, "rhel") {
			repoDistro = "rhel"
		}
		return fmt.Sprintf(`set -u
if command -v docker >/dev/null 2>&1; then
  echo "已检测到 docker CLI,跳过安装,直接启动服务"
else
  echo "路线:官方 Docker 仓库 (%s)"
  %s -y install dnf-plugins-core 2>/dev/null || %s -y install yum-utils 2>/dev/null || true
  if (%s config-manager --add-repo https://download.docker.com/linux/%s/docker-ce.repo 2>/dev/null \
      || yum-config-manager --add-repo https://download.docker.com/linux/%s/docker-ce.repo) \
     && %s -y install docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin; then
    echo "官方仓库安装成功"
  else
    echo "官方仓库不可达或安装失败,回退发行版包"
    %s -y install docker docker-compose-plugin || %s -y install moby-engine docker-compose || %s -y install docker
  fi
fi
`, repoDistro, pm, pm, pm, repoDistro, repoDistro, pm, pm, pm, pm), nil
	case lookPathOK("apk"):
		return `set -u
if command -v docker >/dev/null 2>&1; then
  echo "已检测到 docker CLI,跳过安装,直接启动服务"
else
  echo "路线:Alpine 发行版包"
  apk --wait 600 add --no-cache docker docker-cli-compose || apk --wait 600 add --no-cache docker docker-compose
fi
`, nil
	default:
		return "", fmt.Errorf("未检测到受支持的包管理器(apt-get/dnf/yum/apk),请手动安装 Docker 后重试")
	}
}

func (s *DockerExtraService) installDocker(ctx context.Context, log *TaskLogger, taskID uint) error {
	script, err := dockerInstallScript()
	if err != nil {
		return err
	}
	env := []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "DEBIAN_FRONTEND=noninteractive"}
	log.Logf("开始安装 Docker Engine + Compose 插件…")
	// 全局包管理器队列:仅包安装脚本段持锁,启动服务/等待 daemon 不占用队列
	release, err := s.Tasks.AcquirePkg(ctx, taskID, log)
	if err != nil {
		return err
	}
	tail := newTailBuffer(32 << 10)
	execErr := s.Tasks.Exec(ctx, taskID, io.MultiWriter(log, tail), "", env, "sh", "-c", script)
	release()
	if execErr != nil {
		return pkgLockReadableError(fmt.Errorf("安装 Docker 失败: %w(详见上方包管理器输出)", execErr), tail.String())
	}
	// 启动服务:systemd 优先,Alpine OpenRC 兜底;失败不直接判死,下面以 daemon 可达为准
	if lookPathOK("systemctl") {
		log.Logf("启动 Docker 服务(systemctl enable --now docker)…")
		_ = s.Tasks.Exec(ctx, taskID, log, "", env, "systemctl", "enable", "--now", "docker")
	} else if lookPathOK("rc-service") {
		_ = s.Tasks.Exec(ctx, taskID, log, "", env, "rc-update", "add", "docker", "default")
		_ = s.Tasks.Exec(ctx, taskID, log, "", env, "rc-service", "docker", "start")
	}
	// 等待 daemon 就绪(最多约 30 秒)
	waitScript := `for i in $(seq 1 30); do docker info >/dev/null 2>&1 && exit 0; sleep 1; done; docker info`
	if err := s.Tasks.Exec(ctx, taskID, log, "", env, "sh", "-c", waitScript); err != nil {
		return fmt.Errorf("Docker 已安装但 daemon 未就绪: %w(可查看 journalctl -u docker)", err)
	}
	if err := s.Tasks.Exec(ctx, taskID, log, "", env, "docker", "version"); err != nil {
		return fmt.Errorf("docker version 校验失败: %w", err)
	}
	composeOK := false
	if err := s.Tasks.Exec(ctx, taskID, log, "", env, "docker", "compose", "version"); err == nil {
		composeOK = true
	} else if lookPathOK("docker-compose") {
		if err := s.Tasks.Exec(ctx, taskID, log, "", env, "docker-compose", "version"); err == nil {
			composeOK = true
			log.Logf("Compose 为独立命令 docker-compose(v1),面板编排功能以 docker compose 插件为准")
		}
	}
	if !composeOK {
		return fmt.Errorf("Docker Engine 已就绪,但 Compose 插件校验失败,请检查安装日志")
	}
	s.Docker.Invalidate()
	info := s.Docker.Info()
	if !info.Installed {
		return fmt.Errorf("安装完成但面板仍检测不到 Docker,请刷新后重试")
	}
	log.Logf("Docker 安装完成: %s", info.Version)
	return nil
}
