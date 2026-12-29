/**
 * 功能页 1:域名管理(设计文档第一节表格)。
 * 首项为主域名(不可删除/不可改),其余可逐条删除、逐条添加;
 * 站点监听端口/HTTPS 端口与域名同页编辑(空 = 默认 80/443);
 * DNS 检测复用 GET /sites/dns-check(检测主域名);保存 → PUT domains + listenPort/httpsPort。
 */
import { Network, Plus, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '../../../api/client'
import type { DnsCheck } from '../../../api/types'
import { Badge } from '../../ui/Badge'
import { Button } from '../../ui/Button'
import { useToast } from '../../ui/Toast'
import { parseSitePortText, SitePortFields, validateSitePortText } from '../SitePortFields'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

/** 域名解析检测结果(紧凑版,SiteDialog 同语义) */
function DnsResult({ result }: { result: DnsCheck }) {
  const resolvedText = result.resolved.length > 0 ? result.resolved.join('、') : '无解析记录'
  if (result.match === true) {
    return <p className="text-ok-ink">已指向本机 · 解析:{resolvedText}</p>
  }
  if (result.match === false) {
    const localText = [...result.localIps, result.publicIp].filter(Boolean).join('、') || '未知'
    return (
      <>
        <p className="text-danger-ink">未指向本机 · 解析:{resolvedText}</p>
        <p className="text-danger-ink">本机 IP:{localText}</p>
      </>
    )
  }
  return <p>无法判定是否指向本机 · 解析:{resolvedText}</p>
}

export function DomainsPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const [domains, setDomains] = useState<string[]>(site.domains)
  const [listenPort, setListenPort] = useState(site.listenPort ? String(site.listenPort) : '')
  const [httpsPort, setHttpsPort] = useState(site.httpsPort ? String(site.httpsPort) : '')
  const [portErrors, setPortErrors] = useState<{ listenPort?: string; httpsPort?: string }>({})
  const [draft, setDraft] = useState('')
  const [dnsChecking, setDnsChecking] = useState(false)
  const [dnsResult, setDnsResult] = useState<DnsCheck | null>(null)
  const [dnsError, setDnsError] = useState<string | null>(null)

  // 站点对象更新(保存/启停后)即回同步服务端值
  useEffect(() => {
    setDomains(site.domains)
    setListenPort(site.listenPort ? String(site.listenPort) : '')
    setHttpsPort(site.httpsPort ? String(site.httpsPort) : '')
    setPortErrors({})
  }, [site])

  const add = () => {
    const value = draft.trim()
    if (!value) return
    if (/\s/.test(value)) {
      toast('域名不能包含空格', 'error')
      return
    }
    if (domains.includes(value)) {
      toast(`「${value}」已存在`, 'error')
      return
    }
    setDomains((prev) => [...prev, value])
    setDraft('')
  }

  const remove = (index: number) => {
    if (index === 0) return
    setDomains((prev) => prev.filter((_, i) => i !== index))
  }

  const submit = () => {
    if (domains.length === 0) {
      toast('请至少保留一个域名', 'error')
      return
    }
    if (domains.some((d) => /\s/.test(d))) {
      toast('域名不能包含空格', 'error')
      return
    }
    const nextPortErrors = {
      listenPort: validateSitePortText(listenPort) ?? undefined,
      httpsPort: validateSitePortText(httpsPort) ?? undefined,
    }
    setPortErrors(nextPortErrors)
    if (nextPortErrors.listenPort || nextPortErrors.httpsPort) return
    save.mutate({
      domains,
      listenPort: parseSitePortText(listenPort),
      httpsPort: parseSitePortText(httpsPort),
    })
  }

  const runDnsCheck = async () => {
    const target = domains[0] ?? ''
    if (!target) return
    setDnsChecking(true)
    setDnsResult(null)
    setDnsError(null)
    try {
      setDnsResult(await api.dnsCheck(target))
    } catch (err) {
      setDnsError(err instanceof Error ? err.message : '检测失败')
    } finally {
      setDnsChecking(false)
    }
  }

  return (
    <PaneSection
      title="域名管理"
      description="首项为主域名,其余为别名"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        {canManage ? (
          <div className="flex gap-2">
            <input
              className="lp-input min-w-0 flex-1"
              aria-label="添加域名"
              placeholder="添加别名域名,如 www.example.com"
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
          {domains.map((domain, i) => (
            <li
              key={domain}
              className="flex items-center justify-between gap-2 rounded-lg bg-raised px-3 py-2"
            >
              <span className="flex min-w-0 items-center gap-2">
                <span className="truncate font-mono text-xs text-slate-800" title={domain}>
                  {domain}
                </span>
                {i === 0 ? <Badge tone="blue">主域名</Badge> : <Badge tone="slate">别名</Badge>}
              </span>
              {canManage && i > 0 ? (
                <button
                  type="button"
                  aria-label={`删除别名 ${domain}`}
                  onClick={() => remove(i)}
                  className="shrink-0 rounded p-1 text-slate-400 transition-colors hover:bg-slate-200/60 hover:text-danger-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                >
                  <X className="size-3.5" aria-hidden />
                </button>
              ) : null}
            </li>
          ))}
          {domains.length === 0 ? <li className="px-1 text-xs text-slate-400">暂无域名</li> : null}
        </ul>

        <SitePortFields
          listenPort={listenPort}
          httpsPort={httpsPort}
          listenPortError={portErrors.listenPort}
          httpsPortError={portErrors.httpsPort}
          disabled={!canManage}
          onChange={(field, value) => {
            if (field === 'listenPort') setListenPort(value)
            else setHttpsPort(value)
            setPortErrors((prev) => ({ ...prev, [field]: undefined }))
          }}
        />

        <div className="rounded-lg bg-slate-50 px-3 py-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="text-sm font-medium text-slate-700">域名解析检测</p>
              <p className="mt-0.5 truncate text-xs text-slate-400">
                {domains[0] ? `检测主域名 ${domains[0]} 是否指向本机` : '暂无主域名可检测'}
              </p>
            </div>
            <Button
              size="sm"
              variant="secondary"
              disabled={!domains[0]}
              loading={dnsChecking}
              onClick={() => void runDnsCheck()}
            >
              <Network className="size-3.5" />
              检测解析
            </Button>
          </div>
          {dnsResult || dnsError ? (
            <div className="mt-2.5 space-y-0.5 text-xs">
              {dnsError ? (
                <p className="text-danger-ink">检测失败:{dnsError}</p>
              ) : dnsResult ? (
                <DnsResult result={dnsResult} />
              ) : null}
            </div>
          ) : null}
        </div>
      </div>
    </PaneSection>
  )
}

export default DomainsPane
