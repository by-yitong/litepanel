import { Loader2 } from 'lucide-react'
import type { AnchorHTMLAttributes, ButtonHTMLAttributes, ReactNode } from 'react'
import { cn } from '../../lib/format'

type Variant = 'primary' | 'secondary' | 'danger' | 'ghost'
type Size = 'sm' | 'md'

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  size?: Size
  loading?: boolean
  children: ReactNode
}

const variantClasses: Record<Variant, string> = {
  primary:
    'bg-blue-600 text-white shadow-xs hover:bg-blue-700 active:bg-blue-800 disabled:bg-blue-600/50',
  secondary:
    'bg-raised text-slate-700 hover:bg-raised-hover active:bg-raised-active disabled:text-slate-400',
  danger:
    'bg-red-500/10 text-danger-ink hover:bg-red-500/15 active:bg-red-500/25 disabled:text-danger-ink/40',
  ghost: 'text-slate-600 hover:bg-slate-100 active:bg-slate-200 disabled:text-slate-400',
}

const sizeClasses: Record<Size, string> = {
  sm: 'h-8 px-3 text-xs',
  md: 'h-9 px-4 text-sm',
}

export function Button({
  variant = 'secondary',
  size = 'md',
  loading = false,
  className,
  disabled,
  children,
  ...rest
}: ButtonProps) {
  return (
    <button
      className={cn(
        'inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-lg font-medium transition-colors',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
        'disabled:cursor-not-allowed',
        variantClasses[variant],
        sizeClasses[size],
        className,
      )}
      disabled={disabled || loading}
      {...rest}
    >
      {loading ? <Loader2 className="size-4 animate-spin" aria-hidden /> : null}
      {children}
    </button>
  )
}

/** 图标按钮:仅图标的方形操作按钮 */
export interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  label: string
  tone?: 'default' | 'danger'
  loading?: boolean
  children: ReactNode
}

export function IconButton({ label, tone = 'default', loading = false, className, disabled, children, ...rest }: IconButtonProps) {
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      className={cn(
        'lp-icon-btn inline-flex size-8 items-center justify-center rounded-lg transition-colors',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
        'disabled:cursor-not-allowed disabled:opacity-40',
        tone === 'danger'
          ? 'text-danger-ink hover:bg-red-500/10'
          : 'text-slate-500 hover:bg-slate-100 hover:text-slate-700',
        className,
      )}
      disabled={disabled || loading}
      {...rest}
    >
      {loading ? <Loader2 className="size-4 animate-spin" aria-hidden /> : children}
    </button>
  )
}

/** 图标链接:新窗口打开外部地址(访问站点/端口跳转等),样式与 IconButton 一致 */
export interface IconLinkProps extends AnchorHTMLAttributes<HTMLAnchorElement> {
  /** 无障碍标签,同时作为 title 提示 */
  label: string
  href: string
  children: ReactNode
}

export function IconLink({ label, href, className, children, ...rest }: IconLinkProps) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer"
      title={label}
      aria-label={label}
      className={cn(
        'lp-icon-btn inline-flex size-8 shrink-0 items-center justify-center rounded-lg text-slate-500 transition-colors',
        'hover:bg-slate-100 hover:text-slate-700',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
        className,
      )}
      {...rest}
    >
      {children}
    </a>
  )
}
