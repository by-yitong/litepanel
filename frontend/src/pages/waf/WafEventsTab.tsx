/**
 * WAF 防护事件 tab:筛选(站点/类别/动作/IP)+ 事件表格 + 行详情弹窗 + 分页;
 * admin 可清空全部事件(二次确认)。列表 15 秒轮询。
 * 站点筛选与 URL ?siteId= 同步:挂载时读入(「站点防护」拦截记录跳转预设),变化时写回/清理。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Search, ShieldAlert, Trash2 } from 'lucide-react'
import { memo, useCallback, useEffect, useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, qk } from '../../api/client'
import { wafApi, wafQk, type WafEvent } from '../../api/waf'
import { Badge } from '../../components/ui/Badge'
import { Button } from '../../components/ui/Button'
import { Card, CardHeader } from '../../components/ui/Card'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { DataTable } from '../../components/ui/DataTable'
import { Dialog } from '../../components/ui/Dialog'
import { EmptyState } from '../../components/ui/EmptyState'
import { ErrorState } from '../../components/ui/ErrorState'
import { Pagination } from '../../components/ui/Pagination'
import { Select } from '../../components/ui/Select'
import { SkeletonRows } from '../../components/ui/Skeleton'
import { useToast } from '../../components/ui/Toast'
import { useMe } from '../../hooks/useMe'
import { formatDateTime } from '../../lib/format'
import { wafActionMeta, wafCategoryLabel } from '../../lib/labels'

const PAGE_SIZE = 20

/** 类别筛选选项(冻结的 8 类) */
const CATEGORY_OPTIONS = [
  { value: 'sqli', label: 'SQL注入' },
  { value: 'xss', label: 'XSS攻击' },
  { value: 'rce', label: '远程代码执行' },
  { value: 'lfi', label: '本地文件包含' },
  { value: 'rfi', label: '远程文件包含' },
  { value: 'protocol', label: '协议异常' },
  { value: 'scanner', label: '恶意扫描' },
  { value: 'other', label: '其他' },
] as const

/** 规则 ID 徽章:≤3 个全展示,>3 个显示首个 + "+N" */
function RulesBadges({ ruleIds }: { ruleIds: number[] }) {
  if (ruleIds.length === 0) {
    return <span className="text-slate-400">—</span>
  }
  const title = ruleIds.join('、')
  if (ruleIds.length <= 3) {
    return (
      <span className="flex flex-wrap gap-1" title={title}>
        {ruleIds.map((id) => (
          <Badge key={id} tone="slate" className="font-mono">
            {id}
          </Badge>
        ))}
      </span>
    )
  }
  return (
    <span className="flex flex-wrap gap-1" title={title}>
      <Badge tone="slate" className="font-mono">
        {ruleIds[0]}
      </Badge>
      <Badge tone="slate" className="font-mono">
        +{ruleIds.length - 1}
      </Badge>
    </span>
  )
}

/** 详情行(弹窗内键值) */
function DetailRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4">
      <dt className="shrink-0 text-slate-500">{label}</dt>
      <dd className="min-w-0 flex-1 text-right text-slate-800">{children}</dd>
    </div>
  )
}

/** 事件详情弹窗:完整 detail / URI / 规则列表 */
const EventDetailDialog = memo(function EventDetailDialog({
  event,
  onClose,
}: {
  event: WafEvent | null
  onClose: () => void
}) {
  return (
    <Dialog
      open={event !== null}
      title="防护事件详情"
      description={event ? formatDateTime(event.createdAt) : undefined}
      onClose={onClose}
    >
      {event ? (
        <div className="space-y-4">
          <dl className="space-y-2.5 text-sm">
            <DetailRow label="站点">{event.siteName || `#${event.siteId}`}</DetailRow>
            <DetailRow label="来源 IP">
              <span className="font-mono text-xs">{event.clientIp}</span>
            </DetailRow>
            <DetailRow label="方法">
              <Badge tone="slate" className="font-mono uppercase">
                {event.method}
              </Badge>
            </DetailRow>
            <DetailRow label="类别">{wafCategoryLabel(event.category)}</DetailRow>
            <DetailRow label="动作">
              <Badge tone={wafActionMeta(event.action).tone}>{wafActionMeta(event.action).label}</Badge>
            </DetailRow>
          </dl>
          <div>
            <p className="lp-label">URI</p>
            <p className="mt-1 break-all rounded-lg bg-raised px-3 py-2 font-mono text-xs text-slate-700">
              {event.uri}
            </p>
          </div>
          <div>
            <p className="lp-label">命中规则</p>
            <div className="mt-1.5 flex flex-wrap gap-1">
              {event.ruleIds.length > 0 ? (
                event.ruleIds.map((id) => (
                  <Badge key={id} tone="blue" className="font-mono">
                    {id}
                  </Badge>
                ))
              ) : (
                <span className="text-xs text-slate-400">—</span>
              )}
            </div>
          </div>
          {event.detail ? (
            <div>
              <p className="lp-label">详情</p>
              <p className="mt-1 break-words rounded-lg bg-raised px-3 py-2 text-xs leading-relaxed text-slate-700">
                {event.detail}
              </p>
            </div>
          ) : null}
          <p className="text-right font-mono text-[11px] text-slate-400">txId: {event.txId}</p>
        </div>
      ) : null}
    </Dialog>
  )
})

export function WafEventsTab() {
  const { isAdmin } = useMe()
  const { toast } = useToast()
  const queryClient = useQueryClient()
  const [searchParams, setSearchParams] = useSearchParams()

  // 初始 siteId 从 URL 读入(?tab=events&siteId=N 预设站点筛选);非法值忽略
  const [siteId, setSiteId] = useState(() => {
    const raw = searchParams.get('siteId')
    return raw != null && /^\d+$/.test(raw) ? raw : ''
  })
  const [category, setCategory] = useState('')
  const [action, setAction] = useState('')
  const [ipDraft, setIpDraft] = useState('')
  const [ip, setIp] = useState('')
  const [page, setPage] = useState(1)
  const [detail, setDetail] = useState<WafEvent | null>(null)
  const [confirmClear, setConfirmClear] = useState(false)

  // siteId 变化写回 URL(tab=events 保持不变;清空筛选时移除参数),与页面 tab 同步同一手法
  useEffect(() => {
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (siteId) next.set('siteId', siteId)
        else next.delete('siteId')
        return next
      },
      { replace: true },
    )
  }, [siteId, setSearchParams])

  // 站点筛选下拉:复用站点列表接口(admin 全量/普通用户自己的)
  const sitesQuery = useQuery({ queryKey: qk.sites, queryFn: api.listSites })

  const eventsQuery = useQuery({
    queryKey: wafQk.events({ siteId, category, action, ip, page, pageSize: PAGE_SIZE }),
    queryFn: () => wafApi.events({ siteId, category, action, ip, page, pageSize: PAGE_SIZE }),
    // 筛选/翻页保留上一页不闪空;事件为实时数据,不吃全局 30 秒 staleTime
    placeholderData: (prev) => prev,
    staleTime: 0,
    refetchInterval: 15_000,
  })

  const clearMutation = useMutation({
    mutationFn: wafApi.clearEvents,
    onSuccess: () => {
      // 静默成功:清空后列表与统计随失效刷新呈现
      void queryClient.invalidateQueries({ queryKey: ['waf'] })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '清空失败,请重试', 'error'),
  })

  /** 任一筛选变化回到第 1 页 */
  const changeSite = useCallback((value: string) => {
    setSiteId(value)
    setPage(1)
  }, [])
  const changeCategory = useCallback((value: string) => {
    setCategory(value)
    setPage(1)
  }, [])
  const changeAction = useCallback((value: string) => {
    setAction(value)
    setPage(1)
  }, [])
  const submitIp = useCallback(() => {
    setIp(ipDraft.trim())
    setPage(1)
  }, [ipDraft])

  const events = eventsQuery.data
  const items = events?.items ?? []

  return (
    <div className="space-y-4">
      {/* 筛选行 */}
      <Card>
        <form
          className="flex flex-wrap items-end gap-2.5 px-5 py-4"
          onSubmit={(e) => {
            e.preventDefault()
            submitIp()
          }}
        >
          <div className="w-40">
            <label htmlFor="waf-filter-site" className="lp-label">
              站点
            </label>
            <Select
              id="waf-filter-site"
              ariaLabel="按站点筛选"
              className="mt-1.5"
              value={siteId}
              onChange={changeSite}
              disabled={sitesQuery.isPending}
            >
              <option value="">全部站点</option>
              {(sitesQuery.data ?? []).map((site) => (
                <option key={site.id} value={String(site.id)}>
                  {site.domains[0] ?? `#${site.id}`}
                </option>
              ))}
            </Select>
          </div>
          <div className="w-36">
            <label htmlFor="waf-filter-category" className="lp-label">
              类别
            </label>
            <Select
              id="waf-filter-category"
              ariaLabel="按攻击类别筛选"
              className="mt-1.5"
              value={category}
              onChange={changeCategory}
            >
              <option value="">全部类别</option>
              {CATEGORY_OPTIONS.map((option) => (
                <option key={option.value} value={option.value}>
                  {option.label}
                </option>
              ))}
            </Select>
          </div>
          <div className="w-32">
            <label htmlFor="waf-filter-action" className="lp-label">
              动作
            </label>
            <Select
              id="waf-filter-action"
              ariaLabel="按动作筛选"
              className="mt-1.5"
              value={action}
              onChange={changeAction}
            >
              <option value="">全部动作</option>
              <option value="blocked">已拦截</option>
              <option value="detected">仅检测</option>
            </Select>
          </div>
          <div className="min-w-44 flex-1 sm:max-w-60">
            <label htmlFor="waf-filter-ip" className="lp-label">
              来源 IP
            </label>
            <div className="mt-1.5 flex gap-2">
              <input
                id="waf-filter-ip"
                className="lp-input min-w-0 flex-1 font-mono text-xs"
                placeholder="如 203.0.113.7"
                spellCheck={false}
                value={ipDraft}
                onChange={(e) => setIpDraft(e.target.value)}
              />
              <Button type="submit" size="sm" variant="secondary">
                <Search className="size-3.5" aria-hidden />
                搜索
              </Button>
            </div>
          </div>
        </form>
      </Card>

      {/* 事件表 */}
      <Card className="overflow-hidden">
        <CardHeader
          title="防护事件"
          description={events ? `共 ${events.total} 条 · 每 15 秒自动刷新` : '加载中…'}
          actions={
            isAdmin ? (
              <Button variant="danger" size="sm" onClick={() => setConfirmClear(true)} disabled={clearMutation.isPending}>
                <Trash2 className="size-3.5" aria-hidden />
                清空事件
              </Button>
            ) : undefined
          }
        />
        {eventsQuery.isPending ? (
          <SkeletonRows rows={6} />
        ) : eventsQuery.isError ? (
          <ErrorState
            message={`防护事件加载失败:${eventsQuery.error instanceof Error ? eventsQuery.error.message : '未知错误'}`}
            onRetry={() => void eventsQuery.refetch()}
          />
        ) : items.length === 0 ? (
          <EmptyState
            icon={ShieldAlert}
            title="暂无防护事件"
            description={
              siteId || category || action || ip
                ? '当前筛选条件下没有事件,调整筛选后重试'
                : '开启站点 WAF 后,命中的攻击请求会记录在此'
            }
          />
        ) : (
          <>
            <div className="overflow-x-auto">
              <DataTable
            mobileCards
                data={items}
                rowKey={(event) => event.id}
                onRowClick={(event) => setDetail(event)}
                columns={[
                  {
                    id: 'createdAt',
                    header: '时间',
                    accessor: (event) => event.createdAt,
                    cellClassName: 'whitespace-nowrap font-mono text-xs text-slate-500 tabular-nums',
                    cell: (event) => (
                      <span title="点击查看详情">{formatDateTime(event.createdAt)}</span>
                    ),
                  },
                  {
                    id: 'siteName',
                    header: '站点',
                    accessor: (event) => event.siteName || `#${event.siteId}`,
                    cellClassName: 'max-w-40 truncate',
                    cell: (event) => (
                      <span title={event.siteName}>{event.siteName || `#${event.siteId}`}</span>
                    ),
                  },
                  {
                    id: 'clientIp',
                    header: '来源 IP',
                    accessor: (event) => event.clientIp,
                    cellClassName: 'font-mono text-xs',
                    cell: (event) => event.clientIp,
                  },
                  {
                    id: 'method',
                    header: '方法',
                    accessor: (event) => event.method,
                    headerClassName: 'hidden sm:table-cell',
                    cellClassName: 'hidden sm:table-cell',
                    cell: (event) => (
                      <Badge tone="slate" className="font-mono uppercase">
                        {event.method}
                      </Badge>
                    ),
                  },
                  {
                    id: 'uri',
                    header: 'URI',
                    accessor: (event) => event.uri,
                    cellClassName: 'max-w-56 truncate font-mono text-xs',
                    cell: (event) => <span title={event.uri}>{event.uri}</span>,
                  },
                  {
                    id: 'category',
                    header: '类别',
                    accessor: (event) => wafCategoryLabel(event.category),
                    cell: (event) => <Badge tone="slate">{wafCategoryLabel(event.category)}</Badge>,
                  },
                  {
                    id: 'ruleIds',
                    header: '规则 ID',
                    accessor: (event) => event.ruleIds[0] ?? -1,
                    headerClassName: 'hidden md:table-cell',
                    cellClassName: 'hidden md:table-cell',
                    cell: (event) => <RulesBadges ruleIds={event.ruleIds} />,
                  },
                  {
                    id: 'action',
                    header: '动作',
                    accessor: (event) => event.action,
                    cell: (event) => {
                      const actionMeta = wafActionMeta(event.action)
                      return <Badge tone={actionMeta.tone}>{actionMeta.label}</Badge>
                    },
                  },
                ]}
              />
            </div>
            <Pagination
              page={events?.page ?? page}
              pageSize={PAGE_SIZE}
              total={events?.total ?? 0}
              onChange={setPage}
            />
          </>
        )}
      </Card>

      <EventDetailDialog event={detail} onClose={() => setDetail(null)} />

      {/* 清空事件二次确认(危险) */}
      <ConfirmDialog
        open={confirmClear}
        title="清空防护事件"
        description="将删除全部防护事件记录,该操作不可恢复。确定继续?"
        confirmText="确认清空"
        danger
        loading={clearMutation.isPending}
        onConfirm={() => {
          clearMutation.mutate()
          setConfirmClear(false)
        }}
        onClose={() => setConfirmClear(false)}
      />
    </div>
  )
}
