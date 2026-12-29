/**
 * Docker 页「绑定域名」tab:Docker 项目站点(type=docker)的完整管理入口,
 * 由站点页迁移而来——存量 docker 站点在此列表展示(域名/关联应用与端口/HTTPS/启停),
 * 新建绑定复用 SiteDialog(defaultType='docker',选应用/填域名/HTTPS 三态与站点弹窗一致),
 * 编辑复用 SiteConfigDialog 全部配置页(域名/SSL/WAF/重定向等),启停/删除与共享权限语义不变。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Boxes, ExternalLink, Globe, Plus, RotateCw, Settings2, Trash2 } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { api, qk } from '../../api/client'
import type { Site, SiteOperation } from '../../api/types'
import { useMe } from '../../hooks/useMe'
import { cn } from '../../lib/format'
import { sharePermMeta } from '../../lib/labels'
import { SiteConfigDialog } from '../sites/SiteConfigDialog'
import { SiteDialog } from '../sites/SiteDialog'
import { effectiveSiteType, httpsModeMeta, siteCanManage } from '../sites/site-meta'
import { Badge } from '../ui/Badge'
import { Button, IconLink } from '../ui/Button'
import { Card } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { SkeletonRows } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/Toast'

/** 被共享但后端未回传 sharedPerms 时的兜底(最保守:仅查看,与 site-meta 一致) */
const VIEW_ONLY_PERMS = ['view']

/** 站点访问地址(与站点页一致):完整 URL 原样、:端口 拼当前主机、域名/IP:端口 拼 http:// */
function siteVisitUrl(domain: string): string | null {
  const d = domain.trim()
  if (!d) return null
  if (/^https?:\/\//i.test(d)) return d
  if (d.startsWith(':')) return `http://${window.location.hostname}${d}`
  return `http://${d}`
}

export function DockerSitesTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { isAdmin } = useMe()

  const [createOpen, setCreateOpen] = useState(false)
  const [configTarget, setConfigTarget] = useState<Site | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Site | null>(null)
  const [pendingSiteId, setPendingSiteId] = useState<number | null>(null)

  const sitesQuery = useQuery({ queryKey: qk.sites, queryFn: api.listSites })
  const appsQuery = useQuery({ queryKey: qk.apps, queryFn: api.listApps, staleTime: 60_000 })
  // 新建绑定依赖 Nginx;未安装时禁用入口并提示(存量列表照常展示)
  const nginxQuery = useQuery({ queryKey: qk.nginxStatus, queryFn: api.nginxStatus, staleTime: 30_000 })
  const nginxInstalled = nginxQuery.data?.installed === true

  const dockerSites = useMemo(
    () => (sitesQuery.data ?? []).filter((site) => effectiveSiteType(site) === 'docker'),
    [sitesQuery.data],
  )
  const appNameById = useMemo(() => {
    const map = new Map<number, string>()
    for (const app of appsQuery.data ?? []) map.set(app.id, app.name)
    return map
  }, [appsQuery.data])
  const showOwnerColumn = isAdmin === true || dockerSites.some((s) => s.shared === true)

  const toggleMutation = useMutation({
    mutationFn: ({ id, operation }: { id: number; operation: SiteOperation }) => api.siteOperation(id, operation),
    onMutate: ({ id }) => setPendingSiteId(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.sites })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingSiteId(null),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteSite(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.sites })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const handleToggle = useCallback(
    (id: number, operation: SiteOperation) => {
      toggleMutation.mutate({ id, operation })
    },
    [toggleMutation.mutate],
  )
  const closeCreateDialog = useCallback(() => setCreateOpen(false), [])
  const closeConfigDialog = useCallback(() => setConfigTarget(null), [])

  const newBindButton = (
    <Button
      variant="primary"
      size="sm"
      className="shrink-0"
      disabled={!nginxInstalled}
      title={nginxInstalled ? undefined : '尚未安装 Nginx,请先到站点页安装'}
      onClick={() => setCreateOpen(true)}
    >
      <Plus className="size-3.5" />
      新建绑定
    </Button>
  )

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-sm text-slate-500">共 {dockerSites.length} 个</p>
        <div className="ms-auto flex flex-wrap items-center gap-2">
          <Button
            variant="secondary"
            size="sm"
            className="shrink-0"
            loading={sitesQuery.isFetching}
            title="刷新列表"
            onClick={() => void sitesQuery.refetch()}
          >
            <RotateCw className="size-3.5" />
            刷新
          </Button>
          {newBindButton}
        </div>
      </div>

      {!nginxQuery.isPending && !nginxInstalled ? (
        <p className="rounded-lg bg-blue-500/10 px-4 py-2.5 text-xs text-accent-ink-hi">
          尚未安装 Nginx,请先到「站点」页安装。
        </p>
      ) : null}

      <Card className="overflow-hidden">
        {sitesQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : sitesQuery.isError ? (
          <ErrorState
            message={`Docker 站点列表加载失败:${sitesQuery.error instanceof Error ? sitesQuery.error.message : '未知错误'}`}
            onRetry={() => void sitesQuery.refetch()}
          />
        ) : dockerSites.length === 0 ? (
          <EmptyState
            icon={Globe}
            title="暂无绑定域名"
            action={newBindButton}
          />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              data={dockerSites}
              rowKey={(site) => site.id}
              columns={[
                {
                  id: 'domains',
                  header: '域名',
                  accessor: (site) => site.domains[0] ?? '',
                  cell: (site) => (
                    <div className="space-y-0.5">
                      {site.domains.map((d, i) => {
                        const url = siteVisitUrl(d)
                        return (
                          <div key={`${d}-${i}`} className="flex items-center gap-1">
                            <button
                              type="button"
                              title={`配置站点 ${d}${i === 0 ? '(主域名)' : ''}`}
                              onClick={() => setConfigTarget(site)}
                              className={cn(
                                'max-w-48 truncate text-left transition-colors hover:text-blue-600 hover:underline',
                                i === 0 ? 'font-medium text-slate-900' : 'text-xs text-slate-500',
                              )}
                            >
                              {d}
                            </button>
                            {url ? (
                              <IconLink label={`访问 ${d}`} href={url}>
                                <ExternalLink className="size-3.5" />
                              </IconLink>
                            ) : null}
                          </div>
                        )
                      })}
                    </div>
                  ),
                },
                ...(showOwnerColumn
                  ? [
                      {
                        id: 'owner',
                        header: '归属',
                        accessor: (site: Site) => site.ownerUsername,
                        cell: (site: Site) => {
                          if (!(isAdmin === true || site.shared === true)) return null
                          const sharedPerms = site.shared ? (site.sharedPerms ?? VIEW_ONLY_PERMS) : null
                          const sharedTitle =
                            sharedPerms != null
                              ? `共享权限:${sharedPerms.map((perm) => sharePermMeta(perm).label).join('、')}`
                              : undefined
                          return (
                            <div className="flex flex-wrap items-center gap-1.5">
                              {site.shared ? (
                                <span title={sharedTitle}>
                                  <Badge tone="cyan">共享</Badge>
                                </span>
                              ) : null}
                              <Badge tone="slate">{site.ownerUsername}</Badge>
                            </div>
                          )
                        },
                      },
                    ]
                  : []),
                {
                  id: 'upstream',
                  header: '关联应用 / 端口',
                  accessor: (site) =>
                    site.upstreamAppId != null
                      ? (appNameById.get(site.upstreamAppId) ?? site.upstream)
                      : site.upstream,
                  cell: (site) => {
                    const appName =
                      site.upstreamAppId != null ? (appNameById.get(site.upstreamAppId) ?? null) : null
                    return (
                      <div className="space-y-0.5">
                        {appName != null ? (
                          <span className="inline-flex items-center gap-1.5 text-slate-700">
                            <Boxes className="size-3.5 shrink-0 text-accent-ink" aria-hidden />
                            {appName}
                          </span>
                        ) : null}
                        <span className="block max-w-44 truncate font-mono text-xs" title={site.upstream}>
                          {site.upstream || '—'}
                        </span>
                      </div>
                    )
                  },
                },
                {
                  id: 'https',
                  header: 'HTTPS',
                  accessor: (site) => site.httpsMode,
                  cell: (site) => {
                    const httpsMeta = httpsModeMeta[site.httpsMode] ?? {
                      label: site.httpsMode,
                      tone: 'slate' as const,
                    }
                    return <Badge tone={httpsMeta.tone}>{httpsMeta.label}</Badge>
                  },
                },
                {
                  id: 'enabled',
                  header: '启用',
                  accessor: (site) => Number(site.enabled),
                  cell: (site) =>
                    siteCanManage(site) ? (
                      <Switch
                        checked={site.enabled}
                        disabled={pendingSiteId === site.id}
                        label={`启用站点 ${site.domains[0]}`}
                        onChange={(checked) => handleToggle(site.id, checked ? 'enable' : 'disable')}
                      />
                    ) : (
                      <span className="text-xs text-slate-400" title="共享权限不含「修改」,无法启停">
                        —
                      </span>
                    ),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (site) => {
                    const sharedPerms = site.shared ? (site.sharedPerms ?? VIEW_ONLY_PERMS) : null
                    const canDelete = sharedPerms === null || sharedPerms.includes('delete')
                    return (
                      <div className="flex flex-wrap justify-end gap-1.5">
                        <Button size="sm" variant="secondary" onClick={() => setConfigTarget(site)}>
                          <Settings2 className="size-3.5" />
                          配置
                        </Button>
                        {canDelete ? (
                          <Button
                            size="sm"
                            variant="danger"
                            disabled={pendingSiteId === site.id}
                            onClick={() => setDeleteTarget(site)}
                          >
                            <Trash2 className="size-3.5" />
                            删除
                          </Button>
                        ) : null}
                      </div>
                    )
                  },
                },
              ]}
            />
          </div>
        )}
      </Card>

      {/* 新建绑定:复用建站弹窗并锁定 Docker 项目类型(选应用/域名/HTTPS 与站点弹窗一致) */}
      <SiteDialog open={createOpen} defaultType="docker" onClose={closeCreateDialog} />

      {/* 站点配置面板:与站点页同一组件,全部配置页可用 */}
      {configTarget ? <SiteConfigDialog site={configTarget} onClose={closeConfigDialog} /> : null}

      <ConfirmDialog
        open={deleteTarget !== null}
        title={`删除绑定「${deleteTarget?.domains[0] ?? ''}」`}
        description="将从 Nginx 配置中移除该站点并删除记录,不可恢复;Docker 应用本身不受影响。"
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (deleteTarget) deleteMutation.mutate(deleteTarget.id)
          setDeleteTarget(null)
        }}
        onClose={() => setDeleteTarget(null)}
      />
    </div>
  )
}
