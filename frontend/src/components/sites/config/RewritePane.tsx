/**
 * 功能页 3:伪静态(设计文档第一节表格)。
 * 模板下拉数据来自 GET /sites/rewrite-templates(6 项,内容冻结);
 * 「自定义」为前端固定选项,选中时显示 rewriteCustom 文本框(≤2000 字符)。
 * 保存 → PUT rewriteName/rewriteCustom。
 */
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { api, qk } from '../../../api/client'
import { SelectField } from '../../ui/Field'
import { useToast } from '../../ui/Toast'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

/** custom 不在后端模板列表,由前端固定提供 */
const CUSTOM_KEY = 'custom'
const REWRITE_CUSTOM_MAX = 2000

export function RewritePane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)

  const templatesQuery = useQuery({
    queryKey: qk.rewriteTemplates,
    queryFn: api.rewriteTemplates,
    staleTime: 5 * 60_000,
  })
  const templates = useMemo(() => templatesQuery.data?.items ?? [], [templatesQuery.data])

  const [rewriteName, setRewriteName] = useState(site.rewriteName ?? '')
  const [rewriteCustom, setRewriteCustom] = useState(site.rewriteCustom ?? '')

  useEffect(() => {
    setRewriteName(site.rewriteName ?? '')
    setRewriteCustom(site.rewriteCustom ?? '')
  }, [site])

  const isCustom = rewriteName === CUSTOM_KEY
  const selectedTemplate = templates.find((t) => t.key === rewriteName) ?? null

  const submit = () => {
    if (isCustom) {
      const value = rewriteCustom.trim()
      if (!value) {
        toast('自定义伪静态内容不能为空', 'error')
        return
      }
      if (value.length > REWRITE_CUSTOM_MAX) {
        toast(`自定义伪静态内容不能超过 ${REWRITE_CUSTOM_MAX} 字符`, 'error')
        return
      }
      save.mutate({ rewriteName: CUSTOM_KEY, rewriteCustom: value })
      return
    }
    if (rewriteName !== '' && !templates.some((t) => t.key === rewriteName)) {
      toast('伪静态模板无效,请重新选择', 'error')
      return
    }
    save.mutate({ rewriteName, rewriteCustom: '' })
  }

  return (
    <PaneSection
      title="伪静态"
      description="按模板注入 URL 重写规则,常用于 PHP 框架单入口;保存后立即生效"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        <SelectField
          label="伪静态模板"
          name="cfg-rewrite-name"
          hint={
            templatesQuery.isPending
              ? '模板列表加载中…'
              : selectedTemplate
                ? selectedTemplate.description
                : isCustom
                  ? '直接书写 Caddy 重写指令,逐行缩进注入站点块'
                  : '不使用伪静态'
          }
          disabled={!canManage}
          value={rewriteName}
          onChange={(e) => setRewriteName(e.target.value)}
        >
          <option value="">无</option>
          {templates.map((t) => (
            <option key={t.key} value={t.key}>
              {t.name}
            </option>
          ))}
          <option value={CUSTOM_KEY}>自定义</option>
        </SelectField>

        {isCustom ? (
          <div>
            <label htmlFor="cfg-rewrite-custom" className="lp-label">
              自定义规则
            </label>
            <textarea
              id="cfg-rewrite-custom"
              className="lp-input min-h-40 resize-y font-mono text-xs leading-relaxed"
              rows={8}
              spellCheck={false}
              disabled={!canManage}
              placeholder={'如:\n@fallback {\n\tnot path /index.php*\n\tnot file\n}\nrewrite @fallback /index.php'}
              value={rewriteCustom}
              onChange={(e) => setRewriteCustom(e.target.value)}
            />
            <p className="mt-1.5 text-xs text-slate-400">
              {rewriteCustom.length}/{REWRITE_CUSTOM_MAX} 字符;保存时会经 caddy validate 校验,不合法将被拒绝
            </p>
          </div>
        ) : selectedTemplate ? (
          <div>
            <p className="lp-label">模板内容预览</p>
            <pre className="lp-scroll max-h-52 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-black/40 px-3 py-2.5 font-mono text-xs leading-relaxed text-slate-200">
              {selectedTemplate.content}
            </pre>
          </div>
        ) : null}
      </div>
    </PaneSection>
  )
}

export default RewritePane
