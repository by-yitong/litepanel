import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, RefreshCw, Shield, TriangleAlert, Trash2 } from 'lucide-react'
import { useCallback, useState } from 'react'
import { firewallApi, firewallQk, type FirewallMode, type FirewallRule } from '../api/firewall'
import { AddFirewallRuleDialog } from '../components/firewall/AddFirewallRuleDialog'
import { Badge, type BadgeTone } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { Card, CardBody, CardHeader } from '../components/ui/Card'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { DataTable } from '../components/ui/DataTable'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { Skeleton, SkeletonRows } from '../components/ui/Skeleton'
import { Switch } from '../components/ui/Switch'
import { useToast } from '../components/ui/Toast'
import { cn } from '../lib/format'
import { useMe } from '../hooks/useMe'

const modeMeta: Record<FirewallMode, { label: string; tone: BadgeTone; description: string }> = {
  ufw: {
    label: 'ufw',
    tone: 'blue',
    description: '通过 ufw 管理端口放行与拒绝,规则自动持久化,支持启停',
  },
  iptables: {
    label: 'iptables',
    tone: 'slate',
    description: '未检测到 ufw,直接管理 iptables INPUT 链;规则不持久化,重启后失效',
  },
  none: {
    label: '未安装',
    tone: 'slate',
    description: '未检测到 ufw 或 iptables,无法管理防火墙',
  },
}

const actionMeta: Record<FirewallRule['action'], { label: string; tone: BadgeTone }> = {
  allow: { label: '允许', tone: 'blue' },
  deny: { label: '拒绝', tone: 'red' },
  other: { label: '其他', tone: 'slate' },
}

/** 浅色警示条(蓝底提示色;主题禁 amber/橙黄) */
function NoticeStrip({ text }: { text: string }) {
  return (
    <div
      role="status"
      className="flex items-start gap-2 rounded-lg bg-blue-500/10 px-3 py-2.5 text-xs leading-relaxed text-accent-ink-hi"
    >
      <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-accent-ink" aria-hidden />
      <p className="min-w-0 flex-1">{text}</p>
    </div>
  )
}

/** 可删除的规则:action 可归一且端口/协议合法(action 为 other 的 iptables 行不可删) */
type DeletableRule = FirewallRule & { action: 'allow' | 'deny'; proto: 'tcp' | 'udp' }

function isDeletable(rule: FirewallRule): rule is DeletableRule {
  return (
    (rule.action === 'allow' || rule.action === 'deny') &&
    rule.port >= 1 &&
    rule.port <= 65535 &&
    (rule.proto === 'tcp' || rule.proto === 'udp')
  )
}

/** 删除确认文案;22 端口附加 SSH 风险提示 */
function deleteDescription(rule: FirewallRule): string {
  const verb = rule.action === 'deny' ? '拒绝' : '放行'
  const base = `将删除规则:${verb} ${rule.port}/${rule.proto}(来源 ${rule.from})。`
  if (rule.port !== 22) return base
  return (
    base +
    (rule.action === 'allow'
      ? '该端口为 SSH 常用端口,删除放行规则可能导致 SSH 连接断开,请确保保留其他管理途径。'
      : '该端口为 SSH 常用端口,删除拒绝规则将恢复其访问。')
  )
}

export default function FirewallPage() {
  const { isAdmin } = useMe()
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const statusQuery = useQuery({
    queryKey: firewallQk.status,
    queryFn: firewallApi.status,
    refetchInterval: 10_000,
  })

  const [addOpen, setAddOpen] = useState(false)
  const [confirmDisable, setConfirmDisable] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<FirewallRule | null>(null)

  const enableMutation = useMutation({
    mutationFn: firewallApi.setEnabled,
    onSuccess: () => {
      // 静默成功:开关与规则列表随状态刷新呈现
      void queryClient.invalidateQueries({ queryKey: firewallQk.status })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
  })

  const deleteMutation = useMutation({
    mutationFn: firewallApi.deleteRule,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: firewallQk.status })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const handleToggle = useCallback(
    (next: boolean) => {
      const mode = statusQuery.data?.mode
      if (mode !== 'ufw') return // iptables 恒启用 / none 未安装,开关已禁用
      if (!next) {
        setConfirmDisable(true) // 关闭属危险动作,先确认
        return
      }
      enableMutation.mutate(true)
    },
    [statusQuery.data?.mode, enableMutation.mutate],
  )

  const handleConfirmDelete = useCallback(() => {
    if (deleteTarget && isDeletable(deleteTarget)) {
      deleteMutation.mutate({
        action: deleteTarget.action,
        port: deleteTarget.port,
        proto: deleteTarget.proto,
      })
    }
    setDeleteTarget(null)
  }, [deleteTarget, deleteMutation.mutate])

  if (statusQuery.isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-40" />
        <Card>
          <SkeletonRows rows={2} />
        </Card>
        <Card>
          <SkeletonRows rows={4} />
        </Card>
      </div>
    )
  }

  if (statusQuery.isError) {
    return (
      <div className="space-y-4">
        <header>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">防火墙</h1>
        </header>
        <Card>
          <ErrorState
            message={`防火墙状态加载失败:${statusQuery.error instanceof Error ? statusQuery.error.message : '未知错误'}`}
            onRetry={() => void statusQuery.refetch()}
          />
        </Card>
      </div>
    )
  }

  const status = statusQuery.data
  const mode = status.mode
  const rules = status.rules ?? []
  const switchDisabled = mode !== 'ufw' || enableMutation.isPending
  const switchHint = enableMutation.isPending
    ? '正在执行…'
    : mode === 'ufw'
      ? status.enabled
        ? '关闭防火墙需要二次确认'
        : '开启后将按规则过滤入站流量'
      : mode === 'iptables'
        ? 'iptables 模式无需启停'
        : '安装 ufw 或 iptables 后可管理'

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">防火墙</h1>
          <p className="mt-1 text-sm text-slate-500">
            {mode === 'none' ? '服务器端口访问控制' : `共 ${rules.length} 条规则 · 每 10 秒自动刷新`}
          </p>
        </div>
      </header>

      {/* 状态卡:模式 + 启用开关 + 警示条 */}
      <Card>
        <CardHeader title="防火墙状态" description="后端按 ufw → iptables 优先级探测,每次查询时重新检测" />
        <CardBody className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <Badge tone={modeMeta[mode].tone}>{modeMeta[mode].label}</Badge>
                <Badge tone={status.enabled ? 'blue' : 'slate'}>
                  {status.enabled ? '已启用' : '已停用'}
                </Badge>
              </div>
              <p className="mt-2 text-sm text-slate-500">{modeMeta[mode].description}</p>
            </div>
            {isAdmin ? (
              <div className="flex flex-col items-start gap-1.5 sm:items-end">
                <div className="flex items-center gap-2.5">
                  <Switch
                    checked={status.enabled}
                    onChange={handleToggle}
                    disabled={switchDisabled}
                    label="启用防火墙"
                  />
                  <span className="text-sm font-medium text-slate-700">启用防火墙</span>
                </div>
                <p className="text-xs text-slate-400">{switchHint}</p>
              </div>
            ) : null}
          </div>

          {mode === 'none' ? (
            <NoticeStrip text="未检测到 ufw 或 iptables。建议在服务器上安装 ufw(如 apt install ufw 或 dnf install ufw)后,由面板统一管理端口规则。" />
          ) : status.warning ? (
            <NoticeStrip text={status.warning} />
          ) : mode === 'ufw' && !status.enabled ? (
            <NoticeStrip text="防火墙未启用,所有端口均对外开放,建议尽快开启。" />
          ) : null}
        </CardBody>
      </Card>

      {/* 规则卡:表格 + 行删除 + 顶部添加/刷新 */}
      <Card className="overflow-hidden">
        <CardHeader
          title="端口规则"
          description={mode === 'none' ? '安装防火墙后此处展示规则' : `共 ${rules.length} 条`}
          actions={
            <>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => void statusQuery.refetch()}
                disabled={statusQuery.isFetching}
              >
                <RefreshCw
                  className={cn('size-3.5', statusQuery.isFetching && 'motion-safe:animate-spin')}
                  aria-hidden
                />
                刷新
              </Button>
              {isAdmin ? (
                <Button
                  variant="primary"
                  size="sm"
                  onClick={() => setAddOpen(true)}
                  disabled={mode === 'none'}
                >
                  <Plus className="size-3.5" aria-hidden />
                  添加规则
                </Button>
              ) : null}
            </>
          }
        />
        {rules.length === 0 ? (
          <EmptyState
            icon={Shield}
            title="暂无规则"
            description={
              mode === 'none'
                ? '未检测到防火墙软件,安装后即可在此管理端口'
                : '点击右上角「添加规则」,放行或拒绝指定端口'
            }
          />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              data={rules}
              rowKey={(rule) => `${rule.index}:${rule.spec}`}
              columns={[
                {
                  id: 'index',
                  header: '序号',
                  accessor: (rule) => rule.index,
                  cellClassName: 'font-mono text-xs text-slate-500 tabular-nums',
                  // 原 tr title=原始规则行,DataTable 无行 title,落到序号内层
                  cell: (rule) => <span title={rule.spec}>{rule.index}</span>,
                },
                {
                  id: 'port',
                  header: '端口',
                  accessor: (rule) => rule.port,
                  cellClassName: 'font-mono text-sm tabular-nums',
                  cell: (rule) => (rule.port > 0 ? rule.port : <span className="text-slate-400">—</span>),
                },
                {
                  id: 'proto',
                  header: '协议',
                  accessor: (rule) => rule.proto,
                  cell: (rule) =>
                    rule.proto ? (
                      <Badge tone="slate" className="font-mono uppercase">
                        {rule.proto}
                      </Badge>
                    ) : (
                      <span className="text-slate-400">—</span>
                    ),
                },
                {
                  id: 'action',
                  header: '动作',
                  accessor: (rule) => rule.action,
                  cell: (rule) => {
                    const action = actionMeta[rule.action]
                    return <Badge tone={action.tone}>{action.label}</Badge>
                  },
                },
                {
                  id: 'from',
                  header: '来源',
                  accessor: (rule) => rule.from,
                  cellClassName: 'max-w-40 truncate font-mono text-xs',
                  cell: (rule) => <span title={rule.from}>{rule.from || '—'}</span>,
                },
                {
                  id: 'comment',
                  header: '备注',
                  accessor: (rule) => rule.comment,
                  cellClassName: 'max-w-40 truncate',
                  cell: (rule) => (
                    <span title={rule.comment}>{rule.comment || <span className="text-slate-400">—</span>}</span>
                  ),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (rule) => {
                    const deletable = isDeletable(rule)
                    return isAdmin ? (
                      <div className="flex justify-end">
                        <Button
                          variant="danger"
                          size="sm"
                          disabled={!deletable || deleteMutation.isPending}
                          title={deletable ? undefined : '该规则无法按端口规格删除,请在服务器上手动调整'}
                          onClick={() => setDeleteTarget(rule)}
                        >
                          <Trash2 className="size-3.5" aria-hidden />
                          删除
                        </Button>
                      </div>
                    ) : null
                  },
                },
              ]}
            />
          </div>
        )}
      </Card>

      {/* 添加规则 */}
      <AddFirewallRuleDialog open={addOpen} mode={mode} onClose={() => setAddOpen(false)} />

      {/* 关闭防火墙二次确认(危险) */}
      <ConfirmDialog
        open={confirmDisable}
        title="关闭防火墙"
        description="关闭防火墙将暴露所有端口,可能失去 SSH 连接。确定继续?"
        confirmText="确认关闭"
        danger
        loading={enableMutation.isPending}
        onConfirm={() => {
          enableMutation.mutate(false)
          setConfirmDisable(false)
        }}
        onClose={() => setConfirmDisable(false)}
      />

      {/* 删除规则二次确认(危险,22 端口提示 SSH 风险) */}
      <ConfirmDialog
        open={deleteTarget !== null}
        title="删除防火墙规则"
        description={deleteTarget ? deleteDescription(deleteTarget) : undefined}
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={handleConfirmDelete}
        onClose={() => setDeleteTarget(null)}
      />
    </div>
  )
}
