/**
 * 未关联容器的存量域名绑定兜底区:仅当存在匹配不到在场容器的 type=docker 绑定时出现
 * (容器已删/Docker 未安装/早期手填 upstream 未关联应用),保证去掉独立「绑定域名」tab
 * 后存量绑定仍可见;无此类绑定时不渲染,不占版面。
 * 管理入口仍是应用配置的「域名绑定」分区(有应用时跳过去);无对应应用的绑定没有配置页,
 * 只提供解绑(删站点记录)清理。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Settings2, Unlink } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, qk } from '../../api/client'
import type { Site } from '../../api/types'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { useToast } from '../ui/Toast'
import { DockerBoundDomains } from './DockerBoundDomains'
import { dockerSitesOf, orphanDockerSites, siteCanDelete } from './docker-domain'

export function DockerOrphanDomains({
  presentAppIds,
}: {
  /** 当前有容器在场的应用 id;其绑定已在容器行内展示,不在此重复 */
  presentAppIds: ReadonlySet<number>
}) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const sitesQuery = useQuery({ queryKey: qk.sites, queryFn: api.listSites })
  const appsQuery = useQuery({ queryKey: qk.apps, queryFn: api.listApps, staleTime: 60_000 })
  const [unbindTarget, setUnbindTarget] = useState<Site | null>(null)

  const orphans = useMemo(
    () => orphanDockerSites(dockerSitesOf(sitesQuery.data), appsQuery.data, presentAppIds),
    [sitesQuery.data, appsQuery.data, presentAppIds],
  )
  const appById = useMemo(() => {
    const map = new Map<number, NonNullable<typeof appsQuery.data>[number]>()
    for (const app of appsQuery.data ?? []) map.set(app.id, app)
    return map
  }, [appsQuery.data])

  const unbindMutation = useMutation({
    mutationFn: (id: number) => api.deleteSite(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.sites })
      setUnbindTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '解绑失败', 'error'),
  })

  if (orphans.length === 0) return null

  return (
    <Card className="p-4">
      <h2 className="text-sm font-semibold text-slate-900">未关联容器的域名</h2>
      <ul className="mt-2">
        {orphans.map((site) => {
          const app = site.upstreamAppId != null ? (appById.get(site.upstreamAppId) ?? null) : null
          return (
            <li key={site.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
              <div className="min-w-0 flex-1">
                <DockerBoundDomains sites={[site]} />
                <p className="mt-0.5 truncate font-mono text-[11px] text-slate-400" title={site.upstream}>
                  {app ? `${app.name} · ` : ''}
                  {site.upstream || '—'}
                </p>
              </div>
              <div className="flex shrink-0 gap-1.5">
                {app ? (
                  <Link
                    to={`/apps/${app.id}`}
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-raised px-3 text-xs font-medium text-slate-700 transition-colors hover:bg-raised-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                  >
                    <Settings2 className="size-3.5" aria-hidden />
                    应用配置
                  </Link>
                ) : siteCanDelete(site) ? (
                  <Button size="sm" variant="danger" onClick={() => setUnbindTarget(site)}>
                    <Unlink className="size-3.5" />
                    解绑
                  </Button>
                ) : null}
              </div>
            </li>
          )
        })}
      </ul>

      <ConfirmDialog
        open={unbindTarget !== null}
        title={`解绑「${unbindTarget?.domains[0] ?? ''}」`}
        description="该绑定没有对应应用,将从 Nginx 配置中移除该域名并删除绑定记录,不可恢复。"
        confirmText="确认解绑"
        danger
        loading={unbindMutation.isPending}
        onConfirm={() => {
          if (unbindTarget) unbindMutation.mutate(unbindTarget.id)
        }}
        onClose={() => setUnbindTarget(null)}
      />
    </Card>
  )
}
