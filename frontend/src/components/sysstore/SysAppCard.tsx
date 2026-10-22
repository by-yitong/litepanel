import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Eye, EyeOff, Loader2, Trash2 } from 'lucide-react'
import { memo, useState } from 'react'
import { ApiError } from '../../api/client'
import { sysstoreApi, sysstoreQk } from '../../api/sysstore'
import type { SysAppView, SysServiceAction } from '../../api/sysstore'
import { cn } from '../../lib/format'
import { useTaskLog } from '../tasks/TaskLogContext'
import { categoryMeta } from '../store/category'
import { Badge, StatusDot } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { useToast } from '../ui/Toast'

export interface SysAppCardProps {
  app: SysAppView
  /** capability 检测通过(dnf/yum/apt + 提权)才允许安装 */
  canInstall: boolean
  /** 安装按钮置灰时的提示文案 */
  installHint: string
  onInstall: (app: SysAppView) => void
  onUninstall: (app: SysAppView) => void
}

const SERVICE_ACTIONS: ReadonlyArray<{ action: SysServiceAction; label: string }> = [
  { action: 'start', label: '启动' },
  { action: 'stop', label: '停止' },
  { action: 'restart', label: '重启' },
]

/** 服务操作按钮:当前态高亮且禁用(重复操作无意义),进行中的操作转圈 */
function serviceOpClasses(active: boolean): string {
  return cn(
    'inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium transition-colors',
    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
    'disabled:cursor-not-allowed',
    active ? 'bg-blue-600 text-white' : 'text-slate-500 hover:text-slate-800 disabled:text-slate-400',
  )
}

/** 系统软件卡片:memo 隔离,搜索/轮询刷新时避免整网格重渲染 */
function SysAppCardImpl({ app, canInstall, installHint, onInstall, onUninstall }: SysAppCardProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { openList } = useTaskLog()
  const [showPassword, setShowPassword] = useState(false)

  const meta = categoryMeta(app.category)
  const Icon = meta.icon
  const installed = app.installed

  const serviceMutation = useMutation({
    mutationFn: (action: SysServiceAction) => sysstoreApi.service(app.id, action),
    onSuccess: (_result, action) => {
      const label = action === 'start' ? '已启动' : action === 'stop' ? '已停止' : '已重启'
      toast(`「${app.name}」服务${label}`, 'success')
      void queryClient.invalidateQueries({ queryKey: sysstoreQk.apps })
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 403) {
        // 与 client.ts 的全局 403 提示同文案,ToastProvider 自动去重
        toast('需要管理员权限', 'error')
        return
      }
      toast(err instanceof Error ? err.message : '服务操作失败', 'error')
    },
  })

  const pendingAction = serviceMutation.isPending ? serviceMutation.variables : undefined

  return (
    <Card className="flex flex-col p-5">
      <div className="flex items-start gap-3">
        <span className={cn('flex size-10 shrink-0 items-center justify-center rounded-lg', meta.chip)}>
          <Icon className="size-5" aria-hidden />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex items-start justify-between gap-2">
            <h3 className="truncate text-sm font-semibold text-slate-900">{app.name}</h3>
            {installed ? (
              installed.status === 'installed' ? (
                <Badge tone="emerald">已安装</Badge>
              ) : installed.status === 'installing' ? (
                <Badge tone="blue">安装中</Badge>
              ) : (
                <Badge tone="red">安装失败</Badge>
              )
            ) : null}
          </div>
          <p className="mt-0.5 text-xs text-slate-500">{app.category}</p>
        </div>
      </div>

      <p className="mt-3 line-clamp-2 min-h-8 text-xs leading-relaxed text-slate-500">{app.description}</p>

      {app.ports.length > 0 ? (
        <ul className="mt-3 flex flex-wrap gap-1.5" aria-label="端口">
          {app.ports.map((p) => (
            <li
              key={`${p.port}-${p.proto}`}
              title={p.note}
              className="rounded-md bg-slate-400/10 px-1.5 py-0.5 font-mono text-[11px] text-slate-400"
            >
              {p.port}/{p.proto}
            </li>
          ))}
        </ul>
      ) : null}

      {/* 状态区:未安装 / 安装中 / 已安装 / 失败 四态 */}
      {!installed ? (
        <div className="mt-4 flex items-center justify-between gap-2 pt-3">
          <span className="min-w-0 truncate text-xs text-slate-400" title={installHint}>
            {!canInstall ? installHint : null}
          </span>
          <Button
            variant="primary"
            size="sm"
            className="shrink-0"
            disabled={!canInstall}
            title={canInstall ? undefined : installHint}
            onClick={() => onInstall(app)}
          >
            安装
          </Button>
        </div>
      ) : installed.status === 'installing' ? (
        <div className="mt-4 flex items-center justify-between gap-2 pt-3">
          <span className="inline-flex min-w-0 items-center gap-1.5 text-xs text-accent-ink-hi">
            <Loader2 className="size-3.5 shrink-0 animate-spin" aria-hidden />
            安装中…
          </span>
          <button
            type="button"
            onClick={openList}
            className="shrink-0 text-xs font-medium text-accent-ink-hi underline-offset-2 transition-colors hover:text-accent-ink-hi hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
          >
            查看任务
          </button>
        </div>
      ) : installed.status === 'error' ? (
        <>
          <div role="alert" className="mt-4 rounded-lg bg-red-500/10 px-3 py-2 text-xs leading-relaxed text-danger-ink">
            {installed.message || '安装失败,可卸载后重试'}
          </div>
          <div className="mt-3 flex justify-end">
            <Button variant="danger" size="sm" onClick={() => onUninstall(app)}>
              <Trash2 className="size-3.5" aria-hidden />
              卸载
            </Button>
          </div>
        </>
      ) : (
        <div className="mt-4 space-y-3 border-t border-hairline pt-3">
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="min-w-0 truncate font-mono text-slate-400" title={`版本 ${installed.version}`}>
              {installed.version || '—'}
            </span>
            <span className="inline-flex shrink-0 items-center gap-1.5 text-slate-500">
              <StatusDot tone={installed.serviceActive ? 'emerald' : 'slate'} />
              {installed.serviceActive ? '运行中' : '已停止'}
            </span>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="inline-flex rounded-lg bg-raised p-0.5" role="group" aria-label={`${app.name} 服务操作`}>
              {SERVICE_ACTIONS.map(({ action, label }) => {
                // 当前态对应的操作高亮(运行中→启动 / 已停止→停止),重复操作无意义故禁用
                const active: boolean =
                  action === 'start'
                    ? installed.serviceActive
                    : action === 'stop'
                      ? !installed.serviceActive
                      : false
                const pending = pendingAction === action
                return (
                  <button
                    key={action}
                    type="button"
                    disabled={active || serviceMutation.isPending}
                    onClick={() => serviceMutation.mutate(action)}
                    className={serviceOpClasses(active)}
                  >
                    {pending ? <Loader2 className="size-3 animate-spin" aria-hidden /> : null}
                    {label}
                  </button>
                )
              })}
            </div>
            <Button variant="danger" size="sm" onClick={() => onUninstall(app)}>
              <Trash2 className="size-3.5" aria-hidden />
              卸载
            </Button>
          </div>

          {app.passwordLabel && installed.password ? (
            <div className="flex items-center justify-between gap-2 rounded-lg bg-slate-50/60 px-3 py-1.5">
              <span className="min-w-0 shrink-0 text-xs text-slate-500">{app.passwordLabel}</span>
              <span className="flex min-w-0 items-center gap-1.5">
                <span
                  className="min-w-0 truncate font-mono text-xs text-slate-700"
                  aria-label={showPassword ? '密码已显示' : '密码已隐藏'}
                >
                  {showPassword ? installed.password : '••••••••'}
                </span>
                <button
                  type="button"
                  title={showPassword ? '隐藏密码' : '显示密码'}
                  aria-label={showPassword ? '隐藏密码' : '显示密码'}
                  aria-pressed={showPassword}
                  onClick={() => setShowPassword((v) => !v)}
                  className="shrink-0 rounded p-1 text-slate-400 transition-colors hover:text-slate-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                >
                  {showPassword ? <EyeOff className="size-3.5" aria-hidden /> : <Eye className="size-3.5" aria-hidden />}
                </button>
              </span>
            </div>
          ) : null}
        </div>
      )}
    </Card>
  )
}

export const SysAppCard = memo(SysAppCardImpl)
