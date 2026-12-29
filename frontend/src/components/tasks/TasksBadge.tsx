/**
 * 侧栏头部任务徽标:
 * - 计数 = pending + queued + running 任务总数(各取 total,pageSize=1 轻量探测),4s 轮询
 * - >0 时 blue-600 数字徽标(99+ 封顶)+ 高亮图标;=0 灰色图标
 * - 点击打开任务列表弹窗(经 TaskLogContext 全局实例)
 */
import { useQuery } from '@tanstack/react-query'
import { ListTodo } from 'lucide-react'
import { api, qk } from '../../api/client'
import { cn } from '../../lib/format'
import { useTaskLog } from './TaskLogContext'

const POLL_MS = 4000

function useActiveCount(status: 'pending' | 'queued' | 'running') {
  const query = useQuery({
    queryKey: qk.tasks({ status, page: 1, pageSize: 1 }),
    queryFn: () => api.tasks({ status, page: 1, pageSize: 1 }),
    select: (page) => page.total,
    staleTime: 0,
    refetchInterval: POLL_MS,
  })
  return query.data ?? 0
}

export function TasksBadge() {
  const { openList } = useTaskLog()
  const count = useActiveCount('pending') + useActiveCount('queued') + useActiveCount('running')

  return (
    <button
      type="button"
      onClick={openList}
      title="任务列表"
      aria-label={count > 0 ? `任务列表,${count} 个进行中` : '任务列表'}
      className={cn(
        'lp-icon-btn ml-auto flex shrink-0 items-center gap-1 rounded-lg p-1.5 transition-colors',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white',
        count > 0
          ? 'text-on-chrome-accent hover:bg-white/10'
          : 'text-on-chrome-muted hover:bg-white/5 hover:text-on-chrome',
      )}
    >
      <ListTodo className="size-4" aria-hidden />
      {count > 0 ? (
        <span className="min-w-4 rounded-full bg-blue-600 px-1 text-center text-[10px] font-semibold leading-4 text-white">
          {count > 99 ? '99+' : count}
        </span>
      ) : null}
    </button>
  )
}
