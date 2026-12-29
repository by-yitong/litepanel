/**
 * 功能页 5:重定向(设计文档第一节表格)。
 * 规则表:类型(host/path)、来源、目标、301/302/307/308、启停、删除 + 新增行;
 * 保存 → PUT redirects(≤20 条)。host 型目标须 http(s):// 开头(生成器自动拼 {uri})。
 */
import { Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { SiteRedirect, SiteRedirectCode } from '../../../api/types'
import { Button } from '../../ui/Button'
import { DataTable } from '../../ui/DataTable'
import { Select } from '../../ui/Select'
import { Switch } from '../../ui/Switch'
import { useToast } from '../../ui/Toast'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

const CODES: ReadonlyArray<SiteRedirectCode> = [301, 302, 307, 308]
const MAX_RULES = 20

/** 新增行的临时负数 id,提交时归零由后端分配 */
let tempId = 0
function nextTempId(): number {
  tempId -= 1
  return tempId
}

export function RedirectPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const [rules, setRules] = useState<SiteRedirect[]>(site.redirects ?? [])

  useEffect(() => {
    setRules(site.redirects ?? [])
  }, [site])

  const patch = (id: number, changes: Partial<SiteRedirect>) => {
    setRules((prev) => prev.map((r) => (r.id === id ? { ...r, ...changes } : r)))
  }

  const add = () => {
    if (rules.length >= MAX_RULES) {
      toast(`最多 ${MAX_RULES} 条规则`, 'error')
      return
    }
    setRules((prev) => [
      ...prev,
      { id: nextTempId(), type: 'path', from: '', to: '', code: 301, enabled: true },
    ])
  }

  const submit = () => {
    for (const r of rules) {
      const from = r.from.trim()
      const to = r.to.trim()
      if (!from || !to) {
        toast('存在未填写完整来源/目标的规则,请补全或删除', 'error')
        return
      }
      if (/\s|[{}]/.test(from)) {
        toast(`来源「${from}」不能包含空格或 { }`, 'error')
        return
      }
      if (r.type === 'path' && (!from.startsWith('/') || from.length < 2)) {
        toast(`路径型来源「${from}」须以 / 开头且至少两个字符(如 /old)`, 'error')
        return
      }
      if (/\s|[{}]/.test(to)) {
        toast(`目标「${to}」不能包含空格或 { }`, 'error')
        return
      }
      if (r.type === 'host' && !/^https?:\/\//i.test(to)) {
        toast(`域名型目标「${to}」须以 http:// 或 https:// 开头`, 'error')
        return
      }
    }
    save.mutate({
      redirects: rules.map((r) => ({ ...r, from: r.from.trim(), to: r.to.trim(), id: r.id > 0 ? r.id : 0 })),
    })
  }

  return (
    <PaneSection
      title="重定向"
      description="路径前缀跳转或整域跳转;保存后立即生效"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-3">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        {rules.length > 0 ? (
          <div className="-mx-1 overflow-x-auto px-1">
            {/* 行内编辑表:不给 accessor,避免编辑中排序重排;规则顺序即展示顺序 */}
            <DataTable
              data={rules}
              rowKey={(rule) => rule.id}
              className="w-full min-w-[640px]"
              columns={[
                {
                  id: 'type',
                  header: '类型',
                  headerClassName: 'w-24',
                  cell: (rule) => (
                    <Select
                      className="w-full px-2 py-1 text-xs"
                      ariaLabel="重定向类型"
                      disabled={!canManage}
                      value={rule.type}
                      onChange={(v) => patch(rule.id, { type: v as SiteRedirect['type'] })}
                    >
                      <option value="path">路径</option>
                      <option value="host">域名</option>
                    </Select>
                  ),
                },
                {
                  id: 'from',
                  header: '来源',
                  cell: (rule) => (
                    <input
                      className="lp-input px-2 py-1 font-mono text-xs"
                      aria-label="重定向来源"
                      placeholder={rule.type === 'path' ? '/old 或 /old/*' : 'www.example.com'}
                      spellCheck={false}
                      disabled={!canManage}
                      value={rule.from}
                      onChange={(e) => patch(rule.id, { from: e.target.value })}
                    />
                  ),
                },
                {
                  id: 'to',
                  header: '目标',
                  cell: (rule) => (
                    <input
                      className="lp-input px-2 py-1 font-mono text-xs"
                      aria-label="重定向目标"
                      placeholder={rule.type === 'host' ? 'https://example.com' : '/new 或完整 URL'}
                      spellCheck={false}
                      disabled={!canManage}
                      value={rule.to}
                      onChange={(e) => patch(rule.id, { to: e.target.value })}
                    />
                  ),
                },
                {
                  id: 'code',
                  header: '状态码',
                  headerClassName: 'w-20',
                  cell: (rule) => (
                    <Select
                      className="w-full px-2 py-1 text-xs"
                      ariaLabel="重定向状态码"
                      disabled={!canManage}
                      value={String(rule.code)}
                      onChange={(v) => patch(rule.id, { code: Number(v) as SiteRedirectCode })}
                    >
                      {CODES.map((code) => (
                        <option key={code} value={code}>
                          {code}
                        </option>
                      ))}
                    </Select>
                  ),
                },
                {
                  id: 'enabled',
                  header: '启用',
                  headerClassName: 'w-14 text-center',
                  cellClassName: 'text-center',
                  cell: (rule) => (
                    <Switch
                      checked={rule.enabled}
                      disabled={!canManage}
                      label={`启用重定向 ${rule.from || '(未填写)'}`}
                      onChange={(checked) => patch(rule.id, { enabled: checked })}
                    />
                  ),
                },
                ...(canManage
                  ? [
                      {
                        id: 'delete',
                        header: '',
                        headerClassName: 'w-10',
                        cell: (rule: SiteRedirect) => (
                          <button
                            type="button"
                            aria-label={`删除重定向 ${rule.from || '(未填写)'}`}
                            onClick={() => setRules((prev) => prev.filter((r) => r.id !== rule.id))}
                            className="rounded p-1 text-slate-400 transition-colors hover:bg-red-500/10 hover:text-danger-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                          >
                            <Trash2 className="size-3.5" aria-hidden />
                          </button>
                        ),
                      },
                    ]
                  : []),
              ]}
            />
          </div>
        ) : (
          <p className="rounded-lg bg-slate-50 px-3 py-2.5 text-xs text-slate-500">
            暂无重定向规则;路径型如 /old → /new,域名型可将 www.example.com 整域跳转到 https://example.com
          </p>
        )}

        {canManage ? (
          <Button size="sm" variant="secondary" onClick={add}>
            <Plus className="size-3.5" />
            新增规则
          </Button>
        ) : null}
      </div>
    </PaneSection>
  )
}

export default RedirectPane
