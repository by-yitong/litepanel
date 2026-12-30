/**
 * 功能页 10:配置文件(设计文档第一节表格)。
 * GET /sites/:id/config 载入本站 .conf,等宽编辑器;
 * 「保存」→ PUT {content}(validate 失败 500 带 stderr 摘要,不落盘,行内展示);
 * 「恢复面板生成」→ PUT {reset:true};显示配置文件绝对路径。
 * 无 manage 权限时只读(仅查看)。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, RotateCw, Save } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, qk } from '../../../api/client'
import { Button } from '../../ui/Button'
import { CodeView } from '../../ui/CodeView'
import { useToast } from '../../ui/Toast'
import { PaneSection, ReadOnlyNote } from './common'
import type { PaneProps } from './types'
import { copyText } from '../../../lib/clipboard'

export function ConfigFilePane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const queryClient = useQueryClient()
  const configQuery = useQuery({
    queryKey: qk.siteConfig(site.id),
    queryFn: () => api.getSiteConfig(site.id),
    retry: 1,
  })

  const [content, setContent] = useState('')
  const [dirty, setDirty] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  /** 当前提交动作(save/reset),用于按钮分别 loading */
  const [pending, setPending] = useState<'save' | 'reset' | null>(null)
  /** 用户已本地编辑(dirty)时,后台重取不覆盖编辑内容 */
  const dirtyRef = useRef(false)
  dirtyRef.current = dirty

  useEffect(() => {
    if (configQuery.data && !dirtyRef.current) {
      setContent(configQuery.data.content)
    }
  }, [configQuery.data])

  const applyResult = (rawMode: boolean, nextContent: string) => {
    setContent(nextContent)
    setDirty(false)
    setActionError(null)
    // PUT config 不返回 Site,本地合并 rawMode 供弹窗壳与其余页同步
    onSaved({ ...site, rawMode })
  }

  const saveMutation = useMutation({
    mutationFn: (payload: { content: string } | { reset: true }) => api.updateSiteConfig(site.id, payload),
    onMutate: (payload) => setPending('reset' in payload ? 'reset' : 'save'),
    onSuccess: (result) => {
      applyResult(result.rawMode, result.content)
      // 同步失效配置与站点列表缓存,关弹窗再开不显旧内容/rawMode
      void queryClient.invalidateQueries({ queryKey: qk.siteConfig(site.id) })
      void queryClient.invalidateQueries({ queryKey: qk.sites })
      toast(result.rawMode && !site.rawMode ? '配置已保存,站点进入手改模式' : '配置已保存', 'success')
    },
    onError: (err) => {
      // validate/reload 失败:500 带 stderr 摘要,行内完整展示
      setActionError(err instanceof Error ? err.message : '保存失败,请重试')
      toast('配置保存失败:nginx -t 未通过', 'error')
    },
    onSettled: () => setPending(null),
  })

  const copy = async () => {
    try {
      await copyText(content)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('复制失败,请手动选择复制', 'error')
    }
  }

  const loading = configQuery.isPending
  const saving = saveMutation.isPending

  return (
    <PaneSection
      title="配置文件"
      description="保存先经 nginx -t,失败不落盘"
    >
      <div className="space-y-3">
        {!canManage ? <ReadOnlyNote /> : null}
        {site.rawMode ? (
          <p className="rounded-lg bg-blue-500/10 px-3 py-2 text-xs text-accent-ink-hi">
            手改模式;「恢复面板生成」将丢弃手改
          </p>
        ) : null}
        {actionError ? (
          <div role="alert" className="rounded-lg bg-red-500/10 px-3 py-2.5 text-xs leading-relaxed text-danger-ink">
            <p className="font-medium">保存失败,nginx -t 未通过(配置未落盘):</p>
            <CodeView code={actionError} language="log" bare className="mt-1.5 max-h-32" />
          </div>
        ) : null}

        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="min-w-0 truncate font-mono text-xs text-slate-500" title={configQuery.data?.path}>
            {configQuery.data?.path || '配置文件路径加载中…'}
          </p>
          <div className="flex items-center gap-2">
            <span className="text-xs text-slate-400">
              {loading ? '加载中…' : dirty ? '有未保存修改' : `${content.split('\n').length} 行`}
            </span>
            <Button size="sm" variant="secondary" disabled={loading || !content} onClick={() => void copy()}>
              {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
              {copied ? '已复制' : '复制'}
            </Button>
          </div>
        </div>

        {loading ? (
          <div className="flex h-72 items-center justify-center rounded-lg bg-slate-50">
            <span className="text-xs text-slate-400">正在读取站点配置…</span>
          </div>
        ) : configQuery.isError ? (
          <div className="flex h-72 flex-col items-center justify-center gap-3 rounded-lg bg-slate-50">
            <p className="text-xs text-danger-ink">
              配置加载失败:{configQuery.error instanceof Error ? configQuery.error.message : '未知错误'}
            </p>
            <Button size="sm" variant="secondary" onClick={() => void configQuery.refetch()}>
              <RotateCw className="size-3.5" />
              重试
            </Button>
          </div>
        ) : !canManage ? (
          <CodeView code={content} language="nginx" className="h-[46vh]" />
        ) : (
          <textarea
            aria-label="站点配置文件内容"
            className="lp-scroll lp-input h-[46vh] resize-y font-mono text-xs leading-relaxed"
            spellCheck={false}
            readOnly={!canManage}
            value={content}
            onChange={(e) => {
              setContent(e.target.value)
              setDirty(true)
            }}
          />
        )}

        {canManage && !loading && !configQuery.isError ? (
          <div className="flex items-center justify-end gap-2">
            <Button
              size="sm"
              variant="secondary"
              disabled={saving}
              loading={pending === 'reset'}
              onClick={() => saveMutation.mutate({ reset: true })}
            >
              <RotateCw className="size-3.5" />
              恢复面板生成
            </Button>
            <Button
              size="sm"
              variant="primary"
              disabled={!dirty || loading}
              loading={pending === 'save'}
              onClick={() => saveMutation.mutate({ content })}
            >
              <Save className="size-3.5" />
              保存
            </Button>
          </div>
        ) : null}
      </div>
    </PaneSection>
  )
}

export default ConfigFilePane
