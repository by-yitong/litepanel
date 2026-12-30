package api

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

func strconvParseUint(s string) (uint, error) {
	v, err := strconv.ParseUint(s, 10, 64)
	return uint(v), err
}

// ctxViewer 认证中间件注入的当前用户键。
const ctxViewer = "viewer"

// 请求头:来源声明与审批内部重放标记。
const (
	headerSource      = "X-LitePanel-Source"   // cli|mcp,其余按 api;JWT 恒为 web
	headerApprovedID  = "X-LitePanel-Approved" // 内部重放:审批记录 id
	headerInternalKey = "X-LitePanel-Internal" // 内部重放:进程内密钥(不落盘不出进程)
)

// Server API 服务:持有全部业务服务引用。
type Server struct {
	Panel *service.Panel

	router      *gin.Engine // 审批批准后内部重放原请求用
	internalKey string      // 进程启动时随机生成,仅存内存,防伪造重放标记
}

// NewRouter 构建 gin 路由(含静态托管与 SPA fallback)。
func NewRouter(panel *service.Panel) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	keyRaw := make([]byte, 32)
	_, _ = rand.Read(keyRaw)
	s := &Server{Panel: panel, router: r, internalKey: hex.EncodeToString(keyRaw)}

	v1 := r.Group("/api/v1")

	// 公开端点
	v1.GET("/auth/status", s.authStatus)
	v1.POST("/auth/setup", s.authSetup)
	v1.POST("/auth/login", s.authLogin)
	v1.POST("/auth/register", s.authRegister) // 自助注册(后台开关控制,默认关闭)
	// v0.13 扫码协议(契约见 docs/api/auth.md;修订:app-bind 两段式授权)
	// App 扫码绑定(公开):提交 ticket 建待批请求 / 轮询批准结果
	v1.POST("/auth/app-bind", s.authAppBind)
	v1.GET("/auth/app-bind/:bindId", s.appBindStatus)
	v1.POST("/auth/qr-login", s.qrLoginCreate)
	v1.GET("/auth/qr-login/:qrId", s.qrLoginStatus)
	// v0.17 商店 logo 静态资源(公开,<img> 直接引用;白名单后缀 + 防穿越)
	v1.GET("/store/assets/:file", s.getStoreAsset)

	// 认证端点(SSE 支持 ?token=)
	authed := v1.Group("", s.authRequired)
	// admin-only 端点(v0.5:普通用户 → 403 需要管理员权限)
	admin := v1.Group("", s.authRequired, s.adminOnly)

	authed.GET("/auth/me", s.authMe)
	// v0.13 会话化认证(契约见 docs/api/auth.md):登出/设备会话管理/扫码确认(App 侧,需登录)
	authed.POST("/auth/logout", s.authLogout)
	authed.GET("/auth/sessions", s.listMySessions)
	authed.DELETE("/auth/sessions/:id", s.revokeMySession)
	authed.POST("/auth/app-ticket", s.authAppTicket)
	// v0.13 修订 app-bind 两段式授权(契约见 docs/api/auth.md):网页端查询待批请求 / 批准或拒绝
	authed.GET("/auth/app-bind/pending", s.appBindPending)
	authed.POST("/auth/app-bind/:bindId/decision", s.appBindDecision)
	authed.POST("/auth/qr-login/:qrId/confirm", s.qrLoginConfirm)
	authed.GET("/dashboard/mine", s.dashboardMine)
	// v0.7.3:系统指标(CPU/内存/磁盘/负载/网络)对全部登录用户开放只读;counts 为全站计数
	authed.GET("/dashboard/overview", s.dashboardOverview)
	authed.GET("/apps", s.listApps)
	authed.POST("/apps", s.createApp)
	authed.GET("/apps/:id", s.getApp)
	authed.PUT("/apps/:id", s.updateApp)
	authed.POST("/apps/:id/operations", s.operateApp)
	authed.POST("/apps/:id/venv", s.createAppVenv) // v0.11 创建 Python 虚拟环境(venv→装依赖,不启动)
	authed.GET("/apps/:id/logs", s.appLogs)
	authed.GET("/runtimes", s.listRuntimes)
	authed.GET("/tasks", s.listTasks)
	authed.GET("/tasks/:id", s.getTask)
	authed.GET("/tasks/:id/logs", s.taskLogs)
	authed.POST("/tasks/:id/cancel", s.cancelTask)
	authed.GET("/websites/status", s.websiteStatus)
	authed.GET("/websites/php-fpm/status", s.phpFPMStatus)
	authed.GET("/sites", s.listSites)
	authed.POST("/sites", s.createSite)
	authed.GET("/sites/options", s.siteOptions)
	authed.GET("/sites/dns-check", s.siteDNSCheck)
	// v0.8 伪静态模板(认证即可;静态路径,须先于 /sites/:id 注册)
	authed.GET("/sites/rewrite-templates", s.rewriteTemplates)
	authed.POST("/sites/cert-upload", s.uploadSiteCert) // 手动上传证书(文件或粘贴 PEM)
	// gin 路由树对「静态兄弟 + 参数子路径」组合敏感:深层参数路径须先于浅层注册,否则 /sites/:id/logs 匹配不到
	authed.GET("/sites/:id/logs", s.siteLogs)
	authed.GET("/sites/:id/php-logs", s.sitePHPLogs)
	authed.GET("/sites/:id/config", s.getSiteConfig)
	authed.PUT("/sites/:id/config", s.updateSiteConfig)
	authed.GET("/sites/:id", s.getSite)
	authed.PUT("/sites/:id", s.updateSite)
	authed.POST("/sites/:id/operations", s.operateSite)
	authed.DELETE("/sites/:id", s.deleteSite)
	authed.POST("/settings/password", s.changePassword)
	authed.GET("/logs", s.listLogs)
	// API Token 与写审批(仅本人;admin 审批列表看全部);OpenAPI 描述(token 可读)
	authed.GET("/api-tokens", s.listApiTokens)
	authed.POST("/api-tokens", s.createApiToken)
	authed.DELETE("/api-tokens/:id", s.deleteApiToken)
	authed.GET("/approvals", s.listApprovals)
	authed.POST("/approvals/:id/approve", s.approveApproval)
	authed.POST("/approvals/:id/reject", s.rejectApproval)
	authed.GET("/openapi.json", s.openAPI)
	authed.GET("/docker/status", s.dockerStatus) // Docker 可用性(登录即可,普通用户据此提示联系管理员)
	authed.GET("/containers", s.listContainers)
	authed.POST("/containers/:id/operations", s.operateContainer)
	authed.GET("/containers/:id/logs", s.containerLogs)
	// v0.7:共享目标用户选项(全部登录用户;与 admin 组 /users 路径不同,不冲突)
	authed.GET("/users/options", s.userOptions)
	// 按用户菜单偏好(登录即可;静态路径,无参数冲突;契约见 docs/api/me-preferences.md)
	authed.GET("/me/preferences", s.getMePreferences)
	authed.PUT("/me/preferences", s.putMePreferences)
	// v0.14 个人资料-头像(登录即可;契约见 docs/api/me-profile.md)
	authed.PUT("/me/profile", s.updateMeProfile)
	// 个人资料-自定义头像(登录即可;契约见 docs/api/me-avatar.md):base64 上传 + 固定名读取
	authed.POST("/me/avatar", s.uploadMeAvatar)
	authed.GET("/avatars/:file", s.getAvatarFile)
	// 按用户外观偏好(登录即可;契约见 docs/api/me-appearance.md):模式/主题色/背景图/透明度/模糊
	authed.GET("/me/appearance", s.getMeAppearance)
	authed.PUT("/me/appearance", s.putMeAppearance)
	authed.POST("/me/background", s.uploadMeBackground)
	authed.DELETE("/me/background", s.deleteMeBackground)
	authed.GET("/backgrounds/:file", s.getBackgroundFile)
	// v0.16 系统摘要(登录即可,首页系统信息卡;契约见 docs/api/system-summary.md)
	authed.GET("/system/summary", s.systemSummary)
	// 声明式清单 apply + 一键 deploy(登录即可,仅作用于本人资源)
	authed.POST("/apply", s.applyManifest)
	authed.POST("/deploy", s.deployApp)

	admin.GET("/system/info", s.systemInfo)
	// v0.15 系统资源详情(CPU 分解/温度、逐磁盘、GPU;契约见 docs/api/system-resources.md)
	admin.GET("/system/resources", s.systemResources)
	admin.GET("/runtimes/remote", s.remoteRuntimeVersions)
	admin.POST("/runtimes", s.createRuntime)
	admin.POST("/runtimes/:id/default", s.setRuntimeDefault)
	admin.POST("/runtimes/:id/unlink", s.unlinkRuntime)
	admin.POST("/runtimes/:id/reinstall", s.reinstallRuntime)
	admin.DELETE("/runtimes/:id", s.uninstallRuntime)
	admin.POST("/runtimes/:id/dependencies", s.runtimeDependencies)
	// PHP 运行环境管理(模块/phpinfo/php.ini/FPM 配置,全部 admin-only)
	admin.GET("/runtimes/:id/php/modules", s.runtimePHPModules)
	admin.GET("/runtimes/:id/php/info", s.runtimePHPInfo)
	admin.GET("/runtimes/:id/php/ini", s.runtimePHPIni)
	admin.PUT("/runtimes/:id/php/ini/sections", s.updateRuntimePHPIniSections)
	admin.PUT("/runtimes/:id/php/ini/raw", s.updateRuntimePHPIniRaw)
	admin.GET("/runtimes/:id/php/fpm-config", s.runtimePHPFPMConfig)
	admin.PUT("/runtimes/:id/php/fpm-config", s.updateRuntimePHPFPMConfig)
	// PHP 扩展在线安装(phpize 机制,仅 source flavor,全部 admin-only)
	admin.GET("/runtimes/:id/php/extensions", s.runtimePHPExtensions)
	admin.POST("/runtimes/:id/php/extensions", s.installRuntimePHPExtension)
	admin.POST("/runtimes/:id/php/extensions/pecl", s.installRuntimePHPExtensionPecl)
	admin.DELETE("/runtimes/:id/php/extensions/:name", s.uninstallRuntimePHPExtension)
	admin.POST("/websites/install", s.websiteInstall)
	admin.POST("/websites/operations", s.websiteOperate)
	admin.GET("/websites/logs", s.websiteLogs)
	admin.GET("/websites/config", s.websiteConfig)
	admin.POST("/websites/php-fpm/operations", s.phpFPMOperate)
	admin.GET("/websites/php-fpm/logs", s.phpFPMLogs)
	admin.GET("/settings", s.getSettings)
	admin.PUT("/settings/register", s.updateRegisterSetting)
	// v0.13 全站设备会话管理(admin-only,契约见 docs/api/auth.md)
	admin.GET("/auth/admin/sessions", s.adminListSessions)
	admin.DELETE("/auth/admin/sessions/:id", s.adminRevokeSession)
	admin.GET("/users", s.listUsers)
	admin.POST("/users", s.createUser)
	admin.PUT("/users/:id", s.updateUser)
	admin.DELETE("/users/:id", s.deleteUser)

	// Docker 管理扩展(全部 admin-only;路径前缀 /docker/…;契约见 docs/api/docker.md)
	admin.GET("/docker/images", s.dockerImages)
	admin.DELETE("/docker/images/:ref", s.dockerImageRemove)
	admin.POST("/docker/images/pull", s.dockerImagePull)
	admin.GET("/docker/networks", s.dockerNetworks)
	admin.POST("/docker/networks", s.dockerNetworkCreate)
	admin.DELETE("/docker/networks/:name", s.dockerNetworkRemove)
	admin.GET("/docker/volumes", s.dockerVolumes)
	admin.POST("/docker/volumes", s.dockerVolumeCreate)
	admin.DELETE("/docker/volumes/:name", s.dockerVolumeRemove)
	admin.GET("/docker/compose/projects", s.dockerComposeProjects)
	admin.GET("/docker/compose/:name", s.dockerComposeGet)
	admin.POST("/docker/compose", s.dockerComposeCreate)
	admin.PUT("/docker/compose/:name", s.dockerComposeUpdate)
	admin.POST("/docker/compose/:name/operations", s.dockerComposeOperate)
	admin.DELETE("/docker/compose/:name", s.dockerComposeDelete)
	admin.GET("/docker/registries", s.dockerRegistries)
	admin.POST("/docker/registries", s.dockerRegistryCreate)
	admin.DELETE("/docker/registries/:id", s.dockerRegistryDelete)
	admin.GET("/docker/info", s.dockerInfo)
	admin.POST("/docker/install", s.dockerInstall)

	// v0.2 六大功能(v0.6 开放):文件管理器(jail)/计划任务(归属)/终端(cwd)/全部登录用户;
	// MySQL 库操作开放、服务器与控制台 admin-only;防火墙只读开放;商店归属当前用户。
	RegisterFilesRoutes(authed, panel.Files, panel.Trash, panel.Audit, panel.Websites)
	RegisterCronRoutes(authed, panel.Crons, panel.Audit)
	RegisterDatabaseRoutes(authed, admin, panel.Database, panel.Trash, panel.Audit)
	RegisterDbLocalRoutes(authed) // v0.9 本机数据库端口探测(所有登录用户)
	RegisterTerminalRoutes(authed, panel.Terminal, panel.Audit, panel.Websites)
	RegisterFirewallRoutes(authed, admin, panel.Firewall, panel.Audit)
	// WAF 模块(读接口所有登录用户,按站点归属/共享过滤;写接口 admin-only;契约见 docs/api/waf.md)
	RegisterWafRoutes(authed, admin, panel.Waf, panel.Audit)
	RegisterStoreRoutes(authed, panel.Store, panel.Audit)
	// v0.17 商店目录动态化管理(读用户路由不变;管理端点挂 admin 组)
	RegisterStoreAdminRoutes(admin, panel.Store, panel.Audit)
	// 应用源管理(1Panel 格式仓库拉取导入;全部 admin-only)
	RegisterStoreSourceRoutes(admin, panel.StoreSrc, panel.Audit)
	// 系统软件商店(原生安装,全机共用):读接口所有登录用户可见,写接口 admin-only
	RegisterSysStoreRoutes(authed, admin, panel.SysStore, panel.Audit)
	// v0.8 多类型数据库管理:PostgreSQL / Redis / SQLite(契约见 docs/api/database-*.md)
	RegisterPgRoutes(authed, admin, panel.Pg, panel.Trash, panel.Audit)
	RegisterRedisRoutes(authed, admin, panel.Redis, panel.Audit)
	RegisterSqliteRoutes(authed, panel.Sqlite, panel.Trash, panel.Audit)
	// 回收站(文件+数据库删除默认入站;条目操作登录即可,PUT config admin-only;契约见 docs/api/trash.md)
	RegisterTrashRoutes(authed, admin, panel.Trash, panel.Audit, panel.Websites)
	// v0.8 表级管理:表结构/分页数据/行级增改删/导出导入(Redis 不做;归属校验在 service 层)
	RegisterDbTablesMysql(authed, panel.Database, panel.Audit)
	RegisterDbTablesPg(authed, panel.Pg, panel.Audit)
	RegisterDbTablesSqlite(authed, panel.Sqlite, panel.Audit)
	// v0.7 资源共享:站点/容器共享给指定用户或所有人
	RegisterShareRoutes(authed, panel)
	// 系统进程管理(整组 admin-only;契约见 docs/api/process.md)
	RegisterProcessRoutes(admin, panel.Process, panel.Audit)
	// 内置 server-agent(等同 root,整组 admin-only;普通用户 403)
	admin.GET("/agent/tools", s.agentTools)
	admin.POST("/agent/tools/:name", s.agentCall)
	admin.GET("/agent/config", s.agentGetConfig)
	admin.PUT("/agent/config", s.agentPutConfig)

	// 静态托管 + SPA fallback
	if panel.Cfg.Dist != "" {
		dist := panel.Cfg.Dist
		r.NoRoute(func(c *gin.Context) {
			path := c.Request.URL.Path
			if strings.HasPrefix(path, "/api") {
				fail(c, http.StatusNotFound, "接口不存在")
				return
			}
			rel := filepath.Clean(strings.TrimPrefix(path, "/"))
			if rel == "." {
				rel = ""
			}
			full := filepath.Join(dist, rel)
			if strings.HasPrefix(full, filepath.Clean(dist)+string(filepath.Separator)) || full == filepath.Clean(dist) {
				if info, err := os.Stat(full); err == nil && !info.IsDir() {
					// 文件名带内容哈希可永久缓存;其余(index.html 等)每次回源校验,避免浏览器启发式缓存锁死旧版 SPA 入口
					if strings.HasPrefix(path, "/assets/") {
						c.Header("Cache-Control", "public, max-age=31536000, immutable")
					} else {
						c.Header("Cache-Control", "no-cache")
					}
					c.File(full)
					return
				}
			}
			c.Header("Cache-Control", "no-cache")
			c.File(filepath.Join(dist, "index.html"))
		})
	}

	return r
}

// authRequired 认证中间件,三条并行路径:
//  1. 审批内部重放:进程内密钥头 + X-LitePanel-Approved,校验审批已 approved 且
//     method/path/query 匹配后以原 token 身份放行(跳过只读/审批门控)。
//  2. API Token:Authorization: Bearer lp_...(或 ?token=lp_...),来源取
//     X-LitePanel-Source(cli/mcp 合法,其余 api);只读 scope 写请求 403,
//     requireApproval 写请求落 PendingApproval 返回 202 不执行。
//  3. JWT:Authorization: Bearer <jwt> 或 ?token=<jwt>(EventSource),来源 web。
//     v0.5:按 uid 查库校验用户存在且未禁用;v0.13:token 须含有效未吊销会话(sid)。
func (s *Server) authRequired(c *gin.Context) {
	if s.tryInternalReplay(c) {
		return
	}
	token := ""
	if header := c.GetHeader("Authorization"); strings.HasPrefix(header, "Bearer ") {
		token = strings.TrimPrefix(header, "Bearer ")
	}
	if token == "" {
		token = c.Query("token")
	}
	if token == "" {
		fail(c, http.StatusUnauthorized, "未认证")
		c.Abort()
		return
	}
	if strings.HasPrefix(token, service.TokenPrefix) {
		s.authApiToken(c, token)
		return
	}
	claims, err := s.Panel.Auth.Parse(token)
	if err != nil {
		fail(c, http.StatusUnauthorized, "认证失败或已过期")
		c.Abort()
		return
	}
	var user model.User
	if err := s.Panel.DB.First(&user, claims.UID).Error; err != nil {
		fail(c, http.StatusUnauthorized, "认证失败或已过期")
		c.Abort()
		return
	}
	if user.Status == model.UserStatusDisabled {
		fail(c, http.StatusUnauthorized, "账号已被禁用")
		c.Abort()
		return
	}
	if claims.SID == "" || !s.Panel.Sessions.Validate(claims.SID) {
		fail(c, http.StatusUnauthorized, "登录已失效,请重新登录")
		c.Abort()
		return
	}
	c.Set(ctxViewer, &service.Viewer{
		ID:        user.ID,
		Username:  user.Username,
		Role:      user.Role,
		IsAdmin:   user.Role == model.RoleAdmin,
		SessionID: claims.SID,
		Source:    model.SourceWeb,
	})
}

// sourceFromHeader API Token 请求来源:仅 cli/mcp 合法,其余一律 api。
func sourceFromHeader(c *gin.Context) string {
	switch c.GetHeader(headerSource) {
	case model.SourceCLI:
		return model.SourceCLI
	case model.SourceMCP:
		return model.SourceMCP
	}
	return model.SourceAPI
}

func isWriteMethod(method string) bool {
	return method != http.MethodGet && method != http.MethodHead
}

// authApiToken API Token 认证 + 只读/写审批门控。
func (s *Server) authApiToken(c *gin.Context, plain string) {
	user, tok, err := s.Panel.ApiTokens.Authenticate(plain)
	if err != nil {
		respondErr(c, err)
		c.Abort()
		return
	}
	viewer := &service.Viewer{
		ID:              user.ID,
		Username:        user.Username,
		Role:            user.Role,
		IsAdmin:         user.Role == model.RoleAdmin,
		Source:          sourceFromHeader(c),
		TokenID:         tok.ID,
		TokenName:       tok.Name,
		TokenScope:      tok.Scope,
		RequireApproval: tok.RequireApproval,
	}
	c.Set(ctxViewer, viewer)
	if !isWriteMethod(c.Request.Method) {
		return
	}
	// POST /apply 且 dryRun=true 是预演不落写:只读 token 可用,需审批 token 也不必排队。
	if isApplyDryRun(c) {
		return
	}
	if tok.Scope == model.TokenScopeRead {
		failHint(c, http.StatusForbidden, "只读 API Token 不能执行写操作",
			"改用 scope=write 的 API Token;只读 token 仅可 GET/HEAD,或 POST /api/v1/apply 且 dryRun=true 预演")
		c.Abort()
		return
	}
	if tok.RequireApproval && !approvalExemptPath(c.Request.URL.Path) {
		s.queueApproval(c, viewer, tok)
	}
}

// approvalExemptPath token/审批管理自身不进审批队列(否则无法自助管理与查看)。
func approvalExemptPath(path string) bool {
	return strings.HasPrefix(path, "/api/v1/api-tokens") ||
		strings.HasPrefix(path, "/api/v1/approvals")
}

// isApplyDryRun 判断 POST /api/v1/apply 且 body dryRun=true;读 body 后回填,不影响 handler。
func isApplyDryRun(c *gin.Context) bool {
	if c.Request.Method != http.MethodPost || c.Request.URL.Path != "/api/v1/apply" || c.Request.Body == nil {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, service.ApprovalBodyMax+1))
	if err != nil {
		return false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Request.ContentLength = int64(len(body))
	var probe struct {
		DryRun bool `json:"dryRun"`
	}
	return json.Unmarshal(body, &probe) == nil && probe.DryRun
}

// queueApproval 写请求落 PendingApproval 并返回 202,不执行原请求。
func (s *Server) queueApproval(c *gin.Context, viewer *service.Viewer, tok *model.ApiToken) {
	var body []byte
	if c.Request.Body != nil {
		var err error
		body, err = io.ReadAll(io.LimitReader(c.Request.Body, service.ApprovalBodyMax+1))
		if err != nil {
			fail(c, http.StatusBadRequest, "读取请求体失败")
			c.Abort()
			return
		}
		if len(body) > service.ApprovalBodyMax {
			failHint(c, http.StatusRequestEntityTooLarge, "请求体过大,无法进入审批队列",
				"审批队列请求体上限 4MB;大文件类操作请改用网页端或不需审批的 write token")
			c.Abort()
			return
		}
	}
	approval := &model.PendingApproval{
		UserID:      viewer.ID,
		TokenID:     tok.ID,
		TokenName:   tok.Name,
		Method:      c.Request.Method,
		Path:        c.Request.URL.Path,
		Query:       c.Request.URL.RawQuery,
		Body:        string(body),
		ContentType: c.GetHeader("Content-Type"),
		Source:      viewer.Source,
	}
	if err := s.Panel.ApiTokens.CreateApproval(approval); err != nil {
		respondErr(c, err)
		c.Abort()
		return
	}
	s.audit(c, "approval.request", "approval", &approval.ID, tok.Name,
		approval.Method+" "+approval.Path)
	accepted(c, gin.H{
		"approvalId": approval.ID,
		"status":     model.ApprovalStatusPending,
		"message":    "写请求已提交审批,批准后自动执行;GET /api/v1/approvals 查看状态与执行结果",
	})
	c.Abort()
}

// tryInternalReplay 审批批准后的内部重放认证。仅当进程内密钥头匹配时才进入此路径
// (密钥随机生成、仅存内存,外部请求无从伪造);校验审批状态与 method/path/query
// 一致后注入原 token 的 viewer 并放行。返回 true 表示已处理(放行或拒绝)。
func (s *Server) tryInternalReplay(c *gin.Context) bool {
	key := c.GetHeader(headerInternalKey)
	if key == "" || subtle.ConstantTimeCompare([]byte(key), []byte(s.internalKey)) != 1 {
		return false
	}
	id, err := strconvParseUint(c.GetHeader(headerApprovedID))
	if err != nil {
		fail(c, http.StatusForbidden, "内部重放标记不合法")
		c.Abort()
		return true
	}
	approval, err := s.Panel.ApiTokens.GetApprovalByID(id)
	if err != nil || approval.Status != model.ApprovalStatusApproved ||
		approval.Method != c.Request.Method ||
		approval.Path != c.Request.URL.Path ||
		approval.Query != c.Request.URL.RawQuery {
		fail(c, http.StatusForbidden, "内部重放校验失败")
		c.Abort()
		return true
	}
	tok, err := s.Panel.ApiTokens.TokenByID(approval.TokenID)
	if err != nil || tok.UserID != approval.UserID {
		fail(c, http.StatusForbidden, "内部重放校验失败")
		c.Abort()
		return true
	}
	var user model.User
	if err := s.Panel.DB.First(&user, approval.UserID).Error; err != nil ||
		user.Status == model.UserStatusDisabled {
		fail(c, http.StatusForbidden, "内部重放校验失败")
		c.Abort()
		return true
	}
	c.Set(ctxViewer, &service.Viewer{
		ID:              user.ID,
		Username:        user.Username,
		Role:            user.Role,
		IsAdmin:         user.Role == model.RoleAdmin,
		Source:          approval.Source,
		TokenID:         tok.ID,
		TokenName:       tok.Name,
		TokenScope:      tok.Scope,
		RequireApproval: tok.RequireApproval,
	})
	return true
}

// adminOnly 角色门控:非 admin → 403。
func (s *Server) adminOnly(c *gin.Context) {
	if !viewerFrom(c).IsAdmin {
		fail(c, http.StatusForbidden, "需要管理员权限")
		c.Abort()
		return
	}
}

// viewerFrom 取认证中间件注入的当前用户;缺失时返回空 viewer(非 admin,id 0)。
func viewerFrom(c *gin.Context) *service.Viewer {
	if v, ok := c.Get(ctxViewer); ok {
		if viewer, ok := v.(*service.Viewer); ok && viewer != nil {
			return viewer
		}
	}
	return &service.Viewer{}
}

// audit 记录操作日志(写操作成功后调用;失败仅记日志)。
func (s *Server) audit(c *gin.Context, action, targetType string, targetID *uint, targetName, detail string) {
	s.Panel.Audit.Record(viewerFrom(c), action, targetType, targetID, targetName, detail)
}
