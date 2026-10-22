import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ApiError } from '../../api/client'
import { sysstoreApi, sysstoreQk } from '../../api/sysstore'
import type { SysAppView } from '../../api/sysstore'
import { useTaskLog } from '../tasks/TaskLogContext'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { useToast } from '../ui/Toast'

export interface SysUninstallDialogProps {
  /** 目标软件;父组件按需挂载,关闭即重置 purge 复选框 */
  app: SysAppView
  onClose: () => void
}

/** 系统软件卸载确认:purge 复选框 + 危险色确认,创建 sysapp_uninstall 任务并自动弹任务日志 */
export function SysUninstallDialog({ app, onClose }: SysUninstallDialogProps) {
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { toast } = useToast()

  const [purge, setPurge] = useState(false)

  const uninstallMutation = useMutation({
    mutationFn: () => sysstoreApi.uninstall({ appId: app.id, purge }),
    onSuccess: (result) => {
      toast(`「${app.name}」卸载任务已创建`, 'success')
      // 自动弹出任务日志,实时跟随卸载进度
      openLog(result.taskId)
      void queryClient.invalidateQueries({ queryKey: sysstoreQk.apps })
      onClose()
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 403) {
        // 与 client.ts 的全局 403 提示同文案,ToastProvider 自动去重
        toast('需要管理员权限', 'error')
        return
      }
      toast(err instanceof Error ? err.message : '创建卸载任务失败', 'error')
    },
  })

  return (
    <Dialog
      open
      title={`卸载 ${app.name}`}
      description={app.service ? `将停止并卸载 systemd 服务 ${app.service}` : undefined}
      onClose={onClose}
      widthClassName="max-w-md"
    >
      <div className="space-y-4">
        <div role="alert" className="rounded-lg bg-red-500/10 px-4 py-3 text-xs leading-relaxed text-danger-ink">
          卸载将通过包管理器移除软件包并停用服务,期间该软件对外不可用;
          依赖它的 Docker 应用与站点也会受影响,请确认后再继续。
        </div>

        <label className="flex cursor-pointer items-start gap-2.5 rounded-lg px-1 py-1 text-sm text-slate-700">
          <Checkbox
            className="mt-0.5"
            checked={purge}
            disabled={uninstallMutation.isPending}
            onChange={setPurge}
          />
          <span>
            同时删除数据目录
            <span className="ml-1 text-xs text-danger-ink">(不可恢复)</span>
          </span>
        </label>

        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose} disabled={uninstallMutation.isPending}>
            取消
          </Button>
          <Button
            variant="danger"
            loading={uninstallMutation.isPending}
            onClick={() => uninstallMutation.mutate()}
          >
            卸载
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
