import { AlertCircle, CheckCircle2, Info, X } from 'lucide-react'
import { Toast as ToastPrimitive } from 'radix-ui'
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
import { FORBIDDEN_EVENT } from '../../api/client'
import { cn } from '../../lib/format'

type ToastKind = 'success' | 'error' | 'info'

export interface ToastAction {
  label: string
  onClick: () => void
}

interface ToastItem {
  id: number
  kind: ToastKind
  message: string
  action?: ToastAction
}

interface ToastContextValue {
  toast: (message: string, kind?: ToastKind, action?: ToastAction) => void
}

const ToastContext = createContext<ToastContextValue | null>(null)

export function useToast(): ToastContextValue {
  const ctx = useContext(ToastContext)
  if (!ctx) {
    throw new Error('useToast 必须在 ToastProvider 内使用')
  }
  return ctx
}

const kindStyles: Record<ToastKind, { classes: string; icon: ReactNode }> = {
  success: {
    classes: 'bg-emerald-500/10 text-ok-ink',
    icon: <CheckCircle2 className="size-4 shrink-0 text-ok-ink" aria-hidden />,
  },
  error: {
    classes: 'bg-red-500/10 text-danger-ink',
    icon: <AlertCircle className="size-4 shrink-0 text-danger-ink" aria-hidden />,
  },
  info: {
    classes: 'bg-blue-500/10 text-accent-ink-hi',
    icon: <Info className="size-4 shrink-0 text-accent-ink-hi" aria-hidden />,
  },
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([])
  const nextId = useRef(1)
  // 1.5s 内相同内容的 toast 去重(全局 403 提示与页面错误提示可能同时触发)
  const lastToastRef = useRef<{ message: string; kind: ToastKind; at: number } | null>(null)

  const dismiss = useCallback((id: number) => {
    setItems((prev) => prev.filter((t) => t.id !== id))
  }, [])

  const toast = useCallback(
    (message: string, kind: ToastKind = 'info', action?: ToastAction) => {
      const last = lastToastRef.current
      const now = Date.now()
      if (!action && last && last.message === message && last.kind === kind && now - last.at < 1500) {
        return
      }
      lastToastRef.current = { message, kind, at: now }
      const id = nextId.current++
      // 自动关闭交给 Radix duration:有操作按钮 7s,无操作按钮 4s(悬停/聚焦视口时自动暂停)
      setItems((prev) => [...prev.slice(-3), { id, kind, message, action }])
    },
    [],
  )

  // api 层 403 统一提示:普通用户触碰 admin-only 接口时由 client.ts 派发
  useEffect(() => {
    const onForbidden = () => toast('需要管理员权限', 'error')
    window.addEventListener(FORBIDDEN_EVENT, onForbidden)
    return () => window.removeEventListener(FORBIDDEN_EVENT, onForbidden)
  }, [toast])

  const value = useMemo(() => ({ toast }), [toast])

  return (
    <ToastContext.Provider value={value}>
      <ToastPrimitive.Provider>
        {children}
        <ToastPrimitive.Viewport className="fixed right-4 top-4 z-[60] flex w-[360px] max-w-[calc(100vw-2rem)] flex-col gap-2 outline-none" />
        {/* 条目渲染在任意位置都会经 Radix 上下文传送进上方 Viewport */}
        {items.map((item) => {
          const style = kindStyles[item.kind]
          const { action } = item
          return (
            <ToastPrimitive.Root
              key={item.id}
              open
              duration={action ? 7000 : 4000}
              onOpenChange={(o) => {
                if (!o) dismiss(item.id)
              }}
              className={cn(
                'lp-toast-panel pointer-events-auto flex items-start gap-2.5 rounded-lg px-3.5 py-3 shadow-md',
                style.classes,
              )}
            >
              {style.icon}
              <ToastPrimitive.Description className="min-w-0 flex-1 text-sm leading-snug">
                {item.message}
              </ToastPrimitive.Description>
              {action ? (
                <ToastPrimitive.Action asChild altText={action.label}>
                  <button
                    type="button"
                    className="shrink-0 text-sm font-medium text-accent-ink-hi underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-blue-400"
                    onClick={action.onClick}
                  >
                    {action.label}
                  </button>
                </ToastPrimitive.Action>
              ) : null}
              <ToastPrimitive.Close asChild>
                <button
                  type="button"
                  aria-label="关闭提示"
                  className="shrink-0 rounded p-0.5 opacity-60 transition-opacity hover:opacity-100 focus-visible:outline-2 focus-visible:outline-blue-400"
                >
                  <X className="size-3.5" />
                </button>
              </ToastPrimitive.Close>
            </ToastPrimitive.Root>
          )
        })}
      </ToastPrimitive.Provider>
    </ToastContext.Provider>
  )
}
