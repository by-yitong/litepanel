import { useQuery } from '@tanstack/react-query'
import {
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
import { api, apiRequest, qk } from '../api/client'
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

/**
 * 图表主题色:SVG 属性不吃 CSS 变量,按主题取两套常量(与令牌同步)。
 * 双线方向区分:primary 蓝 / secondary 蓝灰(禁紫/琥珀/绿);loadMid 为负载中间线浅蓝。
 */
const CHART_COLORS = {
  dark: { cpu: '#3b82f6', mem: '#22d3ee', primary: '#3b82f6', secondary: '#94a3b8', loadMid: '#60a5fa', grid: '#252b38', axis: '#7c8698' },
  light: { cpu: '#2563eb', mem: '#0891b2', primary: '#2563eb', secondary: '#64748b', loadMid: '#60a5fa', grid: '#e2e8f0', axis: '#94a3b8' },
} as const

const MAX_SAMPLES = 60
/** 速率差分的最大采样间隔:超过视为断档(切后台/轮询暂停),该点速率留空而不是算出被摊薄的假速率 */
const MAX_RATE_GAP_MS = 30_000

interface Sample {
  label: string
  cpu: number
  mem: number
  load1: number
  load5: number
  load15: number
  /** 网络下行/上行速率(B/s);首次采样无基线、计数器回绕/重启归零、断档时为 null(图上断开) */
  netRx: number | null
  netTx: number | null
  /** 磁盘读/写速率(B/s);口径同上,另:无新磁盘采样(接口失败/普通用户)时为 null */
  diskRead: number | null
  diskWrite: number | null
}

type SampleKey = Exclude<keyof Sample, 'label'>

interface TrendSeries {
  key: SampleKey
  label: string
  color: string
  /** 是否填充渐变面积(默认 true;负载的 5/15 分钟线只画线不填充) */
  fill?: boolean
  dashed?: boolean
}

/** 速率格式化:B/KB/MB/GB 每秒自动换算(与 formatBytes 同口径,十进制) */
function formatRate(bytesPerSec: number): string {
  return `${formatBytes(bytesPerSec)}/s`
}

/**
 * 累计字节计数器差分 → B/s。
 * 首次采样(无基线由调用方处理)、间隔非正/断档、计数器变小(回绕或重启/网卡重置归零)
 * 一律返回 null:该点断开,下一点以新计数为基线,避免负速率或尖峰假数据。
 */
function counterRate(prev: number, curr: number, dtMs: number): number | null {
  if (dtMs <= 0 || dtMs > MAX_RATE_GAP_MS) return null
  if (curr < prev) return null
  return ((curr - prev) / dtMs) * 1000
}

interface TrendTooltipProps {
  active?: boolean
  payload?: Array<{ dataKey?: string | number; value?: number | string | null }>
  label?: string
  series?: TrendSeries[]
  formatValue?: (value: number) => string
}

function TrendTooltip({ active, payload, label, series, formatValue }: TrendTooltipProps) {
  if (!active || !payload?.length || !series || !formatValue) return null
  const rows = payload.filter((entry) => entry.value != null)
  if (!rows.length) return null
  return (
    <div className="rounded-lg bg-surface px-3 py-2 text-xs shadow-md">
      <p className="mb-1 text-slate-500">{label}</p>
      {rows.map((entry) => {
        const meta = series.find((s) => s.key === entry.dataKey)
        return (
          <p key={String(entry.dataKey)} className="flex items-center gap-1.5 tabular-nums text-slate-700">
            <span
              aria-hidden
              className="size-2 rounded-full"
              style={{ backgroundColor: meta?.color }}
            />
            {meta?.label ?? String(entry.dataKey)}:{formatValue(Number(entry.value))}
          </p>
        )
      })}
    </div>
  )
}

/**
 * 趋势图卡片(CPU/内存、网络、磁盘、负载共用):
 * 标题行右侧图例带当前值;有效点不足 2 个时空白(不显示等待文案)。
 */
function TrendCard({
  title,
  history,
  series,
  formatValue,
  yTickFormatter,
  yDomain,
  yAxisWidth = 36,
  footer,
  chartMinHeightClass = 'min-h-56',
  className,
}: {
  title: string
  history: Sample[]
  series: TrendSeries[]
  formatValue: (value: number) => string
  yTickFormatter: (value: number) => string
  yDomain: [number, number] | [number, 'auto']
  yAxisWidth?: number
  footer?: string
  chartMinHeightClass?: string
  className?: string
}) {
  const { theme } = useTheme()
  const chartColors = CHART_COLORS[theme]
  const latest = history[history.length - 1]
  const validPoints = history.filter((sample) => series.some((s) => sample[s.key] != null)).length

  return (
    <Card className={cn('flex flex-col', className)}>
      <CardHeader
        title={title}
        actions={
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-slate-500">
            {series.map((s) => {
              const value = latest?.[s.key]
              return (
                <span key={s.key} className="flex items-center gap-1.5 tabular-nums">
                  <span aria-hidden className="size-2 rounded-full" style={{ backgroundColor: s.color }} />
                  {s.label}
                  <span className="font-medium text-slate-700">{value == null ? '—' : formatValue(value)}</span>
                </span>
              )
            })}
          </div>
        }
      />
      <CardBody className="flex flex-1 flex-col">
        <div className={cn('flex-1', chartMinHeightClass)}>
          {validPoints < 2 ? (
            <div className="h-full" aria-hidden />
          ) : (
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={history} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
                <defs>
                  {series
                    .filter((s) => s.fill !== false)
                    .map((s) => (
                      <linearGradient key={s.key} id={`fill-${s.key}`} x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor={s.color} stopOpacity={0.22} />
                        <stop offset="100%" stopColor={s.color} stopOpacity={0} />
                      </linearGradient>
                    ))}
                </defs>
                <CartesianGrid stroke={chartColors.grid} strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="label" tick={{ fontSize: 11, fill: chartColors.axis }} tickLine={false} axisLine={false} minTickGap={48} />
                <YAxis domain={yDomain} width={yAxisWidth} tick={{ fontSize: 11, fill: chartColors.axis }} tickLine={false} axisLine={false} tickFormatter={yTickFormatter} />
                <Tooltip content={<TrendTooltip series={series} formatValue={formatValue} />} />
                {series.map((s) => (
                  <Area
                    key={s.key}
                    type="monotone"
                    dataKey={s.key}
                    name={s.key}
                    stroke={s.color}
                    strokeWidth={2}
                    strokeDasharray={s.dashed ? '5 4' : undefined}
                    fill={s.fill === false ? 'none' : `url(#fill-${s.key})`}
                    connectNulls={false}
                    animationDuration={600}
                  />
                ))}
              </AreaChart>
            </ResponsiveContainer>
          )}
        </div>
        {footer ? <p className="mt-2 text-xs tabular-nums text-slate-400">{footer}</p> : null}
      </CardBody>
    </Card>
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

/** 磁盘读写累计快照(全部物理磁盘合计,字节);updatedAt 为该次采样完成时刻 */
interface DiskIoSnapshot {
  readTotal: number
  writeTotal: number
  updatedAt: number
}

/**
 * overview 采样:每次新采样追加一个点,保留最近 60 个点(5 秒轮询 → 约 5 分钟)。
 * 网络 rxTotal/txTotal 为开机以来累计字节,与上一点差分得速率;
 * 磁盘读写累计来自 /system/resources(admin-only,见 AdminDashboard),以其采样时刻差分,
 * 与 overview 共用同一条时间轴;普通用户不传 diskSnapshot,磁盘速率恒 null 且不显示该卡。
 */
function useOverviewHistory(data: Overview | undefined, diskSnapshot?: DiskIoSnapshot): Sample[] {
  const [history, setHistory] = useState<Sample[]>([])
  const lastDataRef = useRef<Overview | null>(null)
  const prevNetRef = useRef<{ rx: number; tx: number; at: number } | null>(null)
  const prevDiskRef = useRef<DiskIoSnapshot | null>(null)
  // 磁盘采样与 overview 轮询异步到达:effect 只随 overview 触发,经 ref 读最新磁盘快照
  const diskSnapshotRef = useRef<DiskIoSnapshot | undefined>(diskSnapshot)
  diskSnapshotRef.current = diskSnapshot

  useEffect(() => {
    if (!data || lastDataRef.current === data) return
    lastDataRef.current = data
    const now = Date.now()

    const prevNet = prevNetRef.current
    const netRx = prevNet ? counterRate(prevNet.rx, data.net.rxTotal, now - prevNet.at) : null
    const netTx = prevNet ? counterRate(prevNet.tx, data.net.txTotal, now - prevNet.at) : null
    prevNetRef.current = { rx: data.net.rxTotal, tx: data.net.txTotal, at: now }

    // 仅当有新的磁盘采样时才差分;无新采样(接口失败/未返回)该点留空,不拿旧累计摊速率
    let diskRead: number | null = null
    let diskWrite: number | null = null
    const disk = diskSnapshotRef.current
    if (disk && disk.updatedAt !== prevDiskRef.current?.updatedAt) {
      const prevDisk = prevDiskRef.current
      if (prevDisk) {
        const dtMs = disk.updatedAt - prevDisk.updatedAt
        diskRead = counterRate(prevDisk.readTotal, disk.readTotal, dtMs)
        diskWrite = counterRate(prevDisk.writeTotal, disk.writeTotal, dtMs)
      }
      prevDiskRef.current = disk
    }

    const sample: Sample = {
      label: clockLabel(),
      cpu: data.cpu.percent,
      mem: data.mem.percent,
      load1: data.load.load1,
      load5: data.load.load5,
      load15: data.load.load15,
      netRx,
      netTx,
      diskRead,
      diskWrite,
    }
    setHistory((prev) => {
      const next = prev.concat(sample)
      return next.length > MAX_SAMPLES ? next.slice(next.length - MAX_SAMPLES) : next
    })
  }, [data])

  return history
}

/**
 * 系统指标区(admin 与普通用户概览共用):4 张指标卡 + 趋势图。
 * 磁盘读写累计只在 admin-only 的 /system/resources 里,普通用户不显示磁盘卡(showDiskIO=false)。
 */
function SystemOverviewSection({
  data,
  history,
  showDiskIO,
  diskTotals,
}: {
  data: Overview
  history: Sample[]
  showDiskIO: boolean
  diskTotals?: { readTotal: number; writeTotal: number }
}) {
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

      {/* 趋势图:CPU/内存 + 网络流量 */}
      <div className="grid grid-cols-1 gap-4 xl:grid-cols-3">
        <TrendCard
          className="xl:col-span-2"
          title="CPU / 内存使用率"
          history={history}
          series={[
            { key: 'cpu', label: 'CPU', color: chartColors.cpu },
            { key: 'mem', label: '内存', color: chartColors.mem },
          ]}
          formatValue={(v) => `${v.toFixed(1)}%`}
          yTickFormatter={(v) => `${v}%`}
          yDomain={[0, 100]}
        />
        <TrendCard
          title="网络流量"
          history={history}
          series={[
            { key: 'netRx', label: '下行', color: chartColors.primary },
            { key: 'netTx', label: '上行', color: chartColors.secondary },
          ]}
          formatValue={formatRate}
          yTickFormatter={(v) => formatBytes(v)}
          yDomain={[0, 'auto']}
          yAxisWidth={56}
          footer={`累计 下行 ${formatBytes(data.net.rxTotal)} · 上行 ${formatBytes(data.net.txTotal)}`}
        />
      </div>

      {/* 趋势图:磁盘读写(admin)+ 负载 */}
      <div className="grid grid-cols-1 gap-4 xl:grid-cols-3">
        {showDiskIO ? (
          <TrendCard
            className="xl:col-span-2"
            title="磁盘读写"
            history={history}
            series={[
              { key: 'diskRead', label: '读取', color: chartColors.primary },
              { key: 'diskWrite', label: '写入', color: chartColors.secondary },
            ]}
            formatValue={formatRate}
            yTickFormatter={(v) => formatBytes(v)}
            yDomain={[0, 'auto']}
            yAxisWidth={56}
            footer={
              diskTotals
                ? `累计 读取 ${formatBytes(diskTotals.readTotal)} · 写入 ${formatBytes(diskTotals.writeTotal)}`
                : undefined
            }
          />
        ) : null}
        <TrendCard
          className={showDiskIO ? undefined : 'xl:col-span-3'}
          title="负载"
          history={history}
          series={[
            { key: 'load1', label: '1 分钟', color: chartColors.primary },
            { key: 'load5', label: '5 分钟', color: chartColors.loadMid, fill: false },
            { key: 'load15', label: '15 分钟', color: chartColors.secondary, fill: false, dashed: true },
          ]}
          formatValue={(v) => v.toFixed(2)}
          yTickFormatter={(v) => v.toFixed(1)}
          yDomain={[0, 'auto']}
          chartMinHeightClass={showDiskIO ? 'min-h-56' : 'min-h-40'}
        />
      </div>
    </>
  )
}

/** /system/resources 响应中本页需要的子集:逐磁盘读写累计(字节,开机以来) */
interface ResourcesDiskIo {
  disks: Array<{ device: string; readBytes: number; writeBytes: number }>
}

/** 逐磁盘累计合计;同一 device 多个挂载点只算一次,避免重复计数 */
function sumDiskIo(disks: ResourcesDiskIo['disks']): { readTotal: number; writeTotal: number } | undefined {
  if (!disks.length) return undefined
  const seen = new Set<string>()
  let readTotal = 0
  let writeTotal = 0
  for (const disk of disks) {
    if (seen.has(disk.device)) continue
    seen.add(disk.device)
    readTotal += disk.readBytes
    writeTotal += disk.writeBytes
  }
  return { readTotal, writeTotal }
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
  // 磁盘读写累计不在 overview 里,只在 admin-only 的 /system/resources;与 overview 同为 5 秒轮询。
  // 失败不阻塞概览:磁盘速率该点留空、当前值显示 —,下个周期自动恢复。
  const resources = useQuery({
    queryKey: ['system-resources-disk-io'] as const,
    queryFn: () => apiRequest<ResourcesDiskIo>('/system/resources'),
    staleTime: 0,
    refetchInterval: 5000,
    retry: false,
  })

  const data = overview.data
  const diskTotals = resources.data ? sumDiskIo(resources.data.disks) : undefined
  const history = useOverviewHistory(
    data,
    diskTotals ? { ...diskTotals, updatedAt: resources.dataUpdatedAt } : undefined,
  )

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

      <SystemOverviewSection data={data} history={history} showDiskIO diskTotals={diskTotals} />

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
        <SystemOverviewSection data={overviewData} history={history} showDiskIO={false} />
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
