import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Container, Download, Trash2 } from 'lucide-react'
import { useCallback, useState } from 'react'
import { api, qk } from '../../api/client'
import type { DockerImage } from '../../api/types'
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
import { useTaskLog } from '../tasks/TaskLogContext'
import { formatDateTime } from '../../lib/format'

/**
 * Docker 页「本地镜像」tab:镜像表格 + 拉取(异步任务)+ 删除。
 */

/** 与后端同款的镜像 ref 校验(前端先挡一轮,后端仍权威) */
const IMAGE_REF_RE = /^[a-zA-Z0-9][a-zA-Z0-9_./:-]{0,199}$/

export function ImagesTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { openLog } = useTaskLog()

  const imagesQuery = useQuery({ queryKey: qk.dockerImages, queryFn: api.dockerImages })
  const registriesQuery = useQuery({ queryKey: qk.dockerRegistries, queryFn: api.dockerRegistries })
  const images = imagesQuery.data?.images ?? []

  // 拉取镜像弹窗
  const [pullOpen, setPullOpen] = useState(false)
  const [imageName, setImageName] = useState('')
  const [registryId, setRegistryId] = useState('')
  const [imageError, setImageError] = useState<string | null>(null)

  // 删除确认
  const [removeTarget, setRemoveTarget] = useState<DockerImage | null>(null)

  const pullMutation = useMutation({
    mutationFn: api.pullDockerImage,
    onSuccess: (ref, payload) => {
      toast(`已加入任务:拉取镜像 ${payload.image}`, 'success', {
        label: '查看任务',
        onClick: () => openLog(ref.taskId),
      })
      setPullOpen(false)
      setImageName('')
      setRegistryId('')
      setImageError(null)
      void queryClient.invalidateQueries({ queryKey: qk.dockerImages })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '拉取失败,请重试', 'error'),
  })

  const deleteMutation = useMutation({
    mutationFn: (ref: string) => api.deleteDockerImage(ref),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.dockerImages })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败,请重试', 'error'),
  })

  const openPull = useCallback(() => {
    setImageError(null)
    setPullOpen(true)
  }, [])
  const closePull = useCallback(() => setPullOpen(false), [])
  const openRemove = useCallback((image: DockerImage) => setRemoveTarget(image), [])
  const closeRemove = useCallback(() => setRemoveTarget(null), [])

  const submitPull = () => {
    const trimmed = imageName.trim()
    if (!trimmed) {
      setImageError('请输入镜像名,如 nginx:alpine')
      return
    }
    if (!IMAGE_REF_RE.test(trimmed)) {
      setImageError('镜像名仅支持字母数字与 . / : - _ 组合')
      return
    }
    setImageError(null)
    pullMutation.mutate({
      image: trimmed,
      ...(registryId !== '' ? { registryId: Number(registryId) } : null),
    })
  }

  const registries = registriesQuery.data ?? []

  return (
    <div className="space-y-4">
      <Card className="overflow-hidden">
        <CardHeader
          title="本地镜像"
          description={`共 ${images.length} 个镜像`}
          actions={
            <Button size="sm" variant="primary" onClick={openPull}>
              <Download className="size-3.5" />
              拉取镜像
            </Button>
          }
        />
        {imagesQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : imagesQuery.isError ? (
          <ErrorState
            message={`镜像列表加载失败:${imagesQuery.error instanceof Error ? imagesQuery.error.message : '未知错误'}`}
            onRetry={() => void imagesQuery.refetch()}
          />
        ) : images.length === 0 ? (
          <EmptyState
            icon={Container}
            title="暂无镜像"
            description="通过「拉取镜像」或应用安装后,镜像会出现在这里"
          />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              data={images}
              rowKey={(image) => image.id}
              columns={[
                {
                  id: 'repository',
                  header: '仓库',
                  accessor: (image) => image.repository,
                  cellClassName: 'max-w-56',
                  cell: (image) => (
                    <span
                      className="block truncate font-mono text-xs font-medium text-slate-900"
                      title={image.repository}
                    >
                      {image.repository}
                    </span>
                  ),
                },
                {
                  id: 'tag',
                  header: '标签',
                  accessor: (image) => image.tag,
                  cellClassName: 'font-mono text-xs',
                  cell: (image) => image.tag,
                },
                {
                  id: 'id',
                  header: 'ID',
                  accessor: (image) => image.id,
                  cellClassName: 'font-mono text-xs text-slate-500',
                  cell: (image) => image.id,
                },
                {
                  id: 'size',
                  header: '大小',
                  accessor: (image) => image.size,
                  cellClassName: 'whitespace-nowrap tabular-nums text-xs',
                  cell: (image) => image.size,
                },
                {
                  id: 'createdAt',
                  header: '创建时间',
                  accessor: (image) => image.createdAt,
                  cellClassName: 'whitespace-nowrap text-xs',
                  cell: (image) => formatDateTime(image.createdAt),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (image) => (
                    <div className="flex justify-end">
                      <Button size="sm" variant="danger" onClick={() => openRemove(image)}>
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

      {/* 按需挂载:关闭即卸载,表单状态随之重置 */}
      {pullOpen ? (
        <Dialog
          open
          title="拉取镜像"
          description="镜像拉取为异步任务,可在任务面板查看进度"
          onClose={closePull}
        >
          <div className="space-y-4">
            <TextField
              label="镜像名"
              name="pull-image"
              placeholder="如 nginx:alpine"
              hint="支持 registry 之外的完整镜像引用,自动使用 latest 可省略标签"
              value={imageName}
              error={imageError ?? undefined}
              autoFocus
              onChange={(e) => setImageName(e.target.value)}
            />
            <SelectField
              label="仓库"
              name="pull-registry"
              value={registryId}
              onChange={(e) => setRegistryId(e.target.value)}
              hint="选择已认证的私有仓库作为拉取来源"
            >
              <option value="">不使用仓库</option>
              {registries.map((registry) => (
                <option key={registry.id} value={registry.id}>
                  {registry.name}
                </option>
              ))}
            </SelectField>
            <div className="flex items-center justify-end gap-2 pt-1">
              <Button variant="secondary" onClick={closePull}>
                取消
              </Button>
              <Button variant="primary" loading={pullMutation.isPending} onClick={submitPull}>
                <Download className="size-4" />
                开始拉取
              </Button>
            </div>
          </div>
        </Dialog>
      ) : null}

      <ConfirmDialog
        open={removeTarget !== null}
        title={`删除镜像「${removeTarget ? `${removeTarget.repository}:${removeTarget.tag}` : ''}」`}
        description="将强制删除该镜像,引用它的容器启动时会重新拉取。"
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
