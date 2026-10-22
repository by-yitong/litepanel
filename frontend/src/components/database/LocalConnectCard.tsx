import { PlugZap, Radar } from 'lucide-react'
import { memo } from 'react'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'

export interface LocalConnectCardProps {
  /** 引擎展示名(MySQL / PostgreSQL / Redis) */
  engineLabel: string
  onConnect: () => void
}

/**
 * 「检测到本机服务 · 未接入」提示卡:列表顶部条件渲染(仅 admin、
 * 该类型无 local 记录且探测到本机端口开放)。纯展示组件,memo +
 * 稳定回调,避免列表刷新引发重渲染。
 */
export const LocalConnectCard = memo(function LocalConnectCard({
  engineLabel,
  onConnect,
}: LocalConnectCardProps) {
  return (
    <Card className="flex flex-wrap items-center justify-between gap-3 p-4">
      <div className="flex min-w-0 items-center gap-3">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-blue-500/10 text-accent-ink">
          <Radar className="size-4.5" aria-hidden />
        </span>
        <div className="min-w-0">
          <p className="text-sm font-medium text-slate-900">检测到本机 {engineLabel} · 未接入</p>
          <p className="mt-0.5 text-xs text-slate-500">服务运行中,一键接入后即可管理</p>
        </div>
      </div>
      <Button variant="primary" className="shrink-0" onClick={onConnect}>
        <PlugZap className="size-4" />
        接入
      </Button>
    </Card>
  )
})
