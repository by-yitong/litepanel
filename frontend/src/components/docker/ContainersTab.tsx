import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Container, ExternalLink, Play, Plus, RotateCw, ScrollText, Share2, Square, Trash2 } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { api, qk } from '../../api/client'
import type { ContainerInfo, ContainerOperation } from '../../api/types'
import { sharesApi, sharesQk, type MyShare } from '../../api/shares'
import { CreateAppDialog } from '../apps/CreateAppDialog'
import { Badge } from '../ui/Badge'
import { Button, IconButton, IconLink } from '../ui/Button'
import { Card } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { Drawer } from '../ui/Drawer'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { LogViewer } from '../LogViewer'
import { ShareDialog } from '../shares/ShareDialog'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { useMe } from '../../hooks/useMe'
import { containerStateMeta, sharePermMeta, shortContainerId } from '../../lib/labels'
import { formatDateTime } from '../../lib/format'
import { DockerBoundDomains } from './DockerBoundDomains'
import { DockerOrphanDomains } from './DockerOrphanDomains'
import { appByContainerName, containerApp, dockerSitesOf, sitesByAppId } from './docker-domain'

/**
 * Docker 页「容器」tab(原 /containers 页面内容,标题行由 DockerPage 承担):
 * 列表 8s 轮询 + 启停/删除操作 + 日志抽屉 + 共享管理。
 * 已绑定域名直接显示在应用容器行内(可点击打开);绑定/修改/解绑在应用配置的
 * 「域名绑定」分区里完成,行内不设绑定入口。匹配不到在场容器的存量绑定由
 * DockerOrphanDomains 兜底展示。
 */

/**
 * 从 docker ports 原始串提取去重的宿主机端口:
 * "0.0.0.0:8080->80/tcp, [::]:8080->80/tcp" → [8080]
 */
function hostPortsFromDocker(ports: string): number[] {
  if (!ports) return []
  const out = new Set<number>()
  for (const match of ports.matchAll(/:(\d+)->/g)) {
    const port = Number(match[1])
    if (port > 0) out.add(port)
  }
  return [...out]
}

/** 被共享但 mine 未命中(加载失败等)时的兜底:最保守仅查看 */
const VIEW_ONLY_PERMS = ['view']

export function ContainersTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { me, isAdmin } = useMe()
  const meUsername = me?.username ?? null

  const containersQuery = useQuery({
    queryKey: qk.containers,
    queryFn: api.containers,
    staleTime: 0,
    refetchInterval: 8000,
  })

  // v0.7:我被共享的容器(shortId → 授权),供行级按钮门槛判断
  const mySharesQuery = useQuery({
    queryKey: sharesQk.mine,
    queryFn: sharesApi.mine,
    staleTime: 30_000,
  })
  const containerShareById = useMemo(() => {
    const map = new Map<string, MyShare>()
    for (const share of mySharesQuery.data ?? []) {
      if (share.resourceType === 'container') map.set(share.resourceKey, share)
    }
    return map
  }, [mySharesQuery.data])

  // 已绑定域名行内展示:应用(容器名对应)+ type=docker 站点
  const appsQuery = useQuery({ queryKey: qk.apps, queryFn: api.listApps, staleTime: 60_000 })
  const sitesQuery = useQuery({ queryKey: qk.sites, queryFn: api.listSites })

  const [logsTarget, setLogsTarget] = useState<ContainerInfo | null>(null)
  const [removeTarget, setRemoveTarget] = useState<ContainerInfo | null>(null)
  const [pendingKey, setPendingKey] = useState<string | null>(null)
  // v0.7:共享管理弹窗目标(页面级单实例)
  const [shareTarget, setShareTarget] = useState<ContainerInfo | null>(null)
  // v0.10.1:「创建 Docker 应用」入口(锁定 docker 模式)
  const [createOpen, setCreateOpen] = useState(false)

  const opMutation = useMutation({
    mutationFn: ({ id, operation }: { id: string; operation: ContainerOperation }) =>
      api.containerOperation(id, operation),
    onMutate: ({ id, operation }) => setPendingKey(`${id}:${operation}`),
    onSuccess: () => {
      // 启停/删除结果由列表刷新呈现,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: qk.containers })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingKey(null),
  })

  const handleOperation = useCallback(
    (container: ContainerInfo, operation: ContainerOperation) => {
      if (operation === 'remove') {
        setRemoveTarget(container)
        return
      }
      opMutation.mutate({ id: container.id, operation })
    },
    [opMutation.mutate],
  )
  const handleLogs = useCallback((container: ContainerInfo) => setLogsTarget(container), [])
  const closeShareDialog = useCallback(() => setShareTarget(null), [])
  const closeLogsDrawer = useCallback(() => setLogsTarget(null), [])
  const closeRemoveDialog = useCallback(() => setRemoveTarget(null), [])
  const closeCreateDialog = useCallback(() => setCreateOpen(false), [])
  const onAppCreated = useCallback(() => {
    // 新建 Docker 应用成功后刷新容器与应用两个列表
    void queryClient.invalidateQueries({ queryKey: qk.apps })
    void queryClient.invalidateQueries({ queryKey: qk.containers })
  }, [queryClient])

  const containers = containersQuery.data ?? []

  const appByContainer = useMemo(() => appByContainerName(appsQuery.data), [appsQuery.data])
  const boundSitesByApp = useMemo(
    () => sitesByAppId(dockerSitesOf(sitesQuery.data), appsQuery.data),
    [sitesQuery.data, appsQuery.data],
  )
  const presentAppIds = useMemo(() => {
    const ids = new Set<number>()
    for (const container of containers) {
      const app = containerApp(container, appByContainer)
      if (app) ids.add(app.id)
    }
    return ids
  }, [containers, appByContainer])

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-slate-500">共 {containers.length} 个容器</p>
        <Button variant="primary" size="sm" onClick={() => setCreateOpen(true)}>
          <Plus className="size-3.5" />
          创建 Docker 应用
        </Button>
      </div>

      <Card className="overflow-hidden">
        {containersQuery.isPending ? (
          <SkeletonRows rows={5} />
        ) : containersQuery.isError ? (
          <ErrorState
            message={`容器列表加载失败:${containersQuery.error instanceof Error ? containersQuery.error.message : '未知错误'}`}
            onRetry={() => void containersQuery.refetch()}
          />
        ) : containers.length === 0 ? (
          <EmptyState icon={Container} title="暂无容器" description="在应用页创建 Docker 应用" />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              mobileCards
              data={containers}
              rowKey={(container) => container.id}
              columns={[
                {
                  id: 'id',
                  header: 'ID',
                  accessor: (container) => container.id,
                  cellClassName: 'font-mono text-xs text-slate-500',
                  cell: (container) => shortContainerId(container.id),
                },
                {
                  id: 'name',
                  header: '名称',
                  accessor: (container) => container.name,
                  cellClassName: 'max-w-44',
                  cell: (container) => {
                    const shared = container.shared === true
                    const sharedPerms = shared
                      ? (containerShareById.get(shortContainerId(container.id))?.perms ?? VIEW_ONLY_PERMS)
                      : null
                    const sharedTitle =
                      sharedPerms != null
                        ? `共享权限:${sharedPerms.map((p) => sharePermMeta(p).label).join('、')}`
                        : undefined
                    const app = containerApp(container, appByContainer)
                    return (
                      <>
                        <span className="block truncate font-medium text-slate-900" title={container.name}>
                          {container.name}
                        </span>
                        {app ? <DockerBoundDomains sites={boundSitesByApp.get(app.id) ?? []} /> : null}
                        {shared ? (
                          <span className="mt-0.5 flex items-center gap-1.5">
                            <span title={sharedTitle}>
                              <Badge tone="cyan">共享</Badge>
                            </span>
                            {container.owner ? (
                              <span className="truncate text-xs text-slate-400">{container.owner}</span>
                            ) : null}
                          </span>
                        ) : null}
                      </>
                    )
                  },
                },
                {
                  id: 'image',
                  header: '镜像',
                  accessor: (container) => container.image,
                  cellClassName: 'max-w-44 truncate font-mono text-xs',
                  cell: (container) => <span title={container.image}>{container.image}</span>,
                },
                {
                  id: 'state',
                  header: '状态',
                  accessor: (container) => container.state,
                  cell: (container) => {
                    const state = containerStateMeta(container.state)
                    return (
                      <>
                        <Badge tone={state.tone}>{state.label}</Badge>
                        {container.status && container.status !== container.state ? (
                          <p className="mt-1 text-[11px] text-slate-400">{container.status}</p>
                        ) : null}
                      </>
                    )
                  },
                },
                {
                  id: 'ports',
                  header: '端口',
                  accessor: (container) => container.ports,
                  cellClassName: 'max-w-52',
                  cell: (container) =>
                    container.ports ? (
                      <div className="flex min-w-0 items-center gap-0.5" title={container.ports}>
                        <span className="min-w-0 truncate font-mono text-xs">{container.ports}</span>
                        {hostPortsFromDocker(container.ports).map((port) => (
                          <IconLink
                            key={port}
                            label={`访问端口 ${port}`}
                            href={`http://${window.location.hostname}:${port}`}
                          >
                            <ExternalLink className="size-3.5" />
                          </IconLink>
                        ))}
                      </div>
                    ) : (
                      <span className="text-xs text-slate-400">—</span>
                    ),
                },
                {
                  id: 'createdAt',
                  header: '创建时间',
                  accessor: (container) => container.createdAt,
                  cellClassName: 'whitespace-nowrap text-xs',
                  cell: (container) => formatDateTime(container.createdAt),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (container) => {
                    const shared = container.shared === true
                    const sharedPerms = shared
                      ? (containerShareById.get(shortContainerId(container.id))?.perms ?? VIEW_ONLY_PERMS)
                      : null
                    const canShare = (isAdmin === true || container.owner === meUsername) && !shared
                    const running = container.state.toLowerCase() === 'running'
                    const canManage = sharedPerms === null || sharedPerms.includes('manage')
                    const canDelete = sharedPerms === null || sharedPerms.includes('delete')
                    const busyOp =
                      pendingKey != null && pendingKey.startsWith(`${container.id}:`)
                        ? (pendingKey.slice(container.id.length + 1) as ContainerOperation)
                        : null
                    return (
                      <div className="flex justify-end gap-1">
                        {canShare ? (
                          <IconButton label={`共享容器 ${container.name}`} onClick={() => setShareTarget(container)}>
                            <Share2 className="size-3.5" />
                          </IconButton>
                        ) : null}
                        {canManage ? (
                          <>
                            <Button
                              size="sm"
                              variant="secondary"
                              disabled={running}
                              loading={busyOp === 'start'}
                              onClick={() => handleOperation(container, 'start')}
                            >
                              <Play className="size-3.5" />
                              启动
                            </Button>
                            <Button
                              size="sm"
                              variant="secondary"
                              disabled={!running}
                              loading={busyOp === 'stop'}
                              onClick={() => handleOperation(container, 'stop')}
                            >
                              <Square className="size-3.5" />
                              停止
                            </Button>
                            <Button
                              size="sm"
                              variant="secondary"
                              disabled={!running}
                              loading={busyOp === 'restart'}
                              onClick={() => handleOperation(container, 'restart')}
                            >
                              <RotateCw className="size-3.5" />
                              重启
                            </Button>
                          </>
                        ) : null}
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => handleLogs(container)}
                          aria-label={`查看 ${container.name} 日志`}
                        >
                          <ScrollText className="size-3.5" />
                          日志
                        </Button>
                        {canDelete ? (
                          <Button size="sm" variant="danger" onClick={() => handleOperation(container, 'remove')}>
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

      {/* 容器日志抽屉(普通文本拉取) */}
      <Drawer
        open={logsTarget !== null}
        title={`容器日志 · ${logsTarget?.name ?? ''}`}
        description={logsTarget ? `${shortContainerId(logsTarget.id)} · ${logsTarget.image}` : ''}
        onClose={closeLogsDrawer}
      >
        {logsTarget ? (
          <LogViewer mode="text" url={`/containers/${logsTarget.id}/logs?tail=200`} heightClass="h-[60vh]" />
        ) : null}
      </Drawer>

      {/* 共享管理(v0.7):container 的 resourceKey 为容器短 ID */}
      <ShareDialog
        open={shareTarget !== null}
        resourceType="container"
        resourceKey={shareTarget !== null ? shortContainerId(shareTarget.id) : ''}
        resourceName={shareTarget?.name ?? ''}
        onClose={closeShareDialog}
      />

      {/* 存量绑定兜底:匹配不到在场容器时才出现 */}
      <DockerOrphanDomains presentAppIds={presentAppIds} />

      {/* v0.10.1:创建 Docker 应用(应用页已移除,入口收编进容器 tab) */}
      <CreateAppDialog open={createOpen} lockType="docker" onClose={closeCreateDialog} onCreated={onAppCreated} />

      <ConfirmDialog
        open={removeTarget !== null}
        title={`删除容器「${removeTarget?.name ?? ''}」`}
        description="将强制删除该容器(含文件层),不可恢复。"
        confirmText="确认删除"
        danger
        loading={opMutation.isPending}
        onConfirm={() => {
          if (removeTarget) {
            opMutation.mutate({ id: removeTarget.id, operation: 'remove' })
          }
          setRemoveTarget(null)
        }}
        onClose={closeRemoveDialog}
      />
    </div>
  )
}
