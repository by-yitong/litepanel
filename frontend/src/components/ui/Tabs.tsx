import { Tabs as TabsPrimitive } from 'radix-ui'
import type { ReactNode } from 'react'
import { cn } from '../../lib/format'

/**
 * 筛选型页签(Radix Tabs 原语薄封装):只负责选中态切换,不渲染内容面板,
 * 面板由页面按 value 条件渲染。键盘方向键在页签间移动并即时切换(Radix 内建)。
 */
export function Tabs({
  value,
  onValueChange,
  className,
  children,
}: {
  value: string
  onValueChange: (v: string) => void
  className?: string
  children: ReactNode
}) {
  return (
    <TabsPrimitive.Root value={value} onValueChange={onValueChange} className={className}>
      {children}
    </TabsPrimitive.Root>
  )
}

export function TabsList({
  className,
  'aria-label': ariaLabel,
  children,
}: { className?: string; 'aria-label'?: string; children: ReactNode }) {
  return (
    <TabsPrimitive.List
      aria-label={ariaLabel}
      className={cn('lp-scroll -mx-1 flex max-w-[calc(100%+0.5rem)] min-w-0 flex-1 gap-1.5 overflow-x-auto px-1', className)}
    >
      {children}
    </TabsPrimitive.List>
  )
}

export function TabsTrigger({ value, className, children }: { value: string; className?: string; children: ReactNode }) {
  return (
    <TabsPrimitive.Trigger
      value={value}
      className={cn(
        'shrink-0 whitespace-nowrap rounded-lg px-3 py-1.5 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 text-slate-600 hover:bg-slate-50 data-[state=active]:bg-blue-600 data-[state=active]:text-white data-[state=active]:hover:bg-blue-600',
        className,
      )}
    >
      {children}
    </TabsPrimitive.Trigger>
  )
}
