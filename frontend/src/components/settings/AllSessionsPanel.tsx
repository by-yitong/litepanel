import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { LogOut, MonitorSmartphone } from 'lucide-react'
import { useState } from 'react'
import { api, qk } from '../../api/client'
import type { AdminSessionInfo } from '../../api/types'
import { Badge } from '../ui/Badge'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { IconButton } from '../ui/Button'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { formatRelativeTime } from '../../lib/format'
import { DeviceIcon } from './DeviceIcon'

/** 全部设备面板(admin-only,设置页「用户管理」Tab):全站用户会话列表 + 吊销 */
export function AllSessionsPanel() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const sessionsQuery = useQuery({ queryKey: qk.adminSessions, queryFn: () => api.adminSessions() })
  const [revokeTarget, setRevokeTarget] = useState<AdminSessionInfo | null>(null)

  const revokeMutation = useMutation({
    mutationFn: (session: AdminSessionInfo) => api.revokeAdminSession(session.id),
    onSuccess: (_data, session) => {
      toast(
        session.current ? '已吊销当前会话,正在返回登录页' : `已吊销「${session.username}」的设备`,
        'success',
      )
      setRevokeTarget(null)
      // 吊销当前会话后列表刷新会 401,由 api 层 handle401 统一清 token 跳登录
      void queryClient.invalidateQueries({ queryKey: qk.adminSessions })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '吊销失败,请重试', 'error'),
  })

  const sessions = sessionsQuery.data ?? []

  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="全部设备"
        description="所有用户的登录会话;吊销后该设备立即退出登录"
      />
      {sessionsQuery.isPending ? (
        <SkeletonRows rows={4} />
      ) : sessionsQuery.isError ? (
        <ErrorState
          message={`设备列表加载失败:${sessionsQuery.error instanceof Error ? sessionsQuery.error.message : '未知错误'}`}
          onRetry={() => void sessionsQuery.refetch()}
        />
      ) : sessions.length === 0 ? (
        <EmptyState
          icon={MonitorSmartphone}
          title="暂无登录设备"
          description="用户登录后此处会显示会话记录"
        />
      ) : (
        <div className="overflow-x-auto">
          <DataTable
            data={sessions}
            rowKey={(session) => session.id}
            columns={[
              {
                id: 'username',
                header: '用户',
                accessor: (session) => session.username,
                cellClassName: 'whitespace-nowrap font-medium text-slate-900',
                cell: (session) => session.username,
              },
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
                      <p className="text-xs text-slate-400">登录于 {formatRelativeTime(session.createdAt)}</p>
                    </div>
                  </div>
                ),
              },
              {
                id: 'lastSeenAt',
                header: '最近活跃',
                accessor: (session) => session.lastSeenAt,
                cellClassName: 'whitespace-nowrap text-xs',
                cell: (session) => formatRelativeTime(session.lastSeenAt),
              },
              {
                id: 'actions',
                header: '操作',
                headerClassName: 'text-right',
                cell: (session) => (
                  <div className="flex items-center justify-end">
                    <IconButton
                      label={`吊销 ${session.username} 的 ${session.deviceName}`}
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
      )}

      <ConfirmDialog
        open={revokeTarget !== null}
        title={`吊销「${revokeTarget?.username ?? ''}」的设备`}
        description={
          revokeTarget?.current
            ? '这是你当前浏览器所在的会话,吊销后需重新登录。'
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
