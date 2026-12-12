/**
 * 回收站 API 封装(契约:任务卡 B,冻结):文件 / 数据库两类条目的
 * 列表、恢复、彻底删除、清空 + 保留天数配置(PUT 为 admin-only)。
 * 走 client 的 apiRequest(自动带 token、解 envelope)。
 */
import { apiRequest } from './client'

// ---------- 类型 ----------

/** 回收站文件条目(普通用户=自己,admin=全部) */
export interface TrashFileItem {
  id: number
  name: string
  /** 删除前的原路径(展示用) */
  origPathView: string
  isDir: boolean
  /** 字节数(目录为递归字节总数) */
  size: number
  ownerId: number
  ownerUsername: string
  /** RFC3339 */
  deletedAt: string
  /** 到期自动彻底删除时间(RFC3339) */
  expiresAt: string
}

export type TrashDbType = 'mysql' | 'postgres' | 'sqlite'

/** 回收站数据库条目(普通用户=自己,admin=全部) */
export interface TrashDatabaseItem {
  id: number
  serverId: number
  serverName: string
  dbType: TrashDbType
  name: string
  /** 字节数 */
  size: number
  ownerId: number
  ownerUsername: string
  /** RFC3339 */
  deletedAt: string
  /** 到期自动彻底删除时间(RFC3339) */
  expiresAt: string
}

export interface TrashFileListResult {
  items: TrashFileItem[]
}

export interface TrashDatabaseListResult {
  items: TrashDatabaseItem[]
}

/** 文件恢复响应:恢复后的完整路径(400 原路径被占用 / 404 文件丢失,message 由后端返回) */
export interface TrashFileRestoreResult {
  ok: boolean
  path: string
}

/** 数据库恢复响应:恢复后的库名(400 服务器已删 / 名称占用等,message 由后端返回) */
export interface TrashDatabaseRestoreResult {
  ok: boolean
  name: string
}

/** 回收站配置 */
export interface TrashConfig {
  retainDays: number
}

// ---------- 查询键 ----------

export const trashQk = {
  /** 前缀键:任一写操作后失效全部回收站查询 */
  all: ['trash'] as const,
  files: ['trash', 'files'] as const,
  databases: ['trash', 'databases'] as const,
  config: ['trash', 'config'] as const,
}

// ---------- api ----------

export const trashApi = {
  // 文件
  listFiles: () => apiRequest<TrashFileListResult>('/trash/files'),
  restoreFile: (id: number) =>
    apiRequest<TrashFileRestoreResult>(`/trash/files/${id}/restore`, { method: 'POST' }),
  /** 彻底删除单条(不经过回收站,不可恢复) */
  deleteFile: (id: number) => apiRequest<unknown>(`/trash/files/${id}`, { method: 'DELETE' }),
  /** 清空文件回收站 */
  clearFiles: () => apiRequest<unknown>('/trash/files', { method: 'DELETE' }),

  // 数据库
  listDatabases: () => apiRequest<TrashDatabaseListResult>('/trash/databases'),
  restoreDatabase: (id: number) =>
    apiRequest<TrashDatabaseRestoreResult>(`/trash/databases/${id}/restore`, { method: 'POST' }),
  deleteDatabase: (id: number) => apiRequest<unknown>(`/trash/databases/${id}`, { method: 'DELETE' }),
  clearDatabases: () => apiRequest<unknown>('/trash/databases', { method: 'DELETE' }),

  // 配置(PUT admin-only;非 admin 前端隐藏修改入口)
  config: () => apiRequest<TrashConfig>('/trash/config'),
  updateConfig: (retainDays: number) =>
    apiRequest<unknown>('/trash/config', { method: 'PUT', body: JSON.stringify({ retainDays }) }),
}
