import { AlertCircle } from 'lucide-react'
import { Button } from './Button'

export interface ErrorStateProps {
  message?: string
  onRetry?: () => void
}

export function ErrorState({ message = '数据加载失败', onRetry }: ErrorStateProps) {
  return (
    <div className="flex flex-col items-center justify-center px-6 py-14 text-center" role="alert">
      <div className="flex size-12 items-center justify-center rounded-lg bg-red-500/10 text-danger-ink">
        <AlertCircle className="size-6" aria-hidden />
      </div>
      <p className="mt-4 text-sm font-medium text-slate-900">{message}</p>
      {onRetry ? (
        <div className="mt-5">
          <Button variant="secondary" size="sm" onClick={onRetry}>
            重试
          </Button>
        </div>
      ) : null}
    </div>
  )
}
