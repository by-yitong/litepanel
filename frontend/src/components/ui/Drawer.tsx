import { X } from 'lucide-react'
import { Dialog as DialogPrimitive } from 'radix-ui'
import type { ReactNode } from 'react'
import { IconButton } from './Button'

export interface DrawerProps {
  open: boolean
  title: string
  description?: string
  onClose: () => void
  children: ReactNode
}

/** 右侧抽屉(容器日志 / 任务详情,Radix Dialog 原语):Esc 关闭、遮罩点击关闭、焦点圈定与归还、锁定页面滚动,带入场/退场动画 */
export function Drawer({ open, title, description, onClose, children }: DrawerProps) {
  return (
    <DialogPrimitive.Root
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose()
      }}
    >
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="lp-overlay fixed inset-0 z-40 bg-black/55" />
        <DialogPrimitive.Content
          className="lp-drawer-panel fixed inset-y-0 right-0 z-40 flex w-full max-w-xl flex-col bg-surface shadow-2xl outline-none"
          /* 未传 description 时显式置空,避免 Radix 控制台告警 */
          {...(description ? {} : { 'aria-describedby': undefined })}
        >
          <div className="flex items-start justify-between gap-4 px-5 py-4">
            <div className="min-w-0">
              <DialogPrimitive.Title className="truncate text-base font-semibold text-slate-900">{title}</DialogPrimitive.Title>
              {description ? (
                <DialogPrimitive.Description className="mt-0.5 truncate text-xs text-slate-500">{description}</DialogPrimitive.Description>
              ) : null}
            </div>
            <IconButton label="关闭" onClick={onClose}>
              <X className="size-4" />
            </IconButton>
          </div>
          <div className="lp-scroll flex-1 overflow-y-auto px-5 py-4">{children}</div>
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  )
}
