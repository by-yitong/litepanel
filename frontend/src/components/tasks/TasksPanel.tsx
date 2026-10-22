/**
 * 任务列表面板(由原 /tasks 页抽出演进,供 TasksModal 使用):
 * - 状态/类型筛选 + 分页表格,5s 自动刷新
 * - 行点击 → 打开全局 TaskLogModal;pending/running 行提供取消操作
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ListTodo, XCircle } from 'lucide-react'
import { useState } from 'react'
import { api, qk } from '../../api/client'
import { useMe } from '../../hooks/useMe'
import { formatDateTime } from '../../lib/format'
import { taskStatusMeta, taskTypeLabel } from '../../lib/labels'
import { Badge, StatusDot } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { Pagination } from '../ui/Pagination'
import { Select } from '../ui/Select'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { useTaskLog } from './TaskLogContext'

const PAGE_SIZE = 20

const STATUS_FILTERS = [
  { value: '', label: '全部状态' },
  { value: 'pending', label: '等待中' },
  { value: 'running', label: '运行中' },
  { value: 'success', label: '已完成' },
  { value: 'failed', label: '失败' },
  { value: 'canceled', label: '已取消' },
] as const

const TYPE_FILTERS = [
  { value: '', label: '全部类型' },
  { value: 'app_install', label: '应用安装' },
  { value: 'app_uninstall', label: '应用卸载' },
  { value: 'sysapp_install', label: '系统软件安装' },
  { value: 'sysapp_uninstall', label: '系统软件卸载' },
  { value: 'runtime_install', label: '运行环境安装' },
  { value: 'runtime_uninstall', label: '运行环境卸载' },
  { value: 'dependency', label: '依赖安装' },
] as const

export function TasksPanel() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { isAdmin } = useMe()
  const { openLog } = useTaskLog()

  const [status, setStatus] = useState('')
  const [type, setType] = useState('')
  const [page, setPage] = useState(1)

  const tasksQuery = useQuery({
    queryKey: qk.tasks({ status, type, page, pageSize: PAGE_SIZE }),
    queryFn: () => api.tasks({ status, type, page, pageSize: PAGE_SIZE }),
    // 弹窗打开期间 5s 自动刷新,运行中任务的状态徽标随之更新
    refetchInterval: 5000,
  })

  const cancelMutation = useMutation({
    mutationFn: (id: number) => api.cancelTask(id),
    onSuccess: (task) => {
      toast(`任务「${task.name}」已请求取消`, 'success')
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '取消失败', 'error'),
  })

  const taskPage = tasksQuery.data
  const tasks = taskPage?.items ?? []
  const hasFilter = status !== '' || type !== ''

  return (
    <div className="space-y-3">
      {/* 筛选 */}
      <div className="flex flex-wrap items-center gap-2">
        <Select
          className="w-36"
          ariaLabel="状态筛选"
          value={status}
          onChange={(v) => {
            setStatus(v)
            setPage(1)
          }}
        >
          {STATUS_FILTERS.map((f) => (
            <option key={f.value} value={f.value}>
              {f.label}
            </option>
          ))}
        </Select>
        <Select
          className="w-40"
          ariaLabel="类型筛选"
          value={type}
          onChange={(v) => {
            setType(v)
            setPage(1)
          }}
        >
          {TYPE_FILTERS.map((f) => (
            <option key={f.value} value={f.value}>
              {f.label}
            </option>
          ))}
        </Select>
      </div>

      {/* 列表 */}
      {tasksQuery.isPending ? (
        <SkeletonRows rows={6} />
      ) : tasksQuery.isError ? (
        <ErrorState
          message={`任务列表加载失败:${tasksQuery.error instanceof Error ? tasksQuery.error.message : '未知错误'}`}
          onRetry={() => void tasksQuery.refetch()}
        />
      ) : tasks.length === 0 ? (
        <EmptyState
          icon={ListTodo}
          title={hasFilter ? '没有符合条件的任务' : '暂无任务'}
          description={hasFilter ? '试试调整筛选条件' : '应用的安装、卸载与运行环境的变更会在这里生成任务'}
        />
      ) : (
        <>
          <div className="overflow-x-auto rounded-lg">
            <table className="lp-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>类型</th>
                  {isAdmin ? <th>发起人</th> : null}
                  <th>状态</th>
                  <th>创建时间</th>
                  <th className="text-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {tasks.map((task) => {
                  const meta = taskStatusMeta(task.status)
                  const cancellable = task.status === 'pending' || task.status === 'running'
                  return (
                    <tr
                      key={task.id}
                      onClick={() => openLog(task.id)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          // 焦点在行内按钮(如「取消」)时交给按钮自身处理
                          if (e.target !== e.currentTarget) return
                          e.preventDefault()
                          openLog(task.id)
                        }
                      }}
                      tabIndex={0}
                      aria-label={`查看任务 ${task.name} 日志`}
                      className="cursor-pointer transition-colors hover:bg-slate-50 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-blue-400"
                    >
                      <td className="max-w-64 truncate font-medium text-slate-900" title={task.name}>
                        {task.name}
                      </td>
                      <td className="whitespace-nowrap">{taskTypeLabel(task.type)}</td>
                      {isAdmin ? <td className="whitespace-nowrap text-xs">{task.username || '—'}</td> : null}
                      <td>
                        <Badge tone={meta.tone}>
                          <StatusDot tone={meta.tone} pulse={task.status === 'running'} />
                          {meta.label}
                        </Badge>
                      </td>
                      <td className="whitespace-nowrap text-xs">{formatDateTime(task.createdAt)}</td>
                      <td onClick={(e) => e.stopPropagation()}>
                        {cancellable ? (
                          <div className="flex justify-end">
                            <Button
                              size="sm"
                              variant="danger"
                              loading={cancelMutation.isPending && cancelMutation.variables === task.id}
                              onClick={() => cancelMutation.mutate(task.id)}
                            >
                              <XCircle className="size-3.5" />
                              取消
                            </Button>
                          </div>
                        ) : null}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
          <Pagination page={page} pageSize={PAGE_SIZE} total={taskPage?.total ?? 0} onChange={setPage} />
        </>
      )}
    </div>
  )
}
