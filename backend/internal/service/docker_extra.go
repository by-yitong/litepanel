package service

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// ---------- 参数校验(Docker 管理扩展统一规则) ----------

var (
	// dockerNameRe 统一名字校验(网络/存储卷/仓库名等)。
	dockerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
	// dockerRefRe 镜像引用校验(仓库/名字:tag 可含 : / . - _)。
	dockerRefRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./:-]{0,199}$`)
	// composeNameRe 编排项目名校验(小写)。
	composeNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	// registryURLRe 仓库地址校验(host[:port][/path],不含 scheme)。
	registryURLRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.:-]{2,190}$`)
)

// ValidDockerName 统一名字校验。
func ValidDockerName(s string) bool { return dockerNameRe.MatchString(s) }

// ValidDockerRef 镜像引用校验。
func ValidDockerRef(s string) bool { return dockerRefRe.MatchString(s) }

// ValidComposeName 编排项目名校验。
func ValidComposeName(s string) bool { return composeNameRe.MatchString(s) }

// ValidRegistryURL 仓库地址校验(调用前先去除尾部 /)。
func ValidRegistryURL(s string) bool { return registryURLRe.MatchString(s) }

// composeContentMax 编排文件大小上限(256KB)。
const composeContentMax = 256 * 1024

// dockerBuiltinNetworks 内置网络名(不可创建/删除)。
var dockerBuiltinNetworks = map[string]bool{"bridge": true, "host": true, "none": true}

// dockerNetworkDrivers 允许的网络驱动。
var dockerNetworkDrivers = map[string]bool{"bridge": true, "overlay": true, "macvlan": true, "host": true, "none": true}

// ---------- 服务定义 ----------

// DockerExtraService Docker 管理扩展:镜像/网络/存储卷/compose 编排/镜像仓库/信息。
type DockerExtraService struct {
	DB      *gorm.DB
	Docker  *DockerService
	Tasks   *TaskManager
	dataDir string
}

// NewDockerExtraService 装配 Docker 扩展服务。
func NewDockerExtraService(db *gorm.DB, dataDir string, docker *DockerService, tm *TaskManager) *DockerExtraService {
	return &DockerExtraService{DB: db, Docker: docker, Tasks: tm, dataDir: dataDir}
}

// ---------- B1 镜像 ----------

// DockerImageItem 镜像列表项(docker images JSON 行映射)。
type DockerImageItem struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Size       string `json:"size"`
	CreatedAt  string `json:"createdAt"`
}

type dockerImagesLine struct {
	ID         string `json:"ID"`
	Repository string `json:"Repository"`
	Tag        string `json:"Tag"`
	Size       string `json:"Size"`
	CreatedAt  string `json:"CreatedAt"`
}

// ListImages 镜像列表;未安装 Docker 返回空集合(installed=false)。
func (s *DockerExtraService) ListImages() (installed, compose bool, items []DockerImageItem, err error) {
	info := s.Docker.Info()
	items = []DockerImageItem{}
	if !info.Installed {
		return false, info.Compose, items, nil
	}
	out, err := exec.Command("docker", "images", "--format", "{{json .}}").Output()
	if err != nil {
		return true, info.Compose, nil, Errf(500, "获取镜像列表失败: %v", err)
	}
	for _, line := range splitBytesLines(out) {
		if len(line) == 0 {
			continue
		}
		var raw dockerImagesLine
		if err := json.Unmarshal(line, &raw); err != nil {
			continue
		}
		items = append(items, DockerImageItem{
			ID:         shortDockerID(raw.ID),
			Repository: raw.Repository,
			Tag:        raw.Tag,
			Size:       raw.Size,
			CreatedAt:  raw.CreatedAt,
		})
	}
	return true, info.Compose, items, nil
}

// shortDockerID 截短镜像 ID:去 sha256: 前缀后取 12 位。
func shortDockerID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	return id
}

// RemoveImage 删除镜像(docker rmi -f)。
func (s *DockerExtraService) RemoveImage(ref string) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	if !ValidDockerRef(ref) {
		return Errf(400, "非法镜像引用")
	}
	if out, err := exec.Command("docker", "rmi", "-f", ref).CombinedOutput(); err != nil {
		return Errf(400, "删除镜像失败: %s", trimSpace(string(out)))
	}
	return nil
}

// PullImage 异步拉取镜像;registryID 命中时以仓库地址为前缀。返回任务与最终镜像引用。
func (s *DockerExtraService) PullImage(viewer *Viewer, image string, registryID uint) (*model.Task, string, error) {
	if !s.Docker.Info().Installed {
		return nil, "", ErrDockerNotInstalled
	}
	if !ValidDockerRef(image) {
		return nil, "", Errf(400, "非法镜像引用")
	}
	ref := image
	if registryID != 0 {
		var reg model.DockerRegistry
		if err := s.DB.First(&reg, registryID).Error; err != nil {
			return nil, "", Errf(404, "仓库不存在")
		}
		ref = strings.TrimSuffix(reg.URL, "/") + "/" + image
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeImagePull, "拉取镜像 "+ref, "image", nil)
	if err != nil {
		return nil, "", err
	}
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.Tasks.Exec(ctx, task.ID, log, "", nil, "docker", "pull", ref)
	})
	return task, ref, nil
}

// ---------- B2 网络 ----------

// DockerNetworkItem 网络列表项(docker network ls JSON 行映射;CLI 无的字段给零值)。
type DockerNetworkItem struct {
	Name      string `json:"name"`
	Driver    string `json:"driver"`
	Scope     string `json:"scope"`
	Internal  bool   `json:"internal"`
	CreatedAt string `json:"createdAt"`
}

type dockerNetworkLine struct {
	Name      string `json:"Name"`
	Driver    string `json:"Driver"`
	Scope     string `json:"Scope"`
	Internal  any    `json:"Internal"` // 版本差异:bool 或 "true"/"false" 字符串
	CreatedAt string `json:"CreatedAt"`
}

func networkInternal(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true" || x == "True"
	default:
		return false
	}
}

// ListNetworks 网络列表;未安装 Docker 返回空集合。
func (s *DockerExtraService) ListNetworks() ([]DockerNetworkItem, error) {
	items := []DockerNetworkItem{}
	if !s.Docker.Info().Installed {
		return items, nil
	}
	out, err := exec.Command("docker", "network", "ls", "--format", "{{json .}}").Output()
	if err != nil {
		return nil, Errf(500, "获取网络列表失败: %v", err)
	}
	for _, line := range splitBytesLines(out) {
		if len(line) == 0 {
			continue
		}
		var raw dockerNetworkLine
		if err := json.Unmarshal(line, &raw); err != nil {
			continue
		}
		items = append(items, DockerNetworkItem{
			Name:      raw.Name,
			Driver:    raw.Driver,
			Scope:     raw.Scope,
			Internal:  networkInternal(raw.Internal),
			CreatedAt: raw.CreatedAt,
		})
	}
	return items, nil
}

// CreateNetwork 创建网络;driver 缺省 bridge。
func (s *DockerExtraService) CreateNetwork(name, driver string) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	if !ValidDockerName(name) {
		return Errf(400, "名称不合法: %s", name)
	}
	if dockerBuiltinNetworks[name] {
		return Errf(400, "内置网络不可创建")
	}
	if driver == "" {
		driver = "bridge"
	}
	if !dockerNetworkDrivers[driver] {
		return Errf(400, "不支持的 driver: %s", driver)
	}
	args := []string{"network", "create"}
	if driver != "bridge" {
		args = append(args, "--driver", driver)
	}
	args = append(args, name)
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		return Errf(400, "创建网络失败: %s", trimSpace(string(out)))
	}
	return nil
}

// RemoveNetwork 删除网络。
func (s *DockerExtraService) RemoveNetwork(name string) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	if !ValidDockerName(name) {
		return Errf(400, "名称不合法: %s", name)
	}
	if dockerBuiltinNetworks[name] {
		return Errf(400, "内置网络不可删除")
	}
	if out, err := exec.Command("docker", "network", "rm", name).CombinedOutput(); err != nil {
		return Errf(400, "删除网络失败: %s", trimSpace(string(out)))
	}
	return nil
}

// ---------- B3 存储卷 ----------

// DockerVolumeItem 存储卷列表项(docker volume ls JSON 行映射)。
type DockerVolumeItem struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
}

type dockerVolumeLine struct {
	Name   string `json:"Name"`
	Driver string `json:"Driver"`
}

// ListVolumes 存储卷列表;未安装 Docker 返回空集合。
func (s *DockerExtraService) ListVolumes() ([]DockerVolumeItem, error) {
	items := []DockerVolumeItem{}
	if !s.Docker.Info().Installed {
		return items, nil
	}
	out, err := exec.Command("docker", "volume", "ls", "--format", "{{json .}}").Output()
	if err != nil {
		return nil, Errf(500, "获取存储卷列表失败: %v", err)
	}
	for _, line := range splitBytesLines(out) {
		if len(line) == 0 {
			continue
		}
		var raw dockerVolumeLine
		if err := json.Unmarshal(line, &raw); err != nil {
			continue
		}
		items = append(items, DockerVolumeItem{Name: raw.Name, Driver: raw.Driver})
	}
	return items, nil
}

// CreateVolume 创建存储卷。
func (s *DockerExtraService) CreateVolume(name string) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	if !ValidDockerName(name) {
		return Errf(400, "名称不合法: %s", name)
	}
	if out, err := exec.Command("docker", "volume", "create", name).CombinedOutput(); err != nil {
		return Errf(400, "创建存储卷失败: %s", trimSpace(string(out)))
	}
	return nil
}

// RemoveVolume 删除存储卷。
func (s *DockerExtraService) RemoveVolume(name string) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	if !ValidDockerName(name) {
		return Errf(400, "名称不合法: %s", name)
	}
	if out, err := exec.Command("docker", "volume", "rm", name).CombinedOutput(); err != nil {
		return Errf(400, "删除存储卷失败: %s", trimSpace(string(out)))
	}
	return nil
}

// ---------- B4 容器编排(compose) ----------

// DockerComposeProject 编排项目(source: panel=面板托管 | external=外部)。
type DockerComposeProject struct {
	Name        string   `json:"name"`
	Status      string   `json:"status"`
	Source      string   `json:"source"`
	ConfigFiles []string `json:"configFiles"`
}

type dockerComposeLine struct {
	Name        string `json:"Name"`
	Status      string `json:"Status"`
	ConfigFiles string `json:"ConfigFiles"`
}

// splitComposeConfigFiles compose ls 的 ConfigFiles 为逗号分隔串,归一为切片(契约:数组)。
func splitComposeConfigFiles(s string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// ComposeFile 托管编排的 compose 文件路径。
func (s *DockerExtraService) ComposeFile(name string) string {
	return filepath.Join(s.dataDir, "compose", name, "docker-compose.yml")
}

// managedComposeProjects 扫描托管目录(<DataDir>/compose/<name>/docker-compose.yml)。
func (s *DockerExtraService) managedComposeProjects() []DockerComposeProject {
	items := []DockerComposeProject{}
	root := filepath.Join(s.dataDir, "compose")
	entries, err := os.ReadDir(root)
	if err != nil {
		return items
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		yml := filepath.Join(root, e.Name(), "docker-compose.yml")
		if info, err := os.Stat(yml); err != nil || info.IsDir() {
			continue
		}
		items = append(items, DockerComposeProject{Name: e.Name(), Status: "", Source: "panel", ConfigFiles: []string{yml}})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

// parseComposeLS 解析 docker compose ls --format '{{json .}}' 输出(v2 兼容 JSON 数组或 JSON 行两种形态)。
func parseComposeLS(out []byte) []dockerComposeLine {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '[' {
		var arr []dockerComposeLine
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil
		}
		return arr
	}
	var items []dockerComposeLine
	for _, line := range splitBytesLines(trimmed) {
		if len(line) == 0 {
			continue
		}
		var raw dockerComposeLine
		if err := json.Unmarshal(line, &raw); err != nil {
			continue
		}
		items = append(items, raw)
	}
	return items
}

// composeLS 执行 docker compose ls;compose 不可用或失败时返回 nil。
func (s *DockerExtraService) composeLS() []dockerComposeLine {
	if !s.Docker.Info().Compose {
		return nil
	}
	out, err := exec.Command("docker", "compose", "ls", "--format", "{{json .}}").Output()
	if err != nil {
		return nil
	}
	return parseComposeLS(out)
}

// mergeComposeProjects 合并 compose ls 与托管目录:同名以 panel 为准(source/configFiles 取托管,
// status 在 compose ls 可用时取其实际状态);仅托管目录时 status 置空。
func mergeComposeProjects(cli []dockerComposeLine, managed []DockerComposeProject) []DockerComposeProject {
	managedSet := make(map[string]bool, len(managed))
	out := make([]DockerComposeProject, 0, len(cli)+len(managed))
	for _, m := range managed {
		managedSet[m.Name] = true
		out = append(out, m)
	}
	for _, c := range cli {
		if managedSet[c.Name] {
			for i := range out {
				if out[i].Name == c.Name {
					out[i].Status = c.Status
				}
			}
			continue
		}
		out = append(out, DockerComposeProject{Name: c.Name, Status: c.Status, Source: "external", ConfigFiles: splitComposeConfigFiles(c.ConfigFiles)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ListComposeProjects 编排项目列表(composeAvailable=compose 插件可用;命令不可用/失败时仅托管目录)。
func (s *DockerExtraService) ListComposeProjects() (bool, []DockerComposeProject) {
	managed := s.managedComposeProjects()
	composeAvailable := s.Docker.Info().Compose
	if !composeAvailable {
		return false, managed
	}
	return true, mergeComposeProjects(s.composeLS(), managed)
}

// composeExternalExists 名称是否命中 compose ls(外部项目)。
func (s *DockerExtraService) composeExternalExists(name string) bool {
	for _, c := range s.composeLS() {
		if c.Name == name {
			return true
		}
	}
	return false
}

// GetComposeProject 读取单个编排内容;panel 项目读 yml,外部项目 400,不存在 404。
func (s *DockerExtraService) GetComposeProject(name string) (*DockerComposeProject, string, error) {
	if !ValidComposeName(name) {
		return nil, "", Errf(400, "编排名称不合法: %s", name)
	}
	yml := s.ComposeFile(name)
	if content, err := os.ReadFile(yml); err == nil {
		return &DockerComposeProject{Name: name, Source: "panel", ConfigFiles: []string{yml}}, string(content), nil
	}
	if s.composeExternalExists(name) {
		return nil, "", Errf(400, "外部编排不可编辑")
	}
	return nil, "", Errf(404, "编排不存在")
}

// validateComposeContent 编排内容校验:非空、UTF-8、≤256KB。
func validateComposeContent(content string) error {
	switch {
	case strings.TrimSpace(content) == "":
		return Errf(400, "编排内容不能为空")
	case len(content) > composeContentMax:
		return Errf(400, "编排内容不能超过 256KB")
	case !utf8.Valid([]byte(content)):
		return Errf(400, "编排内容必须是 UTF-8 文本")
	}
	return nil
}

// CreateCompose 新建托管编排。
func (s *DockerExtraService) CreateCompose(name, content string) error {
	if !ValidComposeName(name) {
		return Errf(400, "编排名称不合法: %s", name)
	}
	if _, err := os.Stat(s.ComposeFile(name)); err == nil {
		return Errf(400, "编排已存在: %s", name)
	}
	if err := validateComposeContent(content); err != nil {
		return err
	}
	dir := filepath.Dir(s.ComposeFile(name))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Errf(500, "创建编排目录失败: %v", err)
	}
	if err := os.WriteFile(s.ComposeFile(name), []byte(content), 0o644); err != nil {
		return Errf(500, "写入编排文件失败: %v", err)
	}
	return nil
}

// UpdateCompose 更新托管编排;仅 panel 项目可改(外部 400,不存在 404,同 GET 语义)。
func (s *DockerExtraService) UpdateCompose(name, content string) error {
	if !ValidComposeName(name) {
		return Errf(400, "编排名称不合法: %s", name)
	}
	if _, err := os.Stat(s.ComposeFile(name)); err != nil {
		if s.composeExternalExists(name) {
			return Errf(400, "外部编排不可编辑")
		}
		return Errf(404, "编排不存在")
	}
	if err := validateComposeContent(content); err != nil {
		return err
	}
	if err := os.WriteFile(s.ComposeFile(name), []byte(content), 0o644); err != nil {
		return Errf(500, "写入编排文件失败: %v", err)
	}
	return nil
}

// ComposeOperationArg 操作 → docker compose 参数。
func composeOperationArgs(name, operation string) ([]string, bool) {
	switch operation {
	case "up":
		return []string{"compose", "-p", name, "up", "-d"}, true
	case "stop":
		return []string{"compose", "-p", name, "stop"}, true
	case "down":
		return []string{"compose", "-p", name, "down"}, true
	}
	return nil, false
}

// ComposeOperate 异步执行编排操作(up|stop|down);项目不存在 400。
func (s *DockerExtraService) ComposeOperate(viewer *Viewer, name, operation string) (*model.Task, error) {
	if !s.Docker.Info().Installed {
		return nil, ErrDockerNotInstalled
	}
	if !ValidComposeName(name) {
		return nil, Errf(400, "编排名称不合法: %s", name)
	}
	args, ok := composeOperationArgs(name, operation)
	if !ok {
		return nil, Errf(400, "不支持的操作: %s", operation)
	}
	if _, err := os.Stat(s.ComposeFile(name)); err != nil && !s.composeExternalExists(name) {
		return nil, Errf(400, "编排不存在")
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeComposeOp, "编排 "+name+" "+operation, "compose", nil)
	if err != nil {
		return nil, err
	}
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.Tasks.Exec(ctx, task.ID, log, "", nil, "docker", args...)
	})
	return task, nil
}

// DeleteCompose 删除托管编排:先 down(容错)再删托管目录;仅 panel 项目可删。
func (s *DockerExtraService) DeleteCompose(name string) error {
	if !s.Docker.Info().Installed {
		return ErrDockerNotInstalled
	}
	// 名字必须过正则,否则 ../ 这类输入会经 filepath.Join 清洗逃逸出托管目录
	if !ValidComposeName(name) {
		return Errf(400, "编排名称不合法: %s", name)
	}
	if _, err := os.Stat(s.ComposeFile(name)); err != nil {
		if s.composeExternalExists(name) {
			return Errf(400, "仅面板托管的编排可删除")
		}
		return Errf(404, "编排不存在")
	}
	_, _ = exec.Command("docker", "compose", "-p", name, "down").CombinedOutput() // 容错,失败继续
	if err := os.RemoveAll(filepath.Dir(s.ComposeFile(name))); err != nil {
		return Errf(500, "删除编排目录失败: %v", err)
	}
	return nil
}

// ---------- B5 仓库(registry) ----------

// ListRegistries 仓库列表(id 升序;DB 配置,不依赖 Docker 可用性)。
func (s *DockerExtraService) ListRegistries() ([]model.DockerRegistry, error) {
	items := []model.DockerRegistry{}
	if err := s.DB.Order("id ASC").Find(&items).Error; err != nil {
		return nil, Errf(500, "获取仓库列表失败: %v", err)
	}
	return items, nil
}

// RegistryInput 创建仓库请求。
type RegistryInput struct {
	Name     string
	URL      string
	Username string
	Password string
	Auth     bool
}

// CreateRegistry 创建仓库;auth=true 时先 docker login(失败不落库)。
func (s *DockerExtraService) CreateRegistry(in RegistryInput) (*model.DockerRegistry, error) {
	if !s.Docker.Info().Installed {
		return nil, ErrDockerNotInstalled
	}
	if !ValidDockerName(in.Name) {
		return nil, Errf(400, "名称不合法: %s", in.Name)
	}
	url := strings.TrimSuffix(in.URL, "/")
	if !ValidRegistryURL(url) {
		return nil, Errf(400, "非法仓库地址: %s", in.URL)
	}
	if in.Auth && (strings.TrimSpace(in.Username) == "" || in.Password == "") {
		return nil, Errf(400, "启用认证时用户名与密码必填")
	}
	var count int64
	if err := s.DB.Model(&model.DockerRegistry{}).
		Where("name = ? OR url = ?", in.Name, url).Count(&count).Error; err != nil {
		return nil, Errf(500, "查询仓库失败: %v", err)
	}
	if count > 0 {
		return nil, Errf(400, "名称/地址已存在")
	}
	if in.Auth {
		cmd := exec.Command("docker", "login", "-u", in.Username, "--password-stdin", url)
		cmd.Stdin = strings.NewReader(in.Password)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, Errf(400, "Docker 登录失败: %s", trimSpace(string(out)))
		}
	}
	reg := &model.DockerRegistry{
		Name:     in.Name,
		URL:      url,
		Username: in.Username,
		Password: in.Password,
		Auth:     in.Auth,
	}
	if err := s.DB.Create(reg).Error; err != nil {
		return nil, Errf(500, "保存仓库失败: %v", err)
	}
	return reg, nil
}

// DeleteRegistry 删除仓库;auth=true 时先 docker logout(容错忽略错误)。
func (s *DockerExtraService) DeleteRegistry(id uint) (*model.DockerRegistry, error) {
	var reg model.DockerRegistry
	if err := s.DB.First(&reg, id).Error; err != nil {
		return nil, Errf(404, "仓库不存在")
	}
	if reg.Auth {
		_, _ = exec.Command("docker", "logout", reg.URL).CombinedOutput() // 容错忽略
	}
	if err := s.DB.Delete(&reg).Error; err != nil {
		return nil, Errf(500, "删除仓库失败: %v", err)
	}
	return &reg, nil
}

// ---------- B6 信息(只读) ----------

// DockerInfoDetail Docker 信息卡数据。
type DockerInfoDetail struct {
	Installed         bool     `json:"installed"`
	Version           string   `json:"version"`
	ComposeVersion    string   `json:"composeVersion"`
	Driver            string   `json:"driver"`
	CgroupDriver      string   `json:"cgroupDriver"`
	RootDir           string   `json:"rootDir"`
	ContainersRunning int      `json:"containersRunning"`
	ContainersPaused  int      `json:"containersPaused"`
	ContainersStopped int      `json:"containersStopped"`
	ImagesCount       int      `json:"imagesCount"`
	Mirrors           []string `json:"mirrors"`
}

// InfoDetail 汇总 docker info/version/compose version;未安装时仅 installed=false 其余零值。
func (s *DockerExtraService) InfoDetail() *DockerInfoDetail {
	info := s.Docker.Info()
	detail := &DockerInfoDetail{Installed: info.Installed, Version: info.Version, Mirrors: []string{}}
	if !info.Installed {
		return detail
	}
	if out, err := exec.Command("docker", "info", "--format", "{{json .}}").Output(); err == nil {
		var raw struct {
			Driver            string `json:"Driver"`
			CgroupDriver      string `json:"CgroupDriver"`
			DockerRootDir     string `json:"DockerRootDir"`
			ContainersRunning int    `json:"ContainersRunning"`
			ContainersPaused  int    `json:"ContainersPaused"`
			ContainersStopped int    `json:"ContainersStopped"`
			Images            int    `json:"Images"`
			RegistryConfig    struct {
				Mirrors []string `json:"Mirrors"`
			} `json:"RegistryConfig"`
		}
		if err := json.Unmarshal(out, &raw); err == nil {
			detail.Driver = raw.Driver
			detail.CgroupDriver = raw.CgroupDriver
			detail.RootDir = raw.DockerRootDir
			detail.ContainersRunning = raw.ContainersRunning
			detail.ContainersPaused = raw.ContainersPaused
			detail.ContainersStopped = raw.ContainersStopped
			detail.ImagesCount = raw.Images
			if len(raw.RegistryConfig.Mirrors) > 0 {
				detail.Mirrors = raw.RegistryConfig.Mirrors
			}
		}
	}
	if info.Compose {
		if out, err := exec.Command("docker", "compose", "version", "--short").Output(); err == nil {
			detail.ComposeVersion = trimSpace(string(out))
		}
	}
	return detail
}
