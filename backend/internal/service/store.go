package service

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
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

// StoreEnvDef 目录模板中的环境变量定义(定义挪至 model 包,此处保留别名维持既有引用)。
type StoreEnvDef = model.StoreEnvDef

// StoreAppVersion 目录模板中的单版本安装定义(内嵌 catalog.json 的 JSON 形态)。
type StoreAppVersion struct {
	Image   string                `json:"image"`
	Ports   []model.PortMapping   `json:"ports"`
	Env     []StoreEnvDef         `json:"env"`
	Volumes []model.VolumeMapping `json:"volumes"`
	Command string                `json:"command"`
}

// StoreAppDef 目录中的单个应用定义(用户侧详情/列表的响应形态;versions 为「版本号 → 模板」)。
type StoreAppDef struct {
	ID          string                     `json:"id"`
	Name        string                     `json:"name"`
	Category    string                     `json:"category"`
	Description string                     `json:"description"`
	Logo        string                     `json:"logo"`
	Website     string                     `json:"website"`
	Github      string                     `json:"github"`
	Document    string                     `json:"document"`
	MinConfig   string                     `json:"minConfig"`
	Readme      string                     `json:"readme"`
	Source      string                     `json:"source"`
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
	Logo        string              `json:"logo"`
	Website     string              `json:"website"`
	Github      string              `json:"github"`
	Document    string              `json:"document"`
	MinConfig   string              `json:"minConfig"`
	Readme      string              `json:"readme"`
	Source      string              `json:"source"`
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
// 目录自 v0.17 起动态化:数据源为 store_apps 表,内嵌 catalog.json 仅作启动 seed。
type StoreService struct {
	DB   *gorm.DB
	Apps *AppService
	Cfg  *config.Config
}

// NewStoreService 构建软件商店服务并 seed 内置目录;catalog.json 随二进制内嵌,
// 解析失败属程序错误直接 panic,seed 失败同样属启动期不可恢复错误。
func NewStoreService(db *gorm.DB, apps *AppService, cfg *config.Config) *StoreService {
	s := &StoreService{DB: db, Apps: apps, Cfg: cfg}
	catalog, err := storeLoadCatalog()
	if err != nil {
		panic("litepanel: 解析软件商店目录失败: " + err.Error())
	}
	if err := s.SeedBuiltin(catalog); err != nil {
		panic("litepanel: 软件商店内置目录 seed 失败: " + err.Error())
	}
	return s
}

// storeLoadCatalog 解析内嵌目录。
func storeLoadCatalog() (*StoreCatalog, error) {
	var catalog StoreCatalog
	if err := json.Unmarshal(storeCatalogJSON, &catalog); err != nil {
		return nil, err
	}
	return &catalog, nil
}

// SeedBuiltin 按 AppKey 缺失才插入内置目录条目(Source=builtin):
// 已存在的不覆盖、不删除,管理员改过的内置应用保持原样(幂等,可重复执行)。
// 已存在的 builtin 行对新元数据列(logo/website/github/document/minConfig)做逐列回填:
// 仅当该列为空字符串时 UPDATE 为种子值,管理员填过的值绝不覆盖;manual/import 行不回填。
func (s *StoreService) SeedBuiltin(catalog *StoreCatalog) error {
	for i := range catalog.Apps {
		def := &catalog.Apps[i]
		var existing model.StoreApp
		err := s.DB.Where("app_key = ?", def.ID).First(&existing).Error
		switch {
		case err == nil:
			if err := s.seedBackfillBuiltin(def, &existing); err != nil {
				return err
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
			row := model.StoreApp{
				AppKey:      def.ID,
				Name:        def.Name,
				Category:    def.Category,
				Description: def.Description,
				Logo:        def.Logo,
				Website:     def.Website,
				Github:      def.Github,
				Document:    def.Document,
				MinConfig:   def.MinConfig,
				Source:      model.StoreSourceBuiltin,
				Versions:    storeVersionRows(def),
			}
			if err := s.DB.Create(&row).Error; err != nil {
				return err
			}
		default:
			return err
		}
	}
	return nil
}

// seedBackfillBuiltin 对已存在的 builtin 行做元数据逐列回填:logo/website/github/document/
// minConfig 五列中为空字符串的,以种子值 UPDATE(种子值同样为空则不动);非 builtin 行跳过。
func (s *StoreService) seedBackfillBuiltin(def *StoreAppDef, existing *model.StoreApp) error {
	if existing.Source != model.StoreSourceBuiltin {
		return nil
	}
	updates := map[string]any{}
	if existing.Logo == "" && def.Logo != "" {
		updates["logo"] = def.Logo
	}
	if existing.Website == "" && def.Website != "" {
		updates["website"] = def.Website
	}
	if existing.Github == "" && def.Github != "" {
		updates["github"] = def.Github
	}
	if existing.Document == "" && def.Document != "" {
		updates["document"] = def.Document
	}
	if existing.MinConfig == "" && def.MinConfig != "" {
		updates["min_config"] = def.MinConfig
	}
	if len(updates) == 0 {
		return nil
	}
	return s.DB.Model(&model.StoreApp{}).Where("id = ?", existing.ID).Updates(updates).Error
}

// storeVersionRows 把 catalog.json 的版本 map 转为子表行(版本号升序,env/ports/volumes 保序)。
func storeVersionRows(def *StoreAppDef) []model.StoreAppVersion {
	keys := def.SortedVersions()
	rows := make([]model.StoreAppVersion, 0, len(keys))
	for _, key := range keys {
		ver := def.Versions[key]
		rows = append(rows, model.StoreAppVersion{
			Version: key,
			Image:   ver.Image,
			Ports:   ver.Ports,
			Env:     ver.Env,
			Volumes: ver.Volumes,
			Command: ver.Command,
		})
	}
	return rows
}

// storeDefFromRow DB 行 → 用户侧响应形态(id 即 AppKey,versions 还原为 map)。
func storeDefFromRow(row *model.StoreApp) *StoreAppDef {
	versions := make(map[string]StoreAppVersion, len(row.Versions))
	for i := range row.Versions {
		v := row.Versions[i]
		versions[v.Version] = StoreAppVersion{
			Image:   v.Image,
			Ports:   v.Ports,
			Env:     v.Env,
			Volumes: v.Volumes,
			Command: v.Command,
		}
	}
	return &StoreAppDef{
		ID:          row.AppKey,
		Name:        row.Name,
		Category:    row.Category,
		Description: row.Description,
		Logo:        row.Logo,
		Website:     row.Website,
		Github:      row.Github,
		Document:    row.Document,
		MinConfig:   row.MinConfig,
		Readme:      row.Readme,
		Source:      row.Source,
		Versions:    versions,
	}
}

// Get 按 id(AppKey)从 DB 查找目录应用,不存在返回 404。
func (s *StoreService) Get(id string) (*StoreAppDef, error) {
	var row model.StoreApp
	err := s.DB.Preload("Versions").Where("app_key = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, Errf(404, "目录中不存在应用: %s", id)
	}
	if err != nil {
		return nil, Errf(500, "查询目录应用失败: %v", err)
	}
	return storeDefFromRow(&row), nil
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

// List 返回目录列表(按插入序,builtin 保持 catalog.json 顺序,手工/导入条目排在后),
// installed 按 store_key 前缀 `<id>@` 匹配已安装实例。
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

	var rows []model.StoreApp
	if err := s.DB.Preload("Versions").Order("id ASC").Find(&rows).Error; err != nil {
		return nil, Errf(500, "查询目录应用失败: %v", err)
	}
	summaries := make([]StoreAppSummary, 0, len(rows))
	for i := range rows {
		def := storeDefFromRow(&rows[i])
		installed := installedByApp[def.ID]
		if installed == nil {
			installed = []StoreInstalledApp{}
		}
		summaries = append(summaries, StoreAppSummary{
			ID:          def.ID,
			Name:        def.Name,
			Category:    def.Category,
			Description: def.Description,
			Logo:        def.Logo,
			Website:     def.Website,
			Github:      def.Github,
			Document:    def.Document,
			MinConfig:   def.MinConfig,
			Readme:      def.Readme,
			Source:      def.Source,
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
