import { useQueryClient } from '@tanstack/react-query'
import { Cable, RefreshCw, ServerCog } from 'lucide-react'
import { useCallback, useState } from 'react'
import { redisQk } from '../../../api/database-redis'
import { RedisStatsCards } from './StatsCards'
import { Button } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'

export interface RedisInfoDialogProps {
  open: boolean
  serverId: number
  onClose: () => void
  /** 打开连接信息抽屉(本机实例) */
  onOpenConnInfo: () => void
  /** 进入实例网格层(管理远程数据库) */
  onManageRemote?: () => void
}

/**
 * Redis 实例详情弹窗(工具栏名称+状态圆点胶囊点击进入):
 * 复用 RedisStatsCards 展示全部 INFO 指标(内部查询与 tab 层同用
 * redisQk.stats(serverId) 键,直接命中缓存不重复请求),附「刷新」「连接信息」「管理远程数据库」操作。
 */
export function RedisInfoDialog({ open, serverId, onClose, onOpenConnInfo, onManageRemote }: RedisInfoDialogProps) {
  const queryClient = useQueryClient()
  const [refreshing, setRefreshing] = useState(false)

  /** 失效 stats 查询触发重新拉取(与弹窗内 StatsCards / header chip 同 key) */
  const handleRefresh = useCallback(async () => {
    setRefreshing(true)
    try {
      await queryClient.invalidateQueries({ queryKey: redisQk.stats(serverId) })
    } finally {
      setRefreshing(false)
    }
  }, [queryClient, serverId])

  return (
    <Dialog
      open={open}
      title="Redis 实例"
      onClose={onClose}
      widthClassName="max-w-3xl"
    >
      <div className="space-y-4">
        <RedisStatsCards serverId={serverId} />
        <div className="flex flex-wrap gap-2 pt-3">
          <Button
            size="sm"
            variant="secondary"
            loading={refreshing}
            onClick={() => void handleRefresh()}
          >
            <RefreshCw className="size-3.5" />
            刷新
          </Button>
          {onManageRemote ? (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                onClose()
                onManageRemote()
              }}
            >
              <ServerCog className="size-3.5" />
              管理远程数据库
            </Button>
          ) : null}
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              onClose()
              onOpenConnInfo()
            }}
          >
            <Cable className="size-3.5" />
            连接信息
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
