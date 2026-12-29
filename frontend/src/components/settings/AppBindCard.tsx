import { useMutation } from '@tanstack/react-query'
import { QRCodeSVG } from 'qrcode.react'
import { RefreshCw, ScanLine } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, ApiError } from '../../api/client'
import type { AppBindRequest, AppTicketData } from '../../api/types'
import { formatRelativeTime } from '../../lib/format'
import { Button } from '../ui/Button'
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
      <CardHeader title="App 绑定" />
      <CardBody>
        {error ? <p className="mb-3 text-sm text-danger-ink">{error}</p> : null}
        {ticket ? (
          <div className="flex flex-col items-start gap-4 sm:flex-row sm:items-center">
            {/* 白底衬垫保证深色模式下二维码可扫 */}
            <div className="shrink-0 rounded-xl bg-white p-3 shadow-xs">
              <QRCodeSVG value={qrValue} size={168} />
            </div>
            <div className="min-w-0 space-y-3">
              <p className="text-sm leading-relaxed text-slate-500">
                用 LitePanel App 扫码绑定,扫码后在弹窗中确认。5 分钟内有效,仅可用一次。
              </p>
              {generateButton}
            </div>
          </div>
        ) : (
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="min-w-0 text-sm leading-relaxed text-slate-500">
              {consumed
                ? '二维码已被使用,请重新生成。'
                : '用 LitePanel App 扫码绑定。5 分钟内有效,仅可用一次。'}
            </p>
            {generateButton}
          </div>
        )}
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
    </Card>
  )
}
