import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, LogOut, Search, Smartphone } from 'lucide-react'
import { useState } from 'react'
import { api, qk } from '../../api/client'
import type { SessionInfo } from '../../api/types'
import { Badge } from '../ui/Badge'
import { IconButton } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { formatRelativeTime } from '../../lib/format'
import { DeviceIcon } from './DeviceIcon'

/** 登录会话卡(所有登录用户,「账号」分区):本人会话列表,可吊销(含当前会话) */
export function SessionsCard() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const sessionsQuery = useQuery({ queryKey: qk.sessions, queryFn: api.sessions })
  const [revokeTarget, setRevokeTarget] = useState<SessionInfo | null>(null)
  const [keyword, setKeyword] = useState('')

  const revokeMutation = useMutation({
    mutationFn: (session: SessionInfo) => api.revokeSession(session.id),
    onSuccess: (_data, session) => {
      toast(
        session.current ? '已吊销当前会话,正在返回登录页' : '已吊销该设备',
        'success',
      )
      setRevokeTarget(null)
      // 吊销当前会话后列表刷新会 401,由 api 层 handle401 统一清 token 跳登录
      void queryClient.invalidateQueries({ queryKey: qk.sessions })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '吊销失败,请重试', 'error'),
  })

  const sessions = sessionsQuery.data ?? []
  const kw = keyword.trim().toLowerCase()
  const filtered = kw
    ? sessions.filter((s) =>
        [s.deviceName, s.deviceType].some((v) => v?.toLowerCase().includes(kw)),
      )
    : sessions

  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="登录会话"
        actions={
          <div className="relative w-44 sm:w-52">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-slate-400"
              aria-hidden
            />
            <input
              type="search"
              className="lp-input h-9 pl-8"
              placeholder="搜索设备"
              aria-label="搜索登录会话"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </div>
        }
      />
      {sessionsQuery.isPending ? (
        <SkeletonRows rows={3} />
      ) : sessionsQuery.isError ? (
        <ErrorState
          message={`会话列表加载失败:${sessionsQuery.error instanceof Error ? sessionsQuery.error.message : '未知错误'}`}
          onRetry={() => void sessionsQuery.refetch()}
        />
      ) : sessions.length === 0 ? (
        <EmptyState
          icon={Smartphone}
          title="暂无登录会话"
        />
      ) : filtered.length === 0 ? (
        <EmptyState icon={Search} title="没有匹配的会话" />
      ) : (
        <div className="relative">
          {/* 限高约5条(表头37px+5行×58px),不半行硬裁;表头吸顶,底部渐隐+常显滚动条提示可滚 */}
          <div className="lp-scroll-visible max-h-[20.5rem] overflow-y-auto overflow-x-auto [&_thead_th]:sticky [&_thead_th]:top-0 [&_thead_th]:z-10">
          <DataTable
            data={filtered}
            rowKey={(session) => session.id}
            columns={[
              {
                id: 'device',
                header: '设备',
                accessor: (session) => session.deviceName,
                cell: (session) => (
                  <div className="flex items-center gap-2.5">
                    <DeviceIcon deviceType={session.deviceType} />
                    <div className="min-w-0">
                      <p className="flex items-center gap-1.5 truncate text-sm font-medium text-slate-900">
                        <span className="truncate">{session.deviceName || '未知设备'}</span>
                        {session.current ? <Badge tone="blue">当前</Badge> : null}
                      </p>
                      <p className="text-xs text-slate-500">登录于 {formatRelativeTime(session.createdAt)}</p>
                    </div>
                  </div>
                ),
              },
              {
                id: 'lastSeenAt',
                header: '最近活跃',
                accessor: (session) => session.lastSeenAt,
                cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                cell: (session) => formatRelativeTime(session.lastSeenAt),
              },
              {
                id: 'actions',
                header: '操作',
                headerClassName: 'text-right',
                cell: (session) => (
                  <div className="flex items-center justify-end">
                    <IconButton
                      label={session.current ? '退出当前设备' : `吊销 ${session.deviceName}`}
                      tone="danger"
                      loading={revokeMutation.isPending && revokeTarget?.id === session.id}
                      onClick={() => setRevokeTarget(session)}
                    >
                      <LogOut className="size-4" />
                    </IconButton>
                  </div>
                ),
              },
            ]}
          />
          </div>
          {filtered.length > 5 ? (
            <>
              <div
                aria-hidden
                className="pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-gradient-to-t from-surface via-surface/70 to-transparent"
              />
              <p className="pointer-events-none absolute bottom-1.5 right-4 flex items-center gap-0.5 text-[11px] text-slate-500">
                滚动查看更多
                <ChevronDown className="size-3" aria-hidden />
              </p>
            </>
          ) : null}
        </div>
      )}

      <ConfirmDialog
        open={revokeTarget !== null}
        title={revokeTarget?.current ? '退出当前设备登录' : `吊销「${revokeTarget?.deviceName ?? ''}」`}
        description={
          revokeTarget?.current
            ? '将吊销当前浏览器所在的会话,吊销后需重新登录。'
            : '吊销后该设备的登录状态立即失效,如需使用须重新登录。'
        }
        confirmText="确认吊销"
        danger
        loading={revokeMutation.isPending}
        onConfirm={() => revokeTarget && revokeMutation.mutate(revokeTarget)}
        onClose={() => setRevokeTarget(null)}
      />
    </Card>
  )
}
