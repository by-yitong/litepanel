package api

import (
	"litepanel/internal/model"
	"litepanel/internal/service"
)

// 请求 DTO(契约字段,不得增删改名)。

type setupRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type registerRequest struct {
	Username   string `json:"username" binding:"required"`
	Password   string `json:"password" binding:"required"`
	DeviceName string `json:"deviceName"`
	DeviceType string `json:"deviceType"`
}

type updateRegisterSettingRequest struct {
	AllowRegister *bool `json:"allowRegister" binding:"required"`
}

type loginRequest struct {
	Username   string `json:"username" binding:"required"`
	Password   string `json:"password" binding:"required"`
	DeviceName string `json:"deviceName"` // 可选;≤128 字符超长截断,缺省「网页端」
	DeviceType string `json:"deviceType"` // 可选;web | app,缺省 web
}

type createAppRequest struct {
	Name        string                 `json:"name" binding:"required"`
	Description string                 `json:"description"`
	Mode        string                 `json:"mode" binding:"required"`
	Image       string                 `json:"image"`
	Ports       *[]model.PortMapping   `json:"ports"`
	Volumes     *[]model.VolumeMapping `json:"volumes"`
	Env         *[]model.EnvVar        `json:"env"`
	AutoStart   *bool                  `json:"autoStart"`
	Command     string                 `json:"command"`
	Workdir     string                 `json:"workdir"`
	RuntimeID   *uint                  `json:"runtimeId"`
	UseVenv     *bool                  `json:"useVenv"` // v0.11 local 应用:使用 Python 虚拟环境 <workdir>/.venv
	// v0.12 仅 mode=local 读取:
	RunUser     *string `json:"runUser"`     // 运行用户(≤64 字符,须系统用户存在)
	EnvFile     *string `json:"envFile"`     // 环境变量文件绝对路径(≤512 字符)
	AutoRestart *bool   `json:"autoRestart"` // 守护模式(缺省 false)
}

type updateAppRequest struct {
	Description *string                `json:"description"`
	Image       *string                `json:"image"`
	Ports       *[]model.PortMapping   `json:"ports"`
	Volumes     *[]model.VolumeMapping `json:"volumes"`
	Env         *[]model.EnvVar        `json:"env"`
	Command     *string                `json:"command"`
	Workdir     *string                `json:"workdir"`
	Autostart   *bool                  `json:"autostart"`
	// v0.12 仅 local 应用生效(nil=不修改;运行中修改下次启动生效):
	RunUser     *string `json:"runUser"`
	EnvFile     *string `json:"envFile"`
	AutoRestart *bool   `json:"autoRestart"`
}

type appOperationRequest struct {
	Operation string `json:"operation" binding:"required"`
}

type createRuntimeRequest struct {
	Name    string `json:"name" binding:"required"`
	Version string `json:"version" binding:"required"`
	Flavor  string `json:"flavor"` // 可选:static(缺省/空)| source(源码编译,仅 php)
}

// phpExtInstallRequest POST /runtimes/:id/php/extensions 请求体(注册表扩展名)。
type phpExtInstallRequest struct {
	Name string `json:"name" binding:"required"`
}

// phpExtPeclRequest POST /runtimes/:id/php/extensions/pecl 请求体(version 空 = 取 pecl 最新稳定版)。
type phpExtPeclRequest struct {
	Package string `json:"package" binding:"required"`
	Version string `json:"version"`
}

// textContentRequest php.ini / php-fpm.conf 原文写入请求(raw 允许空串,≤512KB 由 handler 校验)。
type textContentRequest struct {
	Raw string `json:"raw"`
}

type dependenciesRequest struct {
	Workdir string   `json:"workdir" binding:"required"`
	Args    []string `json:"args"`
	Command string   `json:"command"`
	UseVenv bool     `json:"useVenv"` // v0.11:任务 PATH 前置 <workdir>/.venv/bin(须已存在)
}

type containerOperationRequest struct {
	Operation string `json:"operation" binding:"required"`
}

type websiteOperationRequest struct {
	Operation string `json:"operation" binding:"required"`
}

// phpFPMOperateRequest POST /websites/php-fpm/operations 请求体:
// v0.16 多实例起 version(minor)必填,操作只作用于该版本实例。
type phpFPMOperateRequest struct {
	Operation string `json:"operation" binding:"required"`
	Version   string `json:"version" binding:"required"`
}

type createSiteRequest struct {
	Domains       []string `json:"domains" binding:"required"`
	Type          string   `json:"type" binding:"required"` // static|php|node|go|python|java|docker|proxy|binary
	Remark        string   `json:"remark"`
	UpstreamAppID *uint    `json:"upstreamAppId"`
	Upstream      *string  `json:"upstream"`
	Root          *string  `json:"root"`
	HTTPSMode     string   `json:"httpsMode" binding:"required"`
	ListenPort    *int     `json:"listenPort"` // 站点 HTTP 监听端口(缺省/0=全局端口,默认 80;非 0 须 1-65535)
	HttpsPort     *int     `json:"httpsPort"`  // 站点 HTTPS 监听端口(缺省/0=全局端口,默认 443;非 0 须 1-65535)
	CertPath      *string  `json:"certPath"`
	KeyPath       *string  `json:"keyPath"`
	Enabled       *bool    `json:"enabled"`
	// v0.10.1 binary 类型专有(v0.11 推广到项目类型 node/go/python/java/binary):
	Command *string `json:"command"` // 启动命令(binary/项目类型必填,TrimSpace 非空,≤500 字符)
	WorkDir *string `json:"workDir"` // 工作目录(项目类型必填 ≤256 字符;binary 可选,空 = 应用默认目录)
	Port    *int    `json:"port"`    // 监听端口(必填 1-65535,进程须监听 127.0.0.1:<port>,站点反代至它)
	// v0.11 项目类型专有:
	RuntimeID   *uint           `json:"runtimeId"`   // 项目类型:本地运行环境 id(binary 不限环境名)
	Env         *[]model.EnvVar `json:"env"`         // 项目类型:环境变量(≤50 项)
	UseVenv     *bool           `json:"useVenv"`     // 仅 type=python:使用虚拟环境 <workDir>/.venv
	InstallDeps *bool           `json:"installDeps"` // 项目类型:创建后安装依赖(node:package.json;python:requirements.txt)
	// v0.12 项目类型专有(仅项目编排触发时读取,单独携带不触发编排):
	OpenPort    *bool   `json:"openPort"`    // true 时建站成功后在防火墙放行 TCP <port>(仅项目类型;删站时回收)
	RunUser     *string `json:"runUser"`     // 运行用户(≤64 字符,须系统用户存在;启动需面板以 root 运行)
	EnvFile     *string `json:"envFile"`     // 环境变量文件绝对路径(≤512 字符,KEY=VALUE 格式)
	AutoRestart *bool   `json:"autoRestart"` // 守护模式:进程非人为退出时自动拉起(缺省 false)
	// v0.16 仅 type=php:PHP 版本(major.minor,如 8.2;可空=默认运行环境 minor;
	// 须命中某 ready php 运行环境的 minor,否则 400;非 php 类型携带 → 400)
	PHPVersion *string `json:"phpVersion"`
}

// updateSiteRequest mode 不再可改:Mode 由 Type 推导,Type 不可变(携带不同 type → 400)。
// v0.8 新增配置面板字段(全部可选指针,nil=不修改;hotlink/accessCtl 整体替换);
// v0.16 新增 phpVersion(仅 php 站点;nil=不修改;非 php 站点携带 → 400)。
type updateSiteRequest struct {
	Domains       *[]string              `json:"domains"`
	Type          *string                `json:"type"`
	Remark        *string                `json:"remark"`
	UpstreamAppID service.NullableUint   `json:"upstreamAppId"`
	Upstream      *string                `json:"upstream"`
	Root          *string                `json:"root"`
	HTTPSMode     *string                `json:"httpsMode"`
	ListenPort    *int                   `json:"listenPort"` // nil=不修改;0=恢复全局 HTTP 端口
	HttpsPort     *int                   `json:"httpsPort"`  // nil=不修改;0=恢复全局 HTTPS 端口
	CertPath      *string                `json:"certPath"`
	KeyPath       *string                `json:"keyPath"`
	Enabled       *bool                  `json:"enabled"`
	RunDir        *string                `json:"runDir"`
	OpenBasedir   *bool                  `json:"openBasedir"`
	PHPVersion    *string                `json:"phpVersion"`
	IndexDocs     *[]string              `json:"indexDocs"`
	RewriteName   *string                `json:"rewriteName"`
	RewriteCustom *string                `json:"rewriteCustom"`
	Redirects     *[]model.SiteRedirect  `json:"redirects"`
	ProxyRules    *[]model.SiteProxyRule `json:"proxyRules"`
	Hotlink       *model.SiteHotlink     `json:"hotlink"`
	AccessCtl     *model.SiteAccessCtl   `json:"accessCtl"`
	Waf           *model.SiteWaf         `json:"waf"`
}

// updateSiteConfigRequest PUT /sites/:id/config(content 手改 与 reset 重生成 二选一)。
type updateSiteConfigRequest struct {
	Content *string `json:"content"`
	Reset   bool    `json:"reset"`
}

type siteOperationRequest struct {
	Operation string `json:"operation" binding:"required"`
}

type changePasswordRequest struct {
	OldPassword string `json:"oldPassword" binding:"required"`
	NewPassword string `json:"newPassword" binding:"required"`
}

// ---------- Users(v0.5)----------

type createUserRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Role     string `json:"role"` // admin | user,缺省 user
}

type updateUserRequest struct {
	Password *string `json:"password"`
	Status   *string `json:"status"` // enabled | disabled
	Role     *string `json:"role"`   // admin | user
}

// ---------- 会话化认证 + 扫码(v0.13)----------

// appBindRequest POST /auth/app-bind(公开;App 扫码接入面板,创建待批绑定请求)。
type appBindRequest struct {
	Ticket     string `json:"ticket" binding:"required"` // POST /auth/app-ticket 签发,一次性
	DeviceName string `json:"deviceName"`                // App 设备名,超长截断
}

// appBindDecisionRequest POST /auth/app-bind/:bindId/decision 请求体(网页端批准/拒绝)。
type appBindDecisionRequest struct {
	Approve *bool `json:"approve" binding:"required"` // true=批准并签发会话,false=拒绝
}

// qrLoginCreateRequest POST /auth/qr-login(公开;网页端发起扫码登录)。
type qrLoginCreateRequest struct {
	DeviceName string `json:"deviceName"` // 网页端设备名,确认建会话时使用
}
