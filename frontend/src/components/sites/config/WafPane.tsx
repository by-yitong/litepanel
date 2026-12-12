/**
 * 功能页:WAF(站点级防护)。
 * 开关 + 模式二选一(未设置时模式默认取全局 defaultMode);保存 → PUT waf(整对象)。
 * 全局未开启或引擎不可用时面板禁用并说明原因;canManage=false 整页只读。
 */
import { useQuery } from '@tanstack/react-query'
import { Info, TriangleAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { wafApi, wafQk, type WafMode } from '../../../api/waf'
import type { SiteWaf } from '../../../api/types'
import { cn } from '../../../lib/format'
import { WAF_MODE_OPTIONS } from '../../../lib/labels'
import { Switch } from '../../ui/Switch'
import { useToast } from '../../ui/Toast'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

function fromSite(waf: SiteWaf | null, fallbackMode: WafMode): SiteWaf {
  return { enabled: waf?.enabled ?? false, mode: waf?.mode ?? fallbackMode }
}

export function WafPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)

  // 全局状态:引擎可用性 + 全局开关 + 默认模式(模式初始值兜底 detection)
  const statusQuery = useQuery({ queryKey: wafQk.status, queryFn: wafApi.status })
  const defaultMode: WafMode = statusQuery.data?.defaultMode ?? 'detection'

  const [waf, setWaf] = useState<SiteWaf>(() => fromSite(site.waf, 'detection'))

  // site(保存回传)或全局默认模式变化时同步本地态
  useEffect(() => {
    setWaf(fromSite(site.waf, defaultMode))
  }, [site, defaultMode])

  const status = statusQuery.data
  const engineUnavailable = status != null && !status.available
  const globalOff = status != null && !status.globalEnabled
  const controlsDisabled = !canManage || statusQuery.isPending || engineUnavailable || globalOff

  const submit = () => {
    if (waf.enabled && !status?.available) {
      // 双保险:按钮已禁用,理论上不可达
      toast('WAF 引擎不可用,无法开启站点防护', 'error')
      return
    }
    save.mutate({ waf })
  }

  return (
    <PaneSection
      title="WAF 防火墙"
      description="基于 OWASP CRS 规则集防护 SQL 注入、XSS 等常见 Web 攻击;检测模式只记录事件不拦截请求"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} disabled={controlsDisabled} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        {/* 全局状态说明条 */}
        {statusQuery.isError ? (
          <div role="alert" className="flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2.5 text-xs leading-relaxed text-danger-ink">
            <TriangleAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
            <p>WAF 全局状态加载失败:{statusQuery.error instanceof Error ? statusQuery.error.message : '未知错误'}</p>
          </div>
        ) : engineUnavailable ? (
          <div role="status" className="flex items-start gap-2 rounded-lg bg-blue-500/10 px-3 py-2.5 text-xs leading-relaxed text-accent-ink-hi">
            <Info className="mt-0.5 size-3.5 shrink-0 text-accent-ink" aria-hidden />
            <p>当前 Caddy 未包含 WAF 引擎,请通过部署脚本更新为 WAF 增强版后再启用站点防护</p>
          </div>
        ) : globalOff ? (
          <div role="status" className="flex items-start gap-2 rounded-lg bg-blue-500/10 px-3 py-2.5 text-xs leading-relaxed text-accent-ink-hi">
            <Info className="mt-0.5 size-3.5 shrink-0 text-accent-ink" aria-hidden />
            <p>WAF 全局开关未开启,请先在「WAF → 全局设置」中开启后再配置站点</p>
          </div>
        ) : null}

        <div className="flex items-center justify-between gap-3 rounded-lg bg-raised px-3 py-2.5">
          <div className="min-w-0">
            <p className="text-sm font-medium text-slate-700">启用 WAF 防护</p>
            <p className="mt-0.5 text-xs text-slate-400">
              {engineUnavailable || globalOff ? '满足全局条件后可开启' : '关闭后本站不做 WAF 检测'}
            </p>
          </div>
          <Switch
            checked={waf.enabled}
            disabled={controlsDisabled}
            label="启用 WAF 防护"
            onChange={(checked) => setWaf((prev) => ({ ...prev, enabled: checked }))}
          />
        </div>

        <div>
          <p className="lp-label">防护模式</p>
          <div className="mt-1.5 grid grid-cols-1 gap-2 sm:grid-cols-2">
            {WAF_MODE_OPTIONS.map(({ key, label, hint }) => (
              <button
                key={key}
                type="button"
                disabled={controlsDisabled}
                aria-pressed={waf.mode === key}
                onClick={() => setWaf((prev) => ({ ...prev, mode: key }))}
                className={cn(
                  'rounded-lg px-3 py-2.5 text-left transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  'disabled:cursor-not-allowed',
                  waf.mode === key ? 'bg-blue-500/15' : 'hover:bg-raised-hover',
                )}
              >
                <span
                  className={cn(
                    'block text-sm font-medium',
                    waf.mode === key ? 'text-accent-ink-hi' : 'text-slate-700',
                  )}
                >
                  {label}
                </span>
                <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
              </button>
            ))}
          </div>
          <p className="mt-1.5 text-xs text-slate-400">本站未单独选择过模式时,默认跟随全局默认模式</p>
        </div>
      </div>
    </PaneSection>
  )
}

export default WafPane
