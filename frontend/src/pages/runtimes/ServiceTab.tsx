/**
 * PHP 管理弹窗 · 服务 tab:该版本 php-fpm 实例的状态展示 + 启动/停止/重启。
 * 状态与操作复用站点模块的 phpFpmStatus / phpFpmOperate 契约与查询键(qk.phpFpmStatus,
 * v2 起返回实例数组,此处按 runtime version 的前两段筛出本版本实例),
 * 操作结果由状态徽章呈现(与 PhpFpmDialog 一致,不发成功 toast),无轮询、手动刷新。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Play, RefreshCw, RotateCw, Square } from 'lucide-react'
import { useState } from 'react'
import { api, qk } from '../../api/client'
import type { PHPFPMOperation } from '../../api/types'
import { phpFpmStateMeta } from '../../components/sites/PhpFpmDialog'
import { Badge, StatusDot } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { ErrorState } from '../../components/ui/ErrorState'
import { Spinner } from '../../components/ui/Spinner'
import { useToast } from '../../components/ui/Toast'
import { phpMinorVersion } from '../../lib/format'

export interface ServiceTabProps {
  runtimeId: number
  /** 当前受管 PHP 版本(用于面板标题,如 8.2.31) */
  version: string
}

export function ServiceTab({ runtimeId, version }: ServiceTabProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [pendingOp, setPendingOp] = useState<PHPFPMOperation | null>(null)
  // 多实例按 minor 区分:runtime 8.2.31 → 实例 8.2
  const minor = phpMinorVersion(version)

  const statusQuery = useQuery({
    queryKey: qk.phpFpmStatus,
    queryFn: api.phpFpmStatus,
    enabled: runtimeId > 0,
    select: (instances) => instances.find((inst) => inst.version === minor),
  })

  const opMutation = useMutation({
    mutationFn: (operation: PHPFPMOperation) =>
      api.phpFpmOperate({ version: minor, operation }),
    onMutate: (operation) => setPendingOp(operation),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.phpFpmStatus })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingOp(null),
  })

  const status = statusQuery.data
  const installed = status?.installed === true
  const running = status?.running === true
  const state = phpFpmStateMeta(status)

  return (
    <section className="rounded-lg border border-hairline p-4">
      <header className="mb-4 flex items-center justify-between gap-3">
        <div>
          <h3 className="text-sm font-semibold text-slate-900">php-fpm 服务</h3>
          <p className="mt-0.5 text-xs text-slate-500">PHP 站点由 Caddy 转发至 php-fpm 解析执行</p>
        </div>
        <Button
          size="sm"
          variant="ghost"
          onClick={() => void statusQuery.refetch()}
          disabled={statusQuery.isPending}
          loading={statusQuery.isPending}
        >
          <RefreshCw className="size-3.5" />
          刷新
        </Button>
      </header>

      {statusQuery.isPending ? (
        <div className="flex items-center justify-center py-8">
          <Spinner label="正在获取 php-fpm 状态" />
        </div>
      ) : statusQuery.isError ? (
        <ErrorState
          message={`php-fpm 状态加载失败:${statusQuery.error instanceof Error ? statusQuery.error.message : '未知错误'}`}
          onRetry={() => void statusQuery.refetch()}
        />
      ) : (
        <div className="space-y-4">
          <dl className="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-3">
            <div>
              <dt className="text-xs text-slate-500">运行状态</dt>
              <dd className="mt-1">
                <Badge tone={state.tone}>
                  <StatusDot tone={state.tone} pulse={running} />
                  {state.label}
                </Badge>
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500">fpm 版本</dt>
              <dd className="mt-1 font-mono text-xs text-slate-700">
                {status?.version || minor}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500">监听地址</dt>
              <dd className="mt-1 font-mono text-xs text-slate-700">{status?.listenAddr || '—'}</dd>
            </div>
          </dl>
          <div className="space-y-1.5">
            <p className="truncate font-mono text-xs text-slate-500" title={status?.binaryPath}>
              <span className="text-slate-400">二进制:</span>
              {status?.binaryPath || '—'}
            </p>
            <p className="truncate font-mono text-xs text-slate-500" title={status?.configPath}>
              <span className="text-slate-400">配置:</span>
              {status?.configPath || '—'}
            </p>
          </div>
          <div className="flex flex-wrap gap-2 pt-1">
            <Button
              size="sm"
              variant="secondary"
              disabled={!installed || running}
              loading={pendingOp === 'start'}
              onClick={() => opMutation.mutate('start')}
            >
              <Play className="size-3.5" />
              启动
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={!installed || !running}
              loading={pendingOp === 'stop'}
              onClick={() => opMutation.mutate('stop')}
            >
              <Square className="size-3.5" />
              停止
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={!installed || !running}
              loading={pendingOp === 'restart'}
              onClick={() => opMutation.mutate('restart')}
            >
              <RotateCw className="size-3.5" />
              重启
            </Button>
          </div>
          <p className="rounded-lg bg-blue-500/10 px-3 py-2 text-xs leading-relaxed text-accent-ink-hi">
            每个 PHP 版本运行独立的 php-fpm 实例;本页状态与操作仅影响 PHP {minor}
            的实例,ini / FPM 配置修改同样只作用于该版本。
          </p>
        </div>
      )}
    </section>
  )
}
