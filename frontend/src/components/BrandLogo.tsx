import { cn } from '../lib/format'

/** 品牌图标:与移动端 App launcher 同源(public/logo-192.png);显式宽高防布局偏移 */
export function BrandLogo({ size = 32, className }: { size?: number; className?: string }) {
  return (
    <img
      src="/logo-192.png"
      alt=""
      aria-hidden
      width={size}
      height={size}
      className={cn('shrink-0 rounded-lg', className)}
    />
  )
}
