import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { api } from '../../api/client'
import type { AppearanceMode, AppearancePrefs } from '../../api/types'
import {
  applyAppearanceToDom,
  cacheAppearance,
  loadCachedAppearance,
  normalizeAppearance,
} from '../../lib/appearance'

export type Theme = 'dark' | 'light'

interface ThemeContextValue {
  /** 实际生效的深/浅(mode=system 时按操作系统解析) */
  theme: Theme
  /** 用户选择的外观模式 */
  mode: AppearanceMode
  /** 当前完整外观(模式/主题色/背景/透明度/模糊) */
  appearance: AppearancePrefs
  /** 头像菜单深/浅切换:切到与当前相反的显式模式并同步保存到服务端 */
  toggle: () => void
  /** 实时预览 + 防抖保存(500ms 合并连续调整,如滑杆拖动);immediate 时立即保存 */
  updateAppearance: (partial: Partial<AppearancePrefs>, opts?: { immediate?: boolean }) => void
  /** 登录后应用服务端外观(authMe);每用户仅同步一次,避免保存后 refetch 回滚本地预览 */
  applyServerAppearance: (userId: number, prefs: AppearancePrefs | null) => void
  /** 最近一次保存失败信息(成功后清空);本地预览保留不回滚 */
  saveError: string | null
}

const ThemeContext = createContext<ThemeContextValue | null>(null)

const SAVE_DEBOUNCE_MS = 500

function systemPrefersLight(): boolean {
  return window.matchMedia('(prefers-color-scheme: light)').matches
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [appearance, setAppearance] = useState<AppearancePrefs>(loadCachedAppearance)
  const [systemLight, setSystemLight] = useState<boolean>(systemPrefersLight)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [bgUrl, setBgUrl] = useState<string | null>(null)

  const saveTimer = useRef<number | null>(null)
  const pendingSave = useRef<AppearancePrefs | null>(null)
  const syncedUserId = useRef<number | null>(null)
  const appearanceRef = useRef(appearance)
  appearanceRef.current = appearance

  const theme: Theme =
    appearance.mode === 'system' ? (systemLight ? 'light' : 'dark') : appearance.mode

  // 跟随系统:监听操作系统深/浅变化
  useEffect(() => {
    const mq = window.matchMedia('(prefers-color-scheme: light)')
    const onChange = (e: MediaQueryListEvent) => setSystemLight(e.matches)
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [])

  // 外观 → DOM(data-theme/accent 变量/毛玻璃参数)+ 本地缓存防闪烁
  useEffect(() => {
    applyAppearanceToDom(appearance, theme)
    cacheAppearance(appearance, theme)
  }, [appearance, theme])

  // 背景图:外链直用;站内上传图带 token 拉 blob 转 object URL(CSS 背景无法带 Authorization)
  useEffect(() => {
    const bg = appearance.bgImage
    if (!bg) {
      setBgUrl(null)
      return
    }
    if (!bg.startsWith('/api/v1/backgrounds/')) {
      setBgUrl(bg)
      return
    }
    let cancelled = false
    let objectUrl: string | null = null
    api
      .backgroundBlob(bg)
      .then((blob) => {
        if (cancelled) return
        objectUrl = URL.createObjectURL(blob)
        setBgUrl(objectUrl)
      })
      .catch(() => {
        if (!cancelled) setBgUrl(null)
      })
    return () => {
      cancelled = true
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [appearance.bgImage])

  const flushSave = useCallback(() => {
    const prefs = pendingSave.current
    pendingSave.current = null
    if (!prefs) return
    api
      .updateMyAppearance(prefs)
      .then(() => setSaveError(null))
      .catch((err: unknown) => {
        setSaveError(err instanceof Error ? err.message : '外观保存失败,请重试')
      })
  }, [])

  const updateAppearance = useCallback(
    (partial: Partial<AppearancePrefs>, opts?: { immediate?: boolean }) => {
      const next = normalizeAppearance({ ...appearanceRef.current, ...partial })
      setAppearance(next)
      pendingSave.current = next
      if (saveTimer.current != null) window.clearTimeout(saveTimer.current)
      if (opts?.immediate) {
        flushSave()
      } else {
        saveTimer.current = window.setTimeout(flushSave, SAVE_DEBOUNCE_MS)
      }
    },
    [flushSave],
  )

  const toggle = useCallback(() => {
    const current = appearanceRef.current
    const resolved: Theme =
      current.mode === 'system' ? (systemPrefersLight() ? 'light' : 'dark') : current.mode
    updateAppearance({ mode: resolved === 'dark' ? 'light' : 'dark' }, { immediate: true })
  }, [updateAppearance])

  const applyServerAppearance = useCallback((userId: number, prefs: AppearancePrefs | null) => {
    if (syncedUserId.current === userId) return
    syncedUserId.current = userId
    // 服务端未设置(null):保留本地缓存/旧主题键迁移结果,首次调整时再落库
    if (prefs) setAppearance(normalizeAppearance(prefs))
  }, [])

  const value = useMemo(
    () => ({
      theme,
      mode: appearance.mode,
      appearance,
      toggle,
      updateAppearance,
      applyServerAppearance,
      saveError,
    }),
    [theme, appearance, toggle, updateAppearance, applyServerAppearance, saveError],
  )

  return (
    <ThemeContext.Provider value={value}>
      {/* 全站背景层:图片 cover 铺满 + 主题色遮罩压暗/压亮,保证前景文字可读 */}
      {bgUrl ? (
        <div aria-hidden className="lp-bg-layer">
          <div className="lp-bg-image" style={{ backgroundImage: `url("${bgUrl}")` }} />
          <div className="lp-bg-mask" />
        </div>
      ) : null}
      {children}
    </ThemeContext.Provider>
  )
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext)
  if (!ctx) {
    throw new Error('useTheme 必须在 ThemeProvider 内使用')
  }
  return ctx
}
