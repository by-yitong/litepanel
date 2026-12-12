/**
 * 软件商店 API(/api/v1/store)契约类型与封装。
 * 契约来源:docs/api/store.md(冻结)——字段不得增删改名。
 */
import { apiRequest } from './client'
import type { App, PortMapping, TaskRef, VolumeMapping } from './types'

/** 应用来源:builtin=内置 / manual=手动创建 / import=导入 */
export type StoreAppSource = 'builtin' | 'manual' | 'import'

/** 已安装实例(GET /store/apps 列表项 installed 元素) */
export interface StoreInstalledInstance {
  appId: number
  name: string
  version: string
}

/** 目录列表项(GET /store/apps) */
export interface StoreAppSummary {
  id: string
  name: string
  category: string
  description: string
  /** logo 地址(URL 或 /api/v1/store/assets/xxx.png),可空;空则前端回退分类图标 */
  logo: string
  /** 应用说明纯文本(可空,前端按 pre-wrap 渲染) */
  readme: string
  source: StoreAppSource
  versions: string[]
  installed: StoreInstalledInstance[]
  /** 元数据(契约:均为 string,可空串;空则对应 UI 不渲染) */
  website: string
  github: string
  document: string
  /** 最低运行配置,如 "1 核 / 512MB 内存" */
  minConfig: string
}

/** 环境变量模板定义 */
export interface StoreEnvDef {
  name: string
  label: string
  required: boolean
  generate: boolean
  default?: string
}

/** 版本安装模板(GET /store/apps/:id 的 versions 值) */
export interface StoreVersionTemplate {
  image: string
  ports: PortMapping[]
  env: StoreEnvDef[]
  volumes: VolumeMapping[]
  command?: string
}

/** 应用详情(GET /store/apps/:id):versions 为「版本号 → 模板」对象 */
export interface StoreAppDetail {
  id: string
  name: string
  category: string
  description: string
  logo: string
  readme: string
  source: StoreAppSource
  versions: Record<string, StoreVersionTemplate>
  /** 元数据(契约:均为 string,可空串;空则对应 UI 不渲染) */
  website: string
  github: string
  document: string
  /** 最低运行配置,如 "1 核 / 512MB 内存" */
  minConfig: string
}

/** 安装请求体(POST /store/install) */
export interface StoreInstallPayload {
  appId: string
  version: string
  name: string
  env: Record<string, string>
  /** 非空则整体替换模板端口 */
  ports?: PortMapping[]
}

/** 安装响应:{app, taskId?} */
export interface StoreInstallResult {
  app: App
  taskId?: number
}

export const storeApi = {
  list: () => apiRequest<StoreAppSummary[]>('/store/apps'),
  detail: (id: string) => apiRequest<StoreAppDetail>(`/store/apps/${encodeURIComponent(id)}`),
  install: (payload: StoreInstallPayload) =>
    apiRequest<StoreInstallResult>('/store/install', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
}

/** 软件商店查询键工厂 */
export const storeQk = {
  apps: ['store', 'apps'] as const,
  detail: (id: string) => ['store', 'apps', id] as const,
}

/**
 * 管理员商店应用 API(/api/v1/admin/store/apps,契约冻结)。
 * versions 为数组(区别于用户侧详情的 Record);POST body 同条目结构含 appKey,
 * PUT body 不含 appKey;响应体契约未约定字段,统一以 unknown 承接,调用方不消费。
 */

/** 管理端版本条目(admin apps 的 versions 数组元素) */
export interface AdminStoreVersion {
  version: string
  image: string
  ports: PortMapping[]
  env: StoreEnvDef[]
  volumes: VolumeMapping[]
  command?: string
}

/** 管理端应用条目(GET /admin/store/apps 元素、POST body) */
export interface AdminStoreApp {
  /** 小写字母/数字/连字符 */
  appKey: string
  name: string
  category: string
  description: string
  logo: string
  readme: string
  source: StoreAppSource
  versions: AdminStoreVersion[]
  /** 元数据(POST/PUT body 同样接受;均为 string,可空串;空则对应 UI 不渲染) */
  website: string
  github: string
  document: string
  /** 最低运行配置,如 "1 核 / 512MB 内存" */
  minConfig: string
}

/** PUT body(不含 appKey,其余同 AdminStoreApp) */
export type AdminStoreAppPayload = Omit<AdminStoreApp, 'appKey'>

export const storeAdminApi = {
  list: () => apiRequest<AdminStoreApp[]>('/admin/store/apps'),
  /** 201 成功;appKey 重复 → 409(message 展示) */
  create: (payload: AdminStoreApp) =>
    apiRequest<unknown>('/admin/store/apps', { method: 'POST', body: JSON.stringify(payload) }),
  update: (appKey: string, payload: AdminStoreAppPayload) =>
    apiRequest<unknown>(`/admin/store/apps/${encodeURIComponent(appKey)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  /** 200 成功;仍有已安装实例 → 409(message 需展示) */
  remove: (appKey: string) =>
    apiRequest<unknown>(`/admin/store/apps/${encodeURIComponent(appKey)}`, { method: 'DELETE' }),
}

/** 管理端商店应用查询键(独立于用户侧 store 缓存) */
export const storeAdminQk = {
  apps: ['store-admin', 'apps'] as const,
  sources: ['store-admin', 'sources'] as const,
}

/**
 * 管理员应用源 API(/api/v1/admin/store/sources,契约冻结)。
 * 源 = 1Panel 格式的 git 应用商店仓库;sync 为异步任务(202 {taskId}),
 * 任务日志在任务中心查看;删除源仅移除源记录,已导入应用保留。
 */

/** 应用源同步状态 */
export type StoreSourceStatus = 'syncing' | 'ok' | 'error'

/** 应用源对象(GET /admin/store/sources 元素) */
export interface StoreSource {
  id: number
  name: string
  gitUrl: string
  branch: string
  status: StoreSourceStatus
  /** 最近一次同步说明:失败原因 / 跳过信息,可能多行 */
  message: string
  imported: number
  skipped: number
  /** 最近同步时间(ISO),从未同步过为 null */
  lastSyncAt: string | null
}

/** POST body(branch 可空) */
export interface StoreSourcePayload {
  name: string
  gitUrl: string
  branch?: string
}

export const storeSourceApi = {
  list: () => apiRequest<StoreSource[]>('/admin/store/sources'),
  /** 201 成功;重复等 → 409(message 展示) */
  create: (payload: StoreSourcePayload) =>
    apiRequest<unknown>('/admin/store/sources', { method: 'POST', body: JSON.stringify(payload) }),
  /** 200 成功;已导入应用保留在商店目录 */
  remove: (id: number) =>
    apiRequest<unknown>(`/admin/store/sources/${id}`, { method: 'DELETE' }),
  /** 202 返回异步任务 id;该源正在 syncing → 409(message 展示) */
  sync: (id: number) => apiRequest<TaskRef>(`/admin/store/sources/${id}/sync`, { method: 'POST' }),
}
