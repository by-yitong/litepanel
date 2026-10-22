import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Container, ExternalLink, Play, Plus, RotateCw, ScrollText, Share2, Square, Trash2 } from 'lucide-react'
import { memo, useCallback, useMemo, useState } from 'react'
import { api, qk } from '../../api/client'
import type { ContainerInfo, ContainerOperation } from '../../api/types'
import { sharesApi, sharesQk, type MyShare } from '../../api/shares'
import { CreateAppDialog } from '../apps/CreateAppDialog'
import { Badge } from '../ui/Badge'
import { Button, IconButton, IconLink } from '../ui/Button'
import { Card } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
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

/**
 * Docker 页「容器」tab(原 /containers 页面内容,标题行由 DockerPage 承担):
 * 列表 8s 轮询 + 启停/删除操作 + 日志抽屉 + 共享管理,逻辑与迁移前一致。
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

interface ContainerRowProps {
  container: ContainerInfo
  /** 该容器进行中的操作(null = 空闲) */
  busyOp: ContainerOperation | null
  /** 被共享行(v0.7):显示共享徽章与属主,按权限门槛显示操作 */
  shared: boolean
  /** 被共享权限(null = 非共享行,全量操作) */
  sharedPerms: string[] | null
  /** 属主/管理员且非被共享行 → 可发起共享 */
  canShare: boolean
  onOperation: (container: ContainerInfo, operation: ContainerOperation) => void
  onLogs: (container: ContainerInfo) => void
  onShare: (container: ContainerInfo) => void
}

/** 容器行:memo 化,props 为原始值/稳定回调,启停 pending 状态变化不带动无关行重渲染 */
const ContainerRow = memo(function ContainerRow({
  container,
  busyOp,
  shared,
  sharedPerms,
  canShare,
  onOperation,
  onLogs,
  onShare,
}: ContainerRowProps) {
  const state = containerStateMeta(container.state)
  const running = container.state.toLowerCase() === 'running'
  const canManage = sharedPerms === null || sharedPerms.includes('manage')
  const canDelete = sharedPerms === null || sharedPerms.includes('delete')
  const sharedTitle =
    sharedPerms != null
      ? `共享权限:${sharedPerms.map((p) => sharePermMeta(p).label).join('、')}`
      : undefined

  return (
    <tr>
      <td className="font-mono text-xs text-slate-500">{shortContainerId(container.id)}</td>
      <td className="max-w-44">
        <span className="block truncate font-medium text-slate-900" title={container.name}>
          {container.name}
        </span>
        {shared ? (
          <span className="mt-0.5 flex items-center gap-1.5">
            <span title={sharedTitle}>
              <Badge tone="cyan">共享</Badge>
            </span>
            {container.owner ? <span className="truncate text-xs text-slate-400">{container.owner}</span> : null}
          </span>
        ) : null}
      </td>
      <td className="max-w-44 truncate font-mono text-xs" title={container.image}>
        {container.image}
      </td>
      <td>
        <Badge tone={state.tone}>{state.label}</Badge>
        {container.status && container.status !== container.state ? (
          <p className="mt-1 text-[11px] text-slate-400">{container.status}</p>
        ) : null}
      </td>
      <td className="max-w-52">
        {container.ports ? (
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
        )}
      </td>
      <td className="whitespace-nowrap text-xs">{formatDateTime(container.createdAt)}</td>
      <td>
        <div className="flex justify-end gap-1">
          {canShare ? (
            <IconButton label={`共享容器 ${container.name}`} onClick={() => onShare(container)}>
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
                onClick={() => onOperation(container, 'start')}
              >
                <Play className="size-3.5" />
                启动
              </Button>
              <Button
                size="sm"
                variant="secondary"
                disabled={!running}
                loading={busyOp === 'stop'}
                onClick={() => onOperation(container, 'stop')}
              >
                <Square className="size-3.5" />
                停止
              </Button>
              <Button
                size="sm"
                variant="secondary"
                disabled={!running}
                loading={busyOp === 'restart'}
                onClick={() => onOperation(container, 'restart')}
              >
                <RotateCw className="size-3.5" />
                重启
              </Button>
            </>
          ) : null}
          <Button
            size="sm"
            variant="secondary"
            onClick={() => onLogs(container)}
            aria-label={`查看 ${container.name} 日志`}
          >
            <ScrollText className="size-3.5" />
            日志
          </Button>
          {canDelete ? (
            <Button size="sm" variant="danger" onClick={() => onOperation(container, 'remove')}>
              <Trash2 className="size-3.5" />
              删除
            </Button>
          ) : null}
        </div>
      </td>
    </tr>
  )
})

export function ContainersTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { me, isAdmin } = useMe()
  const meUsername = me?.username ?? null

  const containersQuery = useQuery({
    queryKey: qk.containers,
    queryFn: api.containers,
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
          <EmptyState icon={Container} title="暂无容器" description="通过应用页创建 Docker 应用后,容器会出现在这里" />
        ) : (
          <div className="overflow-x-auto">
            <table className="lp-table">
              <thead>
                <tr>
                  <th>ID</th>
                  <th>名称</th>
                  <th>镜像</th>
                  <th>状态</th>
                  <th>端口</th>
                  <th>创建时间</th>
                  <th className="text-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {containers.map((container) => {
                  const my = containerShareById.get(shortContainerId(container.id))
                  const shared = container.shared === true
                  return (
                    <ContainerRow
                      key={container.id}
                      container={container}
                      busyOp={
                        pendingKey != null && pendingKey.startsWith(`${container.id}:`)
                          ? (pendingKey.slice(container.id.length + 1) as ContainerOperation)
                          : null
                      }
                      shared={shared}
                      sharedPerms={shared ? (my?.perms ?? VIEW_ONLY_PERMS) : null}
                      canShare={(isAdmin === true || container.owner === meUsername) && !shared}
                      onOperation={handleOperation}
                      onLogs={handleLogs}
                      onShare={setShareTarget}
                    />
                  )
                })}
              </tbody>
            </table>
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
