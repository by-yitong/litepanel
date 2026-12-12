/**
 * SQLite 管理 /api/v1/db/sqlite:类型 + api 封装 + 查询键。
 * 契约(冻结):全员按归属隔离(admin 见全部,普通用户只见自己名下文件)。
 * 响应体契约未注明的写操作统一按 unknown 处理,成功后仅失效查询缓存。
 */
import { apiBlob, apiRequest } from './client'
import type {
  DbCreateTablePayload,
  DbImportResult,
  DbRowDeletePayload,
  DbRowInsertPayload,
  DbRowUpdatePayload,
  DbRowsPage,
  DbRowsQueryParams,
  DbTableQueryPayload,
  DbTableQueryResult,
  DbTableStructure,
  DbTruncateResult,
  DbWriteResult,
} from './database'

// ---------- 类型 ----------

/** 数据库文件记录 */
export interface SqliteFileInfo {
  id: number
  name: string
  sizeBytes: number
  /** 表数量 */
  tables: number
  ownerId: number
  ownerName: string
  createdAt: string
  updatedAt: string
}

/** 表清单条目(columns 为列数) */
export interface SqliteTableInfo {
  name: string
  columns: number
}

// ---------- 查询键 ----------

export const sqliteQk = {
  files: ['db-sqlite', 'files'] as const,
  tables: (fileId: number) => ['db-sqlite', 'files', fileId, 'tables'] as const,
  // 表级管理(structure / rows 键以 tables 键为前缀,失效 tables 即级联)
  structure: (fileId: number, table: string) =>
    ['db-sqlite', 'files', fileId, 'tables', table, 'structure'] as const,
  rows: (fileId: number, table: string, page: number, sort: string | null, order: 'asc' | 'desc' | null) =>
    ['db-sqlite', 'files', fileId, 'tables', table, 'rows', page, sort, order] as const,
}

// ---------- api ----------

export const sqliteApi = {
  listFiles: () => apiRequest<SqliteFileInfo[]>('/db/sqlite/files'),
  createFile: (payload: { name: string }) =>
    apiRequest<unknown>('/db/sqlite/files', { method: 'POST', body: JSON.stringify(payload) }),
  /** 删除文件库(默认移入回收站;permanent=true 彻底删除) */
  deleteFile: (id: number, permanent = false) =>
    apiRequest<unknown>(`/db/sqlite/files/${id}${permanent ? '?permanent=1' : ''}`, { method: 'DELETE' }),

  // 表清单
  listTables: (fileId: number) => apiRequest<SqliteTableInfo[]>(`/db/sqlite/files/${fileId}/tables`),

  // VACUUM 整理
  vacuum: (fileId: number) =>
    apiRequest<unknown>(`/db/sqlite/files/${fileId}/vacuum`, { method: 'POST' }),

  // 表级管理(v0.8;契约冻结,路径 /db/sqlite/files/:id/...;
  // tables 列表复用上方既有 listTables 端点,由调用方映射为 DbTableInfo)
  getTableStructure: (fileId: number, table: string) =>
    apiRequest<DbTableStructure>(`/db/sqlite/files/${fileId}/tables/${encodeURIComponent(table)}`),
  getTableRows: (fileId: number, table: string, params: DbRowsQueryParams) => {
    const search = new URLSearchParams()
    search.set('page', String(params.page))
    search.set('pageSize', String(params.pageSize))
    if (params.sort) {
      search.set('sort', params.sort)
      search.set('order', params.order ?? 'asc')
    }
    return apiRequest<DbRowsPage>(
      `/db/sqlite/files/${fileId}/tables/${encodeURIComponent(table)}/rows?${search.toString()}`,
    )
  },
  insertRow: (fileId: number, payload: DbRowInsertPayload) =>
    apiRequest<DbWriteResult>(`/db/sqlite/files/${fileId}/rows`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  // 条件查询(v0.9.x;契约冻结,登录即可)。不设 qk:结果由查询弹窗生命周期持有
  // (useState + 直调),不入全局缓存,避免翻页/重开弹窗读到过期快照。
  queryTable: (fileId: number, table: string, payload: DbTableQueryPayload) =>
    apiRequest<DbTableQueryResult>(`/db/sqlite/files/${fileId}/tables/${encodeURIComponent(table)}/query`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateRow: (fileId: number, payload: DbRowUpdatePayload) =>
    apiRequest<DbWriteResult>(`/db/sqlite/files/${fileId}/rows`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteRow: (fileId: number, payload: DbRowDeletePayload) =>
    apiRequest<DbWriteResult>(`/db/sqlite/files/${fileId}/rows`, {
      method: 'DELETE',
      body: JSON.stringify(payload),
    }),
  exportDatabase: (fileId: number, table?: string) =>
    apiBlob(`/db/sqlite/files/${fileId}/export${table ? `?table=${encodeURIComponent(table)}` : ''}`),
  importDatabase: (fileId: number, file: File) => {
    const form = new FormData()
    form.append('file', file)
    return apiRequest<DbImportResult>(`/db/sqlite/files/${fileId}/import`, { method: 'POST', body: form })
  },

  // 建表 / 删表 / 清空(v0.8.1;契约冻结,无 dbName 维度;v0.8.3 写响应带 sql)
  createTable: (fileId: number, payload: DbCreateTablePayload) =>
    apiRequest<DbWriteResult>(`/db/sqlite/files/${fileId}/tables`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  dropTable: (fileId: number, table: string) =>
    apiRequest<DbWriteResult>(`/db/sqlite/files/${fileId}/tables/${encodeURIComponent(table)}`, {
      method: 'DELETE',
    }),
  truncateTable: (fileId: number, table: string) =>
    apiRequest<DbTruncateResult>(`/db/sqlite/files/${fileId}/tables/${encodeURIComponent(table)}/truncate`, {
      method: 'POST',
    }),
}

// ---------- 表级管理载荷类型(与 MySQL 共用契约,自 database.ts re-export) ----------

export type {
  DbColumn,
  DbColumnSpec,
  DbCreateTablePayload,
  DbImportResult,
  DbIndex,
  DbOkResult,
  DbQueryCondition,
  DbQueryOperator,
  DbRowDeletePayload,
  DbRowInsertPayload,
  DbRowUpdatePayload,
  DbRowsPage,
  DbRowsQueryParams,
  DbTableInfo,
  DbTableQueryPayload,
  DbTableQueryResult,
  DbTableStructure,
  DbTruncateResult,
  DbWriteResult,
} from './database'
