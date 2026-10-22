import { memo } from 'react'
import { Link } from 'react-router-dom'
import type { StoreAppSummary } from '../../api/store'
import { cn } from '../../lib/format'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { categoryMeta } from './category'

export interface StoreAppCardProps {
  app: StoreAppSummary
  onInstall: (app: StoreAppSummary) => void
}

/** 目录应用卡片:memo 隔离,搜索/过滤输入时避免整网格重渲染 */
function StoreAppCardImpl({ app, onInstall }: StoreAppCardProps) {
  const meta = categoryMeta(app.category)
  const Icon = meta.icon
  const installedCount = app.installed.length

  return (
    <Card className="flex flex-col p-5">
      <div className="flex items-start gap-3">
        <span className={cn('flex size-10 shrink-0 items-center justify-center rounded-lg', meta.chip)}>
          <Icon className="size-5" aria-hidden />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex items-start justify-between gap-2">
            <h3 className="truncate text-sm font-semibold text-slate-900">{app.name}</h3>
            {installedCount > 0 ? <Badge tone="blue">已装 {installedCount}</Badge> : null}
          </div>
          <p className="mt-0.5 text-xs text-slate-500">{app.category}</p>
        </div>
      </div>

      <p className="mt-3 line-clamp-2 min-h-8 text-xs leading-relaxed text-slate-500">{app.description}</p>

      {installedCount > 0 ? (
        <ul className="mt-3 space-y-1">
          {app.installed.map((instance) => (
            <li key={instance.appId}>
              <Link
                to={`/apps/${instance.appId}`}
                title={`查看应用 ${instance.name}`}
                className="inline-flex min-w-0 max-w-full items-baseline gap-1.5 rounded text-xs font-medium text-accent-ink transition-colors hover:text-accent-ink-hi focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
              >
                <span className="truncate">{instance.name}</span>
                <span className="shrink-0 font-normal text-slate-400">{instance.version}</span>
              </Link>
            </li>
          ))}
        </ul>
      ) : null}

      <div className="mt-4 flex items-center justify-between gap-2 pt-3">
        <span
          className="min-w-0 truncate font-mono text-xs text-slate-400"
          title={`可用版本:${app.versions.join(' / ')}`}
        >
          {app.versions.join(' / ')}
        </span>
        <Button variant="primary" size="sm" className="shrink-0" onClick={() => onInstall(app)}>
          安装
        </Button>
      </div>
    </Card>
  )
}

export const StoreAppCard = memo(StoreAppCardImpl)
