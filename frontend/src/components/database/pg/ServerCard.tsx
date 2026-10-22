import { useMutation } from '@tanstack/react-query'
import { Cable, CheckCircle2, Container, Database, Monitor, Pencil, Server, Trash2, XCircle } from 'lucide-react'
import { memo, useCallback, useState } from 'react'
import { pgApi, type PgServer } from '../../../api/database-pg'
import { Badge } from '../../ui/Badge'
import { Button, IconButton } from '../../ui/Button'
import { Card } from '../../ui/Card'
import { useToast } from '../../ui/Toast'
import { serverKindMeta } from '../meta'

/** 测试连接的内联结果(契约返回可读 message) */
interface TestState {
  ok: boolean
  message?: string
  error?: string
}

/** 连接目标展示:docker → 容器名;remote → host:port(缺省 5432) */
export function pgServerTarget(server: PgServer): string {
  if (server.kind === 'docker') return server.containerName
  return `${server.host}:${server.port > 0 ? server.port : 5432}`
}

export interface PgServerCardProps {
  server: PgServer
  onOpen: (server: PgServer) => void
  onEdit: (server: PgServer) => void
  onDelete: (server: PgServer) => void
  /** kind=local 时打开连接信息抽屉(admin) */
  onConnInfo?: (server: PgServer) => void
  isAdmin?: boolean
}

function PgServerCardInner({ server, onOpen, onEdit, onDelete, onConnInfo, isAdmin = true }: PgServerCardProps) {
  const { toast } = useToast()
  const [testResult, setTestResult] = useState<TestState | null>(null)

  const testMutation = useMutation({
    mutationFn: () => pgApi.testServer(server.id),
    onSuccess: (data) => setTestResult({ ok: true, message: data.message }),
    onError: (err) => {
      const message = err instanceof Error ? err.message : '连接失败'
      setTestResult({ ok: false, error: message })
      toast(message, 'error')
    },
  })

  const handleOpen = useCallback(() => onOpen(server), [onOpen, server])
  const handleEdit = useCallback(() => onEdit(server), [onEdit, server])
  const handleDelete = useCallback(() => onDelete(server), [onDelete, server])
  const handleConnInfo = useCallback(
    () => onConnInfo?.(server),
    [onConnInfo, server],
  )
  const handleTest = useCallback(() => {
    setTestResult(null)
    testMutation.mutate()
  }, [testMutation])

  const meta = serverKindMeta[server.kind] ?? serverKindMeta.remote
  const target = pgServerTarget(server)

  return (
    <Card className="flex flex-col p-5">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h3 className="truncate text-sm font-semibold text-slate-900" title={server.name}>
            {server.name}
          </h3>
          <p
            className="mt-1.5 flex items-center gap-1.5 truncate font-mono text-xs text-slate-600"
            title={`${server.username} @ ${target}`}
          >
            {server.kind === 'docker' ? (
              <Container className="size-3.5 shrink-0 text-slate-400" aria-hidden />
            ) : server.kind === 'local' ? (
              <Monitor className="size-3.5 shrink-0 text-slate-400" aria-hidden />
            ) : (
              <Server className="size-3.5 shrink-0 text-slate-400" aria-hidden />
            )}
            <span className="truncate">
              {server.username} @ {target}
            </span>
          </p>
        </div>
        <Badge tone={meta.tone}>{meta.label}</Badge>
      </div>

      {server.remark ? (
        <p className="mt-2 line-clamp-2 text-xs leading-relaxed text-slate-500">{server.remark}</p>
      ) : null}

      {testResult ? (
        testResult.ok ? (
          <p
            className="mt-3 flex items-center gap-1.5 text-xs font-medium text-ok-ink"
            title={testResult.message}
          >
            <CheckCircle2 className="size-3.5 shrink-0" aria-hidden />
            连接正常
            {testResult.message ? <span className="truncate">· {testResult.message}</span> : null}
          </p>
        ) : (
          <p className="mt-3 flex items-center gap-1.5 text-xs font-medium text-danger-ink" title={testResult.error}>
            <XCircle className="size-3.5 shrink-0" aria-hidden />
            连接失败(详情见提示)
          </p>
        )
      ) : null}

      <div className="mt-4 flex flex-wrap items-center gap-1.5 pt-4">
        {isAdmin ? (
          <Button size="sm" variant="secondary" loading={testMutation.isPending} onClick={handleTest}>
            测试连接
          </Button>
        ) : null}
        {isAdmin && server.kind === 'local' && onConnInfo ? (
          <Button size="sm" variant="secondary" onClick={handleConnInfo}>
            <Cable className="size-3.5" aria-hidden />
            连接信息
          </Button>
        ) : null}
        <Button size="sm" variant="primary" onClick={handleOpen}>
          <Database className="size-3.5" />
          进入详情
        </Button>
        {isAdmin ? (
          <div className="ml-auto flex items-center gap-0.5">
            <IconButton label={`编辑 ${server.name}`} onClick={handleEdit}>
              <Pencil className="size-4" />
            </IconButton>
            <IconButton label={`删除 ${server.name}`} tone="danger" onClick={handleDelete}>
              <Trash2 className="size-4" />
            </IconButton>
          </div>
        ) : null}
      </div>
    </Card>
  )
}

/** 服务器网格卡片(memo:网格内卡片只随自身 props 变化重渲染) */
export const PgServerCard = memo(PgServerCardInner)
