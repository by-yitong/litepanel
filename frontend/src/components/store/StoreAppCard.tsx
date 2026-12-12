import { BookOpen, Globe } from 'lucide-react'
import { memo, type MouseEvent } from 'react'
import { Link } from 'react-router-dom'
import type { StoreAppSummary } from '../../api/store'
import { cn } from '../../lib/format'
import { Badge } from '../ui/Badge'
import { Button, IconLink } from '../ui/Button'
import { Card } from '../ui/Card'
import { categoryMeta } from './category'
import { GithubMarkIcon } from './GithubMarkIcon'
import { StoreAppLogo } from './StoreAppLogo'

/** 链接点击不冒泡:卡片后续若整体可点击,也不应被链接触发 */
function stopPropagation(e: MouseEvent) {
  e.stopPropagation()
}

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
        <StoreAppLogo
          key={app.logo}
          logo={app.logo}
          className="size-10"
          fallback={
            <span className={cn('flex size-10 shrink-0 items-center justify-center rounded-lg', meta.chip)}>
              <Icon className="size-5" aria-hidden />
            </span>
          }
        />
        <div className="min-w-0 flex-1">
          <div className="flex items-start justify-between gap-2">
            <h3 className="truncate text-sm font-semibold text-slate-900">{app.name}</h3>
            {installedCount > 0 ? <Badge tone="blue">已装 {installedCount}</Badge> : null}
          </div>
          <p className="mt-0.5 truncate text-xs text-slate-500" title={app.description}>
            {app.description}
          </p>
          <p className="mt-0.5 text-[11px] text-slate-400">{app.category}</p>
        </div>
      </div>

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
        <div className="flex shrink-0 items-center gap-1">
          {app.website ? (
            <IconLink href={app.website} label="访问官网" className="size-7" onClick={stopPropagation}>
              <Globe className="size-3.5" aria-hidden />
            </IconLink>
          ) : null}
          {app.document ? (
            <IconLink href={app.document} label="查看文档" className="size-7" onClick={stopPropagation}>
              <BookOpen className="size-3.5" aria-hidden />
            </IconLink>
          ) : null}
          {app.github ? (
            <IconLink href={app.github} label="开源仓库" className="size-7" onClick={stopPropagation}>
              <GithubMarkIcon className="size-3.5" />
            </IconLink>
          ) : null}
          <Button variant="primary" size="sm" onClick={() => onInstall(app)}>
            安装
          </Button>
        </div>
      </div>
    </Card>
  )
}

export const StoreAppCard = memo(StoreAppCardImpl)
