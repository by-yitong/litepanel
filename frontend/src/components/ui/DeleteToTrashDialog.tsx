import { AlertTriangle } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { cn } from '../../lib/format'
import { Button } from './Button'
import { Checkbox } from './Checkbox'
import { Dialog } from './Dialog'

export interface DeleteToTrashDialogProps {
  open: boolean
  title: string
  /** 默认(移入回收站)行为的说明文案 */
  description?: string
  /** 勾选「永久删除」后的补充警告(如具体销毁行为) */
  permanentWarning?: string
  /** 默认主按钮文案 */
  confirmText?: string
  /** 勾选永久删除后的主按钮文案 */
  permanentConfirmText?: string
  loading?: boolean
  /** permanent = 是否勾选「永久删除」 */
  onConfirm: (permanent: boolean) => void
  onClose: () => void
}

/**
 * 删除确认(回收站版):默认主按钮「移入回收站」(蓝色),
 * 勾选「永久删除」后主按钮转红色危险样式并展示不可恢复警告。
 * 弹窗打开时勾选态复位;确认后是否关窗由父组件按结果决定,loading 期间保持开窗。
 */
export function DeleteToTrashDialog({
  open,
  title,
  description,
  permanentWarning,
  confirmText = '移入回收站',
  permanentConfirmText = '永久删除',
  loading = false,
  onConfirm,
  onClose,
}: DeleteToTrashDialogProps) {
  const checkboxId = useId()
  const [permanent, setPermanent] = useState(false)

  // 打开时复位勾选态,避免上一次的永久选择残留
  useEffect(() => {
    if (open) setPermanent(false)
  }, [open])

  return (
    <Dialog open={open} title={title} onClose={onClose} widthClassName="max-w-md">
      <div className="space-y-4">
        {description ? (
          <p className="text-xs leading-relaxed text-slate-500">{description}</p>
        ) : null}

        <div
          className={cn(
            'flex items-start gap-2.5 rounded-lg border p-3 transition-colors',
            permanent ? 'border-red-500/30 bg-red-500/10' : 'border-hairline bg-raised',
          )}
        >
          <Checkbox
            id={checkboxId}
            checked={permanent}
            onChange={setPermanent}
            disabled={loading}
            ariaLabel="永久删除"
            className="mt-0.5"
          />
          <label htmlFor={checkboxId} className="min-w-0 flex-1 cursor-pointer">
            <span className="block text-sm font-medium text-slate-900">永久删除</span>
            <span className="mt-0.5 block text-xs text-slate-500">
              跳过回收站立即彻底删除,此操作不可恢复
            </span>
          </label>
        </div>

        {permanent && permanentWarning ? (
          <p
            role="note"
            className="flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-xs leading-relaxed text-danger-ink"
          >
            <AlertTriangle className="mt-0.5 size-3.5 shrink-0" aria-hidden />
            <span className="min-w-0">{permanentWarning}</span>
          </p>
        ) : null}

        <div className="flex justify-end gap-2 pt-2">
          <Button variant="secondary" disabled={loading} onClick={onClose}>
            取消
          </Button>
          <Button
            variant={permanent ? 'danger' : 'primary'}
            loading={loading}
            onClick={() => onConfirm(permanent)}
          >
            {permanent ? permanentConfirmText : confirmText}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
