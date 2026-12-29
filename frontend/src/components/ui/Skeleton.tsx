import { cn } from '../../lib/format'

/** 骨架占位块 */
export function Skeleton({ className }: { className?: string }) {
  return <div className={cn('motion-safe:animate-pulse rounded-lg bg-skeleton', className)} aria-hidden />
}

/** 页面级骨架:指标卡网格 */
export function SkeletonCards({ count = 4 }: { count?: number }) {
  return (
    <div className="grid grid-cols-2 gap-3 sm:gap-4 xl:grid-cols-4">
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="rounded-xl bg-surface p-4 shadow-xs sm:p-5">
          <Skeleton className="h-4 w-20" />
          <Skeleton className="mt-4 h-8 w-28" />
          <Skeleton className="mt-4 h-3 w-full" />
        </div>
      ))}
    </div>
  )
}

export function SkeletonRows({ rows = 5 }: { rows?: number }) {
  return (
    <div className="space-y-3 p-5">
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="h-10 w-full" />
      ))}
    </div>
  )
}
