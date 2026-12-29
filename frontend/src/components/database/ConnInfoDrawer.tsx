import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Eye, EyeOff, KeyRound, TriangleAlert } from 'lucide-react'
import { memo, useCallback, useState, type FormEvent } from 'react'
import { Button, IconButton } from '../ui/Button'
import { Drawer } from '../ui/Drawer'
import { ErrorState } from '../ui/ErrorState'
import { TextField } from '../ui/Field'
import { Skeleton } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { copyText } from '../../lib/clipboard'

/** 引擎标识(连接示例与密码规则按此区分) */
export type ConnInfoEngine = 'mysql' | 'postgres' | 'redis'

/**
 * 连接信息契约结构(三类型同形,由 props 传入对应 api 封装):
 * host/port = 本机宿主进程地址;dockerHost = Docker 网桥;externalHost = 外部可达地址。
 */
export interface ConnInfo {
  kind: string
  host: string
  port: number
  /** Redis 无账号概念,空串时不展示用户名行 */
  username: string
  password: string
  dockerHost: string | null
  externalHost: string | null
}

/** 引擎差异文案:修改密码的前端规则提示 */
const ENGINE_META: Record<ConnInfoEngine, { passwordHint: string; placeholder: string }> = {
  mysql: {
    passwordHint: '可打印 ASCII 字符,且不含引号与反斜杠',
    placeholder: '可打印 ASCII,不含引号与反斜杠',
  },
  postgres: {
    passwordHint: '可打印 ASCII 字符,且不含引号与反斜杠',
    placeholder: '可打印 ASCII,不含引号与反斜杠',
  },
  redis: {
    passwordHint: '留空提交表示取消密码',
    placeholder: '留空提交表示取消密码',
  },
}

/** 连接信息查询键工厂(模块级稳定;engine 隔离三类型同 id 的服务器) */
export const connInfoQk = {
  info: (engine: ConnInfoEngine, serverId: number) => ['db-conn-info', engine, serverId] as const,
}

/** 按引擎生成连接示例(占位 host 由调用方替换为 dockerHost / externalHost) */
function buildExample(engine: ConnInfoEngine, host: string, port: number, info: ConnInfo): string {
  const user = info.username ? `${info.username}@` : ''
  switch (engine) {
    case 'mysql':
      return info.username
        ? `mysql -h ${host} -P ${port} -u ${info.username} -p`
        : `mysql -h ${host} -P ${port} -p`
    case 'postgres':
      return `postgresql://${user}${host}:${port}/dbname`
    case 'redis':
      return info.password ? `redis://:${info.password}@${host}:${port}` : `redis://${host}:${port}`
  }
}

/** 复制按钮(SitesPage nginx.conf 同款模式:Clipboard API + 2s 已复制回显) */
const CopyButton = memo(function CopyButton({
  text,
  label = '复制',
  disabled = false,
}: {
  text: string
  label?: string
  disabled?: boolean
}) {
  const { toast } = useToast()
  const [copied, setCopied] = useState(false)

  const copy = useCallback(async () => {
    try {
      await copyText(text)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('复制失败,请手动选择复制', 'error')
    }
  }, [text, toast])

  return (
    <Button size="sm" variant="secondary" disabled={disabled || !text} onClick={() => void copy()}>
      {copied ? <Check className="size-3.5" aria-hidden /> : <Copy className="size-3.5" aria-hidden />}
      {copied ? '已复制' : label}
    </Button>
  )
})

/** 地址区块:标题 + 地址 + 连接示例 + 复制;地址不可用时整块降级为说明文字 */
const AddressBlock = memo(function AddressBlock({
  title,
  address,
  example,
  fallback,
  warning,
}: {
  title: string
  address: string | null
  example: string | null
  /** 地址不可用(dockerHost / externalHost 为 null)时的说明 */
  fallback: string
  /** 地址下方的警示小字 */
  warning?: string
}) {
  return (
    <div className="rounded-lg bg-slate-50/60 px-4 py-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-xs font-medium text-slate-700">{title}</p>
        {address ? <CopyButton text={example ?? address} label="复制示例" /> : null}
      </div>
      {address ? (
        <>
          <p className="mt-2 break-all font-mono text-sm text-slate-900">{address}</p>
          {example ? (
            <p className="mt-1.5 break-all rounded-md bg-slate-100 px-2.5 py-1.5 font-mono text-xs leading-relaxed text-slate-700">
              {example}
            </p>
          ) : null}
          {warning ? (
            <p className="mt-2 flex items-start gap-1.5 text-xs leading-relaxed text-slate-500">
              <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-danger-ink" aria-hidden />
              {warning}
            </p>
          ) : null}
        </>
      ) : (
        <p className="mt-2 text-xs text-slate-400">{fallback}</p>
      )}
    </div>
  )
})

export interface ConnInfoDrawerProps {
  engine: ConnInfoEngine
  serverId: number
  serverName: string
  /** 对应类型的 conn-info api(父层直接传 dbApi / pgApi / redisApi 的封装) */
  fetchInfo: (serverId: number) => Promise<ConnInfo>
  /** 对应类型的改密 api;redis 传空串 = 取消密码 */
  changePassword: (serverId: number, password: string) => Promise<unknown>
  onClose: () => void
}

/**
 * 连接信息抽屉(kind=local 专用,三类型共用,类型差异经 props):
 * 三个地址区块(宿主进程 / Docker 容器 / 外部访问,各带复制按钮)
 * + 账号区块(密码默认掩码、眼睛切换明文、复制、内联修改表单)。
 * 按需挂载(父层条件渲染),关闭即卸载重置内部状态。
 */
export function ConnInfoDrawer({
  engine,
  serverId,
  serverName,
  fetchInfo,
  changePassword,
  onClose,
}: ConnInfoDrawerProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [showPassword, setShowPassword] = useState(false)
  const [editingPassword, setEditingPassword] = useState(false)
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [formErrors, setFormErrors] = useState<{ password?: string; confirm?: string }>({})

  const infoQuery = useQuery({
    queryKey: connInfoQk.info(engine, serverId),
    queryFn: () => fetchInfo(serverId),
    retry: 1,
  })
  const info = infoQuery.data

  const changeMutation = useMutation({
    mutationFn: (password: string) => changePassword(serverId, password),
    onSuccess: () => {
      toast('密码已更新', 'success')
      setEditingPassword(false)
      setNewPassword('')
      setConfirmPassword('')
      setFormErrors({})
      void queryClient.invalidateQueries({ queryKey: connInfoQk.info(engine, serverId) })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '修改失败,请重试', 'error'),
  })

  const toggleShowPassword = useCallback(() => setShowPassword((v) => !v), [])

  const startEdit = useCallback(() => {
    setEditingPassword(true)
    setNewPassword('')
    setConfirmPassword('')
    setFormErrors({})
  }, [])
  const cancelEdit = useCallback(() => {
    setEditingPassword(false)
    setNewPassword('')
    setConfirmPassword('')
    setFormErrors({})
  }, [])
  const toggleEditing = useCallback(() => {
    if (editingPassword) cancelEdit()
    else startEdit()
  }, [editingPassword, cancelEdit, startEdit])

  /** 前端规则:mysql/pg 非空 + 可打印 ASCII 不含引号反斜杠;redis 允许留空 */
  const validateForm = (): boolean => {
    const next: { password?: string; confirm?: string } = {}
    if (engine !== 'redis') {
      if (!newPassword) next.password = '请输入新密码'
      else if (/['"\\]/.test(newPassword) || /[^\x20-\x7E]/.test(newPassword)) {
        next.password = '密码仅支持可打印 ASCII 且不能包含引号、反斜杠'
      }
    }
    if (newPassword !== confirmPassword) next.confirm = '两次输入的密码不一致'
    setFormErrors(next)
    return next.password === undefined && next.confirm === undefined
  }

  const submitNewPassword = (e: FormEvent) => {
    e.preventDefault()
    if (changeMutation.isPending || !validateForm()) return
    changeMutation.mutate(newPassword)
  }

  const engineMeta = ENGINE_META[engine]

  return (
    <Drawer open title={`连接信息 · ${serverName}`} description="本机接入的服务地址与账号" onClose={onClose}>
      {infoQuery.isPending ? (
        <div className="space-y-3" aria-label="连接信息加载中">
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-28 w-full" />
        </div>
      ) : infoQuery.isError ? (
        <ErrorState
          message={`连接信息加载失败:${infoQuery.error instanceof Error ? infoQuery.error.message : '未知错误'}`}
          onRetry={() => void infoQuery.refetch()}
        />
      ) : info ? (
        <div className="space-y-4">
          <section aria-label="连接地址" className="space-y-2.5">
            <AddressBlock
              title="普通项目(同机宿主进程)"
              address={`${info.host}:${info.port}`}
              example={buildExample(engine, info.host, info.port, info)}
              fallback="未获取到本机地址"
            />
            <AddressBlock
              title="Docker 项目(同机容器)"
              address={info.dockerHost ? `${info.dockerHost}:${info.port}` : null}
              example={info.dockerHost ? buildExample(engine, info.dockerHost, info.port, info) : null}
              fallback="未检测到 Docker 网桥"
            />
            <AddressBlock
              title="外部项目(跨机访问)"
              address={info.externalHost ? `${info.externalHost}:${info.port}` : null}
              example={info.externalHost ? buildExample(engine, info.externalHost, info.port, info) : null}
              fallback="未能探测到服务器地址"
              warning="需在防火墙放行该端口,并确认数据库监听 0.0.0.0"
            />
          </section>

          {/* 账号区块:用户名(Redis 无则不显示)+ 密码(掩码/明文/复制/修改) */}
          <section aria-label="账号" className="rounded-lg bg-slate-50/60 px-4 py-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="text-xs font-medium text-slate-700">账号</p>
              <Button size="sm" variant="secondary" onClick={toggleEditing}>
                <KeyRound className="size-3.5" aria-hidden />
                {editingPassword ? '收起修改' : '修改密码'}
              </Button>
            </div>

            {info.username ? (
              <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
                <p className="flex min-w-0 flex-1 items-center gap-2">
                  <span className="w-10 shrink-0 text-xs text-slate-400">用户名</span>
                  <span className="min-w-0 break-all font-mono text-sm text-slate-900">
                    {info.username}
                  </span>
                </p>
                <CopyButton text={info.username} />
              </div>
            ) : null}

            <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
              <p className="flex min-w-0 flex-1 items-center gap-2">
                <span className="w-10 shrink-0 text-xs text-slate-400">密码</span>
                {info.password ? (
                  showPassword ? (
                    <span className="min-w-0 break-all font-mono text-sm text-slate-900">
                      {info.password}
                    </span>
                  ) : (
                    <span className="font-mono text-sm tracking-widest text-slate-500">
                      ••••••••
                    </span>
                  )
                ) : (
                  <span className="text-xs text-slate-400">未设置</span>
                )}
              </p>
              {info.password ? (
                <div className="flex shrink-0 items-center gap-1.5">
                  <IconButton
                    label={showPassword ? '隐藏密码' : '显示密码'}
                    aria-pressed={showPassword}
                    onClick={toggleShowPassword}
                  >
                    {showPassword ? <EyeOff className="size-4" aria-hidden /> : <Eye className="size-4" aria-hidden />}
                  </IconButton>
                  <CopyButton text={info.password} />
                </div>
              ) : null}
            </div>

            {editingPassword ? (
              <form className="mt-3 space-y-3 border-t border-hairline pt-3" onSubmit={submitNewPassword}>
                <TextField
                  label="新密码"
                  name="conn-info-new-password"
                  type="password"
                  autoComplete="new-password"
                  placeholder={engineMeta.placeholder}
                  hint={engineMeta.passwordHint}
                  error={formErrors.password}
                  value={newPassword}
                  disabled={changeMutation.isPending}
                  onChange={(e) => {
                    setNewPassword(e.target.value)
                    if (formErrors.password) setFormErrors((prev) => ({ ...prev, password: undefined }))
                  }}
                />
                <TextField
                  label="确认新密码"
                  name="conn-info-confirm-password"
                  type="password"
                  autoComplete="new-password"
                  placeholder="再次输入新密码"
                  error={formErrors.confirm}
                  value={confirmPassword}
                  disabled={changeMutation.isPending}
                  onChange={(e) => {
                    setConfirmPassword(e.target.value)
                    if (formErrors.confirm) setFormErrors((prev) => ({ ...prev, confirm: undefined }))
                  }}
                />
                <div className="flex justify-end gap-2">
                  <Button size="sm" variant="secondary" disabled={changeMutation.isPending} onClick={cancelEdit}>
                    取消
                  </Button>
                  <Button size="sm" variant="primary" type="submit" loading={changeMutation.isPending}>
                    保存新密码
                  </Button>
                </div>
              </form>
            ) : null}
          </section>
        </div>
      ) : null}
    </Drawer>
  )
}
