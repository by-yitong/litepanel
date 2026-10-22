import { useEffect, useState } from 'react'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { TextField } from '../ui/Field'
import { isValidOctalMode, symbolModeToOctal } from './paths'

export interface FileChmodDialogProps {
  open: boolean
  /** 目标描述:单条为条目名,批量为「已选 N 项」 */
  target: string
  /** 单条时的当前符号权限(如 -rw-r--r--);批量无统一权限,传 null */
  currentSymbol: string | null
  busy: boolean
  onSubmit: (mode: string) => void
  onClose: () => void
}

/**
 * 修改权限对话框:输入八进制 mode(3 位或补零 4 位)。
 * 单条时预填当前符号权限换算出的八进制并原样展示符号串;批量不预填,避免误按回车全量改成 0000。
 * 仅做格式校验,只读共享(403)等业务错误由后端裁决后 toast。
 */
export function FileChmodDialog({
  open,
  target,
  currentSymbol,
  busy,
  onSubmit,
  onClose,
}: FileChmodDialogProps) {
  const initialValue = currentSymbol !== null ? symbolModeToOctal(currentSymbol) : ''
  const [value, setValue] = useState(initialValue)

  // 每次打开重置为初始值(切换目标时也生效)
  useEffect(() => {
    if (open) setValue(initialValue)
  }, [open, initialValue])

  const trimmed = value.trim()
  const valid = isValidOctalMode(trimmed)
  // 非空但格式不对时即时提示;留空只禁用确认按钮,不催不报错
  const error = trimmed !== '' && !valid ? '权限需为 3-4 位八进制数字(0-7),如 0644' : null
  const invalidReason =
    trimmed === '' ? '请输入八进制权限,如 0644' : '权限格式不正确:需 3-4 位八进制数字(0-7)'

  return (
    <Dialog open={open} title="修改权限" description={`目标:${target}`} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (valid) onSubmit(trimmed)
        }}
      >
        {currentSymbol !== null ? (
          <div className="flex items-center justify-between gap-4 rounded-lg bg-field px-3 py-2.5">
            <span className="shrink-0 text-xs text-slate-500">当前权限</span>
            <span className="min-w-0 truncate font-mono text-xs text-slate-700" title={currentSymbol}>
              {currentSymbol}
              <span className="text-slate-400"> · {symbolModeToOctal(currentSymbol)}</span>
            </span>
          </div>
        ) : (
          <p className="text-xs text-slate-500">所选项目将统一应用相同权限</p>
        )}
        <TextField
          label="新权限(八进制)"
          value={value}
          placeholder="0644"
          hint="3-4 位八进制数字,常用:0644 文件 / 0755 目录"
          error={error ?? undefined}
          spellCheck={false}
          autoComplete="off"
          inputMode="numeric"
          className="font-mono text-xs"
          onChange={(e) => setValue(e.target.value)}
        />
        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            取消
          </Button>
          <Button
            type="submit"
            variant="primary"
            loading={busy}
            disabled={!valid}
            title={valid ? undefined : invalidReason}
          >
            修改权限
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
