import { useQuery } from '@tanstack/react-query'
import { Server } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Navigate, useNavigate } from 'react-router-dom'
import { api, qk, setToken } from '../api/client'
import { describeDevice } from '../lib/device'
import { Button } from '../components/ui/Button'
import { FormError, TextField } from '../components/ui/Field'
import { Spinner } from '../components/ui/Spinner'

export default function SetupPage() {
  const navigate = useNavigate()
  const { data: status, isLoading } = useQuery({ queryKey: qk.authStatus, queryFn: api.authStatus })

  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [errors, setErrors] = useState<{ username?: string; password?: string; confirm?: string }>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  if (isLoading) {
    return (
      <div className="flex h-full items-center justify-center">
        <Spinner />
      </div>
    )
  }
  if (status?.initialized) {
    return <Navigate to="/login" replace />
  }

  const validate = (): boolean => {
    const next: typeof errors = {}
    if (username.trim().length < 3 || username.trim().length > 32) {
      next.username = '用户名长度需为 3-32 个字符'
    }
    if (password.length < 8) {
      next.password = '密码至少 8 个字符'
    }
    if (confirm !== password) {
      next.confirm = '两次输入的密码不一致'
    }
    setErrors(next)
    return Object.keys(next).length === 0
  }

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setFormError(null)
    if (!validate()) return
    setSubmitting(true)
    try {
      const { token } = await api.setup({
        username: username.trim(),
        password,
        deviceName: describeDevice(),
        deviceType: 'web',
      })
      setToken(token)
      navigate('/', { replace: true })
    } catch (err) {
      setFormError(err instanceof Error ? err.message : '初始化失败,请重试')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="flex min-h-full items-center justify-center p-4">
      <div className="w-full max-w-md">
        <div className="mb-6 flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-lg bg-blue-600 text-white">
            <Server className="size-5" aria-hidden />
          </span>
          <div>
            <h1 className="text-lg font-semibold text-slate-900">初始化 LitePanel</h1>
            <p className="text-sm text-slate-500">创建管理员账号,开始使用面板</p>
          </div>
        </div>
        <form
          onSubmit={onSubmit}
          noValidate
          className="space-y-4 rounded-xl bg-surface p-6 shadow-xs"
        >
          <TextField
            label="用户名"
            name="setup-username"
            autoComplete="username"
            placeholder="3-32 个字符"
            value={username}
            error={errors.username}
            onChange={(e) => setUsername(e.target.value)}
          />
          <TextField
            label="密码"
            name="setup-password"
            type="password"
            autoComplete="new-password"
            placeholder="至少 8 个字符"
            value={password}
            error={errors.password}
            onChange={(e) => setPassword(e.target.value)}
          />
          <TextField
            label="确认密码"
            name="setup-confirm"
            type="password"
            autoComplete="new-password"
            placeholder="再次输入密码"
            value={confirm}
            error={errors.confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
          <FormError message={formError} />
          <Button type="submit" variant="primary" className="w-full" loading={submitting}>
            创建管理员并进入面板
          </Button>
        </form>
      </div>
    </div>
  )
}
