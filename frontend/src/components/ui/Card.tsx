import type { ReactNode } from 'react'
import { cn } from '../../lib/format'

/** 仪表盘卡片:圆角 + 浅阴影,悬停轻微上浮(见 index.css .lp-card) */
export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <section className={cn('lp-card rounded-xl bg-surface shadow-xs', className)}>
      {children}
    </section>
  )
}

export function CardHeader({
  title,
  description,
  actions,
  className,
}: {
  title: ReactNode
  description?: ReactNode
  actions?: ReactNode
  className?: string
}) {
  return (
    <div className={cn('flex flex-wrap items-center justify-between gap-3 px-5 py-4', className)}>
      <div className="min-w-0">
        <h2 className="text-sm font-semibold text-slate-900">{title}</h2>
        {description ? <p className="mt-0.5 text-xs text-slate-500">{description}</p> : null}
      </div>
      {actions ? <div className="flex flex-wrap items-center justify-end gap-2">{actions}</div> : null}
    </div>
  )
}

export function CardBody({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn('px-5 py-4', className)}>{children}</div>
}
