import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { PackagePlus, Pencil, Store, Trash2 } from 'lucide-react'
import { memo, useCallback, useState } from 'react'
import { ApiError } from '../../api/client'
import { storeAdminApi, storeAdminQk, storeQk } from '../../api/store'
import type { AdminStoreApp, StoreAppSource } from '../../api/store'
import type { BadgeTone } from '../ui/Badge'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { categoryMeta } from './category'
import { StoreAdminAppDrawer } from './StoreAdminAppDrawer'
import { StoreAppLogo } from './StoreAppLogo'
import { StoreSourcesCard } from './StoreSourcesCard'
import { cn } from '../../lib/format'

/** 来源徽标:builtin=内置 / manual=手动 / import=导入(蓝/青/灰,无绿紫) */
const SOURCE_META: Record<StoreAppSource, { label: string; tone: BadgeTone }> = {
  builtin: { label: '内置', tone: 'blue' },
  manual: { label: '手动', tone: 'cyan' },
  import: { label: '导入', tone: 'slate' },
}
const SOURCE_FALLBACK = { label: '未知', tone: 'slate' as const }

interface AdminAppCardProps {
  app: AdminStoreApp
  onEdit: (app: AdminStoreApp) => void
  onDelete: (app: AdminStoreApp) => void
}

/** 管理端应用卡片:memo 隔离,操作回调保持稳定 */
const AdminAppCard = memo(function AdminAppCard({ app, onEdit, onDelete }: AdminAppCardProps) {
  const meta = categoryMeta(app.category)
  const Icon = meta.icon
  const source = SOURCE_META[app.source] ?? SOURCE_FALLBACK

  return (
    <Card className="flex flex-col p-5">
      <div className="flex items-start gap-3">
        <StoreAppLogo
          key={app.logo}
          logo={app.logo}
          className="size-9"
          fallback={
            <span className={cn('flex size-9 shrink-0 items-center justify-center rounded-lg', meta.chip)}>
              <Icon className="size-5" aria-hidden />
            </span>
          }
        />
        <div className="min-w-0 flex-1">
          <h3 className="truncate text-sm font-semibold text-slate-900" title={app.name}>
            {app.name}
          </h3>
          <p className="mt-0.5 truncate font-mono text-xs text-slate-400" title={app.appKey}>
            {app.appKey}
          </p>
        </div>
        <Badge tone={source.tone}>{source.label}</Badge>
      </div>
      <div className="mt-4 flex flex-wrap items-center justify-between gap-2 pt-3">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <Badge tone="slate">{app.category}</Badge>
          <span className="text-xs text-slate-400">{app.versions.length} 个版本</span>
        </div>
        <div className="flex shrink-0 gap-2">
          <Button size="sm" variant="secondary" onClick={() => onEdit(app)}>
            <Pencil className="size-3.5" aria-hidden />
            编辑
          </Button>
          <Button size="sm" variant="danger" onClick={() => onDelete(app)}>
            <Trash2 className="size-3.5" aria-hidden />
            删除
          </Button>
        </div>
      </div>
    </Card>
  )
})

/**
 * Docker 页「应用管理」tab(admin-only,DockerPage 已按 isAdmin 过滤入口):
 * 卡片网格列出全部商店应用,支持新增 / 编辑 / 删除;列表 403 时静默隐藏内容。
 */
export function StoreAdminSection() {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const appsQuery = useQuery({ queryKey: storeAdminQk.apps, queryFn: storeAdminApi.list })
  const apps = appsQuery.data ?? []

  // 编辑目标;createOpen 独立标记,二者互斥挂载
  const [editTarget, setEditTarget] = useState<AdminStoreApp | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<AdminStoreApp | null>(null)

  const deleteMutation = useMutation({
    mutationFn: (app: AdminStoreApp) => storeAdminApi.remove(app.appKey),
    onSuccess: (_data, app) => {
      toast(`应用「${app.name}」已删除`, 'success')
      setRemoveTarget(null)
      void queryClient.invalidateQueries({ queryKey: storeAdminQk.apps })
      void queryClient.invalidateQueries({ queryKey: storeQk.apps })
    },
    onError: (err, app) => {
      // 409(仍有已安装实例)等:展示后端 message;弹窗保持打开,可查看提示后取消
      toast(err instanceof Error ? err.message : `删除「${app.name}」失败,请重试`, 'error')
    },
  })

  const openCreate = useCallback(() => setCreateOpen(true), [])
  const closeCreate = useCallback(() => setCreateOpen(false), [])
  const openEdit = useCallback((app: AdminStoreApp) => setEditTarget(app), [])
  const closeEdit = useCallback(() => setEditTarget(null), [])
  const openRemove = useCallback((app: AdminStoreApp) => setRemoveTarget(app), [])
  const closeRemove = useCallback(() => setRemoveTarget(null), [])

  // 非管理员触达(adminOnly tab 被直链访问等):静默隐藏,不渲染错误态
  if (appsQuery.isError) {
    const err = appsQuery.error
    if (err instanceof ApiError && err.status === 403) return null
    return (
      <Card>
        <ErrorState
          message={`应用列表加载失败:${err instanceof Error ? err.message : '未知错误'}`}
          onRetry={() => void appsQuery.refetch()}
        />
      </Card>
    )
  }

  return (
    <div className="space-y-4">
      {/* 应用源管理:独立卡片,同步完成后失效下方 apps 查询(导入结果出现在应用网格与商店) */}
      <StoreSourcesCard />

      <Card className="overflow-hidden">
        <CardHeader
          title="应用管理"
          description={`维护应用商店目录,共 ${apps.length} 个应用;变更即时同步到商店`}
          actions={
            <Button size="sm" variant="primary" onClick={openCreate}>
              <PackagePlus className="size-3.5" aria-hidden />
              新增应用
            </Button>
          }
        />
        {appsQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : apps.length === 0 ? (
          <EmptyState
            icon={Store}
            title="暂无应用"
            description="目录为空。点击「新增应用」添加自定义应用,添加后即刻出现在应用商店"
            action={
              <Button variant="primary" size="sm" onClick={openCreate}>
                <PackagePlus className="size-3.5" aria-hidden />
                新增应用
              </Button>
            }
          />
        ) : null}
      </Card>

      {appsQuery.isSuccess && apps.length > 0 ? (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
          {apps.map((app) => (
            <AdminAppCard key={app.appKey} app={app} onEdit={openEdit} onDelete={openRemove} />
          ))}
        </div>
      ) : null}

      {/* 按需挂载:关闭即卸载,表单状态随之重置 */}
      {createOpen ? <StoreAdminAppDrawer onClose={closeCreate} app={null} /> : null}
      {editTarget ? (
        <StoreAdminAppDrawer key={editTarget.appKey} app={editTarget} onClose={closeEdit} />
      ) : null}

      <ConfirmDialog
        open={removeTarget != null}
        title={`删除应用「${removeTarget?.name ?? ''}」`}
        description="将从商店目录移除该应用及其全部版本;已安装实例不受影响,存在实例时后端将拒绝删除。"
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (removeTarget) deleteMutation.mutate(removeTarget)
        }}
        onClose={closeRemove}
      />
    </div>
  )
}
