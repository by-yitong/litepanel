import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2, Warehouse } from 'lucide-react'
import { useCallback, useState } from 'react'
import { api, qk } from '../../api/client'
import type { DockerRegistry } from '../../api/types'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { TextField } from '../ui/Field'
import { SkeletonRows } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/Toast'
import { formatDateTime } from '../../lib/format'

/**
 * Docker 页「仓库」tab:私有镜像仓库管理(registry,面板 DB 存储凭据)。
 */

/** 与后端同款的地址校验:host[:port][/path](前端先挡一轮,后端仍权威) */
const REGISTRY_URL_RE = /^[a-zA-Z0-9][a-zA-Z0-9.:-]{2,190}$/

/** 添加仓库弹窗:认证开关打开后用户名/密码必填(挂载即重置表单) */
function RegistryCreateDialog({ onClose }: { onClose: () => void }) {
  const { toast } = useToast()
  const queryClient = useQueryClient()

  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [auth, setAuth] = useState(false)
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [errors, setErrors] = useState<{ name?: string; url?: string; username?: string; password?: string }>({})

  const createMutation = useMutation({
    mutationFn: api.createDockerRegistry,
    onSuccess: (registry) => {
      toast(`仓库「${registry.name}」已添加`, 'success')
      void queryClient.invalidateQueries({ queryKey: qk.dockerRegistries })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '添加失败,请重试', 'error'),
  })

  const submit = () => {
    const next: typeof errors = {}
    const trimmedName = name.trim()
    const trimmedUrl = url.trim()
    if (!trimmedName) next.name = '请输入仓库名称'
    if (!REGISTRY_URL_RE.test(trimmedUrl)) next.url = '如 registry.example.com:5000'
    if (auth) {
      if (!username.trim()) next.username = '开启认证后必填'
      if (!password) next.password = '开启认证后必填'
    }
    setErrors(next)
    if (Object.keys(next).length > 0) return

    createMutation.mutate({
      name: trimmedName,
      url: trimmedUrl,
      auth,
      ...(auth
        ? { username: username.trim(), password }
        : null),
    })
  }

  return (
    <Dialog open title="添加仓库" description="认证信息保存在面板数据库,不回传密码" onClose={onClose}>
      <div className="space-y-4">
        <TextField
          label="名称"
          name="registry-name"
          placeholder="如 公司私有仓库"
          value={name}
          error={errors.name}
          autoFocus
          onChange={(e) => setName(e.target.value)}
        />
        <TextField
          label="地址"
          name="registry-url"
          placeholder="registry.example.com:5000"
          value={url}
          error={errors.url}
          onChange={(e) => setUrl(e.target.value)}
        />
        <div className="flex items-center justify-between rounded-lg bg-slate-50/60 px-3 py-2.5">
          <div>
            <p className="text-sm font-medium text-slate-700">需要认证</p>
            <p className="mt-0.5 text-xs text-slate-400">私有仓库开启,拉取时自动登录</p>
          </div>
          <Switch checked={auth} onChange={setAuth} label="需要认证" />
        </div>
        {auth ? (
          <>
            <TextField
              label="用户名"
              name="registry-username"
              autoComplete="off"
              value={username}
              error={errors.username}
              onChange={(e) => setUsername(e.target.value)}
            />
            <TextField
              label="密码"
              name="registry-password"
              type="password"
              autoComplete="new-password"
              value={password}
              error={errors.password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </>
        ) : null}
        <div className="flex justify-end gap-2 pt-1">
          <Button variant="secondary" onClick={onClose}>
            取消
          </Button>
          <Button variant="primary" loading={createMutation.isPending} onClick={submit}>
            <Plus className="size-4" />
            添加
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

export function RegistriesTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const registriesQuery = useQuery({ queryKey: qk.dockerRegistries, queryFn: api.dockerRegistries })
  const registries = registriesQuery.data ?? []

  const [createOpen, setCreateOpen] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<DockerRegistry | null>(null)

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteDockerRegistry(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.dockerRegistries })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败,请重试', 'error'),
  })

  const openCreate = useCallback(() => setCreateOpen(true), [])
  const closeCreate = useCallback(() => setCreateOpen(false), [])
  const openRemove = useCallback((registry: DockerRegistry) => setRemoveTarget(registry), [])
  const closeRemove = useCallback(() => setRemoveTarget(null), [])

  return (
    <div className="space-y-4">
      <Card className="overflow-hidden">
        <CardHeader
          title="仓库"
          description={`共 ${registries.length} 个仓库`}
          actions={
            <Button size="sm" variant="primary" onClick={openCreate}>
              <Plus className="size-3.5" />
              添加仓库
            </Button>
          }
        />
        {registriesQuery.isPending ? (
          <SkeletonRows rows={3} />
        ) : registriesQuery.isError ? (
          <ErrorState
            message={`仓库列表加载失败:${registriesQuery.error instanceof Error ? registriesQuery.error.message : '未知错误'}`}
            onRetry={() => void registriesQuery.refetch()}
          />
        ) : registries.length === 0 ? (
          <EmptyState
            icon={Warehouse}
            title="暂无仓库"
            description="添加私有镜像仓库后,拉取镜像时可直接选用"
          />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              data={registries}
              rowKey={(registry) => registry.id}
              columns={[
                {
                  id: 'name',
                  header: '名称',
                  accessor: (registry) => registry.name,
                  cellClassName: 'max-w-40',
                  cell: (registry) => (
                    <span className="block truncate font-medium text-slate-900" title={registry.name}>
                      {registry.name}
                    </span>
                  ),
                },
                {
                  id: 'url',
                  header: '地址',
                  accessor: (registry) => registry.url,
                  cellClassName: 'max-w-56',
                  cell: (registry) => (
                    <span className="block truncate font-mono text-xs" title={registry.url}>
                      {registry.url}
                    </span>
                  ),
                },
                {
                  id: 'auth',
                  header: '认证',
                  accessor: (registry) => registry.auth,
                  cell: (registry) =>
                    registry.auth ? <Badge tone="blue">已认证</Badge> : <Badge tone="slate">未认证</Badge>,
                },
                {
                  id: 'username',
                  header: '用户名',
                  accessor: (registry) => registry.username,
                  cellClassName: 'max-w-36',
                  cell: (registry) =>
                    registry.username ? (
                      <span className="block truncate font-mono text-xs" title={registry.username}>
                        {registry.username}
                      </span>
                    ) : (
                      <span className="text-xs text-slate-400">-</span>
                    ),
                },
                {
                  id: 'createdAt',
                  header: '创建时间',
                  accessor: (registry) => registry.createdAt,
                  cellClassName: 'whitespace-nowrap text-xs',
                  cell: (registry) => formatDateTime(registry.createdAt),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (registry) => (
                    <div className="flex justify-end">
                      <Button size="sm" variant="danger" onClick={() => openRemove(registry)}>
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

      {createOpen ? <RegistryCreateDialog onClose={closeCreate} /> : null}

      <ConfirmDialog
        open={removeTarget !== null}
        title={`删除仓库「${removeTarget?.name ?? ''}」`}
        description="已认证仓库将同时尝试退出登录,本地保存的凭据一并删除。"
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (removeTarget) {
            deleteMutation.mutate(removeTarget.id)
          }
          setRemoveTarget(null)
        }}
        onClose={closeRemove}
      />
    </div>
  )
}
