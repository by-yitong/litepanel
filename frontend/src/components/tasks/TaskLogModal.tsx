/**
 * 任务日志弹窗(全局唯一实例,经 TaskLogContext 挂载):
 * - 详情(GET /tasks/:id)与日志(GET /tasks/:id/logs)在 pending/running 时每 2s 轮询,终态停
 * - 终态翻转时补拉一次日志,保证末尾输出不丢
 * - 日志 <pre> 跟随滚底(用户上滚即暂停跟随)
 */
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { api, apiText } from '../../api/client'
import { formatDateTime } from '../../lib/format'
import { taskStatusMeta, taskTypeLabel } from '../../lib/labels'
import { Badge, StatusDot } from '../ui/Badge'
import { Dialog } from '../ui/Dialog'
import { ErrorState } from '../ui/ErrorState'
import { Skeleton } from '../ui/Skeleton'

export interface TaskLogModalProps {
  taskId: number | null
  onClose: () => void
}

export function TaskLogModal({ taskId, onClose }: TaskLogModalProps) {
  const queryClient = useQueryClient()
  const enabled = taskId !== null

  const taskQuery = useQuery({
    queryKey: ['tasks', 'detail', taskId],
    queryFn: () => api.task(taskId as number),
    enabled,
    staleTime: 0,
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === 'pending' || status === 'queued' || status === 'running' ? 2000 : false
    },
  })

  const task = taskQuery.data
  const active = task?.status === 'pending' || task?.status === 'queued' || task?.status === 'running'

  const logsQuery = useQuery({
    queryKey: ['tasks', 'logs', taskId],
    queryFn: () => apiText(api.taskLogsUrl(taskId as number, 500, 0)),
    enabled,
    staleTime: 0,
    // 任务进行中随详情同频轮询;终态由下方 effect 补最后一次拉取
    refetchInterval: () => (active ? 2000 : false),
  })

  useEffect(() => {
    if (taskId === null || active || taskQuery.isPending) return
    void queryClient.invalidateQueries({ queryKey: ['tasks', 'logs', taskId] })
    // eslint-disable-next-line react-hooks/exhaustive-deps -- 仅在「进行中 → 终态」翻转时补拉一次
  }, [active])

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
  }, [logsQuery.data])

  const meta = task ? taskStatusMeta(task.status) : null

  return (
    <Dialog
      open={taskId !== null}
      title={task?.name ?? (taskId !== null ? `任务 #${taskId}` : '任务日志')}
      description={task ? `${taskTypeLabel(task.type)} · #${task.id}` : undefined}
      onClose={onClose}
      widthClassName="max-w-2xl"
    >
      {taskQuery.isPending ? (
        <div className="space-y-3">
          <Skeleton className="h-8 w-48" />
          <Skeleton className="h-80 w-full" />
        </div>
      ) : taskQuery.isError ? (
        <ErrorState
          message={`任务加载失败:${taskQuery.error instanceof Error ? taskQuery.error.message : '未知错误'}`}
          onRetry={() => void taskQuery.refetch()}
        />
      ) : task ? (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            {meta ? (
              <Badge tone={meta.tone}>
                <StatusDot tone={meta.tone} pulse={task.status === 'running'} />
                {meta.label}
              </Badge>
            ) : null}
            <dl className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-slate-500">
              <div>
                <dt className="inline">创建 </dt>
                <dd className="inline font-mono">{formatDateTime(task.createdAt)}</dd>
              </div>
              {task.startedAt ? (
                <div>
                  <dt className="inline">开始 </dt>
                  <dd className="inline font-mono">{formatDateTime(task.startedAt)}</dd>
                </div>
              ) : null}
              {task.finishedAt ? (
                <div>
                  <dt className="inline">结束 </dt>
                  <dd className="inline font-mono">{formatDateTime(task.finishedAt)}</dd>
                </div>
              ) : null}
            </dl>
          </div>

          {task.status === 'failed' && task.error ? (
            <div role="alert" className="rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink">
              {task.error}
            </div>
          ) : null}

          <div
            ref={boxRef}
            onScroll={handleScroll}
            aria-label="任务日志"
            className="lp-scroll h-80 overflow-y-auto rounded-lg bg-black/40 px-4 py-3"
          >
            {logsQuery.isPending ? (
              <p className="font-mono text-xs text-slate-500">日志加载中…</p>
            ) : logsQuery.isError ? (
              <p className="font-mono text-xs text-danger-ink">
                {logsQuery.error instanceof Error ? logsQuery.error.message : '日志获取失败'}
              </p>
            ) : (logsQuery.data ?? '').trim() === '' ? (
              <div className="flex h-full flex-col items-center justify-center text-slate-500">
                <p className="font-sans text-xs">{active ? '暂无输出,任务执行中…' : '暂无日志'}</p>
              </div>
            ) : (
              <pre className="whitespace-pre-wrap break-all font-mono text-xs leading-relaxed text-slate-200">
                {logsQuery.data}
              </pre>
            )}
          </div>

        </div>
      ) : null}
    </Dialog>
  )
}
