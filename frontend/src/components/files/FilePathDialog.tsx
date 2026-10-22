import { useEffect, useState } from 'react'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { TextField } from '../ui/Field'

export interface FilePathDialogProps {
  open: boolean
  title: string
  description?: string
  /** 输入框标签,如「目标路径」「目录路径」 */
  label: string
  placeholder?: string
  hint?: string
  /** 打开时回填的初始值(完整绝对路径;nameOnly 时为文件名) */
  initialValue: string
  /** 仅输入名称(重命名):回填与提交均为文件名,不允许包含 / */
  nameOnly?: boolean
  submitText: string
  busy: boolean
  onSubmit: (value: string) => void
  onClose: () => void
}

/**
 * 单输入路径对话框:重命名 / 复制 / 移动 / 新建目录 / 新建文件 / 压缩 / 解压共用。
 * 路径模式做「非空 + 以 / 开头」前端校验,nameOnly 模式做「非空 + 不含 /」校验,
 * 其余(已存在、禁区等)由后端裁决后 toast。
 */
export function FilePathDialog({
  open,
  title,
  description,
  label,
  placeholder,
  hint,
  initialValue,
  nameOnly = false,
  submitText,
  busy,
  onSubmit,
  onClose,
}: FilePathDialogProps) {
  const [value, setValue] = useState(initialValue)
  const [error, setError] = useState<string | null>(null)

  // 每次打开重置为初始值(切换目标时也生效)
  useEffect(() => {
    if (open) {
      setValue(initialValue)
      setError(null)
    }
  }, [open, initialValue])

  const submit = () => {
    const v = value.trim()
    if (!v) {
      setError(nameOnly ? '请输入名称' : '请输入路径')
      return
    }
    if (nameOnly) {
      if (v.includes('/')) {
        setError('名称不能包含 /;如需移动到其他目录请使用「移动」')
        return
      }
    } else if (!v.startsWith('/')) {
      setError('路径必须以 / 开头(绝对路径)')
      return
    }
    onSubmit(v)
  }

  return (
    <Dialog open={open} title={title} description={description} onClose={onClose}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <TextField
          label={label}
          value={value}
          placeholder={placeholder}
          hint={hint}
          error={error ?? undefined}
          spellCheck={false}
          className="font-mono text-xs"
          onChange={(e) => {
            setValue(e.target.value)
            if (error) setError(null)
          }}
        />
        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            取消
          </Button>
          <Button type="submit" variant="primary" loading={busy}>
            {submitText}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
