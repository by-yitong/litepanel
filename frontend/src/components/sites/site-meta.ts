import type { BadgeTone } from '../ui/Badge'
import type { SiteHttpsMode, SiteMode, SiteType } from '../../api/types'

/** 类型 tab 顺序与文案(站点页筛选条与建站弹窗共用;docker 项目已迁 Docker 页,不在此列) */
export const SITE_TYPE_TABS: ReadonlyArray<{ key: SiteType; label: string }> = [
  { key: 'proxy', label: '反向代理' },
  { key: 'php', label: 'PHP 项目' },
  { key: 'binary', label: '二进制' },
  { key: 'go', label: 'Go 项目' },
  { key: 'python', label: 'Python 项目' },
  { key: 'node', label: 'Node 项目' },
  { key: 'java', label: 'Java 项目' },
  { key: 'static', label: '静态网站' },
]

/** 站点类型(v0.3 8 种 + v0.10.1 binary)→ 徽章;蓝/青/灰系,禁紫、禁琥珀 */
export const siteTypeMeta: Record<SiteType, { label: string; tone: BadgeTone }> = {
  static: { label: '静态网站', tone: 'cyan' },
  php: { label: 'PHP 项目', tone: 'slate' },
  node: { label: 'Node 项目', tone: 'blue' },
  go: { label: 'Go 项目', tone: 'slate' },
  python: { label: 'Python 项目', tone: 'blue' },
  java: { label: 'Java 项目', tone: 'slate' },
  binary: { label: '二进制', tone: 'slate' },
  docker: { label: 'Docker 项目', tone: 'cyan' },
  proxy: { label: '反向代理', tone: 'blue' },
}

/** 旧版双模式 → 徽章(兼容 v0.2 数据) */
export const siteModeMeta: Record<SiteMode, { label: string; tone: BadgeTone }> = {
  proxy: { label: '反向代理', tone: 'blue' },
  static: { label: '静态网站', tone: 'cyan' },
}

/** HTTPS 模式 → 徽章 */
export const httpsModeMeta: Record<SiteHttpsMode, { label: string; tone: BadgeTone }> = {
  auto: { label: '免费 SSL', tone: 'blue' },
  http: { label: '关闭', tone: 'slate' },
  manual: { label: '手动证书', tone: 'cyan' },
}

/** HTTPS 选项文案(建站弹窗与 SSL 配置页共用;http=关闭为默认,auto/manual 为两个互斥开关) */
export const httpsModeOptionLabel: Record<SiteHttpsMode, string> = {
  http: '关闭',
  auto: '申请免费 SSL',
  manual: '手动上传',
}

/** 旧数据 type 为空串时回退 mode 推导 */
export function effectiveSiteType(site: { type: SiteType; mode: SiteMode }): SiteType {
  return site.type || (site.mode === 'proxy' ? 'proxy' : 'static')
}

/** 站点徽章:type 优先,空串/未知值回退 mode 映射 */
export function siteTypeBadge(site: { type: SiteType; mode: SiteMode }): { label: string; tone: BadgeTone } {
  if (site.type && siteTypeMeta[site.type]) return siteTypeMeta[site.type]
  return siteModeMeta[site.mode] ?? { label: site.type || site.mode, tone: 'slate' }
}

const UPSTREAM_TYPE_SET: ReadonlySet<string> = new Set(['node', 'go', 'python', 'java', 'binary', 'docker', 'proxy'])

/** 该类型是否以上游地址为核心字段(反代/各类应用项目;binary 的 upstream 由后端生成,表单不手填) */
export function siteTypeUsesUpstream(type: SiteType): boolean {
  return UPSTREAM_TYPE_SET.has(type)
}

/** 该类型是否以根目录为核心字段(静态/PHP) */
export function siteTypeUsesRoot(type: SiteType): boolean {
  return type === 'static' || type === 'php'
}

/** v0.11:项目式站点类型(建站走项目表单:启动命令/项目端口/项目路径/运行环境;binary 为 v0.10.1 先行分支) */
export const PROJECT_TYPE_SET: ReadonlySet<SiteType> = new Set(['node', 'go', 'python', 'java', 'binary'])

/** 该类型是否为项目式创建(表单展示上 binary 由独立分支处理) */
export function siteTypeIsProject(type: SiteType): boolean {
  return PROJECT_TYPE_SET.has(type)
}

/** 被共享但后端未回传 sharedPerms 时的兜底(最保守:仅查看) */
export const VIEW_ONLY_PERMS = ['view']

/** v0.7 共享矩阵:非共享行恒可管理;被共享行需 sharedPerms 含 manage */
export function siteCanManage(site: { shared?: boolean; sharedPerms?: string[] }): boolean {
  if (site.shared !== true) return true
  return (site.sharedPerms ?? VIEW_ONLY_PERMS).includes('manage')
}
