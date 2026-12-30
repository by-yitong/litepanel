import { useQuery } from '@tanstack/react-query'
import { QRCodeSVG } from 'qrcode.react'
import { Boxes, CheckCircle2, Container, Layers, RefreshCw, ScanLine } from 'lucide-react'
import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Navigate, useNavigate } from 'react-router-dom'
import { api, getToken, qk, setToken } from '../api/client'
import { describeDevice } from '../lib/device'
import { BrandLogo } from '../components/BrandLogo'
import { Button } from '../components/ui/Button'
import { FormError, TextField } from '../components/ui/Field'
import { Spinner } from '../components/ui/Spinner'
import { Tabs, TabsList, TabsTrigger } from '../components/ui/Tabs'

const FEATURES = [
  { icon: Boxes, title: '应用管理' },
  { icon: Layers, title: '运行环境' },
  { icon: Container, title: '容器与任务' },
] as const

type LoginMode = 'password' | 'qr' | 'register'

/** 扫码面板阶段:creating=申请 qrId / waiting / scanned / expired / failed=创建失败 */
type QrPhase = 'creating' | 'waiting' | 'scanned' | 'expired' | 'failed'

/** 扫码登录面板:进入即申请 qrId,每 2s 轮询,confirmed 后携 token 进入面板 */
function QrLoginPanel() {
  const navigate = useNavigate()
  const [phase, setPhase] = useState<QrPhase>('creating')
  const [qrId, setQrId] = useState<string | null>(null)
  const [createError, setCreateError] = useState<string | null>(null)
  // 递增重建二维码(失效 / 手动刷新)
  const [attempt, setAttempt] = useState(0)

  // 申请 qrId(StrictMode 双挂载会请求两次,qrId 覆盖为后到值,前一个自然过期,无副作用)
  useEffect(() => {
    let cancelled = false
    setPhase('creating')
    setQrId(null)
    setCreateError(null)
    api
      .createQrLogin(describeDevice())
      .then((data) => {
        if (!cancelled) setQrId(data.qrId)
      })
      .catch((err) => {
        if (!cancelled) {
          setCreateError(err instanceof Error ? err.message : '二维码创建失败,请重试')
          setPhase('failed')
        }
      })
    return () => {
      cancelled = true
    }
  }, [attempt])

  // 轮询扫码状态:仅依赖 qrId,内部 setState 不重触发;卸载 / confirmed / expired 停止
  useEffect(() => {
    if (!qrId) return
    let cancelled = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const poll = async () => {
      try {
        const data = await api.pollQrLogin(qrId)
        if (cancelled) return
        if (data.status === 'confirmed' && data.token) {
          setToken(data.token)
          navigate('/', { replace: true })
          return
        }
        if (data.status === 'expired') {
          setPhase('expired')
          return
        }
        setPhase(data.status === 'scanned' ? 'scanned' : 'waiting')
      } catch {
        // 网络抖动等瞬时错误:保持当前阶段,下个周期继续轮询
      }
      if (!cancelled) timer = setTimeout(() => void poll(), 2000)
    }
    timer = setTimeout(() => void poll(), 2000)
    return () => {
      cancelled = true
      if (timer) clearTimeout(timer)
    }
  }, [qrId, navigate])

  const refresh = useCallback(() => setAttempt((n) => n + 1), [])

  if (phase === 'failed') {
    return (
      <div className="flex flex-col items-center gap-3">
        <div className="flex h-[204px] w-[204px] flex-col items-center justify-center gap-3 rounded-xl bg-canvas p-4 text-center">
          <ScanLine className="size-8 text-slate-400" aria-hidden />
          <p className="text-sm text-slate-500">{createError ?? '二维码创建失败'}</p>
          <Button size="sm" variant="secondary" onClick={refresh}>
            重试
          </Button>
        </div>
      </div>
    )
  }

  if (phase === 'expired') {
    return (
      <div className="flex flex-col items-center gap-3">
        <div className="flex h-[204px] w-[204px] flex-col items-center justify-center gap-3 rounded-xl bg-canvas p-4 text-center">
          <ScanLine className="size-8 text-slate-400" aria-hidden />
          <p className="text-sm text-slate-500">二维码已失效</p>
          <Button size="sm" variant="secondary" onClick={refresh}>
            <RefreshCw className="size-3.5" />
            刷新
          </Button>
        </div>
      </div>
    )
  }

  return (
    <div className="flex flex-col items-center">
      <div className="relative rounded-xl bg-white p-3 shadow-xs">
        {qrId ? (
          <QRCodeSVG
            value={`litepanel://login?u=${encodeURIComponent(window.location.origin)}&k=${qrId}`}
            size={180}
          />
        ) : (
          <div className="flex size-[180px] items-center justify-center">
            <Spinner />
          </div>
        )}
        {phase === 'scanned' ? (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 rounded-xl bg-white/95">
            <CheckCircle2 className="size-8 text-ok-ink" aria-hidden />
            <p className="text-sm font-medium text-slate-900">已扫码</p>
            <p className="text-xs text-slate-500">请在手机上确认登录</p>
          </div>
        ) : null}
      </div>
      <p className="mt-4 text-sm text-slate-500">
        {phase === 'scanned' ? '确认后自动进入面板' : '打开 LitePanel App 扫描二维码登录'}
      </p>
    </div>
  )
}

export default function LoginPage() {
  const navigate = useNavigate()
  const { data: status, isLoading } = useQuery({ queryKey: qk.authStatus, queryFn: api.authStatus })

  const [mode, setMode] = useState<LoginMode>('password')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [formError, setFormError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  if (isLoading) {
    return (
      <div className="flex h-full items-center justify-center">
        <Spinner />
      </div>
    )
  }
  if (status && !status.initialized) {
    return <Navigate to="/setup" replace />
  }
  if (getToken()) {
    return <Navigate to="/" replace />
  }

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setFormError(null)
    if (!username.trim() || !password) {
      setFormError('请输入用户名与密码')
      return
    }
    setSubmitting(true)
    try {
      const { token } = await api.login({
        username: username.trim(),
        password,
        deviceName: describeDevice(),
        deviceType: 'web',
      })
      setToken(token)
      navigate('/', { replace: true })
    } catch (err) {
      setFormError(err instanceof Error ? err.message : '登录失败,请重试')
    } finally {
      setSubmitting(false)
    }
  }

  const allowRegister = Boolean(status?.allowRegister)

  const onRegister = async (e: FormEvent) => {
    e.preventDefault()
    setFormError(null)
    if (!username.trim() || !password) {
      setFormError('请输入用户名与密码')
      return
    }
    if (password.length < 8) {
      setFormError('密码长度至少 8 位')
      return
    }
    if (confirm !== password) {
      setFormError('两次输入的密码不一致')
      return
    }
    setSubmitting(true)
    try {
      const { token } = await api.register({
        username: username.trim(),
        password,
        deviceName: describeDevice(),
        deviceType: 'web',
      })
      setToken(token)
      navigate('/', { replace: true })
    } catch (err) {
      setFormError(err instanceof Error ? err.message : '注册失败,请重试')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="flex min-h-full">
      {/* 品牌栏(墨色,与面板侧栏同源):窄屏隐藏 */}
      <aside className="hidden w-[420px] shrink-0 flex-col justify-center gap-16 bg-chrome p-10 text-white md:flex">
        <div className="flex items-center gap-3">
          <BrandLogo size={40} />
          <div>
            <p className="text-lg font-semibold tracking-wide">LitePanel</p>
          </div>
        </div>
        <div className="space-y-6">
          {FEATURES.map(({ icon: Icon, title }) => (
            <div key={title} className="flex items-center gap-3">
              <Icon className="size-5 shrink-0 text-on-chrome-accent" aria-hidden />
              <p className="text-sm font-medium">{title}</p>
            </div>
          ))}
        </div>
      </aside>

      {/* 登录表单 */}
      <div className="flex flex-1 items-center justify-center p-4">
        <div className="w-full max-w-sm rounded-xl bg-surface p-6 shadow-xs">
          <div className="mb-5">
            <div className="mb-4 flex items-center gap-3 md:hidden">
              <BrandLogo size={36} />
              <div>
                <p className="text-sm font-semibold text-slate-900">LitePanel</p>
              </div>
            </div>
            <h1 className="text-lg font-semibold text-slate-900">{mode === 'register' ? '注册' : '登录'}</h1>
          </div>
          <Tabs value={mode} onValueChange={(v) => setMode(v as LoginMode)}>
            <TabsList aria-label="登录方式" className="mb-5 w-full rounded-lg bg-canvas p-1">
              <TabsTrigger value="password" className="flex-1 justify-center">
                账号密码
              </TabsTrigger>
              <TabsTrigger value="qr" className="flex-1 justify-center">
                扫码登录
              </TabsTrigger>
              {allowRegister ? (
                <TabsTrigger value="register" className="flex-1 justify-center">
                  注册
                </TabsTrigger>
              ) : null}
            </TabsList>
          </Tabs>
          {mode === 'password' ? (
            <form onSubmit={onSubmit} noValidate className="space-y-4">
              <TextField
                label="用户名"
                name="login-username"
                autoComplete="username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
              />
              <TextField
                label="密码"
                name="login-password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
              <FormError message={formError} />
              <Button type="submit" variant="primary" className="w-full" loading={submitting}>
                登录
              </Button>
            </form>
          ) : mode === 'register' && allowRegister ? (
            <form onSubmit={onRegister} noValidate className="space-y-4">
              <TextField
                label="用户名"
                name="register-username"
                autoComplete="username"
                placeholder="3-32 字符,小写字母或下划线开头"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
              />
              <TextField
                label="密码"
                name="register-password"
                type="password"
                autoComplete="new-password"
                placeholder="至少 8 个字符"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
              <TextField
                label="确认密码"
                name="register-confirm"
                type="password"
                autoComplete="new-password"
                value={confirm}
                onChange={(e) => setConfirm(e.target.value)}
              />
              <FormError message={formError} />
              <Button type="submit" variant="primary" className="w-full" loading={submitting}>
                注册
              </Button>
            </form>
          ) : (
            <QrLoginPanel />
          )}
        </div>
      </div>
    </div>
  )
}
