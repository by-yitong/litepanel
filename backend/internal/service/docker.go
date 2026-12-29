package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// DockerInfo Docker 可用性信息。
type DockerInfo struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
	Compose   bool   `json:"compose"`
}

// ContainerItem 容器列表项(docker ps JSON 输出映射)。
type ContainerItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Image     string `json:"image"`
	State     string `json:"state"`
	Status    string `json:"status"`
	Ports     string `json:"ports"`
	CreatedAt string `json:"createdAt"`
	Owner     string `json:"owner"`  // litepanel.owner 标签值(v0.6;无标签为空)
	Shared    bool   `json:"shared"` // 当前 viewer 是被共享者而非归属人(v0.7)
}

type dockerPsLine struct {
	ID        string `json:"ID"`
	Names     string `json:"Names"`
	Image     string `json:"Image"`
	State     string `json:"State"`
	Status    string `json:"Status"`
	Ports     string `json:"Ports"`
	CreatedAt string `json:"CreatedAt"`
	Labels    string `json:"Labels"`
}

// dockerOwnerFromLabels 从 docker ps 的 Labels 字段(逗号分隔 k=v)取 litepanel.owner。
func dockerOwnerFromLabels(labels string) string {
	for _, kv := range strings.Split(labels, ",") {
		if name, value, found := strings.Cut(strings.TrimSpace(kv), "="); found && name == "litepanel.owner" {
			return value
		}
	}
	return ""
}

// DockerService 通过 exec docker CLI 集成 Docker,未安装时优雅降级。
type DockerService struct {
	mu      sync.Mutex
	cached  DockerInfo
	checked time.Time
}

func newDockerService() *DockerService {
	return &DockerService{}
}

// Info 返回 Docker 可用性(缓存 30s)。
func (d *DockerService) Info() DockerInfo {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.checked.IsZero() && time.Since(d.checked) < 30*time.Second {
		return d.cached
	}
	d.cached = d.detect()
	d.checked = time.Now()
	return d.cached
}

// Invalidate 清除可用性缓存(安装/启停后立即重新探测)。
func (d *DockerService) Invalidate() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cached = DockerInfo{}
	d.checked = time.Time{}
}

func (d *DockerService) detect() DockerInfo {
	info := DockerInfo{}
	if _, err := exec.LookPath("docker"); err != nil {
		return info
	}
	out, err := exec.Command("docker", "version", "--format", "{{.Server.Version}}").Output()
	if err != nil {
		// CLI 存在但 daemon 不可达(未启动/无权限):按未安装降级
		return info
	}
	info.Installed = true
	info.Version = trimSpace(string(out))
	if err := exec.Command("docker", "compose", "version").Run(); err == nil {
		info.Compose = true
	}
	return info
}

// ErrDockerNotInstalled 未安装 Docker 的统一错误。
var ErrDockerNotInstalled = Errf(400, "未安装 Docker")

// ListContainers 列出全部容器;未安装 Docker 返回空列表。
func (d *DockerService) ListContainers() ([]ContainerItem, error) {
	if !d.Info().Installed {
		return []ContainerItem{}, nil
	}
	out, err := exec.Command("docker", "ps", "-a", "--format", "{{json .}}").Output()
	if err != nil {
		return nil, Errf(500, "获取容器列表失败: %v", err)
	}
	items := []ContainerItem{}
	for _, line := range splitBytesLines(out) {
		if len(line) == 0 {
			continue
		}
		var ps dockerPsLine
		if err := json.Unmarshal(line, &ps); err != nil {
			continue
		}
		items = append(items, ContainerItem{
			ID:        ps.ID,
			Name:      ps.Names,
			Image:     ps.Image,
			State:     ps.State,
			Status:    ps.Status,
			Ports:     ps.Ports,
			CreatedAt: ps.CreatedAt,
			Owner:     dockerOwnerFromLabels(ps.Labels),
		})
	}
	return items, nil
}

// StateByName 返回容器名 → 状态映射(用于应用状态校正)。
func (d *DockerService) StateByName() map[string]string {
	containers, err := d.ListContainers()
	if err != nil {
		return nil
	}
	m := make(map[string]string, len(containers))
	for _, c := range containers {
		m[c.Name] = c.State
	}
	return m
}

// Operate 容器基础操作。
func (d *DockerService) Operate(id, operation string) error {
	if !d.Info().Installed {
		return ErrDockerNotInstalled
	}
	var args []string
	switch operation {
	case "start":
		args = []string{"start", id}
	case "stop":
		args = []string{"stop", id}
	case "restart":
		args = []string{"restart", id}
	case "remove":
		args = []string{"rm", "-f", id}
	default:
		return Errf(400, "不支持的操作: %s", operation)
	}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		return Errf(400, "Docker 操作失败: %s", trimSpace(string(out)))
	}
	return nil
}

// Exists 容器(或容器名)是否存在。
func (d *DockerService) Exists(name string) bool {
	return exec.Command("docker", "inspect", name).Run() == nil
}

// RemoveForce 删除容器(不存在时静默成功)。
func (d *DockerService) RemoveForce(name string) error {
	if out, err := exec.Command("docker", "rm", "-f", name).CombinedOutput(); err != nil {
		return fmt.Errorf("%s", trimSpace(string(out)))
	}
	return nil
}

// Run 根据参数启动容器。
func (d *DockerService) Run(args []string, w io.Writer) error {
	cmd := exec.Command("docker", args...)
	if w != nil {
		cmd.Stdout = w
		cmd.Stderr = w
	}
	return cmd.Run()
}

// Logs 读取容器日志到 w;follow 时阻塞直到 ctx 取消。
func (d *DockerService) Logs(ctx context.Context, id string, tail int, follow bool, w io.Writer) error {
	args := []string{"logs", "--tail", fmt.Sprintf("%d", tail)}
	if follow {
		args = append(args, "-f")
	}
	args = append(args, id)
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout = w
	cmd.Stderr = w
	return cmd.Run()
}

// LogsText 一次性读取容器日志文本。
func (d *DockerService) LogsText(id string, tail int) (string, error) {
	out, err := exec.Command("docker", "logs", "--tail", fmt.Sprintf("%d", tail), id).CombinedOutput()
	if err != nil {
		return "", Errf(400, "读取容器日志失败: %s", trimSpace(string(out)))
	}
	return string(out), nil
}

func splitBytesLines(data []byte) [][]byte {
	var lines [][]byte
	start := 0
	for i, b := range data {
		if b == '\n' {
			line := data[start:i]
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			lines = append(lines, line)
			start = i + 1
		}
	}
	if start < len(data) {
		lines = append(lines, data[start:])
	}
	return lines
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}
