/**
 * PHP 管理弹窗 · 日志 tab:主日志(error_log)/ 慢日志(慢于 3s 的请求)分段切换。
 * 复用 LogViewer(mode="sse",tail 200 + 暂停/继续跟随),phpFpmLogsUrl 需带版本(version)
 * 与类型(type);切换即重挂载(key),断开旧 SSE 连接,不残留轮询。
 */
import { useState } from 'react'
import { api } from '../../api/client'
import type { PhpFpmLogType } from '../../api/types'
import { LogViewer } from '../../components/LogViewer'
import { cn } from '../../lib/format'

const TAIL = 200

const LOG_SEGMENTS: ReadonlyArray<{ value: PhpFpmLogType; label: string }> = [
  { value: 'main', label: '主日志' },
  { value: 'slow', label: '慢日志' },
]

export interface LogsTabProps {
  /** 实例版本(minor,如 "8.2";由 runtime.version 前两段得出) */
  version: string
}

export function LogsTab({ version }: LogsTabProps) {
  const [type, setType] = useState<PhpFpmLogType>('main')

  return (
    <section className="space-y-3">
      <div className="flex items-center gap-1.5" role="tablist" aria-label="日志类型">
        {LOG_SEGMENTS.map(({ value, label }) => {
          const active = value === type
          return (
            <button
              key={value}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setType(value)}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors',
                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                active ? 'bg-blue-600 text-white' : 'bg-raised text-slate-600 hover:text-slate-800',
              )}
            >
              {label}
            </button>
          )
        })}
      </div>
      <LogViewer
        key={type}
        mode="sse"
        url={api.phpFpmLogsUrl(version, TAIL, 1, type)}
        heightClass="h-[46vh]"
      />
      <p className="text-xs text-slate-400">
        {type === 'main'
          ? `PHP ${version} 主日志为 php-fpm error_log 输出,展示最近 ${TAIL} 行`
          : `PHP ${version} 慢日志记录执行超过 3 秒的请求(需配置 request_slowlog_timeout),展示最近 ${TAIL} 行`}
      </p>
    </section>
  )
}
