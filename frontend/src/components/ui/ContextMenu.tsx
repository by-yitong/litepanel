import type { LucideIcon } from 'lucide-react'
import { ContextMenu as ContextMenuPrimitive } from 'radix-ui'
import type { ReactNode } from 'react'
import { cn } from '../../lib/format'

export interface ContextMenuItemSpec {
  label: string
  icon: LucideIcon
  danger?: boolean
  disabled?: boolean
  /** 悬停说明(禁用原因等),渲染为 title */
  title?: string
  onSelect: () => void
}

/* 无边界:面板不描边,分层靠 bg-surface + 阴影;动画复用 lp-pop-panel(ContextMenu.Content 同为 data-state 驱动) */
const CONTENT_CLASS = 'lp-pop-panel z-50 min-w-36 rounded-lg bg-surface p-1 shadow-lg'

// 禁用项不加 pointer-events-none:Radix 已拦截 onSelect 与键盘高亮,保留 hover 才能让 title 说明禁用原因
const ITEM_CLASS =
  'flex h-8 w-full items-center gap-2 rounded-md px-2 text-xs text-slate-700 outline-none data-[highlighted]:bg-raised-hover data-[disabled]:opacity-40'

export interface ContextMenuProps {
  items: ContextMenuItemSpec[]
  /** 右键触发区(Radix Trigger asChild 包裹) */
  children: ReactNode
}

/** 右键菜单(Radix ContextMenu 原语):菜单项样式与 MoreMenu 令牌一致,左键事件照常透传给触发区 */
export function ContextMenu({ items, children }: ContextMenuProps) {
  return (
    <ContextMenuPrimitive.Root>
      <ContextMenuPrimitive.Trigger asChild>{children}</ContextMenuPrimitive.Trigger>
      <ContextMenuPrimitive.Portal>
        <ContextMenuPrimitive.Content className={CONTENT_CLASS}>
          {items.map((item) => {
            const Icon = item.icon
            return (
              <ContextMenuPrimitive.Item
                key={item.label}
                disabled={item.disabled}
                title={item.title}
                onSelect={item.onSelect}
                className={cn(ITEM_CLASS, item.danger === true && 'text-danger-ink')}
              >
                <Icon className="size-3.5 shrink-0" aria-hidden />
                <span className="min-w-0 truncate">{item.label}</span>
              </ContextMenuPrimitive.Item>
            )
          })}
        </ContextMenuPrimitive.Content>
      </ContextMenuPrimitive.Portal>
    </ContextMenuPrimitive.Root>
  )
}
