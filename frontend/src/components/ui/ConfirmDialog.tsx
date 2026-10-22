import { AlertDialog as AlertDialogPrimitive } from 'radix-ui'
import { Button, IconButton } from './Button'
import { X } from 'lucide-react'

export interface ConfirmDialogProps {
  open: boolean
  title: string
  description?: string
  confirmText?: string
  /** 取消按钮文案(默认「取消」;如 App 绑定请求弹窗传「拒绝」,使按钮呈 允许/拒绝 对) */
  cancelText?: string
  danger?: boolean
  loading?: boolean
  onConfirm: () => void
  onClose: () => void
}

/** 确认框(Radix AlertDialog 原语):焦点默认落「取消」;确认后是否关窗由父组件按结果决定,loading 期间保持开窗 */
export function ConfirmDialog({
  open,
  title,
  description,
  confirmText = '确认',
  cancelText = '取消',
  danger = false,
  loading = false,
  onConfirm,
  onClose,
}: ConfirmDialogProps) {
  return (
    <AlertDialogPrimitive.Root
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose()
      }}
    >
      <AlertDialogPrimitive.Portal>
        <AlertDialogPrimitive.Overlay className="lp-overlay fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
          <AlertDialogPrimitive.Content
            className="lp-dialog-panel flex max-h-[88vh] w-full max-w-md flex-col overflow-hidden rounded-xl bg-surface shadow-2xl outline-none"
            /* 未传 description 时显式置空,避免 Radix 控制台告警 */
            {...(description ? {} : { 'aria-describedby': undefined })}
          >
            <div className="flex items-start justify-between gap-4 px-5 py-4">
              <div>
                <AlertDialogPrimitive.Title className="text-base font-semibold text-slate-900">{title}</AlertDialogPrimitive.Title>
                {description ? (
                  <AlertDialogPrimitive.Description className="mt-0.5 text-xs text-slate-500">{description}</AlertDialogPrimitive.Description>
                ) : null}
              </div>
              <IconButton label="关闭" onClick={onClose}>
                <X className="size-4" />
              </IconButton>
            </div>
            <div className="lp-scroll overflow-y-auto px-5 py-4">
              <div className="flex justify-end gap-2">
                <AlertDialogPrimitive.Cancel asChild>
                  <Button variant="secondary" disabled={loading}>
                    {cancelText}
                  </Button>
                </AlertDialogPrimitive.Cancel>
                {/* Action 默认点击即关窗:preventDefault 交给父组件按确认结果决定关闭时机 */}
                <AlertDialogPrimitive.Action
                  asChild
                  onClick={(e) => {
                    e.preventDefault()
                    onConfirm()
                  }}
                >
                  <Button variant={danger ? 'danger' : 'primary'} loading={loading}>
                    {confirmText}
                  </Button>
                </AlertDialogPrimitive.Action>
              </div>
            </div>
          </AlertDialogPrimitive.Content>
        </AlertDialogPrimitive.Overlay>
      </AlertDialogPrimitive.Portal>
    </AlertDialogPrimitive.Root>
  )
}
