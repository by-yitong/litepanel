/**
 * WAF 概览 tab:引擎引导卡(不可用时)+ 状态指标行 ×4 + 趋势图(7/30 天)+ TOP 榜 ×3。
 * 图表色按主题取两套常量(SVG 属性不吃 CSS 变量,与 DashboardPage 同法)。
 */
import { useQuery } from '@tanstack/react-query'
import { Info } from 'lucide-react'
import { memo, useState, type ReactNode } from 'react'
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { wafApi, wafQk, type WafStats } from '../../api/waf'
import { StatusDot } from '../../components/ui/Badge'
import { Card, CardBody, CardHeader } from '../../components/ui/Card'
import { ErrorState } from '../../components/ui/ErrorState'
import { Skeleton, SkeletonCards } from '../../components/ui/Skeleton'
import { useTheme } from '../../components/ui/ThemeProvider'
import { cn } from '../../lib/format'
import { wafCategoryLabel } from '../../lib/labels'

/** 图表主题色:事件=蓝锚色,拦截=红色语义 */
const CHART_COLORS = {
  dark: { events: '#3b82f6', blocked: '#f87171', grid: '#252b38', axis: '#9aa7ba' },
  light: { events: '#2563eb', blocked: '#dc2626', grid: '#e2e8f0', axis: '#64748b' },
} as const

/** 蓝色信息条(引擎不可用引导/说明;主题禁 amber) */
function InfoStrip({ text }: { text: string }) {
  return (
    <div
      role="status"
      className="flex items-start gap-2 rounded-lg bg-blue-500/10 px-3 py-2.5 text-xs leading-relaxed text-accent-ink-hi"
    >
      <Info className="mt-0.5 size-3.5 shrink-0 text-accent-ink" aria-hidden />
      <p className="min-w-0 flex-1">{text}</p>
    </div>
  )
}

function StatCard({ label, value, valueClass, sub }: { label: string; value: string; valueClass?: string; sub?: ReactNode }) {
  return (
    <Card className="h-full p-4 sm:p-5">
      <p className="truncate text-xs font-medium text-slate-500">{label}</p>
      <p className={cn('mt-1.5 text-xl font-semibold tabular-nums tracking-tight text-slate-900 sm:mt-2 sm:text-2xl', valueClass)}>
        {value}
      </p>
      {sub ? <div className="mt-1.5 text-[11px] leading-snug text-slate-500 sm:mt-2 sm:text-xs">{sub}</div> : null}
    </Card>
  )
}

/** 趋势图 tooltip:日期 + 事件总数/拦截数 */
function TrendTooltip({
  active,
  payload,
  label,
  colors,
}: {
  active?: boolean
  payload?: Array<{ dataKey?: string | number; value?: number | string }>
  label?: string
  colors?: { events: string; blocked: string }
}) {
  if (!active || !payload?.length) return null
  const dotColor = (key: string) => (key === 'events' ? colors?.events : colors?.blocked)
  return (
    <div className="rounded-lg bg-surface px-3 py-2 text-xs shadow-md">
      <p className="mb-1 text-slate-500">{label}</p>
      {payload.map((entry) => (
        <p key={String(entry.dataKey)} className="flex items-center gap-1.5 tabular-nums text-slate-700">
          <span aria-hidden className="size-2 rounded-full" style={{ backgroundColor: dotColor(String(entry.dataKey)) }} />
          {entry.dataKey === 'events' ? '事件总数' : '拦截数'}:{Number(entry.value)}
        </p>
      ))}
    </div>
  )
}

/** 图表组件 memo 化:props 只随 series/theme 变化,days 按钮与 TOP 榜重渲染不触及 recharts */
const TrendsChart = memo(function TrendsChart({
  series,
  theme,
}: {
  series: WafStats['series']
  theme: 'dark' | 'light'
}) {
  const colors = CHART_COLORS[theme]
  return (
    <ResponsiveContainer width="100%" height="100%">
      <AreaChart data={series} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
        <defs>
          <linearGradient id="wafFillEvents" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={colors.events} stopOpacity={0.22} />
            <stop offset="100%" stopColor={colors.events} stopOpacity={0} />
          </linearGradient>
          <linearGradient id="wafFillBlocked" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={colors.blocked} stopOpacity={0.22} />
            <stop offset="100%" stopColor={colors.blocked} stopOpacity={0} />
          </linearGradient>
        </defs>
        <CartesianGrid stroke={colors.grid} strokeDasharray="3 3" vertical={false} />
        <XAxis
          dataKey="date"
          tick={{ fontSize: 11, fill: colors.axis }}
          tickLine={false}
          axisLine={false}
          minTickGap={32}
          tickFormatter={(v: string) => v.slice(5)}
        />
        <YAxis width={36} allowDecimals={false} tick={{ fontSize: 11, fill: colors.axis }} tickLine={false} axisLine={false} />
        <Tooltip content={<TrendTooltip colors={colors} />} />
        <Area
          type="monotone"
          dataKey="events"
          name="events"
          stroke={colors.events}
          strokeWidth={2}
          fill="url(#wafFillEvents)"
          animationDuration={600}
        />
        <Area
          type="monotone"
          dataKey="blocked"
          name="blocked"
          stroke={colors.blocked}
          strokeWidth={2}
          fill="url(#wafFillBlocked)"
          animationDuration={600}
        />
      </AreaChart>
    </ResponsiveContainer>
  )
})

/** 榜单空行(TOP 卡内紧凑空态) */
function TopEmpty() {
  return <p className="py-6 text-center text-xs text-slate-400">暂无数据</p>
}

/** 横向占比条:攻击类型 TOP 用 */
function TopBarRow({ name, count, max }: { name: string; count: number; max: number }) {
  const pct = max > 0 ? Math.max(4, Math.round((count / max) * 100)) : 0
  return (
    <div>
      <div className="flex items-baseline justify-between gap-2 text-xs">
        <span className="min-w-0 truncate text-slate-700" title={name}>
          {name}
        </span>
        <span className="tabular-nums text-slate-500">{count} 次</span>
      </div>
      <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-raised" aria-hidden>
        <div className="h-full rounded-full bg-blue-600" style={{ width: `${pct}%` }} />
      </div>
    </div>
  )
}

/** 键值行:来源 IP / 受攻击站点 TOP 用 */
function TopListRow({ label, count, mono }: { label: string; count: number; mono?: boolean }) {
  return (
    <li className="flex items-center justify-between gap-2 rounded-lg bg-raised px-3 py-2">
      <span className={cn('min-w-0 truncate text-xs text-slate-700', mono && 'font-mono')} title={label}>
        {label}
      </span>
      <span className="shrink-0 text-xs tabular-nums text-slate-500">{count} 次</span>
    </li>
  )
}

export function WafOverviewTab() {
  const { theme } = useTheme()
  const [days, setDays] = useState<7 | 30>(7)

  const statusQuery = useQuery({
    queryKey: wafQk.status,
    queryFn: wafApi.status,
    staleTime: 0,
    refetchInterval: 15_000,
  })
  const statsQuery = useQuery({
    queryKey: wafQk.stats(days),
    queryFn: () => wafApi.stats(days),
    // 切换 7/30 天保留上一档图表不闪空
    placeholderData: (prev) => prev,
    staleTime: 0,
    refetchInterval: 30_000,
  })

  const status = statusQuery.data
  const stats = statsQuery.data

  if (statusQuery.isPending) {
    return <SkeletonCards count={4} />
  }

  if (statusQuery.isError || !status) {
    return (
      <Card>
        <ErrorState
          message={`WAF 状态加载失败:${statusQuery.error instanceof Error ? statusQuery.error.message : '未知错误'}`}
          onRetry={() => void statusQuery.refetch()}
        />
      </Card>
    )
  }

  const topCategories = stats?.topCategories ?? []
  const topIps = stats?.topIps ?? []
  const topSites = stats?.topSites ?? []
  const maxCategory = topCategories.reduce((max, item) => Math.max(max, item.count), 0)

  return (
    <div className="space-y-4">
      {/* 引擎不可用引导卡(其余卡片正常展示,事件为空) */}
      {!status.available ? (
        <Card>
          <CardBody>
            <InfoStrip text="Nginx 尚未安装,WAF 内置规则不可用;请先在「站点」页安装 Nginx。" />
          </CardBody>
        </Card>
      ) : null}

      {/* 状态指标行 */}
      <div className="grid grid-cols-2 gap-3 sm:gap-4 xl:grid-cols-4">
        <StatCard
          label="WAF 引擎"
          value={status.available ? '可用' : '不可用'}
          valueClass={status.available ? 'text-ok-ink' : 'text-danger-ink'}
          sub={
            <span className="inline-flex items-center gap-1.5">
              <StatusDot tone={status.nginxRunning ? 'blue' : 'slate'} pulse={status.nginxRunning} />
              Nginx {status.nginxRunning ? '运行中' : '未运行'}
            </span>
          }
        />
        <StatCard label="防护站点数" value={String(status.activeSites)} sub="已开启站点级 WAF" />
        <StatCard label="今日攻击" value={String(stats?.today.events ?? 0)} sub={`仅检测 ${stats?.today.detected ?? 0} 条`} />
        <StatCard
          label="今日拦截"
          value={String(stats?.today.blocked ?? 0)}
          valueClass="text-danger-ink"
          sub={status.globalEnabled ? '全局防护已开启' : '全局防护已关闭'}
        />
      </div>

      {/* 趋势图 + 统计范围切换 */}
      <Card>
        <CardHeader
          title="攻击趋势"
          description={`近 ${days} 天`}
          actions={
            <div className="flex rounded-lg bg-raised p-0.5" role="group" aria-label="统计范围">
              {([7, 30] as const).map((value) => (
                <button
                  key={value}
                  type="button"
                  aria-pressed={days === value}
                  onClick={() => setDays(value)}
                  className={cn(
                    'rounded-md px-2.5 py-1 text-xs font-medium transition-colors',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                    days === value ? 'bg-blue-600 text-white' : 'text-slate-500 hover:text-slate-700',
                  )}
                >
                  近 {value} 天
                </button>
              ))}
            </div>
          }
        />
        <CardBody>
          {statsQuery.isPending ? (
            <Skeleton className="h-56 w-full" />
          ) : statsQuery.isError ? (
            <ErrorState
              message={`统计数据加载失败:${statsQuery.error instanceof Error ? statsQuery.error.message : '未知错误'}`}
              onRetry={() => void statsQuery.refetch()}
            />
          ) : stats && stats.series.length > 0 ? (
            <div className="h-56">
              <TrendsChart series={stats.series} theme={theme} />
            </div>
          ) : (
            <div className="flex h-56 items-center justify-center text-xs text-slate-400">暂无事件数据</div>
          )}
          <div className="mt-3 flex items-center gap-4 text-xs text-slate-500">
            <span className="inline-flex items-center gap-1.5">
              <span aria-hidden className="size-2 rounded-full" style={{ backgroundColor: CHART_COLORS[theme].events }} />
              事件总数
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span aria-hidden className="size-2 rounded-full" style={{ backgroundColor: CHART_COLORS[theme].blocked }} />
              拦截数
            </span>
          </div>
        </CardBody>
      </Card>

      {/* TOP 榜 ×3 */}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
        <Card>
          <CardHeader title="攻击类型 TOP5" description={`近 ${days} 天`} />
          <CardBody className="space-y-3">
            {topCategories.length > 0 ? (
              topCategories.map((item) => (
                <TopBarRow key={item.name} name={wafCategoryLabel(item.name)} count={item.count} max={maxCategory} />
              ))
            ) : (
              <TopEmpty />
            )}
          </CardBody>
        </Card>
        <Card>
          <CardHeader title="来源 IP TOP5" description={`近 ${days} 天`} />
          <CardBody>
            {topIps.length > 0 ? (
              <ul className="space-y-2">
                {topIps.map((item) => (
                  <TopListRow key={item.ip} label={item.ip} count={item.count} mono />
                ))}
              </ul>
            ) : (
              <TopEmpty />
            )}
          </CardBody>
        </Card>
        <Card>
          <CardHeader title="受攻击站点 TOP5" description={`近 ${days} 天`} />
          <CardBody>
            {topSites.length > 0 ? (
              <ul className="space-y-2">
                {topSites.map((item) => (
                  <TopListRow key={item.siteId} label={item.name} count={item.count} />
                ))}
              </ul>
            ) : (
              <TopEmpty />
            )}
          </CardBody>
        </Card>
      </div>
    </div>
  )
}
