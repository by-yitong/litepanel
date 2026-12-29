/**
 * 功能页 6:反向代理(设计文档第一节表格)。
 * 上游区(upstream 型站点:upstream 编辑 + 关联应用选择,沿用 SiteDialog 逻辑);
 * 路径规则表(path 前缀 → target、启停、删除)+ 新增。保存 → PUT upstream/upstreamAppId/proxyRules。
 */
import { useQuery } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { api, qk } from '../../../api/client'
import type { App, SiteProxyRule } from '../../../api/types'
import { Button } from '../../ui/Button'
import { DataTable } from '../../ui/DataTable'
import { TextField } from '../../ui/Field'
import { SelectField } from '../../ui/Field'
import { Switch } from '../../ui/Switch'
import { useToast } from '../../ui/Toast'
import { effectiveSiteType, siteTypeUsesUpstream } from '../site-meta'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

const MAX_RULES = 20

/** Docker 应用选项文案:应用名 + 端口映射(与 SiteDialog 一致) */
function dockerAppOptionLabel(app: App): string {
  if (app.ports.length === 0) return `${app.name}(无端口映射)`
  return `${app.name}(${app.ports.map((p) => `${p.host}:${p.container}`).join(', ')})`
}

let tempId = 0
function nextTempId(): number {
  tempId -= 1
  return tempId
}

export function ProxyPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const type = effectiveSiteType(site)
  const usesUpstream = siteTypeUsesUpstream(type)

  const appsQuery = useQuery({ queryKey: qk.apps, queryFn: api.listApps, staleTime: 60_000 })
  const apps = useMemo(() => appsQuery.data ?? [], [appsQuery.data])
  const localApps = useMemo(() => apps.filter((a) => a.mode === 'local'), [apps])
  const dockerApps = useMemo(() => apps.filter((a) => a.mode === 'docker'), [apps])
  const appOptions = type === 'docker' ? dockerApps : type === 'proxy' ? apps : localApps

  const [upstream, setUpstream] = useState(site.upstream ?? '')
  const [upstreamAppId, setUpstreamAppId] = useState(
    site.upstreamAppId != null ? String(site.upstreamAppId) : '',
  )
  const [rules, setRules] = useState<SiteProxyRule[]>(site.proxyRules ?? [])

  useEffect(() => {
    setUpstream(site.upstream ?? '')
    setUpstreamAppId(site.upstreamAppId != null ? String(site.upstreamAppId) : '')
    setRules(site.proxyRules ?? [])
  }, [site])

  const patch = (id: number, changes: Partial<SiteProxyRule>) => {
    setRules((prev) => prev.map((r) => (r.id === id ? { ...r, ...changes } : r)))
  }

  /** 关联应用:docker 选择后自动填入首个主机端口映射(与 SiteDialog 一致) */
  const onAppSelect = (value: string) => {
    let upstreamPatch: string | null = null
    if (type === 'docker' && value) {
      const app = dockerApps.find((a) => String(a.id) === value)
      const port = app?.ports?.[0]
      if (port) upstreamPatch = `127.0.0.1:${port.host}`
    }
    setUpstreamAppId(value)
    if (upstreamPatch !== null) setUpstream(upstreamPatch)
  }

  const addRule = () => {
    if (rules.length >= MAX_RULES) {
      toast(`最多 ${MAX_RULES} 条规则`, 'error')
      return
    }
    setRules((prev) => [...prev, { id: nextTempId(), path: '', target: '', enabled: true }])
  }

  const submit = () => {
    for (const r of rules) {
      const path = r.path.trim()
      const target = r.target.trim()
      if (!path.startsWith('/') || path.length < 2) {
        toast(`路径「${path || '(空)'}」须以 / 开头且至少两个字符(如 /api/*)`, 'error')
        return
      }
      if (!target) {
        toast('存在未填写目标的规则,请补全或删除', 'error')
        return
      }
    }
    const payload: Parameters<typeof save.mutate>[0] = {
      proxyRules: rules.map((r) => ({
        ...r,
        path: r.path.trim(),
        target: r.target.trim(),
        id: r.id > 0 ? r.id : 0,
      })),
    }
    if (usesUpstream) {
      if (!upstream.trim()) {
        toast('请输入上游地址', 'error')
        return
      }
      payload.upstream = upstream.trim()
      payload.upstreamAppId = upstreamAppId ? Number(upstreamAppId) : null
    }
    save.mutate(payload)
  }

  return (
    <PaneSection
      title="反向代理"
      description={usesUpstream ? '上游地址与路径代理规则;保存后立即生效' : '将指定路径前缀的请求转发到其他服务;保存后立即生效'}
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        {usesUpstream ? (
          <div className="space-y-4 rounded-lg bg-slate-50 px-3 py-3">
            <p className="text-sm font-medium text-slate-700">上游</p>
            <TextField
              label="上游地址"
              name="cfg-upstream"
              placeholder="127.0.0.1:3000"
              spellCheck={false}
              className="font-mono text-xs"
              disabled={!canManage}
              value={upstream}
              onChange={(e) => setUpstream(e.target.value)}
            />
            <SelectField
              label="关联应用(可选)"
              name="cfg-upstream-app"
              hint={
                appsQuery.isPending
                  ? '应用列表加载中…'
                  : type === 'docker'
                    ? '选择后自动填入该应用首个主机端口映射'
                    : type === 'proxy'
                      ? '全部面板应用,可选'
                      : '仅列出本地运行的应用,可选'
              }
              disabled={!canManage}
              value={upstreamAppId}
              onChange={(e) => onAppSelect(e.target.value)}
            >
              <option value="">不关联</option>
              {appOptions.map((app) => (
                <option key={app.id} value={app.id}>
                  {type === 'docker' ? dockerAppOptionLabel(app) : app.name}
                </option>
              ))}
            </SelectField>
          </div>
        ) : null}

        <div className="space-y-2">
          <p className="text-sm font-medium text-slate-700">路径代理规则</p>
          {rules.length > 0 ? (
            <div className="-mx-1 overflow-x-auto px-1">
              {/* 行内编辑表:不给 accessor,避免编辑中排序重排;规则顺序即展示顺序 */}
              <DataTable
                data={rules}
                rowKey={(rule) => rule.id}
                className="w-full min-w-[520px]"
                columns={[
                  {
                    id: 'path',
                    header: '路径前缀',
                    headerClassName: 'w-40',
                    cell: (rule) => (
                      <input
                        className="lp-input px-2 py-1 font-mono text-xs"
                        aria-label="代理路径前缀"
                        placeholder="/api/*"
                        spellCheck={false}
                        disabled={!canManage}
                        value={rule.path}
                        onChange={(e) => patch(rule.id, { path: e.target.value })}
                      />
                    ),
                  },
                  {
                    id: 'target',
                    header: '转发目标',
                    cell: (rule) => (
                      <input
                        className="lp-input px-2 py-1 font-mono text-xs"
                        aria-label="代理转发目标"
                        placeholder="127.0.0.1:3000 或 http(s)://…"
                        spellCheck={false}
                        disabled={!canManage}
                        value={rule.target}
                        onChange={(e) => patch(rule.id, { target: e.target.value })}
                      />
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
                        label={`启用路径代理 ${rule.path || '(未填写)'}`}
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
                          cell: (rule: SiteProxyRule) => (
                            <button
                              type="button"
                              aria-label={`删除路径代理 ${rule.path || '(未填写)'}`}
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
              暂无路径规则;如将 /api/* 转发到 127.0.0.1:3000,其余请求仍走站点本身
            </p>
          )}
          {canManage ? (
            <Button size="sm" variant="secondary" onClick={addRule}>
              <Plus className="size-3.5" />
              新增规则
            </Button>
          ) : null}
        </div>
      </div>
    </PaneSection>
  )
}

export default ProxyPane
