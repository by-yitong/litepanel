import { useMutation, useQueryClient } from '@tanstack/react-query'
import { HardDriveDownload, ScrollText } from 'lucide-react'
import { useState } from 'react'
import { sysstoreApi, sysstoreQk } from '../../api/sysstore'
import type { SysAppView } from '../../api/sysstore'
import { useTaskLog } from '../tasks/TaskLogContext'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Drawer } from '../ui/Drawer'
import { TextField } from '../ui/Field'
import { useToast } from '../ui/Toast'

export interface SysInstallDrawerProps {
  /** 目标软件(来自目录列表);父组件按需挂载,卸载即重置表单 */
  app: SysAppView
  onClose: () => void
}

/** 系统软件安装抽屉:说明 + 可选密码 + note 提示;提交创建 sysapp_install 任务并自动弹任务日志 */
export function SysInstallDrawer({ app, onClose }: SysInstallDrawerProps) {
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { toast } = useToast()

  const [password, setPassword] = useState('')
  const [installDone, setInstallDone] = useState(false)
  const [doneTaskId, setDoneTaskId] = useState<number | null>(null)

  const installMutation = useMutation({
    mutationFn: sysstoreApi.install,
    onSuccess: (result) => {
      setInstallDone(true)
      setDoneTaskId(result.taskId)
      toast(`「${result.sysApp.name}」安装任务已创建`, 'success')
      // 自动弹出任务日志,实时跟随软件包下载与服务启用
      openLog(result.taskId)
      // 仅系统软件目录变化;Docker 商店查询不动
      void queryClient.invalidateQueries({ queryKey: sysstoreQk.apps })
    },
    onError: (err) => {
      toast(err instanceof Error ? err.message : '创建安装任务失败,请重试', 'error')
    },
  })

  const submit = () => {
    if (installMutation.isPending || installDone) return
    const trimmed = password.trim()
    // 密码可空 = 后端随机生成,空值不随请求体下发
    installMutation.mutate(trimmed ? { appId: app.id, password: trimmed } : { appId: app.id })
  }

  return (
    <Drawer open title={`安装 ${app.name}`} description={app.description} onClose={onClose}>
      <div className="space-y-5">
        {/* 软件信息 */}
        <div className="space-y-2 rounded-lg bg-slate-50/60 px-4 py-3 text-xs">
          <div className="flex items-center gap-2">
            <Badge tone="slate">{app.category}</Badge>
            <span className="min-w-0 flex-1 truncate text-slate-500">{app.description}</span>
          </div>
          <div className="flex gap-2">
            <span className="w-10 shrink-0 text-slate-400">服务</span>
            <span className="min-w-0 break-all font-mono text-slate-700">{app.service}</span>
          </div>
          {app.ports.length > 0 ? (
            <div className="flex gap-2">
              <span className="w-10 shrink-0 text-slate-400">端口</span>
              <span className="min-w-0 break-all font-mono text-slate-700">
                {app.ports.map((p) => `${p.port}/${p.proto}`).join(' · ')}
              </span>
            </div>
          ) : null}
        </div>

        {app.passwordLabel ? (
          <TextField
            label={app.passwordLabel}
            name="sys-password"
            type="password"
            autoComplete="new-password"
            hint="可选;留空由面板随机生成并记录"
            placeholder="留空自动生成随机密码"
            value={password}
            disabled={installDone}
            onChange={(e) => setPassword(e.target.value)}
          />
        ) : null}

        {app.note ? (
          <p className="rounded-lg bg-blue-500/10 px-4 py-2.5 text-xs leading-relaxed text-accent-ink-hi">
            {app.note}
          </p>
        ) : null}

        {installDone ? (
          <p className="rounded-lg bg-emerald-500/10 px-3 py-2 text-xs text-ok-ink">
            安装任务已创建,软件包下载与 systemd 服务启用进度已在任务日志弹窗中实时展示。
          </p>
        ) : null}

        {/* 底部操作:吸底展示,成功后可重新打开任务日志 */}
        <div className="sticky bottom-0 -mx-5 -mb-4 flex items-center justify-end gap-2 bg-surface px-5 pb-4 pt-3">
          <Button variant="secondary" onClick={onClose}>
            关闭
          </Button>
          {installDone ? (
            <Button
              variant="primary"
              disabled={doneTaskId === null}
              onClick={() => doneTaskId !== null && openLog(doneTaskId)}
            >
              <ScrollText className="size-4" aria-hidden />
              查看任务日志
            </Button>
          ) : (
            <Button variant="primary" loading={installMutation.isPending} onClick={submit}>
              <HardDriveDownload className="size-4" aria-hidden />
              创建安装任务
            </Button>
          )}
        </div>
      </div>
    </Drawer>
  )
}
