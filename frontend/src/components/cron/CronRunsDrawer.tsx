/**
 * 计划任务执行历史抽屉:
 * - GET /crons/:id/runs 最近 20 条执行记录(状态、开始时间、耗时、错误摘要)
 * - 存在运行中/等待中的记录时 3 秒轮询
 * - 每条记录可展开,用 LogViewer(SSE)看该次执行的任务日志
 */
import { useQuery } from '@tanstack/react-query'
import { ChevronDown, ChevronRight, History } from 'lucide-react'
import { useState } from 'react'
import { api } from '../../api/client'
import type { CronJob } from '../../api/cron'
import { cronApi, cronsQk } from '../../api/cron'
import type { Task } from '../../api/types'
import { formatDateTime } from '../../lib/format'
import { taskStatusMeta } from '../../lib/labels'
import { LogViewer } from '../LogViewer'
import { Badge, StatusDot } from '../ui/Badge'
import { Drawer } from '../ui/Drawer'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { SkeletonRows } from '../ui/Skeleton'

export interface CronRunsDrawerProps {
  open: boolean
  job: CronJob | null
  onClose: () => void
}

/** 执行耗时:startedAt/finishedAt 后端可为 null(尚未开始/未结束),一律显示 — */
function formatDuration(startedAt: string, finishedAt: string): string {
  if (!startedAt || !finishedAt) return '—'
  const ms = new Date(finishedAt).getTime() - new Date(startedAt).getTime()
  if (!Number.isFinite(ms) || ms < 0) return '—'
  const totalSeconds = ms / 1000
  if (totalSeconds < 60) return `${totalSeconds.toFixed(1)} 秒`
  const minutes = Math.floor(totalSeconds / 60)
  if (minutes < 60) return `${minutes} 分 ${Math.round(totalSeconds % 60)} 秒`
  const hours = Math.floor(minutes / 60)
  return `${hours} 小时 ${minutes % 60} 分`
}

interface CronRunItemProps {
  task: Task
  expanded: boolean
  onToggle: () => void
}

/** 单条执行记录:可展开头行 + 错误摘要 + 任务日志(SSE,折叠时卸载断开连接) */
function CronRunItem({ task, expanded, onToggle }: CronRunItemProps) {
  const meta = taskStatusMeta(task.status)
  return (
    <div className="rounded-lg">
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={expanded}
        aria-label={`${expanded ? '收起' : '展开'}任务 #${task.id} 的执行日志`}
        className="flex w-full items-center gap-2.5 rounded-lg px-3.5 py-3 text-left transition-colors hover:bg-slate-50 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-blue-400"
      >
        {expanded ? (
          <ChevronDown className="size-4 shrink-0 text-slate-400" aria-hidden />
        ) : (
          <ChevronRight className="size-4 shrink-0 text-slate-400" aria-hidden />
        )}
        <Badge tone={meta.tone}>
          <StatusDot tone={meta.tone} pulse={task.status === 'running'} />
          {meta.label}
        </Badge>
        <span className="shrink-0 font-mono text-xs text-slate-400">#{task.id}</span>
        <span className="ml-auto flex shrink-0 items-center gap-2 whitespace-nowrap text-xs text-slate-500">
          <span>{formatDateTime(task.startedAt || task.createdAt)}</span>
          <span aria-hidden className="text-slate-300">
            ·
          </span>
          <span>耗时 {formatDuration(task.startedAt, task.finishedAt)}</span>
        </span>
      </button>
      {task.error ? (
        <p className="truncate px-3.5 pb-2.5 text-xs text-danger-ink" title={task.error}>
          {task.error}
        </p>
      ) : null}
      {expanded ? (
        <div className=" p-3">
          <LogViewer mode="sse" url={api.taskLogsUrl(task.id)} heightClass="h-72" />
        </div>
      ) : null}
    </div>
  )
}

export function CronRunsDrawer({ open, job, onClose }: CronRunsDrawerProps) {
  // 手风琴:同时只展开一条,避免多条 SSE 连接
  const [expandedId, setExpandedId] = useState<number | null>(null)

  const runsQuery = useQuery({
    queryKey: cronsQk.runs(job?.id ?? 0),
    queryFn: () => {
      if (!job) throw new Error('未选择计划任务')
      return cronApi.listRuns(job.id)
    },
    enabled: open && job !== null,
    refetchInterval: (query) => {
      const items = query.state.data
      return items?.some((t) => t.status === 'running' || t.status === 'pending') ? 3000 : false
    },
  })

  const runs = runsQuery.data ?? []

  return (
    <Drawer
      open={open}
      title={`执行历史 · ${job?.name ?? ''}`}
      description={job ? `${job.spec} · 最近 ${runs.length} 条记录` : ''}
      onClose={onClose}
    >
      {runsQuery.isPending ? (
        <SkeletonRows rows={4} />
      ) : runsQuery.isError ? (
        <ErrorState
          message={`执行历史加载失败:${runsQuery.error instanceof Error ? runsQuery.error.message : '未知错误'}`}
          onRetry={() => void runsQuery.refetch()}
        />
      ) : runs.length === 0 ? (
        <EmptyState
          icon={History}
          title="暂无执行记录"
          description="任务按表达式触发或手动立即执行后,记录会出现在这里"
        />
      ) : (
        <div className="space-y-3">
          {runs.map((task) => (
            <CronRunItem
              key={task.id}
              task={task}
              expanded={expandedId === task.id}
              onToggle={() => setExpandedId((prev) => (prev === task.id ? null : task.id))}
            />
          ))}
        </div>
      )}
    </Drawer>
  )
}
