/** 计划任务 API 封装(契约:docs/api/cron.md,已冻结) */
import { apiRequest } from './client'
import type { Task } from './types'

export type CronJobType = 'shell' | 'url'

/** 上次执行状态:running | success | failed;从未执行过为空串 */
export type CronLastStatus = 'running' | 'success' | 'failed' | ''

export interface CronJob {
  id: number
  name: string
  /** 5 字段 cron 表达式(分 时 日 月 周) */
  spec: string
  type: CronJobType
  /** shell 脚本内容或 URL */
  command: string
  enabled: boolean
  lastRunAt: string | null
  lastStatus: CronLastStatus
  lastTaskId: number | null
  createdAt: string
  updatedAt: string
  /** 服务端计算的下一次触发时间;禁用时为 null */
  nextRunAt: string | null
}

export interface CronSavePayload {
  name: string
  spec: string
  type: CronJobType
  command: string
  enabled: boolean
}

/** 校验接口:非法时 HTTP 仍为 200,valid=false 且 nextRuns 为空 */
export interface CronValidateResult {
  valid: boolean
  error?: string
  nextRuns: string[]
}

/** 查询键工厂:['crons'] 前缀可整树失效(列表 + 各任务执行历史) */
export const cronsQk = {
  list: ['crons'] as const,
  runs: (id: number) => ['crons', id, 'runs'] as const,
}

export const cronApi = {
  list: () => apiRequest<CronJob[]>('/crons'),
  create: (payload: CronSavePayload) =>
    apiRequest<CronJob>('/crons', { method: 'POST', body: JSON.stringify(payload) }),
  update: (id: number, payload: CronSavePayload) =>
    apiRequest<CronJob>(`/crons/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  remove: (id: number) => apiRequest<{ ok: boolean }>(`/crons/${id}`, { method: 'DELETE' }),
  /** 立即执行一次,返回 { taskId };上次执行未结束时后端返回 400 */
  run: (id: number) => apiRequest<{ taskId: number }>(`/crons/${id}/run`, { method: 'POST' }),
  setEnabled: (id: number, enabled: boolean) =>
    apiRequest<CronJob>(`/crons/${id}/enabled`, { method: 'POST', body: JSON.stringify({ enabled }) }),
  /** 最近 20 条执行记录(Task 实体,id 倒序) */
  listRuns: (id: number) => apiRequest<Task[]>(`/crons/${id}/runs`),
  validateSpec: (spec: string) =>
    apiRequest<CronValidateResult>('/crons/validate', { method: 'POST', body: JSON.stringify({ spec }) }),
}
