import { Monitor, Smartphone } from 'lucide-react'
import { cn } from '../../lib/format'

/** 手机类 deviceType 关键词(App 端上报值不固定,按关键词兜底) */
const MOBILE_KEYWORDS = ['phone', 'smartphone', 'mobile', 'android', 'ios', 'app'] as const

/** 会话设备类型图标:手机类用 Smartphone,其余(含 web)用显示器 */
export function DeviceIcon({ deviceType, className }: { deviceType: string; className?: string }) {
  const type = deviceType.toLowerCase()
  const isMobile = MOBILE_KEYWORDS.some((k) => type.includes(k))
  const Icon = isMobile ? Smartphone : Monitor
  return (
    <span
      className={cn(
        'flex size-8 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-slate-500',
        className,
      )}
      aria-hidden
    >
      <Icon className="size-4" />
    </span>
  )
}
