/**
 * 站点日志视图(行内日志弹窗与配置弹窗「网站日志」页共用):
 * - 页签恒显示「访问日志 / 错误日志」,PHP 站点多一个「PHP 错误」;
 *   错误日志读 GET /sites/:id/logs?kind=error(站点 error_log),空时显示「暂无错误日志」
 * - 访问日志逐行 JSON.parse 渲染紧凑单行,status>=400 整行红色系;解析失败按原文
 * - 错误日志 [error]/[crit]/[alert]/[emerg] 行标红;PHP 错误按关键词标红
 * - tail/搜索/自动刷新由 LogTailViewer 统一提供;切页签先显缓存再后台刷新
 */
import { AlertTriangle, FileWarning, ScrollText } from 'lucide-react'
import { useCallback, useState } from 'react'
import { ApiError, api } from '../../api/client'
import type { Site } from '../../api/types'
import { cn } from '../../lib/format'
import { LogTailViewer, type LogTailLine } from './LogTailViewer'
import { effectiveSiteType } from './site-meta'

/** 页签 id:访问日志 / Nginx 错误日志 / PHP 错误 */
export type SiteLogTab = 'access' | 'error' | 'php'

const LOG_TABS: ReadonlyArray<{ value: SiteLogTab; label: string; icon: typeof ScrollText }> = [
  { value: 'access', label: '访问日志', icon: ScrollText },
  { value: 'error', label: '错误日志', icon: FileWarning },
  { value: 'php', label: 'PHP 错误', icon: AlertTriangle },
]

/** Nginx 错误日志标红级别([warn] 不标红,避免满屏红) */
const NGINX_ERROR_LINE_RE = /\[(error|crit|alert|emerg)\]/

/** PHP 错误行标红关键词(大小写不敏感) */
const PHP_ERROR_LINE_RE = /warning|fatal|error|deprecated/i

/** unix 秒(浮点)→ 本地 HH:mm:ss */
function formatClock(ts: number): string {
  const d = new Date(ts * 1000)
  return [d.getHours(), d.getMinutes(), d.getSeconds()]
    .map((n) => String(n).padStart(2, '0'))
    .join(':')
}

/** 单行访问日志 → 紧凑单行;非 JSON 或无可识别字段时按原文兜底 */
function parseAccessLine(line: string): LogTailLine {
  let obj: unknown
  try {
    obj = JSON.parse(line)
  } catch {
    return { text: line, error: false }
  }
  if (typeof obj !== 'object' || obj === null) return { text: line, error: false }

  const rec = obj as {
    ts?: unknown
    time?: unknown
    request?: { method?: unknown; uri?: unknown; remote_ip?: unknown } | null
    method?: unknown
    uri?: unknown
    remote_addr?: unknown
    status?: unknown
    size?: unknown
    body_bytes_sent?: unknown
    duration?: unknown
    request_time?: unknown
  }
  const req = typeof rec.request === 'object' && rec.request !== null ? rec.request : null

  const parts: string[] = []
  if (typeof rec.ts === 'number' && Number.isFinite(rec.ts)) parts.push(formatClock(rec.ts))
  else if (typeof rec.time === 'string' && rec.time) {
    // nginx $time_iso8601 → 本地 HH:mm:ss,解析失败按原文
    const d = new Date(rec.time)
    parts.push(
      Number.isNaN(d.getTime())
        ? rec.time
        : [d.getHours(), d.getMinutes(), d.getSeconds()]
            .map((n) => String(n).padStart(2, '0'))
            .join(':'),
    )
  }
  const method = req?.method ?? rec.method
  const uri = req?.uri ?? rec.uri
  if (typeof method === 'string' && method) parts.push(method)
  if (typeof uri === 'string' && uri) parts.push(uri)
  if (typeof rec.status === 'number') parts.push(String(rec.status))
  const size = typeof rec.size === 'number' ? rec.size : rec.body_bytes_sent
  if (typeof size === 'number') parts.push(`${size}B`)
  const duration = typeof rec.duration === 'number' ? rec.duration : rec.request_time
  if (typeof duration === 'number' && Number.isFinite(duration)) {
    parts.push(`${(duration * 1000).toFixed(1)}ms`)
  }
  const ip = req?.remote_ip ?? rec.remote_addr
  if (typeof ip === 'string' && ip) parts.push(ip)

  if (parts.length === 0) return { text: line, error: false }
  return {
    text: parts.join(' '),
    error: typeof rec.status === 'number' && rec.status >= 400,
  }
}

/** Nginx 错误日志行格式化(全局错误日志抽屉共用) */
export const formatNginxErrorLine = (line: string): LogTailLine => ({
  text: line,
  error: NGINX_ERROR_LINE_RE.test(line),
})

const formatPhpLine = (line: string): LogTailLine => ({
  text: line,
  error: PHP_ERROR_LINE_RE.test(line),
})

export interface SiteLogsViewProps {
  site: Site
  /** 初始页签(缺省访问日志) */
  initialTab?: SiteLogTab
  heightClass?: string
}

export function SiteLogsView({ site, initialTab = 'access', heightClass = 'h-[52vh]' }: SiteLogsViewProps) {
  const isPhpSite = effectiveSiteType(site) === 'php'
  const [tab, setTab] = useState<SiteLogTab>(initialTab === 'php' && !isPhpSite ? 'access' : initialTab)
  const tabs = isPhpSite ? LOG_TABS : LOG_TABS.filter((t) => t.value !== 'php')

  const fetchText = useCallback(
    (tail: number) =>
      tab === 'php'
        ? api.sitePHPLogs(site.id, tail)
        : api.siteLogs(site.id, tail, tab === 'error' ? 'error' : 'access'),
    [site.id, tab],
  )

  return (
    <div className="space-y-3">
      <div className="flex items-center gap-1.5" role="tablist" aria-label="日志类型">
        {tabs.map(({ value, label, icon: Icon }) => {
          const active = value === tab
          return (
            <button
              key={value}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setTab(value)}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors',
                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                active ? 'bg-blue-600 text-white' : 'bg-raised text-slate-600 hover:text-slate-800',
              )}
            >
              <Icon className="size-3.5" aria-hidden />
              {label}
            </button>
          )
        })}
      </div>

      <LogTailViewer
        key={tab}
        queryKey={['sites', site.id, 'logs', tab]}
        fetchText={fetchText}
        emptyText={
          tab === 'error'
            ? '暂无错误日志'
            : tab === 'php'
              ? '暂无 PHP 错误日志'
              : '暂无访问日志'
        }
        formatLine={tab === 'access' ? parseAccessLine : tab === 'error' ? formatNginxErrorLine : formatPhpLine}
        errorText={
          tab === 'php'
            ? (error) =>
                error instanceof ApiError && error.status === 404
                  ? 'PHP 错误日志不可用(HTTP 404):仅 PHP 类型站点提供'
                  : error instanceof Error
                    ? error.message
                    : '日志获取失败'
            : undefined
        }
        heightClass={heightClass}
        ariaLabel={tab === 'error' ? '站点错误日志' : tab === 'php' ? '站点 PHP 错误日志' : '站点访问日志'}
      />
    </div>
  )
}
