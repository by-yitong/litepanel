/**
 * 功能页 11:网站日志(设计文档第一节表格)。
 * 两个页签:访问日志(GET /sites/:id/logs,SSE)、PHP 错误日志(仅 type=php 显示页签);
 * 复用 LogViewer(mode="sse")。查看类页面,无 manage 权限也可用(需 view)。
 */
import { AlertTriangle, ScrollText } from 'lucide-react'
import { useState } from 'react'
import { api } from '../../../api/client'
import { LogViewer } from '../../LogViewer'
import { effectiveSiteType } from '../site-meta'
import { cn } from '../../../lib/format'
import { PaneSection } from './common'
import type { PaneProps } from './types'

type LogTab = 'access' | 'php'

const TAIL = 200

export function LogsPane({ site }: PaneProps) {
  const isPhpSite = effectiveSiteType(site) === 'php'
  const [tab, setTab] = useState<LogTab>('access')

  return (
    <PaneSection
      title="网站日志"
      description={`实时日志流,初始加载最近 ${TAIL} 行;可暂停跟随`}
    >
      <div className="space-y-3">
        {isPhpSite ? (
          <div className="flex items-center gap-1.5" role="tablist" aria-label="日志类型">
            {(
              [
                { value: 'access' as const, label: '访问日志', icon: ScrollText },
                { value: 'php' as const, label: 'PHP 错误', icon: AlertTriangle },
              ]
            ).map(({ value, label, icon: Icon }) => {
              const active = value === tab
              return (
                <button
                  key={value}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setTab(value)}
                  className={cn(
                    'inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                    active ? 'bg-blue-600 text-white' : 'bg-raised text-slate-600 hover:text-slate-800',
                  )}
                >
                  <Icon className="size-3.5" aria-hidden />
                  {label}
                </button>
              )
            })}
          </div>
        ) : null}

        {/* 切换页签即重挂载,断开旧 SSE 连接 */}
        <LogViewer
          key={tab}
          mode="sse"
          url={tab === 'php' ? api.sitePHPLogsUrl(site.id, TAIL) : api.siteLogsUrl(site.id, TAIL)}
          heightClass="h-[48vh]"
        />
      </div>
    </PaneSection>
  )
}

export default LogsPane
