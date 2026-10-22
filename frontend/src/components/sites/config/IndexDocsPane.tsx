/**
 * 功能页 4:默认文档(设计文档第一节表格)。
 * 有序 index 文件列表:增删、上下移;保存 → PUT indexDocs。
 * 约束与后端一致:1..10 项,每项 ^[A-Za-z0-9._-]+$
 */
import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Badge } from '../../ui/Badge'
import { Button } from '../../ui/Button'
import { useToast } from '../../ui/Toast'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

const DOC_NAME_RE = /^[A-Za-z0-9._-]+$/
const MAX_DOCS = 10

export function IndexDocsPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const [docs, setDocs] = useState<string[]>(site.indexDocs ?? [])
  const [draft, setDraft] = useState('')

  useEffect(() => {
    setDocs(site.indexDocs ?? [])
  }, [site])

  const add = () => {
    const value = draft.trim()
    if (!value) return
    if (!DOC_NAME_RE.test(value)) {
      toast('文件名仅可包含字母、数字与 . _ -', 'error')
      return
    }
    if (docs.includes(value)) {
      toast(`「${value}」已存在`, 'error')
      return
    }
    if (docs.length >= MAX_DOCS) {
      toast(`最多 ${MAX_DOCS} 项`, 'error')
      return
    }
    setDocs((prev) => [...prev, value])
    setDraft('')
  }

  const move = (index: number, delta: -1 | 1) => {
    setDocs((prev) => {
      const next = [...prev]
      const target = index + delta
      if (target < 0 || target >= next.length) return prev
      ;[next[index], next[target]] = [next[target], next[index]]
      return next
    })
  }

  const submit = () => {
    if (docs.length === 0) {
      toast('至少保留一个默认文档', 'error')
      return
    }
    save.mutate({ indexDocs: docs })
  }

  return (
    <PaneSection
      title="默认文档"
      description="访问目录时依次匹配的 index 文件,顺序即优先级;保存后立即生效"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        {canManage ? (
          <div className="flex gap-2">
            <input
              className="lp-input min-w-0 flex-1"
              aria-label="添加默认文档"
              placeholder="如 index.php"
              spellCheck={false}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  add()
                }
              }}
            />
            <Button size="sm" variant="secondary" onClick={add}>
              <Plus className="size-3.5" />
              添加
            </Button>
          </div>
        ) : null}

        <ul className="space-y-1.5">
          {docs.map((doc, i) => (
            <li key={doc} className="flex items-center justify-between gap-2 rounded-lg bg-raised px-3 py-2">
              <span className="flex min-w-0 items-center gap-2">
                <span className="w-5 shrink-0 text-center font-mono text-xs text-slate-400">{i + 1}</span>
                <span className="truncate font-mono text-xs text-slate-800">{doc}</span>
                {i === 0 ? <Badge tone="blue">最高优先</Badge> : null}
              </span>
              {canManage ? (
                <span className="flex shrink-0 items-center gap-0.5">
                  <button
                    type="button"
                    aria-label={`上移 ${doc}`}
                    disabled={i === 0}
                    onClick={() => move(i, -1)}
                    className="rounded p-1 text-slate-400 transition-colors hover:bg-slate-200/60 hover:text-slate-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 disabled:cursor-not-allowed disabled:opacity-30"
                  >
                    <ArrowUp className="size-3.5" aria-hidden />
                  </button>
                  <button
                    type="button"
                    aria-label={`下移 ${doc}`}
                    disabled={i === docs.length - 1}
                    onClick={() => move(i, 1)}
                    className="rounded p-1 text-slate-400 transition-colors hover:bg-slate-200/60 hover:text-slate-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 disabled:cursor-not-allowed disabled:opacity-30"
                  >
                    <ArrowDown className="size-3.5" aria-hidden />
                  </button>
                  <button
                    type="button"
                    aria-label={`删除 ${doc}`}
                    onClick={() => setDocs((prev) => prev.filter((d) => d !== doc))}
                    className="rounded p-1 text-slate-400 transition-colors hover:bg-slate-200/60 hover:text-danger-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                  >
                    <X className="size-3.5" aria-hidden />
                  </button>
                </span>
              ) : null}
            </li>
          ))}
          {docs.length === 0 ? <li className="px-1 text-xs text-slate-400">暂无默认文档</li> : null}
        </ul>
      </div>
    </PaneSection>
  )
}

export default IndexDocsPane
