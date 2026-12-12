import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ScrollText } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, qk } from '../../api/client'
import type { CaddyInstallVariant } from '../../api/types'
import { cn } from '../../lib/format'
import { LogViewer } from '../LogViewer'
import { Badge, StatusDot } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Skeleton } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { taskStatusMeta } from '../../lib/labels'

export type CaddyInstallDialogMode = 'select' | 'log'

export interface CaddyInstallDialogProps {
  open: boolean
  /** select=选择版本发起安装;log=查看/回放安装任务日志(既有行为) */
  mode: CaddyInstallDialogMode
  /** 已知任务 id(点击安装后立即打开);null 时自动查找最近一条组件安装任务 */
  taskId: number | null
  /** true:只读回放已完成任务(tail=500, follow=0);false:实时跟随(follow=1) */
  replay: boolean
  /** select 模式:安装任务创建成功后回调(父组件切到 log 模式实时跟随) */
  onInstalled: (taskId: number) => void
  onClose: () => void
}

/** 可安装的 Caddy 版本二选一(契约:POST /websites/install body.variant) */
const VARIANT_OPTIONS: ReadonlyArray<{
  value: CaddyInstallVariant
  title: string
  description: string
  sub: string
}> = [
  {
    value: 'standard',
    title: '原版',
    description: '官方 Caddy,轻量标准',
    sub: '适合纯建站/反代,不需要 WAF',
  },
  {
    value: 'waf',
    title: 'WAF 版',
    description: '内置 WAF 引擎(OWASP CRS 规则集)',
    sub: '含 SQL 注入/XSS 等攻击防护,体积更大(~56MB),可在 WAF 页集中管理',
  },
]

/**
 * Caddy 安装弹窗:
 * - select 模式:版本二选一(整卡可点选,默认不选中),「安装」带 variant 创建任务
 * - log 模式:任务状态轮询 + SSE 日志流;关闭不取消任务(既有行为)
 */
export function CaddyInstallDialog({ open, mode, taskId, replay, onInstalled, onClose }: CaddyInstallDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  // select 模式:选中的安装版本;默认不选中,未选中时「安装」禁用
  const [variant, setVariant] = useState<CaddyInstallVariant | null>(null)

  // 每次打开重置为默认不选中
  useEffect(() => {
    if (open) setVariant(null)
  }, [open])

  const installMutation = useMutation({
    mutationFn: (v: CaddyInstallVariant) => api.installCaddy(v),
    onSuccess: (result) => {
      toast('Caddy 安装任务已创建', 'success')
      // 实时跟随任务进度:通知父组件切到 log 模式(关闭对话框 + 任务跟随逻辑照旧)
      void queryClient.invalidateQueries({ queryKey: qk.caddyStatus })
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
      onInstalled(result.taskId)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '安装任务创建失败', 'error'),
  })

  // 未指定任务 id 时,回放最近一条组件安装任务(log 模式)
  const latestQuery = useQuery({
    queryKey: qk.tasks({ type: 'component_install', page: 1, pageSize: 10 }),
    queryFn: () => api.tasks({ type: 'component_install', page: 1, pageSize: 10 }),
    enabled: open && mode === 'log' && taskId === null,
    select: (page) => page.items[0] ?? null,
  })

  const activeTaskId = taskId ?? latestQuery.data?.id ?? null

  const taskQuery = useQuery({
    queryKey: ['tasks', 'detail', activeTaskId],
    queryFn: () => api.task(activeTaskId as number),
    enabled: open && mode === 'log' && activeTaskId !== null,
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === 'pending' || status === 'running' ? 3000 : false
    },
  })

  const task = taskQuery.data
  const meta = task ? taskStatusMeta(task.status) : null

  // 任务到达终态后刷新 Caddy 状态与任务列表(版本徽章/进行中标记随之更新)
  useEffect(() => {
    if (!open) return
    if (task?.status === 'success' || task?.status === 'failed') {
      void queryClient.invalidateQueries({ queryKey: qk.caddyStatus })
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
    }
  }, [open, task?.status, queryClient])

  const resolving = mode === 'log' && taskId === null && latestQuery.isPending
  const logUrl =
    mode === 'log' && activeTaskId !== null ? api.taskLogsUrl(activeTaskId, replay ? 500 : 200, replay ? 0 : 1) : null

  return (
    <Dialog
      open={open}
      title="Caddy 安装"
      description={
        mode === 'select'
          ? '选择要安装的 Caddy 版本,安装任务在后台执行'
          : replay
            ? '回放最近一次 Caddy 安装任务的日志'
            : '实时输出安装任务日志,完成后状态自动更新'
      }
      onClose={onClose}
      widthClassName={mode === 'select' ? 'max-w-md' : 'max-w-2xl'}
    >
      {mode === 'select' ? (
        <div className="space-y-3">
          {/* 版本二选一(原生 radio:键盘可达,无额外依赖);整卡可点选,选中态蓝描边/浅蓝底 */}
          <div role="radiogroup" aria-label="Caddy 版本" className="space-y-2">
            {VARIANT_OPTIONS.map((option) => {
              const selected = variant === option.value
              return (
                <label
                  key={option.value}
                  className={cn(
                    'flex cursor-pointer items-start gap-3 rounded-lg border px-3.5 py-3 transition-colors',
                    'focus-within:ring-2 focus-within:ring-blue-500/40',
                    selected ? 'border-blue-500/50 bg-blue-500/10' : 'border-hairline hover:bg-raised',
                  )}
                >
                  <input
                    type="radio"
                    name="caddy-install-variant"
                    className="mt-0.5 size-4 shrink-0 accent-blue-600"
                    checked={selected}
                    disabled={installMutation.isPending}
                    onChange={() => setVariant(option.value)}
                  />
                  <span className="min-w-0">
                    <span className="block text-sm font-medium text-slate-800">{option.title}</span>
                    <span className="mt-0.5 block text-xs leading-relaxed text-slate-500">{option.description}</span>
                    <span className="mt-0.5 block text-xs leading-relaxed text-slate-400">{option.sub}</span>
                  </span>
                </label>
              )
            })}
          </div>

          <p className="text-xs text-slate-400">WAF 版由 LitePanel 发行仓库提供,与官方版同为 v2.11.7</p>

          <div className="flex justify-end gap-2 pt-1">
            <Button variant="secondary" disabled={installMutation.isPending} onClick={onClose}>
              取消
            </Button>
            <Button
              variant="primary"
              disabled={variant === null}
              loading={installMutation.isPending}
              onClick={() => {
                if (variant !== null) installMutation.mutate(variant)
              }}
            >
              安装
            </Button>
          </div>
        </div>
      ) : resolving ? (
        <div className="space-y-3">
          <Skeleton className="h-9 w-full" />
          <Skeleton className="h-64 w-full" />
        </div>
      ) : activeTaskId === null ? (
        <EmptyState
          icon={ScrollText}
          title="暂无安装日志"
          description="未找到 Caddy 安装任务记录(可能在本面板接入前已安装)"
        />
      ) : (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="truncate text-sm font-medium text-slate-800" title={task?.name}>
                {task?.name ?? 'Caddy 安装任务'}
              </p>
              <p className="mt-0.5 text-xs text-slate-400">#{activeTaskId}</p>
            </div>
            {meta ? (
              <Badge tone={meta.tone}>
                <StatusDot tone={meta.tone} pulse={task?.status === 'running'} />
                {meta.label}
              </Badge>
            ) : null}
          </div>

          {task?.status === 'failed' && task.error ? (
            <div role="alert" className="rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink">
              安装失败:{task.error}
            </div>
          ) : null}

          {/* 回放(follow=0)后端返回 text/plain,须走 fetch 文本模式;实时跟随才是 SSE */}
          {logUrl ? <LogViewer mode={replay ? 'text' : 'sse'} url={logUrl} heightClass="h-80" /> : null}

          <p className="text-xs text-slate-400">关闭弹窗不会取消安装任务,可随时重新打开查看进度</p>
        </div>
      )}
    </Dialog>
  )
}
