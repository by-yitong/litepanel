/**
 * 日志查看器:
 * - mode="sse":EventSource 流式,初始 tail=200,自动滚底,可暂停/继续
 * - mode="text":React Query 拉取(text/plain,staleTime 0),手动刷新;重开先显缓存再后台刷新
 */
import { useQuery } from '@tanstack/react-query'
import { Pause, Play, RefreshCw, Terminal } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef } from 'react'
import { apiText } from '../api/client'
import { useLogStream } from '../api/sse'
import { cn } from '../lib/format'
import { Button } from './ui/Button'

export interface LogViewerProps {
  mode: 'sse' | 'text'
  /** API 路径(不含 /api/v1 前缀与 token) */
  url: string
  heightClass?: string
}

export function LogViewer({ mode, url, heightClass = 'h-96' }: LogViewerProps) {
  const stream = useLogStream(mode === 'sse' ? url : null)

  // text 模式走 React Query:日志为实时数据 staleTime 0,重开先秒显缓存再后台刷新;
  // 失败不重试(手动刷新按钮即重试入口),与原直拉行为一致
  const textQuery = useQuery({
    queryKey: ['log-text', url] as const,
    queryFn: () => apiText(url),
    enabled: mode === 'text',
    staleTime: 0,
    retry: false,
  })
  const text = textQuery.data ?? null
  const textLoading = textQuery.isFetching
  const textError = textQuery.isError
    ? textQuery.error instanceof Error
      ? textQuery.error.message
      : '日志获取失败'
    : null
  const { refetch: refetchText } = textQuery
  const fetchText = useCallback(() => refetchText(), [refetchText])

  // 自动滚底(用户手动上滚则暂停跟随)
  const boxRef = useRef<HTMLDivElement>(null)
  const stickRef = useRef(true)
  const onScroll = useCallback(() => {
    const el = boxRef.current
    if (!el) return
    stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 48
  }, [])

  const textLines = useMemo(
    () => text?.split('\n').filter((l, i, arr) => !(l === '' && i === arr.length - 1)) ?? [],
    [text],
  )
  const lines = mode === 'sse' ? stream.lines : textLines
  const lineCount = lines.length
  const joinedLines = useMemo(() => lines.join('\n'), [lines])

  useEffect(() => {
    const el = boxRef.current
    if (el && stickRef.current) {
      el.scrollTop = el.scrollHeight
    }
  }, [lineCount])

  const toolbar =
    mode === 'sse' ? (
      <>
        <span className="flex items-center gap-1.5 text-xs text-slate-500">
          <span
            aria-hidden
            className={cn(
              'size-1.5 rounded-full',
              stream.paused ? 'bg-slate-300' : stream.connected ? 'bg-blue-500' : 'bg-blue-400',
            )}
          />
          {stream.paused ? '已暂停' : stream.connected ? '实时接收中' : '连接中'}
        </span>
        <Button size="sm" variant="secondary" onClick={stream.paused ? stream.resume : stream.pause}>
          {stream.paused ? (
            <>
              <Play className="size-3.5" />
              继续
            </>
          ) : (
            <>
              <Pause className="size-3.5" />
              暂停
            </>
          )}
        </Button>
      </>
    ) : (
      <>
        <span className="text-xs text-slate-500">{textLoading ? '加载中…' : `共 ${lineCount} 行`}</span>
        <Button size="sm" variant="secondary" onClick={() => void fetchText()} loading={textLoading}>
          <RefreshCw className="size-3.5" />
          刷新
        </Button>
      </>
    )

  return (
    <div>
      <div className="flex items-center justify-between gap-3 pb-2">{toolbar}</div>
      <div
        ref={boxRef}
        onScroll={onScroll}
        className={cn(
          'lp-scroll overflow-y-auto rounded-lg bg-black/40 px-4 py-3',
          heightClass,
        )}
      >
        {mode === 'text' && textError ? (
          <p className="font-mono text-xs text-danger-ink">{textError}</p>
        ) : lineCount === 0 ? (
          <div className="flex h-full flex-col items-center justify-center text-slate-500">
            <Terminal className="size-5" aria-hidden />
            <p className="mt-2 font-sans text-xs">暂无日志</p>
          </div>
        ) : (
          <pre className="whitespace-pre-wrap break-all font-mono text-xs leading-relaxed text-slate-200">
            {joinedLines}
          </pre>
        )}
      </div>
    </div>
  )
}
