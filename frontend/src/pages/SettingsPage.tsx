import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  KeyRound,
  Palette,
  PanelLeft,
  Server,
  UserRound,
  Users,
  type LucideIcon,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, qk } from '../api/client'
import type { MeData } from '../api/types'
import { AllSessionsPanel } from '../components/settings/AllSessionsPanel'
import { ApiTokenSection } from '../components/settings/ApiTokenPanel'
import { AppearanceCard } from '../components/settings/AppearanceCard'
import { AppBindCard } from '../components/settings/AppBindCard'
import { MenuSettingsCard } from '../components/settings/MenuSettingsCard'
import { SessionsCard } from '../components/settings/SessionsCard'
import { Badge } from '../components/ui/Badge'
import { Card, CardBody, CardHeader } from '../components/ui/Card'
import { Skeleton, SkeletonRows } from '../components/ui/Skeleton'
import { Switch } from '../components/ui/Switch'
import { UsersPanel } from '../components/users/UsersPanel'
import { useMe } from '../hooks/useMe'
import { cn } from '../lib/format'

/**
 * 设置页分区(名实相符,不重复卡片):
 * - account 账号:身份(头像/用户名/角色)+ App 绑定 + 登录会话,所有用户
 * - appearance 外观:模式/主题色/背景图/透明度/模糊,所有用户(?section=appearance 深链)
 * - apiToken API Token:Token 管理 + 写审批 + CLI/MCP 接入示例,所有用户
 * - users   用户管理:用户列表 + 全部会话,仅 admin
 * - menu    菜单设置:侧栏菜单顺序与可见性,所有用户
 * - system  系统信息:版本/端口/数据目录只读概览,仅 admin(GET /settings 为 admin-only)
 * 桌面端左侧二级导航 + 右侧内容,移动端导航横向滚动为顶部 pill 行。
 */
type SettingsSection = 'account' | 'appearance' | 'apiToken' | 'users' | 'menu' | 'system'

const SECTIONS: Array<{ key: SettingsSection; label: string; icon: LucideIcon; adminOnly?: boolean }> = [
  { key: 'account', label: '账号', icon: UserRound },
  { key: 'appearance', label: '外观', icon: Palette },
  { key: 'apiToken', label: 'API Token', icon: KeyRound },
  { key: 'users', label: '用户管理', icon: Users, adminOnly: true },
  { key: 'menu', label: '菜单设置', icon: PanelLeft },
  { key: 'system', label: '系统信息', icon: Server, adminOnly: true },
]

/** 账号身份卡:头像(用户名首字母)+ 用户名 + 角色 */
function ProfileCard({ me }: { me: MeData }) {
  const isAdmin = me.role === 'admin'
  return (
    <Card>
      <CardBody className="flex items-center gap-4">
        <span
          className="flex size-14 shrink-0 items-center justify-center rounded-full bg-blue-500/15 text-xl font-semibold text-accent-ink-hi"
          aria-hidden
        >
          {me.username.slice(0, 1).toUpperCase()}
        </span>
        <div className="min-w-0">
          <p className="truncate text-base font-semibold text-slate-900">{me.username}</p>
          <Badge tone={isAdmin ? 'blue' : 'slate'} className="mt-1.5">
            {isAdmin ? '管理员' : '普通用户'}
          </Badge>
        </div>
      </CardBody>
    </Card>
  )
}

/** 系统信息概览卡(仅 admin 渲染时才发起查询):只读瓷砖,无表单 */
function SystemInfoCard() {
  const settingsQuery = useQuery({ queryKey: qk.settings, queryFn: api.settings })
  const settings = settingsQuery.data

  return (
    <Card>
      <CardHeader title="系统信息" />
      <CardBody>
        {settingsQuery.isPending ? (
          <div className="grid grid-cols-2 gap-3">
            <Skeleton className="h-[4.5rem] rounded-xl" />
            <Skeleton className="h-[4.5rem] rounded-xl" />
            <Skeleton className="col-span-2 h-[4.5rem] rounded-xl" />
          </div>
        ) : settingsQuery.isError ? (
          <p className="text-sm text-danger-ink">
            设置加载失败:{settingsQuery.error instanceof Error ? settingsQuery.error.message : '未知错误'}
          </p>
        ) : settings ? (
          <dl className="grid grid-cols-2 gap-3">
            {[
              { label: '面板版本', value: settings.panelVersion, wide: false },
              { label: '服务端口', value: String(settings.serverPort), wide: false },
              { label: '数据目录', value: settings.dataDir, wide: true },
            ].map(({ label, value, wide }) => (
              <div
                key={label}
                className={cn('rounded-xl bg-slate-50 px-4 py-3.5', wide && 'col-span-2')}
              >
                <dt className="text-xs text-slate-500">{label}</dt>
                <dd className="mt-1 break-all font-mono text-sm font-medium text-slate-900">
                  {value}
                </dd>
              </div>
            ))}
          </dl>
        ) : null}
      </CardBody>
    </Card>
  )
}

/** 允许用户注册开关卡(仅 admin,「用户管理」分区):默认关闭,开启后登录页出现注册入口 */
function RegistrationCard() {
  const queryClient = useQueryClient()
  const settingsQuery = useQuery({ queryKey: qk.settings, queryFn: api.settings })
  const allowRegister = Boolean(settingsQuery.data?.allowRegister)
  const mutation = useMutation({
    mutationFn: (next: boolean) => api.updateRegisterSetting(next),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.settings })
      void queryClient.invalidateQueries({ queryKey: qk.authStatus })
    },
  })
  return (
    <Card>
      <CardHeader title="用户注册" />
      <CardBody>
        <div className="flex items-center justify-between gap-4">
          <p className="text-sm font-medium text-slate-900">允许用户注册</p>
          <Switch
            checked={allowRegister}
            label="允许用户注册"
            disabled={settingsQuery.isPending || mutation.isPending}
            onChange={(next) => mutation.mutate(next)}
          />
        </div>
        {mutation.isError ? (
          <p className="mt-3 text-sm text-danger-ink">
            保存失败:{mutation.error instanceof Error ? mutation.error.message : '未知错误'}
          </p>
        ) : null}
      </CardBody>
    </Card>
  )
}

export default function SettingsPage() {
  const { me, isAdmin, isPending, error } = useMe()
  const [searchParams] = useSearchParams()
  const [section, setSection] = useState<SettingsSection>('account')

  // 深链 ?section=appearance(头像菜单「外观」入口):参数变化时切到对应分区
  const sectionParam = searchParams.get('section')
  useEffect(() => {
    if (sectionParam && SECTIONS.some((s) => s.key === sectionParam)) {
      setSection(sectionParam as SettingsSection)
    }
  }, [sectionParam])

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

  const visibleSections = SECTIONS.filter((s) => !s.adminOnly || isAdmin)
  // 普通用户或权限变化后落在不可见分区时,回落到账号
  const active = visibleSections.some((s) => s.key === section) ? section : 'account'

  return (
    <div className="space-y-4">

      <div className="flex flex-col gap-4 lg:flex-row lg:gap-6">
        {/* 二级导航:移动端横向 pill 行,桌面端左侧竖列 */}
        <nav
          aria-label="设置分区"
          className="lp-subnav lp-scroll -mx-1 flex shrink-0 gap-1.5 overflow-x-auto px-1 lg:sticky lg:top-5 lg:mx-0 lg:w-44 lg:flex-col lg:self-start lg:overflow-visible lg:px-0"
        >
          {visibleSections.map(({ key, label, icon: Icon }) => {
            const selected = active === key
            return (
              <button
                key={key}
                type="button"
                aria-current={selected ? 'page' : undefined}
                onClick={() => setSection(key)}
                className={cn(
                  'flex shrink-0 items-center gap-2.5 whitespace-nowrap rounded-lg px-3 py-2 text-sm font-medium',
                  'transition-[color,background-color,transform] duration-150 ease-out motion-safe:active:scale-[0.98]',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  selected
                    ? 'bg-surface text-slate-900 shadow-xs'
                    : 'text-slate-500 hover:bg-slate-50 hover:text-slate-800',
                )}
              >
                <Icon
                  className={cn('size-4 shrink-0', selected && 'text-accent-ink')}
                  aria-hidden
                />
                {label}
              </button>
            )
          })}
        </nav>

        {/* 内容区:用户管理表格需要全宽,其余分区收窄成设置列 */}
        <div
          key={active}
          className={cn(
            'min-w-0 flex-1 space-y-4 motion-safe:animate-[lp-fade-in_180ms_ease-out]',
            active !== 'users' && 'max-w-3xl',
          )}
        >
          {active === 'account' ? (
            <>
              <ProfileCard me={me} />
              <AppBindCard />
              <SessionsCard />
            </>
          ) : active === 'appearance' ? (
            <AppearanceCard />
          ) : active === 'apiToken' ? (
            <ApiTokenSection />
          ) : active === 'users' ? (
            <>
              <RegistrationCard />
              <UsersPanel />
              <AllSessionsPanel />
            </>
          ) : active === 'menu' ? (
            <MenuSettingsCard />
          ) : (
            <SystemInfoCard />
          )}
        </div>
      </div>
    </div>
  )
}
