import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Play, RotateCw, ScrollText, Square } from 'lucide-react'
import { useState } from 'react'
import { api, qk } from '../../api/client'
import type { PHPFPMOperation, PHPFPMStatus } from '../../api/types'
import type { StatusMeta } from '../../lib/labels'
import { Badge, StatusDot } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { useToast } from '../ui/Toast'

/** PHP-FPM 状态 → 徽章(与 Caddy 状态语义一致) */
export function phpFpmStateMeta(status: PHPFPMStatus | undefined): StatusMeta {
  if (!status?.installed) return { label: '未安装', tone: 'slate' }
  return status.running ? { label: '运行中', tone: 'emerald' } : { label: '已停止', tone: 'slate' }
}

export interface PhpFpmDialogProps {
  open: boolean
  /** 页面轮询的 php-fpm 状态(未就绪时为 undefined,字段以 — 占位) */
  status: PHPFPMStatus | undefined
  onClose: () => void
  /** 打开运行日志抽屉(弹窗自行关闭) */
  onOpenLogs: () => void
}

/** PHP-FPM 服务弹窗:状态展示与启停/重启操作(结构照 Caddy 服务弹窗) */
export function PhpFpmDialog({ open, status, onClose, onOpenLogs }: PhpFpmDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [pendingOp, setPendingOp] = useState<PHPFPMOperation | null>(null)

  const opMutation = useMutation({
    mutationFn: (operation: PHPFPMOperation) => api.phpFpmOperate(operation),
    onMutate: (operation) => setPendingOp(operation),
    onSuccess: () => {
      // 启停结果由状态徽章呈现,不发成功 toast;弹窗保持打开
      void queryClient.invalidateQueries({ queryKey: qk.phpFpmStatus })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingOp(null),
  })

  const running = status?.running === true
  const state = phpFpmStateMeta(status)

  return (
    <Dialog
      open={open}
      title="PHP-FPM 服务"
      description="PHP 站点由 Caddy 转发至 PHP-FPM 解析执行"
      onClose={onClose}
      widthClassName="max-w-xl"
    >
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
            <dt className="text-xs text-slate-500">版本</dt>
            <dd className="mt-1 font-mono text-xs text-slate-700">{status?.version || '—'}</dd>
          </div>
          <div>
            <dt className="text-xs text-slate-500">监听地址</dt>
            <dd className="mt-1 font-mono text-xs text-slate-700">{status?.listenAddr || '—'}</dd>
          </div>
        </dl>
        <div className="space-y-1.5 pt-3">
          <p className="truncate font-mono text-xs text-slate-500" title={status?.binaryPath}>
            <span className="text-slate-400">二进制:</span>
            {status?.binaryPath || '—'}
          </p>
          <p className="truncate font-mono text-xs text-slate-500" title={status?.configPath}>
            <span className="text-slate-400">配置:</span>
            {status?.configPath || '—'}
          </p>
        </div>
        <div className="flex flex-wrap gap-2 pt-3">
          <Button
            size="sm"
            variant="secondary"
            disabled={running}
            loading={pendingOp === 'start'}
            onClick={() => opMutation.mutate('start')}
          >
            <Play className="size-3.5" />
            启动
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={!running}
            loading={pendingOp === 'stop'}
            onClick={() => opMutation.mutate('stop')}
          >
            <Square className="size-3.5" />
            停止
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={!running}
            loading={pendingOp === 'restart'}
            onClick={() => opMutation.mutate('restart')}
          >
            <RotateCw className="size-3.5" />
            重启
          </Button>
          <Button size="sm" variant="secondary" onClick={onOpenLogs}>
            <ScrollText className="size-3.5" />
            运行日志
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
