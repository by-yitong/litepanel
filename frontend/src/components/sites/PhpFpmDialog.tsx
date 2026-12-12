import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Play, RotateCw, ScrollText, Server, Square } from 'lucide-react'
import { useState } from 'react'
import { api, qk } from '../../api/client'
import type { PHPFPMOperation, PHPFPMStatus, PhpFpmLogType } from '../../api/types'
import type { StatusMeta } from '../../lib/labels'
import { cn } from '../../lib/format'
import { LogViewer } from '../LogViewer'
import { Badge, StatusDot } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { Spinner } from '../ui/Spinner'
import { useToast } from '../ui/Toast'

/** 单实例状态 → 徽章(与 Caddy 状态语义一致) */
export function phpFpmStateMeta(status: PHPFPMStatus | undefined): StatusMeta {
  if (!status?.installed) return { label: '未安装', tone: 'slate' }
  return status.running ? { label: '运行中', tone: 'emerald' } : { label: '已停止', tone: 'slate' }
}

export interface PhpFpmDialogProps {
  open: boolean
  onClose: () => void
}

const LOG_TAIL = 200

const LOG_SEGMENTS: ReadonlyArray<{ value: PhpFpmLogType; label: string }> = [
  { value: 'main', label: '主日志' },
  { value: 'slow', label: '慢日志' },
]

/**
 * PHP-FPM 多实例弹窗:每个版本一行卡片(版本、运行状态徽章、监听地址、二进制/配置路径),
 * 行内 启动/停止/重启(operate 携带该版本)与日志查看(main/slow 切换,同一时刻仅展开一个版本)。
 */
export function PhpFpmDialog({ open, onClose }: PhpFpmDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [pendingKey, setPendingKey] = useState<string | null>(null)
  // 日志展开:切换版本/类型即重挂载 LogViewer(key),断开旧 SSE 连接
  const [logsVersion, setLogsVersion] = useState<string | null>(null)
  const [logType, setLogType] = useState<PhpFpmLogType>('main')

  const statusQuery = useQuery({
    queryKey: qk.phpFpmStatus,
    queryFn: api.phpFpmStatus,
    enabled: open,
  })

  const opMutation = useMutation({
    mutationFn: (payload: { version: string; operation: PHPFPMOperation }) =>
      api.phpFpmOperate(payload),
    onMutate: ({ version, operation }) => setPendingKey(`${version}:${operation}`),
    onSuccess: () => {
      // 启停结果由状态徽章呈现,不发成功 toast;弹窗保持打开
      void queryClient.invalidateQueries({ queryKey: qk.phpFpmStatus })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingKey(null),
  })

  const instances = statusQuery.data ?? []

  return (
    <Dialog
      open={open}
      title="PHP-FPM 服务"
      description="每个 PHP 版本运行独立的 php-fpm 实例,PHP 站点按所选版本转发"
      onClose={onClose}
      widthClassName="max-w-xl"
    >
      <div className="space-y-3">
        {statusQuery.isPending ? (
          <div className="flex items-center justify-center py-8">
            <Spinner label="正在获取 php-fpm 实例列表" />
          </div>
        ) : statusQuery.isError ? (
          <ErrorState
            message={`实例列表加载失败:${
              statusQuery.error instanceof Error ? statusQuery.error.message : '未知错误'
            }`}
            onRetry={() => void statusQuery.refetch()}
          />
        ) : instances.length === 0 ? (
          <EmptyState
            icon={Server}
            title="暂无 php-fpm 实例"
            description="请先到「运行环境」页安装 PHP,安装后即可在此管理对应版本的实例"
          />
        ) : (
          <ul className="space-y-3">
            {instances.map((inst) => {
              const running = inst.running === true
              const installed = inst.installed === true
              const state = phpFpmStateMeta(inst)
              const logsOpen = logsVersion === inst.version
              const opDisabled = !installed
              return (
                <li key={inst.version} className="rounded-lg border border-hairline p-3.5">
                  <div className="flex flex-wrap items-start justify-between gap-x-3 gap-y-2">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-mono text-sm font-medium text-slate-900">
                          PHP {inst.version}
                        </span>
                        <Badge tone={state.tone}>
                          <StatusDot tone={state.tone} pulse={running} />
                          {state.label}
                        </Badge>
                      </div>
                      <p className="mt-1.5 font-mono text-xs text-slate-500">
                        <span className="text-slate-400">监听:</span>
                        {inst.listenAddr || '—'}
                      </p>
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={opDisabled || running}
                        loading={pendingKey === `${inst.version}:start`}
                        onClick={() =>
                          opMutation.mutate({ version: inst.version, operation: 'start' })
                        }
                      >
                        <Play className="size-3.5" />
                        启动
                      </Button>
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={opDisabled || !running}
                        loading={pendingKey === `${inst.version}:stop`}
                        onClick={() =>
                          opMutation.mutate({ version: inst.version, operation: 'stop' })
                        }
                      >
                        <Square className="size-3.5" />
                        停止
                      </Button>
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={opDisabled || !running}
                        loading={pendingKey === `${inst.version}:restart`}
                        onClick={() =>
                          opMutation.mutate({ version: inst.version, operation: 'restart' })
                        }
                      >
                        <RotateCw className="size-3.5" />
                        重启
                      </Button>
                      <Button
                        size="sm"
                        variant="secondary"
                        aria-expanded={logsOpen}
                        onClick={() => {
                          setLogsVersion(logsOpen ? null : inst.version)
                          setLogType('main')
                        }}
                      >
                        <ScrollText className="size-3.5" />
                        日志
                      </Button>
                    </div>
                  </div>
                  <div className="mt-1.5 space-y-0.5">
                    <p className="truncate font-mono text-xs text-slate-500" title={inst.binaryPath}>
                      <span className="text-slate-400">二进制:</span>
                      {inst.binaryPath || '—'}
                    </p>
                    <p className="truncate font-mono text-xs text-slate-500" title={inst.configPath}>
                      <span className="text-slate-400">配置:</span>
                      {inst.configPath || '—'}
                    </p>
                  </div>
                  {logsOpen ? (
                    <div className="mt-3 space-y-2 border-t border-hairline pt-3">
                      <div
                        className="flex items-center gap-1.5"
                        role="tablist"
                        aria-label={`PHP ${inst.version} 日志类型`}
                      >
                        {LOG_SEGMENTS.map(({ value, label }) => {
                          const active = value === logType
                          return (
                            <button
                              key={value}
                              type="button"
                              role="tab"
                              aria-selected={active}
                              onClick={() => setLogType(value)}
                              className={cn(
                                'inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors',
                                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                                active
                                  ? 'bg-blue-600 text-white'
                                  : 'bg-raised text-slate-600 hover:text-slate-800',
                              )}
                            >
                              {label}
                            </button>
                          )
                        })}
                      </div>
                      <LogViewer
                        key={`${inst.version}:${logType}`}
                        mode="sse"
                        url={api.phpFpmLogsUrl(inst.version, LOG_TAIL, 1, logType)}
                        heightClass="h-64"
                      />
                      <p className="text-xs text-slate-400">
                        {logType === 'main'
                          ? `主日志为该版本 error_log 输出,展示最近 ${LOG_TAIL} 行`
                          : `慢日志记录执行超过 3 秒的请求,展示最近 ${LOG_TAIL} 行`}
                      </p>
                    </div>
                  ) : null}
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </Dialog>
  )
}
