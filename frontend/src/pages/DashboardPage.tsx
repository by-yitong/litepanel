import { useQuery } from '@tanstack/react-query'
import {
  ArrowDownToLine,
  ArrowUpFromLine,
  Boxes,
  Container,
  Cpu,
  Database,
  Globe,
  HardDrive,
  MemoryStick,
  MonitorCheck,
  Play,
  Plus,
  Share2,
  Timer,
  Users,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Progress as ProgressPrimitive } from 'radix-ui'
import { useNavigate } from 'react-router-dom'
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api, qk } from '../api/client'
import type { Overview } from '../api/types'
import { Button } from '../components/ui/Button'
import { Card, CardBody, CardHeader } from '../components/ui/Card'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { Skeleton, SkeletonCards } from '../components/ui/Skeleton'
import type { BadgeTone } from '../components/ui/Badge'
import { Badge } from '../components/ui/Badge'
import { useMe } from '../hooks/useMe'
import { clockLabel, cn, formatBytes, formatUptime } from '../lib/format'
import { useTheme } from '../components/ui/ThemeProvider'

/** 图表主题色:SVG 属性不吃 CSS 变量,按主题取两套常量(与令牌同步) */
const CHART_COLORS = {
  dark: { cpu: '#3b82f6', mem: '#22d3ee', grid: '#252b38', axis: '#7c8698' },
  light: { cpu: '#2563eb', mem: '#0891b2', grid: '#e2e8f0', axis: '#94a3b8' },
} as const

const MAX_SAMPLES = 60

interface Sample {
  label: string
  cpu: number
  mem: number
}

interface UsageTooltipProps {
  active?: boolean
  payload?: Array<{ dataKey?: string | number; value?: number | string; name?: string }>
  label?: string
  colors?: { cpu: string; mem: string }
}

function UsageTooltip({ active, payload, label, colors }: UsageTooltipProps) {
  if (!active || !payload?.length) return null
  const dotColor = (key: string) => {
    if (!colors) return undefined
    return key === 'cpu' ? colors.cpu : colors.mem
  }
  return (
    <div className="rounded-lg bg-surface px-3 py-2 text-xs shadow-md">
      <p className="mb-1 text-slate-500">{label}</p>
      {payload.map((entry) => (
        <p key={String(entry.dataKey)} className="flex items-center gap-1.5 tabular-nums text-slate-700">
          <span
            aria-hidden
            className="size-2 rounded-full"
            style={{ backgroundColor: dotColor(String(entry.dataKey)) }}
          />
          {entry.name === 'cpu' ? 'CPU' : '内存'}:{Number(entry.value).toFixed(1)}%
        </p>
      ))}
    </div>
  )
}

function MetricCard({
  icon: Icon,
  label,
  value,
  sub,
  progress,
}: {
  icon: typeof Cpu
  label: string
  value: string
  sub?: string
  progress?: { percent: number }
}) {
  const danger = progress != null && progress.percent >= 90
  // 百分比钳制到 0-100(Radix Root 要求 value ∈ [0, max],越界会退化为 indeterminate)
  const pct = progress == null ? 0 : Math.min(100, Math.max(0, progress.percent))
  return (
    <Card className="p-5">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-xs font-medium text-slate-500">{label}</p>
          <p className="mt-2 text-2xl font-semibold tabular-nums tracking-tight text-slate-900">{value}</p>
        </div>
        <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-blue-500/15 text-accent-ink">
          <Icon className="size-4.5" aria-hidden />
        </span>
      </div>
      {sub ? <p className="mt-2 truncate text-xs text-slate-500" title={sub}>{sub}</p> : null}
      {progress ? (
        <ProgressPrimitive.Root
          value={pct}
          aria-label={`${label}使用率`}
          className="mt-3 h-1.5 overflow-hidden rounded-full bg-slate-100"
        >
          <ProgressPrimitive.Indicator
            className={cn(
              'h-full w-full rounded-full transition-[width] duration-500',
              danger ? 'bg-red-500' : 'bg-blue-600',
            )}
            style={{ width: `${pct}%` }}
          />
        </ProgressPrimitive.Root>
      ) : null}
    </Card>
  )
}

function CountTile({ label, value, hint, tone }: { label: string; value: number; hint?: string; tone: BadgeTone }) {
  const toneText: Record<BadgeTone, string> = {
    blue: 'text-ok-ink',
    red: 'text-danger-ink',
    slate: 'text-slate-400',
    cyan: 'text-info-ink',
  }
  return (
    <div className="rounded-lg bg-slate-50/60 px-4 py-3">
      <p className="text-xs text-slate-500">{label}</p>
      <p className={cn('mt-1 text-xl font-semibold tabular-nums', toneText[tone])}>{value}</p>
      {hint ? <p className="mt-0.5 text-[11px] text-slate-400">{hint}</p> : null}
    </div>
  )
}

/** overview 采样:每次新采样追加 CPU / 内存百分比,保留最近 60 个点(5 秒轮询 → 约 5 分钟) */
function useOverviewHistory(data: Overview | undefined): Sample[] {
  const [history, setHistory] = useState<Sample[]>([])
  const lastDataRef = useRef<Overview | null>(null)

  useEffect(() => {
    if (!data || lastDataRef.current === data) return
    lastDataRef.current = data
    setHistory((prev) => {
      const next = prev.concat({ label: clockLabel(), cpu: data.cpu.percent, mem: data.mem.percent })
      return next.length > MAX_SAMPLES ? next.slice(next.length - MAX_SAMPLES) : next
    })
  }, [data])

  return history
}

/** 系统指标区(admin 与普通用户概览共用):4 张指标卡 + CPU/内存趋势图 + 网络流量 */
function SystemOverviewSection({ data, history }: { data: Overview; history: Sample[] }) {
  const { theme } = useTheme()
  const chartColors = CHART_COLORS[theme]

  return (
    <>
      {/* 指标卡 */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <MetricCard icon={Cpu} label="CPU 使用率" value={`${data.cpu.percent.toFixed(1)}%`} sub={`${data.cpu.cores} 核 · ${data.cpu.model}`} />
        <MetricCard
          icon={MemoryStick}
          label="内存"
          value={`${data.mem.percent.toFixed(1)}%`}
          sub={`已用 ${formatBytes(data.mem.used)} / ${formatBytes(data.mem.total)}(交换 ${formatBytes(data.swap.used)})`}
          progress={{ percent: data.mem.percent }}
        />
        <MetricCard
          icon={HardDrive}
          label="磁盘"
          value={`${data.disk.percent.toFixed(1)}%`}
          sub={`已用 ${formatBytes(data.disk.used)} / ${formatBytes(data.disk.total)}`}
          progress={{ percent: data.disk.percent }}
        />
        <MetricCard
          icon={MonitorCheck}
          label="负载 / 运行时间"
          value={data.load.load1.toFixed(2)}
          sub={`5 分钟 ${data.load.load5.toFixed(2)} · 15 分钟 ${data.load.load15.toFixed(2)} · 已运行 ${formatUptime(data.uptime)}`}
        />
      </div>

      {/* 折线图 + 网络 */}
      <div className="grid grid-cols-1 gap-4 xl:grid-cols-3">
        <Card className="xl:col-span-2">
          <CardHeader title="CPU / 内存使用率" description="最近 60 个采样点(约 5 分钟)" />
          <CardBody>
            <div className="h-56">
              {history.length < 2 ? (
                <div className="flex h-full items-center justify-center text-xs text-slate-400">
                  正在采样,请稍候…
                </div>
              ) : (
                <ResponsiveContainer width="100%" height="100%">
                  <AreaChart data={history} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
                    <defs>
                      <linearGradient id="fillCpu" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor={chartColors.cpu} stopOpacity={0.22} />
                        <stop offset="100%" stopColor={chartColors.cpu} stopOpacity={0} />
                      </linearGradient>
                      <linearGradient id="fillMem" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor={chartColors.mem} stopOpacity={0.22} />
                        <stop offset="100%" stopColor={chartColors.mem} stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid stroke={chartColors.grid} strokeDasharray="3 3" vertical={false} />
                    <XAxis dataKey="label" tick={{ fontSize: 11, fill: chartColors.axis }} tickLine={false} axisLine={false} minTickGap={48} />
                    <YAxis domain={[0, 100]} width={36} tick={{ fontSize: 11, fill: chartColors.axis }} tickLine={false} axisLine={false} tickFormatter={(v: number) => `${v}%`} />
                    <Tooltip content={<UsageTooltip colors={chartColors} />} />
                    <Area type="monotone" dataKey="cpu" name="cpu" stroke={chartColors.cpu} strokeWidth={2} fill="url(#fillCpu)" animationDuration={600} />
                    <Area type="monotone" dataKey="mem" name="mem" stroke={chartColors.mem} strokeWidth={2} fill="url(#fillMem)" animationDuration={600} />
                  </AreaChart>
                </ResponsiveContainer>
              )}
            </div>
          </CardBody>
        </Card>

        <Card>
          <CardHeader title="网络" description="自系统启动以来的累计流量" />
          <CardBody className="space-y-3">
            <div className="flex items-center justify-between rounded-lg bg-slate-50/60 px-4 py-3">
              <span className="flex items-center gap-2 text-sm text-slate-600">
                <ArrowDownToLine className="size-4 text-accent-ink" aria-hidden />
                下行总量
              </span>
              <span className="font-semibold tabular-nums text-slate-900">{formatBytes(data.net.rxTotal)}</span>
            </div>
            <div className="flex items-center justify-between rounded-lg bg-slate-50/60 px-4 py-3">
              <span className="flex items-center gap-2 text-sm text-slate-600">
                <ArrowUpFromLine className="size-4 text-info-ink" aria-hidden />
                上行总量
              </span>
              <span className="font-semibold tabular-nums text-slate-900">{formatBytes(data.net.txTotal)}</span>
            </div>
          </CardBody>
        </Card>
      </div>
    </>
  )
}

/** admin 概览:系统指标 / 图表 / 资源计数(原概览页逻辑,v0.5 起仅 admin 可见) */
function AdminDashboard() {
  const overview = useQuery({
    queryKey: qk.overview,
    queryFn: api.overview,
    // 概览监控为实时数据:切回页面立即后台刷新,不吃全局 30 秒 staleTime
    staleTime: 0,
    refetchInterval: 5000,
  })
  const system = useQuery({ queryKey: qk.system, queryFn: api.systemInfo })

  const data = overview.data
  const history = useOverviewHistory(data)

  if (overview.isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-40" />
        <SkeletonCards count={4} />
      </div>
    )
  }

  if (overview.isError || !data) {
    return (
      <Card>
        <ErrorState message={`概览数据加载失败:${overview.error instanceof Error ? overview.error.message : '未知错误'}`} onRetry={() => void overview.refetch()} />
      </Card>
    )
  }

  return (
    <div className="space-y-4">
      <header>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">概览</h1>
        <p className="mt-1 text-sm text-slate-500">
          {data.hostname} · {data.platform} · 每 5 秒自动刷新
        </p>
      </header>

      <SystemOverviewSection data={data} history={history} />

      {/* 计数 + 系统信息 */}
      <div className="grid grid-cols-1 gap-4 xl:grid-cols-3">
        <Card className="xl:col-span-2">
          <CardHeader
            title="资源计数"
            actions={<Boxes className="size-4 text-slate-400" aria-hidden />}
          />
          <CardBody>
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
              <CountTile label="应用" value={data.counts.apps} hint={`运行中 ${data.counts.appsRunning}`} tone="blue" />
              <CountTile label="运行环境" value={data.counts.runtimes} tone="cyan" />
              <CountTile label="容器" value={data.counts.containers} hint={`运行中 ${data.counts.containersRunning}`} tone="slate" />
              <CountTile label="进行中任务" value={data.counts.tasksRunning} tone="blue" />
            </div>
          </CardBody>
        </Card>

        <Card>
          <CardHeader title="系统信息" />
          <CardBody>
            {system.isPending ? (
              <div className="space-y-2.5">
                <Skeleton className="h-4 w-full" />
                <Skeleton className="h-4 w-4/5" />
                <Skeleton className="h-4 w-3/5" />
              </div>
            ) : system.isError ? (
              <p className="text-xs text-danger-ink">
                系统信息加载失败:{system.error instanceof Error ? system.error.message : '未知错误'}
              </p>
            ) : system.data ? (
              <dl className="space-y-2 text-sm">
                {[
                  ['系统', system.data.os],
                  ['内核', system.data.kernel],
                  ['架构', system.data.arch],
                  ['Docker', system.data.docker.installed ? system.data.docker.version : '未安装'],
                ].map(([k, v]) => (
                  <div key={k} className="flex items-start justify-between gap-4">
                    <dt className="shrink-0 text-slate-500">{k}</dt>
                    <dd className="min-w-0 truncate text-right font-medium text-slate-800" title={v}>
                      {v}
                    </dd>
                  </div>
                ))}
              </dl>
            ) : null}
            {system.data?.docker.installed === false ? (
              <div className="mt-3">
                <Badge tone="slate">Docker 未安装,容器页将不可用</Badge>
              </div>
            ) : null}
          </CardBody>
        </Card>
      </div>
    </div>
  )
}

/** 普通用户概览:系统指标(与 admin 同款)+ 个人资源统计(GET /dashboard/mine) */
function MineDashboard() {
  const navigate = useNavigate()
  // 个人资源计数随各页增删变化,切回概览立即后台刷新(缓存先秒显)
  const mineQuery = useQuery({ queryKey: qk.mine, queryFn: api.mineOverview, staleTime: 0 })
  // 系统指标与 admin 共用查询键(admin 与用户不会同时登录)
  const overviewQuery = useQuery({
    queryKey: qk.overview,
    queryFn: api.overview,
    // 概览监控为实时数据:切回页面立即后台刷新,不吃全局 30 秒 staleTime
    staleTime: 0,
    refetchInterval: 5000,
  })
  const history = useOverviewHistory(overviewQuery.data)
  const counts = mineQuery.data?.counts

  if (mineQuery.isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-40" />
        <SkeletonCards count={8} />
      </div>
    )
  }

  if (mineQuery.isError || !counts) {
    return (
      <Card>
        <ErrorState
          message={`概览数据加载失败:${mineQuery.error instanceof Error ? mineQuery.error.message : '未知错误'}`}
          onRetry={() => void mineQuery.refetch()}
        />
      </Card>
    )
  }

  const isEmpty =
    counts.apps === 0 &&
    counts.sites === 0 &&
    counts.tasksRunning === 0 &&
    (counts.crons ?? 0) === 0 &&
    (counts.databases ?? 0) === 0 &&
    (counts.containers ?? 0) === 0

  // 副行只留数据:hostname / platform 来自 overview,加载失败时不显示
  const overviewData = overviewQuery.data
  const subtitle = overviewData
    ? `${overviewData.hostname} · ${overviewData.platform} · 每 5 秒自动刷新`
    : null

  return (
    <div className="space-y-4">
      <header>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">概览</h1>
        {subtitle ? <p className="mt-1 text-sm text-slate-500">{subtitle}</p> : null}
      </header>

      {/* 系统指标区:加载中 / 失败仅影响本区,不阻塞下方个人计数 */}
      {overviewQuery.isPending ? (
        <SkeletonCards count={4} />
      ) : overviewQuery.isError ? (
        <Card>
          <ErrorState
            message={`系统指标加载失败:${overviewQuery.error instanceof Error ? overviewQuery.error.message : '未知错误'}`}
            onRetry={() => void overviewQuery.refetch()}
          />
        </Card>
      ) : overviewData ? (
        <SystemOverviewSection data={overviewData} history={history} />
      ) : null}

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <MetricCard icon={Boxes} label="我的应用" value={String(counts.apps)} />
        <MetricCard icon={Play} label="运行中应用" value={String(counts.appsRunning)} />
        <MetricCard icon={Globe} label="我的站点" value={String(counts.sites)} />
        <MetricCard icon={Timer} label="计划任务" value={String(counts.crons ?? 0)} />
        <MetricCard icon={Database} label="数据库" value={String(counts.databases ?? 0)} />
        <MetricCard icon={Container} label="我的容器" value={String(counts.containers ?? 0)} />
        <MetricCard icon={Share2} label="共享站点" value={String(counts.sharedSites ?? 0)} />
        <MetricCard icon={Users} label="共享容器" value={String(counts.sharedContainers ?? 0)} />
      </div>

      {isEmpty ? (
        <Card>
          <EmptyState
            icon={Boxes}
            title="还没有任何资源"
            description="创建应用、站点或计划任务"
            action={
              <div className="flex flex-wrap justify-center gap-2">
                <Button variant="primary" onClick={() => navigate('/docker?tab=store')}>
                  <Plus className="size-4" />
                  新建应用
                </Button>
                <Button variant="secondary" onClick={() => navigate('/sites')}>
                  <Plus className="size-4" />
                  新建站点
                </Button>
                <Button variant="secondary" onClick={() => navigate('/crons')}>
                  <Plus className="size-4" />
                  创建计划任务
                </Button>
              </div>
            }
          />
        </Card>
      ) : null}
    </div>
  )
}

export default function DashboardPage() {
  const { me, isAdmin, isPending, error } = useMe()

  if (isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-40" />
        <SkeletonCards count={4} />
      </div>
    )
  }

  if (error || !me) {
    return (
      <Card>
        <ErrorState message={`登录信息加载失败:${error instanceof Error ? error.message : '未知错误'}`} />
      </Card>
    )
  }

  return isAdmin ? <AdminDashboard /> : <MineDashboard />
}
