/**
 * PHP 管理弹窗 · 配置修改 tab:按卡片分组的 ini 常用项表单。
 * - 数据源 GET ini 的 sections(与「配置文件」tab 共享 qk.phpIni 缓存);
 *   null 值显示为空输入框 + placeholder「未设置(用内置默认)」;
 * - 保存 PUT sections:所见即所得,空值显式提交 = 删除该键回退 PHP 内置默认;
 * - 成功提示含重启状态(restarted / 非 fpm 运行版本时提示重启后生效),保存后 invalidate ini。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useEffect, useState, type KeyboardEvent } from 'react'
import { api, qk } from '../../api/client'
import type { PhpIniSectionsPayload } from '../../api/types'
import { Select } from '../../components/ui/Select'
import { TextField, FormError } from '../../components/ui/Field'
import { Button } from '../../components/ui/Button'
import { ErrorState } from '../../components/ui/ErrorState'
import { Skeleton } from '../../components/ui/Skeleton'
import { useToast } from '../../components/ui/Toast'
import { phpMinorVersion } from '../../lib/format'
import { buildSaveToastMessage } from './shared'

/** 表单字段(输入态为字符串;空串 = 未设置,保存后回退 PHP 内置默认) */
type IniFieldKey =
  | 'uploadMaxFilesize'
  | 'postMaxSize'
  | 'maxExecutionTime'
  | 'maxInputTime'
  | 'defaultSocketTimeout'
  | 'memoryLimit'
  | 'opcacheEnable'
  | 'opcacheMemoryConsumption'
  | 'opcacheInternedStringsBuffer'
  | 'opcacheMaxAcceleratedFiles'
  | 'saveHandler'
  | 'savePath'
  | 'gcMaxLifetime'

type IniFormState = Record<IniFieldKey, string>

const EMPTY_FORM: IniFormState = {
  uploadMaxFilesize: '',
  postMaxSize: '',
  maxExecutionTime: '',
  maxInputTime: '',
  defaultSocketTimeout: '',
  memoryLimit: '',
  opcacheEnable: '',
  opcacheMemoryConsumption: '',
  opcacheInternedStringsBuffer: '',
  opcacheMaxAcceleratedFiles: '',
  saveHandler: '',
  savePath: '',
  gcMaxLifetime: '',
}

const UNSET_PLACEHOLDER = '未设置(用内置默认)'

export interface IniSettingsTabProps {
  runtimeId: number
  runtimeVersion: string
}

export function IniSettingsTab({ runtimeId, runtimeVersion }: IniSettingsTabProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [form, setForm] = useState<IniFormState>(EMPTY_FORM)
  const [chips, setChips] = useState<string[]>([])

  const iniQuery = useQuery({
    queryKey: qk.phpIni(runtimeId),
    queryFn: () => api.phpIni(runtimeId),
    staleTime: 30_000,
  })

  // v2 多实例:按 runtime 版本前两段筛出本版本实例(仅供保存提示判断)
  const fpmStatusQuery = useQuery({
    queryKey: qk.phpFpmStatus,
    queryFn: api.phpFpmStatus,
    enabled: runtimeId > 0,
    select: (instances) => instances.find((inst) => inst.version === phpMinorVersion(runtimeVersion)),
  })

  // 数据到达时回填表单(空值 → 空串,由 placeholder 表达「未设置」)
  useEffect(() => {
    const s = iniQuery.data?.sections
    if (!s) return
    setForm({
      uploadMaxFilesize: s.upload.uploadMaxFilesize ?? '',
      postMaxSize: s.upload.postMaxSize ?? '',
      maxExecutionTime: s.timeout.maxExecutionTime ?? '',
      maxInputTime: s.timeout.maxInputTime ?? '',
      defaultSocketTimeout: s.timeout.defaultSocketTimeout ?? '',
      memoryLimit: s.performance.memoryLimit ?? '',
      opcacheEnable: s.performance.opcacheEnable ?? '',
      opcacheMemoryConsumption: s.performance.opcacheMemoryConsumption ?? '',
      opcacheInternedStringsBuffer: s.performance.opcacheInternedStringsBuffer ?? '',
      opcacheMaxAcceleratedFiles: s.performance.opcacheMaxAcceleratedFiles ?? '',
      saveHandler: s.session.saveHandler ?? '',
      savePath: s.session.savePath ?? '',
      gcMaxLifetime: s.session.gcMaxLifetime ?? '',
    })
    setChips(s.disableFunctions)
  }, [iniQuery.data])

  const setField = (key: IniFieldKey, value: string) => {
    setForm((prev) => ({ ...prev, [key]: value }))
  }

  const saveMutation = useMutation({
    mutationFn: () => api.putPhpIniSections(runtimeId, buildPayload(form, chips)),
    onSuccess: (result) => {
      toast(buildSaveToastMessage(result.restarted, fpmStatusQuery.data), 'success')
      void queryClient.invalidateQueries({ queryKey: qk.phpIni(runtimeId) })
    },
    onError: (err) => {
      toast(err instanceof Error ? err.message : '保存失败', 'error')
    },
  })

  if (iniQuery.isPending) {
    return (
      <section className="rounded-lg border border-hairline p-4">
        <div className="space-y-4">
          {Array.from({ length: 3 }, (_, i) => (
            <div key={i}>
              <Skeleton className="h-4 w-24" />
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
              </div>
            </div>
          ))}
        </div>
      </section>
    )
  }

  if (iniQuery.isError) {
    return (
      <section className="rounded-lg border border-hairline p-4">
        <ErrorState
          message={`配置加载失败:${iniQuery.error instanceof Error ? iniQuery.error.message : '未知错误'}`}
          onRetry={() => void iniQuery.refetch()}
        />
      </section>
    )
  }

  return (
    <div className="space-y-4">
      <section className="rounded-lg border border-hairline p-4">
        <h3 className="text-sm font-semibold text-slate-900">上传限制</h3>
        <div className="mt-3 grid gap-4 sm:grid-cols-2">
          <TextField
            label="upload_max_filesize"
            name="ini-upload-max-filesize"
            placeholder={UNSET_PLACEHOLDER}
            hint="单个文件最大上传,如 50M"
            value={form.uploadMaxFilesize}
            onChange={(e) => setField('uploadMaxFilesize', e.target.value)}
          />
          <TextField
            label="post_max_size"
            name="ini-post-max-size"
            placeholder={UNSET_PLACEHOLDER}
            hint="单次 POST 请求体上限,需不小于 upload_max_filesize"
            value={form.postMaxSize}
            onChange={(e) => setField('postMaxSize', e.target.value)}
          />
        </div>
      </section>

      <section className="rounded-lg border border-hairline p-4">
        <h3 className="text-sm font-semibold text-slate-900">超时限制</h3>
        <div className="mt-3 grid gap-4 sm:grid-cols-2">
          <TextField
            label="max_execution_time"
            name="ini-max-execution-time"
            placeholder={UNSET_PLACEHOLDER}
            hint="脚本最长运行秒数,如 30"
            value={form.maxExecutionTime}
            onChange={(e) => setField('maxExecutionTime', e.target.value)}
          />
          <TextField
            label="max_input_time"
            name="ini-max-input-time"
            placeholder={UNSET_PLACEHOLDER}
            hint="解析请求数据的最长秒数,如 60"
            value={form.maxInputTime}
            onChange={(e) => setField('maxInputTime', e.target.value)}
          />
          <TextField
            label="default_socket_timeout"
            name="ini-default-socket-timeout"
            placeholder={UNSET_PLACEHOLDER}
            hint="socket 流默认超时秒数,如 60"
            value={form.defaultSocketTimeout}
            onChange={(e) => setField('defaultSocketTimeout', e.target.value)}
          />
        </div>
      </section>

      <section className="rounded-lg border border-hairline p-4">
        <h3 className="text-sm font-semibold text-slate-900">性能调整</h3>
        <div className="mt-3 grid gap-4 sm:grid-cols-2">
          <TextField
            label="memory_limit"
            name="ini-memory-limit"
            placeholder={UNSET_PLACEHOLDER}
            hint="单个脚本可用内存上限,如 128M"
            value={form.memoryLimit}
            onChange={(e) => setField('memoryLimit', e.target.value)}
          />
          <div>
            <label htmlFor="ini-opcache-enable" className="lp-label">
              opcache.enable
            </label>
            <Select
              id="ini-opcache-enable"
              value={form.opcacheEnable}
              onChange={(v) => setField('opcacheEnable', v)}
              placeholder={UNSET_PLACEHOLDER}
              ariaLabel="opcache.enable"
            >
              <option value="">未设置(用内置默认)</option>
              <option value="1">1(开启)</option>
              <option value="0">0(关闭)</option>
            </Select>
            <p className="mt-1.5 text-xs text-slate-400">是否启用 OPcode 字节码缓存</p>
          </div>
          <TextField
            label="opcache.memory_consumption"
            name="ini-opcache-memory"
            placeholder={UNSET_PLACEHOLDER}
            hint="OPcache 共享内存大小(MB),如 128"
            value={form.opcacheMemoryConsumption}
            onChange={(e) => setField('opcacheMemoryConsumption', e.target.value)}
          />
          <TextField
            label="opcache.interned_strings_buffer"
            name="ini-opcache-strings"
            placeholder={UNSET_PLACEHOLDER}
            hint="驻留字符串内存大小(MB),如 8"
            value={form.opcacheInternedStringsBuffer}
            onChange={(e) => setField('opcacheInternedStringsBuffer', e.target.value)}
          />
          <TextField
            label="opcache.max_accelerated_files"
            name="ini-opcache-files"
            placeholder={UNSET_PLACEHOLDER}
            hint="可缓存脚本文件数上限,如 10000"
            value={form.opcacheMaxAcceleratedFiles}
            onChange={(e) => setField('opcacheMaxAcceleratedFiles', e.target.value)}
          />
        </div>
      </section>

      <section className="rounded-lg border border-hairline p-4">
        <h3 className="text-sm font-semibold text-slate-900">Session 与禁用函数</h3>
        <div className="mt-3 grid gap-4 sm:grid-cols-2">
          <TextField
            label="session.save_handler"
            name="ini-session-handler"
            placeholder={UNSET_PLACEHOLDER}
            hint="session 存储驱动,如 files"
            value={form.saveHandler}
            onChange={(e) => setField('saveHandler', e.target.value)}
          />
          <TextField
            label="session.save_path"
            name="ini-session-path"
            placeholder={UNSET_PLACEHOLDER}
            hint="session 文件保存目录"
            value={form.savePath}
            onChange={(e) => setField('savePath', e.target.value)}
          />
          <TextField
            label="session.gc_maxlifetime"
            name="ini-session-gc"
            placeholder={UNSET_PLACEHOLDER}
            hint="session 过期秒数,如 1440"
            value={form.gcMaxLifetime}
            onChange={(e) => setField('gcMaxLifetime', e.target.value)}
          />
          <DisableFunctionsInput values={chips} onChange={setChips} />
        </div>
      </section>

      <FormError
        message={
          saveMutation.error instanceof Error ? saveMutation.error.message : null
        }
      />

      <div className="flex justify-end">
        <Button
          variant="primary"
          loading={saveMutation.isPending}
          onClick={() => saveMutation.mutate()}
        >
          保存配置
        </Button>
      </div>
    </div>
  )
}

/**
 * 组装 PUT sections 请求体:所见即所得——所有字段按表单当前值提交,
 * 空串 = 删除该键回退 PHP 内置默认(后端 IniRemove);disable_functions 空数组 = 清除。
 * 表单值来自 GET sections,未改动的键提交原值,幂等。
 */
function buildPayload(form: IniFormState, chips: string[]): PhpIniSectionsPayload {
  const t = (v: string) => v.trim()
  return {
    upload: {
      uploadMaxFilesize: t(form.uploadMaxFilesize),
      postMaxSize: t(form.postMaxSize),
    },
    timeout: {
      maxExecutionTime: t(form.maxExecutionTime),
      maxInputTime: t(form.maxInputTime),
      defaultSocketTimeout: t(form.defaultSocketTimeout),
    },
    performance: {
      memoryLimit: t(form.memoryLimit),
      opcacheEnable: form.opcacheEnable,
      opcacheMemoryConsumption: t(form.opcacheMemoryConsumption),
      opcacheInternedStringsBuffer: t(form.opcacheInternedStringsBuffer),
      opcacheMaxAcceleratedFiles: t(form.opcacheMaxAcceleratedFiles),
    },
    session: {
      saveHandler: t(form.saveHandler),
      savePath: t(form.savePath),
      gcMaxLifetime: t(form.gcMaxLifetime),
    },
    disableFunctions: chips,
  }
}

/** disable_functions 标签式输入:回车/逗号成 chip,chip 可删,退格删除末位 */
function DisableFunctionsInput({
  values,
  onChange,
}: {
  values: string[]
  onChange: (next: string[]) => void
}) {
  const [draft, setDraft] = useState('')

  const commit = () => {
    const parts = draft
      .split(/[,\s]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    if (parts.length === 0) return
    const next = [...values]
    for (const part of parts) {
      if (!next.includes(part)) next.push(part)
    }
    onChange(next)
    setDraft('')
  }

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault()
      commit()
    } else if (e.key === 'Backspace' && draft === '' && values.length > 0) {
      onChange(values.slice(0, -1))
    }
  }

  return (
    <div>
      <p className="lp-label" id="ini-disable-functions-label">
        disable_functions
      </p>
      <div
        aria-labelledby="ini-disable-functions-label"
        className="flex min-h-[42px] w-full flex-wrap items-center gap-1.5 rounded-lg bg-field px-3 py-2 transition-colors focus-within:ring-2 focus-within:ring-blue-500/40"
      >
        {values.map((fn) => (
          <span
            key={fn}
            className="inline-flex items-center gap-1 rounded-md bg-blue-500/15 px-2 py-0.5 text-xs font-medium text-accent-ink-hi"
          >
            {fn}
            <button
              type="button"
              aria-label={`删除 ${fn}`}
              onClick={() => onChange(values.filter((v) => v !== fn))}
              className="rounded p-0.5 opacity-60 transition-opacity hover:opacity-100 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue-400"
            >
              <X className="size-3" aria-hidden />
            </button>
          </span>
        ))}
        <input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={handleKeyDown}
          onBlur={commit}
          placeholder={values.length === 0 ? '输入函数名后回车,如 eval' : ''}
          aria-label="添加禁用函数"
          className="min-w-24 flex-1 bg-transparent text-sm text-slate-900 outline-none placeholder:text-slate-400"
        />
      </div>
      <p className="mt-1.5 text-xs text-slate-400">禁用的内置函数列表;回车确认,退格删除末位</p>
    </div>
  )
}
