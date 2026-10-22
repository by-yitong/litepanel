/**
 * 进程管理 API(admin-only):契约见任务卡(已冻结)。
 * list 返回全量进程(按 cpuPercent 降序);kill 向指定 pid 发送终止信号。
 */
import { apiRequest } from './client'

/** running/sleeping/stop/zombie/idle/wait/dead/unknown */
export type ProcessStatus =
  | 'running'
  | 'sleeping'
  | 'stop'
  | 'zombie'
  | 'idle'
  | 'wait'
  | 'dead'
  | 'unknown'

export interface ProcessInfo {
  pid: number
  ppid: number
  name: string
  /** 属主;解析失败为 uid 数字串 */
  user: string
  status: ProcessStatus
  cpuPercent: number
  memPercent: number
  /** RSS 字节 */
  memory: number
  threads: number
  /** RFC3339;失败为空串 */
  startTime: string
  /** cmdline 空格连接;内核线程/僵尸时等于 name */
  command: string
}

/** term=SIGTERM 优雅终止(默认);kill=SIGKILL 强制杀死 */
export type KillSignal = 'term' | 'kill'

/** 查询键工厂(独立于 client.ts 的 qk,不改动既有文件) */
export const processesQk = {
  list: ['processes'] as const,
}

export const processesApi = {
  list: () => apiRequest<ProcessInfo[]>('/processes'),
  kill: (pid: number, signal: KillSignal) =>
    apiRequest<null>(`/processes/${pid}/kill`, {
      method: 'POST',
      body: JSON.stringify({ signal }),
    }),
}
