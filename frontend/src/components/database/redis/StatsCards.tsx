import { useQuery } from '@tanstack/react-query'
import { memo, type ReactNode } from 'react'
import { redisApi, redisQk, type RedisStats } from '../../../api/database-redis'
import { Badge } from '../../ui/Badge'
import { Card } from '../../ui/Card'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { formatBytes, formatUptime } from '../../../lib/format'

export interface RedisStatsCardsProps {
  serverId: number
}

/** 单个指标小卡 */
const StatCard = memo(function StatCard({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Card className="p-4">
      <p className="text-xs text-slate-500">{label}</p>
      <div className="mt-1.5 min-w-0 break-all text-sm font-semibold text-slate-900">{children}</div>
    </Card>
  )
})

function statsGrid(stats: RedisStats) {
  return (
    <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 xl:grid-cols-4">
      <StatCard label="版本">
        <span className="font-mono text-xs">{stats.version || '—'}</span>
      </StatCard>
      <StatCard label="运行时长">{formatUptime(stats.uptimeSeconds)}</StatCard>
      <StatCard label="连接客户端">
        <span className="tabular-nums">{stats.connectedClients}</span>
      </StatCard>
      <StatCard label="已用内存">{formatBytes(stats.usedMemoryBytes)}</StatCard>
      <StatCard label="最大内存">
        {stats.maxMemoryBytes > 0 ? formatBytes(stats.maxMemoryBytes) : '未限制(0)'}
      </StatCard>
      <StatCard label="逐出策略">
        <span className="font-mono text-xs">{stats.maxMemoryPolicy || '—'}</span>
      </StatCard>
      <StatCard label="总键数">
        <span className="tabular-nums">{stats.totalKeys}</span>
      </StatCard>
      <StatCard label="AOF 持久化">
        <Badge tone={stats.aofEnabled ? 'blue' : 'slate'}>{stats.aofEnabled ? '已开启' : '未开启'}</Badge>
      </StatCard>
      <Card className="col-span-2 p-4 sm:col-span-3 xl:col-span-4">
        <p className="text-xs text-slate-500">各库键数(keysPerDb)</p>
        {stats.keysPerDb.length === 0 ? (
          <p className="mt-1.5 text-sm text-slate-400">—</p>
        ) : (
          <div className="mt-2 flex flex-wrap gap-1.5">
            {stats.keysPerDb.map((entry) => (
              <Badge key={entry.db} tone={entry.keys > 0 ? 'blue' : 'slate'}>
                db{entry.db} · {entry.keys}
              </Badge>
            ))}
          </div>
        )}
      </Card>
    </div>
  )
}

/** 详情区块一:INFO 指标卡组(版本 / 运行时长 / 连接数 / 内存 / 策略 / 键数 / AOF / keysPerDb) */
export function RedisStatsCards({ serverId }: RedisStatsCardsProps) {
  const statsQuery = useQuery({
    queryKey: redisQk.stats(serverId),
    queryFn: () => redisApi.stats(serverId),
    // INFO 指标为实时数据,打开即后台刷新
    staleTime: 0,
  })

  if (statsQuery.isPending) {
    return (
      <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 xl:grid-cols-4">
        {Array.from({ length: 8 }, (_, i) => (
          <Card key={i} className="p-4">
            <Skeleton className="h-3.5 w-16" />
            <Skeleton className="mt-3 h-5 w-24" />
          </Card>
        ))}
      </div>
    )
  }
  if (statsQuery.isError) {
    return (
      <Card>
        <ErrorState
          message={`实例指标加载失败:${statsQuery.error instanceof Error ? statsQuery.error.message : '未知错误'}`}
          onRetry={() => void statsQuery.refetch()}
        />
      </Card>
    )
  }
  return statsGrid(statsQuery.data)
}
