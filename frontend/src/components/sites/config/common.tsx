/**
 * 站点配置面板内部共享件(不属于 ui/ 通用组件,仅 config/ 各页使用):
 * - usePaneSave:表单页统一保存 mutation(成功 toast + 失效 sites + onSaved 同步)
 * - RawModeBanner:site.rawMode=true 时表单页顶部警示条
 *   (设计文档称「黄条」;项目禁琥珀/橙黄色,按既有 danger 警示样式渲染)
 * - ReadOnlyNote / PaneHeader / SaveFooter:各页统一版式
 * - StringListField:字符串列表编辑(添加 + 删除,防盗链域名/后缀用)
 */
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Lock, Plus, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { api, qk } from '../../../api/client'
import type { Site, UpdateSitePayload } from '../../../api/types'
import { Button } from '../../ui/Button'
import { useToast } from '../../ui/Toast'

/** 表单页统一保存:成功 toast(原地保存确认)+ 失效列表 + onSaved 同步弹窗内站点 */
export function usePaneSave(site: Site, onSaved: (site: Site) => void) {
  const { toast } = useToast()
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (payload: UpdateSitePayload) => api.updateSite(site.id, payload),
    onSuccess: (updated) => {
      toast('已保存,Nginx 配置已更新', 'success')
      void queryClient.invalidateQueries({ queryKey: qk.sites })
      // 表单保存会重新生成 .conf,配置文件页缓存同步失效
      void queryClient.invalidateQueries({ queryKey: qk.siteConfig(site.id) })
      onSaved(updated)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败,请重试', 'error'),
  })
}

/** RawMode 警示条:配置文件被手改过,本页保存将覆盖手改并恢复面板生成 */
export function RawModeBanner() {
  return (
    <div role="alert" className="flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2.5 text-xs leading-relaxed text-danger-ink">
      <AlertTriangle className="mt-0.5 size-3.5 shrink-0" aria-hidden />
      <p>配置文件被手动修改过,本页保存将覆盖手改并恢复面板生成</p>
    </div>
  )
}

/** 只读说明:被共享且无 manage 权限时表单页整页只读 */
export function ReadOnlyNote() {
  return (
    <div className="flex items-start gap-2 rounded-lg bg-slate-50 px-3 py-2.5 text-xs leading-relaxed text-slate-500">
      <Lock className="mt-0.5 size-3.5 shrink-0" aria-hidden />
      <p>共享权限不含「修改」,本页内容只读</p>
    </div>
  )
}

/** 功能页统一头部(标题 + 副述)与底部保存条 */
export function PaneSection({
  title,
  description,
  children,
  footer,
}: {
  title: string
  description?: string
  children: ReactNode
  footer?: ReactNode
}) {
  return (
    <div className="space-y-4">
      <div>
        <h3 className="text-sm font-semibold tracking-tight text-slate-900">{title}</h3>
        {description ? <p className="mt-0.5 text-xs text-slate-500">{description}</p> : null}
      </div>
      {children}
      {footer}
    </div>
  )
}

/** 各表单页统一的保存按钮条 */
export function SaveFooter({
  onSave,
  loading,
  disabled,
}: {
  onSave: () => void
  loading: boolean
  disabled?: boolean
}) {
  return (
    <div className="flex items-center justify-end gap-2 pt-1">
      <Button size="sm" variant="primary" loading={loading} disabled={disabled} onClick={onSave}>
        保存
      </Button>
    </div>
  )
}

/** 字符串列表编辑:输入 + 回车/按钮添加,逐项删除;items 有序 */
export function StringListField({
  label,
  hint,
  items,
  onChange,
  placeholder,
  addLabel = '添加',
  inputLabel,
  disabled = false,
  className,
}: {
  label: string
  hint?: string
  items: string[]
  onChange: (items: string[]) => void
  placeholder?: string
  addLabel?: string
  inputLabel: string
  disabled?: boolean
  className?: string
}) {
  const { toast } = useToast()
  const [draft, setDraft] = useState('')

  const add = () => {
    const value = draft.trim()
    if (!value) return
    if (items.includes(value)) {
      toast(`「${value}」已在列表中`, 'error')
      return
    }
    onChange([...items, value])
    setDraft('')
  }

  const remove = (index: number) => {
    onChange(items.filter((_, i) => i !== index))
  }

  return (
    <div className={className}>
      <p className="lp-label">{label}</p>
      <div className="flex gap-2">
        <input
          className="lp-input min-w-0 flex-1"
          aria-label={inputLabel}
          placeholder={placeholder}
          spellCheck={false}
          disabled={disabled}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              add()
            }
          }}
        />
        <Button size="sm" variant="secondary" disabled={disabled} onClick={add}>
          <Plus className="size-3.5" />
          {addLabel}
        </Button>
      </div>
      {items.length > 0 ? (
        <ul className="mt-2 flex flex-wrap gap-1.5">
          {items.map((item, i) => (
            <li
              key={item}
              className="inline-flex items-center gap-1 rounded-full bg-raised py-0.5 pl-2.5 pr-1 font-mono text-xs text-slate-700"
            >
              {item}
              <button
                type="button"
                aria-label={`删除 ${item}`}
                disabled={disabled}
                onClick={() => remove(i)}
                className="rounded-full p-0.5 text-slate-400 transition-colors hover:bg-slate-200/60 hover:text-danger-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 disabled:cursor-not-allowed disabled:opacity-40"
              >
                <X className="size-3" aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      {hint ? <p className="mt-1.5 text-xs text-slate-400">{hint}</p> : null}
    </div>
  )
}
