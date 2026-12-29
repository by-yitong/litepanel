/**
 * 站点日志视图(行内日志弹窗与配置弹窗「网站日志」页共用):
 * - 页签「访问日志 / 错误日志」,PHP 站点多一个「PHP 错误」
 * - 访问日志:后端 JSON 行前端解析成 TanStack Table(时间/IP/方法/路径/状态/大小/来源/UA),
 *   状态码颜色区分(2xx 蓝、3xx 青、4xx 灰、5xx 红),搜索+状态筛选,自动刷新
 * - 错误/PHP 日志:解析 时间/级别/内容 三列表格,级别标色
 * - 移动端 DataTable 卡片式,不横滚
 */
import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, FileWarning, RefreshCw, ScrollText, Search } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { ApiError, api } from '../../api/client'
import type { Site } from '../../api/types'
import { cn, formatBytes } from '../../lib/format'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { DataTable } from '../ui/DataTable'
import { Select } from '../ui/Select'
import { Switch } from '../ui/Switch'
import type { LogTailLine } from './LogTailViewer'
import { effectiveSiteType } from './site-meta'

export type SiteLogTab = 'access' | 'error' | 'php'

const LOG_TABS: ReadonlyArray<{ value: SiteLogTab; label: string; icon: typeof ScrollText }> = [
  { value: 'access', label: '访问日志', icon: ScrollText },
  { value: 'error', label: '错误日志', icon: FileWarning },
  { value: 'php', label: 'PHP 错误', icon: AlertTriangle },
]

const NGINX_ERROR_LINE_RE = /\[(error|crit|alert|emerg)\]/

/** Nginx 错误日志行格式化(全局错误日志抽屉共用) */
export const formatNginxErrorLine = (line: string): LogTailLine => ({
  text: line,
  error: NGINX_ERROR_LINE_RE.test(line),
})

const TAIL_OPTIONS = [100, 200, 500, 1000] as const

interface AccessRow {
  key: number
  time: string
  sortTime: number
  ip: string
  method: string
  path: string
  status: number
  size: number
  referer: string
  ua: string
  raw: string
}

function parseAccessRows(text: string): AccessRow[] {
  const rows: AccessRow[] = []
  text.split('\n').forEach((line, i) => {
    if (!line.trim()) return
    try {
      const rec = JSON.parse(line) as Record<string, unknown>
      const time = typeof rec.time === 'string' ? rec.time : ''
      const d = time ? new Date(time) : null
      rows.push({
        key: i,
        time: d && !Number.isNaN(d.getTime())
          ? [d.getHours(), d.getMinutes(), d.getSeconds()].map((n) => String(n).padStart(2, '0')).join(':')
          : time || '—',
        sortTime: d && !Number.isNaN(d.getTime()) ? d.getTime() : i,
        ip: typeof rec.remote_addr === 'string' ? rec.remote_addr : '—',
        method: typeof rec.method === 'string' ? rec.method : '—',
        path: typeof rec.uri === 'string' ? rec.uri : '—',
        status: typeof rec.status === 'number' ? rec.status : 0,
        size: typeof rec.body_bytes_sent === 'number' ? rec.body_bytes_sent : 0,
        referer: typeof rec.http_referer === 'string' && rec.http_referer ? rec.http_referer : '—',
        ua: typeof rec.http_user_agent === 'string' && rec.http_user_agent ? rec.http_user_agent : '—',
        raw: line,
      })
    } catch {
      rows.push({ key: i, time: '—', sortTime: i, ip: '—', method: '—', path: line, status: 0, size: 0, referer: '—', ua: '—', raw: line })
    }
  })
  return rows.reverse()
}

function statusTone(status: number): BadgeTone {
  if (status >= 500) return 'red'
  if (status >= 400) return 'slate'
  if (status >= 300) return 'cyan'
  return 'blue'
}

interface ErrorRow {
  key: number
  time: string
  level: string
  content: string
  raw: string
}

/** Nginx 错误行:2026/12/30 02:00:00 [error] 123#0: *1 message... ;PHP:[30-Dec-2026 02:00:00 UTC] PHP Warning: ... */
function parseErrorRows(text: string): ErrorRow[] {
  const rows: ErrorRow[] = []
  text.split('\n').forEach((line, i) => {
    if (!line.trim()) return
    const nginx = line.match(/^(\d{4}\/\d{2}\/\d{2} \d{2}:\d{2}:\d{2}) \[(\w+)\] \d+#\d+:(?: \*\d+)? ?(.*)$/)
    if (nginx) {
      rows.push({ key: i, time: nginx[1].slice(11), level: nginx[2], content: nginx[3], raw: line })
      return
    }
    const php = line.match(/^\[([^\]]+)\] (?:PHP )?(\w+(?: \w+)?): ?(.*)$/)
    if (php) {
      rows.push({ key: i, time: php[1], level: php[2], content: php[3], raw: line })
      return
    }
    rows.push({ key: i, time: '—', level: '—', content: line, raw: line })
  })
  return rows.reverse()
}

function levelTone(level: string): BadgeTone {
  const l = level.toLowerCase()
  if (/(error|crit|alert|emerg|fatal|parse)/.test(l)) return 'red'
  if (/(warn|deprecated|notice)/.test(l)) return 'cyan'
  return 'slate'
}

export interface SiteLogsViewProps {
  site: Site
  initialTab?: SiteLogTab
  heightClass?: string
}

export function SiteLogsView({ site, initialTab = 'access', heightClass = 'h-[52vh]' }: SiteLogsViewProps) {
  const isPhpSite = effectiveSiteType(site) === 'php'
  const [tab, setTab] = useState<SiteLogTab>(initialTab === 'php' && !isPhpSite ? 'access' : initialTab)
  const tabs = isPhpSite ? LOG_TABS : LOG_TABS.filter((t) => t.value !== 'php')
  const [tail, setTail] = useState(200)
  const [keyword, setKeyword] = useState('')
  const [statusFilter, setStatusFilter] = useState('all')
  const [autoRefresh, setAutoRefresh] = useState(true)

  const fetchText = useCallback(
    (n: number) =>
      tab === 'php' ? api.sitePHPLogs(site.id, n) : api.siteLogs(site.id, n, tab === 'error' ? 'error' : 'access'),
    [site.id, tab],
  )
  const logsQuery = useQuery({
    queryKey: ['sites', site.id, 'logs', tab, tail] as const,
    queryFn: () => fetchText(tail),
    staleTime: 0,
    refetchInterval: autoRefresh ? 2000 : false,
    retry: false,
  })
  const text = logsQuery.data ?? ''
  const kw = keyword.trim().toLowerCase()

  const accessRows = useMemo(() => {
    if (tab !== 'access') return []
    return parseAccessRows(text).filter((r) => {
      if (statusFilter !== 'all' && Math.floor(r.status / 100) !== Number(statusFilter)) return false
      return kw === '' || r.raw.toLowerCase().includes(kw)
    })
  }, [tab, text, kw, statusFilter])
  const errorRows = useMemo(() => {
    if (tab === 'access') return []
    return parseErrorRows(text).filter((r) => kw === '' || r.raw.toLowerCase().includes(kw))
  }, [tab, text, kw])

  const total = text.split('\n').filter((l) => l.trim()).length
  const shown = tab === 'access' ? accessRows.length : errorRows.length
  const emptyText = tab === 'error' ? '暂无错误日志' : tab === 'php' ? '暂无 PHP 错误日志' : '暂无访问日志'
  const error = logsQuery.isError
    ? tab === 'php' && logsQuery.error instanceof ApiError && logsQuery.error.status === 404
      ? 'PHP 错误日志不可用(HTTP 404):仅 PHP 类型站点提供'
      : logsQuery.error instanceof Error
        ? logsQuery.error.message
        : '日志获取失败'
    : null

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-1.5" role="tablist" aria-label="日志类型">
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

      <div className="flex flex-wrap items-center gap-2">
        <Select value={String(tail)} onChange={(v) => setTail(Number(v))} ariaLabel="日志行数" className="w-32 shrink-0">
          {TAIL_OPTIONS.map((n) => (
            <option key={n} value={n}>最近 {n} 行</option>
          ))}
        </Select>
        {tab === 'access' ? (
          <Select value={statusFilter} onChange={setStatusFilter} ariaLabel="状态码筛选" className="w-28 shrink-0">
            <option value="all">全部状态</option>
            <option value="2">2xx</option>
            <option value="3">3xx</option>
            <option value="4">4xx</option>
            <option value="5">5xx</option>
          </Select>
        ) : null}
        <div className="relative min-w-40 flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-slate-400" aria-hidden />
          <input
            type="search"
            className="lp-input h-9 pl-8"
            placeholder="搜索关键词"
            aria-label="搜索日志关键词"
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
          />
        </div>
        <span className="flex items-center gap-2 text-xs text-slate-500">
          自动刷新
          <Switch checked={autoRefresh} onChange={setAutoRefresh} label="自动刷新日志" />
        </span>
        <Button size="sm" variant="secondary" loading={logsQuery.isFetching} onClick={() => void logsQuery.refetch()}>
          <RefreshCw className="size-3.5" />
          刷新
        </Button>
      </div>

      <div className={cn('lp-scroll overflow-auto rounded-lg bg-raised/40', heightClass)} aria-label="站点日志">
        {logsQuery.isPending ? (
          <p className="py-10 text-center text-sm text-slate-400">日志加载中…</p>
        ) : error && total === 0 ? (
          <p className="py-10 text-center text-sm text-danger-ink">{error}</p>
        ) : tab === 'access' ? (
          <DataTable
            mobileCards
            mobilePrimary="path"
            data={accessRows}
            rowKey={(r) => r.key}
            empty={total > 0 ? '无匹配日志' : emptyText}
            initialSorting={[{ id: 'time', desc: true }]}
            columns={[
              { id: 'time', header: '时间', accessor: (r) => r.sortTime, cellClassName: 'whitespace-nowrap tabular-nums text-slate-500', cell: (r) => r.time },
              { id: 'ip', header: 'IP', accessor: (r) => r.ip, cellClassName: 'whitespace-nowrap font-mono text-xs', cell: (r) => r.ip },
              { id: 'method', header: '方法', accessor: (r) => r.method, cell: (r) => <Badge tone="slate">{r.method}</Badge> },
              {
                id: 'path', header: '路径', accessor: (r) => r.path,
                cell: (r) => <span className="block max-w-56 truncate font-mono text-xs text-slate-800" title={r.path}>{r.path}</span>,
              },
              {
                id: 'status', header: '状态', accessor: (r) => r.status,
                cell: (r) => (r.status ? <Badge tone={statusTone(r.status)}>{r.status}</Badge> : '—'),
              },
              { id: 'size', header: '大小', accessor: (r) => r.size, cellClassName: 'whitespace-nowrap tabular-nums text-slate-500', cell: (r) => formatBytes(r.size) },
              {
                id: 'referer', header: '来源', accessor: (r) => r.referer,
                cell: (r) => <span className="block max-w-40 truncate text-xs text-slate-500" title={r.referer}>{r.referer}</span>,
              },
              {
                id: 'ua', header: 'UA', accessor: (r) => r.ua,
                cell: (r) => <span className="block max-w-48 truncate text-xs text-slate-500" title={r.ua}>{r.ua}</span>,
              },
            ]}
          />
        ) : (
          <DataTable
            mobileCards
            mobilePrimary="content"
            data={errorRows}
            rowKey={(r) => r.key}
            empty={total > 0 ? '无匹配日志' : emptyText}
            columns={[
              { id: 'time', header: '时间', accessor: (r) => r.key, cellClassName: 'whitespace-nowrap tabular-nums text-slate-500', cell: (r) => r.time },
              { id: 'level', header: '级别', accessor: (r) => r.level, cell: (r) => <Badge tone={levelTone(r.level)}>{r.level}</Badge> },
              {
                id: 'content', header: '内容', accessor: (r) => r.content,
                cell: (r) => <span className="block min-w-0 break-all font-mono text-xs leading-relaxed text-slate-700" title={r.raw}>{r.content}</span>,
              },
            ]}
          />
        )}
      </div>
      <p className="text-xs text-slate-400">
        {kw === '' && statusFilter === 'all' ? `共 ${total} 行` : `匹配 ${shown} / ${total} 行`}
      </p>
    </div>
  )
}
