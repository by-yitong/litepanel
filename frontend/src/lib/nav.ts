/**
 * 导航白名单唯一权威(v0.10):id = 路由,顺序即默认序,前后端共用此表。
 * `/` 与 `/settings` 固定显示不可隐藏;其余项可被用户菜单偏好隐藏/重排。
 */
import type { LucideIcon } from 'lucide-react'
import {
  Activity,
  CalendarClock,
  Container,
  Database,
  FolderOpen,
  Globe,
  Layers,
  LayoutDashboard,
  ScrollText,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Store,
  Terminal,
  Trash2,
} from 'lucide-react'

export interface NavItem {
  id: string
  label: string
  icon: LucideIcon
  /** 路由前缀精确匹配(概览 `/` 需要) */
  end?: boolean
  /** 固定显示,不可隐藏(`/` 与 `/settings`) */
  fixed?: boolean
  /** 仅管理员可见(当前白名单无此类项,保留扩展语义) */
  adminOnly?: boolean
}

/** 15 项白名单,顺序即默认菜单序(存量 order/hidden 偏好按 id 兼容:未知 id 忽略、新增项追加默认序;v0.10.1 移除 /apps,v0.15 新增 /processes,新增 /trash 回收站;新增 /waf WAF 防火墙) */
export const NAV_ITEMS: readonly NavItem[] = [
  { id: '/', label: '概览', icon: LayoutDashboard, end: true, fixed: true },
  { id: '/sites', label: '站点', icon: Globe },
  { id: '/databases', label: '数据库', icon: Database },
  { id: '/store', label: '软件商店', icon: Store },
  { id: '/docker', label: 'Docker', icon: Container },
  { id: '/processes', label: '进程', icon: Activity, adminOnly: true },
  { id: '/files', label: '文件', icon: FolderOpen },
  { id: '/trash', label: '回收站', icon: Trash2 },
  { id: '/runtimes', label: '运行环境', icon: Layers },
  { id: '/terminal', label: '终端', icon: Terminal },
  { id: '/crons', label: '计划任务', icon: CalendarClock },
  { id: '/logs', label: '操作日志', icon: ScrollText },
  { id: '/waf', label: 'WAF', icon: ShieldAlert },
  { id: '/firewall', label: '防火墙', icon: ShieldCheck },
  { id: '/settings', label: '设置', icon: Settings, fixed: true },
]

/** 菜单偏好(与 /auth/me 的 navPrefs、/me/preferences 契约同形) */
export interface NavPrefsLike {
  order?: string[]
  hidden?: string[]
}

/** 按 order 重排全集(默认序为底 + order 命中项按存储序前置,未知 id 忽略),不过滤 hidden */
function orderNav(prefs?: NavPrefsLike | null): NavItem[] {
  const byId = new Map(NAV_ITEMS.map((item) => [item.id, item]))
  const ordered: NavItem[] = []
  const seen = new Set<string>()
  for (const id of prefs?.order ?? []) {
    const item = byId.get(id)
    if (item && !seen.has(id)) {
      ordered.push(item)
      seen.add(id)
    }
  }
  for (const item of NAV_ITEMS) {
    if (!seen.has(item.id)) ordered.push(item)
  }
  return ordered
}

/**
 * 侧栏合并规则(AppLayout 用):默认序为底;order 命中的按存储序;
 * order 未覆盖的按默认序追加;hidden 过滤(fixed 项不隐藏);未知 id 忽略。
 */
export function mergeNav(prefs?: NavPrefsLike | null): NavItem[] {
  const hidden = new Set(prefs?.hidden ?? [])
  return orderNav(prefs).filter((item) => !(hidden.has(item.id) && !item.fixed))
}

/**
 * 设置页排序全集(不过滤 hidden,隐藏项也要展示并可调整顺序)。
 */
export function sortNavForSettings(prefs?: NavPrefsLike | null): NavItem[] {
  return orderNav(prefs)
}
