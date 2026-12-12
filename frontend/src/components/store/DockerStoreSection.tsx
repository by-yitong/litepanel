import { useQuery } from '@tanstack/react-query'
import { Search, Store } from 'lucide-react'
import { useCallback, useDeferredValue, useMemo, useState } from 'react'
import { storeApi, storeQk } from '../../api/store'
import type { StoreAppSummary } from '../../api/store'
import { Card } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { Pagination } from '../ui/Pagination'
import { Switch } from '../ui/Switch'
import { cn } from '../../lib/format'
import { STORE_CATEGORIES } from './category'
import { StoreAppCard } from './StoreAppCard'
import { StoreGridSkeleton } from './StoreGridSkeleton'
import { StoreInstallDrawer } from './StoreInstallDrawer'

/** 分类 tab:全部 + 目录固定分类 */
const CATEGORY_TABS: readonly string[] = ['全部', ...STORE_CATEGORIES]

/** 商店分页每页条数(12 可被 2/3 列网格整除,翻页不留半行) */
const PAGE_SIZE = 12

/** Docker 应用商店页签内容:由 StorePage 按需挂载,状态与查询独立持有 */
export function DockerStoreSection() {
  const [search, setSearch] = useState('')
  const [category, setCategory] = useState('全部')
  const [installedOnly, setInstalledOnly] = useState(false)
  const [page, setPage] = useState(1)
  const [drawerApp, setDrawerApp] = useState<StoreAppSummary | null>(null)

  // 搜索过滤走 deferred 值:输入框始终即时响应,网格重渲染可被中断
  const deferredSearch = useDeferredValue(search)

  const appsQuery = useQuery({ queryKey: storeQk.apps, queryFn: storeApi.list })
  const apps = useMemo(() => appsQuery.data ?? [], [appsQuery.data])

  const categoryCounts = useMemo(() => {
    const counts = new Map<string, number>()
    for (const a of apps) counts.set(a.category, (counts.get(a.category) ?? 0) + 1)
    counts.set('全部', apps.length)
    return counts
  }, [apps])

  const filtered = useMemo(() => {
    const q = deferredSearch.trim().toLowerCase()
    return apps.filter(
      (a) =>
        (category === '全部' || a.category === category) &&
        (!installedOnly || a.installed.length > 0) &&
        (q === '' ||
          a.name.toLowerCase().includes(q) ||
          a.id.toLowerCase().includes(q) ||
          a.description.toLowerCase().includes(q)),
    )
  }, [apps, category, installedOnly, deferredSearch])

  // 过滤结果收缩时夹回最后一页(如同步刷新后应用变少)
  const totalPages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE))
  const safePage = Math.min(page, totalPages)
  const paged = useMemo(
    () => filtered.slice((safePage - 1) * PAGE_SIZE, safePage * PAGE_SIZE),
    [filtered, safePage],
  )

  const openDrawer = useCallback((app: StoreAppSummary) => setDrawerApp(app), [])
  const closeDrawer = useCallback(() => setDrawerApp(null), [])

  return (
    <div className="space-y-4">
      {/* 工具卡:搜索 + 分类 tab + 已装过滤 */}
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
              aria-label="搜索应用"
              placeholder="搜索名称或描述"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
            />
          </div>
          <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="应用分类">
            {CATEGORY_TABS.map((tab) => {
              const active = category === tab
              const count = categoryCounts.get(tab)
              return (
                <button
                  key={tab}
                  type="button"
                  aria-pressed={active}
                  onClick={() => {
                    setCategory(tab)
                    setPage(1)
                  }}
                  className={cn(
                    'rounded-full px-3 py-1.5 text-xs font-medium transition-colors',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                    active
                      ? 'bg-blue-600 text-white'
                      : 'bg-raised text-slate-600 hover:text-slate-800',
                  )}
                >
                  {tab}
                  {typeof count === 'number' ? (
                    <span className={cn('ml-1', active ? 'text-blue-100' : 'text-slate-400')}>
                      {count}
                    </span>
                  ) : null}
                </button>
              )
            })}
          </div>
          <div className="flex shrink-0 items-center gap-4">
            <label className="flex items-center gap-2 text-xs font-medium text-slate-600">
              <Switch
                checked={installedOnly}
                onChange={(v) => {
                  setInstalledOnly(v)
                  setPage(1)
                }}
                label="仅看已安装"
              />
              仅看已安装
            </label>
            {apps.length > 0 ? (
              <span className="text-xs text-slate-400">目录共 {apps.length} 个应用</span>
            ) : null}
          </div>
        </div>
      </Card>

      {appsQuery.isPending ? <StoreGridSkeleton /> : null}

      {appsQuery.isError ? (
        <Card>
          <ErrorState
            message={`商店目录加载失败:${appsQuery.error instanceof Error ? appsQuery.error.message : '未知错误'}`}
            onRetry={() => void appsQuery.refetch()}
          />
        </Card>
      ) : null}

      {appsQuery.isSuccess && filtered.length === 0 ? (
        <Card>
          <EmptyState
            icon={Store}
            title={apps.length === 0 ? '目录为空' : '没有匹配的应用'}
            description={
              apps.length === 0
                ? '面板未内置应用目录,请检查面板版本'
                : '换个关键词,或切换分类 / 关闭过滤试试'
            }
          />
        </Card>
      ) : null}

      {filtered.length > 0 ? (
        <>
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
            {paged.map((app) => (
              <StoreAppCard key={app.id} app={app} onInstall={openDrawer} />
            ))}
          </div>
          {totalPages > 1 ? (
            <Card className="px-0 py-0">
              <Pagination page={safePage} pageSize={PAGE_SIZE} total={filtered.length} onChange={setPage} />
            </Card>
          ) : null}
        </>
      ) : null}

      {/* 按需挂载:关闭即卸载,表单状态随之重置 */}
      {drawerApp ? (
        <StoreInstallDrawer key={drawerApp.id} app={drawerApp} onClose={closeDrawer} />
      ) : null}
    </div>
  )
}
