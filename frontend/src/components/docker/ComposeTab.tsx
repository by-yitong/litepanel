import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileCog, Pencil, Play, Plus, Square, Trash2, TriangleAlert } from 'lucide-react'
import { memo, useCallback, useState } from 'react'
import { api, qk } from '../../api/client'
import type { ComposeOperation, ComposeProject } from '../../api/types'
import { Badge } from '../ui/Badge'
import { Button, IconButton } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { Dialog } from '../ui/Dialog'
import { Drawer } from '../ui/Drawer'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { TextField } from '../ui/Field'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { useTaskLog } from '../tasks/TaskLogContext'

/**
 * Docker 页「容器编排」tab:compose 项目表格 + 新建/编辑(panel)+ up/stop/down 异步任务。
 */

/** 与后端同款的编排名校验:小写字母/数字开头,可含小写字母数字_- */
const COMPOSE_NAME_RE = /^[a-z0-9][a-z0-9_-]{0,63}$/

const OPERATION_LABEL: Record<ComposeOperation, string> = {
  up: '启动',
  stop: '停止',
  down: '销毁',
}

interface ComposeRowProps {
  project: ComposeProject
  /** 该项目进行中的操作(null = 空闲) */
  busyOp: ComposeOperation | 'delete' | null
  onOperate: (project: ComposeProject, operation: ComposeOperation) => void
  onEdit: (project: ComposeProject) => void
  onDelete: (project: ComposeProject) => void
}

/** 编排行:memo 化;编辑/删除仅面板托管项目可用 */
const ComposeRow = memo(function ComposeRow({
  project,
  busyOp,
  onOperate,
  onEdit,
  onDelete,
}: ComposeRowProps) {
  const panel = project.source === 'panel'
  const files = project.configFiles.join(', ')

  return (
    <tr>
      <td className="max-w-40">
        <span className="block truncate font-mono text-xs font-medium text-slate-900" title={project.name}>
          {project.name}
        </span>
      </td>
      <td>
        {project.status ? (
          <Badge tone="slate">{project.status}</Badge>
        ) : (
          <span className="text-xs text-slate-400">-</span>
        )}
      </td>
      <td>
        <Badge tone={panel ? 'blue' : 'cyan'}>{panel ? '面板托管' : '外部'}</Badge>
      </td>
      <td className="max-w-56">
        {files ? (
          <span className="block truncate font-mono text-xs text-slate-500" title={files}>
            {files}
          </span>
        ) : (
          <span className="text-xs text-slate-400">-</span>
        )}
      </td>
      <td>
        <div className="flex justify-end gap-1">
          <Button
            size="sm"
            variant="secondary"
            loading={busyOp === 'up'}
            onClick={() => onOperate(project, 'up')}
          >
            <Play className="size-3.5" />
            启动
          </Button>
          <Button
            size="sm"
            variant="secondary"
            loading={busyOp === 'stop'}
            onClick={() => onOperate(project, 'stop')}
          >
            <Square className="size-3.5" />
            停止
          </Button>
          <Button
            size="sm"
            variant="secondary"
            loading={busyOp === 'down'}
            onClick={() => onOperate(project, 'down')}
          >
            <TriangleAlert className="size-3.5" />
            销毁
          </Button>
          {panel ? (
            <IconButton label={`编辑编排 ${project.name}`} onClick={() => onEdit(project)}>
              <Pencil className="size-3.5" />
            </IconButton>
          ) : null}
          {panel ? (
            <Button
              size="sm"
              variant="danger"
              loading={busyOp === 'delete'}
              onClick={() => onDelete(project)}
            >
              <Trash2 className="size-3.5" />
              删除
            </Button>
          ) : null}
        </div>
      </td>
    </tr>
  )
})

/** 编辑抽屉:按需加载编排文件内容,content 编辑后走 PUT 保存(仅 panel 项目) */
function ComposeEditDrawer({ name, onClose }: { name: string; onClose: () => void }) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const fileQuery = useQuery({
    queryKey: [...qk.dockerCompose, name, 'file'],
    queryFn: () => api.dockerComposeFile(name),
  })
  // null = 尚未编辑,展示查询内容;一旦输入即持有本地值
  const [content, setContent] = useState<string | null>(null)
  const value = content ?? fileQuery.data?.content ?? ''

  const saveMutation = useMutation({
    mutationFn: (next: string) => api.updateDockerCompose(name, next),
    onSuccess: () => {
      toast('编排已保存', 'success')
      void queryClient.invalidateQueries({ queryKey: qk.dockerCompose })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败,请重试', 'error'),
  })

  return (
    <Drawer open title={`编辑编排 · ${name}`} description="docker-compose.yml 全文,保存后可重新启动生效" onClose={onClose}>
      {fileQuery.isPending ? (
        <SkeletonRows rows={6} />
      ) : fileQuery.isError ? (
        <ErrorState
          message={`编排内容加载失败:${fileQuery.error instanceof Error ? fileQuery.error.message : '未知错误'}`}
          onRetry={() => void fileQuery.refetch()}
        />
      ) : (
        <div className="flex h-full flex-col gap-3">
          <textarea
            className="lp-input lp-scroll min-h-[24rem] flex-1 resize-none font-mono text-xs leading-relaxed"
            aria-label={`编排 ${name} 的 docker-compose.yml 内容`}
            spellCheck={false}
            value={value}
            onChange={(e) => setContent(e.target.value)}
          />
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={onClose}>
              取消
            </Button>
            <Button
              variant="primary"
              loading={saveMutation.isPending}
              onClick={() => saveMutation.mutate(value)}
            >
              保存
            </Button>
          </div>
        </div>
      )}
    </Drawer>
  )
}

/** 新建编排弹窗:名称 + YAML 文本域(挂载即重置表单) */
function ComposeCreateDialog({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [name, setName] = useState('')
  const [content, setContent] = useState('')
  const [nameError, setNameError] = useState<string | null>(null)
  const [contentError, setContentError] = useState<string | null>(null)

  const createMutation = useMutation({
    mutationFn: api.createDockerCompose,
    onSuccess: (_, payload) => {
      toast(`编排「${payload.name}」已创建`, 'success')
      void queryClient.invalidateQueries({ queryKey: qk.dockerCompose })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '创建失败,请重试', 'error'),
  })

  const submit = () => {
    const trimmedName = name.trim()
    if (!COMPOSE_NAME_RE.test(trimmedName)) {
      setNameError('仅小写字母/数字开头,可含小写字母、数字、_ -,最长 64 字符')
      return
    }
    if (!content.trim()) {
      setContentError('请填写 docker-compose.yml 内容')
      return
    }
    setNameError(null)
    setContentError(null)
    createMutation.mutate({ name: trimmedName, content })
  }

  return (
    <Dialog
      open
      title="新建编排"
      description="创建面板托管的 docker-compose.yml,可在此启动/停止"
      onClose={onClose}
      widthClassName="max-w-2xl"
    >
      <div className="space-y-4">
        <TextField
          label="名称"
          name="compose-name"
          placeholder="如 my-stack"
          hint="用作 compose 项目名与小写目录名"
          value={name}
          error={nameError ?? undefined}
          autoFocus
          onChange={(e) => setName(e.target.value)}
        />
        <div>
          <label htmlFor="compose-content" className="lp-label">
            docker-compose.yml 内容
          </label>
          <textarea
            id="compose-content"
            className="lp-input min-h-56 resize-y font-mono text-xs leading-relaxed"
            aria-invalid={contentError ? 'true' : undefined}
            spellCheck={false}
            placeholder={'services:\n  web:\n    image: nginx:alpine'}
            value={content}
            onChange={(e) => setContent(e.target.value)}
          />
          {contentError ? <p className="lp-error-text">{contentError}</p> : null}
        </div>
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

export function ComposeTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { openLog } = useTaskLog()

  const projectsQuery = useQuery({ queryKey: qk.dockerCompose, queryFn: api.dockerComposeProjects })
  const composeAvailable = projectsQuery.data?.composeAvailable ?? false
  const projects = projectsQuery.data?.projects ?? []

  const [pendingKey, setPendingKey] = useState<string | null>(null)
  const [editName, setEditName] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<ComposeProject | null>(null)

  const opMutation = useMutation({
    mutationFn: ({ name, operation }: { name: string; operation: ComposeOperation }) =>
      api.dockerComposeOperation(name, operation),
    onMutate: ({ name, operation }) => setPendingKey(`${name}:${operation}`),
    onSuccess: (ref, { name, operation }) => {
      toast(`已加入任务:编排 ${name} ${OPERATION_LABEL[operation]}`, 'success', {
        label: '查看任务',
        onClick: () => openLog(ref.taskId),
      })
      // up/stop/down 为异步任务,列表状态由任务完成后刷新呈现
      void queryClient.invalidateQueries({ queryKey: qk.dockerCompose })
      void queryClient.invalidateQueries({ queryKey: qk.containers })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败,请重试', 'error'),
    onSettled: () => setPendingKey(null),
  })

  const deleteMutation = useMutation({
    mutationFn: (name: string) => api.deleteDockerCompose(name),
    onSuccess: () => {
      toast('编排已删除', 'success')
      void queryClient.invalidateQueries({ queryKey: qk.dockerCompose })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败,请重试', 'error'),
  })

  const handleOperate = useCallback(
    (project: ComposeProject, operation: ComposeOperation) => {
      opMutation.mutate({ name: project.name, operation })
    },
    [opMutation.mutate],
  )
  const handleEdit = useCallback((project: ComposeProject) => setEditName(project.name), [])
  const handleDelete = useCallback((project: ComposeProject) => setRemoveTarget(project), [])
  const closeEdit = useCallback(() => setEditName(null), [])
  const closeCreate = useCallback(() => setCreateOpen(false), [])
  const closeRemove = useCallback(() => setRemoveTarget(null), [])

  return (
    <div className="space-y-4">
      {!composeAvailable && projectsQuery.isSuccess ? (
        <p className="rounded-lg bg-blue-500/10 px-4 py-2.5 text-xs text-accent-ink-hi">
          Docker Compose 插件不可用,仅显示面板托管的编排,启动/停止操作不可用。
        </p>
      ) : null}

      <Card className="overflow-hidden">
        <CardHeader
          title="容器编排"
          description={`共 ${projects.length} 个编排项目`}
          actions={
            <Button size="sm" variant="primary" onClick={() => setCreateOpen(true)}>
              <Plus className="size-3.5" />
              新建编排
            </Button>
          }
        />
        {projectsQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : projectsQuery.isError ? (
          <ErrorState
            message={`编排列表加载失败:${projectsQuery.error instanceof Error ? projectsQuery.error.message : '未知错误'}`}
            onRetry={() => void projectsQuery.refetch()}
          />
        ) : projects.length === 0 ? (
          <EmptyState
            icon={FileCog}
            title="暂无编排"
            description="新建面板托管编排,或服务器上已有的 docker compose 项目会自动出现在这里"
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="lp-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>状态</th>
                  <th>来源</th>
                  <th>配置文件</th>
                  <th className="text-right">操作</th>
                </tr>
              </thead>
              <tbody>
                {projects.map((project) => {
                  const busy =
                    pendingKey != null && pendingKey.startsWith(`${project.name}:`)
                      ? (pendingKey.slice(project.name.length + 1) as ComposeOperation | 'delete')
                      : deleteMutation.isPending && removeTarget?.name === project.name
                        ? 'delete'
                        : null
                  return (
                    <ComposeRow
                      key={project.name}
                      project={project}
                      busyOp={busy}
                      onOperate={handleOperate}
                      onEdit={handleEdit}
                      onDelete={handleDelete}
                    />
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      {/* 按需挂载:关闭即卸载,表单/加载状态随之重置 */}
      {editName ? <ComposeEditDrawer key={editName} name={editName} onClose={closeEdit} /> : null}
      {createOpen ? <ComposeCreateDialog onClose={closeCreate} /> : null}

      <ConfirmDialog
        open={removeTarget !== null}
        title={`删除编排「${removeTarget?.name ?? ''}」`}
        description="将先销毁(down)该项目再删除托管目录与配置文件,不可恢复。"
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
