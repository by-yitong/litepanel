// Package model 定义 GORM 数据模型与状态常量。
package model

import "time"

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
	SiteTypeBinary = "binary" // v0.10.1 二进制站点:建站即建本地进程应用,Caddy 反代 127.0.0.1:<port>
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

// NavMenuIDs 菜单 id 白名单(顺序即默认序;按用户菜单偏好 GET/PUT /me/preferences 使用)。
// v0.10.1:/apps 菜单移除(docker 应用并入 Docker 页,本地进程应用由站点「二进制」类型承载)。
var NavMenuIDs = []string{
	"/", "/sites", "/databases", "/store", "/docker", "/files",
	"/runtimes", "/terminal", "/crons", "/logs", "/firewall", "/settings",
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

// User 面板用户。
type User struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	Username  string    `json:"username" gorm:"uniqueIndex;size:64"`
	Password  string    `json:"-" gorm:"size:128"`
	Role      string    `json:"role" gorm:"size:16;default:user;index"` // admin | user
	Status    string    `json:"status" gorm:"size:16;default:enabled"`  // enabled | disabled
	Avatar    string    `json:"avatar" gorm:"size:64;default:''"`       // 头像三态:空=默认首字母;a01..a12=预设键;/api/v1/avatars/<uid>.png=自定义上传
	NavPrefs  *NavPrefs `json:"navPrefs" gorm:"serializer:json"`        // 菜单偏好,NULL=全默认
	CreatedAt time.Time `json:"createdAt"`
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

// Site 网站站点(Caddy 反向代理/静态站点)。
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
	CertPath      string          `json:"certPath"`
	KeyPath       string          `json:"keyPath"`
	Enabled       bool            `json:"enabled"`
	Remark        string          `json:"remark"`
	RunDir        string          `json:"runDir"`                            // v0.8 运行目录(root 下相对子目录,清洗后不含 ".."、不以 / 开头)
	OpenBasedir   bool            `json:"openBasedir"`                       // v0.8 防跨站(仅 php 站点生效)
	IndexDocs     []string        `json:"indexDocs" gorm:"serializer:json"`  // v0.8 默认文档(有序)
	RewriteName   string          `json:"rewriteName" gorm:"size:32"`        // v0.8 ""|generic|wordpress|thinkphp|laravel|typecho|discuz_x3|custom
	RewriteCustom string          `json:"rewriteCustom"`                     // v0.8 rewriteName=custom 时的自定义 Caddy 指令(≤2000 字符)
	Redirects     []SiteRedirect  `json:"redirects" gorm:"serializer:json"`  // v0.8 重定向规则,≤20 条
	ProxyRules    []SiteProxyRule `json:"proxyRules" gorm:"serializer:json"` // v0.8 路径反代规则,≤20 条
	Hotlink       *SiteHotlink    `json:"hotlink" gorm:"serializer:json"`    // v0.8 防盗链(nil=未设置)
	AccessCtl     *SiteAccessCtl  `json:"accessCtl" gorm:"serializer:json"`  // v0.8 访问限制(nil=未设置)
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
	TargetType string    `json:"targetType" gorm:"size:16"`   // app|site|runtime|container|component|user
	TargetID   *uint     `json:"targetId"`
	TargetName string    `json:"targetName" gorm:"size:255"`
	Detail     string    `json:"detail" gorm:"size:255"`
	CreatedAt  time.Time `json:"createdAt"`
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

// AllModels 返回需要迁移的全部模型。
func AllModels() []any {
	return []any{&User{}, &App{}, &Runtime{}, &Task{}, &Setting{}, &Site{}, &CronJob{}, &DbServer{}, &DbDatabase{}, &DbSqlite{}, &AuditLog{}, &SysApp{}, &ShareGrant{}, &DockerRegistry{}, &AuthSession{}}
}
