/**
 * 系统软件商店 API(/api/v1/sysstore)契约类型与封装。
 * 契约来源:任务卡(冻结)——字段不得增删改名。
 */
import { apiRequest } from './client'

/** 包管理器能力(GET /sysstore/capability) */
export interface SysStoreCapability {
  pm: 'dnf' | 'yum' | 'apt' | 'none'
  privileged: boolean
  warning: string
}

/** 目录声明的端口 */
export interface SysAppPort {
  port: number
  proto: string
  note: string
}

/** 已安装记录(SysAppView.installed 非空时) */
export interface SysAppInstalled {
  id: number
  status: 'installed' | 'installing' | 'error'
  version: string
  serviceActive: boolean
  serviceEnabled: boolean
  password: string
  message: string
}

/** 系统软件目录项(GET /sysstore/apps) */
export interface SysAppView {
  id: string
  name: string
  category: string
  description: string
  service: string
  ports: SysAppPort[]
  passwordLabel: string
  note: string
  installed: SysAppInstalled | null
}

/** 安装请求体(POST /sysstore/install);password 留空 = 后端随机生成 */
export interface SysInstallPayload {
  appId: string
  password?: string
}

/** 安装响应 */
export interface SysInstallResult {
  sysApp: SysAppView
  taskId: number
}

/** 卸载请求体(POST /sysstore/uninstall) */
export interface SysUninstallPayload {
  appId: string
  purge: boolean
}

/** 仅返回任务引用的写操作响应 */
export interface SysTaskRef {
  taskId: number
}

/** 服务操作(POST /sysstore/service) */
export type SysServiceAction = 'start' | 'stop' | 'restart'

/** 服务操作响应 */
export interface SysServiceResult {
  serviceActive: boolean
  serviceEnabled: boolean
}

export const sysstoreApi = {
  capability: () => apiRequest<SysStoreCapability>('/sysstore/capability'),
  list: () => apiRequest<SysAppView[]>('/sysstore/apps'),
  install: (payload: SysInstallPayload) =>
    apiRequest<SysInstallResult>('/sysstore/install', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  uninstall: (payload: SysUninstallPayload) =>
    apiRequest<SysTaskRef>('/sysstore/uninstall', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  service: (appId: string, action: SysServiceAction) =>
    apiRequest<SysServiceResult>('/sysstore/service', {
      method: 'POST',
      body: JSON.stringify({ appId, action }),
    }),
}

/** 系统软件商店查询键工厂(照 store.ts 模式:稳定 key + 层级可整体失效) */
export const sysstoreQk = {
  apps: ['sysstore', 'apps'] as const,
  capability: ['sysstore', 'capability'] as const,
}
