import type { ChangeEvent, InputHTMLAttributes, ReactNode, SelectHTMLAttributes } from 'react'
import { cn } from '../../lib/format'
import { Select } from './Select'

export interface TextFieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string
  hint?: string
  error?: string
}

export function TextField({ label, hint, error, id, className, ...rest }: TextFieldProps) {
  const inputId = id ?? rest.name ?? label
  return (
    <div className={className}>
      <label htmlFor={inputId} className="lp-label">
        {label}
      </label>
      <input id={inputId} className="lp-input" aria-invalid={error ? 'true' : undefined} {...rest} />
      {error ? (
        <p className="lp-error-text">{error}</p>
      ) : hint ? (
        <p className="mt-1.5 text-xs text-slate-400">{hint}</p>
      ) : null}
    </div>
  )
}

export interface SelectFieldProps extends SelectHTMLAttributes<HTMLSelectElement> {
  label: string
  hint?: string
  error?: string
  children: ReactNode
}

export function SelectField({ label, hint, error, id, className, children, value, onChange, disabled, ...rest }: SelectFieldProps) {
  const selectId = id ?? rest.name ?? label
  // 受控 value 归一为字符串(数字 value 与原生 select 的字符串契约一致)
  const normalized = Array.isArray(value) ? (value[0] ?? '') : value == null ? '' : String(value)
  return (
    <div className={className}>
      <label htmlFor={selectId} className="lp-label">
        {label}
      </label>
      <Select
        id={selectId}
        value={normalized}
        disabled={disabled}
        ariaInvalid={error ? true : undefined}
        onChange={(v) => {
          if (!onChange) return
          // 对外仍暴露 ChangeEvent 形态,调用方 e.target.value 用法零改动
          onChange({ target: { value: v }, currentTarget: { value: v } } as ChangeEvent<HTMLSelectElement>)
        }}
      >
        {children}
      </Select>
      {error ? (
        <p className="lp-error-text">{error}</p>
      ) : hint ? (
        <p className="mt-1.5 text-xs text-slate-400">{hint}</p>
      ) : null}
    </div>
  )
}

/** 表单行:横向排列的两列输入(用于端口/卷/环境变量动态行) */
export function FormRow({ children, onRemove, removeLabel = '删除此行' }: { children: ReactNode; onRemove?: () => void; removeLabel?: string }) {
  return (
    <div className="flex items-start gap-2">
      {children}
      {onRemove ? (
        <div className="w-9 shrink-0 pt-7 text-center">
          <button
            type="button"
            aria-label={removeLabel}
            onClick={onRemove}
            className="text-xs text-slate-400 transition-colors hover:text-danger-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
          >
            删除
          </button>
        </div>
      ) : null}
    </div>
  )
}

/** 分组标题(动态行区域) */
export function FieldGroupTitle({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="mb-2 flex items-center justify-between">
      <p className="text-sm font-medium text-slate-700">{children}</p>
      {action}
    </div>
  )
}

export function FormError({ message }: { message: string | null }) {
  if (!message) return null
  return (
    <div role="alert" className={cn('rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink')}>
      {message}
    </div>
  )
}
