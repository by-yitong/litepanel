package service

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

//go:embed catalog.json
var storeCatalogJSON []byte

// storeDataDirToken 卷宿主路径中的数据目录占位符,安装时替换为 cfg.DataDir。
const storeDataDirToken = "{{dataDir}}"

// storePasswordLength generate=true 兜底生成的随机密码长度。
const storePasswordLength = 16

const storePasswordCharset = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// StoreEnvDef 目录模板中的环境变量定义。
type StoreEnvDef struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Generate bool   `json:"generate"`
	Default  string `json:"default,omitempty"` // 固定值环境变量(如 PMA_ARBITRARY=1),用户未提供时使用
}

// StoreAppVersion 目录模板中的单版本安装定义。
type StoreAppVersion struct {
	Image   string                `json:"image"`
	Ports   []model.PortMapping   `json:"ports"`
	Env     []StoreEnvDef         `json:"env"`
	Volumes []model.VolumeMapping `json:"volumes"`
	Command string                `json:"command"`
}

// StoreAppDef 目录中的单个应用定义。
type StoreAppDef struct {
	ID          string                     `json:"id"`
	Name        string                     `json:"name"`
	Category    string                     `json:"category"`
	Description string                     `json:"description"`
	Versions    map[string]StoreAppVersion `json:"versions"`
}

// StoreCatalog 完整目录(catalog.json 反序列化)。
type StoreCatalog struct {
	Apps []StoreAppDef `json:"apps"`
}

// StoreInstalledApp 目录应用下已安装的实例。
type StoreInstalledApp struct {
	AppID   uint   `json:"appId"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// StoreAppSummary 目录列表条目(含已安装状态)。
type StoreAppSummary struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Category    string              `json:"category"`
	Description string              `json:"description"`
	Versions    []string            `json:"versions"`
	Installed   []StoreInstalledApp `json:"installed"`
}

// StoreInstallInput 安装请求参数。
type StoreInstallInput struct {
	AppID   string
	Version string
	Name    string
	Env     map[string]string
	Ports   []model.PortMapping
}

// StoreService 软件商店:目录浏览 + 基于模板的一键安装(复用 AppService)。
type StoreService struct {
	DB      *gorm.DB
	Apps    *AppService
	Cfg     *config.Config
	catalog *StoreCatalog
}

// NewStoreService 构建软件商店服务;catalog.json 随二进制内嵌,解析失败属程序错误直接 panic。
func NewStoreService(db *gorm.DB, apps *AppService, cfg *config.Config) *StoreService {
	catalog, err := storeLoadCatalog()
	if err != nil {
		panic("litepanel: 解析软件商店目录失败: " + err.Error())
	}
	return &StoreService{DB: db, Apps: apps, Cfg: cfg, catalog: catalog}
}

// storeLoadCatalog 解析内嵌目录。
func storeLoadCatalog() (*StoreCatalog, error) {
	var catalog StoreCatalog
	if err := json.Unmarshal(storeCatalogJSON, &catalog); err != nil {
		return nil, err
	}
	return &catalog, nil
}

// Catalog 返回内嵌目录(测试与诊断用)。
func (s *StoreService) Catalog() *StoreCatalog {
	return s.catalog
}

// Get 按 id 查找目录应用,不存在返回 404。
func (s *StoreService) Get(id string) (*StoreAppDef, error) {
	for i := range s.catalog.Apps {
		if s.catalog.Apps[i].ID == id {
			return &s.catalog.Apps[i], nil
		}
	}
	return nil, Errf(404, "目录中不存在应用: %s", id)
}

// SortedVersions 返回排序后的版本号列表(升序)。
func (d *StoreAppDef) SortedVersions() []string {
	versions := make([]string, 0, len(d.Versions))
	for v := range d.Versions {
		versions = append(versions, v)
	}
	sort.Strings(versions)
	return versions
}

// List 返回目录列表,installed 按 store_key 前缀 `<id>@` 匹配已安装实例。
func (s *StoreService) List() ([]StoreAppSummary, error) {
	installedByApp := map[string][]StoreInstalledApp{}
	var apps []model.App
	if err := s.DB.Where("store_key <> ''").Find(&apps).Error; err != nil {
		return nil, Errf(500, "查询已安装应用失败: %v", err)
	}
	for i := range apps {
		key := apps[i].StoreKey
		idx := strings.Index(key, "@")
		if idx <= 0 {
			continue
		}
		id := key[:idx]
		installedByApp[id] = append(installedByApp[id], StoreInstalledApp{
			AppID:   apps[i].ID,
			Name:    apps[i].Name,
			Version: key[idx+1:],
		})
	}

	summaries := make([]StoreAppSummary, 0, len(s.catalog.Apps))
	for i := range s.catalog.Apps {
		def := &s.catalog.Apps[i]
		installed := installedByApp[def.ID]
		if installed == nil {
			installed = []StoreInstalledApp{}
		}
		summaries = append(summaries, StoreAppSummary{
			ID:          def.ID,
			Name:        def.Name,
			Category:    def.Category,
			Description: def.Description,
			Versions:    def.SortedVersions(),
			Installed:   installed,
		})
	}
	return summaries, nil
}

// Install 按目录模板安装:校验 → 组装 AppSpec → 建数据目录 → 复用 AppService.Create → 回写 store_key。
func (s *StoreService) Install(input StoreInstallInput) (*model.App, *model.Task, error) {
	def, err := s.Get(input.AppID)
	if err != nil {
		return nil, nil, err
	}
	ver, ok := def.Versions[input.Version]
	if !ok {
		return nil, nil, Errf(400, "应用 %s 不存在版本 %s", input.AppID, input.Version)
	}

	spec, err := storeAssembleInstall(def, ver, input.Name, input.Env, input.Ports, s.Cfg.DataDir)
	if err != nil {
		return nil, nil, err
	}

	// 仅对数据目录下的宿主路径建目录;固定系统路径(如 docker.sock)不创建。
	// 前缀判断带路径分隔符边界,/datafoo 不会命中 /data。
	dataRoot := filepath.Clean(s.Cfg.DataDir)
	for _, v := range spec.Volumes {
		host := filepath.Clean(v.Host)
		if host == dataRoot || strings.HasPrefix(host, dataRoot+string(filepath.Separator)) {
			if err := os.MkdirAll(v.Host, 0o755); err != nil {
				return nil, nil, Errf(500, "创建数据目录失败 %s: %v", v.Host, err)
			}
		}
	}

	app, task, err := s.Apps.Create(*spec)
	if err != nil {
		return nil, nil, err
	}

	// store_key 回写失败降级为日志告警:应用已创建,返回失败会诱导用户重试装出重复实例
	storeKey := input.AppID + "@" + input.Version
	if err := s.DB.Model(&model.App{}).Where("id = ?", app.ID).Update("store_key", storeKey).Error; err != nil {
		log.Printf("[litepanel] 软件商店回写 store_key 失败 app=%d: %v", app.ID, err)
	} else {
		app.StoreKey = storeKey
	}
	return app, task, nil
}

// storeAssembleInstall 校验请求并组装 AppSpec(纯函数,便于单测):
// env 覆盖/兜底、端口整体替换校验、卷 {{dataDir}} 占位符替换。
func storeAssembleInstall(def *StoreAppDef, ver StoreAppVersion, name string, env map[string]string, ports []model.PortMapping, dataDir string) (*AppSpec, error) {
	if strings.TrimSpace(name) == "" {
		return nil, Errf(400, "应用名称不能为空")
	}

	// 模板外的 env 一律拒绝
	for key := range env {
		known := false
		for _, e := range ver.Env {
			if e.Name == key {
				known = true
				break
			}
		}
		if !known {
			return nil, Errf(400, "不允许的环境变量: %s", key)
		}
	}

	finalEnv := make([]model.EnvVar, 0, len(ver.Env))
	for _, e := range ver.Env {
		// payload 提供非空值 → 覆盖;否则 default → 固定值;required 缺失 → generate 兜底或 400;可选未提供 → 跳过
		if v, ok := env[e.Name]; ok && v != "" {
			finalEnv = append(finalEnv, model.EnvVar{Name: e.Name, Value: v})
			continue
		}
		if e.Default != "" {
			finalEnv = append(finalEnv, model.EnvVar{Name: e.Name, Value: e.Default})
			continue
		}
		if e.Required {
			if e.Generate {
				password, err := storeRandomPassword(storePasswordLength)
				if err != nil {
					return nil, Errf(500, "生成随机密码失败: %v", err)
				}
				finalEnv = append(finalEnv, model.EnvVar{Name: e.Name, Value: password})
				continue
			}
			return nil, Errf(400, "缺少必填环境变量 %s", e.Name)
		}
	}

	finalPorts := ver.Ports
	if len(ports) > 0 {
		validated, err := storeValidatePorts(ports)
		if err != nil {
			return nil, err
		}
		finalPorts = validated
	}

	volumes := make([]model.VolumeMapping, 0, len(ver.Volumes))
	for _, v := range ver.Volumes {
		volumes = append(volumes, model.VolumeMapping{
			Host:      strings.ReplaceAll(v.Host, storeDataDirToken, dataDir),
			Container: v.Container,
		})
	}

	return &AppSpec{
		Name:        name,
		Description: def.Description,
		Mode:        model.AppModeDocker,
		Image:       ver.Image,
		Ports:       finalPorts,
		Volumes:     volumes,
		Env:         finalEnv,
		AutoStart:   true,
		Command:     ver.Command,
	}, nil
}

// storeValidatePorts 校验端口映射结构与范围;空协议归一化为 tcp。
func storeValidatePorts(ports []model.PortMapping) ([]model.PortMapping, error) {
	validated := make([]model.PortMapping, 0, len(ports))
	for _, p := range ports {
		if p.Host < 1 || p.Host > 65535 || p.Container < 1 || p.Container > 65535 {
			return nil, Errf(400, "非法端口映射: %d:%d(端口范围 1-65535)", p.Host, p.Container)
		}
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		if proto != "tcp" && proto != "udp" {
			return nil, Errf(400, "非法端口协议: %s(仅支持 tcp/udp)", p.Protocol)
		}
		p.Protocol = proto
		validated = append(validated, p)
	}
	return validated, nil
}

// storeRandomPassword 生成 n 位随机密码(crypto/rand + 拒绝采样,字母+数字,去掉易混淆字符,无模偏差)。
func storeRandomPassword(n int) (string, error) {
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		// 拒绝采样:256 % len(charset) != 0,丢弃会造成偏差的余数区间的字节
		limit := 256 - (256 % len(storePasswordCharset))
		for _, b := range buf {
			if int(b) >= limit {
				continue
			}
			out = append(out, storePasswordCharset[int(b)%len(storePasswordCharset)])
			if len(out) == n {
				break
			}
		}
	}
	return string(out), nil
}
