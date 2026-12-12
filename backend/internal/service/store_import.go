// 1Panel 格式应用商店仓库 → LitePanel 目录条目转换器(纯函数,不落库、不写仓库外文件,
// 便于用临时目录 fixture 单测)。入库(upsert/清理/logo 复制)见 store_source.go。
//
// 仓库布局(1Panel 官方):
//
//	apps/<appKey>/logo.png                     展示 logo
//	apps/<appKey>/data.yml                     应用级元数据(name/type/description…)
//	apps/<appKey>/README.md                    说明文档
//	apps/<appKey>/<version>/docker-compose.yml 单服务编排
//	apps/<appKey>/<version>/data.yml           版本级表单字段(formFields)
//
// 第三方源若为「根目录布局」(无 apps/ 目录、根下直接是含 data.yml 的应用目录)同样支持。
package service

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"litepanel/internal/model"
)

// storeReadmeMax 应用 README 截断上限(16KB)。
const storeReadmeMax = 16 * 1024

// storeDescriptionMax 应用描述截断上限(200 字符)。
const storeDescriptionMax = 200

// storeSkipListMax 同步结果 message 中最多列出的跳过项数。
const storeSkipListMax = 20

// storeEnvVarRe compose 值中的 ${VAR} 环境变量引用。
var storeEnvVarRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// storeCategoryByType 1Panel 应用 type → LitePanel 目录分类映射,未知 type 归入「效率」。
var storeCategoryByType = map[string]string{
	"website":  "效率",
	"runtime":  "开发工具",
	"database": "运维监控",
	"tool":     "开发工具",
	"server":   "运维监控",
}

// storeAppMeta 1Panel 应用级 data.yml(字段宽松解析,未知字段忽略)。
type storeAppMeta struct {
	Key         string `yaml:"key"`
	Name        string `yaml:"name"`
	Type        string `yaml:"type"`
	Description any    `yaml:"description"` // 字符串或 locale map(zh/en)
	Website     string `yaml:"website"`
	GitHub      string `yaml:"github"`
	Document    string `yaml:"document"`
}

// storeFormValue select 型字段的可选项。
type storeFormValue struct {
	Value any `yaml:"value"`
}

// storeFormField 1Panel 版本级 data.yml 的 formFields 条目(child 为嵌套子字段,
// select 型字段的子项里也可能出现 service/apps 依赖)。
type storeFormField struct {
	EnvKey   string           `yaml:"envKey"`
	Type     string           `yaml:"type"` // text|password|number|select|service|apps
	Label    any              `yaml:"label"`
	Default  any              `yaml:"default"`
	Required bool             `yaml:"required"`
	Random   bool             `yaml:"random"`
	Values   []storeFormValue `yaml:"values"`
	Child    []storeFormField `yaml:"child"`
}

// storeVersionMeta 1Panel 版本级 data.yml。
type storeVersionMeta struct {
	FormFields []storeFormField `yaml:"formFields"`
}

// StoreImportApp 单个应用的转换结果(目录行字段 + 版本子行就绪;LogoSrc 为仓库内
// logo.png 绝对路径,空 = 无 logo,复制动作由调用方执行)。
type StoreImportApp struct {
	App     model.StoreApp
	LogoSrc string
}

// StoreImportSkip 被跳过的应用(appKey + 原因,汇总进同步结果 message)。
type StoreImportSkip struct {
	AppKey string
	Reason string
}

// StoreImportRepo 扫描仓库本地目录并逐应用转换:返回(导入结果, 跳过项)。
// apps/ 目录存在时按 1Panel 官方布局遍历 apps/<appKey>/;否则若根下存在含 data.yml
// 的应用目录则按根目录布局遍历(便于第三方源)。
func StoreImportRepo(repoDir string) ([]StoreImportApp, []StoreImportSkip) {
	appDirs := storeRepoAppDirs(repoDir)
	apps := make([]StoreImportApp, 0, len(appDirs))
	skips := make([]StoreImportSkip, 0)
	for _, dir := range appDirs {
		converted, reason := storeImportApp(dir)
		if converted == nil {
			skips = append(skips, StoreImportSkip{AppKey: filepath.Base(dir), Reason: reason})
			continue
		}
		apps = append(apps, *converted)
	}
	return apps, skips
}

// storeRepoAppDirs 取仓库内全部应用目录(按名排序,结果确定)。
func storeRepoAppDirs(repoDir string) []string {
	if entries, err := os.ReadDir(repoDir); err == nil {
		for _, e := range entries {
			if e.IsDir() && e.Name() == "apps" {
				return storeSubDirs(filepath.Join(repoDir, "apps"))
			}
		}
		// 无 apps/ 目录:根目录布局(根下含 data.yml 的目录即应用目录)
		roots := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if info, err := os.Stat(filepath.Join(repoDir, e.Name(), "data.yml")); err == nil && !info.IsDir() {
				roots = append(roots, filepath.Join(repoDir, e.Name()))
			}
		}
		sort.Strings(roots)
		return roots
	}
	return nil
}

// storeSubDirs 列出目录下的直接子目录(排序,跳过隐藏目录)。
func storeSubDirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

// storeImportApp 转换单个应用目录;失败返回 (nil, 原因)。
func storeImportApp(appDir string) (*StoreImportApp, string) {
	appKey := filepath.Base(appDir)
	metaRaw, err := os.ReadFile(filepath.Join(appDir, "data.yml"))
	if err != nil {
		return nil, "应用级 data.yml 缺失"
	}
	var meta storeAppMeta
	if err := yaml.Unmarshal(metaRaw, &meta); err != nil {
		return nil, "应用级 data.yml 解析失败: " + err.Error()
	}

	category, ok := storeCategoryByType[meta.Type]
	if !ok {
		category = "效率" // 未知 type 统一归入效率
	}
	app := model.StoreApp{
		AppKey:      appKey,
		Name:        strings.TrimSpace(meta.Name),
		Category:    category,
		Description: storeLocaleText(meta.Description, storeDescriptionMax),
		Website:     strings.TrimSpace(meta.Website),
		Github:      strings.TrimSpace(meta.GitHub),
		Document:    strings.TrimSpace(meta.Document),
		Source:      model.StoreSourceImport,
		Versions:    nil,
	}
	if app.Name == "" {
		app.Name = appKey
	}

	versionDirs := storeSubDirs(appDir)
	versionSkips := make([]string, 0, len(versionDirs))
	versions := make([]model.StoreAppVersion, 0, len(versionDirs))
	for _, vdir := range versionDirs {
		ver, reason := storeImportVersion(appKey, vdir)
		if ver == nil {
			versionSkips = append(versionSkips, filepath.Base(vdir)+"("+reason+")")
			continue
		}
		versions = append(versions, *ver)
	}
	if len(versions) == 0 {
		if len(versionDirs) == 0 {
			return nil, "无版本目录"
		}
		return nil, "全部版本被跳过: " + strings.Join(versionSkips, "; ")
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i].Version < versions[j].Version })
	app.Versions = versions

	// README(超 16KB 截断)与 logo
	if readme, err := os.ReadFile(filepath.Join(appDir, "README.md")); err == nil {
		app.Readme = storeTruncateRunes(string(readme), storeReadmeMax)
	}
	out := &StoreImportApp{App: app}
	if info, err := os.Stat(filepath.Join(appDir, "logo.png")); err == nil && !info.IsDir() {
		out.LogoSrc = filepath.Join(appDir, "logo.png")
		out.App.Logo = "/api/v1/store/assets/" + appKey + ".png"
	}
	return out, ""
}

// storeImportVersion 转换单个版本目录;失败返回 (nil, 原因)。
func storeImportVersion(appKey, versionDir string) (*model.StoreAppVersion, string) {
	version := filepath.Base(versionDir)
	composeRaw, err := os.ReadFile(filepath.Join(versionDir, "docker-compose.yml"))
	if err != nil {
		return nil, "缺少 docker-compose.yml"
	}
	var compose map[string]any
	if err := yaml.Unmarshal(composeRaw, &compose); err != nil {
		return nil, "docker-compose.yml 解析失败"
	}
	services, _ := compose["services"].(map[string]any)
	if len(services) != 1 {
		return nil, fmt.Sprintf("服务数 %d(仅支持单服务)", len(services))
	}
	var svcName string
	for name := range services {
		svcName = name
	}
	svc, _ := services[svcName].(map[string]any)
	if svc == nil {
		return nil, "服务定义解析失败"
	}
	if _, ok := svc["build"]; ok {
		return nil, "包含 build 构建(仅支持预构建镜像)"
	}

	// 版本级表单字段
	fields := map[string]storeFormField{}
	var vmeta storeVersionMeta
	if raw, err := os.ReadFile(filepath.Join(versionDir, "data.yml")); err == nil {
		if err := yaml.Unmarshal(raw, &vmeta); err != nil {
			return nil, "版本级 data.yml 解析失败"
		}
	}
	if storeFormFieldBlocked(vmeta.FormFields) {
		return nil, "表单依赖外部已装应用(service/apps)"
	}
	for _, f := range vmeta.FormFields {
		if f.EnvKey != "" {
			fields[f.EnvKey] = f
		}
	}

	image, _ := svc["image"].(string)
	if strings.TrimSpace(image) == "" {
		return nil, "服务缺少 image"
	}

	ports, err := storeComposePorts(svc, fields)
	if err != nil {
		return nil, err.Error()
	}
	env := storeComposeEnv(svc, fields)
	volumes := storeComposeVolumes(svc, appKey)
	if _, err := storeValidatePorts(ports); err != nil {
		return nil, err.Error()
	}
	return &model.StoreAppVersion{
		Version: version,
		Image:   image,
		Ports:   ports,
		Env:     env,
		Volumes: volumes,
		Command: storeComposeCommand(svc),
	}, ""
}

// storeFormFieldBlocked 表单字段(含嵌套 child)是否依赖外部已装应用(service/apps)。
func storeFormFieldBlocked(fields []storeFormField) bool {
	for _, f := range fields {
		if f.Type == "service" || f.Type == "apps" {
			return true
		}
		if len(f.Child) > 0 && storeFormFieldBlocked(f.Child) {
			return true
		}
	}
	return false
}

// storeComposePorts 解析服务 ports(短语法 "HOST:CONTAINER[/proto]" 与长语法对象均支持):
// 容器侧端口固定;宿主侧为 ${VAR} 变量时从 formFields 取 envKey 匹配的 default,
// 无匹配字段或无默认值时回退为容器端口。
func storeComposePorts(svc map[string]any, fields map[string]storeFormField) ([]model.PortMapping, error) {
	items, _ := svc["ports"].([]any)
	ports := make([]model.PortMapping, 0, len(items))
	for _, item := range items {
		var hostRaw, containerRaw, proto string
		switch p := item.(type) {
		case string: // 短语法:8080:80[/tcp] 或 IP:8080:80
			hostRaw, containerRaw, proto = storeSplitShortPort(p)
		case map[string]any: // 长语法:{target, published, protocol}
			hostRaw = storeAnyToString(p["published"])
			containerRaw = storeAnyToString(p["target"])
			proto, _ = p["protocol"].(string)
		default:
			continue
		}
		container, err := strconv.Atoi(strings.TrimSpace(containerRaw))
		if err != nil {
			return nil, fmt.Errorf("非法容器端口 %q", containerRaw)
		}
		host, err := storePortHost(hostRaw, container, fields)
		if err != nil {
			return nil, err
		}
		if proto == "" {
			proto = "tcp"
		}
		ports = append(ports, model.PortMapping{Host: host, Container: container, Protocol: proto})
	}
	return ports, nil
}

// storeSplitShortPort 拆短语法端口串,返回(宿主, 容器, 协议)。
func storeSplitShortPort(s string) (host, container, proto string) {
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		proto, s = s[idx+1:], s[:idx]
	}
	parts := strings.Split(s, ":")
	switch len(parts) {
	case 2: // HOST:CONTAINER
		host, container = parts[0], parts[1]
	case 3: // IP:HOST:CONTAINER
		host, container = parts[1], parts[2]
	case 1: // 仅容器端口
		container = parts[0]
	}
	return
}

// storePortHost 解析宿主侧端口:字面量数字直接用;${VAR} 变量按 formFields 的 default;
// 其余情况(空值、无匹配字段、无默认值)回退容器端口。
func storePortHost(raw string, container int, fields map[string]storeFormField) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return container, nil
	}
	if m := storeEnvVarRe.FindStringSubmatch(raw); m != nil {
		if f, ok := fields[m[1]]; ok && f.Default != nil {
			if v, err := strconv.Atoi(strings.TrimSpace(storeAnyToString(f.Default))); err == nil {
				return v, nil
			}
		}
		return container, nil
	}
	if v, err := strconv.Atoi(raw); err == nil {
		return v, nil
	}
	return container, nil
}

// storeComposeEnv 解析服务 environment(map 或列表均支持)为目录 env 定义:
// 字面量值 → 固定 default;${VAR} 值按 formFields 映射为 password(随机生成)/
// select(default 或 values 首项)/其余(default、required);无匹配字段 → 留给用户填写。
func storeComposeEnv(svc map[string]any, fields map[string]storeFormField) []model.StoreEnvDef {
	env := make([]model.StoreEnvDef, 0)
	appendEnv := func(name, value string) {
		if name == "" {
			return
		}
		env = append(env, storeEnvDefFor(name, value, fields))
	}
	switch e := svc["environment"].(type) {
	case map[string]any: // map 形态按键排序,结果确定
		keys := make([]string, 0, len(e))
		for k := range e {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			appendEnv(k, storeAnyToString(e[k]))
		}
	case []any: // 列表形态:KEY=VALUE 或透传 KEY
		for _, item := range e {
			s, ok := item.(string)
			if !ok {
				continue
			}
			if idx := strings.Index(s, "="); idx >= 0 {
				appendEnv(s[:idx], s[idx+1:])
			} else {
				appendEnv(s, "")
			}
		}
	}
	return env
}

// storeEnvDefFor 按值与 formField 定义生成单个 env 定义。
func storeEnvDefFor(name, value string, fields map[string]storeFormField) model.StoreEnvDef {
	def := model.StoreEnvDef{Name: name, Label: name}
	m := storeEnvVarRe.FindStringSubmatch(value)
	if m == nil {
		def.Default = value
		return def
	}
	f, ok := fields[m[1]]
	if !ok {
		return def // 变量无表单字段:留给用户安装时填写
	}
	if label := storeLocaleText(f.Label, 0); label != "" {
		def.Label = label
	}
	switch f.Type {
	case "password":
		def.Required = true
		def.Generate = true
	case "select":
		if f.Default != nil {
			def.Default = storeAnyToString(f.Default)
		} else if len(f.Values) > 0 {
			def.Default = storeAnyToString(f.Values[0].Value)
		}
		def.Required = f.Required
	default:
		if f.Default != nil {
			def.Default = storeAnyToString(f.Default)
		}
		def.Required = f.Required
	}
	return def
}

// storeComposeVolumes 解析服务 volumes:命名卷与相对路径(./x)重写为
// {{dataDir}}/apps/<appKey>/<basename>(安装时由 storeDataDirToken 机制替换),
// 绝对路径原样保留;匿名卷丢弃。container_name/networks/depends_on/restart 不读取即丢弃。
func storeComposeVolumes(svc map[string]any, appKey string) []model.VolumeMapping {
	items, _ := svc["volumes"].([]any)
	volumes := make([]model.VolumeMapping, 0, len(items))
	for _, item := range items {
		var src, dst string
		switch v := item.(type) {
		case string: // 短语法 SRC:DST
			if idx := strings.Index(v, ":"); idx > 0 {
				src, dst = v[:idx], v[idx+1:]
			}
		case map[string]any: // 长语法 {source, target}
			src, _ = v["source"].(string)
			dst, _ = v["target"].(string)
		}
		src, dst = strings.TrimSpace(src), strings.TrimSpace(dst)
		if src == "" || dst == "" {
			continue // 匿名卷/空定义
		}
		host := src
		if !filepath.IsAbs(src) && !strings.HasPrefix(src, "~") {
			// 命名卷或相对路径:收编到数据目录下的应用专属目录
			host = storeDataDirToken + "/apps/" + appKey + "/" + filepath.Base(filepath.Clean(src))
		}
		volumes = append(volumes, model.VolumeMapping{Host: host, Container: dst})
	}
	return volumes
}

// storeComposeCommand 取服务 command(entrypoint 忽略;列表形态按空格连接),无则空串。
func storeComposeCommand(svc map[string]any) string {
	switch cmd := svc["command"].(type) {
	case string:
		return strings.TrimSpace(cmd)
	case []any:
		parts := make([]string, 0, len(cmd))
		for _, p := range cmd {
			parts = append(parts, storeAnyToString(p))
		}
		return strings.Join(parts, " ")
	}
	return ""
}

// storeLocaleText 取 1Panel 的本地化文本(字符串原样;locale map 取 zh 优先、无 zh 取 en),
// max > 0 时按字符数截断。
func storeLocaleText(v any, max int) string {
	var text string
	switch t := v.(type) {
	case string:
		text = strings.TrimSpace(t)
	case map[string]any:
		for _, key := range []string{"zh", "en"} {
			if s, ok := t[key].(string); ok && strings.TrimSpace(s) != "" {
				text = strings.TrimSpace(s)
				break
			}
		}
	}
	if max > 0 {
		text = storeTruncateRunes(text, max)
	}
	return text
}

// storeTruncateRunes 按字符截断(不切断多字节字符)。
func storeTruncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// storeAnyToString YAML 任意标量 → 字符串(数字/布尔按字面)。
func storeAnyToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		return fmt.Sprintf("%v", t)
	}
}

// storeSkipMessage 汇总同步结果 message:「导入 N 个应用,跳过 M 个:appKey:原因; …」,
// 跳过项最多列 storeSkipListMax 个,超出追加「...等 X 个」。
func storeSkipMessage(imported, skipped int, skips []StoreImportSkip) string {
	if skipped == 0 || len(skips) == 0 {
		return fmt.Sprintf("导入 %d 个应用", imported)
	}
	items := make([]string, 0, len(skips))
	for _, s := range skips {
		items = append(items, s.AppKey+":"+s.Reason)
	}
	listed := items
	if len(listed) > storeSkipListMax {
		listed = listed[:storeSkipListMax]
	}
	msg := fmt.Sprintf("导入 %d 个应用,跳过 %d 个:%s", imported, skipped, strings.Join(listed, "; "))
	if len(items) > storeSkipListMax {
		msg += fmt.Sprintf("; ...等 %d 个", len(items))
	}
	return msg
}
