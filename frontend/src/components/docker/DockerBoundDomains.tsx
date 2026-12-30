/**
 * 行内已绑定域名:每个绑定一行,域名按其 HTTPS/监听端口配置拼成可点击地址;
 * 未绑定时不渲染,不占版面(绑定入口只在行操作菜单里)。
 */
import { Globe } from 'lucide-react'
import type { Site } from '../../api/types'
import { cn } from '../../lib/format'
import { Badge } from '../ui/Badge'
import { siteVisitUrl } from './docker-domain'

export function DockerBoundDomains({ sites }: { sites: Site[] }) {
  if (sites.length === 0) return null
  return (
    <span className="mt-0.5 block space-y-0.5">
      {sites.map((site) => (
        <span key={site.id} className="block space-y-0.5">
          {site.domains.map((domain, i) => {
            const url = siteVisitUrl(site, domain)
            return (
              <span key={`${domain}-${i}`} className="flex min-w-0 items-center gap-1">
                <Globe className="size-3 shrink-0 text-accent-ink" aria-hidden />
                {url ? (
                  <a
                    href={url}
                    target="_blank"
                    rel="noreferrer"
                    title={`访问 ${url}`}
                    className={cn(
                      'min-w-0 truncate text-xs transition-colors hover:text-accent-ink hover:underline',
                      site.enabled ? 'text-accent-ink' : 'text-slate-400',
                    )}
                  >
                    {domain}
                  </a>
                ) : (
                  <span className="min-w-0 truncate text-xs text-slate-500">{domain}</span>
                )}
                {i === 0 && !site.enabled ? (
                  <span className="shrink-0 text-[11px] text-slate-400">已停用</span>
                ) : null}
                {i === 0 && site.shared ? <Badge tone="cyan">共享</Badge> : null}
              </span>
            )
          })}
        </span>
      ))}
    </span>
  )
}
