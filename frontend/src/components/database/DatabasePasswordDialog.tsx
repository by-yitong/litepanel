import { useEffect, useState } from 'react'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { TextField } from '../ui/Field'

export interface DatabasePasswordDialogProps {
  open: boolean
  /** 改密目标库名(弹窗按需挂载,空串时 open 应为 false) */
  databaseName: string
  loading?: boolean
  /** 校验通过后回调新密码;mutation 由调用方持有 */
  onSubmit: (password: string) => void
  onClose: () => void
}

/**
 * 库专属账号改密弹窗(MySQL / PostgreSQL 共用)。
 * 密码规则与后端一致:可打印 ASCII,不含引号与反斜杠;
 * 打开时重置输入,提交校验在前端,结果 toast 由调用方触发。
 */
export function DatabasePasswordDialog({
  open,
  databaseName,
  loading = false,
  onSubmit,
  onClose,
}: DatabasePasswordDialogProps) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    setPassword('')
    setError(null)
  }, [open])

  const submit = () => {
    if (!password) {
      setError('请输入新密码')
      return
    }
    if (/['"\\]/.test(password) || /[^\x20-\x7E]/.test(password)) {
      setError('密码仅支持可打印 ASCII 且不能包含引号、反斜杠')
      return
    }
    setError(null)
    onSubmit(password)
  }

  return (
    <Dialog
      open={open}
      title={`修改密码 · ${databaseName}`}
      description="修改该库专属账号的密码,旧密码立即失效"
      onClose={onClose}
    >
      <div className="space-y-4">
        <TextField
          label="新密码"
          name="db-account-new-password"
          type="password"
          autoComplete="new-password"
          placeholder="可打印 ASCII,不含引号与反斜杠"
          value={password}
          error={error ?? undefined}
          disabled={loading}
          onChange={(e) => {
            setPassword(e.target.value)
            if (error) setError(null)
          }}
        />
        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={loading}>
            取消
          </Button>
          <Button variant="primary" loading={loading} onClick={submit}>
            确认修改
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
