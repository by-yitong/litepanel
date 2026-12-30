import { Check, Copy, GitBranch, Loader2, RefreshCw, Trash2 } from 'lucide-react'
import { memo, useCallback, useState } from 'react'
import type { StoreSource, StoreSourceStatus } from '../../api/store'
import { copyText } from '../../lib/clipboard'
import { cn, formatDateTime, formatRelativeTime } from '../../lib/format'
import type { BadgeTone } from '../ui/Badge'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { useToast } from '../ui/Toast'

/** 状态徽标:syncing=蓝(转圈)/ ok=正常 / error=红 */
const STATUS_META: Record<StoreSourceStatus, { label: string; tone: BadgeTone }> = {
  syncing: { label: '同步中', tone: 'blue' },
  ok: { label: '正常', tone: 'blue' },
  error: { label: '同步失败', tone: 'red' },
}
const STATUS_FALLBACK = { label: '未知', tone: 'slate' as const }

/** message 超过该长度(或多行)时折叠,展开看全文 */
const MESSAGE_FOLD_LENGTH = 80

export interface StoreSourceRowProps {
  source: StoreSource
  onSync: (source: StoreSource) => void
  onDelete: (source: StoreSource) => void
}

/** 应用源行:memo 隔离,操作回调保持稳定 */
export const StoreSourceRow = memo(function StoreSourceRow({
  source,
  onSync,
  onDelete,
}: StoreSourceRowProps) {
  const { toast } = useToast()
  const [expanded, setExpanded] = useState(false)
  const [copied, setCopied] = useState(false)

  const status = STATUS_META[source.status] ?? STATUS_FALLBACK
  const syncing = source.status === 'syncing'
  const message = source.message.trim()
  const foldable = message.includes('\n') || message.length > MESSAGE_FOLD_LENGTH

  const copy = useCallback(async () => {
    try {
      await copyText(source.gitUrl)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('复制失败,请手动选择复制', 'error')
    }
  }, [source.gitUrl, toast])

  return (
    <li className="px-5 py-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="truncate text-sm font-semibold text-slate-900" title={source.name}>
              {source.name}
            </h3>
            <Badge tone="slate">
              <GitBranch className="size-3" aria-hidden />
              {source.branch || '默认分支'}
            </Badge>
            {syncing ? (
              <Badge tone="blue">
                <Loader2 className="size-3 animate-spin" aria-hidden />
                {status.label}
              </Badge>
            ) : (
              <Badge tone={status.tone}>{status.label}</Badge>
            )}
          </div>
          <div className="mt-1.5 flex min-w-0 items-center gap-1.5">
            <span className="truncate font-mono text-xs text-slate-400" title={source.gitUrl}>
              {source.gitUrl}
            </span>
            <button
              type="button"
              aria-label={copied ? '已复制仓库地址' : '复制仓库地址'}
              title="复制仓库地址"
              className="shrink-0 rounded p-0.5 text-slate-400 transition-colors hover:text-slate-600 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
              onClick={() => void copy()}
            >
              {copied ? <Check className="size-3" aria-hidden /> : <Copy className="size-3" aria-hidden />}
            </button>
          </div>
          <p className="mt-1.5 text-xs text-slate-400">
            导入 {source.imported} · 跳过 {source.skipped} · 最近同步{' '}
            <span title={source.lastSyncAt ? formatDateTime(source.lastSyncAt) : undefined}>
              {source.lastSyncAt ? formatRelativeTime(source.lastSyncAt) : '—'}
            </span>
          </p>
        </div>
        <div className="flex shrink-0 gap-2">
          <Button size="sm" variant="secondary" disabled={syncing} onClick={() => onSync(source)}>
            <RefreshCw className="size-3.5" aria-hidden />
            {source.status === 'error' ? '重试同步' : '同步'}
          </Button>
          <Button size="sm" variant="danger" disabled={syncing} onClick={() => onDelete(source)}>
            <Trash2 className="size-3.5" aria-hidden />
            删除
          </Button>
        </div>
      </div>

      {/* 同步说明:失败原因 / 跳过信息,折叠展示,展开看全文 */}
      {message ? (
        <div
          className={cn(
            'mt-3 rounded-lg px-3 py-2 text-xs',
            source.status === 'error' ? 'bg-red-500/10 text-danger-ink' : 'bg-raised text-slate-500',
          )}
        >
          <p className={foldable && !expanded ? 'line-clamp-1' : 'whitespace-pre-wrap break-all'}>
            {message}
          </p>
          {foldable ? (
            <button
              type="button"
              className="mt-1 font-medium underline-offset-2 transition-colors hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
              aria-expanded={expanded}
              onClick={() => setExpanded((v) => !v)}
            >
              {expanded ? '收起' : '展开全文'}
            </button>
          ) : null}
        </div>
      ) : null}
    </li>
  )
})
