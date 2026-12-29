/**
 * WAF 站点防护 tab:全部站点一张表,就地开关 WAF、切模式、看拦截次数、批量操作。
 * 单站开关 = PUT /waf/sites ids:[id](off→on 取全局 defaultMode 作初始 mode,on→off 保持原 mode
 * 仅置 enabled=false);批量仅统计可管理行,成功 Toast 并清空选择。写操作乐观更新、失败回滚,
 * 结束后 invalidate ['waf'] 级联刷新 status/sites/stats/events。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Globe, Info, Search, TriangleAlert } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import {
  wafApi,
  wafQk,
  type WafMode,
  type WafSiteProtection,
  type WafSitesPayload,
  type WafSitesResult,
} from '../../api/waf'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Card, CardBody, CardHeader } from '../../components/ui/Card'
import { Checkbox } from '../../components/ui/Checkbox'
import { DataTable } from '../../components/ui/DataTable'
import { EmptyState } from '../../components/ui/EmptyState'
import { ErrorState } from '../../components/ui/ErrorState'
import { SkeletonRows } from '../../components/ui/Skeleton'
import { Switch } from '../../components/ui/Switch'
import { useToast } from '../../components/ui/Toast'
import { cn } from '../../lib/format'
import { wafSiteModeMeta } from '../../lib/labels'

/** 变异入参:契约载荷 + notify(单站开关静默成功、批量才弹 Toast;notify 不上送) */
interface WafSitesPayloadVars extends WafSitesPayload {
  notify: boolean
}

/** 批量动作 → 目标 waf 配置(设为某模式即以该模式开启;关闭时 mode 不生效,沿用全局默认) */
function batchTarget(action: 'enable' | 'disable' | 'blocking' | 'detection', defaultMode: WafMode) {
  switch (action) {
    case 'enable':
      return { enabled: true, mode: defaultMode }
    case 'disable':
      return { enabled: false, mode: defaultMode }
    case 'blocking':
      return { enabled: true, mode: 'blocking' as const }
    case 'detection':
      return { enabled: true, mode: 'detection' as const }
  }
}

export function WafSitesTab({ onGoSettings }: { onGoSettings: () => void }) {
  const { toast } = useToast()
  const queryClient = useQueryClient()

  const [keyword, setKeyword] = useState('')
  const [selected, setSelected] = useState<Set<number>>(() => new Set())

  // 全局状态:信息条(全局开关/引擎)+ off→on 的默认模式兜底;与概览/抽屉共用同一查询键
  const statusQuery = useQuery({ queryKey: wafQk.status, queryFn: wafApi.status })
  const sitesQuery = useQuery({ queryKey: wafQk.sites, queryFn: wafApi.sites })

  const status = statusQuery.data
  const defaultMode: WafMode = status?.defaultMode ?? 'detection'

  const items = useMemo(() => sitesQuery.data?.items ?? [], [sitesQuery.data])
  const enabledCount = useMemo(() => items.reduce((n, it) => n + (it.waf?.enabled ? 1 : 0), 0), [items])

  /** 搜索:前端过滤 name/domains(数据量小,不做服务端筛选) */
  const filtered = useMemo(() => {
    const q = keyword.trim().toLowerCase()
    if (!q) return items
    return items.filter(
      (it) => it.name.toLowerCase().includes(q) || it.domains.some((d) => d.toLowerCase().includes(q)),
    )
  }, [items, keyword])

  /** 本视图内可管理行:勾选与全选只统计这些 */
  const manageable = useMemo(() => filtered.filter((it) => it.canManage), [filtered])
  const allSelected = manageable.length > 0 && manageable.every((it) => selected.has(it.id))
  const someSelected = !allSelected && manageable.some((it) => selected.has(it.id))

  /** 批量/单站共用写通道:乐观更新 sites 缓存,失败回滚,结束后级联失效全部 waf 查询 */
  const setSitesMutation = useMutation({
    mutationFn: async ({ notify, ...payload }: WafSitesPayloadVars) => wafApi.setSites(payload),
    onMutate: async (vars) => {
      await queryClient.cancelQueries({ queryKey: wafQk.sites })
      const previous = queryClient.getQueryData<WafSitesResult>(wafQk.sites)
      queryClient.setQueryData<WafSitesResult>(wafQk.sites, (old) =>
        old
          ? {
              items: old.items.map((it) =>
                vars.ids.includes(it.id) ? { ...it, waf: { enabled: vars.waf.enabled, mode: vars.waf.mode } } : it,
              ),
            }
          : old,
      )
      return { previous }
    },
    onSuccess: (res, vars) => {
      if (!vars.notify) return
      if (res.updated > 0) {
        const skippedNote = res.skipped.length > 0 ? `,${res.skipped.length} 个无权限跳过` : ''
        toast(`已更新 ${res.updated} 个${skippedNote}`, 'success')
        setSelected(new Set())
      } else if (res.skipped.length > 0) {
        toast(`没有站点被更新:${res.skipped.length} 个无权限跳过`, 'error')
      }
    },
    onError: (err, _vars, ctx) => {
      if (ctx?.previous) queryClient.setQueryData(wafQk.sites, ctx.previous)
      toast(err instanceof Error ? err.message : '更新失败,请重试', 'error')
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['waf'] })
    },
  })
  const mutateSetSites = setSitesMutation.mutate

  const toggleSite = useCallback(
    (site: WafSiteProtection, next: boolean) => {
      // off→on 用全局默认模式作初始 mode;on→off 保持原 mode 仅置 enabled=false
      const mode: WafMode = next ? defaultMode : (site.waf?.mode ?? defaultMode)
      mutateSetSites({ ids: [site.id], waf: { enabled: next, mode }, notify: false })
    },
    [defaultMode, mutateSetSites],
  )

  const runBatch = useCallback(
    (target: { enabled: boolean; mode: WafMode }) => {
      if (selected.size === 0) return
      mutateSetSites({ ids: [...selected], waf: target, notify: true })
    },
    [selected, mutateSetSites],
  )

  const toggleAll = useCallback(() => {
    setSelected((prev) => {
      const next = new Set(prev)
      const every = manageable.length > 0 && manageable.every((it) => prev.has(it.id))
      for (const it of manageable) {
        if (every) next.delete(it.id)
        else next.add(it.id)
      }
      return next
    })
  }, [manageable])

  const handleSelect = useCallback((id: number, checked: boolean) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (checked) next.add(id)
      else next.delete(id)
      return next
    })
  }, [])

  const batchPending = setSitesMutation.isPending

  return (
    <div className="space-y-4">
      {/* 顶部条件信息条:状态加载失败 / 引擎不可用引导卡 / 全局开关未开提示 */}
      {statusQuery.isError ? (
        <div
          role="alert"
          className="flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2.5 text-xs leading-relaxed text-danger-ink"
        >
          <TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
          <p>WAF 全局状态加载失败:{statusQuery.error instanceof Error ? statusQuery.error.message : '未知错误'}</p>
        </div>
      ) : null}
      {status && !status.available ? (
        <Card>
          <CardBody>
            <div
              role="status"
              className="flex items-start gap-2 rounded-lg bg-blue-500/10 px-3 py-2.5 text-xs leading-relaxed text-accent-ink-hi"
            >
              <Info className="mt-0.5 size-3.5 shrink-0 text-accent-ink" aria-hidden />
              <p className="min-w-0 flex-1">
                Nginx 尚未安装,WAF 内置规则不可用;请先在「站点」页安装 Nginx。
              </p>
            </div>
          </CardBody>
        </Card>
      ) : null}
      {status && status.available && !status.globalEnabled ? (
        <div
          role="status"
          className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg bg-blue-500/10 px-3 py-2.5 text-xs leading-relaxed text-accent-ink-hi"
        >
          <Info className="size-3.5 shrink-0 text-accent-ink" aria-hidden />
          <p className="min-w-0 flex-1">WAF 全局开关未打开,站点防护配置不会生效</p>
          <Button size="sm" variant="secondary" onClick={onGoSettings}>
            去全局设置
          </Button>
        </div>
      ) : null}

      <Card className="overflow-hidden">
        <CardHeader
          title="站点防护"
          description={
            sitesQuery.isPending ? '加载中…' : sitesQuery.isError ? undefined : `共 ${items.length} 个站点 · 已开启 ${enabledCount} 个`
          }
          actions={
            <>
              <div className="relative w-40 sm:w-56">
                <Search
                  className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-slate-400"
                  aria-hidden
                />
                <input
                  className="lp-input w-full pl-8 text-xs"
                  placeholder="搜索站点名 / 域名"
                  aria-label="搜索站点"
                  spellCheck={false}
                  value={keyword}
                  onChange={(e) => setKeyword(e.target.value)}
                />
              </div>
              {selected.size > 0 ? (
                <div className="flex flex-wrap items-center gap-1.5 rounded-lg bg-blue-500/10 px-2.5 py-1.5">
                  <span className="whitespace-nowrap text-xs font-medium text-accent-ink-hi">
                    已选 {selected.size} 个
                  </span>
                  <Button size="sm" variant="ghost" disabled={batchPending} onClick={() => runBatch(batchTarget('enable', defaultMode))}>
                    批量开启
                  </Button>
                  <Button size="sm" variant="ghost" disabled={batchPending} onClick={() => runBatch(batchTarget('disable', defaultMode))}>
                    批量关闭
                  </Button>
                  <Button size="sm" variant="ghost" disabled={batchPending} onClick={() => runBatch(batchTarget('blocking', defaultMode))}>
                    设为拦截模式
                  </Button>
                  <Button size="sm" variant="ghost" disabled={batchPending} onClick={() => runBatch(batchTarget('detection', defaultMode))}>
                    设为仅检测
                  </Button>
                </div>
              ) : null}
            </>
          }
        />
        {sitesQuery.isPending ? (
          <SkeletonRows rows={6} />
        ) : sitesQuery.isError ? (
          <ErrorState
            message={`站点防护列表加载失败:${sitesQuery.error instanceof Error ? sitesQuery.error.message : '未知错误'}`}
            onRetry={() => void sitesQuery.refetch()}
          />
        ) : items.length === 0 ? (
          <EmptyState icon={Globe} title="暂无站点" description="先在「网站」中创建站点" />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon={Search}
            title="没有匹配的站点"
            description="换个关键词试试"
            action={
              <Button size="sm" variant="secondary" onClick={() => setKeyword('')}>
                清空搜索
              </Button>
            }
          />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
            mobileCards
              data={filtered}
              rowKey={(site) => site.id}
              rowClassName={(site) => (!site.siteEnabled ? 'opacity-60' : undefined)}
              columns={[
                {
                  id: 'select',
                  header: (
                    <Checkbox
                      checked={allSelected ? true : someSelected ? 'indeterminate' : false}
                      disabled={manageable.length === 0}
                      ariaLabel="全选可管理站点"
                      onChange={toggleAll}
                    />
                  ),
                  headerClassName: 'w-10',
                  cellClassName: 'w-10',
                  cell: (site) => (
                    <Checkbox
                      checked={selected.has(site.id)}
                      disabled={!site.canManage}
                      ariaLabel={`选择站点 ${site.name}`}
                      onChange={(checked) => handleSelect(site.id, checked)}
                    />
                  ),
                },
                {
                  id: 'name',
                  header: '站点',
                  accessor: (site) => site.name,
                  cellClassName: 'max-w-56',
                  cell: (site) => (
                    <>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="min-w-0 truncate font-medium text-slate-900" title={site.name}>
                          {site.name}
                        </span>
                        {site.shared ? <Badge tone="cyan">共享</Badge> : null}
                        {!site.siteEnabled ? <Badge tone="slate">已停用</Badge> : null}
                      </div>
                      <p className="mt-0.5 truncate text-xs text-slate-400" title={site.domains.join('、')}>
                        {site.domains[0] ?? `#${site.id}`}
                      </p>
                    </>
                  ),
                },
                {
                  id: 'blockedCount',
                  header: '拦截次数',
                  accessor: (site) => site.blockedCount,
                  headerClassName: 'hidden sm:table-cell',
                  cellClassName: 'hidden sm:table-cell',
                  cell: (site) => (
                    <span
                      className={cn(
                        'tabular-nums',
                        site.blockedCount > 0 ? 'font-medium text-danger-ink' : 'text-slate-500',
                      )}
                    >
                      {site.blockedCount}
                    </span>
                  ),
                },
                {
                  id: 'eventCount',
                  header: '事件总数',
                  accessor: (site) => site.eventCount,
                  headerClassName: 'hidden md:table-cell',
                  cellClassName: 'hidden md:table-cell',
                  cell: (site) => <span className="tabular-nums text-slate-500">{site.eventCount}</span>,
                },
                {
                  id: 'mode',
                  header: '模式',
                  accessor: (site) => wafSiteModeMeta(site.waf).label,
                  cell: (site) => {
                    const modeMeta = wafSiteModeMeta(site.waf)
                    return <Badge tone={modeMeta.tone}>{modeMeta.label}</Badge>
                  },
                },
                {
                  id: 'enabled',
                  header: '状态',
                  accessor: (site) => Number(site.waf?.enabled ?? false),
                  cell: (site) => (
                    <span title={site.canManage ? undefined : '无该站点的管理权限'}>
                      <Switch
                        checked={site.waf?.enabled ?? false}
                        disabled={
                          !site.canManage ||
                          (batchPending && (setSitesMutation.variables?.ids.includes(site.id) ?? false))
                        }
                        label={`站点 ${site.name} WAF 防护开关`}
                        onChange={(checked) => toggleSite(site, checked)}
                      />
                    </span>
                  ),
                },
                {
                  id: 'actions',
                  header: '操作',
                  cell: (site) => (
                    <Link
                      to={`/waf?tab=events&siteId=${site.id}`}
                      className="inline-flex whitespace-nowrap rounded text-xs font-medium text-accent-ink transition-colors hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                    >
                      拦截记录
                    </Link>
                  ),
                },
              ]}
            />
          </div>
        )}
      </Card>
    </div>
  )
}
