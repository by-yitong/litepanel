import { Check, Minus } from 'lucide-react'
import { Checkbox as CheckboxPrimitive } from 'radix-ui'
import { cn } from '../../lib/format'

export interface CheckboxProps {
  checked: boolean | 'indeterminate'
  onChange: (checked: boolean) => void
  label?: string
  disabled?: boolean
  id?: string
  className?: string
  ariaLabel?: string
}

/** 复选框(Radix Checkbox 原语):button[role=checkbox] 语义,支持半选(indeterminate)态 */
export function Checkbox({ checked, onChange, label, disabled, id, className, ariaLabel }: CheckboxProps) {
  const box = (
    <CheckboxPrimitive.Root
      id={id}
      checked={checked}
      onCheckedChange={onChange}
      disabled={disabled}
      aria-label={ariaLabel}
      className={cn(
        'flex size-4 shrink-0 items-center justify-center rounded bg-field transition-colors',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
        'data-[state=checked]:bg-blue-600 data-[state=indeterminate]:bg-blue-600',
        'disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
    >
      {/* Indicator 仅在 checked / indeterminate 时挂载;图标按受控状态二选一 */}
      <CheckboxPrimitive.Indicator className="flex items-center justify-center">
        {checked === 'indeterminate' ? (
          <Minus aria-hidden className="size-3 text-white" />
        ) : (
          <Check aria-hidden className="size-3 text-white" />
        )}
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  )

  if (!label) return box
  return (
    <label
      htmlFor={id}
      className={cn('flex cursor-pointer items-center gap-2 text-sm text-slate-700', disabled && 'cursor-not-allowed')}
    >
      {box}
      {label}
    </label>
  )
}
