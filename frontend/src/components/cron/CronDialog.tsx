/**
 * 计划任务新建/编辑对话框:
 * - name / spec(+ 失焦或点「校验」时 POST /crons/validate,预览接下来 3 次运行)
 * - 类型单选:shell(多行脚本)/ url(GET 地址)
 * - enabled 开关
 */
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { BadgeCheck, CheckCircle2, Globe, Terminal, XCircle } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import type { CronJob, CronJobType, CronValidateResult } from '../../api/cron'
import { cronApi } from '../../api/cron'
import type { CronSavePayload } from '../../api/cron'
import { cn, formatDateTime } from '../../lib/format'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { TextField } from '../ui/Field'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/Toast'

export interface CronDialogProps {
  open: boolean
  /** 编辑目标;null 表示新建 */
  job: CronJob | null
  onClose: () => void
}

interface CronFormState {
  name: string
  spec: string
  type: CronJobType
  command: string
  enabled: boolean
}

const emptyForm: CronFormState = {
  name: '',
  spec: '',
  type: 'shell',
  command: '',
  enabled: true,
}

const TYPE_OPTIONS: Array<{ key: CronJobType; label: string; hint: string }> = [
  { key: 'shell', label: 'Shell 脚本', hint: '脚本写入临时文件后以 bash 执行' },
  { key: 'url', label: 'URL 请求', hint: '发起 GET 请求,超时 30 秒' },
]

/** 校验结果内联展示:合法 → 接下来 3 次运行;非法 → 后端错误信息 */
function SpecCheckResult({ result, error }: { result: CronValidateResult | null; error: string | null }) {
  if (error) {
    return (
      <div
        role="alert"
        className="mt-2 flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink"
      >
        <XCircle className="mt-0.5 size-3.5 shrink-0 text-danger-ink" aria-hidden />
        <p>校验失败:{error}</p>
      </div>
    )
  }
  if (!result) return null

  if (!result.valid) {
    return (
      <div
        role="alert"
        className="mt-2 flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink"
      >
        <XCircle className="mt-0.5 size-3.5 shrink-0 text-danger-ink" aria-hidden />
        <p>{result.error || '表达式无法解析'}</p>
      </div>
    )
  }

  return (
    <div className="mt-2 rounded-lg bg-emerald-500/10 px-3 py-2 text-xs text-ok-ink">
      <p className="flex items-center gap-1.5 font-medium">
        <CheckCircle2 className="size-3.5 shrink-0 text-ok-ink" aria-hidden />
        表达式有效
      </p>
      {result.nextRuns.length > 0 ? (
        <ul className="mt-1.5 space-y-0.5 pl-5">
          {result.nextRuns.map((time) => (
            <li key={time} className="font-mono">
              {formatDateTime(time)}
            </li>
          ))}
        </ul>
      ) : (
        <p className="mt-1 pl-5">注意:表达式可解析,但近期不存在可达的触发时间(如 2 月 30 日)</p>
      )}
    </div>
  )
}

export function CronDialog({ open, job, onClose }: CronDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [form, setForm] = useState<CronFormState>(emptyForm)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [checking, setChecking] = useState(false)
  const [checkResult, setCheckResult] = useState<CronValidateResult | null>(null)
  const [checkError, setCheckError] = useState<string | null>(null)

  // 打开时重置 / 预填
  useEffect(() => {
    if (!open) return
    setForm(
      job
        ? { name: job.name, spec: job.spec, type: job.type, command: job.command, enabled: job.enabled }
        : emptyForm,
    )
    setErrors({})
    setCheckResult(null)
    setCheckError(null)
  }, [open, job])

  // spec 变化后,旧校验结果不再有效
  useEffect(() => {
    setCheckResult(null)
    setCheckError(null)
  }, [form.spec])

  const checkSpec = useCallback(async () => {
    const spec = form.spec.trim()
    if (!spec) return
    setChecking(true)
    setCheckError(null)
    try {
      setCheckResult(await cronApi.validateSpec(spec))
    } catch (err) {
      setCheckResult(null)
      setCheckError(err instanceof Error ? err.message : '未知错误')
    } finally {
      setChecking(false)
    }
  }, [form.spec])

  const saveMutation = useMutation({
    mutationFn: (payload: CronSavePayload) =>
      job ? cronApi.update(job.id, payload) : cronApi.create(payload),
    onSuccess: () => {
      // 弹窗关闭 + 列表刷新即反馈,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: ['crons'] })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '提交失败,请重试', 'error'),
  })

  const validate = (): boolean => {
    const next: Record<string, string> = {}
    if (!form.name.trim()) next.name = '请输入任务名称'
    if (!form.spec.trim()) next.spec = '请输入 cron 表达式'
    if (!form.command.trim()) {
      next.command = form.type === 'shell' ? '请输入脚本内容' : '请输入请求地址'
    }
    setErrors(next)
    return Object.keys(next).length === 0
  }

  const submit = () => {
    if (!validate()) return
    saveMutation.mutate({
      name: form.name.trim(),
      spec: form.spec.trim(),
      type: form.type,
      command: form.command,
      enabled: form.enabled,
    })
  }

  const onTypeChange = (type: CronJobType) => {
    // shell 与 url 的 command 语义不同,切换时清空避免误提交
    setForm((prev) => (prev.type === type ? prev : { ...prev, type, command: '' }))
    setErrors((prev) => ({ ...prev, command: '' }))
  }

  return (
    <Dialog
      open={open}
      title={job ? `编辑计划任务 · ${job.name}` : '新建计划任务'}
      description={job ? '保存后调度立即生效' : '按 cron 表达式定时执行脚本或 URL 请求'}
      onClose={onClose}
      widthClassName="max-w-xl"
    >
      <div className="space-y-4">
        <TextField
          label="任务名称"
          name="cron-name"
          placeholder="如:每日备份"
          value={form.name}
          error={errors.name}
          onChange={(e) => setForm((prev) => ({ ...prev, name: e.target.value }))}
        />

        {/* cron 表达式 + 校验 */}
        <div>
          <label htmlFor="cron-spec" className="lp-label">
            cron 表达式
          </label>
          <div className="flex gap-2">
            <input
              id="cron-spec"
              className="lp-input min-w-0 flex-1 font-mono text-xs"
              spellCheck={false}
              placeholder="*/10 * * * *"
              value={form.spec}
              aria-invalid={errors.spec ? 'true' : undefined}
              onChange={(e) => setForm((prev) => ({ ...prev, spec: e.target.value }))}
              onBlur={() => void checkSpec()}
            />
            <Button
              className="shrink-0"
              loading={checking}
              disabled={!form.spec.trim()}
              onClick={() => void checkSpec()}
            >
              <BadgeCheck className="size-3.5" />
              校验
            </Button>
          </div>
          {errors.spec ? (
            <p className="lp-error-text">{errors.spec}</p>
          ) : (
            <p className="mt-1.5 text-xs text-slate-400">5 字段依次为:分 时 日 月 周;输入框失焦时自动校验</p>
          )}
          <SpecCheckResult result={checkResult} error={checkError} />
        </div>

        {/* 类型单选 */}
        <div role="group" aria-label="任务类型" className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          {TYPE_OPTIONS.map(({ key, label, hint }) => (
            <button
              key={key}
              type="button"
              onClick={() => onTypeChange(key)}
              aria-pressed={form.type === key}
              className={cn(
                'flex items-start gap-2.5 rounded-lg px-3 py-2.5 text-left transition-colors',
                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                form.type === key
                  ? ' bg-blue-500/15'
                  : 'hover:bg-slate-50',
              )}
            >
              {key === 'shell' ? (
                <Terminal
                  className={cn('mt-0.5 size-4 shrink-0', form.type === key ? 'text-accent-ink-hi' : 'text-slate-500')}
                  aria-hidden
                />
              ) : (
                <Globe
                  className={cn('mt-0.5 size-4 shrink-0', form.type === key ? 'text-accent-ink-hi' : 'text-slate-500')}
                  aria-hidden
                />
              )}
              <span className="min-w-0">
                <span
                  className={cn(
                    'block text-sm font-medium',
                    form.type === key ? 'text-accent-ink-hi' : 'text-slate-700',
                  )}
                >
                  {label}
                </span>
                <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
              </span>
            </button>
          ))}
        </div>

        {/* command:shell → 多行脚本;url → 地址输入 */}
        {form.type === 'shell' ? (
          <div>
            <label htmlFor="cron-command" className="lp-label">
              脚本内容
            </label>
            <textarea
              id="cron-command"
              className="lp-input min-h-36 resize-y font-mono text-xs"
              rows={6}
              spellCheck={false}
              placeholder={'#!/bin/bash\necho "hello from cron"\n# 以 bash 执行,输出进入任务日志'}
              value={form.command}
              aria-invalid={errors.command ? 'true' : undefined}
              onChange={(e) => setForm((prev) => ({ ...prev, command: e.target.value }))}
            />
            {errors.command ? (
              <p className="lp-error-text">{errors.command}</p>
            ) : (
              <p className="mt-1.5 text-xs text-slate-400">以 bash 执行;可取消,输出与退出码进入任务日志</p>
            )}
          </div>
        ) : (
          <TextField
            label="请求地址"
            name="cron-command"
            type="url"
            placeholder="https://example.com/healthz"
            value={form.command}
            error={errors.command}
            spellCheck={false}
            className="font-mono text-xs"
            onChange={(e) => setForm((prev) => ({ ...prev, command: e.target.value }))}
            hint="发起 GET 请求,超时 30 秒;状态码 ≥ 400 判为失败"
          />
        )}

        {/* 启用开关 */}
        <div className="flex items-center justify-between gap-3 rounded-lg px-3.5 py-3">
          <div className="min-w-0">
            <p className="text-sm font-medium text-slate-700">启用任务</p>
            <p className="mt-0.5 text-xs text-slate-400">停用后不再触发调度,下次执行时间清空</p>
          </div>
          <Switch
            checked={form.enabled}
            onChange={(checked) => setForm((prev) => ({ ...prev, enabled: checked }))}
            label="启用任务"
          />
        </div>

        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={saveMutation.isPending}>
            取消
          </Button>
          <Button variant="primary" loading={saveMutation.isPending} onClick={submit}>
            {job ? '保存修改' : '创建任务'}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
