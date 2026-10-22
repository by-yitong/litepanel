/** 数据库模块展示元信息 */
import type { BadgeTone } from '../ui/Badge'
import type { DbServer, DbServerKind } from '../../api/database'

export interface DbKindMeta {
  label: string
  tone: BadgeTone
  hint: string
}

export const serverKindMeta: Record<DbServerKind, DbKindMeta> = {
  docker: { label: 'Docker 容器', tone: 'cyan', hint: 'SQL 经 docker exec 在容器内执行' },
  remote: { label: '远程服务器', tone: 'blue', hint: '面板机安装 mysql 客户端后直连' },
  local: { label: '本机', tone: 'slate', hint: '本机安装的服务,面板直连 127.0.0.1 执行' },
}

/** 连接目标展示:docker → 容器名;remote / local → host:port(缺省 3306) */
export function serverTarget(server: DbServer): string {
  if (server.kind === 'docker') return server.containerName
  return `${server.host}:${server.port > 0 ? server.port : 3306}`
}

/** 库容量展示(MB,>100 取整,其余 1 位小数) */
export function formatSizeMB(sizeMB: number): string {
  if (!Number.isFinite(sizeMB) || sizeMB <= 0) return '0 MB'
  return `${sizeMB >= 100 ? Math.round(sizeMB) : sizeMB.toFixed(1)} MB`
}

// ---------- 多引擎类型 tab(/databases 页) ----------

/** 数据库引擎 tab key(?type= 持久化) */
export type DbEngineKey = 'mysql' | 'pg' | 'redis' | 'sqlite'

/** 类型 tab 顺序与文案(样式照抄 SitesPage 顶部类型 tab) */
export const DB_TYPE_TABS: ReadonlyArray<{ key: DbEngineKey; label: string }> = [
  { key: 'mysql', label: 'MySQL' },
  { key: 'pg', label: 'PostgreSQL' },
  { key: 'redis', label: 'Redis' },
  { key: 'sqlite', label: 'SQLite' },
]
