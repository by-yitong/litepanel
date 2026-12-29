import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Ban,
  Ghost,
  List,
  Moon,
  RefreshCw,
  Search,
  SearchX,
} from 'lucide-react'
import { useCallback, useDeferredValue, useMemo, useState } from 'react'
import {
  processesApi,
  processesQk,
  type KillSignal,
  type ProcessInfo,
  type ProcessStatus,
} from '../api/processes'
import { KillProcessDialog } from '../components/processes/KillProcessDialog'
import { Badge, type BadgeTone } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { Card, CardHeader } from '../components/ui/Card'
import { DataTable } from '../components/ui/DataTable'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { Select } from '../components/ui/Select'
import { Skeleton, SkeletonCards, SkeletonRows } from '../components/ui/Skeleton'
import { Switch } from '../components/ui/Switch'
import { useToast } from '../components/ui/Toast'
import { Tip } from '../components/ui/Tooltip'
import { useMe } from '../hooks/useMe'
import { cn, formatBytes, formatDateTime } from '../lib/format'

const POLL_INTERVAL = 5000

/** 可排序列(列头点击切换;CPU 默认降序) */
type SortKey = 'pid' | 'cpu' | 'memory' | 'startTime'
type SortDir = 'asc' | 'desc'

const SORT_DEFAULT_DIR: Record<SortKey, SortDir> = {
  pid: 'asc',
  cpu: 'desc',
  memory: 'desc',
  startTime: 'desc',
}

/** 状态中文标签 + Badge 色:running 蓝、zombie 红、dead 灰、其余 slate */
const statusMeta: Record<ProcessStatus, { label: string; tone: BadgeTone }> = {
  running: { label: '运行', tone: 'blue' },
  sleeping: { label: '睡眠', tone: 'slate' },
  stop: { label: '停止', tone: 'slate' },
  zombie: { label: '僵尸', tone: 'red' },
  idle: { label: '空闲', tone: 'slate' },
  wait: { label: '等待', tone: 'slate' },
  dead: { label: '已结束', tone: 'slate' },
  unknown: { label: '未知', tone: 'slate' },
}

const STATUS_ORDER: ReadonlyArray<ProcessStatus> = [
  'running',
  'sleeping',
  'stop',
  'zombie',
  'idle',
  'wait',
  'dead',
  'unknown',
]

/** 搜索匹配:pid 精确(纯数字查询)或 name/command/user 包含,不区分大小写 */
function matchesSearch(process: ProcessInfo, rawQuery: string, lowerQuery: string): boolean {
  if (/^\d+$/.test(rawQuery) && String(process.pid) === rawQuery) return true
  return (
    process.name.toLowerCase().includes(lowerQuery) ||
    process.command.toLowerCase().includes(lowerQuery) ||
    process.user.toLowerCase().includes(lowerQuery)
  )
}

/** startTime → 时间戳(RFC3339 解析失败/空串记 0,排最后) */
function startTimeValue(iso: string): number {
  if (!iso) return 0
  const time = Date.parse(iso)
  return Number.isNaN(time) ? 0 : time
}

function compareBy(a: ProcessInfo, b: ProcessInfo, key: SortKey): number {
  switch (key) {
    case 'pid':
      return a.pid - b.pid
    case 'cpu':
      return a.cpuPercent - b.cpuPercent
    case 'memory':
      return a.memory - b.memory
    case 'startTime':
      return startTimeValue(a.startTime) - startTimeValue(b.startTime)
  }
}

/** 指标卡(统计卡,风格对齐 DashboardPage 的 MetricCard) */
function StatCard({
  icon: Icon,
  label,
  value,
  iconClassName,
}: {
  icon: typeof Activity
  label: string
  value: number
  iconClassName: string
}) {
  return (
    <Card className="h-full p-4 sm:p-5">
      <div className="flex items-start justify-between gap-2 sm:gap-3">
        <div className="min-w-0">
          <p className="truncate text-xs font-medium text-slate-500">{label}</p>
          <p className="mt-1.5 text-xl font-semibold tabular-nums tracking-tight text-slate-900 sm:mt-2 sm:text-2xl">{value}</p>
        </div>
        <span className={cn('flex size-8 shrink-0 items-center justify-center rounded-lg sm:size-9', iconClassName)}>
          <Icon className="size-4.5" aria-hidden />
        </span>
      </div>
    </Card>
  )
}

/** 可排序列头:点击同列切换升降,新列取该列默认方向 */
function SortHeaderButton({
  label,
  active,
  dir,
  onToggle,
}: {
  label: string
  active: boolean
  dir: SortDir
  onToggle: () => void
}) {
  const Icon = !active ? ArrowUpDown : dir === 'asc' ? ArrowUp : ArrowDown
  return (
    <button
      type="button"
      onClick={onToggle}
      aria-label={
        active ? `${label}:当前${dir === 'asc' ? '升' : '降'}序,点击切换方向` : `按${label}排序`
      }
      className="inline-flex items-center gap-1 rounded font-medium tracking-wide transition-colors hover:text-slate-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
    >
      {label}
      <Icon
        className={cn('size-3', active ? 'text-accent-ink' : 'opacity-40')}
        aria-hidden
      />
    </button>
  )
}

export default function ProcessesPage() {
  const { isAdmin } = useMe()
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [autoRefresh, setAutoRefresh] = useState(true)
  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<ProcessStatus | ''>('')
  const [sort, setSort] = useState<{ key: SortKey; dir: SortDir }>({ key: 'cpu', dir: 'desc' })
  const [killTarget, setKillTarget] = useState<ProcessInfo | null>(null)

  // 大列表过滤开销让步于输入响应:搜索词延迟取值
  const deferredSearch = useDeferredValue(search)

  const listQuery = useQuery({
    queryKey: processesQk.list,
    queryFn: processesApi.list,
    // 进程为实时数据:切回页面立即后台刷新,不吃全局 30 秒 staleTime
    staleTime: 0,
    refetchInterval: autoRefresh ? POLL_INTERVAL : false,
  })

  const killMutation = useMutation({
    mutationFn: (vars: { pid: number; signal: KillSignal }) => processesApi.kill(vars.pid, vars.signal),
    onSuccess: (_data, vars) => {
      toast(
        vars.signal === 'kill' ? `已发送强制杀死信号:PID ${vars.pid}` : `已发送终止信号:PID ${vars.pid}`,
        'success',
      )
      setKillTarget(null)
      void queryClient.invalidateQueries({ queryKey: processesQk.list })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '结束进程失败', 'error'),
  })

  const handleKill = useCallback((process: ProcessInfo) => {
    setKillTarget(process)
  }, [])

  const toggleSort = useCallback((key: SortKey) => {
    setSort((prev) =>
      prev.key === key
        ? { key, dir: prev.dir === 'asc' ? 'desc' : 'asc' }
        : { key, dir: SORT_DEFAULT_DIR[key] },
    )
  }, [])

  /** 全量统计(指标卡):单趟循环计数 */
  const stats = useMemo(() => {
    let running = 0
    let sleeping = 0
    let zombie = 0
    for (const process of listQuery.data ?? []) {
      if (process.status === 'running') running += 1
      else if (process.status === 'sleeping') sleeping += 1
      else if (process.status === 'zombie') zombie += 1
    }
    return { total: listQuery.data?.length ?? 0, running, sleeping, zombie }
  }, [listQuery.data])

  /** 过滤 + 排序:一趟 filter + toSorted(不可变) */
  const visible = useMemo(() => {
    const rawQuery = deferredSearch.trim()
    const lowerQuery = rawQuery.toLowerCase()
    const status = statusFilter
    const filtered =
      listQuery.data?.filter(
        (process) =>
          (status === '' || process.status === status) &&
          (rawQuery === '' || matchesSearch(process, rawQuery, lowerQuery)),
      ) ?? []
    const factor = sort.dir === 'asc' ? 1 : -1
    return filtered.toSorted((a, b) => compareBy(a, b, sort.key) * factor)
  }, [listQuery.data, deferredSearch, statusFilter, sort.key, sort.dir])

  /** 正在结束的 pid:对话框未关闭(请求进行中)期间对应行显示 loading */
  const killingPid = killMutation.isPending ? (killMutation.variables?.pid ?? null) : null

  if (listQuery.isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-40" />
        <SkeletonCards count={4} />
        <Card>
          <SkeletonRows rows={8} />
        </Card>
      </div>
    )
  }

  if (listQuery.isError) {
    return (
      <div className="space-y-4">
        <Card>
          <ErrorState
            message={`进程列表加载失败:${listQuery.error instanceof Error ? listQuery.error.message : '未知错误'}`}
            onRetry={() => void listQuery.refetch()}
          />
        </Card>
      </div>
    )
  }

  const total = stats.total

  return (
    <div className="space-y-4">
      {/* 页头:标题 + 自动刷新开关 + 手动刷新 */}
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <p className="mt-1 text-sm text-slate-500">
            共 {total} 个进程{autoRefresh ? ` · 每 ${POLL_INTERVAL / 1000} 秒自动刷新` : ''}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2.5">
            <Switch checked={autoRefresh} onChange={setAutoRefresh} label="自动刷新" />
            <span className="text-sm font-medium text-slate-700">自动刷新</span>
          </div>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => void listQuery.refetch()}
            disabled={listQuery.isFetching}
          >
            <RefreshCw
              className={cn('size-3.5', listQuery.isFetching && 'motion-safe:animate-spin')}
              aria-hidden
            />
            刷新
          </Button>
        </div>
      </header>

      {/* 指标卡:全量统计 */}
      <div className="grid grid-cols-2 gap-3 sm:gap-4 xl:grid-cols-4">
        <StatCard icon={List} label="进程总数" value={stats.total} iconClassName="bg-blue-500/15 text-accent-ink" />
        <StatCard
          icon={Activity}
          label="运行中"
          value={stats.running}
          iconClassName="bg-cyan-500/15 text-info-ink"
        />
        <StatCard icon={Moon} label="睡眠中" value={stats.sleeping} iconClassName="bg-slate-400/15 text-slate-400" />
        <StatCard icon={Ghost} label="僵尸" value={stats.zombie} iconClassName="bg-red-500/15 text-danger-ink" />
      </div>

      {/* 主卡片:搜索 / 状态筛选 / 列头排序 + 进程表 */}
      <Card className="overflow-hidden">
        <CardHeader
          title="进程列表"
          description={total === 0 ? '未获取到进程数据' : `共 ${total} 个 · 当前显示 ${visible.length} 个`}
        />
        <div className="flex flex-col gap-2.5 border-b border-hairline px-5 py-3 sm:flex-row sm:items-center">
          <div className="relative w-full sm:max-w-sm">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-slate-400"
              aria-hidden
            />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜索 PID / 名称 / 命令 / 用户"
              aria-label="搜索进程"
              className="lp-input pl-9"
            />
          </div>
          <Select
            value={statusFilter}
            onChange={(v) => setStatusFilter(v as ProcessStatus | '')}
            ariaLabel="状态筛选"
            className="w-full sm:ml-auto sm:w-40"
          >
            <option value="">全部状态</option>
            {STATUS_ORDER.map((status) => (
              <option key={status} value={status}>
                {statusMeta[status].label}
              </option>
            ))}
          </Select>
        </div>

        {visible.length === 0 ? (
          <EmptyState
            icon={total === 0 ? Activity : SearchX}
            title={total === 0 ? '暂无进程数据' : '没有匹配的进程'}
            description={
              total === 0 ? '未获取到任何进程,点击右上角「刷新」重试' : '尝试调整搜索关键词或状态筛选条件'
            }
          />
        ) : (
          <div className="overflow-x-auto">
            {/* 排序由页面 sort state 驱动 visible 顺序(默认 CPU 降序、各列默认方向不同),
                列不给 accessor,表头沿用 SortHeaderButton,避免与 DataTable 内部排序双重作用 */}
            <DataTable
            mobileCards
              data={visible}
              rowKey={(process) => process.pid}
              columns={[
                {
                  id: 'pid',
                  mobileLabel: 'PID',
                  header: (
                    <SortHeaderButton
                      label="PID"
                      active={sort.key === 'pid'}
                      dir={sort.dir}
                      onToggle={() => toggleSort('pid')}
                    />
                  ),
                  cellClassName: 'font-mono text-sm tabular-nums text-slate-900',
                  cell: (process) => process.pid,
                },
                {
                  id: 'name',
                  header: '名称',
                  cell: (process) => (
                    /* command 截断展示,完整内容 Tooltip;内核线程 command === name,不重复展示 */
                    <Tip content={<span className="block max-w-sm break-all">{process.command}</span>}>
                      <span className="block max-w-56 truncate font-mono text-xs text-slate-700 sm:max-w-72 lg:max-w-96">
                        {process.command}
                      </span>
                    </Tip>
                  ),
                },
                {
                  id: 'user',
                  header: '用户',
                  cellClassName: 'text-slate-700',
                  cell: (process) => process.user || '—',
                },
                {
                  id: 'status',
                  header: '状态',
                  cell: (process) => {
                    const status = statusMeta[process.status]
                    return <Badge tone={status.tone}>{status.label}</Badge>
                  },
                },
                {
                  id: 'cpu',
                  mobileLabel: 'CPU',
                  header: (
                    <SortHeaderButton
                      label="CPU"
                      active={sort.key === 'cpu'}
                      dir={sort.dir}
                      onToggle={() => toggleSort('cpu')}
                    />
                  ),
                  cell: (process) => {
                    const barPercent = Math.min(100, Math.max(0, process.cpuPercent))
                    return (
                      <div className="flex items-center gap-2">
                        <span className="w-14 text-right font-mono text-xs tabular-nums text-slate-700">
                          {process.cpuPercent.toFixed(1)}%
                        </span>
                        <span aria-hidden className="h-1 w-16 overflow-hidden rounded-full bg-slate-200/70">
                          <span
                            className={cn(
                              'block h-full rounded-full transition-[width] duration-500',
                              process.cpuPercent >= 90 ? 'bg-red-500' : 'bg-blue-600',
                            )}
                            style={{ width: `${barPercent}%` }}
                          />
                        </span>
                      </div>
                    )
                  },
                },
                {
                  id: 'memory',
                  mobileLabel: '内存',
                  header: (
                    <SortHeaderButton
                      label="内存"
                      active={sort.key === 'memory'}
                      dir={sort.dir}
                      onToggle={() => toggleSort('memory')}
                    />
                  ),
                  cell: (process) => (
                    <span className="font-mono text-xs tabular-nums text-slate-700">
                      {formatBytes(process.memory)}
                      <span className="ml-1.5 text-slate-400">{process.memPercent.toFixed(1)}%</span>
                    </span>
                  ),
                },
                {
                  id: 'threads',
                  mobileLabel: '线程',
                  header: '线程',
                  cellClassName: 'font-mono text-xs tabular-nums text-slate-600',
                  cell: (process) => process.threads,
                },
                {
                  id: 'startTime',
                  mobileLabel: '启动时间',
                  header: (
                    <SortHeaderButton
                      label="启动时间"
                      active={sort.key === 'startTime'}
                      dir={sort.dir}
                      onToggle={() => toggleSort('startTime')}
                    />
                  ),
                  cellClassName: 'whitespace-nowrap font-mono text-xs tabular-nums text-slate-600',
                  cell: (process) =>
                    process.startTime ? (
                      formatDateTime(process.startTime)
                    ) : (
                      <span className="text-slate-400">—</span>
                    ),
                },
                {
                  id: 'actions',
                  mobileLabel: '操作',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (process) =>
                    isAdmin ? (
                      <div className="flex justify-end">
                        <Button
                          variant="danger"
                          size="sm"
                          loading={process.pid === killingPid}
                          disabled={killingPid != null}
                          onClick={() => handleKill(process)}
                        >
                          <Ban className="size-3.5" aria-hidden />
                          结束
                        </Button>
                      </div>
                    ) : null,
                },
              ]}
            />
          </div>
        )}
      </Card>

      {/* 结束进程确认:成功后关窗并刷新列表;失败保持开窗仅 toast */}
      <KillProcessDialog
        open={killTarget != null}
        process={killTarget}
        loading={killMutation.isPending}
        onConfirm={(signal) => {
          if (killTarget != null) killMutation.mutate({ pid: killTarget.pid, signal })
        }}
        onClose={() => {
          if (!killMutation.isPending) setKillTarget(null)
        }}
      />
    </div>
  )
}
