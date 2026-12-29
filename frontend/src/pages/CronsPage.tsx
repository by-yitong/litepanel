/**
 * 计划任务页(/crons):
 * - 主卡任务表格:名称 / 表达式 / 类型 / 上次执行(状态 + 时间)/ 下次执行 / 启用开关 / 操作
 * - 操作:立即执行(自动弹任务日志)、执行历史(抽屉)、编辑、删除(需确认)
 * - 存在 running 状态的任务时 5 秒轮询列表
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarClock, History, Pencil, Play, Plus, Trash2 } from 'lucide-react'
import { useCallback, useState } from 'react'
import type { CronJob, CronLastStatus } from '../api/cron'
import { cronApi, cronsQk } from '../api/cron'
import { CronDialog } from '../components/cron/CronDialog'
import { CronRunsDrawer } from '../components/cron/CronRunsDrawer'
import { useTaskLog } from '../components/tasks/TaskLogContext'
import { Badge, StatusDot } from '../components/ui/Badge'
import { Button, IconButton } from '../components/ui/Button'
import { Card } from '../components/ui/Card'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { DataTable } from '../components/ui/DataTable'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { SkeletonRows } from '../components/ui/Skeleton'
import { Switch } from '../components/ui/Switch'
import { useToast } from '../components/ui/Toast'
import { formatDateTime } from '../lib/format'
import type { BadgeTone } from '../components/ui/Badge'

/** 上次执行状态 → 徽章(空串 = 从未执行) */
const cronStatusMap: Record<CronLastStatus, { label: string; tone: BadgeTone }> = {
  running: { label: '运行中', tone: 'blue' },
  success: { label: '成功', tone: 'blue' },
  failed: { label: '失败', tone: 'red' },
  '': { label: '未运行', tone: 'slate' },
}

/** 任务类型 → 徽章 */
const cronTypeMap = {
  shell: { label: 'Shell', tone: 'cyan' as BadgeTone },
  url: { label: 'URL', tone: 'blue' as BadgeTone },
} as const

export default function CronsPage() {
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { toast } = useToast()

  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingJob, setEditingJob] = useState<CronJob | null>(null)
  const [runsJob, setRunsJob] = useState<CronJob | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<CronJob | null>(null)
  const [pendingToggleId, setPendingToggleId] = useState<number | null>(null)

  const cronsQuery = useQuery({
    queryKey: cronsQk.list,
    queryFn: cronApi.list,
    // 有任务执行中时 5 秒轮询,让状态与下次执行时间跟进
    refetchInterval: (query) => {
      const jobs = query.state.data
      return jobs?.some((job) => job.lastStatus === 'running') ? 5000 : false
    },
  })

  const invalidateCrons = useCallback(() => {
    // ['crons'] 前缀整树失效:列表 + 各任务执行历史
    void queryClient.invalidateQueries({ queryKey: cronsQk.list })
  }, [queryClient])

  // 启用/停用:结果由列表刷新呈现,仅失败发 toast
  const toggleMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) => cronApi.setEnabled(id, enabled),
    onMutate: ({ id }) => setPendingToggleId(id),
    onSuccess: invalidateCrons,
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingToggleId(null),
  })

  const runMutation = useMutation({
    mutationFn: (id: number) => cronApi.run(id),
    onSuccess: ({ taskId }) => {
      invalidateCrons()
      toast(`已创建任务 #${taskId}`, 'success')
      // 自动弹出任务日志,实时跟随本次执行输出
      openLog(taskId)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '执行失败', 'error'),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => cronApi.remove(id),
    onSuccess: invalidateCrons,
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const openCreate = useCallback(() => {
    setEditingJob(null)
    setDialogOpen(true)
  }, [])

  const openEdit = useCallback((job: CronJob) => {
    setEditingJob(job)
    setDialogOpen(true)
  }, [])

  const handleToggle = useCallback(
    (job: CronJob, enabled: boolean) => {
      toggleMutation.mutate({ id: job.id, enabled })
    },
    [toggleMutation],
  )

  const handleRun = useCallback(
    (job: CronJob) => {
      runMutation.mutate(job.id)
    },
    [runMutation],
  )

  const jobs = cronsQuery.data ?? []
  const runPendingId = runMutation.isPending ? runMutation.variables : null

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">计划任务</h1>
          <p className="mt-1 text-sm text-slate-500">按 cron 表达式定时执行脚本或 URL 请求 · 共 {jobs.length} 个任务</p>
        </div>
        <Button variant="primary" onClick={openCreate}>
          <Plus className="size-4" />
          新建任务
        </Button>
      </header>

      <Card className="overflow-hidden">
        {cronsQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : cronsQuery.isError ? (
          <ErrorState
            message={`计划任务加载失败:${cronsQuery.error instanceof Error ? cronsQuery.error.message : '未知错误'}`}
            onRetry={() => void cronsQuery.refetch()}
          />
        ) : jobs.length === 0 ? (
          <EmptyState
            icon={CalendarClock}
            title="暂无计划任务"
            description="创建第一个计划任务,定时执行备份、清理脚本或健康检查请求"
            action={
              <Button variant="primary" onClick={openCreate}>
                <Plus className="size-4" />
                新建任务
              </Button>
            }
          />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              data={jobs}
              rowKey={(job) => job.id}
              columns={[
                {
                  id: 'name',
                  header: '名称',
                  accessor: (job) => job.name,
                  cellClassName: 'max-w-44 truncate font-medium text-slate-900',
                  cell: (job) => <span title={job.name}>{job.name}</span>,
                },
                {
                  id: 'spec',
                  header: '表达式',
                  accessor: (job) => job.spec,
                  cellClassName: 'whitespace-nowrap font-mono text-xs text-slate-600',
                  cell: (job) => <span title={job.spec}>{job.spec}</span>,
                },
                {
                  id: 'type',
                  header: '类型',
                  accessor: (job) => job.type,
                  cell: (job) => {
                    const type = cronTypeMap[job.type] ?? { label: job.type, tone: 'slate' as BadgeTone }
                    return <Badge tone={type.tone}>{type.label}</Badge>
                  },
                },
                {
                  id: 'lastRun',
                  header: '上次执行',
                  accessor: (job) => job.lastRunAt ?? '',
                  cell: (job) => {
                    const status = cronStatusMap[job.lastStatus] ?? cronStatusMap['']
                    const running = job.lastStatus === 'running'
                    return (
                      <>
                        <Badge tone={status.tone}>
                          <StatusDot tone={status.tone} pulse={running} />
                          {status.label}
                        </Badge>
                        <p className="mt-1 whitespace-nowrap text-[11px] text-slate-400">
                          {job.lastRunAt ? formatDateTime(job.lastRunAt) : '—'}
                        </p>
                      </>
                    )
                  },
                },
                {
                  id: 'nextRunAt',
                  header: '下次执行',
                  accessor: (job) => job.nextRunAt ?? '',
                  cellClassName: 'whitespace-nowrap text-xs',
                  cell: (job) =>
                    !job.enabled ? (
                      <span className="text-slate-400">已停用</span>
                    ) : job.nextRunAt ? (
                      formatDateTime(job.nextRunAt)
                    ) : (
                      '—'
                    ),
                },
                {
                  id: 'enabled',
                  header: '启用',
                  accessor: (job) => job.enabled,
                  cell: (job) => (
                    <Switch
                      checked={job.enabled}
                      onChange={(checked) => handleToggle(job, checked)}
                      label={`${job.enabled ? '停用' : '启用'}任务 ${job.name}`}
                      disabled={pendingToggleId === job.id}
                    />
                  ),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (job) => {
                    const running = job.lastStatus === 'running'
                    return (
                      <div className="flex items-center justify-end gap-1">
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={running}
                          title={running ? '上一次执行尚未结束' : undefined}
                          loading={runPendingId === job.id}
                          onClick={() => handleRun(job)}
                        >
                          <Play className="size-3.5" />
                          执行
                        </Button>
                        <IconButton label={`查看 ${job.name} 执行历史`} onClick={() => setRunsJob(job)}>
                          <History className="size-4" />
                        </IconButton>
                        <IconButton label={`编辑 ${job.name}`} onClick={() => openEdit(job)}>
                          <Pencil className="size-4" />
                        </IconButton>
                        <IconButton label={`删除 ${job.name}`} tone="danger" onClick={() => setDeleteTarget(job)}>
                          <Trash2 className="size-4" />
                        </IconButton>
                      </div>
                    )
                  },
                },
              ]}
            />
          </div>
        )}
      </Card>

      {/* 新建/编辑 */}
      <CronDialog open={dialogOpen} job={editingJob} onClose={() => setDialogOpen(false)} />

      {/* 执行历史 */}
      <CronRunsDrawer open={runsJob !== null} job={runsJob} onClose={() => setRunsJob(null)} />

      {/* 删除确认 */}
      <ConfirmDialog
        open={deleteTarget !== null}
        title={`删除计划任务「${deleteTarget?.name ?? ''}」`}
        description="删除后不可恢复,依赖此任务的业务将受影响;历史执行记录仍会保留。"
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (deleteTarget) deleteMutation.mutate(deleteTarget.id)
          setDeleteTarget(null)
        }}
        onClose={() => setDeleteTarget(null)}
      />
    </div>
  )
}
