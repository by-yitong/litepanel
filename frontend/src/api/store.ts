/**
 * 软件商店 API(/api/v1/store)契约类型与封装。
 * 契约来源:docs/api/store.md(冻结)——字段不得增删改名。
 */
import { apiRequest } from './client'
import type { App, PortMapping, VolumeMapping } from './types'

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
  versions: string[]
  installed: StoreInstalledInstance[]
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
  versions: Record<string, StoreVersionTemplate>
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
