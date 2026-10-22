/**
 * 软件商店分类元数据:Docker 目录固定五类(docs/api/store.md,数据库类已迁移至系统软件商店),
 * META 同时服务系统软件商店分类(数据库/缓存);图标按分类语义映射 lucide,
 * 色板只用蓝/青/天蓝/灰/红(禁紫与 amber)。
 */
import type { LucideIcon } from 'lucide-react'
import { Activity, Code2, Database, MemoryStick, Package, Share2, ShieldCheck, Zap } from 'lucide-react'

/** 分类 tab 顺序即展示顺序 */
export const STORE_CATEGORIES = ['开发工具', '运维监控', '文件共享', '安全', '效率'] as const

export interface StoreCategoryMeta {
  icon: LucideIcon
  /** 图标底色(浅色底 + 深色图标 + 细描边) */
  chip: string
}

const CATEGORY_META: Record<string, StoreCategoryMeta> = {
  数据库: { icon: Database, chip: 'bg-blue-500/15 text-accent-ink-hi' },
  开发工具: { icon: Code2, chip: 'bg-cyan-500/15 text-info-ink' },
  运维监控: { icon: Activity, chip: 'bg-sky-500/15 text-info-ink' },
  文件共享: { icon: Share2, chip: 'bg-slate-400/15 text-slate-400' },
  安全: { icon: ShieldCheck, chip: 'bg-red-500/15 text-danger-ink' },
  效率: { icon: Zap, chip: 'bg-zinc-500/15 text-slate-400' },
  缓存: { icon: MemoryStick, chip: 'bg-cyan-500/15 text-info-ink' },
}

const FALLBACK_META: StoreCategoryMeta = {
  icon: Package,
  chip: 'bg-slate-400/15 text-slate-400',
}

/** 分类 → 图标/底色;未知分类回退中性灰 */
export function categoryMeta(category: string): StoreCategoryMeta {
  return CATEGORY_META[category] ?? FALLBACK_META
}
