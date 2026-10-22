/**
 * 任务弹窗全局入口:
 * - useTaskLog() 提供 openLog(taskId)(任务日志弹窗)与 openList()(任务列表弹窗)
 * - App 根部挂一次 <TaskLogProvider>,两个弹窗全局唯一实例,避免每页重复挂载
 * - 层级:列表弹窗 z-55 > 页面内 z-50 弹窗;日志弹窗 z-60 > 列表弹窗(行点击打开时置顶)
 */
import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react'
import { TaskLogModal } from './TaskLogModal'
import { TasksModal } from './TasksModal'

interface TaskLogContextValue {
  /** 打开任务日志弹窗(自动轮询直至终态) */
  openLog: (taskId: number) => void
  /** 打开任务列表弹窗(侧栏徽标 / 安装中入口) */
  openList: () => void
}

const TaskLogContext = createContext<TaskLogContextValue | null>(null)

export function TaskLogProvider({ children }: { children: ReactNode }) {
  const [logTaskId, setLogTaskId] = useState<number | null>(null)
  const [listOpen, setListOpen] = useState(false)

  const openLog = useCallback((taskId: number) => setLogTaskId(taskId), [])
  const openList = useCallback(() => setListOpen(true), [])
  const value = useMemo(() => ({ openLog, openList }), [openLog, openList])

  return (
    <TaskLogContext.Provider value={value}>
      {children}
      <div className="relative z-[55]">
        <TasksModal open={listOpen} onClose={() => setListOpen(false)} />
      </div>
      <div className="relative z-[60]">
        <TaskLogModal taskId={logTaskId} onClose={() => setLogTaskId(null)} />
      </div>
    </TaskLogContext.Provider>
  )
}

export function useTaskLog(): TaskLogContextValue {
  const ctx = useContext(TaskLogContext)
  if (!ctx) throw new Error('useTaskLog 必须在 <TaskLogProvider> 内使用')
  return ctx
}
