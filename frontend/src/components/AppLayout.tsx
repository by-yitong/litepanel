import { Dialog as DialogPrimitive, DropdownMenu } from 'radix-ui'
import { ChevronDown, KeyRound, LogOut, Menu, Moon, Palette, PanelLeftClose, PanelLeftOpen, Sun } from 'lucide-react'
import { Suspense, useCallback, useEffect, useState } from 'react'
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { api, clearToken } from '../api/client'
import { useMe } from '../hooks/useMe'
import { cn } from '../lib/format'
import { mergeNav, NAV_ITEMS, type NavItem } from '../lib/nav'
import { BrandLogo } from './BrandLogo'
import { ChangePasswordDialog } from './settings/ChangePasswordDialog'
import { TasksBadge } from './tasks/TasksBadge'
import { Badge } from './ui/Badge'
import { Button } from './ui/Button'
import { Spinner } from './ui/Spinner'
import { useTheme } from './ui/ThemeProvider'
import { Tip } from './ui/Tooltip'

/** adminOnly 语义:仅管理员可见的导航项(如 /processes),非 admin 在 AppLayout 过滤 */
type NavItemMaybeAdmin = NavItem & { adminOnly?: boolean }

/** 抽屉退场动画 200ms,跳转延到动画结束后,避免滑出期间页面已切换的闪变 */
const NAV_EXIT_MS = 220

/** 桌面侧栏收起状态持久化键:'1'=收起为图标栏,刷新保持 */
const SIDEBAR_COLLAPSED_KEY = 'litepanel-sidebar-collapsed'

function initialSidebarCollapsed(): boolean {
  try {
    return localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1'
  } catch {
    return false
  }
}

/** 侧栏导航项(桌面侧栏与移动抽屉共用):active 实底填充,hover 走 on-chrome 系令牌;
 *  collapsed(仅桌面图标栏)只显图标居中,悬停 tooltip 显示名称,选中态不变 */
function SidebarNavLink({
  id,
  label,
  icon: Icon,
  end,
  collapsed = false,
  onNavigate,
}: NavItemMaybeAdmin & { collapsed?: boolean; onNavigate?: (to: string) => void }) {
  const link = (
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
          'flex items-center gap-3 rounded-lg py-2 text-sm font-medium transition-colors',
          collapsed ? 'w-full justify-center px-0' : 'px-3',
          'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
          isActive
            ? 'bg-blue-600 text-white'
            : 'text-on-chrome-muted hover:bg-raised-hover hover:text-on-chrome',
        )
      }
    >
      <Icon className={collapsed ? 'size-5 shrink-0' : 'size-4 shrink-0'} aria-hidden />
      {collapsed ? null : <span className="whitespace-nowrap">{label}</span>}
    </NavLink>
  )
  return collapsed ? (
    <Tip side="right" content={label}>
      {link}
    </Tip>
  ) : (
    link
  )
}

export function AppLayout() {
  const navigate = useNavigate()
  const location = useLocation()
  const { me, isAdmin } = useMe()
  const { theme, toggle, applyServerAppearance } = useTheme()
  const [navOpen, setNavOpen] = useState(false)
  const [passwordOpen, setPasswordOpen] = useState(false)
  const [sidebarCollapsed, setSidebarCollapsed] = useState(initialSidebarCollapsed)

  const toggleSidebar = useCallback(() => {
    setSidebarCollapsed((prev) => {
      try {
        localStorage.setItem(SIDEBAR_COLLAPSED_KEY, prev ? '0' : '1')
      } catch {
        /* 存储不可用时仅当前会话生效 */
      }
      return !prev
    })
  }, [])

  // 登录后应用服务端外观(authMe.appearance;每用户仅同步一次,本地预览不被 refetch 回滚)
  useEffect(() => {
    if (me) applyServerAppearance(me.id, me.appearance ?? null)
  }, [me, applyServerAppearance])

  const navItems = (mergeNav(me?.navPrefs) as NavItemMaybeAdmin[]).filter(
    (item) => !item.adminOnly || isAdmin,
  )

  // 页标题在顶栏左侧显示(与用户头像同一行),内容区不再占一行大标题;
  // 按路由最长前缀匹配导航项(概览 / 精确匹配),详情页归属其父级导航
  const pageTitle =
    [...NAV_ITEMS]
      .sort((a, b) => b.id.length - a.id.length)
      .find((item) =>
        item.id === '/'
          ? location.pathname === '/'
          : location.pathname === item.id || location.pathname.startsWith(`${item.id}/`),
      )?.label ?? 'LitePanel'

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
      {/* 桌面侧栏(墨色,≥lg);<lg 隐藏,导航由顶栏汉堡 + 抽屉接管。
          可收起为图标栏(w-60↔w-16,200ms 宽度过渡,内容区 flex 随之伸缩);
          overflow-hidden 防过渡期间文字溢出/换行跳动(tooltip 走 Portal 不受裁剪) */}
      <aside
        className={cn(
          'hidden shrink-0 flex-col overflow-hidden bg-chrome lg:flex',
          'transition-[width] duration-200 ease-out motion-reduce:transition-none',
          sidebarCollapsed ? 'w-16' : 'w-60',
        )}
      >
        <div
          className={cn(
            'flex h-14 shrink-0 items-center gap-2.5',
            sidebarCollapsed ? 'justify-center px-0' : 'px-4',
          )}
        >
          <BrandLogo size={32} />
          {sidebarCollapsed ? null : (
            <>
              <span className="whitespace-nowrap text-sm font-semibold tracking-wide text-on-chrome">
                LitePanel
              </span>
              {/* 任务徽标:点击弹任务列表;收起时移到底部图标列,入口不丢 */}
              <TasksBadge />
            </>
          )}
        </div>
        <nav className="lp-scroll flex-1 space-y-1 overflow-y-auto px-2 py-3" aria-label="主导航">
          {navItems.map(({ id, label, icon, end }) => (
            <SidebarNavLink
              key={id}
              id={id}
              label={label}
              icon={icon}
              end={end}
              collapsed={sidebarCollapsed}
            />
          ))}
        </nav>
        {/* 侧栏底部:收起时任务徽标 + 展开按钮竖排居中;展开时收起按钮靠右 */}
        <div
          className={cn(
            'flex shrink-0 flex-col gap-1 px-2 py-3',
            sidebarCollapsed ? 'items-center' : 'items-end',
          )}
        >
          {sidebarCollapsed ? (
            <div className="flex">
              <TasksBadge />
            </div>
          ) : null}
          <Tip side="right" content={sidebarCollapsed ? '展开菜单' : '收起菜单'}>
            <button
              type="button"
              onClick={toggleSidebar}
              aria-label={sidebarCollapsed ? '展开菜单' : '收起菜单'}
              aria-expanded={!sidebarCollapsed}
              className={cn(
                'lp-icon-btn flex size-9 items-center justify-center rounded-lg transition-colors',
                'text-on-chrome-muted hover:bg-raised-hover hover:text-on-chrome',
                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
              )}
            >
              {sidebarCollapsed ? (
                <PanelLeftOpen className="size-4" aria-hidden />
              ) : (
                <PanelLeftClose className="size-4" aria-hidden />
              )}
            </button>
          </Tip>
        </div>
      </aside>

      {/* 移动导航抽屉(<lg):左滑面板,Esc / 遮罩点击 / 选中导航项后关闭 */}
      <DialogPrimitive.Root open={navOpen} onOpenChange={setNavOpen}>
        <DialogPrimitive.Portal>
          <DialogPrimitive.Overlay className="lp-overlay fixed inset-0 z-40 bg-black/60" />
          <DialogPrimitive.Content
            className={cn(
              'lp-nav-panel fixed inset-y-0 left-0 z-40 flex w-72 max-w-[85%] flex-col bg-chrome shadow-2xl outline-none',
              'pl-[max(0.75rem,env(safe-area-inset-left))] pb-[max(0.75rem,env(safe-area-inset-bottom))]',
              'focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-blue-400',
            )}
            /* 无 Description,显式置空避免 Radix 控制台告警 */
            aria-describedby={undefined}
          >
            <DialogPrimitive.Title className="sr-only">主导航</DialogPrimitive.Title>
            <div className="flex h-14 shrink-0 items-center gap-2.5 pr-4">
              <BrandLogo size={32} />
              <span className="text-sm font-semibold tracking-wide text-on-chrome">LitePanel</span>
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
              </DialogPrimitive.Content>
        </DialogPrimitive.Portal>
      </DialogPrimitive.Root>

      <div className="flex min-w-0 flex-1 flex-col">
        {/* 顶栏(高度 h-14 与 TerminalPage 的 100dvh 计算耦合,勿改) */}
        <header className="lp-topbar flex h-14 shrink-0 items-center justify-between gap-3 bg-canvas px-4 lg:px-6">
          {/* 左:页标题(移动端带汉堡);侧栏收起时标题紧随图标栏,不留空缺 */}
          <div className="flex min-w-0 items-center gap-1">
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setNavOpen(true)}
              aria-label="打开导航"
              className="lp-icon-btn -ml-2 size-8 !p-0 lg:hidden"
            >
              <Menu className="size-5" />
            </Button>
            <h1 className="truncate text-base font-semibold tracking-tight text-slate-900">
              {pageTitle}
            </h1>
          </div>
          <div className="ml-auto flex min-w-0 items-center gap-2">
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
                  <span className="max-w-16 truncate text-sm font-medium text-slate-800 sm:max-w-32">
                    {me?.username ?? '…'}
                  </span>
                  <ChevronDown className="size-3.5 shrink-0 text-slate-500" aria-hidden />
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
                    onSelect={() => navigate('/settings?section=appearance')}
                    className="flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-xs text-slate-700 outline-none data-[highlighted]:bg-raised-hover"
                  >
                    <Palette className="size-3.5 shrink-0" aria-hidden />
                    <span className="min-w-0 truncate">外观</span>
                  </DropdownMenu.Item>
                  <DropdownMenu.Item
                    onSelect={() => setPasswordOpen(true)}
                    className="flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-xs text-slate-700 outline-none data-[highlighted]:bg-raised-hover"
                  >
                    <KeyRound className="size-3.5 shrink-0" aria-hidden />
                    <span className="min-w-0 truncate">修改密码</span>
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

        <ChangePasswordDialog open={passwordOpen} onClose={() => setPasswordOpen(false)} />

        <main className="lp-scroll min-w-0 flex-1 overflow-x-clip overflow-y-auto p-4 lg:px-6 lg:py-5">
          {/* 页面级 Suspense 必须在布局内部:懒加载 fallback 只替换内容区,侧边栏不卸载 */}
          <Suspense
            fallback={
              <div className="flex h-full min-h-64 items-center justify-center">
                <Spinner />
              </div>
            }
          >
            <div key={location.pathname} className="lp-page-in min-w-0 max-w-full">
              <Outlet />
            </div>
          </Suspense>
        </main>
      </div>
    </div>
  )
}
