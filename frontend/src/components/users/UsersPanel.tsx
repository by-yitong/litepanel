import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, ShieldCheck, ShieldOff, Trash2, UserPlus, Users } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { api, qk } from '../../api/client'
import type { User, UserRole, UserStatus } from '../../api/types'
import { useMe } from '../../hooks/useMe'
import { formatDateTime } from '../../lib/format'
import { USERNAME_HINT, validateUsername } from '../../lib/username'
import { Badge, StatusDot } from '../ui/Badge'
import { Button, IconButton } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { FormError, SelectField, TextField } from '../ui/Field'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'

const ROLE_LABEL: Record<UserRole, string> = {
  admin: '管理员',
  user: '普通用户',
}

function RoleBadge({ role }: { role: UserRole }) {
  return <Badge tone={role === 'admin' ? 'blue' : 'slate'}>{ROLE_LABEL[role] ?? role}</Badge>
}

function StatusBadge({ status }: { status: UserStatus }) {
  if (status === 'enabled') {
    return (
      <Badge tone="blue">
        <StatusDot tone="blue" />
        启用
      </Badge>
    )
  }
  return <Badge tone="slate">已禁用</Badge>
}

/** 创建用户弹窗(用户名 + 密码 + 角色下拉) */
function CreateUserDialog({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: () => void }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [role, setRole] = useState<UserRole>('user')
  const [errors, setErrors] = useState<{ username?: string; password?: string }>({})
  const [formError, setFormError] = useState<string | null>(null)

  const createMutation = useMutation({
    mutationFn: () => api.createUser({ username: username.trim(), password, role }),
    onSuccess: () => {
      onCreated()
      // 关闭弹窗 + 列表新增行即为可见反馈,不发成功 toast
      setUsername('')
      setPassword('')
      setRole('user')
      setErrors({})
      setFormError(null)
    },
    onError: (err) => setFormError(err instanceof Error ? err.message : '创建失败,请重试'),
  })

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    setFormError(null)
    const next: typeof errors = {}
    const usernameError = validateUsername(username.trim())
    if (usernameError) next.username = usernameError
    if (password.length < 8) next.password = '密码至少 8 位'
    setErrors(next)
    if (Object.keys(next).length > 0) return
    createMutation.mutate()
  }

  return (
    <Dialog
      open={open}
      title="新建用户"
      description="同步创建同名系统用户(nologin)"
      onClose={onClose}
      widthClassName="max-w-md"
    >
      <form onSubmit={onSubmit} noValidate className="space-y-4">
        <TextField
          label="用户名"
          name="new-user-username"
          autoComplete="off"
          placeholder="如 alice"
          hint={USERNAME_HINT}
          value={username}
          error={errors.username}
          onChange={(e) => setUsername(e.target.value)}
        />
        <TextField
          label="密码"
          name="new-user-password"
          type="password"
          autoComplete="new-password"
          placeholder="至少 8 位"
          value={password}
          error={errors.password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <SelectField
          label="角色"
          name="new-user-role"
          value={role}
          onChange={(e) => setRole(e.target.value as UserRole)}
        >
          <option value="user">普通用户</option>
          <option value="admin">管理员</option>
        </SelectField>
        <FormError message={formError} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            取消
          </Button>
          <Button type="submit" variant="primary" loading={createMutation.isPending}>
            <UserPlus className="size-4" />
            创建用户
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

/** 重置密码弹窗 */
function ResetPasswordDialog({ target, onClose }: { target: User | null; onClose: () => void }) {
  const { toast } = useToast()
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)

  // 切换目标用户时清空表单(target 为列表行对象,query 刷新前引用稳定)
  useEffect(() => {
    setPassword('')
    setError(null)
  }, [target])

  const mutation = useMutation({
    mutationFn: (user: User) => api.updateUser(user.id, { password }),
    onSuccess: (_data, user) => {
      toast(`已重置「${user.username}」的密码`, 'success')
      onClose()
    },
    onError: (err) => setError(err instanceof Error ? err.message : '重置失败,请重试'),
  })

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!target) return
    if (password.length < 8) {
      setError('密码至少 8 位')
      return
    }
    setError(null)
    mutation.mutate(target)
  }

  return (
    <Dialog
      open={target !== null}
      title={`重置密码:${target?.username ?? ''}`}
      onClose={onClose}
      widthClassName="max-w-md"
    >
      <form onSubmit={onSubmit} noValidate className="space-y-4">
        <TextField
          label="新密码"
          name="reset-user-password"
          type="password"
          autoComplete="new-password"
          placeholder="至少 8 位"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <FormError message={error} />
        <div className="flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            取消
          </Button>
          <Button type="submit" variant="primary" loading={mutation.isPending}>
            确认重置
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

/** 用户管理面板(admin-only):表格 + 创建/重置密码/启停/角色/删除 */
export function UsersPanel() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { me } = useMe()

  const usersQuery = useQuery({ queryKey: qk.users, queryFn: api.listUsers })

  const [createOpen, setCreateOpen] = useState(false)
  const [resetTarget, setResetTarget] = useState<User | null>(null)
  const [disableTarget, setDisableTarget] = useState<User | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null)
  const [pendingKey, setPendingKey] = useState<string | null>(null)

  const invalidateUsers = () => void queryClient.invalidateQueries({ queryKey: qk.users })

  const statusMutation = useMutation({
    mutationFn: ({ user, status }: { user: User; status: UserStatus }) =>
      api.updateUser(user.id, { status }),
    onMutate: ({ user }) => setPendingKey(`status:${user.id}`),
    onSuccess: (_data, { status }) => {
      invalidateUsers()
      if (status === 'disabled') setDisableTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingKey(null),
  })

  const roleMutation = useMutation({
    mutationFn: ({ user, role }: { user: User; role: UserRole }) => api.updateUser(user.id, { role }),
    onMutate: ({ user }) => setPendingKey(`role:${user.id}`),
    onSuccess: () => invalidateUsers(),
    // 「不能禁用或降级当前登录的管理员」/「系统至少需要保留一个启用的管理员」等 400 由后端校验
    onError: (err) => toast(err instanceof Error ? err.message : '角色修改失败', 'error'),
    onSettled: () => setPendingKey(null),
  })

  const deleteMutation = useMutation({
    mutationFn: (user: User) => api.deleteUser(user.id),
    onMutate: (user) => setPendingKey(`delete:${user.id}`),
    onSuccess: () => {
      invalidateUsers()
      setDeleteTarget(null)
    },
    // 删除保护(名下仍有应用/站点)的 400 信息直接呈现
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
    onSettled: () => setPendingKey(null),
  })

  const users = usersQuery.data ?? []
  const deleteHasResources =
    deleteTarget != null && (deleteTarget.appCount > 0 || deleteTarget.siteCount > 0)

  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="用户"
        actions={
          <Button variant="primary" onClick={() => setCreateOpen(true)}>
            <UserPlus className="size-4" />
            新建用户
          </Button>
        }
      />

      {usersQuery.isPending ? (
        <SkeletonRows rows={4} />
      ) : usersQuery.isError ? (
        <ErrorState
          message={`用户列表加载失败:${usersQuery.error instanceof Error ? usersQuery.error.message : '未知错误'}`}
          onRetry={() => void usersQuery.refetch()}
        />
      ) : users.length === 0 ? (
        <EmptyState
          icon={Users}
          title="暂无用户"
          description="点击「新建用户」创建账号"
        />
      ) : (
        <div className="overflow-x-auto">
          <DataTable
            data={users}
            rowKey={(user) => user.id}
            columns={[
              {
                id: 'username',
                header: '用户名',
                accessor: (user) => user.username,
                cell: (user) => (
                  <>
                    <span className="font-medium text-slate-900">{user.username}</span>
                    {me != null && user.id === me.id ? (
                      <span className="ml-1.5 text-xs text-slate-400">当前登录</span>
                    ) : null}
                  </>
                ),
              },
              {
                id: 'role',
                header: '角色',
                accessor: (user) => user.role,
                cell: (user) => <RoleBadge role={user.role} />,
              },
              {
                id: 'status',
                header: '状态',
                accessor: (user) => user.status,
                cell: (user) => <StatusBadge status={user.status} />,
              },
              {
                id: 'appCount',
                header: '应用数',
                accessor: (user) => user.appCount,
                cellClassName: 'tabular-nums',
                cell: (user) => user.appCount,
              },
              {
                id: 'siteCount',
                header: '站点数',
                accessor: (user) => user.siteCount,
                cellClassName: 'tabular-nums',
                cell: (user) => user.siteCount,
              },
              {
                id: 'createdAt',
                header: '创建时间',
                accessor: (user) => user.createdAt,
                cellClassName: 'whitespace-nowrap text-xs',
                cell: (user) => formatDateTime(user.createdAt),
              },
              {
                id: 'actions',
                header: '操作',
                headerClassName: 'text-right',
                cell: (user) => {
                  const isSelf = me != null && user.id === me.id
                  return (
                    <div className="flex items-center justify-end gap-1.5">
                      <IconButton label={`重置 ${user.username} 的密码`} onClick={() => setResetTarget(user)}>
                        <KeyRound className="size-4" />
                      </IconButton>
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={isSelf}
                        loading={pendingKey === `role:${user.id}`}
                        title={isSelf ? '不能对当前登录用户执行此操作' : undefined}
                        onClick={() =>
                          roleMutation.mutate({
                            user,
                            role: user.role === 'admin' ? 'user' : 'admin',
                          })
                        }
                      >
                        {user.role === 'admin' ? (
                          <>
                            <ShieldOff className="size-3.5" />
                            降为普通用户
                          </>
                        ) : (
                          <>
                            <ShieldCheck className="size-3.5" />
                            设为管理员
                          </>
                        )}
                      </Button>
                      {user.status === 'enabled' ? (
                        <Button
                          size="sm"
                          variant="danger"
                          disabled={isSelf}
                          title={isSelf ? '不能对当前登录用户执行此操作' : undefined}
                          onClick={() => setDisableTarget(user)}
                        >
                          禁用
                        </Button>
                      ) : (
                        <Button
                          size="sm"
                          variant="secondary"
                          loading={pendingKey === `status:${user.id}`}
                          onClick={() => statusMutation.mutate({ user, status: 'enabled' })}
                        >
                          启用
                        </Button>
                      )}
                      <IconButton
                        label={`删除用户 ${user.username}`}
                        tone="danger"
                        disabled={isSelf}
                        title={isSelf ? '不能对当前登录用户执行此操作' : `删除用户 ${user.username}`}
                        onClick={() => setDeleteTarget(user)}
                      >
                        <Trash2 className="size-4" />
                      </IconButton>
                    </div>
                  )
                },
              },
            ]}
          />
        </div>
      )}

      <CreateUserDialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        onCreated={invalidateUsers}
      />

      <ResetPasswordDialog target={resetTarget} onClose={() => setResetTarget(null)} />

      <ConfirmDialog
        open={disableTarget !== null}
        title={`禁用用户「${disableTarget?.username ?? ''}」`}
        description="禁用后该用户的令牌立即失效,将无法登录面板。"
        confirmText="确认禁用"
        danger
        loading={statusMutation.isPending}
        onConfirm={() => disableTarget && statusMutation.mutate({ user: disableTarget, status: 'disabled' })}
        onClose={() => setDisableTarget(null)}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        title={`删除用户「${deleteTarget?.username ?? ''}」`}
        description={
          deleteHasResources
            ? `该用户名下仍有 ${deleteTarget?.appCount ?? 0} 个应用、${deleteTarget?.siteCount ?? 0} 个站点,需先清理后才能删除。`
            : '将永久删除该账号,不可恢复。'
        }
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={() => deleteTarget && deleteMutation.mutate(deleteTarget)}
        onClose={() => setDeleteTarget(null)}
      />
    </Card>
  )
}
