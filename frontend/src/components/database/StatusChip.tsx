import { cn } from '../../lib/format'
import type { BadgeTone } from '../ui/Badge'

export interface StatusChipProps {
  label: string
  tone: BadgeTone
  pulse?: boolean
  /** 原生 title 提示(含状态文案,如「MySQL 运行中,点击管理」) */
  title?: string
  onClick: () => void
}

/**
 * 工具栏服务状态指示(与站点页 Nginx 指示同形态,见 TabServiceBar):
 * 炭灰底胶囊只显示「名称 + 状态圆点」(运行蓝 / 停止·检测中灰 / 异常红),
 * 版本、连接信息与管理入口全部收进点击后的弹窗,不摊在工具栏里。
 */
export function StatusChip({ label, tone, pulse = false, title, onClick }: StatusChipProps) {
  return (
    <button
      type="button"
      title={title}
      aria-label={title}
      onClick={onClick}
      className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-2 rounded-full bg-raised px-3.5 text-sm font-medium text-slate-700 transition duration-200 ease-out hover:bg-raised-hover hover:text-slate-900 active:scale-[0.98] active:bg-raised-active focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
    >
      {label}
      <span
        aria-hidden
        className={cn(
          'size-2 shrink-0 rounded-full',
          tone === 'blue' && 'bg-blue-500',
          tone === 'red' && 'bg-red-500',
          tone !== 'blue' && tone !== 'red' && 'bg-slate-400',
          pulse && 'motion-safe:animate-pulse',
        )}
      />
    </button>
  )
}
