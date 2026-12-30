/**
 * fetch 封装:自动携带 token、解 envelope,code !== 0 抛 ApiError(message);
 * 401 统一清除 token 并跳转 /login。
 */
import type {
  AdminSessionInfo,
  AppearancePayload,
  AppearancePrefs,
  ApiTokenInfo,
  App,
  AppBindPendingData,
  AppOperation,
  AppTicketData,
  AuthStatus,
  NginxConfig,
  NginxOpResult,
  NginxOperation,
  NginxStatus,
  ComposeCreatePayload,
  ComposeFileData,
  ComposeOperation,
  CertUploadInput,
  CertUploadResult,
  ComposeProjectList,
  ContainerInfo,
  ContainerOpResult,
  ContainerOperation,
  CreateApiTokenPayload,
  CreateAppPayload,
  CreateAppResult,
  CreatedApiToken,
  CreateRuntimeResult,
  CreateSitePayload,
  CreateSiteResult,
  CreateUserPayload,
  DependencyPayload,
  DnsCheck,
  DockerImageList,
  DockerInfoData,
  DockerStatus,
  DockerNetwork,
  DockerNetworkPayload,
  DockerPullPayload,
  DockerRegistry,
  DockerRegistryPayload,
  DockerVolume,
  Envelope,
  EnvVar,
  LogListQuery,
  LogPage,
  LoginPayload,
  MeData,
  MineOverview,
  NavPrefs,
  NavPrefsPayload,
  Overview,
  PasswordPayload,
  PendingApprovalInfo,
  PHPFPMOpResult,
  PHPFPMOperatePayload,
  PHPFPMStatusList,
  PhpExtensionsData,
  PhpFpmConfigData,
  PhpFpmConfigSaveResult,
  PhpFpmLogType,
  PhpIniData,
  PhpIniSaveResult,
  PhpIniSectionsPayload,
  PhpInfoData,
  PhpModulesData,
  PortMapping,
  QrLoginCreateData,
  QrLoginPollData,
  RemoteVersion,
  RewriteTemplateList,
  Runtime,
  RuntimeFlavor,
  RuntimeName,
  SessionInfo,
  Settings,
  SetupPayload,
  Site,
  SiteConfigFile,
  SiteConfigPayload,
  SiteConfigSaveResult,
  SiteLogKind,
  SiteOperation,
  SiteOptions,
  SystemInfo,
  Task,
  TaskListQuery,
  TaskPage,
  TaskRef,
  TokenData,
  UpdateAppPayload,
  UpdateSitePayload,
  UpdateUserPayload,
  User,
  VolumeMapping,
} from './types'

const BASE = '/api/v1'
const TOKEN_KEY = 'litepanel_token'

export class ApiError extends Error {
  readonly status: number
  readonly code: number

  constructor(message: string, status: number, code: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

/** 模块级 token 缓存:首次读取后驻留内存,避免每次请求都访问 localStorage */
let tokenCache: string | null | undefined

export function getToken(): string | null {
  if (tokenCache === undefined) {
    try {
      tokenCache = localStorage.getItem(TOKEN_KEY)
    } catch {
      return null
    }
  }
  return tokenCache
}

export function setToken(token: string): void {
  try {
    localStorage.setItem(TOKEN_KEY, token)
    tokenCache = token
  } catch {
    /* 忽略隐私模式等存储异常 */
  }
}

export function clearToken(): void {
  try {
    localStorage.removeItem(TOKEN_KEY)
  } catch {
    /* 同上 */
  }
  tokenCache = null
}

function handle401(): void {
  clearToken()
  const { pathname } = window.location
  if (pathname !== '/login' && pathname !== '/setup') {
    window.location.assign('/login')
  }
}

/**
 * 403 统一提示(v0.5):api 层无法直接触达 Toast context,
 * 经 window 事件转发给 ToastProvider 弹「需要管理员权限」。
 */
export const FORBIDDEN_EVENT = 'litepanel:forbidden'

let lastForbiddenAt = 0
function notifyForbidden(): void {
  const now = Date.now()
  // 并发多个 403(如普通用户页面同时发起多个 admin-only 查询)只提示一次
  if (now - lastForbiddenAt < 1500) return
  lastForbiddenAt = now
  window.dispatchEvent(new CustomEvent(FORBIDDEN_EVENT))
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const token = getToken()
  // FormData(文件上传)由浏览器自动生成 multipart 边界,不能强制 JSON Content-Type
  const baseHeaders: Record<string, string> =
    init?.body instanceof FormData ? {} : { 'Content-Type': 'application/json' }
  let res: Response
  try {
    res = await fetch(`${BASE}${path}`, {
      ...init,
      headers: {
        ...baseHeaders,
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...(init?.headers as Record<string, string> | undefined),
      },
    })
  } catch {
    throw new ApiError('网络错误,请检查面板服务是否可达', 0, 0)
  }

  let body: Envelope<T> | null = null
  try {
    body = (await res.json()) as Envelope<T>
  } catch {
    /* 非 JSON 响应 */
  }

  if (!res.ok || !body || body.code !== 0) {
    if (res.status === 401) {
      handle401()
    }
    if (res.status === 403) {
      notifyForbidden()
    }
    throw new ApiError(body?.message || `请求失败(HTTP ${res.status})`, res.status, body?.code ?? res.status)
  }
  return body.data
}

/** 拉取纯文本响应(text/plain,如容器日志) */
export function apiText(path: string): Promise<string> {
  return requestText(path)
}

/** 通用 JSON 请求(新增功能模块的 api 文件使用,与 api 对象同协议) */
export function apiRequest<T>(path: string, init?: RequestInit): Promise<T> {
  return request<T>(path, init)
}

/**
 * 通用二进制请求(下载文件等,返回 Blob):同 apiRequest 携 token;
 * 响应 content-type 为 json(envelope 错误)时按 apiRequest 同规则抛 ApiError。
 */
export async function apiBlob(path: string, init?: RequestInit): Promise<Blob> {
  const token = getToken()
  let res: Response
  try {
    res = await fetch(`${BASE}${path}`, {
      ...init,
      headers: {
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...(init?.headers as Record<string, string> | undefined),
      },
    })
  } catch {
    throw new ApiError('网络错误,请检查面板服务是否可达', 0, 0)
  }

  const contentType = res.headers.get('content-type') ?? ''
  if (contentType.includes('application/json')) {
    let body: Envelope<unknown> | null = null
    try {
      body = (await res.json()) as Envelope<unknown>
    } catch {
      /* 非 JSON body */
    }
    if (!res.ok || !body || body.code !== 0) {
      if (res.status === 401) handle401()
      if (res.status === 403) notifyForbidden()
      throw new ApiError(body?.message || `下载失败(HTTP ${res.status})`, res.status, body?.code ?? res.status)
    }
    // code === 0 但返回 JSON:正常导出不会出现,防御性报错避免把 JSON 当文件下载
    throw new ApiError('接口返回 JSON 而非文件流', res.status, body.code)
  }
  if (!res.ok) {
    if (res.status === 401) handle401()
    if (res.status === 403) notifyForbidden()
    throw new ApiError(`下载失败(HTTP ${res.status})`, res.status, res.status)
  }
  return res.blob()
}

/** 拼接带 token 的 WebSocket 地址(终端等长连接) */
export function wsUrl(path: string): string {
  const token = getToken() ?? ''
  const proto = window.location.protocol === 'https:' ? 'wss' : 'ws'
  return `${proto}://${window.location.host}${BASE}${path}${path.includes('?') ? '&' : '?'}token=${encodeURIComponent(token)}`
}

async function requestText(path: string): Promise<string> {
  const token = getToken()
  let res: Response
  try {
    res = await fetch(`${BASE}${path}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    })
  } catch {
    throw new ApiError('网络错误,请检查面板服务是否可达', 0, 0)
  }
  if (!res.ok) {
    if (res.status === 401) {
      handle401()
    }
    if (res.status === 403) {
      notifyForbidden()
    }
    throw new ApiError(`日志获取失败(HTTP ${res.status})`, res.status, res.status)
  }
  return res.text()
}

function post(path: string, body?: unknown): Promise<unknown> {
  return request(path, { method: 'POST', body: body === undefined ? undefined : JSON.stringify(body) })
}

/** 拼接带 token 的完整 SSE 地址(EventSource 无法携带 Header) */
export function sseUrl(path: string): string {
  const token = getToken() ?? ''
  return `${BASE}${path}${path.includes('?') ? '&' : '?'}token=${encodeURIComponent(token)}`
}

/** 查询键工厂 */
export const qk = {
  authStatus: ['auth-status'] as const,
  me: ['me'] as const,
  overview: ['overview'] as const,
  mine: ['dashboard-mine'] as const,
  system: ['system'] as const,
  apps: ['apps'] as const,
  app: (id: number) => ['apps', id] as const,
  runtimes: ['runtimes'] as const,
  remoteVersions: (name: string, flavor?: string) => ['runtime-versions', name, flavor ?? 'static'] as const,
  phpExtensions: (id: number) => ['php-extensions', id] as const,
  tasks: (q: TaskListQuery) => ['tasks', q] as const,
  containers: ['containers'] as const,
  settings: ['settings'] as const,
  nginxStatus: ['nginx-status'] as const,
  nginxConfig: ['nginx-config'] as const,
  phpFpmStatus: ['php-fpm-status'] as const,
  phpModules: (id: number) => ['php-modules', id] as const,
  phpInfo: (id: number) => ['php-info', id] as const,
  phpIni: (id: number) => ['php-ini', id] as const,
  phpFpmConfig: (id: number) => ['php-fpm-config', id] as const,
  sites: ['sites'] as const,
  siteOptions: ['site-options'] as const,
  siteConfig: (id: number) => ['sites', id, 'config'] as const,
  rewriteTemplates: ['rewrite-templates'] as const,
  users: ['users'] as const,
  logs: (q: LogListQuery) => ['logs', q] as const,
  // Auth 会话(v0.13)
  sessions: ['auth-sessions'] as const,
  adminSessions: ['auth-admin-sessions'] as const,
  // API Token 与写审批(AI 操作)
  apiTokens: ['api-tokens'] as const,
  approvals: ['approvals'] as const,
  // Docker(v0.10;详情类 key 以父 key 为前缀,父键失效即可级联)
  dockerImages: ['docker-images'] as const,
  dockerNetworks: ['docker-networks'] as const,
  dockerVolumes: ['docker-volumes'] as const,
  dockerCompose: ['docker-compose'] as const,
  dockerRegistries: ['docker-registries'] as const,
  dockerInfo: ['docker-info'] as const,
  dockerStatus: ['docker-status'] as const,
}

export const api = {
  // Auth
  authStatus: () => request<AuthStatus>('/auth/status'),
  setup: (payload: SetupPayload) => post('/auth/setup', payload) as Promise<TokenData>,
  login: (payload: LoginPayload) => post('/auth/login', payload) as Promise<TokenData>,
  register: (payload: LoginPayload) => post('/auth/register', payload) as Promise<TokenData>,
  /** v0.13:吊销当前会话(退出登录时 fire-and-forget 调用,失败不阻塞本地登出) */
  logout: () => post('/auth/logout') as Promise<{ ok: boolean }>,
  me: () => request<MeData>('/auth/me'),
  // Auth(v0.13 会话管理 + 扫码登录 + App 接入)
  sessions: () => request<SessionInfo[]>('/auth/sessions'),
  revokeSession: (id: string) =>
    request<{ ok: boolean }>(`/auth/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  adminSessions: (userId?: number) =>
    request<AdminSessionInfo[]>(
      `/auth/admin/sessions${userId != null ? `?userId=${encodeURIComponent(String(userId))}` : ''}`,
    ),
  revokeAdminSession: (id: string) =>
    request<{ ok: boolean }>(`/auth/admin/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  createAppTicket: () => post('/auth/app-ticket') as Promise<AppTicketData>,
  /** v0.13:ticket 关联的挂起绑定请求(App 扫码后产生;ticket 不属于当前用户 → 404) */
  pendingAppBindRequests: (ticket: string) =>
    request<AppBindPendingData>(`/auth/app-bind/pending?ticket=${encodeURIComponent(ticket)}`),
  /** v0.13:对绑定请求决策;非本人 ticket 或非 pending → 404。决策后原 ticket 已失效 */
  decideAppBind: (bindId: string, approve: boolean) =>
    post(`/auth/app-bind/${encodeURIComponent(bindId)}/decision`, { approve }) as Promise<{ ok: boolean }>,
  createQrLogin: (deviceName: string) =>
    post('/auth/qr-login', { deviceName }) as Promise<QrLoginCreateData>,
  /** 轮询扫码状态;confirmed 后 token 一次性消费,之后恒返回 expired */
  pollQrLogin: (qrId: string) =>
    request<QrLoginPollData>(`/auth/qr-login/${encodeURIComponent(qrId)}`),

  // Dashboard / System
  overview: () => request<Overview>('/dashboard/overview'),
  mineOverview: () => request<MineOverview>('/dashboard/mine'),
  systemInfo: () => request<SystemInfo>('/system/info'),

  // Apps
  listApps: () => request<App[]>('/apps'),
  createApp: (payload: CreateAppPayload) => post('/apps', payload) as Promise<CreateAppResult>,
  /** v0.11:为 local 应用创建/重建虚拟环境(应用须 stopped,后端校验;返回后台任务 id) */
  createAppVenv: (id: number) => post(`/apps/${id}/venv`) as Promise<TaskRef>,
  getApp: (id: number) => request<App>(`/apps/${id}`),
  updateApp: (id: number, payload: UpdateAppPayload) =>
    request<App>(`/apps/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  appOperation: (id: number, operation: AppOperation) =>
    post(`/apps/${id}/operations`, { operation }) as Promise<App | TaskRef>,
  appLogsUrl: (id: number, tail = 200) => `/apps/${id}/logs?tail=${tail}&follow=1`,

  // Runtimes
  listRuntimes: () => request<Runtime[]>('/runtimes'),
  /**
   * 远端可选版本。不传 flavor 保持原行为(static 极速列表,RemoteVersion[]);
   * flavor=source 为源码编译列表,契约返回 string[],此处归一为 RemoteVersion[] 供调用方统一使用。
   */
  remoteVersions: async (name: RuntimeName, flavor?: RuntimeFlavor) => {
    const query = flavor ? `&flavor=${encodeURIComponent(flavor)}` : ''
    const data = await request<ReadonlyArray<RemoteVersion | string>>(
      `/runtimes/remote?name=${encodeURIComponent(name)}${query}`,
    )
    return data.map((v) => (typeof v === 'string' ? { version: v } : v))
  },
  createRuntime: (payload: { name: RuntimeName; version: string; flavor?: RuntimeFlavor }) =>
    post('/runtimes', payload) as Promise<CreateRuntimeResult>,
  setDefaultRuntime: (id: number) => post(`/runtimes/${id}/default`) as Promise<Runtime>,
  /** 取消配置到命令行:删除软链并清除该 name 的默认标记,返回更新后的 Runtime */
  unlinkRuntime: (id: number) => post(`/runtimes/${id}/unlink`) as Promise<Runtime>,
  /** 一键重装:error 状态的运行环境按原 name/version/flavor 重跑安装任务 */
  reinstallRuntime: (id: number) => post(`/runtimes/${id}/reinstall`) as Promise<CreateRuntimeResult>,
  deleteRuntime: (id: number) =>
    request<TaskRef>(`/runtimes/${id}`, { method: 'DELETE' }),
  installDependencies: (id: number, payload: DependencyPayload) =>
    post(`/runtimes/${id}/dependencies`, payload) as Promise<TaskRef>,

  // Runtimes(PHP 管理,admin-only)
  phpModules: (id: number) => request<PhpModulesData>(`/runtimes/${id}/php/modules`),
  /** 扩展注册表 + 已装状态(source 编译支持在线安装/卸载;busy=有扩展任务进行中) */
  phpExtensions: (id: number) => request<PhpExtensionsData>(`/runtimes/${id}/php/extensions`),
  /** 安装注册表内扩展(创建任务) */
  installPhpExtension: (id: number, name: string) =>
    post(`/runtimes/${id}/php/extensions`, { name }) as Promise<TaskRef>,
  /** pecl 安装自定义扩展(version 留空 = 最新版) */
  installPhpExtensionPecl: (id: number, pkg: string, version?: string) =>
    post(`/runtimes/${id}/php/extensions/pecl`, {
      package: pkg,
      ...(version ? { version } : {}),
    }) as Promise<TaskRef>,
  /** 卸载已安装扩展(创建任务) */
  uninstallPhpExtension: (id: number, name: string) =>
    request<TaskRef>(`/runtimes/${id}/php/extensions/${encodeURIComponent(name)}`, {
      method: 'DELETE',
    }),
  phpInfo: (id: number) => request<PhpInfoData>(`/runtimes/${id}/php/info`),
  phpIni: (id: number) => request<PhpIniData>(`/runtimes/${id}/php/ini`),
  /** 部分保存 ini sections:payload 中未提供的键后端不动 */
  putPhpIniSections: (id: number, payload: PhpIniSectionsPayload) =>
    request<PhpIniSaveResult>(`/runtimes/${id}/php/ini/sections`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  /** 全文覆盖 php.ini(raw ≤ 512KB) */
  putPhpIniRaw: (id: number, raw: string) =>
    request<PhpIniSaveResult>(`/runtimes/${id}/php/ini/raw`, {
      method: 'PUT',
      body: JSON.stringify({ raw }),
    }),
  phpFpmConfig: (id: number) => request<PhpFpmConfigData>(`/runtimes/${id}/php/fpm-config`),
  /** 全文覆盖 php-fpm.conf;后端 php-fpm --test 校验失败返回 400(message 含测试输出) */
  putPhpFpmConfig: (id: number, raw: string) =>
    request<PhpFpmConfigSaveResult>(`/runtimes/${id}/php/fpm-config`, {
      method: 'PUT',
      body: JSON.stringify({ raw }),
    }),

  // Tasks
  tasks: (q: TaskListQuery) => {
    const params = new URLSearchParams()
    if (q.status) params.set('status', q.status)
    if (q.type) params.set('type', q.type)
    params.set('page', String(q.page))
    params.set('pageSize', String(q.pageSize))
    return request<TaskPage>(`/tasks?${params.toString()}`)
  },
  task: (id: number) => request<Task>(`/tasks/${id}`),
  cancelTask: (id: number) => post(`/tasks/${id}/cancel`) as Promise<Task>,
  taskLogsUrl: (id: number, tail = 200, follow: 0 | 1 = 1) =>
    `/tasks/${id}/logs?tail=${tail}&follow=${follow}`,

  // Containers
  containers: () => request<ContainerInfo[]>('/containers'),
  containerOperation: (id: string, operation: ContainerOperation) =>
    post(`/containers/${id}/operations`, { operation }) as Promise<ContainerOpResult>,

  // Me preferences(v0.10,所有登录用户)
  myPreferences: () => request<NavPrefs>('/me/preferences'),
  updateMyPreferences: (payload: NavPrefsPayload) =>
    request<NavPrefs>('/me/preferences', { method: 'PUT', body: JSON.stringify(payload) }),

  // Me appearance(按用户外观:模式/主题色/背景图/透明度/模糊,所有登录用户)
  myAppearance: () => request<AppearancePrefs>('/me/appearance'),
  updateMyAppearance: (payload: AppearancePayload) =>
    request<AppearancePrefs>('/me/appearance', { method: 'PUT', body: JSON.stringify(payload) }),
  /** 上传背景图(base64,≤8MB);成功返回新 bgImage 与完整外观 */
  uploadBackground: (data: string, mime: string) =>
    post('/me/background', { data, mime }) as Promise<{ bgImage: string; appearance: AppearancePrefs }>,
  /** 清除背景(外链/上传均清);返回清除后的完整外观 */
  clearBackground: () =>
    request<AppearancePrefs>('/me/background', { method: 'DELETE' }),
  /** 带 token 拉取站内背景图字节(CSS 背景无法携带 Authorization,前端转 blob URL) */
  backgroundBlob: (path: string) => apiBlob(path.replace(/^\/api\/v1/, '')),

  // Docker 扩展(v0.10,admin-only;DELETE 路径参数一律 encodeURIComponent)
  dockerImages: () => request<DockerImageList>('/docker/images'),
  deleteDockerImage: (ref: string) =>
    request<unknown>(`/docker/images/${encodeURIComponent(ref)}`, { method: 'DELETE' }),
  pullDockerImage: (payload: DockerPullPayload) =>
    post('/docker/images/pull', payload) as Promise<TaskRef>,
  dockerNetworks: () => request<DockerNetwork[]>('/docker/networks'),
  createDockerNetwork: (payload: DockerNetworkPayload) => post('/docker/networks', payload),
  deleteDockerNetwork: (name: string) =>
    request<unknown>(`/docker/networks/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  dockerVolumes: () => request<DockerVolume[]>('/docker/volumes'),
  createDockerVolume: (payload: { name: string }) => post('/docker/volumes', payload),
  deleteDockerVolume: (name: string) =>
    request<unknown>(`/docker/volumes/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  dockerComposeProjects: () => request<ComposeProjectList>('/docker/compose/projects'),
  dockerComposeFile: (name: string) =>
    request<ComposeFileData>(`/docker/compose/${encodeURIComponent(name)}`),
  createDockerCompose: (payload: ComposeCreatePayload) => post('/docker/compose', payload),
  updateDockerCompose: (name: string, content: string) =>
    request<unknown>(`/docker/compose/${encodeURIComponent(name)}`, {
      method: 'PUT',
      body: JSON.stringify({ content }),
    }),
  dockerComposeOperation: (name: string, operation: ComposeOperation) =>
    post(`/docker/compose/${encodeURIComponent(name)}/operations`, { operation }) as Promise<TaskRef>,
  deleteDockerCompose: (name: string) =>
    request<unknown>(`/docker/compose/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  dockerRegistries: () => request<DockerRegistry[]>('/docker/registries'),
  createDockerRegistry: (payload: DockerRegistryPayload) =>
    post('/docker/registries', payload) as Promise<DockerRegistry>,
  deleteDockerRegistry: (id: number) =>
    request<unknown>(`/docker/registries/${id}`, { method: 'DELETE' }),
  dockerInfo: () => request<DockerInfoData>('/docker/info'),
  dockerStatus: () => request<DockerStatus>('/docker/status'),
  /** 可视化安装 Docker Engine + Compose 插件(admin-only,异步任务) */
  installDocker: () => post('/docker/install') as Promise<TaskRef>,

  // Settings
  settings: () => request<Settings>('/settings'),
  updateRegisterSetting: (allowRegister: boolean) =>
    request<{ allowRegister: boolean }>('/settings/register', {
      method: 'PUT',
      body: JSON.stringify({ allowRegister }),
    }),
  changePassword: (payload: PasswordPayload) => post('/settings/password', payload) as Promise<null>,

  // API Token 与写审批(AI 操作;仅本人,admin 也只管自己的)
  // 列表契约兼容裸数组与 {items} 包裹两种形态,此处统一归一为数组
  listApiTokens: async (): Promise<ApiTokenInfo[]> => {
    const data = await request<ApiTokenInfo[] | { items: ApiTokenInfo[] }>('/api-tokens')
    return Array.isArray(data) ? data : (data.items ?? [])
  },
  /** 创建 token;响应含明文 token,仅此一次 */
  createApiToken: (payload: CreateApiTokenPayload) =>
    post('/api-tokens', payload) as Promise<CreatedApiToken>,
  deleteApiToken: (id: number) =>
    request<{ ok: boolean }>(`/api-tokens/${id}`, { method: 'DELETE' }),
  listApprovals: async (): Promise<PendingApprovalInfo[]> => {
    const data = await request<PendingApprovalInfo[] | { items: PendingApprovalInfo[] }>(
      '/approvals',
    )
    return Array.isArray(data) ? data : (data.items ?? [])
  },
  /** 批准待批写请求:后端立即重放原请求,返回更新后的审批记录(含 resultStatus) */
  approveApproval: (id: number) =>
    post(`/approvals/${id}/approve`) as Promise<PendingApprovalInfo>,
  rejectApproval: (id: number) =>
    post(`/approvals/${id}/reject`) as Promise<PendingApprovalInfo>,

  // Users(v0.5,admin-only)
  listUsers: () => request<User[]>('/users'),
  createUser: (payload: CreateUserPayload) => post('/users', payload) as Promise<User>,
  updateUser: (id: number, payload: UpdateUserPayload) =>
    request<User>(`/users/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteUser: (id: number) => request<{ ok: boolean }>(`/users/${id}`, { method: 'DELETE' }),

  // Logs(v0.5)
  logs: (q: LogListQuery) => {
    const params = new URLSearchParams()
    params.set('page', String(q.page))
    params.set('pageSize', String(q.pageSize))
    if (q.userId != null) params.set('userId', String(q.userId))
    if (q.action) params.set('action', q.action)
    return request<LogPage>(`/logs?${params.toString()}`)
  },

  // Websites (Nginx)
  // 契约(api.md):data 外层包一层 { nginx: NginxStatus },此处解包
  nginxStatus: async (): Promise<NginxStatus> => (await request<{ nginx: NginxStatus }>('/websites/status')).nginx,
  /** 通过系统包管理器(apt/dnf)安装 nginx + certbot */
  installNginx: () => post('/websites/install') as Promise<TaskRef>,
  nginxOperation: (operation: NginxOperation) =>
    post('/websites/operations', { operation }) as Promise<NginxOpResult>,
  /** Nginx 全局错误日志(text/plain,admin-only;主配置 error_log) */
  nginxLogs: (tail = 200) => apiText(`/websites/logs?kind=error&tail=${tail}`),
  nginxLogsUrl: (tail = 200) => `/websites/logs?kind=error&tail=${tail}&follow=1`,
  nginxConfig: () => request<NginxConfig>('/websites/config'),

  // Websites (PHP-FPM,多实例)
  // 契约:v2 起 data 为实例数组(每版本一项,version 为 minor 如 "8.2")
  phpFpmStatus: () => request<PHPFPMStatusList>('/websites/php-fpm/status'),
  /** 启停/重启指定版本实例(version 必填,minor 如 "8.2") */
  phpFpmOperate: (payload: PHPFPMOperatePayload) =>
    post('/websites/php-fpm/operations', payload) as Promise<PHPFPMOpResult>,
  /** version 必填(minor);type:main = error_log,slow = 慢日志 */
  phpFpmLogsUrl: (version: string, tail = 200, follow: 0 | 1 = 1, type: PhpFpmLogType = 'main') =>
    `/websites/php-fpm/logs?tail=${tail}&follow=${follow}&type=${type}&version=${encodeURIComponent(version)}`,

  // Sites
  listSites: () => request<Site[]>('/sites'),
  siteOptions: () => request<SiteOptions>('/sites/options'),
  createSite: (payload: CreateSitePayload) => post('/sites', payload) as Promise<CreateSiteResult>,
  /**
   * 手动上传证书:文件走 multipart(cert/key 字段),粘贴走 JSON(certPem/keyPem);
   * 后端校验 PEM 与证书私钥匹配后落盘,返回 certPath/keyPath/域名/到期时间,校验失败抛 ApiError(后端 message)。
   */
  uploadSiteCert: (input: CertUploadInput): Promise<CertUploadResult> => {
    if ('certFile' in input) {
      const form = new FormData()
      form.append('cert', input.certFile)
      form.append('key', input.keyFile)
      return request<CertUploadResult>('/sites/cert-upload', { method: 'POST', body: form })
    }
    return post('/sites/cert-upload', { certPem: input.certPem, keyPem: input.keyPem }) as Promise<CertUploadResult>
  },
  getSite: (id: number) => request<Site>(`/sites/${id}`),
  updateSite: (id: number, payload: UpdateSitePayload) =>
    request<Site>(`/sites/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  siteOperation: (id: number, operation: SiteOperation) =>
    post(`/sites/${id}/operations`, { operation }) as Promise<Site>,
  deleteSite: (id: number) => request<{ ok: boolean }>(`/sites/${id}`, { method: 'DELETE' }),
  dnsCheck: (domain: string) => request<DnsCheck>(`/sites/dns-check?domain=${encodeURIComponent(domain)}`),
  /** 站点日志(text/plain;kind=access 访问日志一行一个 Nginx JSON,kind=error 错误日志纯文本行) */
  siteLogs: (id: number, tail = 200, kind: SiteLogKind = 'access') =>
    apiText(`/sites/${id}/logs?kind=${kind}&tail=${tail}`),
  /** 站点 PHP 错误日志(text/plain,纯文本行);仅 type=php 站点存在,其他类型返回 404 */
  sitePHPLogs: (id: number, tail = 200) => apiText(`/sites/${id}/php-logs?tail=${tail}`),
  /** 站点日志 SSE 地址(kind=access/error,配 LogViewer mode="sse") */
  siteLogsUrl: (id: number, tail = 200, kind: SiteLogKind = 'access') =>
    `/sites/${id}/logs?kind=${kind}&tail=${tail}&follow=1`,
  /** 站点 PHP 错误日志 SSE 地址(仅 type=php 站点) */
  sitePHPLogsUrl: (id: number, tail = 200) => `/sites/${id}/php-logs?tail=${tail}&follow=1`,
  /** v0.8:本站 .conf 内容(rawMode=手改标记,path=绝对路径;文件不存在按 DB 即时渲染) */
  getSiteConfig: (id: number) => request<SiteConfigFile>(`/sites/${id}/config`),
  /**
   * v0.8:保存本站 .conf。{content} 手改(validate 通过才落盘,置 rawMode=true)
   * 或 {reset:true} 恢复面板生成(rawMode=false);validate/reload 失败 500 带 stderr 摘要,不落盘
   */
  updateSiteConfig: (id: number, payload: SiteConfigPayload) =>
    request<SiteConfigSaveResult>(`/sites/${id}/config`, { method: 'PUT', body: JSON.stringify(payload) }),
  /** v0.8:伪静态模板列表(6 项,内容冻结;custom 为前端固定选项) */
  rewriteTemplates: () => request<RewriteTemplateList>('/sites/rewrite-templates'),
}

/** 端口映射本地编辑行(输入态为字符串,提交时转数字) */
export interface PortRow {
  host: string
  container: string
  protocol: PortMapping['protocol']
}

export interface VolumeRow {
  host: string
  container: string
}

export interface EnvRow {
  name: string
  value: string
}

/** 将输入行转换为契约结构;端口非法时返回 null */
export function normalizePortRows(rows: PortRow[]): PortMapping[] | null {
  const result: PortMapping[] = []
  for (const row of rows) {
    if (!row.host.trim() && !row.container.trim()) continue
    const host = Number(row.host.trim())
    const container = Number(row.container.trim())
    if (!Number.isInteger(host) || !Number.isInteger(container) || host <= 0 || host > 65535 || container <= 0 || container > 65535) {
      return null
    }
    result.push({ host, container, protocol: row.protocol })
  }
  return result
}

export function normalizeVolumeRows(rows: VolumeRow[]): VolumeMapping[] {
  return rows
    .filter((r) => r.host.trim() && r.container.trim())
    .map((r) => ({ host: r.host.trim(), container: r.container.trim() }))
}

export function normalizeEnvRows(rows: EnvRow[]): EnvVar[] {
  return rows
    .filter((r) => r.name.trim())
    .map((r) => ({ name: r.name.trim(), value: r.value }))
}
