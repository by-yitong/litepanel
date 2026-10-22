import { useQuery } from '@tanstack/react-query'
import { PackageOpen, Search } from 'lucide-react'
import { useCallback, useDeferredValue, useMemo, useState } from 'react'
import { sysstoreApi, sysstoreQk } from '../../api/sysstore'
import type { SysAppView } from '../../api/sysstore'
import { StoreGridSkeleton } from '../store/StoreGridSkeleton'
import { Card } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { cn } from '../../lib/format'
import { CapabilityBanner } from './CapabilityBanner'
import { SysAppCard } from './SysAppCard'
import { SysInstallDrawer } from './SysInstallDrawer'
import { SysUninstallDialog } from './SysUninstallDialog'

/** 系统软件页签内容:能力横幅 + 搜索/分类 + 目录网格;查询与状态独立持有 */
export function SysStoreSection() {
  const [search, setSearch] = useState('')
  const [category, setCategory] = useState('全部')
  const [drawerApp, setDrawerApp] = useState<SysAppView | null>(null)
  const [uninstallApp, setUninstallApp] = useState<SysAppView | null>(null)

  // 搜索过滤走 deferred 值:输入框始终即时响应,网格重渲染可被中断
  const deferredSearch = useDeferredValue(search)

  const capabilityQuery = useQuery({
    queryKey: sysstoreQk.capability,
    queryFn: sysstoreApi.capability,
  })
  const appsQuery = useQuery({
    queryKey: sysstoreQk.apps,
    queryFn: sysstoreApi.list,
    // 存在安装中的软件时 3 秒轮询,结束后自动停止
    refetchInterval: (query) =>
      query.state.data?.some((a) => a.installed?.status === 'installing') ? 3000 : false,
  })

  const apps = useMemo(() => appsQuery.data ?? [], [appsQuery.data])
  const capability = capabilityQuery.data

  const canInstall = capability != null && capability.pm !== 'none' && capability.privileged
  const installHint = !canInstall
    ? capability?.pm === 'none'
      ? '未检测到受支持的包管理器,无法安装'
      : capability
        ? '面板进程缺少 root / 免密 sudo 权限,无法安装'
        : '能力检测未完成,暂不能安装'
    : ''

  // 分类 pill 从目录数据聚合,不写死空类
  const categoryTabs = useMemo(() => {
    const order: string[] = []
    const counts = new Map<string, number>()
    for (const a of apps) {
      if (!counts.has(a.category)) order.push(a.category)
      counts.set(a.category, (counts.get(a.category) ?? 0) + 1)
    }
    counts.set('全部', apps.length)
    return { tabs: ['全部', ...order] as readonly string[], counts }
  }, [apps])

  const filtered = useMemo(() => {
    const q = deferredSearch.trim().toLowerCase()
    return apps.filter(
      (a) =>
        (category === '全部' || a.category === category) &&
        (q === '' ||
          a.name.toLowerCase().includes(q) ||
          a.id.toLowerCase().includes(q) ||
          a.description.toLowerCase().includes(q)),
    )
  }, [apps, category, deferredSearch])

  const openDrawer = useCallback((app: SysAppView) => setDrawerApp(app), [])
  const closeDrawer = useCallback(() => setDrawerApp(null), [])
  const openUninstall = useCallback((app: SysAppView) => setUninstallApp(app), [])
  const closeUninstall = useCallback(() => setUninstallApp(null), [])

  return (
    <div className="space-y-4">
      <CapabilityBanner
        capability={capability}
        isPending={capabilityQuery.isPending}
        isError={capabilityQuery.isError}
        error={capabilityQuery.error}
        onRetry={() => void capabilityQuery.refetch()}
      />

      {/* 工具卡:搜索 + 分类 tab */}
      <Card className="p-4">
        <div className="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
          <div className="relative w-full max-w-xs">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-slate-400"
              aria-hidden
            />
            <input
              className="lp-input pl-9"
              type="search"
              aria-label="搜索系统软件"
              placeholder="搜索名称或描述"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="软件分类">
            {categoryTabs.tabs.map((tab) => {
              const active = category === tab
              const count = categoryTabs.counts.get(tab)
              return (
                <button
                  key={tab}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setCategory(tab)}
                  className={cn(
                    'rounded-full px-3 py-1.5 text-xs font-medium transition-colors',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                    active ? 'bg-blue-600 text-white' : 'bg-raised text-slate-600 hover:text-slate-800',
                  )}
                >
                  {tab}
                  {typeof count === 'number' ? (
                    <span className={cn('ml-1', active ? 'text-blue-100' : 'text-slate-400')}>{count}</span>
                  ) : null}
                </button>
              )
            })}
          </div>
          {apps.length > 0 ? (
            <p className="shrink-0 text-xs text-slate-400">目录共 {apps.length} 个软件</p>
          ) : null}
        </div>
      </Card>

      {appsQuery.isPending ? <StoreGridSkeleton /> : null}

      {appsQuery.isError ? (
        <Card>
          <ErrorState
            message={`系统软件目录加载失败:${appsQuery.error instanceof Error ? appsQuery.error.message : '未知错误'}`}
            onRetry={() => void appsQuery.refetch()}
          />
        </Card>
      ) : null}

      {appsQuery.isSuccess && filtered.length === 0 ? (
        <Card>
          <EmptyState
            icon={PackageOpen}
            title={apps.length === 0 ? '目录为空' : '没有匹配的软件'}
            description={
              apps.length === 0
                ? '面板未内置系统软件目录,请检查面板版本'
                : '换个关键词,或切换分类试试'
            }
          />
        </Card>
      ) : null}

      {filtered.length > 0 ? (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
          {filtered.map((app) => (
            <SysAppCard
              key={app.id}
              app={app}
              canInstall={canInstall}
              installHint={installHint}
              onInstall={openDrawer}
              onUninstall={openUninstall}
            />
          ))}
        </div>
      ) : null}

      {/* 按需挂载:关闭即卸载,表单状态随之重置 */}
      {drawerApp ? <SysInstallDrawer key={drawerApp.id} app={drawerApp} onClose={closeDrawer} /> : null}
      {uninstallApp ? (
        <SysUninstallDialog key={uninstallApp.id} app={uninstallApp} onClose={closeUninstall} />
      ) : null}
    </div>
  )
}
