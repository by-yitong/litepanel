/**
 * PHP 管理弹窗 · 「配置文件」(php.ini 全文)与「FPM 配置」(php-fpm.conf 全文)两个 tab。
 * 共用 CodeMirror 编辑块(复用 @uiw/react-codemirror 与 files 模块的语言识别,.ini/.conf → INI 高亮):
 * - 配置文件:GET ini(与「配置修改」共享 qk.phpIni);exists=false 提示保存后创建;保存 PUT ini/raw;
 * - FPM 配置:GET fpm-config;保存 PUT fpm-config,后端 php-fpm --test 校验失败 400,
 *   测试输出(在 message 中)显示在表单错误区。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import CodeMirror from '@uiw/react-codemirror'
import { useEffect, useMemo, useState } from 'react'
import { api, qk } from '../../api/client'
import { editorLanguageFor } from '../../components/files/editor-language'
import { Button } from '../../components/ui/Button'
import { FormError } from '../../components/ui/Field'
import { ErrorState } from '../../components/ui/ErrorState'
import { Spinner } from '../../components/ui/Spinner'
import { useTheme } from '../../components/ui/ThemeProvider'
import { useToast } from '../../components/ui/Toast'
import { phpMinorVersion } from '../../lib/format'
import { buildSaveToastMessage } from './shared'

/** CodeMirror 编辑块:等宽字体、固定高度、跟随主题 */
function CodeEditorBlock({
  path,
  value,
  onChange,
  ariaLabel,
}: {
  path: string
  value: string
  onChange: (value: string) => void
  ariaLabel: string
}) {
  const { theme } = useTheme()
  // 语言扩展按路径取模块级单例(.ini / .conf 均命中 INI 高亮)
  const language = useMemo(() => editorLanguageFor(path), [path])
  return (
    <div className="overflow-hidden rounded-lg border border-hairline">
      <CodeMirror
        value={value}
        height="380px"
        theme={theme === 'dark' ? 'dark' : 'light'}
        extensions={language.extensions}
        onChange={onChange}
        aria-label={ariaLabel}
        className="[&_.cm-editor]:font-mono [&_.cm-editor]:text-xs"
      />
    </div>
  )
}

interface RawTabBaseProps {
  runtimeId: number
  runtimeVersion: string
}

// ---------- 配置文件(php.ini 全文) ----------

export function IniFileTab({ runtimeId, runtimeVersion }: RawTabBaseProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [text, setText] = useState('')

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

  useEffect(() => {
    if (iniQuery.data) setText(iniQuery.data.raw)
  }, [iniQuery.data])

  const saveMutation = useMutation({
    mutationFn: () => api.putPhpIniRaw(runtimeId, text),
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
      <div className="flex items-center justify-center py-10">
        <Spinner label="正在读取 php.ini" />
      </div>
    )
  }
  if (iniQuery.isError) {
    return (
      <ErrorState
        message={`php.ini 读取失败:${iniQuery.error instanceof Error ? iniQuery.error.message : '未知错误'}`}
        onRetry={() => void iniQuery.refetch()}
      />
    )
  }

  const exists = iniQuery.data.exists
  const path = iniQuery.data.path
  const dirty = text !== iniQuery.data.raw

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="min-w-0 truncate font-mono text-xs text-slate-500" title={path}>
          <span className="text-slate-400">路径:</span>
          {path}
        </p>
        <Button
          size="sm"
          variant="primary"
          loading={saveMutation.isPending}
          disabled={!dirty}
          title="保存修改"
          onClick={() => saveMutation.mutate()}
        >
          保存
        </Button>
      </div>
      {!exists ? (
        <p className="rounded-lg bg-blue-500/10 px-3 py-2 text-xs text-accent-ink-hi">
          配置文件尚未创建,保存后将自动创建。
        </p>
      ) : null}
      <CodeEditorBlock
        path={path}
        value={text}
        onChange={setText}
        ariaLabel="php.ini 配置文件内容"
      />
      <p className="text-xs text-slate-400">全文覆盖保存,最大 512KB。</p>
    </section>
  )
}

// ---------- FPM 配置(php-fpm.conf 全文) ----------

export function FpmConfigTab({ runtimeId }: RawTabBaseProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [text, setText] = useState('')

  const configQuery = useQuery({
    queryKey: qk.phpFpmConfig(runtimeId),
    queryFn: () => api.phpFpmConfig(runtimeId),
    staleTime: 30_000,
  })

  useEffect(() => {
    if (configQuery.data) setText(configQuery.data.raw)
  }, [configQuery.data])

  const saveMutation = useMutation({
    mutationFn: () => api.putPhpFpmConfig(runtimeId, text),
    onSuccess: (result) => {
      toast(buildSaveToastMessage(result.restarted, undefined), 'success')
      void queryClient.invalidateQueries({ queryKey: qk.phpFpmConfig(runtimeId) })
    },
    // 校验失败(400):php-fpm --test 输出显示在表单错误区,不弹 toast
    onError: () => {},
  })

  if (configQuery.isPending) {
    return (
      <div className="flex items-center justify-center py-10">
        <Spinner label="正在读取 FPM 配置" />
      </div>
    )
  }
  if (configQuery.isError) {
    return (
      <ErrorState
        message={`FPM 配置读取失败:${configQuery.error instanceof Error ? configQuery.error.message : '未知错误'}`}
        onRetry={() => void configQuery.refetch()}
      />
    )
  }

  const path = configQuery.data.path
  const dirty = text !== configQuery.data.raw

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="min-w-0 truncate font-mono text-xs text-slate-500" title={path}>
          <span className="text-slate-400">路径:</span>
          {path}
        </p>
        <Button
          size="sm"
          variant="primary"
          loading={saveMutation.isPending}
          disabled={!dirty}
          title="保存修改(php-fpm --test 校验通过后写入)"
          onClick={() => saveMutation.mutate()}
        >
          保存
        </Button>
      </div>
      <CodeEditorBlock
        path={path}
        value={text}
        onChange={setText}
        ariaLabel="php-fpm 配置文件内容"
      />
      <FormError message={saveMutation.error instanceof Error ? saveMutation.error.message : null} />
      <p className="text-xs text-slate-400">
        保存前由 php-fpm --test 校验,校验失败不会写入文件。
      </p>
    </section>
  )
}
