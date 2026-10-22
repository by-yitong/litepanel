import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ScrollText } from 'lucide-react'
import { useEffect } from 'react'
import { api, qk } from '../../api/client'
import { LogViewer } from '../LogViewer'
import { Badge, StatusDot } from '../ui/Badge'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Skeleton } from '../ui/Skeleton'
import { taskStatusMeta } from '../../lib/labels'

export interface CaddyInstallDialogProps {
  open: boolean
  /** 已知任务 id(点击安装后立即打开);null 时自动查找最近一条组件安装任务 */
  taskId: number | null
  /** true:只读回放已完成任务(tail=500, follow=0);false:实时跟随(follow=1) */
  replay: boolean
  onClose: () => void
}

/** Caddy 安装日志弹窗:任务状态轮询 + SSE 日志流;关闭不取消任务 */
export function CaddyInstallDialog({ open, taskId, replay, onClose }: CaddyInstallDialogProps) {
  const queryClient = useQueryClient()

  // 未指定任务 id 时,回放最近一条组件安装任务
  const latestQuery = useQuery({
    queryKey: qk.tasks({ type: 'component_install', page: 1, pageSize: 10 }),
    queryFn: () => api.tasks({ type: 'component_install', page: 1, pageSize: 10 }),
    enabled: open && taskId === null,
    select: (page) => page.items[0] ?? null,
  })

  const activeTaskId = taskId ?? latestQuery.data?.id ?? null

  const taskQuery = useQuery({
    queryKey: ['tasks', 'detail', activeTaskId],
    queryFn: () => api.task(activeTaskId as number),
    enabled: open && activeTaskId !== null,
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

  const resolving = taskId === null && latestQuery.isPending
  const logUrl = activeTaskId !== null ? api.taskLogsUrl(activeTaskId, replay ? 500 : 200, replay ? 0 : 1) : null

  return (
    <Dialog
      open={open}
      title="Caddy 安装"
      description={replay ? '回放最近一次 Caddy 安装任务的日志' : '实时输出安装任务日志,完成后状态自动更新'}
      onClose={onClose}
      widthClassName="max-w-2xl"
    >
      {resolving ? (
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
