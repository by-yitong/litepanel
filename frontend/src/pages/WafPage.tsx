/**
 * /waf:WAF 防火墙(概览 / 站点防护 / 防护事件 / 全局设置 四分区)。
 * tab 互斥挂载(切走即卸载,查询与筛选状态互不残留),tab 状态同步到 URL ?tab=,
 * 非法值回落默认(概览)。全局设置的写操作仅 admin,事件清空同样仅 admin。
 */
import { useCallback } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Tabs, TabsList, TabsTrigger } from '../components/ui/Tabs'
import { WafEventsTab } from './waf/WafEventsTab'
import { WafOverviewTab } from './waf/WafOverviewTab'
import { WafSettingsTab } from './waf/WafSettingsTab'
import { WafSitesTab } from './waf/WafSitesTab'

const WAF_TABS = [
  { key: 'overview', label: '概览' },
  { key: 'sites', label: '站点防护' },
  { key: 'events', label: '防护事件' },
  { key: 'settings', label: '全局设置' },
] as const

type WafTab = (typeof WAF_TABS)[number]['key']

export default function WafPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const tabParam = searchParams.get('tab')
  const activeTab: WafTab = WAF_TABS.find((tab) => tab.key === tabParam)?.key ?? 'overview'

  const switchTab = useCallback(
    (key: string) => {
      // 默认概览不带参数,保持 URL 干净
      setSearchParams(key === 'overview' ? {} : { tab: key }, { replace: true })
    },
    [setSearchParams],
  )

  /** 站点防护信息条「去全局设置」跳转 */
  const goSettings = useCallback(() => switchTab('settings'), [switchTab])

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">WAF 防火墙</h1>
          <p className="mt-1 text-sm text-slate-500">Web 应用防火墙 · 基于 OWASP CRS 规则集</p>
        </div>
      </header>

      <Tabs value={activeTab} onValueChange={switchTab}>
        <TabsList aria-label="WAF 功能分区">
          {WAF_TABS.map(({ key, label }) => (
            <TabsTrigger key={key} value={key}>
              {label}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      {/* tab 内容互斥挂载:切走即卸载,查询与本地状态互不残留 */}
      {activeTab === 'overview' ? <WafOverviewTab /> : null}
      {activeTab === 'sites' ? <WafSitesTab onGoSettings={goSettings} /> : null}
      {activeTab === 'events' ? <WafEventsTab /> : null}
      {activeTab === 'settings' ? <WafSettingsTab /> : null}
    </div>
  )
}
