import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { QRCodeSVG } from 'qrcode.react'
import { RefreshCw, ScanLine, Smartphone, Unlink } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, ApiError, qk } from '../../api/client'
import type { AppBindRequest, AppTicketData, SessionInfo } from '../../api/types'
import { formatRelativeTime } from '../../lib/format'
import { Button, IconButton } from '../ui/Button'
import { DeviceIcon } from './DeviceIcon'
import { Card, CardBody, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { useToast } from '../ui/Toast'

/** 绑定请求轮询间隔(ms) */
const POLL_MS = 2000

/**
 * App 绑定卡(「账号」分区):生成一次性接入票据二维码,供 LitePanel App 扫码绑定面板。
 * 二维码内容(冻结契约):litepanel://bind?u=<origin>&t=<ticket>&n=<hostname>
 * v0.13:App 扫码后绑定请求挂起,本卡轮询并弹窗授权(允许/拒绝);决策即消费原 ticket,需重新生成。
 */
export function AppBindCard() {
  const { toast } = useToast()
  const queryClient = useQueryClient()
  /** 待解绑设备(确认弹窗) */
  const [unbindTarget, setUnbindTarget] = useState<SessionInfo | null>(null)
  // 已绑定 App 设备 = 本人未吊销会话中 deviceType=app 的记录(绑定时即建会话)
  const sessionsQuery = useQuery({ queryKey: qk.sessions, queryFn: api.sessions })
  const appDevices = (sessionsQuery.data ?? []).filter((d) => d.deviceType === 'app')
  const [ticket, setTicket] = useState<AppTicketData | null>(null)
  const [error, setError] = useState<string | null>(null)
  /** 二维码已随决策消费,提示重新生成 */
  const [consumed, setConsumed] = useState(false)
  /** 待决策请求队列,逐个弹窗(queue[0] 即当前弹窗中的那条) */
  const [queue, setQueue] = useState<AppBindRequest[]>([])
  /** 已弹过/已处理的 bindId,防止同一请求重复弹窗 */
  const seenBindIds = useRef(new Set<string>())

  const activeRequest = queue[0] ?? null

  const ticketMutation = useMutation({
    mutationFn: api.createAppTicket,
    onSuccess: (data) => {
      setTicket(data)
      setConsumed(false)
      setError(null)
    },
    onError: (err) => setError(err instanceof Error ? err.message : '票据生成失败,请重试'),
  })

  // 轮询当前 ticket 的挂起绑定请求:setTimeout 链 2s 一次;
  // 卸载 / 决策后(ticket 置空)/ 重新生成(ticket 更新)时经 cleanup 停止;
  // 请求失败静默重试,不打扰(票据未被扫描时接口返回空列表)
  useEffect(() => {
    if (!ticket) return
    let cancelled = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const poll = async () => {
      try {
        const data = await api.pendingAppBindRequests(ticket.ticket)
        if (cancelled) return
        const fresh = data.requests.filter((r) => !seenBindIds.current.has(r.bindId))
        if (fresh.length > 0) {
          for (const r of fresh) seenBindIds.current.add(r.bindId)
          setQueue((prev) => [...prev, ...fresh])
        }
      } catch {
        // 网络抖动等瞬时错误:静默,下个周期继续
      }
      if (!cancelled) timer = setTimeout(() => void poll(), POLL_MS)
    }
    void poll()
    return () => {
      cancelled = true
      if (timer) clearTimeout(timer)
    }
  }, [ticket])

  const decideMutation = useMutation({
    mutationFn: ({ request, approve }: { request: AppBindRequest; approve: boolean }) =>
      api.decideAppBind(request.bindId, approve),
    onSuccess: (_data, vars) => {
      toast(
        vars.approve
          ? `已允许 ${vars.request.deviceName},设备已记入登录设备`
          : `已拒绝 ${vars.request.deviceName}`,
        vars.approve ? 'success' : 'info',
      )
      void queryClient.invalidateQueries({ queryKey: qk.sessions })
      // 决策即消费原 ticket:停轮询并切换为「请重新生成」
      setTicket(null)
      setConsumed(true)
      setQueue((prev) => prev.filter((r) => r.bindId !== vars.request.bindId))
    },
    onError: (err, vars) => {
      // 404 = 该请求已不处于 pending(如已在别处处理):释放弹窗;其余错误保留弹窗供重试
      if (err instanceof ApiError && err.status === 404) {
        toast('该绑定请求已失效', 'info')
        setQueue((prev) => prev.filter((r) => r.bindId !== vars.request.bindId))
      } else {
        toast(err instanceof Error ? err.message : '操作失败,请重试', 'error')
      }
    },
  })

  const unbindMutation = useMutation({
    mutationFn: (device: SessionInfo) => api.revokeSession(device.id),
    onSuccess: (_data, device) => {
      toast(`已解绑 ${device.deviceName || '该设备'}`, 'success')
      setUnbindTarget(null)
      void queryClient.invalidateQueries({ queryKey: qk.sessions })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '解绑失败,请重试', 'error'),
  })

  const handleDecide = (approve: boolean) => {
    if (!activeRequest || decideMutation.isPending) return
    decideMutation.mutate({ request: activeRequest, approve })
  }

  // n=hostname 不含需转义字符,契约原文不要求 encodeURIComponent
  const qrValue = ticket
    ? `litepanel://bind?u=${encodeURIComponent(window.location.origin)}&t=${ticket.ticket}&n=${window.location.hostname}`
    : ''

  const generateButton = (
    <Button
      variant="primary"
      loading={ticketMutation.isPending}
      onClick={() => ticketMutation.mutate()}
      className="shrink-0"
    >
      {ticket ? <RefreshCw className="size-4" /> : <ScanLine className="size-4" />}
      {ticket ? '重新生成' : '生成二维码'}
    </Button>
  )

  return (
    <Card>
      <CardHeader title="App 绑定" actions={generateButton} />
      <CardBody>
        {error ? <p className="mb-3 text-sm text-danger-ink">{error}</p> : null}
        {ticket ? (
          <div className="flex flex-col items-start gap-4 sm:flex-row sm:items-center">
            {/* 白底衬垫保证深色模式下二维码可扫 */}
            <div className="shrink-0 rounded-xl bg-white p-3 shadow-xs">
              <QRCodeSVG value={qrValue} size={168} />
            </div>
            <p className="min-w-0 text-sm leading-relaxed text-slate-500">
              用 LitePanel App 扫码绑定,扫码后在弹窗中确认。5 分钟内有效,仅可用一次。
            </p>
          </div>
        ) : (
          <p className="text-sm leading-relaxed text-slate-500">
            {consumed
              ? '二维码已被使用,请重新生成。'
              : '用 LitePanel App 扫码绑定。5 分钟内有效,仅可用一次。'}
          </p>
        )}

        {/* 已绑定设备列表 */}
        <div className="mt-5">
          <p className="flex items-center gap-1.5 text-sm font-medium text-slate-900">
            <Smartphone className="size-4 text-slate-400" aria-hidden />
            已绑定设备
            {appDevices.length > 0 ? (
              <span className="text-xs font-normal text-slate-400">{appDevices.length} 台</span>
            ) : null}
          </p>
          {sessionsQuery.isPending ? (
            <p className="mt-3 text-sm text-slate-400">加载中…</p>
          ) : sessionsQuery.isError ? (
            <p className="mt-3 text-sm text-danger-ink">
              设备列表加载失败:
              {sessionsQuery.error instanceof Error ? sessionsQuery.error.message : '未知错误'}
            </p>
          ) : appDevices.length === 0 ? (
            <p className="mt-3 text-sm text-slate-400">暂无已绑定设备</p>
          ) : (
            <ul className="mt-2 space-y-1">
              {appDevices.map((device) => (
                <li
                  key={device.id}
                  className="flex items-center gap-3 rounded-xl px-3 py-2.5 transition-colors duration-150 ease-out hover:bg-slate-50"
                >
                  <DeviceIcon deviceType={device.deviceType} />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-medium text-slate-900">
                      {device.deviceName || '未知设备'}
                    </p>
                    <p className="truncate text-xs text-slate-400">
                      绑定于 {formatRelativeTime(device.createdAt)} · 最近活跃{' '}
                      {formatRelativeTime(device.lastSeenAt)}
                    </p>
                  </div>
                  <IconButton
                    label={`解绑 ${device.deviceName || '该设备'}`}
                    onClick={() => setUnbindTarget(device)}
                    className="shrink-0 text-danger-ink"
                  >
                    <Unlink className="size-4" />
                  </IconButton>
                </li>
              ))}
            </ul>
          )}
        </div>
      </CardBody>

      {/* 绑定授权弹窗:确认=允许,取消/关闭=拒绝;决策请求期间保持开窗(loading) */}
      <ConfirmDialog
        open={activeRequest !== null}
        title="设备绑定请求"
        description={
          activeRequest
            ? `设备「${activeRequest.deviceName}」请求绑定面板(${formatRelativeTime(activeRequest.requestedAt)}),是否允许?`
            : undefined
        }
        confirmText="允许"
        cancelText="拒绝"
        loading={decideMutation.isPending}
        onConfirm={() => handleDecide(true)}
        onClose={() => handleDecide(false)}
      />

      {/* 解绑确认:吊销该设备会话,App 需重新扫码绑定 */}
      <ConfirmDialog
        open={unbindTarget !== null}
        title="解绑设备"
        description={
          unbindTarget
            ? `解绑「${unbindTarget.deviceName || '该设备'}」后,该设备将退出登录,需重新扫码绑定。`
            : undefined
        }
        confirmText="解绑"
        loading={unbindMutation.isPending}
        onConfirm={() => {
          if (unbindTarget) unbindMutation.mutate(unbindTarget)
        }}
        onClose={() => setUnbindTarget(null)}
      />
    </Card>
  )
}
