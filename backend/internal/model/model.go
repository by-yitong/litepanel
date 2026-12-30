// Package model 定义 GORM 数据模型与状态常量。
package model

import (
	"strings"
	"time"
)

// 应用运行模式
const (
	AppModeDocker = "docker"
	AppModeLocal  = "local"
)

// 应用状态
const (
	AppStatusInstalling   = "installing"
	AppStatusRunning      = "running"
	AppStatusStopped      = "stopped"
	AppStatusUninstalling = "uninstalling"
	AppStatusError        = "error"
	AppStatusUnknown      = "unknown"
)

// 运行环境状态
const (
	RuntimeStatusInstalling   = "installing"
	RuntimeStatusReady        = "ready"
	RuntimeStatusError        = "error"
	RuntimeStatusUninstalling = "uninstalling"
)

// 运行环境编译方式(Runtime.Flavor;空串视为 static)
const (
	RuntimeFlavorStatic = "static" // 预编译分发包安装(默认)
	RuntimeFlavorSource = "source" // 源码编译安装(仅 php;支持 phpize 在线编译扩展)
)

// 任务状态
const (
	TaskStatusPending  = "pending"
	TaskStatusQueued   = "queued" // 等待包管理器队列(软件安装串行排队)
	TaskStatusRunning  = "running"
	TaskStatusSuccess  = "success"
	TaskStatusFailed   = "failed"
	TaskStatusCanceled = "canceled"
)

// 任务类型
const (
	TaskTypeAppInstall       = "app_install"
	TaskTypeAppUninstall     = "app_uninstall"
	TaskTypeRuntimeInstall   = "runtime_install"
	TaskTypeRuntimeUninstall = "runtime_uninstall"
	TaskTypeDependency       = "dependency"
	TaskTypeComponentInstall = "component_install"
	TaskTypeCron             = "cron"
	TaskTypeSysAppInstall    = "sysapp_install"
	TaskTypeSysAppUninstall  = "sysapp_uninstall"
	TaskTypeImagePull        = "image.pull"        // Docker 管理扩展:拉取镜像
	TaskTypeComposeOp        = "compose.op"        // Docker 管理扩展:编排 up/stop/down
	TaskTypeProjectInit      = "project_init"      // v0.11 项目环境初始化(venv 创建/依赖安装)
	TaskTypePhpExtInstall    = "php_ext_install"   // PHP 扩展在线安装(phpize,仅 source flavor)
	TaskTypePhpExtUninstall  = "php_ext_uninstall" // PHP 扩展卸载
	TaskTypeStoreSync        = "store_sync"        // 应用源同步(拉取 1Panel 格式仓库并导入目录)
)

// 计划任务类型
const (
	CronTypeShell = "shell"
	CronTypeURL   = "url"
)

// 站点模式
const (
	SiteModeProxy  = "proxy"
	SiteModeStatic = "static"
)

// 站点类型(前端建站分类;Type→Mode 推导:static/php → static,其余 → proxy)
const (
	SiteTypeStatic = "static"
	SiteTypePHP    = "php"
	SiteTypeNode   = "node"
	SiteTypeGo     = "go"
	SiteTypePython = "python"
	SiteTypeJava   = "java"
	SiteTypeDocker = "docker"
	SiteTypeProxy  = "proxy"
	SiteTypeBinary = "binary" // v0.10.1 二进制站点:建站即建本地进程应用,Nginx 反代 127.0.0.1:<port>
)

// projectSiteTypes v0.11 项目类型站点:建站时由 API 层编排创建本地进程应用(v0.10.1 binary 推广)。
var projectSiteTypes = map[string]bool{
	SiteTypeNode:   true,
	SiteTypeGo:     true,
	SiteTypePython: true,
	SiteTypeJava:   true,
	SiteTypeBinary: true,
}

// IsProjectSiteType 是否为项目类型站点(建站即建本地应用编排覆盖的类型)。
func IsProjectSiteType(t string) bool { return projectSiteTypes[t] }

// 站点 HTTPS 模式
const (
	SiteHTTPSModeAuto   = "auto"
	SiteHTTPSModeHTTP   = "http"
	SiteHTTPSModeManual = "manual"
)

// 用户角色(v0.5)
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// 用户状态(v0.5)
const (
	UserStatusEnabled  = "enabled"
	UserStatusDisabled = "disabled"
)

// 资源共享(v0.7)
const (
	ShareTypeUser     = "user"      // 共享给指定用户
	ShareTypeAll      = "all"       // 共享给所有人
	ShareResSite      = "site"      // 资源类型:站点
	ShareResContainer = "container" // 资源类型:Docker 容器
	SharePermView     = "view"      // 查看(恒有,manage/delete 隐含)
	SharePermManage   = "manage"    // 修改(站点配置/容器启停)
	SharePermDelete   = "delete"    // 卸载/删除
)

// PortMapping 端口映射。
type PortMapping struct {
	Host      int    `json:"host"`
	Container int    `json:"container"`
	Protocol  string `json:"protocol"` // tcp | udp
}

// VolumeMapping 卷映射。
type VolumeMapping struct {
	Host      string `json:"host"`
	Container string `json:"container"`
}

// EnvVar 环境变量。
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// 目录条目来源(StoreApp.Source)
const (
	StoreSourceBuiltin = "builtin" // 内嵌 catalog.json 启动 seed
	StoreSourceManual  = "manual"  // 管理员经 admin API 手工创建
	StoreSourceImport  = "import"  // 外部仓库导入(1Panel 格式应用源)
)

// 应用源同步状态(StoreSource.Status)
const (
	StoreSourceStatusSyncing = "syncing" // 同步任务进行中
	StoreSourceStatusOK      = "ok"      // 最近一次同步成功
	StoreSourceStatusError   = "error"   // 最近一次同步失败(git 失败/导入异常)
)

// StoreApp 应用商店目录条目(动态目录)。
type StoreApp struct {
	ID          uint              `json:"id" gorm:"primaryKey"`
	AppKey      string            `json:"appKey" gorm:"size:64;uniqueIndex"`
	Name        string            `json:"name" gorm:"size:191"`
	Category    string            `json:"category" gorm:"size:64;index"`
	Description string            `json:"description"`
	Logo        string            `json:"logo" gorm:"size:255"`        // 展示用 URL 或 /api/v1/store/assets/<appKey>.png,可空
	Website     string            `json:"website" gorm:"size:255"`     // 官网地址,可空
	Github      string            `json:"github" gorm:"size:255"`      // 开源仓库地址,可空
	Document    string            `json:"document" gorm:"size:255"`    // 项目文档地址,可空
	MinConfig   string            `json:"minConfig" gorm:"size:191"`   // 最低运行配置描述,可空
	Readme      string            `json:"readme"`                      // 说明文本,可空
	Source      string            `json:"source" gorm:"size:32;index"` // builtin|manual|import
	Versions    []StoreAppVersion `json:"versions" gorm:"foreignKey:StoreAppID"`
}

// StoreAppVersion 目录条目的单版本安装定义。
type StoreAppVersion struct {
	ID         uint            `json:"id" gorm:"primaryKey"`
	StoreAppID uint            `json:"appId" gorm:"index"`
	Version    string          `json:"version" gorm:"size:64"`
	Image      string          `json:"image" gorm:"size:255"`
	Ports      []PortMapping   `json:"ports" gorm:"serializer:json"`
	Env        []StoreEnvDef   `json:"env" gorm:"serializer:json"`
	Volumes    []VolumeMapping `json:"volumes" gorm:"serializer:json"`
	Command    string          `json:"command"`
}

// StoreEnvDef 目录中的环境变量定义(从 service 包挪过来,service 包保留别名引用)。
type StoreEnvDef struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Generate bool   `json:"generate"`
	Default  string `json:"default,omitempty"` // 固定值环境变量(如 PMA_ARBITRARY=1),用户未提供时使用
}

// StoreSource 外部应用源(1Panel 格式 git 仓库,管理员配置后由面板拉取并转换入库)。
type StoreSource struct {
	ID         uint       `json:"id" gorm:"primaryKey"`
	Name       string     `json:"name" gorm:"size:191"`
	GitURL     string     `json:"gitUrl" gorm:"size:255"`
	Branch     string     `json:"branch" gorm:"size:64"` // 默认 main
	Status     string     `json:"status" gorm:"size:16"` // syncing|ok|error
	Message    string     `json:"message"`               // 最近一次同步结果/错误
	Imported   int        `json:"imported"`              // 最近一次成功导入数
	Skipped    int        `json:"skipped"`               // 最近一次跳过数
	LastSyncAt *time.Time `json:"lastSyncAt"`            // 最近一次同步完成时间
}

// NavMenuIDs 菜单 id 白名单(顺序即默认序;按用户菜单偏好 GET/PUT /me/preferences 使用)。
// v0.10.1:/apps 菜单移除(docker 应用并入 Docker 页,本地进程应用由站点「二进制」类型承载)。
var NavMenuIDs = []string{
	"/", "/sites", "/databases", "/store", "/docker", "/files", "/trash",
	"/runtimes", "/terminal", "/crons", "/logs", "/waf", "/firewall", "/settings",
}

// IsFixedNavMenu 固定显示、不可隐藏的菜单 id("/")。
func IsFixedNavMenu(id string) bool { return id == "/" || id == "/settings" }

// ValidNavMenuID id 是否在菜单白名单内。
func ValidNavMenuID(id string) bool {
	for _, v := range NavMenuIDs {
		if v == id {
			return true
		}
	}
	return false
}

// AvatarKeys 预设头像键白名单(v0.14 个人信息抽屉;a01..a12 共 12 个,固定集合)。
// 后端只存键字符串,图片渲染完全在客户端。
var AvatarKeys = []string{"a01", "a02", "a03", "a04", "a05", "a06", "a07", "a08", "a09", "a10", "a11", "a12"}

// ValidAvatarKey key 是否为合法预设头像键(PUT /me/profile 白名单校验;空串表示清除,在 handler 单独放行)。
func ValidAvatarKey(key string) bool {
	for _, v := range AvatarKeys {
		if v == key {
			return true
		}
	}
	return false
}

// NavPrefs 按用户菜单偏好(NULL=全默认)。
type NavPrefs struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

// Normalize 规范化:剔除白名单之外的 id、按输入顺序去重;空列表输出为空数组(非 null)。
func (p *NavPrefs) Normalize() {
	valid := make(map[string]struct{}, len(NavMenuIDs))
	for _, id := range NavMenuIDs {
		valid[id] = struct{}{}
	}
	p.Order = normalizeNavIDs(p.Order, valid)
	p.Hidden = normalizeNavIDs(p.Hidden, valid)
}

func normalizeNavIDs(in []string, valid map[string]struct{}) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, id := range in {
		if _, ok := valid[id]; !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// 外观模式(AppearancePrefs.Mode)。
const (
	AppearanceModeDark   = "dark"
	AppearanceModeLight  = "light"
	AppearanceModeSystem = "system" // 跟随操作系统 prefers-color-scheme
)

// AppearancePrefs 按用户外观偏好(NULL=全默认;契约见 docs/api/me-appearance.md)。
type AppearancePrefs struct {
	Mode        string `json:"mode"`        // dark | light | system
	Accent      string `json:"accent"`      // 主题色 #rrggbb(小写)
	BgImage     string `json:"bgImage"`     // 空=无背景;http(s):// 外链;/api/v1/backgrounds/<uid>.jpg=上传
	CardOpacity int    `json:"cardOpacity"` // 卡片/侧栏不透明度 40..100(%)
	Blur        int    `json:"blur"`        // 毛玻璃模糊 0..24(px)
}

// DefaultAppearance 全默认外观(与前端 DEFAULT_APPEARANCE 一致:深色 + blue-600 + 无背景 + 不透明无模糊)。
func DefaultAppearance() *AppearancePrefs {
	return &AppearancePrefs{
		Mode:        AppearanceModeDark,
		Accent:      "#2563eb",
		BgImage:     "",
		CardOpacity: 100,
		Blur:        0,
	}
}

// Normalize 规范化已存外观:空/非法字段回落默认值、数值钳制到合法区间、accent 转小写。
// 读取路径(GET /me/appearance、authMe)恒经此输出,存量/手改的坏数据不下发前端。
func (p *AppearancePrefs) Normalize() *AppearancePrefs {
	out := DefaultAppearance()
	if p == nil {
		return out
	}
	switch p.Mode {
	case AppearanceModeDark, AppearanceModeLight, AppearanceModeSystem:
		out.Mode = p.Mode
	}
	if ValidAccentHex(p.Accent) {
		out.Accent = lowerHex(p.Accent)
	}
	if ValidBgImage(p.BgImage) {
		out.BgImage = p.BgImage
	}
	out.CardOpacity = clampInt(p.CardOpacity, 40, 100)
	if p.CardOpacity == 0 {
		out.CardOpacity = 100 // 零值视为未设置(旧数据/部分写入),不钳到 40
	}
	out.Blur = clampInt(p.Blur, 0, 24)
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func lowerHex(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'F' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// ValidAccentHex accent 是否为 #rrggbb 六位十六进制色。
func ValidAccentHex(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// ValidBgImage bgImage 是否合法:空串 / 本人上传固定路径 / http(s) 外链(≤2048,无空白与引号)。
func ValidBgImage(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 2048 {
		return false
	}
	for _, c := range s {
		if c <= ' ' || c == '"' || c == '\'' || c == '<' || c == '>' || c == '\\' {
			return false
		}
	}
	if isUploadedBgPath(s) {
		return true
	}
	return strings.HasPrefix(s, "https://") && len(s) > len("https://") ||
		strings.HasPrefix(s, "http://") && len(s) > len("http://")
}

// isUploadedBgPath 是否为上传背景固定路径 /api/v1/backgrounds/<纯数字>.jpg。
func isUploadedBgPath(s string) bool {
	const prefix = "/api/v1/backgrounds/"
	if !strings.HasPrefix(s, prefix) || len(s) <= len(prefix)+len(".jpg") {
		return false
	}
	name := s[len(prefix):]
	if name[len(name)-4:] != ".jpg" {
		return false
	}
	for _, c := range name[:len(name)-4] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// User 面板用户。
type User struct {
	ID         uint             `json:"id" gorm:"primaryKey"`
	Username   string           `json:"username" gorm:"uniqueIndex;size:64"`
	Password   string           `json:"-" gorm:"size:128"`
	Role       string           `json:"role" gorm:"size:16;default:user;index"` // admin | user
	Status     string           `json:"status" gorm:"size:16;default:enabled"`  // enabled | disabled
	Avatar     string           `json:"avatar" gorm:"size:64;default:''"`       // 头像三态:空=默认首字母;a01..a12=预设键;/api/v1/avatars/<uid>.png=自定义上传
	NavPrefs   *NavPrefs        `json:"navPrefs" gorm:"serializer:json"`        // 菜单偏好,NULL=全默认
	Appearance *AppearancePrefs `json:"appearance" gorm:"serializer:json"`      // 外观偏好,NULL=全默认
	CreatedAt  time.Time        `json:"createdAt"`
}

// App 应用实例(docker 模式或本地进程模式)。
type App struct {
	ID            uint            `json:"id" gorm:"primaryKey"`
	Name          string          `json:"name" gorm:"size:191;uniqueIndex:idx_apps_user_name,priority:2"` // 每用户内唯一(v0.5)
	UserID        uint            `json:"ownerId" gorm:"index;uniqueIndex:idx_apps_user_name,priority:1"` // 归属用户
	OwnerUsername string          `json:"ownerUsername" gorm:"-"`                                         // 查询时按 user_id 关联填充
	Description   string          `json:"description"`
	Mode          string          `json:"mode" gorm:"size:16;index"`
	Status        string          `json:"status" gorm:"size:16;index"`
	Image         string          `json:"image" gorm:"size:255"`
	Ports         []PortMapping   `json:"ports" gorm:"serializer:json"`
	Volumes       []VolumeMapping `json:"volumes" gorm:"serializer:json"`
	Env           []EnvVar        `json:"env" gorm:"serializer:json"`
	Command       string          `json:"command"`
	Workdir       string          `json:"workdir"`
	RuntimeID     *uint           `json:"runtimeId"`
	VenvPath      string          `json:"venvPath" gorm:"size:512"` // v0.11 Python 虚拟环境绝对路径(空=不使用;约定 <workdir>/.venv)
	RunUser       string          `json:"runUser" gorm:"size:64"`   // v0.12 运行用户(空=面板进程用户;设置需面板以 root 运行)
	EnvFile       string          `json:"envFile" gorm:"size:512"`  // v0.12 环境变量文件绝对路径(空=无;KEY=VALUE 格式)
	AutoRestart   bool            `json:"autoRestart"`              // v0.12 守护模式:进程非人为退出时自动拉起
	Autostart     bool            `json:"autostart"`
	ContainerName string          `json:"containerName" gorm:"size:255"`
	Pid           int             `json:"pid"`
	Message       string          `json:"message"`
	StoreKey      string          `json:"storeKey" gorm:"size:64;index"` // 软件商店来源标识(如 mysql@8.0),手动安装为空
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
}

// Runtime 原生安装的运行环境。
type Runtime struct {
	ID          uint      `json:"id" gorm:"primaryKey"`
	Name        string    `json:"name" gorm:"size:16;index"`
	Version     string    `json:"version" gorm:"size:32"`
	Flavor      string    `json:"flavor" gorm:"size:16;default:''"` // static(空串,预编译)| source(源码编译)
	Status      string    `json:"status" gorm:"size:16;index"`
	InstallPath string    `json:"installPath"`
	BinPath     string    `json:"binPath"`
	IsDefault   bool      `json:"isDefault"`
	Message     string    `json:"message"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Task 异步任务。
type Task struct {
	ID         uint       `json:"id" gorm:"primaryKey"`
	Type       string     `json:"type" gorm:"size:32;index"`
	Name       string     `json:"name" gorm:"size:191"`
	Status     string     `json:"status" gorm:"size:16;index"`
	TargetType string     `json:"targetType" gorm:"size:16"`
	TargetID   *uint      `json:"targetId"`
	Error      string     `json:"error"`
	UserID     uint       `json:"userId" gorm:"index"`     // 发起人(v0.5)
	Username   string     `json:"username" gorm:"size:64"` // 发起人快照(v0.5)
	CreatedAt  time.Time  `json:"createdAt"`
	StartedAt  *time.Time `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
}

// Setting 键值配置(存 JWT secret 等)。
type Setting struct {
	Key   string `json:"key" gorm:"primaryKey;size:64"`
	Value string `json:"value"`
}

// 站点伪静态模板 key(v0.8;custom 为自定义,不在模板列表)
const (
	RewriteCustom = "custom"
)

// SiteRedirect 站点重定向规则(v0.8)。
type SiteRedirect struct {
	ID      uint   `json:"id"`
	Type    string `json:"type"` // host | path
	From    string `json:"from"` // path 型:以 / 开头的前缀(如 /old 或 /old/*);host 型:合法域名条目
	To      string `json:"to"`   // host 型:http(s):// 开头,不含 "{"/"}";path 型:任意非空目标
	Code    int    `json:"code"` // 301|302|307|308
	Enabled bool   `json:"enabled"`
}

// SiteProxyRule 站点路径反代规则(v0.8)。
type SiteProxyRule struct {
	ID      uint   `json:"id"`
	Path    string `json:"path"`   // 以 / 开头、长度>1,前缀匹配以 * 结尾(如 /api/*)
	Target  string `json:"target"` // host:port 或 http(s)://...
	Enabled bool   `json:"enabled"`
}

// SiteHotlink 站点防盗链配置(v0.8;Site.Hotlink 指针,nil=未设置)。
type SiteHotlink struct {
	Enabled    bool     `json:"enabled"`
	AllowEmpty bool     `json:"allowEmpty"` // true=放行空/缺失 Referer
	Domains    []string `json:"domains"`    // Referer 白名单域名,1..20
	Exts       []string `json:"exts"`       // 生效后缀,1..30,^[a-z0-9]{1,8}$
}

// SiteAccessCtl 站点访问限制配置(v0.8;Site.AccessCtl 指针,nil=未设置)。
type SiteAccessCtl struct {
	Mode string   `json:"mode"` // off | allow | deny
	IPs  []string `json:"ips"`  // 合法 IPv4/IPv6 或 CIDR,1..50
}

// WAF 模式
const (
	WafModeDetection = "detection" // 仅记录
	WafModeBlocking  = "blocking"  // 拦截
)

// SiteWaf 站点级 WAF 配置(Site.Waf 指针,nil=未设置=关闭)。
type SiteWaf struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"` // detection | blocking
}

// WafConfig 全局 WAF 配置(单行表,ID=1,启动时 ensure)。
type WafConfig struct {
	ID          uint      `json:"id" gorm:"primaryKey"`
	Enabled     bool      `json:"enabled"`
	DefaultMode string    `json:"defaultMode" gorm:"size:16;default:detection"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// WafEvent WAF 攻击事件(采集器从站点访问日志 litepanel_waf 行解析入库)。
type WafEvent struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	TxID      string    `json:"txId" gorm:"size:32;uniqueIndex"` // nginx $request_id,防重复入库
	SiteID    uint      `json:"siteId" gorm:"index"`
	SiteName  string    `json:"siteName" gorm:"size:255"` // 主域名快照
	ClientIP  string    `json:"clientIp" gorm:"size:64;index"`
	Method    string    `json:"method" gorm:"size:8"`
	URI       string    `json:"uri" gorm:"size:512"`
	RuleIDs   []int     `json:"ruleIds" gorm:"serializer:json"`
	Category  string    `json:"category" gorm:"size:32;index"` // sqli|xss|rce|lfi|rfi|protocol|scanner|other
	Action    string    `json:"action" gorm:"size:16;index"`   // blocked | detected
	Detail    string    `json:"detail" gorm:"size:1024"`
	CreatedAt time.Time `json:"createdAt" gorm:"index"`
}

// Site 网站站点(Nginx 反向代理/静态站点)。
type Site struct {
	ID            uint            `json:"id" gorm:"primaryKey"`
	UserID        uint            `json:"ownerId" gorm:"index"`           // 归属用户(v0.5)
	OwnerUsername string          `json:"ownerUsername" gorm:"-"`         // 查询时按 user_id 关联填充(v0.5)
	Shared        bool            `json:"shared" gorm:"-"`                // 当前 viewer 是被共享者(v0.7)
	SharedPerms   []string        `json:"sharedPerms" gorm:"-"`           // 被共享时享有的权限(view 恒在;序列化前保证非 nil)
	Domains       []string        `json:"domains" gorm:"serializer:json"` // 首项为主域名
	Type          string          `json:"type" gorm:"size:16"`            // static | php | node | go | python | java | docker | proxy | binary
	Mode          string          `json:"mode" gorm:"size:16"`            // proxy | static(服务端按 Type 推导)
	UpstreamAppID *uint           `json:"upstreamAppId"`
	Upstream      string          `json:"upstream"`
	Root          string          `json:"root"`
	RootView      string          `json:"rootView" gorm:"-"`        // 根目录的文件管理器用户视角路径(空=无可跳转目录,如代理站)
	HTTPSMode     string          `json:"httpsMode" gorm:"size:16"` // auto | http | manual
	ListenPort    int             `json:"listenPort"`               // 站点 HTTP 监听端口(0=全局 HTTP 端口,默认 80;非 0 为 1-65535,CDN 回源非标准端口用)
	HttpsPort     int             `json:"httpsPort"`                // 站点 HTTPS 监听端口(0=全局 HTTPS 端口,默认 443;非 0 为 1-65535)
	CertPath      string          `json:"certPath"`
	KeyPath       string          `json:"keyPath"`
	Enabled       bool            `json:"enabled"`
	Remark        string          `json:"remark"`
	RunDir        string          `json:"runDir"`                            // v0.8 运行目录(root 下相对子目录,清洗后不含 ".."、不以 / 开头)
	OpenBasedir   bool            `json:"openBasedir"`                       // v0.8 防跨站(仅 php 站点生效)
	PHPVersion    string          `json:"phpVersion" gorm:"size:16"`         // v0.16 PHP 站点版本(major.minor,如 8.2;仅 type=php 有意义;空=遗留站点,启动时回填默认 minor)
	IndexDocs     []string        `json:"indexDocs" gorm:"serializer:json"`  // v0.8 默认文档(有序)
	RewriteName   string          `json:"rewriteName" gorm:"size:32"`        // v0.8 ""|generic|wordpress|thinkphp|laravel|typecho|discuz_x3|custom
	RewriteCustom string          `json:"rewriteCustom"`                     // v0.8 rewriteName=custom 时的自定义 Nginx 指令(≤2000 字符,server 块内)
	Redirects     []SiteRedirect  `json:"redirects" gorm:"serializer:json"`  // v0.8 重定向规则,≤20 条
	ProxyRules    []SiteProxyRule `json:"proxyRules" gorm:"serializer:json"` // v0.8 路径反代规则,≤20 条
	Hotlink       *SiteHotlink    `json:"hotlink" gorm:"serializer:json"`    // v0.8 防盗链(nil=未设置)
	AccessCtl     *SiteAccessCtl  `json:"accessCtl" gorm:"serializer:json"`  // v0.8 访问限制(nil=未设置)
	Waf           *SiteWaf        `json:"waf" gorm:"serializer:json"`        // WAF 站点级开关(nil=未设置=关闭)
	RawMode       bool            `json:"rawMode"`                           // v0.8 配置文件手改标记
	OpenPort      bool            `json:"openPort"`                          // v0.12 项目站点建站时已在防火墙放行端口(删除站点时据此回收规则)
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
}

// NormalizeConfigFields v0.8 序列化前兜底:数组型 JSON 字段恒非 nil(响应输出 [] 而非 null);
// Hotlink/AccessCtl 保持指针语义(nil=未设置),不做处理。
func (s *Site) NormalizeConfigFields() {
	if s.IndexDocs == nil {
		s.IndexDocs = []string{}
	}
	if s.Redirects == nil {
		s.Redirects = []SiteRedirect{}
	}
	if s.ProxyRules == nil {
		s.ProxyRules = []SiteProxyRule{}
	}
}

// CronJob 计划任务(cron 表达式驱动,执行复用任务中心)。
type CronJob struct {
	ID            uint       `json:"id" gorm:"primaryKey"`
	UserID        uint       `json:"ownerId" gorm:"index;uniqueIndex:idx_crons_user_name,priority:1"` // 归属用户(v0.6)
	OwnerUsername string     `json:"ownerUsername" gorm:"-"`                                          // 查询时按 user_id 关联填充(v0.6)
	Name          string     `json:"name" gorm:"size:191;uniqueIndex:idx_crons_user_name,priority:2"`
	Spec          string     `json:"spec" gorm:"size:32"` // 5 字段 cron 表达式(分 时 日 月 周)
	Type          string     `json:"type" gorm:"size:16"` // shell | url
	Command       string     `json:"command"`             // shell 脚本内容或 URL
	Enabled       bool       `json:"enabled"`
	LastRunAt     *time.Time `json:"lastRunAt"`
	LastStatus    string     `json:"lastStatus" gorm:"size:16"` // running | success | failed
	LastTaskID    *uint      `json:"lastTaskId"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

// DbServer 数据库服务器(MySQL/MariaDB、PostgreSQL、Redis,docker 容器或远程主机)。
type DbServer struct {
	ID            uint      `json:"id" gorm:"primaryKey"`
	Name          string    `json:"name" gorm:"uniqueIndex;size:64"`
	Type          string    `json:"type" gorm:"size:16;default:mysql"` // mysql(存量默认) | postgres | redis
	Kind          string    `json:"kind" gorm:"size:16"`               // docker | remote
	Host          string    `json:"host" gorm:"size:255"`
	Port          int       `json:"port"`
	ContainerName string    `json:"containerName" gorm:"size:255"`
	Username      string    `json:"username" gorm:"size:64"`
	Password      string    `json:"-" gorm:"size:128"`
	Remark        string    `json:"remark"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// 系统软件状态(系统软件商店)
const (
	SysAppStatusInstalling = "installing"
	SysAppStatusInstalled  = "installed"
	SysAppStatusError      = "error"
)

// SysApp 系统软件商店安装的原生系统软件(全机共用,不按用户归属)。
type SysApp struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	AppID     string    `json:"appId" gorm:"size:32;uniqueIndex"`
	Name      string    `json:"name" gorm:"size:64"`
	Status    string    `json:"status" gorm:"size:16;index"` // installing/installed/error
	Version   string    `json:"version" gorm:"size:64"`
	Password  string    `json:"password" gorm:"size:128"` // 仅含密码概念的软件;安装时用户输入或随机生成
	Message   string    `json:"message"`
	Package   string    `json:"package" gorm:"size:64"` // 实际安装的包名(apt 回退时与目录默认不同)
	Service   string    `json:"service" gorm:"size:64"` // 实际管理的 systemd unit
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// DbDatabase 数据库归属记录(v0.6):普通用户在 DbServer 上创建的库,按用户隔离可见。
// v0.8:新增每库专属账号记账(建库时自动创建同名账号并授权;密码明文仅面板内展示/复制;
// 存量行为空 = 历史库,无账号操作)。
type DbDatabase struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	ServerID  uint      `json:"serverId" gorm:"index;uniqueIndex:idx_dbd_server_name,priority:1"`
	Name      string    `json:"name" gorm:"size:64;uniqueIndex:idx_dbd_server_name,priority:2"`
	UserID    uint      `json:"ownerId" gorm:"index"`
	Username  string    `json:"username" gorm:"size:80"`  // 每库专属账号(mysql 用户名/PG 角色;空=历史行)
	Password  string    `json:"password" gorm:"size:128"` // 专属账号密码(面板记账;空=历史行)
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// DbSqlite SQLite 文件库(<DataDir>/sqlite/<name>.db,sqlite3 CLI 管理;按归属用户隔离)。
type DbSqlite struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Name      string    `json:"name" gorm:"uniqueIndex;size:64"` // 白名单 [A-Za-z0-9_],文件路径由它推导
	UserID    uint      `json:"ownerId" gorm:"index"`
	OwnerName string    `json:"ownerName" gorm:"-"` // 查询时按 user_id 关联填充
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AuditLog 操作日志(v0.5):全部写操作成功后落库。
type AuditLog struct {
	ID         uint      `json:"id" gorm:"primaryKey"`
	UserID     uint      `json:"userId" gorm:"index"`
	Username   string    `json:"username" gorm:"size:64"`     // 快照
	Action     string    `json:"action" gorm:"size:64;index"` // 如 site.enable
	TargetType string    `json:"targetType" gorm:"size:16"`   // app|site|runtime|container|component|user|image|store
	TargetID   *uint     `json:"targetId"`
	TargetName string    `json:"targetName" gorm:"size:255"`
	Detail     string    `json:"detail" gorm:"size:255"`
	Source     string    `json:"source" gorm:"size:16;index"` // web|api|cli|mcp(存量行为空,视为 web)
	TokenName  string    `json:"tokenName" gorm:"size:64"`    // API Token 名称快照(web 来源为空)
	CreatedAt  time.Time `json:"createdAt"`
}

// API Token 权限范围与请求来源。
const (
	TokenScopeRead  = "read"  // 只读:非 GET/HEAD 请求一律 403(POST /apply dryRun 除外)
	TokenScopeWrite = "write" // 可写:受 RequireApproval 写审批约束

	SourceWeb = "web" // JWT 网页/App 登录态
	SourceAPI = "api" // API Token(默认来源)
	SourceCLI = "cli" // API Token + X-LitePanel-Source: cli
	SourceMCP = "mcp" // API Token + X-LitePanel-Source: mcp
)

// ApiToken API 访问令牌:明文格式 lp_<48 位 hex>,库里只存 sha256 哈希,
// 明文仅在创建响应中显示一次;Prefix 为明文前 8 位,供列表辨认。
type ApiToken struct {
	ID              uint       `json:"id" gorm:"primaryKey"`
	UserID          uint       `json:"userId" gorm:"index"`
	Name            string     `json:"name" gorm:"size:64"`
	TokenHash       string     `json:"-" gorm:"size:64;uniqueIndex"` // sha256(明文) hex,不下发
	Prefix          string     `json:"prefix" gorm:"size:16"`        // 明文前 8 位,如 lp_ab12
	Scope           string     `json:"scope" gorm:"size:8"`          // read|write
	RequireApproval bool       `json:"requireApproval"`              // 写请求需人工审批后重放
	LastUsedAt      *time.Time `json:"lastUsedAt"`
	ExpiresAt       *time.Time `json:"expiresAt"` // nil=永不过期
	CreatedAt       time.Time  `json:"createdAt"`
}

// 写审批状态。
const (
	ApprovalStatusPending  = "pending"  // 待人工决定
	ApprovalStatusApproved = "approved" // 已批准、重放执行中(中间态)
	ApprovalStatusRejected = "rejected" // 已拒绝,不执行
	ApprovalStatusExecuted = "executed" // 已批准并重放完成(结果见 ResultStatus/ResultBody)
)

// PendingApproval 写审批记录:RequireApproval 的 token 发起写请求时不直接执行,
// 原请求(method/path/query/body)落库待批;批准后由服务内部重放并记录结果。
// TokenID/ContentType 为重放所需的内部字段(校验 token 仍有效、还原请求头)。
type PendingApproval struct {
	ID           uint       `json:"id" gorm:"primaryKey"`
	UserID       uint       `json:"userId" gorm:"index"`
	TokenID      uint       `json:"tokenId" gorm:"index"`
	TokenName    string     `json:"tokenName" gorm:"size:64"` // 快照
	Method       string     `json:"method" gorm:"size:8"`
	Path         string     `json:"path" gorm:"size:512"`
	Query        string     `json:"query" gorm:"size:1024"`
	Body         string     `json:"body"` // 原请求体(截断上限见 service)
	ContentType  string     `json:"-" gorm:"size:128"`
	Source       string     `json:"source" gorm:"size:16"` // api|cli|mcp
	Status       string     `json:"status" gorm:"size:16;index"`
	CreatedAt    time.Time  `json:"createdAt"`
	DecidedAt    *time.Time `json:"decidedAt"`
	ExecutedAt   *time.Time `json:"executedAt"`
	ResultStatus int        `json:"resultStatus"` // 重放响应 HTTP 状态码(0=未执行)
	ResultBody   string     `json:"resultBody"`   // 重放响应体(截断)
}

// ShareGrant 资源共享授权(v0.7):站点/容器共享给指定用户或所有人。
type ShareGrant struct {
	ID             uint      `json:"id" gorm:"primaryKey"`
	TargetType     string    `json:"targetType" gorm:"size:8;uniqueIndex:idx_shares_target,priority:1"`    // user | all
	TargetUserID   uint      `json:"targetUserId" gorm:"uniqueIndex:idx_shares_target,priority:2"`         // all 时为 0
	ResourceType   string    `json:"resourceType" gorm:"size:16;uniqueIndex:idx_shares_target,priority:3"` // site | container
	ResourceKey    string    `json:"resourceKey" gorm:"size:191;uniqueIndex:idx_shares_target,priority:4"` // site: 站点 ID 十进制;container: 容器短 ID
	OwnerUserID    uint      `json:"ownerUserId" gorm:"index"`                                             // 共享发起人快照
	Perms          string    `json:"perms" gorm:"size:64"`                                                 // 逗号分隔,恒含 view,如 "view,manage"
	OwnerUsername  string    `json:"ownerUsername" gorm:"-"`
	TargetUsername string    `json:"targetUsername" gorm:"-"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// AuthSession 设备会话(v0.13):服务端可吊销的登录态;令牌 claims 里的 sid 指向本表。
// ID 为 32 字节随机数的 hex(64 字符);RevokedAt 非 nil 即已吊销(改密/禁用/登出/手动移除)。
type AuthSession struct {
	ID         string     `json:"id" gorm:"primaryKey;size:64"` // 32 字节 hex
	UserID     uint       `json:"userId" gorm:"index"`          // 归属用户
	Username   string     `json:"username" gorm:"size:64"`      // 冗余快照,便于 admin 列表
	DeviceType string     `json:"deviceType" gorm:"size:8"`     // app | web
	DeviceName string     `json:"deviceName" gorm:"size:128"`   // 设备名(登录时传入,超长截断)
	CreatedAt  time.Time  `json:"createdAt"`
	LastSeenAt time.Time  `json:"lastSeenAt"` // 最近使用时间(>60s 节流更新)
	RevokedAt  *time.Time `json:"revokedAt"`
}

// DockerRegistry Docker 镜像仓库(Docker 管理扩展;拉取镜像时可选用其地址前缀)。
type DockerRegistry struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Name      string    `json:"name" gorm:"uniqueIndex;size:64"`
	URL       string    `json:"url" gorm:"uniqueIndex;size:191"`
	Username  string    `json:"username" gorm:"size:128"`
	Password  string    `json:"-" gorm:"size:255"`
	Auth      bool      `json:"auth"`
	CreatedAt time.Time `json:"createdAt"`
}

// FileTrashItem 文件回收站条目:文件管理器删除默认入站,移入 <DataDir>/trash/files/<key>/
// (目录内保 basename 与原名一致,便于人工找回);过期或彻底删除时清理存储与行。
type FileTrashItem struct {
	ID            uint      `json:"id" gorm:"primaryKey"`
	Name          string    `json:"name" gorm:"size:255"`         // 原文件/目录名(basename)
	OrigPath      string    `json:"-" gorm:"size:512"`            // 删除时的服务器绝对路径(恢复目标)
	OrigPathView  string    `json:"origPathView" gorm:"size:512"` // 删除时的用户视角路径(展示用;admin=绝对路径)
	StorePath     string    `json:"-" gorm:"size:512"`            // 回收站存储目录(服务器绝对路径)
	IsDir         bool      `json:"isDir"`
	Size          int64     `json:"size"`                         // 文件字节;目录=递归字节总数
	UserID        uint      `json:"ownerId" gorm:"index"`         // 归属用户(入站人)
	OwnerUsername string    `json:"ownerUsername" gorm:"size:64"` // 归属用户名快照
	DeletedAt     time.Time `json:"deletedAt" gorm:"index"`
	ExpiresAt     time.Time `json:"expiresAt" gorm:"index"` // 入站时按当时保留天数固化
}

// DbTrashItem 数据库回收站条目:删库默认入站。mysql/postgres 存整库 dump(dump.sql),
// sqlite 存 <name>.db 及伴生 -wal/-shm;恢复时重建库/账号/归属行并重放。
type DbTrashItem struct {
	ID            uint      `json:"id" gorm:"primaryKey"`
	ServerID      uint      `json:"serverId" gorm:"index"`        // 所属 DbServer;sqlite 恒 0
	ServerName    string    `json:"serverName" gorm:"size:64"`    // 服务器名快照;sqlite 恒空串
	DbType        string    `json:"dbType" gorm:"size:16"`        // mysql | postgres | sqlite
	Name          string    `json:"name" gorm:"size:64"`          // 库/文件库名
	Account       string    `json:"account" gorm:"size:80"`       // 库专属账号名快照(空=无账号)
	Password      string    `json:"-" gorm:"size:128"`            // 账号密码快照(不下发)
	StorePath     string    `json:"-" gorm:"size:512"`            // 回收站存储目录(服务器绝对路径)
	Size          int64     `json:"size"`                         // dump/库文件字节
	UserID        uint      `json:"ownerId" gorm:"index"`         // 原归属用户(恢复时归属行 ownerId)
	OwnerUsername string    `json:"ownerUsername" gorm:"size:64"` // 归属用户名快照
	DeletedAt     time.Time `json:"deletedAt" gorm:"index"`
	ExpiresAt     time.Time `json:"expiresAt" gorm:"index"` // 入站时按当时保留天数固化
}

// AllModels 返回需要迁移的全部模型。
func AllModels() []any {
	return []any{&User{}, &App{}, &Runtime{}, &Task{}, &Setting{}, &Site{}, &CronJob{}, &DbServer{}, &DbDatabase{}, &DbSqlite{}, &AuditLog{}, &SysApp{}, &ShareGrant{}, &DockerRegistry{}, &AuthSession{}, &FileTrashItem{}, &DbTrashItem{}, &WafConfig{}, &WafEvent{}, &StoreApp{}, &StoreAppVersion{}, &StoreSource{}, &ApiToken{}, &PendingApproval{}}
}
