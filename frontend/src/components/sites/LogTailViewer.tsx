/**
 * 日志尾部查看器(站点访问/错误/PHP 日志与 Nginx 全局错误日志共用):
 * - 工具栏:tail 行数选择、关键词搜索(本地过滤已拉取行,原文与格式化文本任一命中)、
 *   自动刷新开关(开=每 2s 轮询)、手动刷新
 * - 空日志明确显示 emptyText(如「暂无错误日志」),搜索无命中单独提示,不空白
 * - 日志区跟随滚底:用户上滚离开底部即暂停跟随
 */
import { useQuery } from '@tanstack/react-query'
import { RefreshCw, ScrollText, Search } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { cn } from '../../lib/format'
import { Button } from '../ui/Button'
import { HighlightedCode } from '../ui/CodeView'
import { Select } from '../ui/Select'
import { Switch } from '../ui/Switch'

/** 渲染后的日志行:error 为 true 时整行红色系 */
export interface LogTailLine {
  text: string
  error: boolean
}

export interface LogTailViewerProps {
  /** React Query 键前缀(tail 行数自动拼入) */
  queryKey: readonly unknown[]
  /** 按 tail 行数拉取日志文本 */
  fetchText: (tail: number) => Promise<string>
  /** 无日志时的空态文案,如「暂无错误日志」 */
  emptyText: string
  /** 单行格式化(访问日志 JSON 紧凑化、错误行标红等);缺省原文 */
  formatLine?: (line: string) => LogTailLine
  /** 拉取失败文案覆盖(如 PHP 日志 404 的专属说明) */
  errorText?: (error: unknown) => string
  heightClass?: string
  ariaLabel?: string
}

const TAIL_OPTIONS = [100, 200, 500, 1000] as const

export function LogTailViewer({
  queryKey,
  fetchText,
  emptyText,
  formatLine,
  errorText,
  heightClass = 'h-[48vh]',
  ariaLabel = '日志',
}: LogTailViewerProps) {
  const [tail, setTail] = useState(200)
  const [keyword, setKeyword] = useState('')
  const [autoRefresh, setAutoRefresh] = useState(true)

  const logsQuery = useQuery({
    queryKey: [...queryKey, tail] as const,
    queryFn: () => fetchText(tail),
    staleTime: 0,
    refetchInterval: autoRefresh ? 2000 : false,
    retry: false,
  })
  const text = logsQuery.data ?? ''
  const loaded = !logsQuery.isPending
  const error = logsQuery.isError
    ? errorText
      ? errorText(logsQuery.error)
      : logsQuery.error instanceof Error
        ? logsQuery.error.message
        : '日志获取失败'
    : null

  // 逐行格式化(跳过空行),再按关键词过滤(原文/格式化文本任一命中,大小写不敏感)
  const { total, lines } = useMemo(() => {
    if (text.trim() === '') return { total: 0, lines: [] as LogTailLine[] }
    const rows = text.split('\n').flatMap((line) => (line.trim() === '' ? [] : [line]))
    const formatted = rows.map((raw) => ({ raw, ...(formatLine ? formatLine(raw) : { text: raw, error: false }) }))
    const kw = keyword.trim().toLowerCase()
    const visible =
      kw === ''
        ? formatted
        : formatted.filter(
            (l) => l.raw.toLowerCase().includes(kw) || l.text.toLowerCase().includes(kw),
          )
    return { total: formatted.length, lines: visible }
  }, [text, keyword, formatLine])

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
  }, [lines])

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={String(tail)}
          onChange={(v) => setTail(Number(v))}
          ariaLabel="日志行数"
          className="w-32 shrink-0"
        >
          {TAIL_OPTIONS.map((n) => (
            <option key={n} value={n}>
              最近 {n} 行
            </option>
          ))}
        </Select>
        <div className="relative min-w-40 flex-1">
          <Search
            className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-slate-400"
            aria-hidden
          />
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
        <Button
          size="sm"
          variant="secondary"
          loading={logsQuery.isFetching}
          onClick={() => void logsQuery.refetch()}
        >
          <RefreshCw className="size-3.5" />
          刷新
        </Button>
      </div>

      <div
        ref={boxRef}
        onScroll={handleScroll}
        aria-label={ariaLabel}
        className={cn('lp-scroll overflow-y-auto rounded-lg bg-slate-50 px-4 py-3', heightClass)}
      >
        {!loaded ? (
          <p className="font-mono text-xs text-slate-500">日志加载中…</p>
        ) : lines.length === 0 ? (
          error && total === 0 ? (
            <p className="font-mono text-xs text-danger-ink">{error}</p>
          ) : (
            <div className="flex h-full flex-col items-center justify-center gap-2 text-slate-500">
              <ScrollText className="size-8" aria-hidden />
              <p className="font-sans text-xs">
                {total > 0 ? `无匹配「${keyword.trim()}」的日志` : emptyText}
              </p>
            </div>
          )
        ) : (
          <div className="font-mono text-xs leading-relaxed">
            {lines.map((line, i) => (
              <div
                key={i}
                className={cn(
                  'whitespace-pre-wrap break-all',
                  line.error ? 'text-danger-ink' : 'text-slate-800',
                )}
              >
                {line.error ? line.text : <HighlightedCode code={line.text} language="log" />}
              </div>
            ))}
          </div>
        )}
      </div>
      <p className="text-xs text-slate-400">
        {keyword.trim() === '' ? `共 ${total} 行` : `匹配 ${lines.length} / ${total} 行`}
      </p>
    </div>
  )
}
