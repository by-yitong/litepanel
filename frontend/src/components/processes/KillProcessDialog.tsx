import { TriangleAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { KillSignal, ProcessInfo } from '../../api/processes'
import { cn, formatBytes } from '../../lib/format'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'

export interface KillProcessDialogProps {
  open: boolean
  /** 结束目标;open 为 true 时由父组件保证非空 */
  process: ProcessInfo | null
  /** 结束请求进行中:确认按钮 loading、保持开窗 */
  loading: boolean
  onConfirm: (signal: KillSignal) => void
  onClose: () => void
}

/** 信号选项:term 默认(优雅);kill 更危险,选中即出现强化警示 */
const SIGNAL_OPTIONS: ReadonlyArray<{
  value: KillSignal
  title: string
  description: string
}> = [
  {
    value: 'term',
    title: '优雅终止(SIGTERM)',
    description: '请求进程自行退出,允许其清理资源、保存数据(推荐)',
  },
  {
    value: 'kill',
    title: '强制杀死(SIGKILL)',
    description: '内核立即终止进程,进程无法清理或保存,可能丢失数据',
  },
]

/** 结束进程确认:目标进程关键信息 + 信号单选 + 固定危险警示;不做两层弹窗,危险分级靠文案区分 */
export function KillProcessDialog({ open, process, loading, onConfirm, onClose }: KillProcessDialogProps) {
  const [signal, setSignal] = useState<KillSignal>('term')

  // 每次打开重置为默认的优雅终止
  useEffect(() => {
    if (open) setSignal('term')
  }, [open])

  return (
    <Dialog
      open={open && process != null}
      title="结束进程"
      description="向目标进程发送终止信号,操作不可撤销"
      onClose={onClose}
      widthClassName="max-w-md"
    >
      {process ? (
        <div className="space-y-4">
          {/* 目标进程关键信息 */}
          <dl className="grid grid-cols-2 gap-x-4 gap-y-2.5 rounded-lg bg-slate-50/60 px-4 py-3">
            <div>
              <dt className="text-xs text-slate-500">PID</dt>
              <dd className="mt-0.5 font-mono text-sm tabular-nums text-slate-900">{process.pid}</dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500">用户</dt>
              <dd className="mt-0.5 truncate text-sm text-slate-800" title={process.user}>
                {process.user || '—'}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500">CPU</dt>
              <dd className="mt-0.5 text-sm tabular-nums text-slate-800">{process.cpuPercent.toFixed(1)}%</dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500">内存</dt>
              <dd className="mt-0.5 text-sm tabular-nums text-slate-800">
                {formatBytes(process.memory)} · {process.memPercent.toFixed(1)}%
              </dd>
            </div>
            <div className="col-span-2">
              <dt className="text-xs text-slate-500">名称</dt>
              <dd className="mt-0.5 break-all font-mono text-xs text-slate-800">{process.name}</dd>
            </div>
          </dl>

          {/* 信号单选(原生 radio:键盘可达,无额外依赖) */}
          <div role="radiogroup" aria-label="终止方式" className="space-y-2">
            {SIGNAL_OPTIONS.map((option) => {
              const selected = signal === option.value
              const danger = option.value === 'kill'
              return (
                <label
                  key={option.value}
                  className={cn(
                    'flex cursor-pointer items-start gap-3 rounded-lg border px-3.5 py-3 transition-colors',
                    'focus-within:ring-2 focus-within:ring-blue-500/40',
                    selected
                      ? danger
                        ? 'border-red-500/50 bg-red-500/10'
                        : 'border-blue-500/50 bg-blue-500/10'
                      : 'border-hairline hover:bg-raised',
                  )}
                >
                  <input
                    type="radio"
                    name="kill-signal"
                    className={cn('mt-0.5 size-4 shrink-0', danger ? 'accent-red-600' : 'accent-blue-600')}
                    checked={selected}
                    disabled={loading}
                    onChange={() => setSignal(option.value)}
                  />
                  <span className="min-w-0">
                    <span className="block text-sm font-medium text-slate-800">{option.title}</span>
                    <span className="mt-0.5 block text-xs leading-relaxed text-slate-500">
                      {option.description}
                    </span>
                  </span>
                </label>
              )
            })}
          </div>

          {/* 选择 SIGKILL 即强化警示(仅文案分级,不做两层弹窗) */}
          {signal === 'kill' ? (
            <div
              role="alert"
              className="flex items-start gap-2 rounded-lg bg-red-500/15 px-3 py-2.5 text-xs leading-relaxed text-danger-ink"
            >
              <TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
              <p>SIGKILL 立即强制终止,进程没有机会保存数据,可能导致文件损坏或服务异常,请谨慎操作。</p>
            </div>
          ) : null}

          {/* 固定危险警示 */}
          <div
            role="alert"
            className="flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2.5 text-xs leading-relaxed text-danger-ink"
          >
            <TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
            <p>结束系统关键进程可能导致服务不可用,请确认目标进程。</p>
          </div>

          <div className="flex justify-end gap-2 pt-1">
            <Button variant="secondary" onClick={onClose} disabled={loading}>
              取消
            </Button>
            <Button variant="danger" loading={loading} onClick={() => onConfirm(signal)}>
              {signal === 'kill' ? '强制杀死' : '确认终止'}
            </Button>
          </div>
        </div>
      ) : null}
    </Dialog>
  )
}
