/**
 * 站点日志弹窗(SitesPage 行内「日志」入口,页面级单实例、按需挂载):
 * - 双标签:访问日志(GET /sites/:id/logs,Caddy JSON)/ PHP 错误(GET /sites/:id/php-logs,纯文本行);
 *   仅 PHP 类型站点显示标签栏,其他类型保持单视图无标签
 * - 打开/切换标签立即首拉,之后每 2s 轮询当前激活标签;切换即重置数据态;卸载即清理定时器
 * - 访问日志逐行 JSON.parse 渲染紧凑单行「HH:mm:ss METHOD uri status sizeB x.xms ip」,
 *   缺失字段跳过;解析失败按原文展示;status>=400 整行红色系
 * - PHP 错误按原文渲染,含 Warning/Fatal/error/Deprecated 关键词整行红色系;
 *   404(非 php 站点误入)展示错误态文案而非崩溃
 * - 日志区跟随滚底:用户上滚离开底部即暂停跟随(与 TaskLogModal 一致)
 * - 层级:外层 relative z-[55] 包裹,高于页面内 z-50 弹窗(与 TasksModal 同做法)
 */
import { AlertTriangle, ScrollText } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ApiError, api } from '../../api/client'
import type { Site } from '../../api/types'
import { cn } from '../../lib/format'
import { Dialog } from '../ui/Dialog'
import { effectiveSiteType } from './site-meta'

/** 拉取与展示的行数上限 */
const TAIL = 200

/** PHP 错误行标红关键词(大小写不敏感,覆盖 PHP Warning / Fatal error / Deprecated 等原生格式) */
const PHP_ERROR_LINE_RE = /warning|fatal|error|deprecated/i

/** 标签 id:访问日志 / PHP 错误 */
type LogTab = 'access' | 'php'

/** 标签定义(仅 PHP 站点渲染标签栏;文案与 StorePage 药丸 tab 风格一致) */
const LOG_TABS: ReadonlyArray<{ value: LogTab; label: string }> = [
  { value: 'access', label: '访问日志' },
  { value: 'php', label: 'PHP 错误' },
]

export interface SiteLogsModalProps {
  site: Site
  onClose: () => void
}

/** 渲染后的日志行:error 为 true 时整行红色系 */
interface LogLine {
  text: string
  error: boolean
}

/** unix 秒(浮点)→ 本地 HH:mm:ss */
function formatClock(ts: number): string {
  const d = new Date(ts * 1000)
  return [d.getHours(), d.getMinutes(), d.getSeconds()]
    .map((n) => String(n).padStart(2, '0'))
    .join(':')
}

/** 单行访问日志 → 紧凑单行;非 JSON 或无可识别字段时按原文兜底 */
function parseAccessLine(line: string): LogLine {
  let obj: unknown
  try {
    obj = JSON.parse(line)
  } catch {
    return { text: line, error: false }
  }
  if (typeof obj !== 'object' || obj === null) return { text: line, error: false }

  const rec = obj as {
    ts?: unknown
    request?: { method?: unknown; uri?: unknown; remote_ip?: unknown } | null
    status?: unknown
    size?: unknown
    duration?: unknown
  }
  const req = typeof rec.request === 'object' && rec.request !== null ? rec.request : null

  const parts: string[] = []
  if (typeof rec.ts === 'number' && Number.isFinite(rec.ts)) parts.push(formatClock(rec.ts))
  if (req) {
    if (typeof req.method === 'string' && req.method) parts.push(req.method)
    if (typeof req.uri === 'string' && req.uri) parts.push(req.uri)
  }
  if (typeof rec.status === 'number') parts.push(String(rec.status))
  if (typeof rec.size === 'number') parts.push(`${rec.size}B`)
  if (typeof rec.duration === 'number' && Number.isFinite(rec.duration)) {
    parts.push(`${(rec.duration * 1000).toFixed(1)}ms`)
  }
  if (req && typeof req.remote_ip === 'string' && req.remote_ip) parts.push(req.remote_ip)

  if (parts.length === 0) return { text: line, error: false }
  return {
    text: parts.join(' '),
    error: typeof rec.status === 'number' && rec.status >= 400,
  }
}

export function SiteLogsModal({ site, onClose }: SiteLogsModalProps) {
  // 旧数据 type 为空串时回退 mode 推导(复用 site-meta);仅 PHP 站点展示「PHP 错误」标签
  const isPhpSite = effectiveSiteType(site) === 'php'
  const [tab, setTab] = useState<LogTab>('access')
  const isPhpTab = tab === 'php'

  const [text, setText] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [loaded, setLoaded] = useState(false)

  // 轮询:打开/切换标签立即首拉,之后每 2s 针对当前激活标签;
  // alive 拦截卸载/切换后在途请求的过期 setState
  useEffect(() => {
    let alive = true
    const load = async () => {
      try {
        const next =
          tab === 'php' ? await api.sitePHPLogs(site.id, TAIL) : await api.siteLogs(site.id, TAIL)
        if (!alive) return
        setText(next)
        setError(null)
        setLoaded(true)
      } catch (err) {
        if (!alive) return
        if (tab === 'php' && err instanceof ApiError && err.status === 404) {
          setError('PHP 错误日志不可用(HTTP 404):仅 PHP 类型站点提供')
        } else {
          setError(err instanceof Error ? err.message : '日志获取失败')
        }
        setLoaded(true)
      }
    }
    void load()
    const timer = window.setInterval(() => void load(), 2000)
    return () => {
      alive = false
      window.clearInterval(timer)
    }
  }, [site.id, tab])

  // 跟随滚底:用户上滚离开底部即暂停跟随
  const boxRef = useRef<HTMLDivElement>(null)
  const stickRef = useRef(true)
  const handleScroll = () => {
    const el = boxRef.current
    if (!el) return
    stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 48
  }
  useEffect(() => {
    const el = boxRef.current
    if (el && stickRef.current) el.scrollTop = el.scrollHeight
  }, [text])

  // 逐行解析(跳过空行):访问日志走 JSON 紧凑渲染,PHP 错误按原文 + 关键词标红;仅依赖 text/tab
  const lines = useMemo<LogLine[]>(() => {
    if (text.trim() === '') return []
    const rows = text.split('\n').flatMap((line) => (line.trim() === '' ? [] : [line]))
    return tab === 'php'
      ? rows.map((line) => ({ text: line, error: PHP_ERROR_LINE_RE.test(line) }))
      : rows.map(parseAccessLine)
  }, [text, tab])

  // 切换标签:重置数据态回到加载中,轮询 effect 因 tab 变化立即重拉一次
  const handleTabChange = useCallback(
    (next: LogTab) => {
      if (tab === next) return
      setTab(next)
      setText('')
      setError(null)
      setLoaded(false)
    },
    [tab],
  )

  const EmptyIcon = isPhpTab ? AlertTriangle : ScrollText
  const emptyCopy = isPhpTab
    ? '暂无 PHP 错误,站点代码产生 Warning/Fatal 后这里会显示'
    : '暂无访问日志,站点收到请求后这里会显示'

  return (
    <div className="relative z-[55]">
      <Dialog
        open={true}
        title={`站点日志 · ${site.domains[0] ?? ''}`}
        description={
          isPhpTab ? `最近 ${TAIL} 条 PHP 错误记录,每 2 秒自动刷新` : `最近 ${TAIL} 条访问记录,每 2 秒自动刷新`
        }
        onClose={onClose}
        widthClassName="max-w-3xl"
      >
        <div className="space-y-3">
          {isPhpSite ? (
            <div className="flex items-center gap-1.5" role="tablist" aria-label="日志类型">
              {LOG_TABS.map((t) => {
                const active = t.value === tab
                const Icon = t.value === 'php' ? AlertTriangle : ScrollText
                return (
                  <button
                    key={t.value}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => handleTabChange(t.value)}
                    className={cn(
                      'inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors',
                      'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                      active ? 'bg-blue-600 text-white' : 'bg-raised text-slate-600 hover:text-slate-800',
                    )}
                  >
                    <Icon className="size-3.5" aria-hidden />
                    {t.label}
                  </button>
                )
              })}
            </div>
          ) : null}
          <div
            ref={boxRef}
            onScroll={handleScroll}
            aria-label={isPhpTab ? '站点 PHP 错误日志' : '站点访问日志'}
            className="lp-scroll h-[60vh] overflow-y-auto rounded-lg bg-black/40 px-4 py-3"
          >
            {!loaded ? (
              <p className="font-mono text-xs text-slate-500">日志加载中…</p>
            ) : lines.length === 0 ? (
              error ? (
                <p className="font-mono text-xs text-red-400">{error}</p>
              ) : (
                <div className="flex h-full flex-col items-center justify-center gap-2 text-slate-500">
                  <EmptyIcon className="size-8" aria-hidden />
                  <p className="font-sans text-xs">{emptyCopy}</p>
                </div>
              )
            ) : (
              <div className="font-mono text-xs leading-relaxed">
                {lines.map((line, i) => (
                  <div
                    key={i}
                    className={cn(
                      'whitespace-pre-wrap break-all',
                      line.error ? 'text-red-300' : 'text-slate-300',
                    )}
                  >
                    {line.text}
                  </div>
                ))}
              </div>
            )}
          </div>
          <p className="text-xs text-slate-400">展示最近 {TAIL} 条记录;向上滚动可暂停跟随底部</p>
        </div>
      </Dialog>
    </div>
  )
}
