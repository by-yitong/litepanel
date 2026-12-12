import { useState, type ReactNode } from 'react'
import { cn } from '../../lib/format'

export interface StoreAppLogoProps {
  /** logo 地址,空串视为无 logo */
  logo: string
  /** 无 logo 或加载失败时的回退节点(分类图标 chip) */
  fallback: ReactNode
  /** 尺寸类由调用方指定(如 size-10),避免与默认值同类冲突 */
  className: string
}

/**
 * 应用 logo:有地址且加载成功时展示图片(圆角固定尺寸);
 * 缺失或加载失败回退分类图标,不破卡片布局。
 * 注意:logo 变化时由调用方传 key={logo} 重挂载,以复位失败态。
 */
export function StoreAppLogo({ logo, fallback, className }: StoreAppLogoProps) {
  const [failed, setFailed] = useState(false)
  if (!logo || failed) return <>{fallback}</>
  return (
    <img
      src={logo}
      alt=""
      aria-hidden
      loading="lazy"
      decoding="async"
      onError={() => setFailed(true)}
      className={cn('shrink-0 rounded-lg object-cover', className)}
    />
  )
}
