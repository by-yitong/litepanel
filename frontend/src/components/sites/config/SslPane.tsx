/**
 * 功能页 9:SSL(设计文档第一节表格)。
 * 三模式单选(auto/http/manual),manual 时填证书/私钥路径;保存 → PUT httpsMode/certPath/keyPath。
 * 文案与 SiteDialog 创建表单保持一致。
 */
import { useEffect, useState } from 'react'
import type { SiteHttpsMode } from '../../../api/types'
import { cn } from '../../../lib/format'
import { TextField } from '../../ui/Field'
import { useToast } from '../../ui/Toast'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

const HTTPS_OPTIONS: ReadonlyArray<{ key: SiteHttpsMode; label: string; hint: string }> = [
  { key: 'auto', label: '自动(推荐)', hint: 'certbot 自动签发续期,需域名解析到本机;通配符不支持' },
  { key: 'http', label: '仅 HTTP', hint: '不申请证书,仅明文访问' },
  { key: 'manual', label: '手动证书', hint: '自行填写证书与私钥路径' },
]

export function SslPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const [httpsMode, setHttpsMode] = useState<SiteHttpsMode>(site.httpsMode)
  const [certPath, setCertPath] = useState(site.certPath ?? '')
  const [keyPath, setKeyPath] = useState(site.keyPath ?? '')

  useEffect(() => {
    setHttpsMode(site.httpsMode)
    setCertPath(site.certPath ?? '')
    setKeyPath(site.keyPath ?? '')
  }, [site])

  const submit = () => {
    if (httpsMode === 'manual') {
      if (!certPath.trim() || !keyPath.trim()) {
        toast('手动证书需填写证书路径与私钥路径', 'error')
        return
      }
      save.mutate({ httpsMode, certPath: certPath.trim(), keyPath: keyPath.trim() })
      return
    }
    save.mutate({ httpsMode })
  }

  return (
    <PaneSection
      title="SSL"
      description="HTTPS 证书模式;保存后 Nginx 按新模式重新对外服务"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        <div>
          <p className="lp-label">HTTPS 模式</p>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            {HTTPS_OPTIONS.map(({ key, label, hint }) => (
              <button
                key={key}
                type="button"
                disabled={!canManage}
                aria-pressed={httpsMode === key}
                onClick={() => setHttpsMode(key)}
                className={cn(
                  'rounded-lg px-3 py-2.5 text-left transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  'disabled:cursor-not-allowed',
                  httpsMode === key ? 'bg-blue-500/15' : 'hover:bg-raised-hover',
                )}
              >
                <span
                  className={cn(
                    'block text-sm font-medium',
                    httpsMode === key ? 'text-accent-ink-hi' : 'text-slate-700',
                  )}
                >
                  {label}
                </span>
                <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
              </button>
            ))}
          </div>
        </div>

        {httpsMode === 'manual' ? (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <TextField
              label="证书路径(cert)"
              name="cfg-cert-path"
              placeholder="如 /etc/ssl/certs/site.pem"
              spellCheck={false}
              disabled={!canManage}
              value={certPath}
              onChange={(e) => setCertPath(e.target.value)}
            />
            <TextField
              label="私钥路径(key)"
              name="cfg-key-path"
              placeholder="如 /etc/ssl/private/site.key"
              spellCheck={false}
              disabled={!canManage}
              value={keyPath}
              onChange={(e) => setKeyPath(e.target.value)}
            />
          </div>
        ) : null}
      </div>
    </PaneSection>
  )
}

export default SslPane
