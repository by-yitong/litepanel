import { useQuery } from '@tanstack/react-query'
import { redisApi, redisQk, type RedisKeyDetail, type RedisKeyType } from '../../../api/database-redis'
import { Badge } from '../../ui/Badge'
import { Drawer } from '../../ui/Drawer'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton } from '../../ui/Skeleton'
import { formatTtl } from './ttl'

export const redisKeyTypeMeta: Record<RedisKeyType, { label: string; tone: 'blue' | 'cyan' | 'slate' }> = {
  string: { label: 'string', tone: 'blue' },
  hash: { label: 'hash', tone: 'cyan' },
  list: { label: 'list', tone: 'slate' },
  set: { label: 'set', tone: 'cyan' },
  zset: { label: 'zset', tone: 'slate' },
}

/** value 随 key 类型变化:string 原样,其余结构化为可读文本 */
function formatValue(value: unknown): string {
  if (typeof value === 'string') return value
  try {
    return JSON.stringify(value, null, 2)
  } catch {
    return String(value)
  }
}

function KeyDetailBody({ serverId, name }: { serverId: number; name: string }) {
  const detailQuery = useQuery({
    queryKey: redisQk.key(serverId, name),
    queryFn: () => redisApi.getKey(serverId, name),
  })

  if (detailQuery.isPending) {
    return (
      <div className="space-y-3">
        <Skeleton className="h-8 w-full" />
        <Skeleton className="h-64 w-full" />
      </div>
    )
  }
  if (detailQuery.isError) {
    return (
      <ErrorState
        message={`键值加载失败:${detailQuery.error instanceof Error ? detailQuery.error.message : '未知错误'}`}
        onRetry={() => void detailQuery.refetch()}
      />
    )
  }

  const detail: RedisKeyDetail = detailQuery.data
  const typeMeta = redisKeyTypeMeta[detail.type] ?? { label: detail.type, tone: 'slate' as const }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <Badge tone="slate">{typeMeta.label}</Badge>
        <Badge tone={detail.ttlSeconds < 0 ? 'slate' : 'blue'}>{formatTtl(detail.ttlSeconds)}</Badge>
        <span className="break-all font-mono text-xs text-slate-500" title={detail.name}>
          {detail.name}
        </span>
      </div>
      <pre className="lp-scroll max-h-[60vh] overflow-auto whitespace-pre-wrap break-words rounded-lg bg-slate-50 px-4 py-3 font-mono text-xs leading-relaxed text-slate-700">
        {formatValue(detail.value)}
      </pre>
    </div>
  )
}

export interface RedisKeyDetailDrawerProps {
  serverId: number
  name: string
  onClose: () => void
}

/** 键值查看抽屉(按需挂载:仅存在查看目标时渲染) */
export function RedisKeyDetailDrawer({ serverId, name, onClose }: RedisKeyDetailDrawerProps) {
  return (
    <Drawer open title={`键值 · ${name}`} description="value 按键类型展示,string 原样、结构化数据转 JSON" onClose={onClose}>
      <KeyDetailBody serverId={serverId} name={name} />
    </Drawer>
  )
}
