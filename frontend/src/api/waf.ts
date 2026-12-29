/**
 * WAF(Web 应用防火墙)API:契约冻结(概览/事件/全局设置/站点防护)。
 * 站点抽屉内的单站配置 site.waf 见 api/types.ts(SiteWaf),更新走 PUT /sites/:id 增量字段;
 * 「站点防护」集中管理页走本文件的 GET/PUT /waf/sites。
 */
import { apiRequest } from './client'
import type { SiteWaf } from './types'

/** 防护模式:detection=仅检测(记录不拦截)/ blocking=直接拦截 */
export type WafMode = 'detection' | 'blocking'

/** 事件动作:blocked=已拦截 / detected=仅检测 */
export type WafEventAction = 'blocked' | 'detected'

/** GET /waf/status:引擎可用性与全局生效概况 */
export interface WafStatus {
  /** Nginx 是否已安装(WAF 内置规则前提) */
  available: boolean
  nginxRunning: boolean
  /** WAF 生效站点数 */
  activeSites: number
  globalEnabled: boolean
  defaultMode: WafMode
}

/** GET/PUT /waf/config */
export interface WafConfig {
  id: number
  enabled: boolean
  defaultMode: WafMode
  updatedAt: string
}

/** PUT /waf/config 请求体(admin) */
export interface WafConfigPayload {
  enabled: boolean
  defaultMode: WafMode
}

/** 防护事件行;category 为开放字符串(未知类别由前端回退原文) */
export interface WafEvent {
  id: number
  txId: string
  siteId: number
  siteName: string
  clientIp: string
  method: string
  uri: string
  ruleIds: number[]
  category: string
  action: WafEventAction
  detail: string
  createdAt: string
}

/** 事件列表筛选(空串 = 不筛,直接进查询键) */
export interface WafEventsQuery {
  siteId?: string
  category?: string
  action?: string
  ip?: string
  page: number
  pageSize: number
}

export interface WafEventsPage {
  items: WafEvent[]
  total: number
  page: number
  pageSize: number
}

export interface WafStatItem {
  name: string
  count: number
}

export interface WafIpItem {
  ip: string
  count: number
}

export interface WafSiteItem {
  siteId: number
  name: string
  count: number
}

/** GET /waf/stats?days=:series 按日期升序 */
export interface WafStats {
  today: { events: number; blocked: number; detected: number }
  series: Array<{ date: string; events: number; blocked: number }>
  topCategories: WafStatItem[]
  topIps: WafIpItem[]
  topSites: WafSiteItem[]
}

/** GET /waf/sites:站点防护汇总行(id 升序;waf=null 按未开启处理) */
export interface WafSiteProtection {
  id: number
  name: string
  domains: string[]
  type: string
  /** 站点本身是否启用(停用站点行灰显) */
  siteEnabled: boolean
  /** 被共享站点 */
  shared: boolean
  /** 当前用户可否管理该站 WAF(行开关/勾选依据) */
  canManage: boolean
  /** 站点级 WAF 配置(与 Site.waf 同一份语义) */
  waf: SiteWaf | null
  blockedCount: number
  eventCount: number
}

export interface WafSitesResult {
  items: WafSiteProtection[]
}

/** PUT /waf/sites 请求体:对 ids 整批应用同一份 waf 配置(单站 = ids:[id]) */
export interface WafSitesPayload {
  ids: number[]
  waf: SiteWaf
}

/** PUT /waf/sites 跳过明细 */
export interface WafSitesSkip {
  id: number
  reason: 'not_found' | 'forbidden'
}

export interface WafSitesUpdateResult {
  updated: number
  skipped: WafSitesSkip[]
}

/** 查询键工厂:统一 ['waf', …] 前缀,失效时一条 invalidateQueries({ queryKey: ['waf'] }) 全量级联 */
export const wafQk = {
  status: ['waf', 'status'] as const,
  config: ['waf', 'config'] as const,
  sites: ['waf', 'sites'] as const,
  events: (q: WafEventsQuery) => ['waf', 'events', q] as const,
  stats: (days: number) => ['waf', 'stats', days] as const,
}

export const wafApi = {
  status: () => apiRequest<WafStatus>('/waf/status'),
  config: () => apiRequest<WafConfig>('/waf/config'),
  updateConfig: (payload: WafConfigPayload) =>
    apiRequest<WafConfig>('/waf/config', { method: 'PUT', body: JSON.stringify(payload) }),
  events: (q: WafEventsQuery) => {
    const params = new URLSearchParams()
    if (q.siteId) params.set('siteId', q.siteId)
    if (q.category) params.set('category', q.category)
    if (q.action) params.set('action', q.action)
    if (q.ip) params.set('ip', q.ip)
    params.set('page', String(q.page))
    params.set('pageSize', String(q.pageSize))
    return apiRequest<WafEventsPage>(`/waf/events?${params.toString()}`)
  },
  /** admin:清空全部防护事件 */
  clearEvents: () => apiRequest<null>('/waf/events', { method: 'DELETE' }),
  stats: (days: number) => apiRequest<WafStats>(`/waf/stats?days=${days}`),
  /** 站点防护汇总(全量,后端按 id 升序;普通用户仅含可见站点) */
  sites: () => apiRequest<WafSitesResult>('/waf/sites'),
  /** 批量设置站点 WAF(单站开关 = ids:[id]);skipped 为未应用明细 */
  setSites: (payload: WafSitesPayload) =>
    apiRequest<WafSitesUpdateResult>('/waf/sites', { method: 'PUT', body: JSON.stringify(payload) }),
}
