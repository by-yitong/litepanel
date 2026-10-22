/**
 * 功能页 8:访问限制(设计文档第一节表格)。
 * 模式单选(关闭/白名单/黑名单)+ IP/CIDR 列表(每行一个);保存 → PUT accessCtl(整对象)。
 */
import { useEffect, useState } from 'react'
import type { SiteAccessCtl } from '../../../api/types'
import { cn } from '../../../lib/format'
import { useToast } from '../../ui/Toast'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

const MODE_OPTIONS: ReadonlyArray<{ key: SiteAccessCtl['mode']; label: string; hint: string }> = [
  { key: 'off', label: '关闭', hint: '不做访问限制' },
  { key: 'allow', label: '白名单', hint: '仅列表内 IP 可访问,其余 403' },
  { key: 'deny', label: '黑名单', hint: '列表内 IP 拒绝访问,其余放行' },
]

/** 宽松的 IPv4/IPv6/CIDR 形状校验(权威校验在后端 net.ParseIP/ParseCIDR) */
const IP_SHAPE_RE = /^[0-9a-fA-F.:]+(\/\d{1,3})?$/

export function AccessPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const [mode, setMode] = useState<SiteAccessCtl['mode']>(site.accessCtl?.mode ?? 'off')
  const [ipsText, setIpsText] = useState((site.accessCtl?.ips ?? []).join('\n'))

  useEffect(() => {
    setMode(site.accessCtl?.mode ?? 'off')
    setIpsText((site.accessCtl?.ips ?? []).join('\n'))
  }, [site])

  const submit = () => {
    const ips = ipsText
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean)
    if (mode !== 'off') {
      if (ips.length === 0) {
        toast('白/黑名单模式下需至少填写一个 IP 或 CIDR', 'error')
        return
      }
      if (ips.length > 50) {
        toast('IP 列表最多 50 条', 'error')
        return
      }
      const bad = ips.find((ip) => !IP_SHAPE_RE.test(ip))
      if (bad) {
        toast(`「${bad}」不是合法的 IPv4/IPv6 地址或 CIDR`, 'error')
        return
      }
    }
    save.mutate({ accessCtl: { mode, ips } })
  }

  return (
    <PaneSection
      title="访问限制"
      description="按来源 IP 放行或拦截访问;保存后立即生效"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        <div>
          <p className="lp-label">模式</p>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            {MODE_OPTIONS.map(({ key, label, hint }) => (
              <button
                key={key}
                type="button"
                disabled={!canManage}
                aria-pressed={mode === key}
                onClick={() => setMode(key)}
                className={cn(
                  'rounded-lg px-3 py-2.5 text-left transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  'disabled:cursor-not-allowed',
                  mode === key ? 'bg-blue-500/15' : 'hover:bg-raised-hover',
                )}
              >
                <span
                  className={cn(
                    'block text-sm font-medium',
                    mode === key ? 'text-accent-ink-hi' : 'text-slate-700',
                  )}
                >
                  {label}
                </span>
                <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
              </button>
            ))}
          </div>
        </div>

        <div>
          <label htmlFor="cfg-acl-ips" className="lp-label">
            IP / CIDR 列表
          </label>
          <textarea
            id="cfg-acl-ips"
            className="lp-input min-h-32 resize-y font-mono text-xs"
            rows={5}
            spellCheck={false}
            disabled={!canManage}
            placeholder={'每行一个,支持单 IP 与网段:\n192.168.1.10\n10.0.0.0/8\n203.0.113.7'}
            value={ipsText}
            onChange={(e) => setIpsText(e.target.value)}
          />
          <p className="mt-1.5 text-xs text-slate-400">每行一个,最多 50 条;模式为「关闭」时列表仅保存不生效</p>
        </div>
      </div>
    </PaneSection>
  )
}

export default AccessPane
