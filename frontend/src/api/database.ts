/**
 * MySQL 管理 /api/v1/db:类型 + api 封装 + 查询键。
 * 契约:docs/api/database.md(冻结);走 client.ts 的 apiRequest(自动带 token、解 envelope)。
 */
import { apiBlob, apiRequest } from './client'

// ---------- 类型 ----------

/** local = 本机安装的服务(软件商店自动生成,或手动接入;host 后端强制 127.0.0.1) */
export type DbServerKind = 'docker' | 'remote' | 'local'

/** 服务器记录(密码不回传) */
export interface DbServer {
  id: number
  name: string
  kind: DbServerKind
  host: string
  port: number
  containerName: string
  username: string
  remark: string
  createdAt: string
  updatedAt: string
}

/** 新增/更新服务器请求(PUT 时 password 空 = 保留旧密码,其余字段全量覆盖) */
export interface DbServerPayload {
  name: string
  kind: DbServerKind
  host: string
  port: number
  containerName: string
  username: string
  password: string
  remark: string
}

export interface DbDatabaseInfo {
  name: string
  charset: string
  sizeMB: number
  /** 每库专属账号(建库时自动创建);历史库为空串 */
  username: string
  /** 专属账号密码(明文回传,掩码展示由前端负责);历史库为空串 */
  password: string
}

/** 建库响应:实际库名 + 专属账号凭据(密码在创建成功提示中强调一次) */
export interface DbCreateDatabaseResult {
  name: string
  username: string
  password: string
}

export interface DbTestResult {
  ok: boolean
  version: string
}

export interface DbOkResult {
  ok: boolean
}

/** 写操作响应(v0.8.3 契约):sql 与后端实际执行语句逐字一致 */
export interface DbWriteResult {
  ok: boolean
  sql: string
}

/** /db/detect-local 响应:本机 127.0.0.1 端口探测(3306 / 5432 / 6379) */
export interface LocalDetectResult {
  mysql: boolean
  postgres: boolean
  redis: boolean
}

/** /db/servers/:id/conn-info 响应(admin):local 记录的本机 / Docker / 外部连接地址与账号 */
export interface DbConnInfo {
  kind: DbServerKind
  host: string
  port: number
  username: string
  password: string
  /** Docker 网桥地址(容器内访问本机用);未探测到为 null */
  dockerHost: string | null
  /** 外部可达地址(跨机访问);未探测到为 null */
  externalHost: string | null
}

// ---------- 表级管理(v0.8;MySQL / PG / SQLite 共用,pg / sqlite api 层 re-export) ----------

/** 表概要(rows / sizeKB 为后端统计值,未知为 null;SQLite 列表映射时固定 null) */
export interface DbTableInfo {
  name: string
  rows: number | null
  sizeKB: number | null
  comment: string
}

export interface DbColumn {
  name: string
  type: string
  nullable: boolean
  key: string
  default: string | null
  extra: string
  comment: string
}

export interface DbIndex {
  name: string
  unique: boolean
  columns: string[]
  definition: string
}

export interface DbTableStructure {
  columns: DbColumn[]
  indexes: DbIndex[]
  primaryKey: string[]
}

/** 数据页(元素 string | number | boolean | null) */
export interface DbRowsPage {
  total: number
  page: number
  pageSize: number
  columns: string[]
  rows: unknown[][]
}

export interface DbRowInsertPayload {
  table: string
  values: Record<string, unknown>
}

export interface DbRowUpdatePayload {
  table: string
  pk: Record<string, unknown>
  values: Record<string, unknown>
}

export interface DbRowDeletePayload {
  table: string
  pk: Record<string, unknown>
}

export interface DbRowsQueryParams {
  page: number
  pageSize: number
  sort?: string
  order?: 'asc' | 'desc'
}

/** 导入 .sql 响应 */
export interface DbImportResult {
  ok: boolean
  message: string
}

// ---------- 建表(v0.8.1;三引擎同形,pg / sqlite api 层 re-export) ----------

/** 建表字段规格(type 为大写类型名;length 为 '' | '20' | '10,2';default 为 SQL 文本,null = 无) */
export interface DbColumnSpec {
  name: string
  type: string
  length: string
  nullable: boolean
  primaryKey: boolean
  autoIncrement: boolean
  default: string | null
  comment: string
}

/** 建表载荷(sqlite 后端忽略 comment,前端隐藏对应输入) */
export interface DbCreateTablePayload {
  name: string
  comment: string
  columns: DbColumnSpec[]
}

/** 清空表响应(v0.8.3:sql 与后端实际执行语句逐字一致) */
export interface DbTruncateResult {
  ok: boolean
  sql: string
  message: string
}

// ---------- 条件查询(v0.9.x;契约冻结,SQLite 已接入,MySQL / PG 后续) ----------

/** 查询操作符(like 为自写通配符;in 为逗号分隔;null / notNull 为空值判断,不携值) */
export type DbQueryOperator = 'eq' | 'ne' | 'gt' | 'ge' | 'lt' | 'le' | 'like' | 'contains' | 'startsWith' | 'endsWith' | 'in' | 'null' | 'notNull'

/** 单条查询条件(null / notNull 之外 value 为空串会被后端跳过,前端提交前先行过滤) */
export interface DbQueryCondition {
  column: string
  operator: DbQueryOperator
  value: string
}

/** 条件查询载荷 */
export interface DbTableQueryPayload {
  conditions: DbQueryCondition[]
  page: number
  pageSize: number
}

/** 条件查询响应(sql 与后端实际执行语句逐字一致;rows 与 columns 按下标配对) */
export interface DbTableQueryResult {
  sql: string
  columns: string[]
  total: number
  page: number
  pageSize: number
  rows: unknown[][]
}

// ---------- 查询键 ----------

export const dbQk = {
  servers: ['db', 'servers'] as const,
  /** 本机端口探测(MySQL / PG / Redis 三个 tab 共用同一 key,只探测一次) */
  detectLocal: ['db', 'detect-local'] as const,
  databases: (serverId: number) => ['db', 'servers', serverId, 'databases'] as const,
  /** 连接测试(admin-only;header 状态 chip 与服务详情弹窗共用同一 key) */
  test: (serverId: number) => ['db', 'servers', serverId, 'test'] as const,
  // 表级管理(structure / rows 键以 tables 键为前缀,失效 tables 即级联)
  tables: (serverId: number, dbName: string) =>
    ['db', 'servers', serverId, 'databases', dbName, 'tables'] as const,
  structure: (serverId: number, dbName: string, table: string) =>
    ['db', 'servers', serverId, 'databases', dbName, 'tables', table, 'structure'] as const,
  rows: (
    serverId: number,
    dbName: string,
    table: string,
    page: number,
    sort: string | null,
    order: 'asc' | 'desc' | null,
  ) =>
    ['db', 'servers', serverId, 'databases', dbName, 'tables', table, 'rows', page, sort, order] as const,
}

// ---------- api ----------

/** 本机数据库端口探测(MySQL / PostgreSQL / Redis 共用端点,pg / redis api 层复用导出) */
export function detectLocal() {
  return apiRequest<LocalDetectResult>('/db/detect-local')
}

export const dbApi = {
  // 本机探测
  detectLocal,

  // 服务器
  listServers: () => apiRequest<DbServer[]>('/db/servers'),
  createServer: (payload: DbServerPayload) =>
    apiRequest<{ server: DbServer }>('/db/servers', { method: 'POST', body: JSON.stringify(payload) }),
  updateServer: (id: number, payload: DbServerPayload) =>
    apiRequest<DbServer>(`/db/servers/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteServer: (id: number) => apiRequest<DbOkResult>(`/db/servers/${id}`, { method: 'DELETE' }),
  testServer: (id: number) => apiRequest<DbTestResult>(`/db/servers/${id}/test`, { method: 'POST' }),
  connInfo: (id: number) => apiRequest<DbConnInfo>(`/db/servers/${id}/conn-info`),
  /** 修改 local 服务密码(admin);新密码规则:可打印 ASCII,不含引号与反斜杠 */
  changePassword: (id: number, password: string) =>
    apiRequest<DbOkResult>(`/db/servers/${id}/password`, {
      method: 'PUT',
      body: JSON.stringify({ password }),
    }),

  // 库(每库配套专属账号;密码留空由后端自动生成)
  listDatabases: (serverId: number) => apiRequest<DbDatabaseInfo[]>(`/db/servers/${serverId}/databases`),
  createDatabase: (serverId: number, payload: { name: string; charset?: string; password?: string }) =>
    apiRequest<DbCreateDatabaseResult>(`/db/servers/${serverId}/databases`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  /** 修改库专属账号密码(历史库无账号,失败文案由后端返回) */
  changeDatabasePassword: (serverId: number, name: string, password: string) =>
    apiRequest<DbOkResult>(`/db/servers/${serverId}/databases/${encodeURIComponent(name)}/password`, {
      method: 'PUT',
      body: JSON.stringify({ password }),
    }),
  /** 删除库(默认移入回收站;permanent=true 彻底删除。连带删除其专属账号;失败文案由后端返回) */
  dropDatabase: (serverId: number, name: string, permanent = false) =>
    apiRequest<DbOkResult>(
      `/db/servers/${serverId}/databases/${encodeURIComponent(name)}${permanent ? '?permanent=1' : ''}`,
      { method: 'DELETE' },
    ),

  // 表级管理(v0.8;契约冻结,路径 /db/servers/:id/databases/:name/...)
  listTables: (serverId: number, dbName: string) =>
    apiRequest<DbTableInfo[]>(`/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables`),
  getTableStructure: (serverId: number, dbName: string, table: string) =>
    apiRequest<DbTableStructure>(
      `/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}`,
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
      `/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}/rows?${search.toString()}`,
    )
  },
  // 条件查询(v0.9.x;契约冻结)。不设 qk:结果由查询弹窗生命周期持有
  // (useState + 直调),不入全局缓存,避免翻页/重开弹窗读到过期快照。
  queryTable: (serverId: number, dbName: string, table: string, payload: DbTableQueryPayload) =>
    apiRequest<DbTableQueryResult>(
      `/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}/query`,
      { method: 'POST', body: JSON.stringify(payload) },
    ),
  insertRow: (serverId: number, dbName: string, payload: DbRowInsertPayload) =>
    apiRequest<DbWriteResult>(`/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/rows`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateRow: (serverId: number, dbName: string, payload: DbRowUpdatePayload) =>
    apiRequest<DbWriteResult>(`/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/rows`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteRow: (serverId: number, dbName: string, payload: DbRowDeletePayload) =>
    apiRequest<DbWriteResult>(`/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/rows`, {
      method: 'DELETE',
      body: JSON.stringify(payload),
    }),
  exportDatabase: (serverId: number, dbName: string, table?: string) =>
    apiBlob(
      `/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/export${table ? `?table=${encodeURIComponent(table)}` : ''}`,
    ),
  importDatabase: (serverId: number, dbName: string, file: File) => {
    const form = new FormData()
    form.append('file', file)
    return apiRequest<DbImportResult>(
      `/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/import`,
      { method: 'POST', body: form },
    )
  },

  // 建表 / 删表 / 清空(v0.8.1;契约冻结;v0.8.3 写响应带 sql)
  createTable: (serverId: number, dbName: string, payload: DbCreateTablePayload) =>
    apiRequest<DbWriteResult>(`/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  dropTable: (serverId: number, dbName: string, table: string) =>
    apiRequest<DbWriteResult>(
      `/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}`,
      { method: 'DELETE' },
    ),
  truncateTable: (serverId: number, dbName: string, table: string) =>
    apiRequest<DbTruncateResult>(
      `/db/servers/${serverId}/databases/${encodeURIComponent(dbName)}/tables/${encodeURIComponent(table)}/truncate`,
      { method: 'POST' },
    ),
}
