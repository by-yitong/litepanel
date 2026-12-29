import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ScrollText } from 'lucide-react'
import { useEffect } from 'react'
import { api, qk } from '../../api/client'
import { LogViewer } from '../LogViewer'
import { Badge, StatusDot } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Skeleton } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { taskStatusMeta } from '../../lib/labels'

export type NginxInstallDialogMode = 'select' | 'log'

export interface NginxInstallDialogProps {
  open: boolean
  /** select=确认发起安装;log=查看/回放安装任务日志 */
  mode: NginxInstallDialogMode
  /** 已知任务 id(点击安装后立即打开);null 时自动查找最近一条组件安装任务 */
  taskId: number | null
  /** true:只读回放已完成任务(tail=500, follow=0);false:实时跟随(follow=1) */
  replay: boolean
  /** select 模式:安装任务创建成功后回调(父组件切到 log 模式实时跟随) */
  onInstalled: (taskId: number) => void
  onClose: () => void
}

/**
 * Nginx 安装弹窗:
 * - select 模式:说明 + 「安装」(系统包管理器装 nginx + certbot)
 * - log 模式:任务状态轮询 + SSE 日志流;关闭不取消任务
 */
export function NginxInstallDialog({ open, mode, taskId, replay, onInstalled, onClose }: NginxInstallDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const installMutation = useMutation({
    mutationFn: () => api.installNginx(),
    onSuccess: (result) => {
      toast('Nginx 安装任务已创建', 'success')
      // 实时跟随任务进度:通知父组件切到 log 模式(关闭对话框 + 任务跟随逻辑照旧)
      void queryClient.invalidateQueries({ queryKey: qk.nginxStatus })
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

  // 任务到达终态后刷新 Nginx 状态与任务列表(版本徽章/进行中标记随之更新)
  useEffect(() => {
    if (!open) return
    if (task?.status === 'success' || task?.status === 'failed') {
      void queryClient.invalidateQueries({ queryKey: qk.nginxStatus })
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
    }
  }, [open, task?.status, queryClient])

  const resolving = mode === 'log' && taskId === null && latestQuery.isPending
  const logUrl =
    mode === 'log' && activeTaskId !== null ? api.taskLogsUrl(activeTaskId, replay ? 500 : 200, replay ? 0 : 1) : null

  return (
    <Dialog
      open={open}
      title="Nginx 安装"
      description={
        mode === 'select'
          ? '通过系统包管理器安装 Nginx 与 certbot,安装任务在后台执行'
          : replay
            ? '回放最近一次 Nginx 安装任务的日志'
            : '实时输出安装任务日志,完成后状态自动更新'
      }
      onClose={onClose}
      widthClassName={mode === 'select' ? 'max-w-md' : 'max-w-2xl'}
    >
      {mode === 'select' ? (
        <div className="space-y-3">
          <p className="text-sm leading-relaxed text-slate-600">
            将通过系统包管理器(apt/dnf)安装 <span className="font-medium text-slate-800">nginx</span> 与{' '}
            <span className="font-medium text-slate-800">certbot</span>(自动 HTTPS 证书签发)。
            面板以子进程方式托管 Nginx,配置在数据目录 nginx/ 下,不使用系统 nginx 服务。
          </p>
          <p className="text-xs text-slate-400">WAF 为 Nginx 内置规则(攻击特征匹配 + 限流),随站点配置注入,无需单独安装</p>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="secondary" disabled={installMutation.isPending} onClick={onClose}>
              取消
            </Button>
            <Button variant="primary" loading={installMutation.isPending} onClick={() => installMutation.mutate()}>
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
          description="未找到 Nginx 安装任务记录(可能在本面板接入前已安装)"
        />
      ) : (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="truncate text-sm font-medium text-slate-800" title={task?.name}>
                {task?.name ?? 'Nginx 安装任务'}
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
