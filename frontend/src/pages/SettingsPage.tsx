import { useMutation, useQuery } from '@tanstack/react-query'
import { CheckCircle2, Save } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { api, qk } from '../api/client'
import { AllSessionsPanel } from '../components/settings/AllSessionsPanel'
import { AppBindCard } from '../components/settings/AppBindCard'
import { MenuSettingsCard } from '../components/settings/MenuSettingsCard'
import { SessionsCard } from '../components/settings/SessionsCard'
import { UsersPanel } from '../components/users/UsersPanel'
import { Button } from '../components/ui/Button'
import { Card, CardBody, CardHeader } from '../components/ui/Card'
import { FormError, TextField } from '../components/ui/Field'
import { Skeleton, SkeletonRows } from '../components/ui/Skeleton'
import { Tabs, TabsList, TabsTrigger } from '../components/ui/Tabs'
import { useMe } from '../hooks/useMe'

/** 修改密码卡(admin 与普通用户共用) */
function PasswordCard() {
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [errors, setErrors] = useState<{ oldPassword?: string; newPassword?: string; confirm?: string }>({})
  const [formError, setFormError] = useState<string | null>(null)

  const passwordMutation = useMutation({
    mutationFn: () => api.changePassword({ oldPassword, newPassword }),
    onSuccess: () => {
      // 表单清空即为保存成功的可见反馈,不发成功 toast
      setOldPassword('')
      setNewPassword('')
      setConfirm('')
      setErrors({})
      setFormError(null)
    },
    onError: (err) => {
      setFormError(err instanceof Error ? err.message : '修改失败,请重试')
    },
  })

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    setFormError(null)
    const next: typeof errors = {}
    if (!oldPassword) next.oldPassword = '请输入当前密码'
    if (newPassword.length < 8) next.newPassword = '新密码至少 8 个字符'
    if (confirm !== newPassword) next.confirm = '两次输入的新密码不一致'
    setErrors(next)
    if (Object.keys(next).length > 0) return
    passwordMutation.mutate()
  }

  return (
    <Card>
      <CardHeader title="修改密码" description="修改成功后下次登录使用新密码" />
      <CardBody>
        <form onSubmit={onSubmit} noValidate className="space-y-4">
          <TextField
            label="当前密码"
            name="old-password"
            type="password"
            autoComplete="current-password"
            value={oldPassword}
            error={errors.oldPassword}
            onChange={(e) => setOldPassword(e.target.value)}
          />
          <TextField
            label="新密码"
            name="new-password"
            type="password"
            autoComplete="new-password"
            placeholder="至少 8 个字符"
            value={newPassword}
            error={errors.newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
          />
          <TextField
            label="确认新密码"
            name="confirm-password"
            type="password"
            autoComplete="new-password"
            value={confirm}
            error={errors.confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
          <FormError message={formError} />
          {passwordMutation.isSuccess ? (
            <p className="flex items-center gap-1.5 text-xs text-ok-ink" role="status">
              <CheckCircle2 className="size-3.5 shrink-0" aria-hidden />
              其他设备已全部退出登录
            </p>
          ) : null}
          <div className="flex justify-end">
            <Button type="submit" variant="primary" loading={passwordMutation.isPending}>
              <Save className="size-4" />
              保存新密码
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  )
}

/** 系统信息卡(GET /settings 为 admin-only,仅 admin 渲染时才发起查询) */
function SystemInfoCard() {
  const settingsQuery = useQuery({ queryKey: qk.settings, queryFn: api.settings })
  const settings = settingsQuery.data

  return (
    <Card>
      <CardHeader title="系统信息" />
      <CardBody>
        {settingsQuery.isPending ? (
          <div className="space-y-2.5">
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-4/5" />
            <Skeleton className="h-4 w-3/5" />
          </div>
        ) : settingsQuery.isError ? (
          <p className="text-sm text-danger-ink">
            设置加载失败:{settingsQuery.error instanceof Error ? settingsQuery.error.message : '未知错误'}
          </p>
        ) : settings ? (
          <dl>
            {[
              ['数据目录', settings.dataDir],
              ['服务端口', String(settings.serverPort)],
              ['面板版本', settings.panelVersion],
            ].map(([k, v]) => (
              <div key={k} className="flex items-start justify-between gap-4 py-2.5">
                <dt className="shrink-0 text-sm text-slate-500">{k}</dt>
                <dd className="min-w-0 break-all text-right font-mono text-xs font-medium text-slate-800">
                  {v}
                </dd>
              </div>
            ))}
          </dl>
        ) : null}
      </CardBody>
    </Card>
  )
}

type SettingsTab = 'system' | 'users' | 'menu' | 'password'

const ADMIN_TABS: Array<{ key: SettingsTab; label: string }> = [
  { key: 'system', label: '系统信息' },
  { key: 'users', label: '用户管理' },
  { key: 'menu', label: '菜单设置' },
  { key: 'password', label: '修改密码' },
]

export default function SettingsPage() {
  const { me, isAdmin, isPending, error } = useMe()
  const [tab, setTab] = useState<SettingsTab>('system')

  if (isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-40" />
        <SkeletonRows rows={4} />
      </div>
    )
  }

  if (error || !me) {
    return (
      <Card>
        <CardBody>
          <p className="text-sm text-danger-ink">
            登录信息加载失败:{error instanceof Error ? error.message : '未知错误'}
          </p>
        </CardBody>
      </Card>
    )
  }

  return (
    <div className="space-y-4">
      <header>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">设置</h1>
        <p className="mt-1 text-sm text-slate-500">
          {isAdmin ? '面板系统信息、用户管理、菜单设置与账号安全' : '账号安全、设备管理与菜单设置'}
        </p>
      </header>

      {/* admin 分区 tab;普通用户无 tab,菜单设置以卡片形式与修改密码并列 */}
      {isAdmin ? (
        <Tabs value={tab} onValueChange={(v) => setTab(v as SettingsTab)}>
          <TabsList aria-label="设置分区">
            {ADMIN_TABS.map(({ key, label }) => (
              <TabsTrigger key={key} value={key}>
                {label}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      ) : null}

      {!isAdmin || tab === 'system' ? (
        <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
          {isAdmin ? <SystemInfoCard /> : null}
          <PasswordCard />
          {!isAdmin ? <MenuSettingsCard /> : null}
          <AppBindCard />
          <SessionsCard />
        </div>
      ) : tab === 'users' ? (
        <div className="space-y-4">
          <UsersPanel />
          <AllSessionsPanel />
        </div>
      ) : tab === 'menu' ? (
        <MenuSettingsCard />
      ) : (
        <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
          <PasswordCard />
        </div>
      )}
    </div>
  )
}
