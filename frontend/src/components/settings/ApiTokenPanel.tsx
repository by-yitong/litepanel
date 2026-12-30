import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, KeyRound, Plus, ShieldCheck, Trash2, TriangleAlert } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { api, qk } from '../../api/client'
import type {
  ApiTokenInfo,
  ApiTokenScope,
  CreatedApiToken,
  PendingApprovalInfo,
} from '../../api/types'
import { copyText } from '../../lib/clipboard'
import { cn, formatDateTime, formatRelativeTime } from '../../lib/format'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Button, IconButton } from '../ui/Button'
import { Card, CardBody, CardHeader } from '../ui/Card'
import { CodeView } from '../ui/CodeView'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { FormError, SelectField, TextField } from '../ui/Field'
import { SkeletonRows } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/Toast'

/** 复制按钮:点击复制,成功后短暂变「已复制」;失败 toast 提示手动复制 */
function CopyButton({ text, label = '复制' }: { text: string; label?: string }) {
  const { toast } = useToast()
  const [copied, setCopied] = useState(false)

  const onCopy = async () => {
    try {
      await copyText(text)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('复制失败,请手动选择复制', 'error')
    }
  }

  return (
    <Button
      type="button"
      variant="secondary"
      size="sm"
      onClick={() => void onCopy()}
      className="transition-[color,background-color,transform] duration-150 ease-out motion-safe:active:scale-[0.98]"
    >
      {copied ? <Check className="size-3.5" aria-hidden /> : <Copy className="size-3.5" aria-hidden />}
      {copied ? '已复制' : label}
    </Button>
  )
}

/** 新建 Token 弹窗表单 */
function CreateTokenDialog({
  open,
  onClose,
  onCreated,
}: {
  open: boolean
  onClose: () => void
  onCreated: (created: CreatedApiToken) => void
}) {
  const queryClient = useQueryClient()
  const [name, setName] = useState('')
  const [scope, setScope] = useState<ApiTokenScope>('read')
  const [requireApproval, setRequireApproval] = useState(false)
  /** 过期预设:''=永不过期,数字字符串=天数,'custom'=自定义 */
  const [expiry, setExpiry] = useState('')
  const [customDays, setCustomDays] = useState('')
  const [errors, setErrors] = useState<{ name?: string; customDays?: string }>({})
  const [formError, setFormError] = useState<string | null>(null)

  // 每次打开重置表单(上次输入不残留)
  useEffect(() => {
    if (!open) return
    setName('')
    setScope('read')
    setRequireApproval(false)
    setExpiry('')
    setCustomDays('')
    setErrors({})
    setFormError(null)
  }, [open])

  const createMutation = useMutation({
    mutationFn: (expiresInDays: number | undefined) =>
      api.createApiToken({
        name: name.trim(),
        scope,
        // 只读 token 不执行写操作,审批开关不生效
        requireApproval: scope === 'write' && requireApproval,
        ...(expiresInDays != null ? { expiresInDays } : {}),
      }),
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: qk.apiTokens })
      onCreated(created)
    },
    onError: (err) => setFormError(err instanceof Error ? err.message : '创建失败,请重试'),
  })

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    setFormError(null)
    const next: typeof errors = {}
    if (!name.trim()) next.name = '请输入名称'
    else if ([...name.trim()].length > 64) next.name = '名称不超过 64 个字符'
    let expiresInDays: number | undefined
    if (expiry === 'custom') {
      const days = Number(customDays)
      if (!Number.isInteger(days) || days < 1 || days > 3650) {
        next.customDays = '请输入 1~3650 的整数天数'
      } else {
        expiresInDays = days
      }
    } else if (expiry !== '') {
      expiresInDays = Number(expiry)
    }
    setErrors(next)
    if (Object.keys(next).length > 0) return
    createMutation.mutate(expiresInDays)
  }

  return (
    <Dialog open={open} title="新建 API Token" onClose={onClose}>
      <form onSubmit={onSubmit} noValidate className="space-y-4">
        <TextField
          label="名称"
          name="api-token-name"
          placeholder="如:claude-code、ci-deploy"
          value={name}
          error={errors.name}
          onChange={(e) => setName(e.target.value)}
          autoFocus
        />
        <SelectField
          label="权限"
          name="api-token-scope"
          value={scope}
          onChange={(e) => setScope(e.target.value as ApiTokenScope)}
        >
          <option value="read">只读</option>
          <option value="write">读写</option>
        </SelectField>
        <div
          className={cn(
            'flex items-center justify-between gap-4 rounded-xl bg-slate-50 px-4 py-3',
            'transition-opacity duration-150 ease-out',
            scope === 'read' && 'opacity-50',
          )}
        >
          <span className="text-sm text-slate-700" id="api-token-approval-label">
            写操作需审批
          </span>
          <Switch
            checked={scope === 'write' && requireApproval}
            onChange={setRequireApproval}
            label="写操作需审批"
            disabled={scope === 'read'}
          />
        </div>
        <SelectField
          label="过期时间"
          name="api-token-expiry"
          value={expiry}
          onChange={(e) => setExpiry(e.target.value)}
        >
          <option value="">永不过期</option>
          <option value="7">7 天</option>
          <option value="30">30 天</option>
          <option value="90">90 天</option>
          <option value="365">365 天</option>
          <option value="custom">自定义天数</option>
        </SelectField>
        {expiry === 'custom' ? (
          <TextField
            label="天数"
            name="api-token-custom-days"
            type="number"
            inputMode="numeric"
            min={1}
            max={3650}
            placeholder="1~3650"
            value={customDays}
            error={errors.customDays}
            onChange={(e) => setCustomDays(e.target.value)}
            className="motion-safe:animate-[lp-fade-in_180ms_ease-out]"
          />
        ) : null}
        <FormError message={formError} />
        <div className="flex justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            取消
          </Button>
          <Button type="submit" variant="primary" loading={createMutation.isPending}>
            创建
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

/** 创建成功弹窗:明文只显示一次,关窗即丢弃 */
function CreatedTokenDialog({
  created,
  onClose,
}: {
  created: CreatedApiToken | null
  onClose: () => void
}) {
  return (
    <Dialog open={created !== null} title="API Token 已创建" onClose={onClose}>
      {created ? (
        <div className="space-y-4">
          <p className="flex items-center gap-1.5 text-sm text-danger-ink" role="alert">
            <TriangleAlert className="size-4 shrink-0" aria-hidden />
            明文只显示这一次,关闭后无法再查看,请立即复制保存。
          </p>
          <div className="flex items-center gap-2 rounded-xl bg-slate-50 px-4 py-3">
            <code className="min-w-0 flex-1 break-all font-mono text-sm text-slate-900">
              {created.token}
            </code>
            <CopyButton text={created.token} />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm font-medium text-slate-900">{created.name}</span>
            <Badge tone={created.scope === 'write' ? 'blue' : 'slate'}>
              {created.scope === 'write' ? '读写' : '只读'}
            </Badge>
            {created.requireApproval ? <Badge tone="cyan">需审批</Badge> : null}
            <span className="text-xs text-slate-400">
              {created.expiresAt ? `${formatDateTime(created.expiresAt)} 过期` : '永不过期'}
            </span>
          </div>
          <div className="flex justify-end pt-1">
            <Button type="button" variant="primary" onClick={onClose}>
              我已保存
            </Button>
          </div>
        </div>
      ) : null}
    </Dialog>
  )
}

/** Token 列表卡:新建/吊销,明文不在列表出现 */
function TokensCard() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const tokensQuery = useQuery({ queryKey: qk.apiTokens, queryFn: api.listApiTokens })
  const [createOpen, setCreateOpen] = useState(false)
  const [created, setCreated] = useState<CreatedApiToken | null>(null)
  const [revokeTarget, setRevokeTarget] = useState<ApiTokenInfo | null>(null)

  const revokeMutation = useMutation({
    mutationFn: (token: ApiTokenInfo) => api.deleteApiToken(token.id),
    onSuccess: () => {
      toast('已吊销该 Token', 'success')
      setRevokeTarget(null)
      void queryClient.invalidateQueries({ queryKey: qk.apiTokens })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '吊销失败,请重试', 'error'),
  })

  const tokens = tokensQuery.data ?? []

  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="API Token"
        actions={
          <Button
            type="button"
            variant="primary"
            size="sm"
            onClick={() => setCreateOpen(true)}
            className="transition-[color,background-color,transform] duration-150 ease-out motion-safe:active:scale-[0.98]"
          >
            <Plus className="size-3.5" aria-hidden />
            新建 Token
          </Button>
        }
      />
      {tokensQuery.isPending ? (
        <SkeletonRows rows={3} />
      ) : tokensQuery.isError ? (
        <ErrorState
          message={`Token 列表加载失败:${tokensQuery.error instanceof Error ? tokensQuery.error.message : '未知错误'}`}
          onRetry={() => void tokensQuery.refetch()}
        />
      ) : tokens.length === 0 ? (
        <EmptyState icon={KeyRound} title="暂无 API Token" />
      ) : (
        <div className="overflow-x-auto">
          <DataTable
            data={tokens}
            rowKey={(token) => token.id}
            columns={[
              {
                id: 'name',
                header: '名称',
                accessor: (token) => token.name,
                cell: (token) => (
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium text-slate-900">{token.name}</p>
                    <p className="font-mono text-xs text-slate-400">{token.prefix}…</p>
                  </div>
                ),
              },
              {
                id: 'scope',
                header: '权限',
                accessor: (token) => token.scope,
                cell: (token) => (
                  <Badge tone={token.scope === 'write' ? 'blue' : 'slate'}>
                    {token.scope === 'write' ? '读写' : '只读'}
                  </Badge>
                ),
              },
              {
                id: 'requireApproval',
                header: '审批',
                accessor: (token) => (token.requireApproval ? 1 : 0),
                cell: (token) =>
                  token.requireApproval ? (
                    <Badge tone="cyan">
                      <ShieldCheck className="size-3" aria-hidden />
                      需审批
                    </Badge>
                  ) : (
                    <span className="text-xs text-slate-400">—</span>
                  ),
              },
              {
                id: 'lastUsedAt',
                header: '最后使用',
                accessor: (token) => token.lastUsedAt ?? '',
                cellClassName: 'whitespace-nowrap text-xs',
                cell: (token) =>
                  token.lastUsedAt ? (
                    <span title={formatDateTime(token.lastUsedAt)}>
                      {formatRelativeTime(token.lastUsedAt)}
                    </span>
                  ) : (
                    <span className="text-slate-400">从未使用</span>
                  ),
              },
              {
                id: 'expiresAt',
                header: '过期',
                accessor: (token) => token.expiresAt ?? '',
                cellClassName: 'whitespace-nowrap text-xs',
                cell: (token) => {
                  if (!token.expiresAt) return <span className="text-slate-400">永不</span>
                  if (new Date(token.expiresAt).getTime() <= Date.now()) {
                    return (
                      <span title={formatDateTime(token.expiresAt)}>
                        <Badge tone="red">已过期</Badge>
                      </span>
                    )
                  }
                  return formatDateTime(token.expiresAt)
                },
              },
              {
                id: 'actions',
                header: '操作',
                headerClassName: 'text-right',
                cell: (token) => (
                  <div className="flex items-center justify-end">
                    <IconButton
                      label={`吊销 ${token.name}`}
                      tone="danger"
                      loading={revokeMutation.isPending && revokeTarget?.id === token.id}
                      onClick={() => setRevokeTarget(token)}
                    >
                      <Trash2 className="size-4" />
                    </IconButton>
                  </div>
                ),
              },
            ]}
          />
        </div>
      )}

      <CreateTokenDialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        onCreated={(token) => {
          setCreateOpen(false)
          setCreated(token)
        }}
      />
      <CreatedTokenDialog created={created} onClose={() => setCreated(null)} />
      <ConfirmDialog
        open={revokeTarget !== null}
        title={`吊销「${revokeTarget?.name ?? ''}」`}
        description="吊销后该 Token 立即失效,使用它的 CLI / MCP / API 调用将全部被拒。"
        confirmText="确认吊销"
        danger
        loading={revokeMutation.isPending}
        onConfirm={() => revokeTarget && revokeMutation.mutate(revokeTarget)}
        onClose={() => setRevokeTarget(null)}
      />
    </Card>
  )
}

const SOURCE_LABEL: Record<PendingApprovalInfo['source'], string> = {
  api: 'API',
  cli: 'CLI',
  mcp: 'MCP',
}

const METHOD_TONE: Record<string, BadgeTone> = {
  POST: 'blue',
  PUT: 'cyan',
  PATCH: 'cyan',
  DELETE: 'red',
}

/** 待审批卡:仅有 pending(或加载/出错)时出现,无待批不占版面;15 秒轮询新请求 */
function ApprovalsCard() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const approvalsQuery = useQuery({
    queryKey: qk.approvals,
    queryFn: api.listApprovals,
    staleTime: 0,
    refetchInterval: 15_000,
  })

  const decideMutation = useMutation({
    mutationFn: ({ id, approve }: { id: number; approve: boolean }) =>
      approve ? api.approveApproval(id) : api.rejectApproval(id),
    onSuccess: (approval, { approve }) => {
      void queryClient.invalidateQueries({ queryKey: qk.approvals })
      if (!approve) {
        toast('已拒绝该请求', 'success')
      } else if (approval.resultStatus >= 200 && approval.resultStatus < 300) {
        toast('已批准并执行', 'success')
      } else {
        toast(`已批准,执行返回 HTTP ${approval.resultStatus}`, 'error')
      }
    },
    onError: (err) => {
      void queryClient.invalidateQueries({ queryKey: qk.approvals })
      toast(err instanceof Error ? err.message : '处理失败,请重试', 'error')
    },
  })

  const pending = (approvalsQuery.data ?? []).filter((a) => a.status === 'pending')

  if (approvalsQuery.isSuccess && pending.length === 0) return null

  return (
    <Card className="overflow-hidden motion-safe:animate-[lp-fade-in_180ms_ease-out]">
      <CardHeader
        title={
          <span className="flex items-center gap-2">
            待审批
            {pending.length > 0 ? <Badge tone="cyan">{pending.length}</Badge> : null}
          </span>
        }
      />
      {approvalsQuery.isPending ? (
        <SkeletonRows rows={2} />
      ) : approvalsQuery.isError ? (
        <ErrorState
          message={`审批列表加载失败:${approvalsQuery.error instanceof Error ? approvalsQuery.error.message : '未知错误'}`}
          onRetry={() => void approvalsQuery.refetch()}
        />
      ) : (
        <CardBody className="space-y-2 pt-0">
          {pending.map((approval) => {
            const deciding =
              decideMutation.isPending && decideMutation.variables?.id === approval.id
            return (
              <div
                key={approval.id}
                className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl bg-slate-50 px-4 py-3 transition-colors duration-150 ease-out hover:bg-raised"
              >
                <Badge tone="slate">{SOURCE_LABEL[approval.source] ?? approval.source}</Badge>
                <span className="text-sm font-medium text-slate-900">{approval.tokenName}</span>
                <Badge tone={METHOD_TONE[approval.method] ?? 'slate'}>{approval.method}</Badge>
                <code
                  className="min-w-0 flex-1 truncate font-mono text-xs text-slate-500"
                  title={approval.path}
                >
                  {approval.path}
                </code>
                <span
                  className="whitespace-nowrap text-xs text-slate-400"
                  title={formatDateTime(approval.createdAt)}
                >
                  {formatRelativeTime(approval.createdAt)}
                </span>
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="danger"
                    size="sm"
                    disabled={deciding}
                    onClick={() => decideMutation.mutate({ id: approval.id, approve: false })}
                    className="transition-[color,background-color,transform] duration-150 ease-out motion-safe:active:scale-[0.98]"
                  >
                    拒绝
                  </Button>
                  <Button
                    type="button"
                    variant="primary"
                    size="sm"
                    loading={deciding && decideMutation.variables?.approve}
                    disabled={deciding}
                    onClick={() => decideMutation.mutate({ id: approval.id, approve: true })}
                    className="transition-[color,background-color,transform] duration-150 ease-out motion-safe:active:scale-[0.98]"
                  >
                    批准
                  </Button>
                </div>
              </div>
            )
          })}
        </CardBody>
      )}
    </Card>
  )
}

/** 可复制代码块:标题行 + 复制按钮 + mono 代码 */
function CodeBlock({ title, code }: { title: string; code: string }) {
  return (
    <div>
      <div className="mb-2 flex items-center justify-between gap-3">
        <p className="text-sm font-medium text-slate-700">{title}</p>
        <CopyButton text={code} />
      </div>
      <CodeView
        code={code}
        language={code.trimStart().startsWith('{') ? 'json' : 'shell'}
        wrap={false}
      />
    </div>
  )
}

/** 接入示例卡:CLI 环境变量 + MCP 配置,面板地址取当前 origin */
function IntegrationCard() {
  const origin = window.location.origin
  const cliExample = [
    `export LITEPANEL_URL="${origin}"`,
    'export LITEPANEL_TOKEN="lp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"',
    'litepanel site list',
    'litepanel apply -f manifest.yaml --dry-run',
  ].join('\n')
  const mcpExample = JSON.stringify(
    {
      mcpServers: {
        litepanel: {
          command: 'litepanel',
          args: ['mcp'],
          env: {
            LITEPANEL_URL: origin,
            LITEPANEL_TOKEN: 'lp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx',
          },
        },
      },
    },
    null,
    2,
  )

  return (
    <Card>
      <CardHeader title="接入示例" />
      <CardBody className="space-y-5 pt-0">
        <CodeBlock title="CLI" code={cliExample} />
        <CodeBlock title="MCP" code={mcpExample} />
      </CardBody>
    </Card>
  )
}

/** 设置页「API Token」分区:Token 管理 + 待审批 + 接入示例,所有用户可见 */
export function ApiTokenSection() {
  return (
    <>
      <TokensCard />
      <ApprovalsCard />
      <IntegrationCard />
    </>
  )
}
