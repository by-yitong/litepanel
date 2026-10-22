import { Dialog as DialogPrimitive, DropdownMenu } from 'radix-ui'
import { ChevronDown, LogOut, Menu, Moon, Server, Sun } from 'lucide-react'
import { Suspense, useCallback, useState } from 'react'
import { NavLink, Outlet, useNavigate } from 'react-router-dom'
import { api, clearToken } from '../api/client'
import { useMe } from '../hooks/useMe'
import { cn } from '../lib/format'
import { mergeNav, type NavItem } from '../lib/nav'
import { TasksBadge } from './tasks/TasksBadge'
import { Badge } from './ui/Badge'
import { Button } from './ui/Button'
import { Spinner } from './ui/Spinner'
import { useTheme } from './ui/ThemeProvider'

/** adminOnly 语义:仅管理员可见的导航项(如 /processes),非 admin 在 AppLayout 过滤 */
type NavItemMaybeAdmin = NavItem & { adminOnly?: boolean }

/** 抽屉退场动画 200ms,跳转延到动画结束后,避免滑出期间页面已切换的闪变 */
const NAV_EXIT_MS = 220

/** 侧栏导航项(桌面侧栏与移动抽屉共用):active 实底填充,hover 走 on-chrome 系令牌 */
function SidebarNavLink({
  id,
  label,
  icon: Icon,
  end,
  onNavigate,
}: NavItemMaybeAdmin & { onNavigate?: (to: string) => void }) {
  return (
    <NavLink
      to={id}
      end={end}
      aria-label={label}
      /* 抽屉内点击:拦截默认跳转,先关抽屉、等退场动画结束再导航(修饰键点击放行原行为) */
      onClick={
        onNavigate
          ? (e) => {
              if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
              e.preventDefault()
              onNavigate(id)
            }
          : undefined
      }
      className={({ isActive }) =>
        cn(
          'flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium transition-colors',
          'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white',
          isActive
            ? 'bg-blue-600 text-white'
            : 'text-on-chrome-muted hover:bg-white/5 hover:text-on-chrome',
        )
      }
    >
      <Icon className="size-4 shrink-0" aria-hidden />
      <span>{label}</span>
    </NavLink>
  )
}

export function AppLayout() {
  const navigate = useNavigate()
  const { me, isAdmin } = useMe()
  const { theme, toggle } = useTheme()
  const [navOpen, setNavOpen] = useState(false)

  const navItems = (mergeNav(me?.navPrefs) as NavItemMaybeAdmin[]).filter(
    (item) => !item.adminOnly || isAdmin,
  )

  const handleLogout = () => {
    // v0.13 会话化认证:fire-and-forget 吊销服务端会话(此时 token 仍在,请求会带上),
    // 随即清本地 token;网络失败不阻塞本地登出(该会话可在设备管理中手动吊销兜底)
    void api.logout().catch(() => {})
    clearToken()
    navigate('/login', { replace: true })
  }

  const closeDrawerAndNavigate = useCallback(
    (to: string) => {
      setNavOpen(false)
      window.setTimeout(() => navigate(to), NAV_EXIT_MS)
    },
    [navigate],
  )

  return (
    <div className="flex h-full">
      {/* 桌面侧栏(墨色,≥lg 展开单态);<lg 隐藏,导航由顶栏汉堡 + 抽屉接管 */}
      <aside className="hidden w-60 shrink-0 flex-col bg-chrome lg:flex">
        <div className="flex h-14 shrink-0 items-center gap-2.5 px-4">
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-blue-600 text-white">
            <Server className="size-4" aria-hidden />
          </span>
          <span className="text-sm font-semibold tracking-wide text-white">LitePanel</span>
          {/* 任务徽标:点击弹任务列表 */}
          <TasksBadge />
        </div>
        <nav className="lp-scroll flex-1 space-y-1 overflow-y-auto px-2 py-3" aria-label="主导航">
          {navItems.map(({ id, label, icon, end }) => (
            <SidebarNavLink key={id} id={id} label={label} icon={icon} end={end} />
          ))}
        </nav>
        <p className="px-4 py-3 text-[11px] text-on-chrome-faint">轻量服务器管理面板</p>
      </aside>

      {/* 移动导航抽屉(<lg):左滑面板,Esc / 遮罩点击 / 选中导航项后关闭 */}
      <DialogPrimitive.Root open={navOpen} onOpenChange={setNavOpen}>
        <DialogPrimitive.Portal>
          <DialogPrimitive.Overlay className="lp-overlay fixed inset-0 z-40 bg-black/60" />
          <DialogPrimitive.Content
            className={cn(
              'lp-nav-panel fixed inset-y-0 left-0 z-40 flex w-72 max-w-[85%] flex-col bg-chrome shadow-2xl outline-none',
              'pl-[max(0.75rem,env(safe-area-inset-left))] pb-[max(0.75rem,env(safe-area-inset-bottom))]',
              'focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-white',
            )}
            /* 无 Description,显式置空避免 Radix 控制台告警 */
            aria-describedby={undefined}
          >
            <DialogPrimitive.Title className="sr-only">主导航</DialogPrimitive.Title>
            <div className="flex h-14 shrink-0 items-center gap-2.5 pr-4">
              <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-blue-600 text-white">
                <Server className="size-4" aria-hidden />
              </span>
              <span className="text-sm font-semibold tracking-wide text-white">LitePanel</span>
              <TasksBadge />
            </div>
            <nav className="lp-scroll flex-1 space-y-1 overflow-y-auto px-2 py-3" aria-label="主导航">
              {navItems.map(({ id, label, icon, end }) => (
                <SidebarNavLink
                  key={id}
                  id={id}
                  label={label}
                  icon={icon}
                  end={end}
                  onNavigate={closeDrawerAndNavigate}
                />
              ))}
            </nav>
            <p className="px-4 py-3 text-[11px] text-on-chrome-faint">轻量服务器管理面板</p>
          </DialogPrimitive.Content>
        </DialogPrimitive.Portal>
      </DialogPrimitive.Root>

      <div className="flex min-w-0 flex-1 flex-col">
        {/* 顶栏(高度 h-14 与 TerminalPage 的 100dvh 计算耦合,勿改) */}
        <header className="flex h-14 shrink-0 items-center justify-between gap-3 bg-canvas px-4 lg:px-6">
          {/* <lg:汉堡 + 标题;≥lg:副述文案 */}
          <div className="flex min-w-0 items-center gap-1 lg:hidden">
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setNavOpen(true)}
              aria-label="打开导航"
              className="lp-icon-btn -ml-2 size-8 !p-0"
            >
              <Menu className="size-5" />
            </Button>
            <span className="text-sm font-semibold text-slate-900">LitePanel</span>
          </div>
          <span className="hidden text-sm text-slate-500 lg:inline">轻量服务器管理面板</span>
          <div className="flex min-w-0 items-center gap-2">
            {/* 用户菜单:顶栏只留头像 + 昵称,主题切换/角色/退出收进下拉;任务入口在侧栏/抽屉头部 */}
            <DropdownMenu.Root>
              <DropdownMenu.Trigger asChild>
                <button
                  type="button"
                  aria-label="用户菜单"
                  className={cn(
                    'flex min-w-0 items-center gap-2 rounded-full py-1 pl-1 pr-2.5 transition-colors',
                    'text-slate-600 hover:bg-slate-100 active:bg-slate-200',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  )}
                >
                  <span
                    className="flex size-7 shrink-0 items-center justify-center rounded-full bg-blue-500/15 text-xs font-semibold text-accent-ink-hi"
                    aria-hidden
                  >
                    {(me?.username ?? '?').slice(0, 1).toUpperCase()}
                  </span>
                  <span className="max-w-16 truncate text-sm text-slate-700 sm:max-w-32">
                    {me?.username ?? '…'}
                  </span>
                  <ChevronDown className="size-3.5 shrink-0 text-slate-400" aria-hidden />
                </button>
              </DropdownMenu.Trigger>
              <DropdownMenu.Portal>
                <DropdownMenu.Content
                  align="end"
                  sideOffset={6}
                  className="lp-pop-panel z-50 min-w-44 rounded-lg bg-surface p-1 shadow-lg"
                >
                  <DropdownMenu.Label className="flex items-center gap-2.5 px-2 py-2">
                    <span
                      className="flex size-8 shrink-0 items-center justify-center rounded-full bg-blue-500/15 text-sm font-semibold text-accent-ink-hi"
                      aria-hidden
                    >
                      {(me?.username ?? '?').slice(0, 1).toUpperCase()}
                    </span>
                    <div className="min-w-0">
                      <p className="truncate text-sm font-medium text-slate-900">
                        {me?.username ?? '…'}
                      </p>
                      {me ? (
                        <div className="mt-1">
                          <Badge tone={isAdmin ? 'blue' : 'slate'}>
                            {isAdmin ? '管理员' : '用户'}
                          </Badge>
                        </div>
                      ) : null}
                    </div>
                  </DropdownMenu.Label>
                  <DropdownMenu.Separator className="mx-1 my-1 h-px bg-hairline" />
                  <DropdownMenu.Item
                    onSelect={toggle}
                    className="flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-xs text-slate-700 outline-none data-[highlighted]:bg-raised-hover"
                  >
                    {theme === 'dark' ? (
                      <Sun className="size-3.5 shrink-0" aria-hidden />
                    ) : (
                      <Moon className="size-3.5 shrink-0" aria-hidden />
                    )}
                    <span className="min-w-0 truncate">{theme === 'dark' ? '浅色模式' : '深色模式'}</span>
                  </DropdownMenu.Item>
                  <DropdownMenu.Item
                    onSelect={handleLogout}
                    className="flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-xs text-danger-ink outline-none data-[highlighted]:bg-raised-hover"
                  >
                    <LogOut className="size-3.5 shrink-0" aria-hidden />
                    <span className="min-w-0 truncate">退出登录</span>
                  </DropdownMenu.Item>
                </DropdownMenu.Content>
              </DropdownMenu.Portal>
            </DropdownMenu.Root>
          </div>
        </header>

        <main className="lp-scroll flex-1 overflow-y-auto p-4 lg:px-6 lg:py-5">
          {/* 页面级 Suspense 必须在布局内部:懒加载 fallback 只替换内容区,侧边栏不卸载 */}
          <Suspense
            fallback={
              <div className="flex h-full min-h-64 items-center justify-center">
                <Spinner />
              </div>
            }
          >
            <Outlet />
          </Suspense>
        </main>
      </div>
    </div>
  )
}
