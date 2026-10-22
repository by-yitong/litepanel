import type { ReactNode } from 'react'
import { cn } from '../../lib/format'

export type BadgeTone = 'blue' | 'emerald' | 'red' | 'slate' | 'cyan'

const toneClasses: Record<BadgeTone, string> = {
  blue: 'bg-blue-500/15 text-accent-ink-hi',
  emerald: 'bg-emerald-500/15 text-ok-ink',
  red: 'bg-red-500/15 text-danger-ink',
  slate: 'bg-slate-400/15 text-slate-400',
  cyan: 'bg-cyan-500/15 text-info-ink',
}

export function Badge({ tone = 'slate', className, children }: { tone?: BadgeTone; className?: string; children: ReactNode }) {
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 whitespace-nowrap rounded-full px-2 py-0.5 text-xs font-medium',
        toneClasses[tone],
        className,
      )}
    >
      {children}
    </span>
  )
}

/** 状态圆点(带轻微呼吸动画,静态色语义) */
export function StatusDot({ tone, pulse = false }: { tone: BadgeTone; pulse?: boolean }) {
  const dotColor: Record<BadgeTone, string> = {
    blue: 'bg-blue-500',
    emerald: 'bg-emerald-500',
    red: 'bg-red-500',
    slate: 'bg-slate-400',
    cyan: 'bg-cyan-500',
  }
  return (
    <span
      aria-hidden
      className={cn('size-1.5 rounded-full', dotColor[tone], pulse && 'motion-safe:animate-pulse')}
    />
  )
}
