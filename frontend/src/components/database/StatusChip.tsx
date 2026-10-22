import { StatusDot, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'

export interface StatusChipProps {
  label: string
  /** 版本号;空则不渲染版本 span */
  version?: string
  tone: BadgeTone
  pulse?: boolean
  /** 原生 title 提示 */
  title?: string
  onClick: () => void
}

/**
 * header 右侧服务状态 chip(样式照抄 SitesPage 的 Caddy 按钮):
 * 状态点 + 服务名 + mono 版本号,点击打开对应服务详情弹窗。
 */
export function StatusChip({ label, version, tone, pulse = false, title, onClick }: StatusChipProps) {
  return (
    <Button variant="secondary" title={title} onClick={onClick}>
      <StatusDot tone={tone} pulse={pulse} />
      {label}
      {version ? <span className="font-mono text-xs text-slate-500">{version}</span> : null}
    </Button>
  )
}
