/**
 * PostgreSQL 管理 /api/v1/db/pg:类型 + api 封装 + 查询键。
 * 契约(冻结):GET /db/pg/servers 全员;服务器管理 / roles / grants 为 admin-only,
 * databases 按归属隔离(普通用户自动加 <username>_ 前缀)。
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
  DbTableInfo,
  DbTableQueryPayload,
  DbTableQueryResult,
  DbTableStructure,
  DbTruncateResult,
  DbWriteResult,
} from './database'

// ---------- 类型 ----------

/** local = 本机安装的服务(手动接入;host 后端强制 127.0.0.1,端口缺省 5432) */
export type PgServerKind = 'docker' | 'remote' | 'local'

/** 服务器记录(密码不回传) */
export interface PgServer {
  id: number
  name: string
  kind: PgServerKind
  host: string
  port: number
  containerName: string
  username: string
  remark: string
  createdAt: string
  updatedAt: string
}

/** 新增/更新服务器请求(PUT 时 password 空 = 保留旧密码,其余字段全量覆盖) */
export interface PgServerPayload {
  name: string
  kind: PgServerKind
  host: string
  port: number
  containerName: string
  username: string
  password: string
  remark: string
}

export interface PgDatabaseInfo {
  name: string
  sizeMB: number
  encoding: string
  /** 每库专属账号(建库时自动创建);历史库为空串 */
  username: string
  /** 专属账号密码(明文回传,掩码展示由前端负责);历史库为空串 */
  password: string
}

/** 连接测试结果(ok + 可读 message;连接成功时 version 形如 "16.2") */
export interface PgTestResult {
  ok: boolean
  message: string
  version: string
}

/** 建库结果:实际库名(普通用户自动加前缀)+ 专属账号凭据 */
export interface PgCreateDatabaseResult {
  name: string
  username: string
  password: string
}

/** /db/pg/servers/:id/conn-info 响应(admin):local 记录的本机 / Docker / 外部连接地址与账号 */
export interface PgConnInfo {
  kind: PgServerKind
  host: string
  port: number
  username: string
  password: string
  /** Docker 网桥地址(容器内访问本机用);未探测到为 null */
  dockerHost: string | null
  /** 外部可达地址(跨机访问);未探测到为 null */
  externalHost: string | null
}

// ---------- 查询键 ----------

export const pgQk = {
  servers: ['db-pg', 'servers'] as const,
  test: (serverId: number) => ['db-pg', 'servers', serverId, 'test'] as const,
  databases: (serverId: number) => ['db-pg', 'servers', serverId, 'databases'] as const,
  // 表级管理(structure / rows 键以 tables 键为前缀,失效 tables 即级联)
  tables: (serverId: number, dbName: string) =>
    ['db-pg', 'servers', serverId, 'databases', dbName, 'tables'] as const,
  structure: (serverId: number, dbName: string, table: string) =>
    ['db-pg', 'servers', serverId, 'databases', dbName, 'tables', table, 'structure'] as const,
  rows: (
    serverId: number,
    dbName: string,
    table: string,
    page: number,
    sort: string | null,
    order: 'asc' | 'desc' | null,
  ) =>
    ['db-pg', 'servers', serverId, 'databases', dbName, 'tables', table, 'rows', page, sort, order] as const,
}

// ---------- api ----------

export const pgApi = {
  // 服务器
  listServers: () => apiRequest<PgServer[]>('/db/pg/servers'),
  createServer: (payload: PgServerPayload) =>
    apiRequest<unknown>('/db/pg/servers', { method: 'POST', body: JSON.stringify(payload) }),
  updateServer: (id: number, payload: PgServerPayload) =>
    apiRequest<unknown>(`/db/pg/servers/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteServer: (id: number) => apiRequest<unknown>(`/db/pg/servers/${id}`, { method: 'DELETE' }),
  testServer: (id: number) => apiRequest<PgTestResult>(`/db/pg/servers/${id}/test`, { method: 'POST' }),
  connInfo: (id: number) => apiRequest<PgConnInfo>(`/db/pg/servers/${id}/conn-info`),
  /** 修改 local 服务密码(admin);新密码规则:可打印 ASCII,不含引号与反斜杠 */
  changePassword: (id: number, password: string) =>
    apiRequest<unknown>(`/db/pg/servers/${id}/password`, {
      method: 'PUT',
      body: JSON.stringify({ password }),
    }),

  // 库(每库配套专属账号;普通用户建库自动加 <username>_ 前缀,密码留空由后端自动生成)
  listDatabases: (serverId: number) => apiRequest<PgDatabaseInfo[]>(`/db/pg/servers/${serverId}/databases`),
  createDatabase: (serverId: number, payload: { name: string; password?: string }) =>
    apiRequest<PgCreateDatabaseResult>(`/db/pg/servers/${serverId}/databases`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  /** 修改库专属账号密码(历史库无账号,失败文案由后端返回) */
  changeDatabasePassword: (serverId: number, name: string, password: string) =>
    apiRequest<unknown>(`/db/pg/servers/${serverId}/databases/${encodeURIComponent(name)}/password`, {
      method: 'PUT',
      body: JSON.stringify({ password }),
    }),
  /** 删除库(默认移入回收站;permanent=true 彻底删除。连带删除其专属账号;失败文案由后端返回) */
  dropDatabase: (serverId: number, name: string, permanent = false) =>
    apiRequest<unknown>(
      `/db/pg/servers/${serverId}/databases/${encodeURIComponent(name)}${permanent ? '?permanent=1' : ''}`,
      { method: 'DELETE' },
    ),

  // 表级管理(v0.8;契约冻结,路径 /db/pg/servers/:id/databases/:name/...)
  listTables: (serverId: number, dbName: string) =>
    apiRequest<DbTableInfo[]>(`/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables`),
  getTableStructure: (serverId: number, dbName: string, table: string) =>
    apiRequest<DbTableStructure>(
      `/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}`,
    ),
  getTableRows: (serverId: number, dbName: string, table: string, params: DbRowsQueryParams) => {
    const search = new URLSearchParams()
    search.set('page', String(params.page))
    search.set('pageSize', String(params.pageSize))
    if (params.sort) {
      search.set('sort', params.sort)
      search.set('order', params.order ?? 'asc')
    }
    return apiRequest<DbRowsPage>(
      `/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}/rows?${search.toString()}`,
    )
  },
  // 条件查询(v0.9.x;契约冻结)。不设 qk:结果由查询弹窗生命周期持有
  // (useState + 直调),不入全局缓存,避免翻页/重开弹窗读到过期快照。
  queryTable: (serverId: number, dbName: string, table: string, payload: DbTableQueryPayload) =>
    apiRequest<DbTableQueryResult>(
      `/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}/query`,
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  insertRow: (serverId: number, dbName: string, payload: DbRowInsertPayload) =>
    apiRequest<DbWriteResult>(`/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/rows`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateRow: (serverId: number, dbName: string, payload: DbRowUpdatePayload) =>
    apiRequest<DbWriteResult>(`/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/rows`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteRow: (serverId: number, dbName: string, payload: DbRowDeletePayload) =>
    apiRequest<DbWriteResult>(`/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/rows`, {
      method: 'DELETE',
      body: JSON.stringify(payload),
    }),
  exportDatabase: (serverId: number, dbName: string, table?: string) =>
    apiBlob(
      `/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/export${table ? `?table=${encodeURIComponent(table)}` : ''}`,
    ),
  importDatabase: (serverId: number, dbName: string, file: File) => {
    const form = new FormData()
    form.append('file', file)
    return apiRequest<DbImportResult>(
      `/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/import`,
      { method: 'POST', body: form },
    )
  },

  // 建表 / 删表 / 清空(v0.8.1;契约冻结;v0.8.3 写响应带 sql)
  createTable: (serverId: number, dbName: string, payload: DbCreateTablePayload) =>
    apiRequest<DbWriteResult>(`/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  dropTable: (serverId: number, dbName: string, table: string) =>
    apiRequest<DbWriteResult>(
      `/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}`,
      { method: 'DELETE' },
    ),
  truncateTable: (serverId: number, dbName: string, table: string) =>
    apiRequest<DbTruncateResult>(
      `/db/pg/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}/truncate`,
      { method: 'POST' },
    ),
}

// ---------- 本机探测(与 MySQL 共用 /db/detect-local 端点) ----------

export { detectLocal } from './database'
export type { LocalDetectResult } from './database'

// ---------- 表级管理载荷类型(与 MySQL 共用契约,自 database.ts re-export) ----------

export type {
  DbColumn,
  DbColumnSpec,
  DbCreateTablePayload,
  DbImportResult,
  DbIndex,
  DbOkResult,
  DbRowDeletePayload,
  DbRowInsertPayload,
  DbRowUpdatePayload,
  DbRowsPage,
  DbRowsQueryParams,
  DbTableInfo,
  DbTableStructure,
  DbTruncateResult,
  DbWriteResult,
} from './database'
