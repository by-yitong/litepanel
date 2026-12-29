/**
 * Docker 域名绑定关联逻辑:绑定即 type=docker 站点记录,关联方式与存量数据一致——
 * site.upstreamAppId → Docker 应用(App mode=docker),upstream 为 127.0.0.1:<宿主机端口>;
 * 应用 → 容器靠 app.containerName 与容器名对应。早期未选应用手填 upstream 的存量绑定
 * (upstreamAppId 为空)按 upstream 端口唯一匹配应用的宿主机端口映射兜底显示,
 * 修改保存时会补写 upstreamAppId。匹配不到任何在场容器的绑定归为「未关联容器」单独兜底展示。
 */
import type { App, ContainerInfo, Site } from '../../api/types'
import { effectiveSiteType, VIEW_ONLY_PERMS } from '../sites/site-meta'

export function dockerSitesOf(sites: Site[] | undefined): Site[] {
  return (sites ?? []).filter((site) => effectiveSiteType(site) === 'docker')
}

/** 容器名 → Docker 应用(容器名可能带前导 /,统一剥掉) */
export function appByContainerName(apps: App[] | undefined): Map<string, App> {
  const map = new Map<string, App>()
  for (const app of apps ?? []) {
    if (app.mode === 'docker' && app.containerName) map.set(app.containerName.replace(/^\//, ''), app)
  }
  return map
}

export function containerApp(
  container: ContainerInfo,
  byContainerName: Map<string, App>,
): App | null {
  return byContainerName.get(container.name.replace(/^\//, '')) ?? null
}

/** upstream 的端口部分(127.0.0.1:8080 → 8080;无端口返回 null) */
export function upstreamPort(upstream: string): number | null {
  const match = upstream.trim().match(/:(\d+)$/)
  if (!match) return null
  const port = Number(match[1])
  return port > 0 && port <= 65535 ? port : null
}

/** upstream 的主机部分(127.0.0.1:8080 → 127.0.0.1;解析不出回退 127.0.0.1) */
export function upstreamHost(upstream: string): string {
  const host = upstream.trim().replace(/:\d+$/, '')
  return host || '127.0.0.1'
}

/**
 * 绑定按应用分组:优先 upstreamAppId;为空时按 upstream 端口匹配应用宿主机端口,
 * 仅当恰好一个 Docker 应用映射该端口时才归属,避免误挂。
 */
export function sitesByAppId(sites: Site[], apps: App[] | undefined): Map<number, Site[]> {
  const dockerApps = (apps ?? []).filter((app) => app.mode === 'docker')
  const appIds = new Set(dockerApps.map((app) => app.id))
  const appsByHostPort = new Map<number, App[]>()
  for (const app of dockerApps) {
    for (const mapping of app.ports) {
      if (mapping.protocol !== 'tcp') continue
      const list = appsByHostPort.get(mapping.host) ?? []
      if (!list.includes(app)) list.push(app)
      appsByHostPort.set(mapping.host, list)
    }
  }
  const map = new Map<number, Site[]>()
  for (const site of sites) {
    let appId: number | null = null
    if (site.upstreamAppId != null && appIds.has(site.upstreamAppId)) {
      appId = site.upstreamAppId
    } else if (site.upstreamAppId == null) {
      const port = upstreamPort(site.upstream)
      const candidates = port != null ? (appsByHostPort.get(port) ?? []) : []
      if (candidates.length === 1) appId = candidates[0].id
    }
    if (appId == null) continue
    const list = map.get(appId) ?? []
    list.push(site)
    map.set(appId, list)
  }
  return map
}

/**
 * 未关联容器的存量绑定:归属应用不在场(容器已删/应用已删/从未关联)时兜底展示,
 * 保证去掉独立「绑定域名」tab 后存量绑定仍可见可管。presentAppIds 为空集时全部视为未关联。
 */
export function orphanDockerSites(
  sites: Site[],
  apps: App[] | undefined,
  presentAppIds: ReadonlySet<number>,
): Site[] {
  const grouped = sitesByAppId(sites, apps)
  const placed = new Set<number>()
  for (const [appId, list] of grouped) {
    if (!presentAppIds.has(appId)) continue
    for (const site of list) placed.add(site.id)
  }
  return sites.filter((site) => !placed.has(site.id))
}

/** 绑定访问地址:协议与端口按站点配置(HTTPS 开启走 https + httpsPort,否则 http + listenPort) */
export function siteVisitUrl(site: Site, domain: string): string | null {
  const d = domain.trim()
  if (!d) return null
  if (/^https?:\/\//i.test(d)) return d
  if (d.startsWith(':')) return `http://${window.location.hostname}${d}`
  const https = site.httpsMode !== 'http'
  const scheme = https ? 'https' : 'http'
  // 域名本身已带端口时不再拼监听端口
  if (/:\d+$/.test(d)) return `${scheme}://${d}`
  const port = https ? site.httpsPort : site.listenPort
  const defaultPort = https ? 443 : 80
  return port > 0 && port !== defaultPort ? `${scheme}://${d}:${port}` : `${scheme}://${d}`
}

/** 解绑权限:非共享恒可;被共享需 sharedPerms 含 delete(与原绑定域名 tab 一致) */
export function siteCanDelete(site: Site): boolean {
  if (site.shared !== true) return true
  return (site.sharedPerms ?? VIEW_ONLY_PERMS).includes('delete')
}

/** 单个应用的全部绑定(配置分区管理首个,其余存量绑定行内展示) */
export function boundSitesForApp(sites: Site[] | undefined, app: App): Site[] {
  return sitesByAppId(dockerSitesOf(sites), [app]).get(app.id) ?? []
}
