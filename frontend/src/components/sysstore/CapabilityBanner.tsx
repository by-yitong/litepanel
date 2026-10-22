import { AlertTriangle, Info } from 'lucide-react'
import type { SysStoreCapability } from '../../api/sysstore'
import { cn } from '../../lib/format'
import { Button } from '../ui/Button'

export interface CapabilityBannerProps {
  capability: SysStoreCapability | undefined
  isPending: boolean
  isError: boolean
  error: unknown
  onRetry: () => void
}

/** 能力横幅文案 + 附加 warning 明细 */
function BannerBody({ title, detail }: { title: string; detail: string }) {
  return (
    <div className="min-w-0">
      <p className="text-xs font-medium leading-relaxed">{title}</p>
      {detail ? <p className="mt-0.5 text-[11px] leading-relaxed opacity-80">{detail}</p> : null}
    </div>
  )
}

/**
 * 系统软件能力横幅:
 * - 检测失败 → 警示 + 重试;无包管理器 / 无提权 → 警示(目录仍可浏览,安装按钮置灰)
 * - 正常 → 中性信息(包管理器 + 权限)
 */
export function CapabilityBanner({ capability, isPending, isError, error, onRetry }: CapabilityBannerProps) {
  if (isPending) return null

  if (isError) {
    return (
      <div
        role="alert"
        className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-red-500/10 px-4 py-3 text-danger-ink"
      >
        <div className="flex min-w-0 items-start gap-2.5">
          <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden />
          <BannerBody
            title="系统能力检测失败,暂无法安装系统软件"
            detail={error instanceof Error ? error.message : '未知错误'}
          />
        </div>
        <Button variant="secondary" size="sm" className="shrink-0" onClick={onRetry}>
          重试
        </Button>
      </div>
    )
  }

  if (!capability) return null

  const detail = capability.warning

  if (capability.pm === 'none') {
    return (
      <div
        role="alert"
        className="flex items-start gap-2.5 rounded-lg bg-red-500/10 px-4 py-3 text-danger-ink"
      >
        <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden />
        <BannerBody title="未检测到受支持的包管理器(dnf/yum/apt),无法安装系统软件" detail={detail} />
      </div>
    )
  }

  if (!capability.privileged) {
    return (
      <div
        role="alert"
        className="flex items-start gap-2.5 rounded-lg bg-red-500/10 px-4 py-3 text-danger-ink"
      >
        <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden />
        <BannerBody
          title="系统软件安装需要 root 权限或免密 sudo,当前面板进程不满足,安装/卸载会失败"
          detail={detail}
        />
      </div>
    )
  }

  return (
    <div className={cn('flex items-center gap-2.5 rounded-lg bg-blue-500/10 px-4 py-3 text-accent-ink-hi')}>
      <Info className="size-4 shrink-0" aria-hidden />
      <p className="min-w-0 text-xs font-medium leading-relaxed">
        包管理器:{capability.pm} · 已具备安装权限
      </p>
    </div>
  )
}
