import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Network, Plus, Trash2 } from 'lucide-react'
import { useCallback, useState } from 'react'
import { api, qk } from '../../api/client'
import type { DockerNetwork } from '../../api/types'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { SelectField, TextField } from '../ui/Field'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { formatDateTime } from '../../lib/format'

/**
 * Docker 页「网络」tab:网络表格 + 新建(名称 + 驱动)+ 删除。
 */

/** 与后端同款的网络名校验(前端先挡一轮,后端仍权威) */
const NETWORK_NAME_RE = /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$/

const DRIVERS = ['bridge', 'overlay', 'macvlan'] as const

/** 新建网络弹窗(挂载即重置表单) */
function NetworkCreateDialog({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [name, setName] = useState('')
  const [driver, setDriver] = useState<string>('bridge')
  const [nameError, setNameError] = useState<string | null>(null)

  const createMutation = useMutation({
    mutationFn: api.createDockerNetwork,
    onSuccess: (_, payload) => {
      toast(`网络「${payload.name}」已创建`, 'success')
      void queryClient.invalidateQueries({ queryKey: qk.dockerNetworks })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '创建失败,请重试', 'error'),
  })

  const submit = () => {
    const trimmed = name.trim()
    if (!NETWORK_NAME_RE.test(trimmed)) {
      setNameError('字母/数字开头,可含字母、数字、_ . -,最长 64 字符')
      return
    }
    setNameError(null)
    createMutation.mutate({ name: trimmed, ...(driver ? { driver } : null) })
  }

  return (
    <Dialog open title="新建网络" description="不可与 bridge/host/none 同名" onClose={onClose}>
      <div className="space-y-4">
        <TextField
          label="名称"
          name="network-name"
          placeholder="如 app-net"
          value={name}
          error={nameError ?? undefined}
          autoFocus
          onChange={(e) => setName(e.target.value)}
        />
        <SelectField
          label="驱动"
          name="network-driver"
          value={driver}
          onChange={(e) => setDriver(e.target.value)}
          hint="overlay 需集群环境,单机建议 bridge"
        >
          {DRIVERS.map((d) => (
            <option key={d} value={d}>
              {d}
            </option>
          ))}
        </SelectField>
        <div className="flex justify-end gap-2 pt-1">
          <Button variant="secondary" onClick={onClose}>
            取消
          </Button>
          <Button variant="primary" loading={createMutation.isPending} onClick={submit}>
            <Plus className="size-4" />
            创建
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

export function NetworksTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const networksQuery = useQuery({ queryKey: qk.dockerNetworks, queryFn: api.dockerNetworks })
  const networks = networksQuery.data ?? []

  const [createOpen, setCreateOpen] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<DockerNetwork | null>(null)

  const deleteMutation = useMutation({
    mutationFn: (name: string) => api.deleteDockerNetwork(name),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.dockerNetworks })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败,请重试', 'error'),
  })

  const openCreate = useCallback(() => setCreateOpen(true), [])
  const closeCreate = useCallback(() => setCreateOpen(false), [])
  const openRemove = useCallback((network: DockerNetwork) => setRemoveTarget(network), [])
  const closeRemove = useCallback(() => setRemoveTarget(null), [])

  return (
    <div className="space-y-4">
      <Card className="overflow-hidden">
        <CardHeader
          title="网络"
          description={`共 ${networks.length} 个网络`}
          actions={
            <Button size="sm" variant="primary" onClick={openCreate}>
              <Plus className="size-3.5" />
              新建网络
            </Button>
          }
        />
        {networksQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : networksQuery.isError ? (
          <ErrorState
            message={`网络列表加载失败:${networksQuery.error instanceof Error ? networksQuery.error.message : '未知错误'}`}
            onRetry={() => void networksQuery.refetch()}
          />
        ) : networks.length === 0 ? (
          <EmptyState icon={Network} title="暂无网络" description="点击「新建网络」创建" />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              mobileCards
              data={networks}
              rowKey={(network) => network.name}
              columns={[
                {
                  id: 'name',
                  header: '名称',
                  accessor: (network) => network.name,
                  cellClassName: 'max-w-56',
                  cell: (network) => (
                    <span
                      className="block truncate font-mono text-xs font-medium text-slate-900"
                      title={network.name}
                    >
                      {network.name}
                    </span>
                  ),
                },
                {
                  id: 'driver',
                  header: '驱动',
                  accessor: (network) => network.driver,
                  cellClassName: 'font-mono text-xs',
                  cell: (network) => network.driver,
                },
                {
                  id: 'scope',
                  header: '范围',
                  accessor: (network) => network.scope,
                  cellClassName: 'text-xs',
                  cell: (network) => network.scope,
                },
                {
                  id: 'internal',
                  header: '内部',
                  accessor: (network) => network.internal,
                  cell: (network) =>
                    network.internal ? (
                      <Badge tone="blue">内部</Badge>
                    ) : (
                      <span className="text-xs text-slate-400">-</span>
                    ),
                },
                {
                  id: 'createdAt',
                  header: '创建时间',
                  accessor: (network) => network.createdAt,
                  cellClassName: 'whitespace-nowrap text-xs',
                  cell: (network) => formatDateTime(network.createdAt),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (network) => (
                    <div className="flex justify-end">
                      <Button size="sm" variant="danger" onClick={() => openRemove(network)}>
                        <Trash2 className="size-3.5" />
                        删除
                      </Button>
                    </div>
                  ),
                },
              ]}
            />
          </div>
        )}
      </Card>

      {createOpen ? <NetworkCreateDialog onClose={closeCreate} /> : null}

      <ConfirmDialog
        open={removeTarget !== null}
        title={`删除网络「${removeTarget?.name ?? ''}」`}
        description="删除后接入该网络的容器将失去此互联通道。"
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (removeTarget) {
            deleteMutation.mutate(removeTarget.name)
          }
          setRemoveTarget(null)
        }}
        onClose={closeRemove}
      />
    </div>
  )
}
