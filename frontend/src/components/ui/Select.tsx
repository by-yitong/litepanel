import { Check, ChevronDown } from 'lucide-react'
import { Children, Fragment, isValidElement, type ReactNode } from 'react'
import { Select as SelectPrimitive } from 'radix-ui'
import { cn } from '../../lib/format'

/** Radix Select 不允许空字符串 value:空值选项(如「全部」)双向映射到此哨兵值,映射全部收在本文件 */
const EMPTY_VALUE = '__lp_empty__'

export interface SelectProps {
  value: string
  onChange: (value: string) => void
  disabled?: boolean
  ariaInvalid?: boolean
  /** value 未命中任何选项时的占位文案 */
  placeholder?: string
  /** 附加到触发器的工具类(宽度/紧凑态;与 base 冲突的宽度/内边距/字号类会被替换) */
  className?: string
  id?: string
  ariaLabel?: string
  /** <option> 子元素(契约:调用方全部传 option) */
  children: ReactNode
}

interface OptionProps {
  value?: string | number | readonly string[]
  label?: string
  disabled?: boolean
  hidden?: boolean
  children?: ReactNode
}

interface OptionItem {
  key: string
  /** 映射后的 Radix value(恒非空) */
  value: string
  label: string
  disabled: boolean
}

/** Children.toArray 不展开 Fragment,而契约要求子元素直接是 <option>:递归展开 Fragment 包裹的选项,容错调用方包层 */
function flattenOptions(children: ReactNode): ReactNode[] {
  return Children.toArray(children).flatMap((child) => {
    if (isValidElement(child) && child.type === Fragment) {
      return flattenOptions((child.props as { children?: ReactNode }).children)
    }
    return [child]
  })
}

/** <option> 的 props 归一(Radix value 只收 string,数字统一转字符串) */
function toOptionItem(child: ReactNode, index: number): OptionItem | null {
  if (!isValidElement(child)) return null
  const props = child.props as OptionProps
  if (props.hidden) return null
  const raw = Array.isArray(props.value) ? props.value[0] : props.value
  const value = raw == null ? '' : String(raw)
  const label =
    typeof props.children === 'string'
      ? props.children
      : typeof props.children === 'number'
        ? String(props.children)
        : (props.label ?? value)
  return {
    key: value === '' ? `${EMPTY_VALUE}-${index}` : value,
    value: value === '' ? EMPTY_VALUE : value,
    label,
    disabled: props.disabled === true,
  }
}

const TRIGGER_CLASS =
  'group/lp-select flex w-full items-center justify-between gap-2 rounded-lg bg-field px-3 py-2 text-sm text-slate-900 transition-colors focus:outline-none focus:ring-2 focus:ring-blue-500/40 disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-400 data-[placeholder]:text-slate-400'

const CONTENT_CLASS =
  'lp-pop-panel z-50 max-h-72 min-w-[var(--radix-select-trigger-width)] overflow-hidden rounded-xl bg-surface p-1 shadow-2xl'

const VIEWPORT_CLASS = 'lp-scroll max-h-72 overflow-y-auto'

const ITEM_CLASS =
  'flex cursor-pointer select-none items-center gap-2 rounded-lg px-3 py-2 text-sm text-slate-700 outline-none data-[highlighted]:bg-slate-100 data-[state=checked]:font-medium data-[disabled]:pointer-events-none data-[disabled]:opacity-40'

/** className 允许覆盖的工具类前缀(宽度/内边距/字号);cn 是纯拼接,不处理冲突,这里手动去重保证后者生效 */
const OVERRIDABLE = /^(?:(w|min-w|max-w|p|px|py)-|text-(?:xs|sm|base|lg|xl|\d+xl))\b/

/** 归并冲突组:字号类(text-sm/text-xs/…)同属一组,避免两个字号类同时挂载 */
function classGroup(cls: string): string | null {
  const match = cls.match(OVERRIDABLE)
  if (!match) return null
  return match[0].startsWith('text-') ? 'text-size' : match[0]
}

function mergeClasses(base: string, extra?: string): string {
  if (!extra) return base
  const overriddenGroups = new Set(
    extra
      .split(/\s+/)
      .map(classGroup)
      .filter((group): group is string => group != null),
  )
  if (overriddenGroups.size === 0) return cn(base, extra)
  const kept = base
    .split(/\s+/)
    .filter((cls) => !overriddenGroups.has(classGroup(cls) ?? ''))
  return cn(kept.join(' '), extra)
}

/** 下拉选择(Radix Select 原语):键盘导航/焦点圈定/portal 浮层,对外保持原生 select 的受控字符串契约 */
export function Select({
  value,
  onChange,
  disabled,
  ariaInvalid,
  placeholder,
  className,
  id,
  ariaLabel,
  children,
}: SelectProps) {
  const options = flattenOptions(children)
    .map(toOptionItem)
    .filter((item): item is OptionItem => item != null)

  return (
    <SelectPrimitive.Root
      value={value === '' ? EMPTY_VALUE : value}
      onValueChange={(v) => onChange(v === EMPTY_VALUE ? '' : v)}
    >
      <SelectPrimitive.Trigger
        id={id}
        disabled={disabled}
        aria-invalid={ariaInvalid ? 'true' : undefined}
        aria-label={ariaLabel}
        className={mergeClasses(
          ariaInvalid ? cn(TRIGGER_CLASS, 'ring-2 ring-red-500/40') : TRIGGER_CLASS,
          className,
        )}
      >
        <SelectPrimitive.Value placeholder={placeholder} className="min-w-0 truncate" />
        <SelectPrimitive.Icon asChild>
          <ChevronDown
            aria-hidden
            className="size-4 shrink-0 opacity-50 transition-transform duration-200 group-data-[state=open]/lp-select:rotate-180"
          />
        </SelectPrimitive.Icon>
      </SelectPrimitive.Trigger>
      <SelectPrimitive.Portal>
        <SelectPrimitive.Content position="popper" className={CONTENT_CLASS}>
          <SelectPrimitive.Viewport className={VIEWPORT_CLASS}>
            {options.map((option) => (
              <SelectPrimitive.Item
                key={option.key}
                value={option.value}
                disabled={option.disabled}
                className={ITEM_CLASS}
              >
                <SelectPrimitive.ItemText className="min-w-0 truncate">
                  {option.label}
                </SelectPrimitive.ItemText>
                <SelectPrimitive.ItemIndicator className="ml-auto">
                  <Check aria-hidden className="size-4 text-accent-ink" />
                </SelectPrimitive.ItemIndicator>
              </SelectPrimitive.Item>
            ))}
          </SelectPrimitive.Viewport>
        </SelectPrimitive.Content>
      </SelectPrimitive.Portal>
    </SelectPrimitive.Root>
  )
}
