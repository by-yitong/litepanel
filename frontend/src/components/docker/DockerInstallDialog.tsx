import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { api, qk } from '../../api/client'
import { taskStatusMeta } from '../../lib/labels'
import { LogViewer } from '../LogViewer'
import { Badge, StatusDot } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { useToast } from '../ui/Toast'

/**
 * Docker 可视化安装弹窗:确认 → 创建安装任务 → 实时日志跟随。
 * 任务终态后失效 Docker 状态/系统信息查询,页面自动切换到已安装视图。
 */
export function DockerInstallDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [taskId, setTaskId] = useState<number | null>(null)

  useEffect(() => {
    if (!open) setTaskId(null)
  }, [open])

  const installMutation = useMutation({
    mutationFn: () => api.installDocker(),
    onSuccess: (result) => {
      toast('Docker 安装任务已创建', 'success')
      setTaskId(result.taskId)
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '安装任务创建失败', 'error'),
  })

  const taskQuery = useQuery({
    queryKey: ['tasks', 'detail', taskId],
    queryFn: () => api.task(taskId as number),
    enabled: open && taskId !== null,
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === 'pending' || status === 'queued' || status === 'running' ? 3000 : false
    },
  })
  const task = taskQuery.data
  const meta = task ? taskStatusMeta(task.status) : null

  useEffect(() => {
    if (!open) return
    if (task?.status === 'success' || task?.status === 'failed') {
      void queryClient.invalidateQueries({ queryKey: qk.dockerStatus })
      void queryClient.invalidateQueries({ queryKey: qk.dockerInfo })
      void queryClient.invalidateQueries({ queryKey: qk.system })
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
      if (task.status === 'success') toast('Docker 安装完成', 'success')
    }
  }, [open, task?.status, queryClient, toast])

  return (
    <Dialog
      open={open}
      title="安装 Docker"
      description={taskId === null ? undefined : '实时输出安装日志,关闭弹窗不取消任务'}
      onClose={onClose}
      widthClassName={taskId === null ? 'max-w-md' : 'max-w-2xl'}
    >
      {taskId === null ? (
        <div className="space-y-3">
          <p className="text-sm leading-relaxed text-slate-600">
            将通过系统包管理器安装 <span className="font-medium text-slate-800">Docker Engine</span> 与{' '}
            <span className="font-medium text-slate-800">Compose 插件</span>
            (优先官方 Docker 仓库,不可达时回退发行版包),并启动 Docker 服务。安装在后台任务中执行,可看实时日志。
          </p>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="secondary" disabled={installMutation.isPending} onClick={onClose}>
              取消
            </Button>
            <Button variant="primary" loading={installMutation.isPending} onClick={() => installMutation.mutate()}>
              安装
            </Button>
          </div>
        </div>
      ) : (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="truncate text-sm font-medium text-slate-800">{task?.name ?? 'Docker 安装任务'}</p>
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
          <LogViewer mode="sse" url={api.taskLogsUrl(taskId, 200, 1)} heightClass="h-80" />
          <div className="flex justify-end pt-1">
            <Button variant="secondary" onClick={onClose}>
              {task?.status === 'success' || task?.status === 'failed' ? '完成' : '后台继续'}
            </Button>
          </div>
        </div>
      )}
    </Dialog>
  )
}
