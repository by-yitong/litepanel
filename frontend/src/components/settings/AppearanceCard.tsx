import {
  Check,
  Image as ImageIcon,
  Link2,
  Monitor,
  Moon,
  RotateCcw,
  Sun,
  Trash2,
  Upload,
  type LucideIcon,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '../../api/client'
import type { AppearanceMode } from '../../api/types'
import { ACCENT_PRESETS, DEFAULT_APPEARANCE, isValidAccent } from '../../lib/appearance'
import { cn } from '../../lib/format'
import { Button } from '../ui/Button'
import { Card, CardBody, CardHeader } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { useTheme } from '../ui/ThemeProvider'
import { useToast } from '../ui/Toast'

/**
 * 外观设置卡(所有登录用户):模式/主题色/背景图/卡片透明度/毛玻璃模糊。
 * 任何调整经 ThemeProvider 实时预览全站生效并防抖保存到服务端(按用户隔离);
 * 保存失败在卡内提示,本地预览保留。
 */

const MODES: Array<{ key: AppearanceMode; label: string; icon: LucideIcon }> = [
  { key: 'dark', label: '深色', icon: Moon },
  { key: 'light', label: '浅色', icon: Sun },
  { key: 'system', label: '跟随系统', icon: Monitor },
]

const MAX_BG_EDGE = 1920
const MAX_BG_BYTES = 8 << 20

/** 上传前客户端压缩:长边 ≤1920 转 JPEG,质量阶梯下探至 ≤8MB;返回 base64 与 mime */
async function compressBackground(file: File): Promise<{ data: string; mime: string }> {
  const url = URL.createObjectURL(file)
  try {
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image()
      el.onload = () => resolve(el)
      el.onerror = () => reject(new Error('图片读取失败,请换一张试试'))
      el.src = url
    })
    const scale = Math.min(1, MAX_BG_EDGE / Math.max(img.naturalWidth, img.naturalHeight))
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(img.naturalWidth * scale))
    canvas.height = Math.max(1, Math.round(img.naturalHeight * scale))
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('浏览器不支持图片处理')
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
    for (const quality of [0.85, 0.7, 0.55, 0.4]) {
      const blob = await new Promise<Blob | null>((resolve) =>
        canvas.toBlob(resolve, 'image/jpeg', quality),
      )
      if (blob && blob.size <= MAX_BG_BYTES) {
        const bytes = new Uint8Array(await blob.arrayBuffer())
        let binary = ''
        for (let i = 0; i < bytes.length; i += 0x8000) {
          binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
        }
        return { data: btoa(binary), mime: 'image/jpeg' }
      }
    }
    throw new Error('图片压缩后仍超过 8MB,请换一张小一点的')
  } finally {
    URL.revokeObjectURL(url)
  }
}

export function AppearanceCard() {
  const { appearance, updateAppearance, saveError } = useTheme()
  const { toast } = useToast()
  const fileRef = useRef<HTMLInputElement>(null)
  const [uploading, setUploading] = useState(false)
  const [urlOpen, setUrlOpen] = useState(false)
  const [urlValue, setUrlValue] = useState('')
  const [hexValue, setHexValue] = useState(appearance.accent)
  const [previewUrl, setPreviewUrl] = useState<string | null>(null)

  // 预设/取色器改动后同步 hex 输入框(用户正在输入合法值时与 appearance 一致,不会打架)
  useEffect(() => {
    setHexValue(appearance.accent)
  }, [appearance.accent])

  // 背景预览:外链直用,站内上传图带 token 拉 blob
  useEffect(() => {
    const bg = appearance.bgImage
    if (!bg) {
      setPreviewUrl(null)
      return
    }
    if (!bg.startsWith('/api/v1/backgrounds/')) {
      setPreviewUrl(bg)
      return
    }
    let cancelled = false
    let objectUrl: string | null = null
    api
      .backgroundBlob(bg)
      .then((blob) => {
        if (cancelled) return
        objectUrl = URL.createObjectURL(blob)
        setPreviewUrl(objectUrl)
      })
      .catch(() => {
        if (!cancelled) setPreviewUrl(null)
      })
    return () => {
      cancelled = true
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [appearance.bgImage])

  const handleUpload = async (file: File) => {
    setUploading(true)
    try {
      const { data, mime } = await compressBackground(file)
      const result = await api.uploadBackground(data, mime)
      // 首次设背景且仍是全不透明无模糊时,给一组毛玻璃默认值让效果立即可见
      const glass =
        appearance.cardOpacity === 100 && appearance.blur === 0
          ? { cardOpacity: 72, blur: 16 }
          : {}
      updateAppearance({ ...result.appearance, ...glass }, { immediate: true })
      toast('背景图已更新', 'success')
    } catch (err) {
      toast(err instanceof Error ? err.message : '背景图上传失败,请重试', 'error')
    } finally {
      setUploading(false)
    }
  }

  const handleClear = async () => {
    try {
      await api.clearBackground()
      updateAppearance({ bgImage: '' }, { immediate: true })
      toast('背景图已清除', 'success')
    } catch (err) {
      toast(err instanceof Error ? err.message : '清除背景失败,请重试', 'error')
    }
  }

  const handleUrlSave = () => {
    const value = urlValue.trim()
    if (!/^https?:\/\/.+/.test(value)) {
      toast('请输入 http(s) 开头的图片链接', 'error')
      return
    }
    const glass =
      appearance.cardOpacity === 100 && appearance.blur === 0
        ? { cardOpacity: 72, blur: 16 }
        : {}
    updateAppearance({ bgImage: value, ...glass }, { immediate: true })
    setUrlOpen(false)
    setUrlValue('')
  }

  return (
    <Card>
      <CardHeader
        title="外观"
        actions={
          <Button
            variant="ghost"
            size="sm"
            onClick={() => updateAppearance({ ...DEFAULT_APPEARANCE }, { immediate: true })}
          >
            <RotateCcw className="size-3.5" aria-hidden />
            恢复默认
          </Button>
        }
      />
      <CardBody className="space-y-6">
        {/* 模式 */}
        <div>
          <p className="mb-2.5 text-sm font-medium text-slate-900">模式</p>
          <div
            role="radiogroup"
            aria-label="外观模式"
            className="grid grid-cols-3 gap-1 rounded-xl bg-slate-50 p-1"
          >
            {MODES.map(({ key, label, icon: Icon }) => {
              const selected = appearance.mode === key
              return (
                <button
                  key={key}
                  type="button"
                  role="radio"
                  aria-checked={selected}
                  onClick={() => updateAppearance({ mode: key }, { immediate: true })}
                  className={cn(
                    'flex h-9 items-center justify-center gap-1.5 rounded-lg text-sm font-medium',
                    selected
                      ? 'bg-blue-600 text-white shadow-xs'
                      : 'text-slate-500 hover:bg-raised-hover hover:text-slate-800',
                  )}
                >
                  <Icon className="size-4 shrink-0" aria-hidden />
                  {label}
                </button>
              )
            })}
          </div>
        </div>

        {/* 主题色 */}
        <div>
          <p className="mb-2.5 text-sm font-medium text-slate-900">主题色</p>
          <div className="flex flex-wrap items-center gap-2.5">
            {ACCENT_PRESETS.map(({ name, value }) => {
              const selected = appearance.accent === value
              return (
                <button
                  key={value}
                  type="button"
                  aria-label={`主题色 ${name}`}
                  aria-pressed={selected}
                  title={name}
                  onClick={() => updateAppearance({ accent: value })}
                  className={cn(
                    'flex size-9 items-center justify-center rounded-full shadow-xs transition-transform duration-150 ease-out hover:scale-110',
                    selected && 'scale-110',
                  )}
                  style={{
                    backgroundColor: value,
                    // 近黑等深色点在深底上加可辨识内描边;选中加外环反馈
                    boxShadow: selected
                      ? `inset 0 0 0 1.5px rgb(255 255 255 / 0.45), 0 0 0 2px var(--color-surface), 0 0 0 4px ${value}`
                      : 'inset 0 0 0 1.5px rgb(255 255 255 / 0.35)',
                  }}
                >
                  {selected ? <Check className="size-4 text-white" aria-hidden /> : null}
                </button>
              )
            })}
            {/* 自定义取色:色块即当前色,点击打开系统取色器 */}
            <label
              title="自定义颜色"
              className="relative flex size-9 cursor-pointer items-center justify-center overflow-hidden rounded-full shadow-xs transition-transform duration-150 ease-out hover:scale-110"
              style={{
                background:
                  'conic-gradient(#b04a4a, #a86a72, #2563eb, #3a8fd9, #5b6b7f, #b04a4a)',
              }}
            >
              <input
                type="color"
                aria-label="自定义主题色"
                value={appearance.accent}
                onChange={(e) => updateAppearance({ accent: e.target.value })}
                className="absolute inset-0 cursor-pointer opacity-0"
              />
            </label>
            <input
              aria-label="主题色十六进制值"
              value={hexValue}
              onChange={(e) => {
                const value = e.target.value.trim()
                setHexValue(value)
                if (isValidAccent(value)) updateAppearance({ accent: value })
              }}
              spellCheck={false}
              className="lp-input w-28 font-mono uppercase"
            />
          </div>
        </div>

        {/* 背景图 */}
        <div>
          <p className="mb-2.5 text-sm font-medium text-slate-900">背景图</p>
          {previewUrl ? (
            <div
              className="h-36 w-full rounded-xl bg-slate-50 bg-cover bg-center shadow-xs"
              style={{ backgroundImage: `url("${previewUrl}")` }}
              role="img"
              aria-label="当前背景图预览"
            />
          ) : (
            <div className="flex h-36 w-full flex-col items-center justify-center gap-2 rounded-xl bg-slate-50 text-slate-400">
              <ImageIcon className="size-6" aria-hidden />
              <p className="text-xs">未设置背景图</p>
            </div>
          )}
          <div className="mt-3 flex flex-wrap gap-2">
            <Button size="sm" loading={uploading} onClick={() => fileRef.current?.click()}>
              <Upload className="size-3.5" aria-hidden />
              上传图片
            </Button>
            <Button size="sm" onClick={() => setUrlOpen(true)}>
              <Link2 className="size-3.5" aria-hidden />
              图片链接
            </Button>
            {appearance.bgImage ? (
              <Button variant="danger" size="sm" onClick={() => void handleClear()}>
                <Trash2 className="size-3.5" aria-hidden />
                清除
              </Button>
            ) : null}
            <input
              ref={fileRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              className="hidden"
              onChange={(e) => {
                const file = e.target.files?.[0]
                e.target.value = ''
                if (file) void handleUpload(file)
              }}
            />
          </div>
        </div>

        {/* 卡片透明度 / 毛玻璃模糊 */}
        <div className="space-y-5">
          <div>
            <div className="mb-1 flex items-center justify-between gap-4">
              <label htmlFor="appearance-opacity" className="text-sm font-medium text-slate-900">
                卡片透明度
              </label>
              <span className="font-mono text-sm text-slate-500">{appearance.cardOpacity}%</span>
            </div>
            <input
              id="appearance-opacity"
              type="range"
              min={40}
              max={100}
              step={1}
              value={appearance.cardOpacity}
              onChange={(e) => updateAppearance({ cardOpacity: Number(e.target.value) })}
              className="lp-range"
            />
          </div>
          <div>
            <div className="mb-1 flex items-center justify-between gap-4">
              <label htmlFor="appearance-blur" className="text-sm font-medium text-slate-900">
                毛玻璃模糊
              </label>
              <span className="font-mono text-sm text-slate-500">{appearance.blur}px</span>
            </div>
            <input
              id="appearance-blur"
              type="range"
              min={0}
              max={24}
              step={1}
              value={appearance.blur}
              onChange={(e) => updateAppearance({ blur: Number(e.target.value) })}
              className="lp-range"
            />
          </div>
        </div>

        {saveError ? <p className="text-sm text-danger-ink">保存失败:{saveError}</p> : null}
      </CardBody>

      <Dialog open={urlOpen} title="图片链接" onClose={() => setUrlOpen(false)}>
        <div className="space-y-4">
          <input
            aria-label="背景图链接"
            placeholder="https://example.com/background.jpg"
            value={urlValue}
            onChange={(e) => setUrlValue(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') handleUrlSave()
            }}
            spellCheck={false}
            className="lp-input"
          />
          {/^https?:\/\/.+/.test(urlValue.trim()) ? (
            <div
              className="h-40 w-full rounded-xl bg-slate-50 bg-cover bg-center"
              style={{ backgroundImage: `url("${urlValue.trim()}")` }}
              role="img"
              aria-label="链接图片预览"
            />
          ) : null}
          <div className="flex justify-end gap-2">
            <Button onClick={() => setUrlOpen(false)}>取消</Button>
            <Button variant="primary" onClick={handleUrlSave}>
              使用这张图
            </Button>
          </div>
        </div>
      </Dialog>
    </Card>
  )
}
