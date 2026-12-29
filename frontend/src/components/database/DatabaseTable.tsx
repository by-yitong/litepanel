import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Database, Eye, EyeOff, KeyRound, Table2, Trash2 } from 'lucide-react'
import { memo, useCallback, useEffect, useState } from 'react'

import { useMe } from '../../hooks/useMe'
import { copyText } from '../../lib/clipboard'
import { Badge } from '../ui/Badge'
import { Button, IconButton } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { DataTable } from '../ui/DataTable'
import { DeleteToTrashDialog } from '../ui/DeleteToTrashDialog'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { SelectField, TextField } from '../ui/Field'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { DatabasePasswordDialog } from './DatabasePasswordDialog'
import { formatSizeMB } from './meta'

// ---------- 类型 ----------

/** 引擎标识:仅影响列文案(字符集/编码)与字符集输入(仅 MySQL) */
export type DatabaseEngine = 'mysql' | 'pg'

/** 库列表行(MySQL 带 charset、PG 带 encoding,结构兼容两条 api 的返回) */
export interface DatabaseRow {
  name: string
  sizeMB: number
  /** MySQL 字符集 */
  charset?: string
  /** PG 编码 */
  encoding?: string
  /** 每库专属账号;历史库为空串 */
  username: string
  password: string
}

export interface DatabaseCreatePayload {
  name: string
  /** 仅 MySQL */
  charset?: string
  /** 留空 = 后端自动生成 16 位密码 */
  password?: string
}

/** 建库响应:实际库名 + 专属账号凭据 */
export interface DatabaseCreateResult {
  name: string
  username: string
  password: string
}

// ---------- 单元格 / 行 ----------

/** 密码单元格:掩码 + 眼睛切换 + 复制(模式照抄 ConnInfoDrawer);历史库空密码显示 — */
const PasswordCell = memo(function PasswordCell({ password }: { password: string }) {
  const { toast } = useToast()
  const [visible, setVisible] = useState(false)
  const [copied, setCopied] = useState(false)

  const toggle = useCallback(() => setVisible((v) => !v), [])
  const copy = useCallback(async () => {
    try {
      await copyText(password)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('复制失败,请手动选择复制', 'error')
    }
  }, [password, toast])

  if (!password) {
    return <span className="text-xs text-slate-400">—</span>
  }

  return (
    <div className="flex items-center gap-0.5">
      {visible ? (
        <span className="min-w-0 max-w-44 break-all font-mono text-xs text-slate-700" title={password}>
          {password}
        </span>
      ) : (
        <span className="font-mono text-xs tracking-widest text-slate-500">••••••••</span>
      )}
      <IconButton label={visible ? '隐藏密码' : '显示密码'} aria-pressed={visible} onClick={toggle}>
        {visible ? <EyeOff className="size-3.5" aria-hidden /> : <Eye className="size-3.5" aria-hidden />}
      </IconButton>
      <IconButton label={copied ? '已复制' : '复制密码'} onClick={() => void copy()}>
        {copied ? <Check className="size-3.5" aria-hidden /> : <Copy className="size-3.5" aria-hidden />}
      </IconButton>
    </div>
  )
})

// ---------- 新建库弹窗 ----------

const DB_CHARSETS = ['utf8mb4', 'utf8', 'latin1']

interface CreateDatabaseDialogProps {
  open: boolean
  engine: DatabaseEngine
  isAdmin: boolean
  loading: boolean
  onSubmit: (payload: DatabaseCreatePayload) => void
  onClose: () => void
}

/** 新建库弹窗(MySQL / PG 共用):库名 + 密码(留空自动生成)+ 字符集(仅 MySQL) */
function CreateDatabaseDialog({ open, engine, isAdmin, loading, onSubmit, onClose }: CreateDatabaseDialogProps) {
  const { me } = useMe()
  const [name, setName] = useState('')
  const [charset, setCharset] = useState('utf8mb4')
  const [password, setPassword] = useState('')
  const [errors, setErrors] = useState<{ name?: string; password?: string }>({})

  useEffect(() => {
    if (!open) return
    setName('')
    setCharset('utf8mb4')
    setPassword('')
    setErrors({})
  }, [open])

  const submit = () => {
    const next: { name?: string; password?: string } = {}
    if (!/^[A-Za-z0-9_]+$/.test(name.trim())) next.name = '库名仅支持字母、数字与下划线'
    if (password && (/['"\\]/.test(password) || /[^\x20-\x7E]/.test(password))) {
      next.password = '密码仅支持可打印 ASCII 且不能包含引号、反斜杠'
    }
    setErrors(next)
    if (next.name !== undefined || next.password !== undefined) return

    const payload: DatabaseCreatePayload = { name: name.trim() }
    if (engine === 'mysql') payload.charset = charset
    if (password) payload.password = password
    onSubmit(payload)
  }

  return (
    <Dialog
      open={open}
      title="添加数据库"
      description="生成专属账号,仅该库可用"
      onClose={onClose}
    >
      <div className="space-y-4">
        <TextField
          label="库名"
          name="db-table-create-name"
          placeholder="如:shop_1"
          value={name}
          error={errors.name}
          spellCheck={false}
          className="font-mono text-xs"
          hint={
            isAdmin
              ? '仅支持字母、数字与下划线'
              : me
                ? `实际库名将为 ${me.username}_${name.trim() || 'xxx'}(自动加用户名前缀)`
                : '仅支持字母、数字与下划线'
          }
          disabled={loading}
          onChange={(e) => {
            setName(e.target.value)
            if (errors.name) setErrors((prev) => ({ ...prev, name: undefined }))
          }}
        />
        {engine === 'mysql' ? (
          <SelectField
            label="字符集"
            name="db-table-create-charset"
            value={charset}
            hint="utf8mb4 完整支持中文与 Emoji"
            disabled={loading}
            onChange={(e) => setCharset(e.target.value)}
          >
            {DB_CHARSETS.map((cs) => (
              <option key={cs} value={cs}>
                {cs}
                {cs === 'utf8mb4' ? '(推荐)' : ''}
              </option>
            ))}
          </SelectField>
        ) : null}
        <TextField
          label="密码"
          name="db-table-create-password"
          type="password"
          autoComplete="new-password"
          placeholder="留空自动生成 16 位密码"
          hint="留空自动生成 16 位密码;也可自定义(可打印 ASCII,不含引号与反斜杠)"
          value={password}
          error={errors.password}
          disabled={loading}
          onChange={(e) => {
            setPassword(e.target.value)
            if (errors.password) setErrors((prev) => ({ ...prev, password: undefined }))
          }}
        />
        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={loading}>
            取消
          </Button>
          <Button variant="primary" loading={loading} onClick={submit}>
            创建数据库
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

// ---------- 主组件 ----------

export interface DatabaseTableProps {
  engine: DatabaseEngine
  serverId: number
  isAdmin: boolean
  /** 库列表查询键(含 serverId,切换服务器即换数据源) */
  queryKey: readonly unknown[]
  listDatabases: (serverId: number) => Promise<DatabaseRow[]>
  createDatabase: (serverId: number, payload: DatabaseCreatePayload) => Promise<DatabaseCreateResult>
  changeDatabasePassword: (serverId: number, name: string, password: string) => Promise<unknown>
  /** 删除库:permanent=false 移入回收站,true 彻底删除 */
  dropDatabase: (serverId: number, name: string, permanent: boolean) => Promise<unknown>
  /** 新建弹窗由页级工具栏「添加数据库」驱动(受控) */
  createOpen: boolean
  onCreateClose: () => void
  /** v0.8:操作列「管理」进入表级管理层;未传则不渲染该按钮 */
  onManage?: (row: DatabaseRow) => void
}

/**
 * 库管理区块(MySQL / PostgreSQL 共用,engine 区分列文案与字符集输入):
 * 数据库名 / 专属账号 / 密码(掩码+眼睛+复制)/ 大小 / 字符集(编码)/ 操作(改密、删除)。
 * 历史库(无专属账号)账号与密码列显示 —,改密按钮禁用;
 * 建库成功凭据仅在 toast 中强调展示一次并附「复制密码」。
 */
export function DatabaseTable({
  engine,
  serverId,
  isAdmin,
  queryKey,
  listDatabases,
  createDatabase,
  changeDatabasePassword,
  dropDatabase,
  createOpen,
  onCreateClose,
  onManage,
}: DatabaseTableProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const listQuery = useQuery({
    queryKey,
    queryFn: () => listDatabases(serverId),
    // 切换服务器保留上一份库列表不闪空
    placeholderData: (prev) => prev,
  })

  const [passwordTarget, setPasswordTarget] = useState<DatabaseRow | null>(null)
  const [dropTarget, setDropTarget] = useState<DatabaseRow | null>(null)

  const invalidate = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey })
  }, [queryClient, queryKey])

  const createMutation = useMutation({
    mutationFn: (payload: DatabaseCreatePayload) => createDatabase(serverId, payload),
    onSuccess: (result) => {
      invalidate()
      onCreateClose()
      toast(`已创建 ${result.name}(账号 ${result.username} / 密码 ${result.password})`, 'success', {
        label: '复制密码',
        onClick: () => {
          void copyText(result.password)
            .then(() => toast('密码已复制', 'success'))
            .catch(() => toast('复制失败,请手动记录密码', 'error'))
        },
      })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '创建失败,请重试', 'error'),
  })

  const changePasswordMutation = useMutation({
    mutationFn: (input: { name: string; password: string }) =>
      changeDatabasePassword(serverId, input.name, input.password),
    onSuccess: () => {
      invalidate()
      setPasswordTarget(null)
      toast('密码已更新', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '修改失败,请重试', 'error'),
  })

  const dropMutation = useMutation({
    mutationFn: (input: { name: string; permanent: boolean }) =>
      dropDatabase(serverId, input.name, input.permanent),
    onSuccess: () => {
      invalidate()
      setDropTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const handleChangePassword = useCallback((row: DatabaseRow) => setPasswordTarget(row), [])
  const closePassword = useCallback(() => setPasswordTarget(null), [])
  const submitPassword = useCallback(
    (password: string) => {
      if (passwordTarget) changePasswordMutation.mutate({ name: passwordTarget.name, password })
    },
    [changePasswordMutation, passwordTarget],
  )
  const closeDrop = useCallback(() => setDropTarget(null), [])
  const confirmDrop = useCallback(
    (permanent: boolean) => {
      if (dropTarget) dropMutation.mutate({ name: dropTarget.name, permanent })
    },
    [dropMutation, dropTarget],
  )
  const submitCreate = useCallback(
    (payload: DatabaseCreatePayload) => createMutation.mutate(payload),
    [createMutation],
  )

  const rows = listQuery.data ?? []
  const isMysql = engine === 'mysql'

  return (
    <Card className="flex flex-col overflow-hidden">
      <CardHeader
        title="数据库"
        description={
          isMysql
            ? '列表来自 information_schema,系统库已隐藏;每库配套专属账号'
            : isAdmin
              ? '管理员可见全部库;普通用户仅见自己名下的库;每库配套专属账号'
              : '仅显示你名下的库(带用户名前缀);每库配套专属账号'
        }
      />
      {listQuery.isPending ? (
        <SkeletonRows rows={4} />
      ) : listQuery.isError ? (
        <ErrorState
          message={`数据库列表加载失败:${listQuery.error instanceof Error ? listQuery.error.message : '未知错误'}`}
          onRetry={() => void listQuery.refetch()}
        />
      ) : rows.length === 0 ? (
        <EmptyState
          icon={Database}
          title="暂无数据库"
          description="点击「添加数据库」创建"
        />
      ) : (
        <div className="lp-scroll overflow-x-auto">
          <DataTable
              mobileCards
            data={rows}
            rowKey={(row) => row.name}
            columns={[
              {
                id: 'name',
                header: '数据库名',
                accessor: (row) => row.name,
                cellClassName: 'max-w-44 truncate font-mono text-xs font-medium text-slate-900',
                cell: (row) => <span title={row.name}>{row.name}</span>,
              },
              {
                id: 'username',
                header: '专属账号',
                accessor: (row) => row.username,
                cellClassName: 'max-w-40 truncate font-mono text-xs text-slate-700',
                cell: (row) => (
                  <span title={row.username !== '' ? row.username : undefined}>
                    {row.username !== '' ? row.username : <span className="font-sans text-slate-400">—</span>}
                  </span>
                ),
              },
              {
                id: 'password',
                header: '密码',
                cell: (row) => <PasswordCell password={row.password} />,
              },
              {
                id: 'size',
                header: '大小',
                accessor: (row) => row.sizeMB,
                headerClassName: 'text-right',
                cellClassName: 'whitespace-nowrap text-right text-xs tabular-nums text-slate-600',
                cell: (row) => formatSizeMB(row.sizeMB),
              },
              {
                id: 'charset',
                header: isMysql ? '字符集' : '编码',
                accessor: (row) => (engine === 'mysql' ? row.charset : row.encoding) || '',
                cell: (row) => (
                  <Badge tone="slate">{(engine === 'mysql' ? row.charset : row.encoding) || '—'}</Badge>
                ),
              },
              {
                id: 'actions',
                header: '操作',
                headerClassName: 'text-right',
                cell: (row) => {
                  const hasAccount = row.username !== ''
                  return (
                    <div className="flex justify-end gap-1">
                      {onManage ? (
                        <Button size="sm" variant="secondary" onClick={() => onManage(row)}>
                          <Table2 className="size-3.5" />
                          管理
                        </Button>
                      ) : null}
                      <Button
                        size="sm"
                        variant="secondary"
                        disabled={!hasAccount}
                        title={hasAccount ? undefined : '历史库无专属账号'}
                        onClick={() => handleChangePassword(row)}
                      >
                        <KeyRound className="size-3.5" />
                        改密
                      </Button>
                      <Button size="sm" variant="danger" onClick={() => setDropTarget(row)}>
                        <Trash2 className="size-3.5" />
                        删除
                      </Button>
                    </div>
                  )
                },
              },
            ]}
          />
        </div>
      )}

      <CreateDatabaseDialog
        open={createOpen}
        engine={engine}
        isAdmin={isAdmin}
        loading={createMutation.isPending}
        onSubmit={submitCreate}
        onClose={onCreateClose}
      />

      <DatabasePasswordDialog
        open={passwordTarget !== null}
        databaseName={passwordTarget?.name ?? ''}
        loading={changePasswordMutation.isPending}
        onSubmit={submitPassword}
        onClose={closePassword}
      />

      <DeleteToTrashDialog
        open={dropTarget !== null}
        title={`删除数据库「${dropTarget?.name ?? ''}」`}
        description="数据库将移入回收站,删除后可在回收站恢复。"
        permanentWarning="将立即执行 DROP DATABASE 并连带删除该库的专属账号:库内全部表与数据立即销毁,不可恢复。"
        confirmText="移入回收站"
        loading={dropMutation.isPending}
        onConfirm={confirmDrop}
        onClose={closeDrop}
      />
    </Card>
  )
}
