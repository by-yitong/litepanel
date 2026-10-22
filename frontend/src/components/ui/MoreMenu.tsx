import { MoreHorizontal, type LucideIcon } from 'lucide-react'
import { DropdownMenu } from 'radix-ui'
import { cn } from '../../lib/format'
import { IconButton } from './Button'

export interface MenuItemSpec {
  label: string
  icon: LucideIcon
  danger?: boolean
  disabled?: boolean
  /** 悬停说明(禁用原因等),渲染为 title */
  title?: string
  onSelect: () => void
}

/* 无边界:面板不描边,分层靠 bg-surface + 阴影;动画复用 lp-pop-panel(data-state 驱动与 DropdownMenu 兼容) */
const CONTENT_CLASS = 'lp-pop-panel z-50 min-w-36 rounded-lg bg-surface p-1 shadow-lg'

// 禁用项不加 pointer-events-none:Radix 已拦截 onSelect 与键盘高亮,保留 hover 才能让 title 说明禁用原因
const ITEM_CLASS =
  'flex h-8 w-full items-center gap-2 rounded-md px-2 text-xs text-slate-700 outline-none data-[highlighted]:bg-raised-hover data-[disabled]:opacity-40'

/** 行内「更多操作」下拉菜单(Radix DropdownMenu 原语):触发器为 ⋯ 图标按钮,菜单项样式与 Select/Dialog 令牌惯例一致 */
export function MoreMenu({ label, items }: { label: string; items: MenuItemSpec[] }) {
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>
        <IconButton label={label}>
          <MoreHorizontal className="size-4" />
        </IconButton>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content align="end" sideOffset={4} className={CONTENT_CLASS}>
          {items.map((item) => {
            const Icon = item.icon
            return (
              <DropdownMenu.Item
                key={item.label}
                disabled={item.disabled}
                title={item.title}
                onSelect={item.onSelect}
                className={cn(ITEM_CLASS, item.danger === true && 'text-danger-ink')}
              >
                <Icon className="size-3.5 shrink-0" aria-hidden />
                <span className="min-w-0 truncate">{item.label}</span>
              </DropdownMenu.Item>
            )
          })}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}
