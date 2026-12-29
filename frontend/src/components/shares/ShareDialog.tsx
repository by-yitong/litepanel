import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Share2, Trash2 } from 'lucide-react'
import { memo, useCallback, useEffect, useState } from 'react'
import {
  sharesApi,
  sharesQk,
  type ShareGrant,
  type ShareResourceType,
  type ShareTargetType,
  type ShareUpsertPayload,
} from '../../api/shares'
import { cn } from '../../lib/format'
import { sharePermMeta } from '../../lib/labels'
import { Badge } from '../ui/Badge'
import { Button, IconButton } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { SelectField } from '../ui/Field'
import { Skeleton } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'

export interface ShareDialogProps {
  open: boolean
  onClose: () => void
  resourceType: ShareResourceType
  /** site 为站点 ID 十进制串;container 为容器短 ID */
  resourceKey: string
  resourceName: string
}

/** 共享对象选项:与 SiteDialog 的 HTTPS 选项同一分段按钮样式 */
const TARGET_OPTIONS: Array<{ key: ShareTargetType; label: string; hint: string }> = [
  { key: 'user', label: '指定用户', hint: '仅所选用户可访问' },
  { key: 'all', label: '所有人', hint: '面板内全部用户可访问' },
]

/** 可追加的权限('view' 恒有,不出现在选项里) */
const PERM_OPTIONS = [
  { key: 'manage', label: '修改', hint: '站点编辑与启停、容器启停、共享目录可写' },
  { key: 'delete', label: '卸载', hint: '删除站点、移除容器' },
] as const

interface GrantRowProps {
  grant: ShareGrant
  removing: boolean
  onRemove: (id: number) => void
}

/** 授权行:memo 化;grant 为查询数组的元素引用,onRemove 为稳定回调 */
const GrantRow = memo(function GrantRow({ grant, removing, onRemove }: GrantRowProps) {
  const target = grant.targetType === 'all' ? '所有人' : `指定用户 ${grant.targetUsername}`
  // 'view' 恒有:展示时与显式权限合并去重
  const perms = Array.from(new Set(['view', ...grant.perms]))
  return (
    <li className="flex items-center justify-between gap-3 py-2.5 first:pt-1 last:pb-0.5">
      <div className="min-w-0">
        <p className="truncate text-sm text-slate-700">{target}</p>
        <div className="mt-1 flex flex-wrap gap-1">
          {perms.map((perm) => {
            const meta = sharePermMeta(perm)
            return (
              <Badge key={perm} tone={meta.tone}>
                {meta.label}
              </Badge>
            )
          })}
        </div>
      </div>
      <IconButton
        label={grant.targetType === 'all' ? '移除所有人的共享' : `移除 ${grant.targetUsername} 的共享`}
        tone="danger"
        disabled={removing}
        onClick={() => onRemove(grant.id)}
      >
        <Trash2 className="size-4" />
      </IconButton>
    </li>
  )
})

/**
 * 通用共享管理对话框(v0.7):查看/添加/移除某资源的授权。
 * memo 化:props 全为原始值 + 稳定 onClose,页面轮询状态刷新时不重渲染弹窗子树。
 */
export const ShareDialog = memo(function ShareDialog({
  open,
  onClose,
  resourceType,
  resourceKey,
  resourceName,
}: ShareDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [targetType, setTargetType] = useState<ShareTargetType>('user')
  const [username, setUsername] = useState('')
  const [permManage, setPermManage] = useState(false)
  const [permDelete, setPermDelete] = useState(false)

  // 每次打开重置表单(页面级单实例复用)
  useEffect(() => {
    if (open) {
      setTargetType('user')
      setUsername('')
      setPermManage(false)
      setPermDelete(false)
    }
  }, [open])

  // 当前资源授权列表 + 用户选项:仅打开时拉取
  const grantsQuery = useQuery({
    queryKey: sharesQk.grants(resourceType, resourceKey),
    queryFn: () => sharesApi.list(resourceType, resourceKey),
    enabled: open,
    // 切换资源保留上一份授权列表不闪空
    placeholderData: (prev) => prev,
  })
  const usersQuery = useQuery({
    queryKey: sharesQk.userOptions,
    queryFn: sharesApi.userOptions,
    staleTime: 60_000,
    enabled: open,
  })
  // 共享目标仅列普通用户(admin 由权限体系天然全量)
  const normalUsers = usersQuery.data ? usersQuery.data.users.filter((u) => u.role === 'user') : []

  const invalidateGrants = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: sharesQk.grants(resourceType, resourceKey) })
    // 「我被共享的」同步失效,共享目录/容器权限不显过期授权
    void queryClient.invalidateQueries({ queryKey: sharesQk.mine })
  }, [queryClient, resourceType, resourceKey])

  const upsertMutation = useMutation({
    mutationFn: (payload: ShareUpsertPayload) => sharesApi.upsert(payload),
    onSuccess: () => {
      toast('共享设置已保存', 'success')
      invalidateGrants()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败,请重试', 'error'),
  })

  const removeMutation = useMutation({
    mutationFn: (id: number) => sharesApi.remove(id),
    onSuccess: () => {
      toast('已移除共享', 'success')
      invalidateGrants()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '移除失败,请重试', 'error'),
  })

  const handleRemove = useCallback((id: number) => removeMutation.mutate(id), [removeMutation.mutate])

  const submit = useCallback(() => {
    if (targetType === 'user' && !username) return
    const perms: string[] = []
    if (permManage) perms.push('manage')
    if (permDelete) perms.push('delete')
    upsertMutation.mutate({
      resourceType,
      resourceKey,
      targetType,
      targetUsername: targetType === 'user' ? username : undefined,
      perms,
    })
  }, [targetType, username, permManage, permDelete, resourceType, resourceKey, upsertMutation.mutate])

  const grants = grantsQuery.data ?? []
  const userSelectBlocked = targetType === 'user' && !usersQuery.isPending && normalUsers.length === 0
  const submitDisabled =
    upsertMutation.isPending || userSelectBlocked || (targetType === 'user' && !username)
  const submitTitle = userSelectBlocked
    ? '暂无可共享的普通用户'
    : targetType === 'user' && !username
      ? '请选择用户'
      : undefined

  return (
    <Dialog
      open={open}
      title={`共享 · ${resourceName}`}
      description="再次保存会更新其权限"
      onClose={onClose}
      widthClassName="max-w-xl"
    >
      <div className="space-y-5">
        {/* 当前授权列表 */}
        <section aria-label="当前共享" className="rounded-lg bg-slate-50 px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-sm font-medium text-slate-700">当前共享</h3>
            {grants.length > 0 ? <span className="text-xs text-slate-400">{grants.length} 条</span> : null}
          </div>
          <div className="mt-1">
            {grantsQuery.isPending ? (
              <div className="space-y-2 py-2">
                <Skeleton className="h-11 w-full" />
                <Skeleton className="h-11 w-full" />
              </div>
            ) : grantsQuery.isError ? (
              <div className="flex items-center justify-between gap-2 py-3 text-xs text-danger-ink">
                <span className="min-w-0">
                  授权列表加载失败:
                  {grantsQuery.error instanceof Error ? grantsQuery.error.message : '未知错误'}
                </span>
                <Button size="sm" variant="secondary" onClick={() => void grantsQuery.refetch()}>
                  重试
                </Button>
              </div>
            ) : grants.length === 0 ? (
              <p className="py-3 text-center text-xs text-slate-400">尚未共享给任何人</p>
            ) : (
              <ul className="divide-y divide-hairline">
                {grants.map((grant) => (
                  <GrantRow
                    key={grant.id}
                    grant={grant}
                    removing={removeMutation.isPending}
                    onRemove={handleRemove}
                  />
                ))}
              </ul>
            )}
          </div>
        </section>

        {/* 添加共享 */}
        <section aria-label="添加共享" className="space-y-3">
          <h3 className="text-sm font-medium text-slate-700">添加共享</h3>

          <div role="group" aria-label="共享对象" className="grid grid-cols-2 gap-2">
            {TARGET_OPTIONS.map(({ key, label, hint }) => (
              <button
                key={key}
                type="button"
                aria-pressed={targetType === key}
                onClick={() => setTargetType(key)}
                className={cn(
                  'rounded-lg px-3 py-2.5 text-left transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  targetType === key ? 'bg-blue-500/15' : 'hover:bg-slate-50',
                )}
              >
                <span
                  className={cn(
                    'block text-sm font-medium',
                    targetType === key ? 'text-accent-ink-hi' : 'text-slate-700',
                  )}
                >
                  {label}
                </span>
                <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
              </button>
            ))}
          </div>

          {targetType === 'user' ? (
            usersQuery.isPending ? (
              <p className="text-xs text-slate-400">用户列表加载中…</p>
            ) : normalUsers.length === 0 ? (
              <p className="rounded-lg bg-slate-50 px-3 py-2.5 text-xs text-slate-500">
                暂无可共享的普通用户,请先在「设置 · 用户」中创建
              </p>
            ) : (
              <SelectField
                label="用户"
                name="share-target-user"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
              >
                <option value="">请选择用户</option>
                {normalUsers.map((u) => (
                  <option key={u.username} value={u.username}>
                    {u.username}
                  </option>
                ))}
              </SelectField>
            )
          ) : null}

          <fieldset>
            <legend className="lp-label">权限</legend>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {PERM_OPTIONS.map(({ key, label, hint }) => {
                const checked = key === 'manage' ? permManage : permDelete
                const onChange = key === 'manage' ? setPermManage : setPermDelete
                return (
                  <label
                    key={key}
                    className="flex cursor-pointer items-start gap-2.5 rounded-lg bg-slate-50 px-3 py-2.5 transition-colors hover:bg-raised-hover"
                  >
                    <Checkbox className="mt-0.5" checked={checked} onChange={onChange} />
                    <span className="min-w-0">
                      <span className="block text-sm font-medium text-slate-700">{label}</span>
                      <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
                    </span>
                  </label>
                )
              })}
            </div>
          </fieldset>

          <div className="flex justify-end gap-2 pt-1">
            <Button variant="secondary" onClick={onClose} disabled={upsertMutation.isPending}>
              关闭
            </Button>
            <Button
              variant="primary"
              loading={upsertMutation.isPending}
              disabled={submitDisabled}
              title={submitTitle}
              onClick={submit}
            >
              <Share2 className="size-3.5" />
              保存共享
            </Button>
          </div>
        </section>
      </div>
    </Dialog>
  )
})
