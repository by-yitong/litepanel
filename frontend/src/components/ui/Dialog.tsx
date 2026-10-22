import { X } from 'lucide-react'
import { Dialog as DialogPrimitive } from 'radix-ui'
import type { ReactNode } from 'react'
import { cn } from '../../lib/format'
import { IconButton } from './Button'

export interface DialogProps {
  open: boolean
  /** 标题:纯文本或内联样式节点(如 mono 表名) */
  title: ReactNode
  description?: string
  onClose: () => void
  children: ReactNode
  /** 内容区额外宽度类,默认 max-w-lg */
  widthClassName?: string
}

/** 模态框(Radix Dialog 原语):Esc 关闭、遮罩点击关闭、焦点圈定与归还、锁定页面滚动,带入场/退场动画 */
export function Dialog({ open, title, description, onClose, children, widthClassName }: DialogProps) {
  return (
    <DialogPrimitive.Root
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose()
      }}
    >
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="lp-overlay fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-0 sm:p-4">
          <DialogPrimitive.Content
            className={cn(
              /* <sm 全屏展示(内容多的弹窗在手机上贴满全屏),≥sm 恢复居中卡片 */
              'lp-dialog-panel flex h-dvh max-h-none w-full flex-col overflow-hidden rounded-none bg-surface shadow-2xl outline-none',
              'sm:h-auto sm:max-h-[88vh] sm:rounded-xl',
              widthClassName ?? 'max-w-lg',
            )}
            /* 未传 description 时显式置空,避免 Radix 控制台告警 */
            {...(description ? {} : { 'aria-describedby': undefined })}
          >
            <div className="flex items-start justify-between gap-4 px-5 py-4">
              <div>
                <DialogPrimitive.Title className="text-base font-semibold text-slate-900">{title}</DialogPrimitive.Title>
                {description ? (
                  <DialogPrimitive.Description className="mt-0.5 text-xs text-slate-500">{description}</DialogPrimitive.Description>
                ) : null}
              </div>
              <IconButton label="关闭" onClick={onClose}>
                <X className="size-4" />
              </IconButton>
            </div>
            <div className="lp-scroll overflow-y-auto px-5 py-4">{children}</div>
          </DialogPrimitive.Content>
        </DialogPrimitive.Overlay>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  )
}
