/** LitePanel API 契约 v1(冻结)类型定义 */

/** 响应信封 */
export interface Envelope<T> {
  code: number
  message: string
  data: T
}

// ---------- Auth ----------

export interface AuthStatus {
  initialized: boolean
  /** 后台是否开放自助注册(关闭时登录页不显示注册入口) */
  allowRegister: boolean
}

export interface TokenData {
  token: string
  /** v0.13:服务端会话 id(所有 token 带服务端会话,可吊销) */
  sessionId: string
}

/** POST /auth/login 请求体(v0.13:带设备信息,供「登录设备」列表展示) */
export interface LoginPayload {
  username: string
  password: string
  /** 如 "Chrome · Windows",解析不出传 "网页端" */
  deviceName?: string
  /** 网页端固定 "web" */
  deviceType?: string
}

/** POST /auth/setup 请求体(响应与 login 同格式) */
export interface SetupPayload {
  username: string
  password: string
  deviceName?: string
  deviceType?: string
}

// ---------- Auth(v0.13 会话与扫码)----------

/** GET /auth/sessions 列表项(本人未吊销会话,lastSeenAt 降序) */
export interface SessionInfo {
  id: string
  deviceType: string
  deviceName: string
  createdAt: string
  lastSeenAt: string
  /** true = 当前浏览器所在的会话 */
  current: boolean
}

/** GET /auth/admin/sessions 列表项(多 username 列) */
export interface AdminSessionInfo extends SessionInfo {
  username: string
}

/** POST /auth/app-ticket 响应(ticket 一次性,300s) */
export interface AppTicketData {
  ticket: string
  expiresAt: string
}

/** GET /auth/app-bind/pending 列表项(v0.13:App 扫码后的挂起绑定请求) */
export interface AppBindRequest {
  bindId: string
  /** App 上报的设备名,如 "X200" */
  deviceName: string
  /** 请求发起时间(ISO) */
  requestedAt: string
}

/** GET /auth/app-bind/pending 响应(仅返回 pending 请求;ticket 不属于当前用户 → 404) */
export interface AppBindPendingData {
  requests: AppBindRequest[]
}

/** 扫码登录轮询状态 */
export type QrLoginStatus = 'waiting' | 'scanned' | 'confirmed' | 'expired'

/** POST /auth/qr-login 响应(qrId TTL 180s) */
export interface QrLoginCreateData {
  qrId: string
  expiresAt: string
}

/** GET /auth/qr-login/:qrId 响应;confirmed 时 token 等字段一次性下发 */
export interface QrLoginPollData {
  status: QrLoginStatus
  token?: string
  username?: string
  role?: UserRole
  sessionId?: string
}

/** 角色(v0.5) */
export type UserRole = 'admin' | 'user'

/** 菜单偏好(v0.10):order=期望顺序(白名单子集),hidden=隐藏的 id;navPrefs 为 null = 未设置 */
export interface NavPrefs {
  order: string[]
  hidden: string[]
}

/** PUT /me/preferences 请求体:两字段均可选,未提供的键后端不动 */
export interface NavPrefsPayload {
  order?: string[]
  hidden?: string[]
}

/** 外观模式:深色 / 浅色 / 跟随系统 */
export type AppearanceMode = 'dark' | 'light' | 'system'

/** 按用户外观偏好(契约 docs/api/me-appearance.md) */
export interface AppearancePrefs {
  mode: AppearanceMode
  /** 主题色 #rrggbb */
  accent: string
  /** 空=无背景;http(s) 外链;/api/v1/backgrounds/<uid>.jpg=上传 */
  bgImage: string
  /** 卡片/侧栏不透明度 40~100(%) */
  cardOpacity: number
  /** 毛玻璃模糊 0~24(px) */
  blur: number
}

/** PUT /me/appearance 请求体:字段全可选,部分合并 */
export type AppearancePayload = Partial<AppearancePrefs>

export interface MeData {
  id: number
  username: string
  role: UserRole
  /** v0.10:菜单偏好(未设置 = null) */
  navPrefs: NavPrefs | null
  /** 头像三态:空=默认首字母;a01..a12=预设键;/api/v1/avatars/<uid>.png=自定义上传 */
  avatar?: string
  /** 外观偏好(未设置 = null,前端保留本地缓存/旧主题键迁移) */
  appearance: AppearancePrefs | null
}

// ---------- Dashboard ----------

export interface CpuInfo {
  percent: number
  cores: number
  model: string
}

export interface MemInfo {
  total: number
  used: number
  percent: number
}

export interface SwapInfo {
  total: number
  used: number
}

export interface DiskInfo {
  total: number
  used: number
  percent: number
}

export interface LoadInfo {
  load1: number
  load5: number
  load15: number
}

export interface NetInfo {
  rxTotal: number
  txTotal: number
}

export interface OverviewCounts {
  apps: number
  appsRunning: number
  runtimes: number
  tasksRunning: number
  containers: number
  containersRunning: number
}

export interface Overview {
  cpu: CpuInfo
  mem: MemInfo
  swap: SwapInfo
  disk: DiskInfo
  load: LoadInfo
  /** 秒 */
  uptime: number
  net: NetInfo
  platform: string
  hostname: string
  kernel: string
  arch: string
  counts: OverviewCounts
}

// ---------- Dashboard(v0.5 个人概览)----------

export interface MineCounts {
  apps: number
  appsRunning: number
  sites: number
  tasksRunning: number
  /** 以下为后端并行开发中的新增计数;旧版本后端可能缺失,前端按 0 展示 */
  crons?: number
  databases?: number
  containers?: number
  sharedSites?: number
  sharedContainers?: number
}

/** GET /dashboard/mine:普通用户的概览页数据源,不含系统级指标 */
export interface MineOverview {
  username: string
  counts: MineCounts
}

// ---------- System ----------

export interface SystemInfo {
  os: string
  platform: string
  platformVersion: string
  kernel: string
  arch: string
  hostname: string
  panelVersion: string
  dataDir: string
  docker: {
    installed: boolean
    version: string
    compose: string
  }
}

// ---------- Apps ----------

export type AppMode = 'docker' | 'local'

export type AppStatus =
  | 'installing'
  | 'running'
  | 'stopped'
  | 'uninstalling'
  | 'error'
  | 'unknown'

export interface PortMapping {
  host: number
  container: number
  protocol: 'tcp' | 'udp'
}

export interface VolumeMapping {
  host: string
  container: string
}

export interface EnvVar {
  name: string
  value: string
}

export interface App {
  id: number
  name: string
  description: string
  mode: AppMode
  status: AppStatus
  image: string
  ports: PortMapping[]
  volumes: VolumeMapping[]
  env: EnvVar[]
  command: string
  workdir: string
  runtimeId: number | null
  /** v0.11:虚拟环境路径(空串 = 不使用 venv;local 应用且用 venv 时为 <workdir>/.venv) */
  venvPath: string
  /** v0.12:进程运行用户(空 = 以面板用户运行) */
  runUser: string
  /** v0.12:环境变量文件绝对路径(空 = 未使用) */
  envFile: string
  /** v0.12:守护进程(进程异常退出 5 秒后自动拉起;连续快速失败 5 次停止) */
  autoRestart: boolean
  autostart: boolean
  containerName: string
  pid: number
  message: string
  /** 归属用户(v0.5) */
  ownerId: number
  ownerUsername: string
  createdAt: string
  updatedAt: string
}

export interface CreateAppDockerPayload {
  name: string
  description?: string
  mode: 'docker'
  image: string
  ports?: PortMapping[]
  volumes?: VolumeMapping[]
  env?: EnvVar[]
  autoStart?: boolean
}

export interface CreateAppLocalPayload {
  name: string
  description?: string
  mode: 'local'
  command: string
  workdir: string
  runtimeId?: number
  /** v0.11:使用虚拟环境(仅所选运行环境为 python 时;固定建在 <workdir>/.venv,须同时传 runtimeId) */
  useVenv?: boolean
  /** v0.12:进程运行用户(可选,≤64,须系统已存在;留空以面板用户运行) */
  runUser?: string
  /** v0.12:环境变量文件绝对路径(可选,≤512;KEY=VALUE,# 注释,值可带引号) */
  envFile?: string
  /** v0.12:守护进程(进程异常退出 5 秒后自动拉起;连续快速失败 5 次停止) */
  autoRestart?: boolean
  env?: EnvVar[]
  autostart?: boolean
}

export type CreateAppPayload = CreateAppDockerPayload | CreateAppLocalPayload

/** docker 创建返回 {app,taskId};local 创建返回 {app} */
export interface CreateAppResult {
  app: App
  taskId?: number
}

export interface UpdateAppPayload {
  description?: string
  image?: string
  ports?: PortMapping[]
  volumes?: VolumeMapping[]
  env?: EnvVar[]
  command?: string
  workdir?: string
  /** v0.12:进程运行用户(可选,≤64,须系统已存在) */
  runUser?: string
  /** v0.12:环境变量文件绝对路径(可选,≤512) */
  envFile?: string
  /** v0.12:守护进程(进程异常退出 5 秒后自动拉起) */
  autoRestart?: boolean
  autostart?: boolean
}

export type AppOperation = 'start' | 'stop' | 'restart' | 'uninstall'

export interface TaskRef {
  taskId: number
}

// ---------- Runtimes ----------

export type RuntimeName = 'node' | 'python' | 'java' | 'go' | 'php'

export type RuntimeStatus = 'installing' | 'ready' | 'error' | 'uninstalling'

export interface Runtime {
  id: number
  name: RuntimeName
  version: string
  status: RuntimeStatus
  /** 安装方式:"source"=源码编译;其余(含旧数据空串)一律视为 static 极速安装 */
  flavor: string
  installPath: string
  binPath: string
  isDefault: boolean
  message: string
  createdAt: string
}

/** PHP 安装方式:source=源码编译(支持在线装扩展),static=极速安装(static-php 预编译) */
export type RuntimeFlavor = 'source' | 'static'

export interface RemoteVersion {
  version: string
}

export interface CreateRuntimeResult {
  runtime: Runtime
  taskId: number
}

export interface DependencyPayload {
  workdir: string
  args?: string[]
  command?: string
}

// ---------- Runtimes(PHP 管理)----------

/** GET /runtimes/:id/php/modules:已内置扩展列表 */
export interface PhpModulesData {
  modules: string[]
}

/** PHP 扩展条目(注册表 + 自定义已装扩展;installed/supported 由后端算好) */
export interface PhpExtensionInfo {
  name: string
  type: string
  desc: string
  installed: boolean
  supported: boolean
}

/** GET /runtimes/:id/php/extensions */
export interface PhpExtensionsData {
  flavor: string
  /** 是否有扩展安装/卸载任务进行中(前端据此 5s 轮询刷新) */
  busy: boolean
  extensions: PhpExtensionInfo[]
}

/** GET /runtimes/:id/php/info:php -i 全文 */
export interface PhpInfoData {
  raw: string
}

/** GET /runtimes/:id/php/ini 的 sections(值 null = ini 中未显式设置) */
export interface PhpIniSections {
  upload: {
    uploadMaxFilesize: string | null
    postMaxSize: string | null
  }
  timeout: {
    maxExecutionTime: string | null
    maxInputTime: string | null
    defaultSocketTimeout: string | null
  }
  performance: {
    memoryLimit: string | null
    opcacheEnable: string | null
    opcacheMemoryConsumption: string | null
    opcacheInternedStringsBuffer: string | null
    opcacheMaxAcceleratedFiles: string | null
  }
  session: {
    saveHandler: string | null
    savePath: string | null
    gcMaxLifetime: string | null
  }
  disableFunctions: string[]
}

/** GET /runtimes/:id/php/ini(exists=false 时 raw 为空串、sections 各值为 null) */
export interface PhpIniData {
  path: string
  exists: boolean
  raw: string
  sections: PhpIniSections
}

/** PUT /runtimes/:id/php/ini/sections 请求体:sections 的部分或全部;未提供的键后端不动 */
export interface PhpIniSectionsPayload {
  upload?: Partial<PhpIniSections['upload']>
  timeout?: Partial<PhpIniSections['timeout']>
  performance?: Partial<PhpIniSections['performance']>
  session?: Partial<PhpIniSections['session']>
  disableFunctions?: string[]
}

/** PUT ini sections / ini raw 成功响应 */
export interface PhpIniSaveResult {
  restarted: boolean
  iniPath: string
}

/** php-fpm 日志类型(main = error_log,slow = 慢日志) */
export type PhpFpmLogType = 'main' | 'slow'

/** 站点日志类型(access = 访问日志,error = Nginx 错误日志;GET /sites/:id/logs?kind=) */
export type SiteLogKind = 'access' | 'error'

/** GET / PUT /runtimes/:id/php/fpm-config */
export interface PhpFpmConfigData {
  path: string
  raw: string
}

export interface PhpFpmConfigSaveResult {
  path: string
  restarted: boolean
}

// ---------- Tasks ----------

export type TaskType =
  | 'app_install'
  | 'app_uninstall'
  | 'runtime_install'
  | 'runtime_uninstall'
  | 'dependency'
  | 'component_install'
  | 'cron'
  | 'sysapp_install'
  | 'sysapp_uninstall'
  | 'php_ext_install'
  | 'php_ext_uninstall'
  | 'image.pull'
  | 'compose.op'
  /** v0.11:项目环境初始化(venv 创建/依赖安装/启动) */
  | 'project_init'

export type TaskStatus = 'pending' | 'queued' | 'running' | 'success' | 'failed' | 'canceled'

export interface Task {
  id: number
  type: TaskType
  name: string
  status: TaskStatus
  targetType: string
  targetId: number
  error: string
  /** 发起人(v0.5) */
  userId: number
  username: string
  createdAt: string
  startedAt: string
  finishedAt: string
}

export interface TaskPage {
  items: Task[]
  total: number
}

export interface TaskListQuery {
  status?: string
  type?: string
  page: number
  pageSize: number
}

// ---------- Containers ----------

export interface ContainerInfo {
  id: string
  name: string
  image: string
  state: string
  status: string
  ports: string
  createdAt: string
  /** litepanel.owner 标签值(v0.6 契约;无标签为空串) */
  owner: string
  /** v0.7:当前用户是否为该容器的被共享者 */
  shared?: boolean
}

export type ContainerOperation = 'start' | 'stop' | 'restart' | 'remove'

export interface ContainerOpResult {
  ok: boolean
}

// ---------- Settings ----------

export interface Settings {
  dataDir: string
  serverPort: number
  panelVersion: string
  allowRegister: boolean
}

export interface PasswordPayload {
  oldPassword: string
  newPassword: string
}

// ---------- Websites (Nginx) ----------

export interface NginxStatus {
  installed: boolean
  version: string
  running: boolean
  httpPort: number
  httpsPort: number
  binaryPath: string
  configPath: string
  /** certbot 是否可用(auto HTTPS 前提) */
  certbot: boolean
}

export type NginxOperation = 'start' | 'stop' | 'restart'

export interface NginxOpResult {
  ok: boolean
}

export interface NginxConfig {
  content: string
}

// ---------- Websites (PHP-FPM,多实例) ----------

/**
 * GET /websites/php-fpm/status 数组元素:单版本实例状态。
 * version 为 minor(如 "8.2"),与站点 phpVersion、runtime.version 前两段对齐。
 */
export interface PHPFPMStatus {
  installed: boolean
  version: string
  running: boolean
  listenAddr: string
  binaryPath: string
  configPath: string
}

/** GET /websites/php-fpm/status:全部 php-fpm 实例(v2 起 data 为数组) */
export type PHPFPMStatusList = PHPFPMStatus[]

export type PHPFPMOperation = 'start' | 'stop' | 'restart'

/** POST /websites/php-fpm/operations 请求体(version 必填,minor 如 "8.2") */
export interface PHPFPMOperatePayload {
  version: string
  operation: PHPFPMOperation
}

export interface PHPFPMOpResult {
  ok: boolean
}

// ---------- Sites ----------

/** v0.3 站点类型(8 种)+ v0.10.1 binary;mode 保留兼容,由后端从 type 推导 */
export type SiteType =
  | 'static'
  | 'php'
  | 'node'
  | 'go'
  | 'python'
  | 'java'
  | 'binary'
  | 'docker'
  | 'proxy'

export type SiteMode = 'proxy' | 'static'

export type SiteHttpsMode = 'auto' | 'http' | 'manual'

/** POST /sites/cert-upload 入参:证书/私钥文件(multipart cert/key)或粘贴的 PEM(JSON certPem/keyPem),二选一 */
export type CertUploadInput =
  | { certFile: File; keyFile: File }
  | { certPem: string; keyPem: string }

/** POST /sites/cert-upload 响应:后端校验 PEM 与匹配后落盘,返回可填入建站/SSL 保存的路径 */
export interface CertUploadResult {
  certPath: string
  keyPath: string
  /** 证书覆盖的域名(SAN/CN) */
  domains: string[]
  /** 证书到期时间(RFC3339) */
  expiresAt: string
}

export type SiteOperation = 'enable' | 'disable'

/** v0.8:重定向规则(type=host 时 to 须 http(s):// 开头,生成器自动拼 {uri}) */
export interface SiteRedirect {
  id: number
  type: 'host' | 'path'
  from: string
  to: string
  code: SiteRedirectCode
  enabled: boolean
}

export type SiteRedirectCode = 301 | 302 | 307 | 308

/** v0.8:路径反代规则(path 为 / 开头前缀,如 /api/*) */
export interface SiteProxyRule {
  id: number
  path: string
  target: string
  enabled: boolean
}

/** v0.8:防盗链(domains 非空时生效;exts 默认 jpg/jpeg/png/gif/webp/svg/mp4/mp3/zip/rar) */
export interface SiteHotlink {
  enabled: boolean
  allowEmpty: boolean
  domains: string[]
  exts: string[]
}

/** v0.8:访问限制(mode=off 时 ips 忽略) */
export interface SiteAccessCtl {
  mode: 'off' | 'allow' | 'deny'
  ips: string[]
}

/** WAF 站点级配置(null = 未设置,按关闭处理);mode:detection=仅检测 / blocking=直接拦截 */
export interface SiteWaf {
  enabled: boolean
  mode: 'detection' | 'blocking'
}

/** v0.8:伪静态模板(GET /sites/rewrite-templates;custom 为前端固定选项不在列表) */
export interface RewriteTemplate {
  key: string
  name: string
  description: string
  content: string
}

export interface RewriteTemplateList {
  items: RewriteTemplate[]
}

/** GET /sites/:id/config:本站 .conf 内容 */
export interface SiteConfigFile {
  content: string
  rawMode: boolean
  path: string
}

/** PUT /sites/:id/config 成功响应 */
export interface SiteConfigSaveResult {
  ok: boolean
  rawMode: boolean
  content: string
}

/** PUT /sites/:id/config 请求体:手改内容或恢复面板生成,二选一 */
export type SiteConfigPayload = { content: string; reset?: never } | { reset: true; content?: never }

export interface Site {
  id: number
  /** 域名列表,首项为主域名 */
  domains: string[]
  /** v0.3:站点类型;旧数据可能为空串,展示时回退 mode */
  type: SiteType
  mode: SiteMode
  upstreamAppId: number | null
  upstream: string
  root: string
  /** 根目录的文件管理器用户视角路径(空 = 无可跳转目录,如代理站) */
  rootView: string
  httpsMode: SiteHttpsMode
  /** 站点 HTTP 监听端口(0 = 全局端口,默认 80) */
  listenPort: number
  /** 站点 HTTPS 监听端口(0 = 全局端口,默认 443) */
  httpsPort: number
  certPath: string
  keyPath: string
  remark: string
  enabled: boolean
  /** v0.8:运行目录(root 下相对子目录,如 public;空 = 直接用 root) */
  runDir: string
  /** v0.8:防跨站 open_basedir(仅 php 站点生效) */
  openBasedir: boolean
  /** v0.8:默认文档(有序) */
  indexDocs: string[]
  /** v0.8:''|generic|wordpress|thinkphp|laravel|typecho|discuz_x3|custom */
  rewriteName: string
  /** v0.8:rewriteName=custom 时的自定义 Nginx 指令(≤2000 字符) */
  rewriteCustom: string
  /** v0.8:重定向规则(≤20 条) */
  redirects: SiteRedirect[]
  /** v0.8:路径反代规则(≤20 条) */
  proxyRules: SiteProxyRule[]
  /** v0.8:防盗链(null = 未设置,按 off 处理) */
  hotlink: SiteHotlink | null
  /** v0.8:访问限制(null = 未设置,按 off 处理) */
  accessCtl: SiteAccessCtl | null
  /** WAF 站点级配置(null = 未设置,按关闭处理;全局开关关闭或引擎不可用时整体不生效) */
  waf: SiteWaf | null
  /** v0.8:配置文件手改标记 */
  rawMode: boolean
  /** PHP 站点所选版本(minor,如 "8.2";php 站点非空,其他类型空串) */
  phpVersion: string
  /** 归属用户(v0.5) */
  ownerId: number
  ownerUsername: string
  /** v0.7:当前用户是否为该站点的被共享者 */
  shared?: boolean
  /** v0.7:被共享权限(恒含 'view') */
  sharedPerms?: string[]
  createdAt: string
  updatedAt: string
}

export interface CreateSitePayload {
  domains: string[]
  type: SiteType
  upstreamAppId?: number | null
  upstream?: string
  root?: string
  /** v0.10.1 binary / v0.11 node/go/python/java——启动命令(必填 ≤500 字符),创建后不可改 */
  command?: string
  /** v0.10.1 binary(可选,空 = 应用默认目录)/ v0.11 node/go/python/java(必填,绝对路径 ≤256 字符)——工作目录,创建后不可改 */
  workDir?: string
  /** v0.10.1 binary / v0.11 node/go/python/java——监听端口(1-65535,进程须监听 127.0.0.1:<port>),创建后不可改 */
  port?: number
  /** v0.11:本地运行环境 id(node/go/python/java 须与类型名匹配,binary 任意;不传 = 系统默认环境) */
  runtimeId?: number
  /** v0.11:环境变量(≤50 项) */
  env?: EnvVar[]
  /** v0.11:仅 type=python 读取——使用虚拟环境(固定建在 <workDir>/.venv);true 时须同时传 runtimeId */
  useVenv?: boolean
  /** v0.11:创建后安装依赖(node: npm install;python: pip install -r requirements.txt;go/java 无效不传) */
  installDeps?: boolean
  /** v0.12:仅项目类型 {node,go,python,java,binary} 读取——建站成功后在防火墙放行 TCP <port>(ufw/iptables;失败仅记日志不影响建站) */
  openPort?: boolean
  /** v0.12:仅项目类型读取——进程运行用户(≤64,须系统已存在;面板非 root 时后端启动会报错) */
  runUser?: string
  /** v0.12:仅项目类型读取——环境变量文件绝对路径(≤512;KEY=VALUE,# 注释,值可带引号);与 env 互斥 */
  envFile?: string
  /** v0.12:仅项目类型读取——守护模式:进程非人为退出 5 秒后自动拉起(连续快速失败 5 次停止) */
  autoRestart?: boolean
  /** 仅 type=php:PHP 版本(minor,如 "8.2";由所选 php 运行环境 version 前两段得出) */
  phpVersion?: string
  httpsMode: SiteHttpsMode
  /** 站点 HTTP 监听端口(缺省/0 = 全局端口,默认 80;非 0 须 1-65535) */
  listenPort?: number
  /** 站点 HTTPS 监听端口(缺省/0 = 全局端口,默认 443;非 0 须 1-65535) */
  httpsPort?: number
  certPath?: string
  keyPath?: string
  remark?: string
  enabled?: boolean
}

/** PUT 增量字段;type 不可变,不传;upstreamAppId 传 null 表示清除应用上游;v0.8 字段同样 nil=不修改 */
export interface UpdateSitePayload {
  domains?: string[]
  upstreamAppId?: number | null
  upstream?: string
  root?: string
  httpsMode?: SiteHttpsMode
  /** 站点 HTTP 监听端口(缺省 = 不修改;0 = 恢复全局端口) */
  listenPort?: number
  /** 站点 HTTPS 监听端口(缺省 = 不修改;0 = 恢复全局端口) */
  httpsPort?: number
  certPath?: string
  keyPath?: string
  remark?: string
  enabled?: boolean
  runDir?: string
  openBasedir?: boolean
  indexDocs?: string[]
  rewriteName?: string
  rewriteCustom?: string
  redirects?: SiteRedirect[]
  proxyRules?: SiteProxyRule[]
  hotlink?: SiteHotlink
  accessCtl?: SiteAccessCtl
  waf?: SiteWaf
  /** 仅 php 站点:切换 PHP 版本(minor 如 "8.2");null/缺省 = 不修改 */
  phpVersion?: string
}

/** GET /sites/options:建站可选项 */
export interface SiteOptions {
  /** static/php 站点默认根目录基址:/home/<username>/www(字段名保留兼容) */
  wwwrootBase: string
  /** 当前用户家目录:/home/<username>(后端可能新增,旧版不返回) */
  homeDir?: string
}

/** v0.11:taskId 存在(创建时传了 useVenv/installDeps)表示后端正在异步初始化项目环境;appId 为联动创建的本地应用 id */
export interface CreateSiteResult {
  site: Site
  appId?: number
  taskId?: number
}

export interface DnsCheck {
  domain: string
  resolved: string[]
  localIps: string[]
  publicIp: string | null
  match: boolean | null
}

// ---------- Users(v0.5,admin-only)----------

export type UserStatus = 'enabled' | 'disabled'

export interface User {
  id: number
  username: string
  role: UserRole
  status: UserStatus
  appCount: number
  siteCount: number
  createdAt: string
}

export interface CreateUserPayload {
  username: string
  password: string
  role: UserRole
}

/** PUT /users/:id:字段均可选(重置密码 / 启停 / 改角色) */
export interface UpdateUserPayload {
  password?: string
  status?: UserStatus
  role?: UserRole
}

// ---------- Logs(v0.5 操作日志)----------

export type AuditTargetType = 'app' | 'site' | 'runtime' | 'container' | 'component' | 'user'

export interface AuditLog {
  id: number
  userId: number
  username: string
  action: string
  targetType: AuditTargetType
  targetId: number | null
  targetName: string
  detail: string
  createdAt: string
}

export interface LogPage {
  items: AuditLog[]
  total: number
}

export interface LogListQuery {
  page: number
  pageSize: number
  userId?: number
  action?: string
}

// ---------- Docker(v0.10;除 /containers 外接口均为 admin-only)----------

/** GET /docker/images 列表项(size 为 docker CLI 人类可读串,如 "187.69MB") */
export interface DockerImage {
  id: string
  repository: string
  tag: string
  size: string
  createdAt: string
}

/** GET /docker/images 响应 */
export interface DockerImageList {
  installed: boolean
  compose: boolean
  images: DockerImage[]
}

/** POST /docker/images/pull 请求体(registryId 命中时后端给 image 前缀仓库地址) */
export interface DockerPullPayload {
  image: string
  registryId?: number
}

/** GET /docker/networks 列表项 */
export interface DockerNetwork {
  name: string
  driver: string
  scope: string
  internal: boolean
  createdAt: string
}

/** POST /docker/networks 请求体(driver 缺省 = bridge) */
export interface DockerNetworkPayload {
  name: string
  driver?: string
}

/** GET /docker/volumes 列表项 */
export interface DockerVolume {
  name: string
  driver: string
}

/** 容器编排项目来源:panel=面板托管 / external=外部 */
export type ComposeSource = 'panel' | 'external'

/** GET /docker/compose/projects 列表项 */
export interface ComposeProject {
  name: string
  status: string
  source: ComposeSource
  configFiles: string[]
}

/** GET /docker/compose/projects 响应 */
export interface ComposeProjectList {
  composeAvailable: boolean
  projects: ComposeProject[]
}

/** GET /docker/compose/:name 响应 */
export interface ComposeFileData {
  name: string
  content: string
}

/** POST /docker/compose 请求体(新建编排) */
export interface ComposeCreatePayload {
  name: string
  content: string
}

/** POST /docker/compose/:name/operations 操作类型 */
export type ComposeOperation = 'up' | 'stop' | 'down'

/** GET /docker/registries 列表项(不回传 password) */
export interface DockerRegistry {
  id: number
  name: string
  url: string
  username: string
  auth: boolean
  createdAt: string
}

/** POST /docker/registries 请求体(auth=true 时 username/password 必填) */
export interface DockerRegistryPayload {
  name: string
  url: string
  username?: string
  password?: string
  auth: boolean
}

/** GET /docker/info 响应(只读信息聚合) */
export interface DockerStatus {
  installed: boolean
  version: string
  compose: boolean
}

export interface DockerInfoData {
  installed: boolean
  version: string
  composeVersion: string
  driver: string
  cgroupDriver: string
  rootDir: string
  containersRunning: number
  containersPaused: number
  containersStopped: number
  imagesCount: number
  mirrors: string[]
}

// ---------- API Token 与写审批(AI 操作) ----------

/** API Token 权限范围:read 只读(GET/HEAD,apply dryRun 除外),write 可写 */
export type ApiTokenScope = 'read' | 'write'

/** GET /api-tokens 列表项(本人 token;明文不下发,仅 prefix 供辨认) */
export interface ApiTokenInfo {
  id: number
  name: string
  /** 明文前 8 位,如 lp_ab12cd */
  prefix: string
  scope: ApiTokenScope
  /** 写请求需人工审批后才执行(仅 scope=write 有意义) */
  requireApproval: boolean
  /** 最后使用时间(ISO);从未使用为 null */
  lastUsedAt: string | null
  /** 过期时间(ISO);null = 永不过期 */
  expiresAt: string | null
  createdAt: string
}

/** POST /api-tokens 请求体(expiresInDays 省略 = 永不过期,1~3650) */
export interface CreateApiTokenPayload {
  name: string
  scope: ApiTokenScope
  requireApproval: boolean
  expiresInDays?: number
}

/** POST /api-tokens 响应:token 记录 + 明文(仅此一次,关窗后无法再查看) */
export interface CreatedApiToken extends ApiTokenInfo {
  token: string
}

/** 写审批状态:pending 待批 / approved 已批准执行中 / rejected 已拒绝 / executed 已执行 */
export type ApprovalStatus = 'pending' | 'approved' | 'rejected' | 'executed'

/** 写请求来源:api 直连 / cli 命令行 / mcp AI 客户端 */
export type ApprovalSource = 'api' | 'cli' | 'mcp'

/** GET /approvals 列表项(本人 token 发起的写审批) */
export interface PendingApprovalInfo {
  id: number
  tokenName: string
  method: string
  path: string
  source: ApprovalSource
  status: ApprovalStatus
  createdAt: string
  /** 批准重放后的 HTTP 状态码;0 = 未执行 */
  resultStatus: number
}
