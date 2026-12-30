import { useMutation } from '@tanstack/react-query'
import { CheckCircle2, Save } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { api } from '../../api/client'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { FormError, TextField } from '../ui/Field'

/**
 * 修改密码弹窗(设置页按钮与顶栏头像菜单共用同一弹窗):
 * 表单不常驻页面,点击入口才打开;成功后保留弹窗显示结果,关闭时清空。
 */
export function ChangePasswordDialog({
  open,
  onClose,
}: {
  open: boolean
  onClose: () => void
}) {
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [errors, setErrors] = useState<{
    oldPassword?: string
    newPassword?: string
    confirm?: string
  }>({})
  const [formError, setFormError] = useState<string | null>(null)

  const passwordMutation = useMutation({
    mutationFn: () => api.changePassword({ oldPassword, newPassword }),
    onSuccess: () => {
      setOldPassword('')
      setNewPassword('')
      setConfirm('')
      setErrors({})
      setFormError(null)
    },
    onError: (err) => {
      setFormError(err instanceof Error ? err.message : '修改失败,请重试')
    },
  })

  const handleClose = () => {
    if (passwordMutation.isPending) return
    setOldPassword('')
    setNewPassword('')
    setConfirm('')
    setErrors({})
    setFormError(null)
    passwordMutation.reset()
    onClose()
  }

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    setFormError(null)
    const next: typeof errors = {}
    if (!oldPassword) next.oldPassword = '请输入当前密码'
    if (newPassword.length < 8) next.newPassword = '新密码至少 8 个字符'
    if (confirm !== newPassword) next.confirm = '两次输入的新密码不一致'
    setErrors(next)
    if (Object.keys(next).length > 0) return
    passwordMutation.mutate()
  }

  return (
    <Dialog open={open} title="修改密码" onClose={handleClose}>
      <form onSubmit={onSubmit} noValidate className="space-y-4">
        <TextField
          label="当前密码"
          name="old-password"
          type="password"
          autoComplete="current-password"
          autoFocus
          value={oldPassword}
          error={errors.oldPassword}
          onChange={(e) => setOldPassword(e.target.value)}
        />
        <TextField
          label="新密码"
          name="new-password"
          type="password"
          autoComplete="new-password"
          placeholder="至少 8 个字符"
          value={newPassword}
          error={errors.newPassword}
          onChange={(e) => setNewPassword(e.target.value)}
        />
        <TextField
          label="确认新密码"
          name="confirm-password"
          type="password"
          autoComplete="new-password"
          value={confirm}
          error={errors.confirm}
          onChange={(e) => setConfirm(e.target.value)}
        />
        <FormError message={formError} />
        <div className="flex items-center justify-between gap-3 pt-1">
          {passwordMutation.isSuccess ? (
            <p
              className="flex items-center gap-1.5 text-xs text-ok-ink"
              role="status"
            >
              <CheckCircle2 className="size-3.5 shrink-0" aria-hidden />
              密码已修改,其他设备已全部退出登录
            </p>
          ) : (
            <span />
          )}
          <div className="flex shrink-0 gap-2">
            <Button type="button" variant="secondary" onClick={handleClose}>
              {passwordMutation.isSuccess ? '完成' : '取消'}
            </Button>
            <Button type="submit" variant="primary" loading={passwordMutation.isPending}>
              <Save className="size-4" />
              保存新密码
            </Button>
          </div>
        </div>
      </form>
    </Dialog>
  )
}
