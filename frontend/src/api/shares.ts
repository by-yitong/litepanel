/**
 * 资源共享 API 封装(v0.7,契约冻结):
 * - GET    /shares?resourceType=&resourceKey=  资源授权列表(属主/管理员视角)
 * - POST   /shares                            新增/更新授权(同资源同目标重复提交 = 更新权限)
 * - DELETE /shares/:id                        移除授权
 * - GET    /shares/mine                       我被共享的资源列表
 * - GET    /users/options                     可共享用户选项(启用用户)
 */
import { apiRequest } from './client'

export type ShareResourceType = 'site' | 'container'
export type ShareTargetType = 'user' | 'all'

/** 权限模型:'view' 恒有;'manage' = 修改(编辑/启停/目录可写);'delete' = 卸载 */
export type SharePerm = 'view' | 'manage' | 'delete'

/** 资源属主/管理员视角的授权条目 */
export interface ShareGrant {
  id: number
  resourceType: ShareResourceType
  resourceKey: string
  targetType: ShareTargetType
  targetUsername: string
  perms: string[]
  createdAt: string
}

/** 被共享者视角(GET /shares/mine) */
export interface MyShare {
  id: number
  resourceType: ShareResourceType
  /** site 为站点 ID 十进制串;container 为容器短 ID */
  resourceKey: string
  resourceName: string
  ownerUsername: string
  perms: string[]
  /** 文件管理器挂载前缀(仅 static/php 站点有) */
  mountPrefix?: string
  writable?: boolean
}

/** GET /users/options 返回条目(启用用户) */
export interface UserOption {
  username: string
  role: 'admin' | 'user'
}

export interface ShareUpsertPayload {
  resourceType: ShareResourceType
  resourceKey: string
  targetType: ShareTargetType
  targetUsername?: string
  perms: string[]
}

/** 查询键工厂:grants 按资源维度;mine / userOptions 全局键(多页面共用,react-query 自动去重) */
export const sharesQk = {
  grants: (resourceType: ShareResourceType, resourceKey: string) =>
    ['shares', 'grants', resourceType, resourceKey] as const,
  mine: ['shares', 'mine'] as const,
  userOptions: ['users', 'options'] as const,
}

export const sharesApi = {
  list: (resourceType: ShareResourceType, resourceKey: string) =>
    apiRequest<ShareGrant[]>(
      `/shares?resourceType=${resourceType}&resourceKey=${encodeURIComponent(resourceKey)}`,
    ),
  upsert: (payload: ShareUpsertPayload) =>
    apiRequest<{ id: number }>('/shares', { method: 'POST', body: JSON.stringify(payload) }),
  remove: (id: number) => apiRequest<{ ok: boolean }>(`/shares/${id}`, { method: 'DELETE' }),
  mine: () => apiRequest<MyShare[]>('/shares/mine'),
  userOptions: () => apiRequest<{ users: UserOption[] }>('/users/options'),
}

/** 权限判断:'view' 恒有,其余需显式包含 */
export function hasPerm(perms: string[] | undefined | null, perm: SharePerm): boolean {
  if (perm === 'view') return true
  return perms != null && perms.includes(perm)
}

/** path 是否位于挂载前缀内(整段匹配:相等或以 prefix + '/' 开头) */
export function isWithinMount(path: string, mountPrefix: string): boolean {
  const prefix = mountPrefix.replace(/\/+$/, '')
  if (!prefix) return false
  return path === prefix || path.startsWith(`${prefix}/`)
}
