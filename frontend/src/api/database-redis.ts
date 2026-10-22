/**
 * Redis 管理 /api/v1/db/redis:类型 + api 封装 + 查询键。
 * 契约(冻结):整套接口 admin-only;RServer 无 username 字段,
 * PUT 服务器带 clearPassword bool(勾选后清除已保存的密码)。
 * 键值 value 结构随 key 类型变化,前端按 unknown 接收并格式化展示。
 */
import { apiRequest } from './client'

// ---------- 类型 ----------

/** local = 本机安装的服务(手动接入;host 后端强制 127.0.0.1,端口缺省 6379) */
export type RedisServerKind = 'docker' | 'remote' | 'local'

/** 实例记录(密码不回传,无 username) */
export interface RedisServer {
  id: number
  name: string
  kind: RedisServerKind
  host: string
  port: number
  containerName: string
  remark: string
  createdAt: string
  updatedAt: string
}

/** 新增/更新实例请求(PUT 时 password 空 = 保留;clearPassword = 清除已保存密码) */
export interface RedisServerPayload {
  name: string
  kind: RedisServerKind
  host: string
  port: number
  containerName: string
  password: string
  remark: string
  clearPassword: boolean
}

/** INFO 指标汇总 */
export interface RedisStats {
  version: string
  uptimeSeconds: number
  connectedClients: number
  usedMemoryBytes: number
  maxMemoryBytes: number
  maxMemoryPolicy: string
  totalKeys: number
  keysPerDb: Array<{ db: number; keys: number }>
  aofEnabled: boolean
}

export type RedisKeyType = 'string' | 'list' | 'hash' | 'set' | 'zset'

export interface RedisKeyInfo {
  name: string
  type: RedisKeyType
  /** -1 = 永久 */
  ttlSeconds: number
}

/** SCAN 分页结果:cursor "0" 表示遍历结束 */
export interface RedisKeysPage {
  cursor: string
  keys: RedisKeyInfo[]
}

/** 键详情:value 随类型变化(string 原样,其余为结构化数据) */
export interface RedisKeyDetail {
  name: string
  type: RedisKeyType
  ttlSeconds: number
  value: unknown
}

/** 添加键载荷中的一行条目:list/set 用 value;zset 用 member+score;hash 用 member(字段名)+value */
export interface RedisKeyItem {
  member: string
  value: string
  score: number
}

/** 新增键请求(ttlSeconds null = 永久;string 用 value,结构类型用 items) */
export interface RedisAddKeyPayload {
  key: string
  type: RedisKeyType
  ttlSeconds: number | null
  value: string
  items: RedisKeyItem[]
}

/** POST /db/redis/servers/:id/keys 响应(契约冻结) */
export interface RedisAddKeyResult {
  ok: boolean
  message: string
}

export interface RedisTestResult {
  message: string
}

/** /db/redis/servers/:id/conn-info 响应(admin):local 记录的本机 / Docker / 外部连接地址与账号 */
export interface RedisConnInfo {
  kind: RedisServerKind
  host: string
  port: number
  /** Redis 无账号概念,恒为空串(账号区块不展示用户名行) */
  username: string
  password: string
  /** Docker 网桥地址(容器内访问本机用);未探测到为 null */
  dockerHost: string | null
  /** 外部可达地址(跨机访问);未探测到为 null */
  externalHost: string | null
}

// ---------- 查询键 ----------

export const redisQk = {
  servers: ['db-redis', 'servers'] as const,
  stats: (serverId: number) => ['db-redis', 'servers', serverId, 'stats'] as const,
  /** 该实例全部 keys 分页查询(变更后按前缀失效) */
  keysAll: (serverId: number) => ['db-redis', 'servers', serverId, 'keys'] as const,
  keys: (serverId: number, cursor: string, match: string, count: number) =>
    ['db-redis', 'servers', serverId, 'keys', cursor, match, count] as const,
  key: (serverId: number, name: string) => ['db-redis', 'servers', serverId, 'key', name] as const,
}

// ---------- api ----------

export const redisApi = {
  // 实例
  listServers: () => apiRequest<RedisServer[]>('/db/redis/servers'),
  createServer: (payload: RedisServerPayload) =>
    apiRequest<unknown>('/db/redis/servers', { method: 'POST', body: JSON.stringify(payload) }),
  updateServer: (id: number, payload: RedisServerPayload) =>
    apiRequest<unknown>(`/db/redis/servers/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteServer: (id: number) => apiRequest<unknown>(`/db/redis/servers/${id}`, { method: 'DELETE' }),
  testServer: (id: number) =>
    apiRequest<RedisTestResult>(`/db/redis/servers/${id}/test`, { method: 'POST' }),
  connInfo: (id: number) => apiRequest<RedisConnInfo>(`/db/redis/servers/${id}/conn-info`),
  /** 修改 local 实例密码(admin);password 传空串 = 取消密码 */
  changePassword: (id: number, password: string) =>
    apiRequest<unknown>(`/db/redis/servers/${id}/password`, {
      method: 'PUT',
      body: JSON.stringify({ password }),
    }),

  // INFO 指标
  stats: (serverId: number) => apiRequest<RedisStats>(`/db/redis/servers/${serverId}/stats`),

  // 键浏览(SCAN 游标分页)
  listKeys: (serverId: number, query: { cursor: string; match: string; count: number }) => {
    const params = new URLSearchParams({
      cursor: query.cursor,
      match: query.match,
      count: String(query.count),
    })
    return apiRequest<RedisKeysPage>(`/db/redis/servers/${serverId}/keys?${params.toString()}`)
  },
  getKey: (serverId: number, name: string) =>
    apiRequest<RedisKeyDetail>(
      `/db/redis/servers/${serverId}/key?name=${encodeURIComponent(name)}`,
    ),

  // 键操作
  /** 添加键(契约:前端先校验,后端兜底;key 已存在时报错) */
  createKey: (serverId: number, payload: RedisAddKeyPayload) =>
    apiRequest<RedisAddKeyResult>(`/db/redis/servers/${serverId}/keys`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  setKeyTtl: (serverId: number, payload: { name: string; ttlSeconds: number }) =>
    apiRequest<unknown>(`/db/redis/servers/${serverId}/key`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  setKeyValue: (serverId: number, payload: { name: string; value: string }) =>
    apiRequest<unknown>(`/db/redis/servers/${serverId}/key/value`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteKey: (serverId: number, name: string) =>
    apiRequest<unknown>(
      `/db/redis/servers/${serverId}/key?name=${encodeURIComponent(name)}`,
      { method: 'DELETE' },
    ),
}

// ---------- 本机探测(与 MySQL 共用 /db/detect-local 端点) ----------

export { detectLocal } from './database'
export type { LocalDetectResult } from './database'
