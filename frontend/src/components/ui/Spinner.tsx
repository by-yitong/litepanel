import { Loader2 } from 'lucide-react'
import { cn } from '../../lib/format'

export function Spinner({ className, label = '加载中' }: { className?: string; label?: string }) {
  return (
    <span role="status" aria-label={label} className="inline-flex items-center gap-2 text-slate-500">
      <Loader2 className={cn('size-5 animate-spin', className)} aria-hidden />
    </span>
  )
}
