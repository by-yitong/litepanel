/**
 * 站点配置大弹窗(v0.8,宝塔式:左侧 13 项导航 + 右侧内容,各页独立保存):
 * - header:主域名 + 类型/HTTPS/手改徽章 + 启用开关(POST /sites/:id/operations,需 manage)
 * - 左 nav 11 项(lucide 图标),右内容区约 70vh 内部滚动;仅挂载当前页
 * - 共享权限(v0.7 矩阵):无 manage 时表单页整页只读,仅网站日志/配置文件(只读)可看
 * - 由父级按需挂载(关闭即卸载),内部 site 状态随保存/启停同步
 */
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  ArrowRightLeft,
  Cpu,
  FileCode,
  FileText,
  FolderOpen,
  Globe,
  ListOrdered,
  Lock,
  Network,
  ScrollText,
  Share2,
  Shield,
  ShieldAlert,
  ShieldCheck,
  type LucideIcon,
} from 'lucide-react'
import { memo, useCallback, useMemo, useState, type ComponentType } from 'react'
import { api, qk } from '../../api/client'
import type { Site, SiteOperation } from '../../api/types'
import { cn } from '../../lib/format'
import { Badge } from '../ui/Badge'
import { Dialog } from '../ui/Dialog'
import { IconButton } from '../ui/Button'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/Toast'
import { ShareDialog } from '../shares/ShareDialog'
import { useMe } from '../../hooks/useMe'
import { effectiveSiteType, httpsModeMeta, siteCanManage, siteTypeBadge } from './site-meta'
import type { PaneProps } from './config/types'
import { AccessPane } from './config/AccessPane'
import { ConfigFilePane } from './config/ConfigFilePane'
import { DirPane } from './config/DirPane'
import { DomainsPane } from './config/DomainsPane'
import { HotlinkPane } from './config/HotlinkPane'
import { IndexDocsPane } from './config/IndexDocsPane'
import { LogsPane } from './config/LogsPane'
import { ProxyPane } from './config/ProxyPane'
import { RedirectPane } from './config/RedirectPane'
import { RewritePane } from './config/RewritePane'
import { RuntimePane } from './config/RuntimePane'
import { SslPane } from './config/SslPane'
import { WafPane } from './config/WafPane'

const NAV_ITEMS: ReadonlyArray<{ key: string; label: string; icon: LucideIcon }> = [
  { key: 'domains', label: '域名管理', icon: Globe },
  { key: 'dir', label: '网站目录', icon: FolderOpen },
  { key: 'runtime', label: '运行环境', icon: Cpu },
  { key: 'rewrite', label: '伪静态', icon: FileCode },
  { key: 'indexDocs', label: '默认文档', icon: ListOrdered },
  { key: 'redirect', label: '重定向', icon: ArrowRightLeft },
  { key: 'proxy', label: '反向代理', icon: Network },
  { key: 'hotlink', label: '防盗链', icon: Shield },
  { key: 'access', label: '访问限制', icon: ShieldCheck },
  { key: 'waf', label: 'WAF', icon: ShieldAlert },
  { key: 'ssl', label: 'SSL', icon: Lock },
  { key: 'config', label: '配置文件', icon: FileText },
  { key: 'logs', label: '网站日志', icon: ScrollText },
]

type PaneKey = (typeof NAV_ITEMS)[number]['key']

/** 各功能页 memo 化:props 为 site/canManage/稳定 onSaved,页内编辑不引发壳重渲染 */
const PANES: Record<PaneKey, ComponentType<PaneProps>> = {
  domains: memo(DomainsPane),
  dir: memo(DirPane),
  runtime: memo(RuntimePane),
  rewrite: memo(RewritePane),
  indexDocs: memo(IndexDocsPane),
  redirect: memo(RedirectPane),
  proxy: memo(ProxyPane),
  hotlink: memo(HotlinkPane),
  access: memo(AccessPane),
  waf: memo(WafPane),
  ssl: memo(SslPane),
  config: memo(ConfigFilePane),
  logs: memo(LogsPane),
}

export interface SiteConfigDialogProps {
  site: Site
  onClose: () => void
}

export function SiteConfigDialog({ site: initialSite, onClose }: SiteConfigDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { me, isAdmin } = useMe()
  const [site, setSite] = useState(initialSite)
  const [active, setActive] = useState<PaneKey>('domains')
  const [togglePending, setTogglePending] = useState(false)
  const [shareOpen, setShareOpen] = useState(false)

  const canManage = siteCanManage(site)
  // 共享入口:属主/管理员且当前不是被共享行(v0.7 同列表口径)
  const canShare = (isAdmin === true || site.ownerUsername === (me?.username ?? null)) && site.shared !== true

  /** 各页保存成功回传最新 Site;列表失效由各页的保存 hook 负责 */
  const handleSaved = useCallback((updated: Site) => setSite(updated), [])

  const toggleMutation = useMutation({
    mutationFn: (operation: SiteOperation) => api.siteOperation(site.id, operation),
    onMutate: () => setTogglePending(true),
    onSuccess: (updated) => {
      // 启停结果由开关呈现,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: qk.sites })
      setSite(updated)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setTogglePending(false),
  })

  const typeMeta = siteTypeBadge(site)
  const httpsMeta = httpsModeMeta[site.httpsMode] ?? { label: site.httpsMode, tone: 'slate' as const }
  const siteType = effectiveSiteType(site)
  // 「运行环境」仅 php 站点显示(其余类型的运行环境在建站时确定,创建后不可改)
  const navItems = useMemo(
    () => (siteType === 'php' ? NAV_ITEMS : NAV_ITEMS.filter((item) => item.key !== 'runtime')),
    [siteType],
  )
  const ActivePane = PANES[active]
  const activeLabel = NAV_ITEMS.find((item) => item.key === active)?.label ?? ''

  return (
    <Dialog
      open
      title={`站点配置 · ${site.domains[0] ?? ''}`}
      description={
        site.shared === true
          ? `被共享站点,权限:${(site.sharedPerms ?? ['view']).join('、')}${canManage ? '' : '(只读)'}`
          : '各页独立保存,保存即重新生成配置并经 caddy validate 后生效'
      }
      onClose={onClose}
      widthClassName="max-w-5xl"
    >
      <div className="space-y-4">
        {/* 状态行:类型 + PHP 版本(仅 php)+ HTTPS + 手改标记 + 共享入口 + 启用开关 */}
        <div className="flex flex-wrap items-center gap-2">
          <Badge tone={typeMeta.tone}>{typeMeta.label}</Badge>
          {siteType === 'php' && site.phpVersion ? (
            <Badge tone="cyan">PHP {site.phpVersion}</Badge>
          ) : null}
          <Badge tone={httpsMeta.tone}>{httpsMeta.label}</Badge>
          {site.rawMode ? <Badge tone="cyan">手改模式</Badge> : null}
          <span className="ml-auto flex items-center gap-2">
            {canShare ? (
              <IconButton label={`共享站点 ${site.domains[0] ?? ''}`} onClick={() => setShareOpen(true)}>
                <Share2 className="size-3.5" />
              </IconButton>
            ) : null}
            <span
              className="flex items-center gap-2 text-xs text-slate-500"
              title={canManage ? undefined : '共享权限不含「修改」,无法启停'}
            >
              启用
              <Switch
                checked={site.enabled}
                disabled={togglePending || !canManage}
                label={`启用站点 ${site.domains[0] ?? ''}`}
                onChange={(checked) => toggleMutation.mutate(checked ? 'enable' : 'disable')}
              />
            </span>
          </span>
        </div>

        {/* 左导航 + 右内容(小屏上下堆叠,md+ 左右分栏,内容区约 70vh 内部滚动) */}
        <div className="flex flex-col gap-4 md:h-[68vh] md:flex-row">
          <nav
            aria-label="站点配置功能页"
            className="lp-scroll -mx-1 flex shrink-0 gap-1 overflow-x-auto px-1 pb-1 md:w-44 md:flex-col md:overflow-x-hidden md:overflow-y-auto md:pb-0"
          >
            {navItems.map(({ key, label, icon: Icon }) => {
              const isActive = key === active
              return (
                <button
                  key={key}
                  type="button"
                  aria-current={isActive ? 'true' : undefined}
                  onClick={() => setActive(key)}
                  className={cn(
                    'inline-flex shrink-0 items-center gap-2 rounded-lg px-3 py-2 text-sm font-medium transition-colors',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                    isActive
                      ? 'bg-blue-600 text-white'
                      : 'text-slate-600 hover:bg-raised-hover hover:text-slate-800',
                  )}
                >
                  <Icon className="size-4 shrink-0" aria-hidden />
                  {label}
                </button>
              )
            })}
          </nav>

          <section aria-label={activeLabel} className="lp-scroll min-w-0 flex-1 md:overflow-y-auto md:pr-1">
            <ActivePane site={site} canManage={canManage} onSaved={handleSaved} />
          </section>
        </div>
      </div>

      {/* 共享管理(site 的 resourceKey 为站点 ID 十进制串) */}
      <ShareDialog
        open={shareOpen}
        resourceType="site"
        resourceKey={String(site.id)}
        resourceName={site.domains[0] ?? ''}
        onClose={() => setShareOpen(false)}
      />
    </Dialog>
  )
}

export default SiteConfigDialog
