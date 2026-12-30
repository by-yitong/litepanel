import type { AppearanceMode, AppearancePrefs } from '../api/types'

/**
 * 外观偏好前端逻辑:默认值/规范化/本地缓存/主题色派生 CSS 变量。
 * 与后端 model.AppearancePrefs 契约一致(docs/api/me-appearance.md)。
 */

export const APPEARANCE_STORAGE_KEY = 'litepanel-appearance'
/** 旧版仅深/浅的主题键:继续写 resolved 值兼容旧逻辑,读作未设置外观时的迁移种子 */
export const LEGACY_THEME_KEY = 'litepanel-theme'

export const DEFAULT_APPEARANCE: AppearancePrefs = {
  mode: 'dark',
  accent: '#2563eb',
  bgImage: '',
  cardOpacity: 100,
  blur: 0,
}

/** 主题色预设(避紫/琥珀/绿;名称仅作无障碍标签) */
export const ACCENT_PRESETS: Array<{ name: string; value: string }> = [
  { name: '蓝', value: '#2563eb' },
  { name: '天蓝', value: '#3a8fd9' },
  { name: '雾蓝', value: '#6b87a3' },
  { name: '钢蓝', value: '#3e6b8f' },
  { name: '砖红', value: '#b04a4a' },
  { name: '玫瑰灰', value: '#a86a72' },
  { name: '灰蓝', value: '#5b6b7f' },
  { name: '墨黑', value: '#23272e' },
]

const HEX_RE = /^#[0-9a-fA-F]{6}$/

export function isValidAccent(value: string): boolean {
  return HEX_RE.test(value)
}

function clamp(value: number, lo: number, hi: number, fallback: number): number {
  if (!Number.isFinite(value)) return fallback
  return Math.min(hi, Math.max(lo, Math.round(value)))
}

/** 规范化任意来源的外观(本地缓存/服务端/部分字段):非法字段回落默认,数值钳制 */
export function normalizeAppearance(input: Partial<AppearancePrefs> | null | undefined): AppearancePrefs {
  const base = { ...DEFAULT_APPEARANCE }
  if (!input) return base
  if (input.mode === 'dark' || input.mode === 'light' || input.mode === 'system') {
    base.mode = input.mode
  }
  if (typeof input.accent === 'string' && isValidAccent(input.accent)) {
    base.accent = input.accent.toLowerCase()
  }
  if (typeof input.bgImage === 'string') {
    base.bgImage = input.bgImage
  }
  if (typeof input.cardOpacity === 'number') {
    base.cardOpacity = clamp(input.cardOpacity, 40, 100, DEFAULT_APPEARANCE.cardOpacity)
  }
  if (typeof input.blur === 'number') {
    base.blur = clamp(input.blur, 0, 24, DEFAULT_APPEARANCE.blur)
  }
  return base
}

/** 读本地缓存外观(防首屏闪烁);无缓存时用旧主题键种子 mode */
export function loadCachedAppearance(): AppearancePrefs {
  try {
    const raw = localStorage.getItem(APPEARANCE_STORAGE_KEY)
    if (raw) return normalizeAppearance(JSON.parse(raw) as Partial<AppearancePrefs>)
    const legacy = localStorage.getItem(LEGACY_THEME_KEY)
    if (legacy === 'light' || legacy === 'dark') {
      return { ...DEFAULT_APPEARANCE, mode: legacy }
    }
  } catch {
    /* 存储不可用/缓存损坏时走默认 */
  }
  return { ...DEFAULT_APPEARANCE }
}

export function cacheAppearance(prefs: AppearancePrefs, resolved: 'dark' | 'light'): void {
  try {
    localStorage.setItem(APPEARANCE_STORAGE_KEY, JSON.stringify(prefs))
    localStorage.setItem(LEGACY_THEME_KEY, resolved)
  } catch {
    /* 隐私模式等存储不可用时仅当前会话生效 */
  }
}

/** mode → 实际深/浅(system 查 matchMedia) */
export function resolveMode(mode: AppearanceMode): 'dark' | 'light' {
  if (mode === 'system') {
    return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
  }
  return mode
}

// ---- 主题色派生 ----

type Rgb = [number, number, number]

function hexToRgb(hex: string): Rgb {
  const n = parseInt(hex.slice(1), 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

function rgbToHex([r, g, b]: Rgb): string {
  const part = (v: number) => Math.round(Math.min(255, Math.max(0, v))).toString(16).padStart(2, '0')
  return `#${part(r)}${part(g)}${part(b)}`
}

/** 向白色混合 amount(0~1)提亮 */
function lighten(rgb: Rgb, amount: number): Rgb {
  return rgb.map((v) => v + (255 - v) * amount) as Rgb
}

/** 向黑色混合 amount(0~1)压暗 */
function darken(rgb: Rgb, amount: number): Rgb {
  return rgb.map((v) => v * (1 - amount)) as Rgb
}

/** 相对亮度(0~1),判断强调墨色需要提亮还是压暗才可读 */
function luminance([r, g, b]: Rgb): number {
  const lin = (v: number) => {
    const s = v / 255
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4)
  }
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
}

/**
 * 由 accent 派生全站 CSS 变量并写入 <html> 内联样式(覆盖 index.css 的 @theme 默认):
 * - blue-400..800 一族:按钮/开关/导航选中/选中底色/焦点环全站随主题色走
 * - accent-ink / accent-ink-hi / ok-ink:深底提亮、浅底压暗,保证文字可读
 * - on-chrome-accent:侧栏上的强调色,随亮暗提亮/压暗
 */
export function applyAccentVars(accent: string, resolved: 'dark' | 'light'): void {
  const rgb = hexToRgb(isValidAccent(accent) ? accent : DEFAULT_APPEARANCE.accent)
  const lum = luminance(rgb)
  const root = document.documentElement.style

  root.setProperty('--color-blue-400', rgbToHex(lighten(rgb, 0.28)))
  root.setProperty('--color-blue-500', rgbToHex(lighten(rgb, 0.1)))
  root.setProperty('--color-blue-600', rgbToHex(rgb))
  root.setProperty('--color-blue-700', rgbToHex(darken(rgb, 0.14)))
  root.setProperty('--color-blue-800', rgbToHex(darken(rgb, 0.26)))

  if (resolved === 'dark') {
    // 深底(#2f2f2f)上:越暗的 accent 提亮越多,目标亮度约 0.32+
    const lift = Math.min(0.62, Math.max(0.18, 0.42 - lum))
    root.setProperty('--color-accent-ink', rgbToHex(lighten(rgb, lift)))
    root.setProperty('--color-accent-ink-hi', rgbToHex(lighten(rgb, Math.min(0.78, lift + 0.18))))
    root.setProperty('--color-ok-ink', rgbToHex(lighten(rgb, lift)))
  } else {
    // 浅底(白)上:越亮的 accent 压暗越多,目标亮度约 0.16-
    const sink = Math.min(0.55, Math.max(0.04, lum - 0.1))
    root.setProperty('--color-accent-ink', rgbToHex(darken(rgb, sink)))
    root.setProperty('--color-accent-ink-hi', rgbToHex(darken(rgb, Math.min(0.68, sink + 0.14))))
    root.setProperty('--color-ok-ink', rgbToHex(darken(rgb, sink)))
  }
  // 侧栏随亮暗同步:深色侧栏提亮、浅色侧栏压暗
  if (resolved === 'dark') {
    const chromeLift = Math.min(0.62, Math.max(0.18, 0.42 - lum))
    root.setProperty('--color-on-chrome-accent', rgbToHex(lighten(rgb, chromeLift)))
  } else {
    const chromeSink = Math.min(0.55, Math.max(0.04, lum - 0.1))
    root.setProperty('--color-on-chrome-accent', rgbToHex(darken(rgb, chromeSink)))
  }
}

/**
 * 把外观写入 DOM:data-theme(深/浅)、accent 变量、毛玻璃参数与背景标记。
 * 背景图本身由 ThemeProvider 的背景层渲染(站内图需带 token 拉 blob),这里只管标记与参数。
 */
export function applyAppearanceToDom(prefs: AppearancePrefs, resolved: 'dark' | 'light'): void {
  const el = document.documentElement
  el.dataset.theme = resolved
  el.dataset.bg = prefs.bgImage ? '1' : '0'
  el.dataset.glass = prefs.cardOpacity < 100 || prefs.blur > 0 ? '1' : '0'
  el.style.setProperty('--lp-card-opacity', String(prefs.cardOpacity / 100))
  el.style.setProperty('--lp-blur', `${prefs.blur}px`)
  applyAccentVars(prefs.accent, resolved)
}
