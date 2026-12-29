import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { HardDrive, Plus, Trash2 } from 'lucide-react'
import { useCallback, useState } from 'react'
import { api, qk } from '../../api/client'
import type { DockerVolume } from '../../api/types'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { TextField } from '../ui/Field'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'

/**
 * Docker 页「存储卷」tab:卷表格 + 新建(名称)+ 删除。
 */

/** 与后端同款的卷名校验(前端先挡一轮,后端仍权威) */
const VOLUME_NAME_RE = /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$/

/** 新建存储卷弹窗(挂载即重置表单) */
function VolumeCreateDialog({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [name, setName] = useState('')
  const [nameError, setNameError] = useState<string | null>(null)

  const createMutation = useMutation({
    mutationFn: api.createDockerVolume,
    onSuccess: (_, payload) => {
      toast(`存储卷「${payload.name}」已创建`, 'success')
      void queryClient.invalidateQueries({ queryKey: qk.dockerVolumes })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '创建失败,请重试', 'error'),
  })

  const submit = () => {
    const trimmed = name.trim()
    if (!VOLUME_NAME_RE.test(trimmed)) {
      setNameError('字母/数字开头,可含字母、数字、_ . -,最长 64 字符')
      return
    }
    setNameError(null)
    createMutation.mutate({ name: trimmed })
  }

  return (
    <Dialog open title="新建存储卷" description="用于容器数据持久化,删除卷不会删除已写入卷的容器" onClose={onClose}>
      <div className="space-y-4">
        <TextField
          label="名称"
          name="volume-name"
          placeholder="如 app-data"
          value={name}
          error={nameError ?? undefined}
          autoFocus
          onChange={(e) => setName(e.target.value)}
        />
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

export function VolumesTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const volumesQuery = useQuery({ queryKey: qk.dockerVolumes, queryFn: api.dockerVolumes })
  const volumes = volumesQuery.data ?? []

  const [createOpen, setCreateOpen] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<DockerVolume | null>(null)

  const deleteMutation = useMutation({
    mutationFn: (name: string) => api.deleteDockerVolume(name),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: qk.dockerVolumes })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败,请重试', 'error'),
  })

  const openCreate = useCallback(() => setCreateOpen(true), [])
  const closeCreate = useCallback(() => setCreateOpen(false), [])
  const openRemove = useCallback((volume: DockerVolume) => setRemoveTarget(volume), [])
  const closeRemove = useCallback(() => setRemoveTarget(null), [])

  return (
    <div className="space-y-4">
      <Card className="overflow-hidden">
        <CardHeader
          title="存储卷"
          description={`共 ${volumes.length} 个存储卷`}
          actions={
            <Button size="sm" variant="primary" onClick={openCreate}>
              <Plus className="size-3.5" />
              新建存储卷
            </Button>
          }
        />
        {volumesQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : volumesQuery.isError ? (
          <ErrorState
            message={`存储卷列表加载失败:${volumesQuery.error instanceof Error ? volumesQuery.error.message : '未知错误'}`}
            onRetry={() => void volumesQuery.refetch()}
          />
        ) : volumes.length === 0 ? (
          <EmptyState icon={HardDrive} title="暂无存储卷" description="新建存储卷持久化容器数据" />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              data={volumes}
              rowKey={(volume) => volume.name}
              columns={[
                {
                  id: 'name',
                  header: '名称',
                  accessor: (volume) => volume.name,
                  cellClassName: 'max-w-72',
                  cell: (volume) => (
                    <span
                      className="block truncate font-mono text-xs font-medium text-slate-900"
                      title={volume.name}
                    >
                      {volume.name}
                    </span>
                  ),
                },
                {
                  id: 'driver',
                  header: '驱动',
                  accessor: (volume) => volume.driver,
                  cellClassName: 'font-mono text-xs',
                  cell: (volume) => volume.driver,
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (volume) => (
                    <div className="flex justify-end">
                      <Button size="sm" variant="danger" onClick={() => openRemove(volume)}>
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

      {createOpen ? <VolumeCreateDialog onClose={closeCreate} /> : null}

      <ConfirmDialog
        open={removeTarget !== null}
        title={`删除存储卷「${removeTarget?.name ?? ''}」`}
        description="卷内数据将一并删除,不可恢复。"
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
