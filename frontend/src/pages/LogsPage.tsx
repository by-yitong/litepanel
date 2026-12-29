import { useQuery } from '@tanstack/react-query'
import { ScrollText } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, qk } from '../api/client'
import { Card } from '../components/ui/Card'
import { DataTable } from '../components/ui/DataTable'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { Pagination } from '../components/ui/Pagination'
import { Select } from '../components/ui/Select'
import { SkeletonRows } from '../components/ui/Skeleton'
import { useMe } from '../hooks/useMe'
import { formatDateTime } from '../lib/format'
import { auditActionLabel } from '../lib/labels'

const PAGE_SIZE = 20

/** 操作日志(admin 与普通用户可见;普通用户仅见自己的记录) */
export default function LogsPage() {
  const { isAdmin } = useMe()

  const [page, setPage] = useState(1)
  const [userId, setUserId] = useState('')
  const [actionInput, setActionInput] = useState('')
  const [action, setAction] = useState('')

  // 动作筛选 400ms 防抖,避免逐键请求
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setAction(actionInput.trim())
      setPage(1)
    }, 400)
    return () => window.clearTimeout(timer)
  }, [actionInput])

  const query = {
    page,
    pageSize: PAGE_SIZE,
    userId: userId ? Number(userId) : undefined,
    action: action || undefined,
  }

  // 用户下拉仅 admin 需要(GET /users 为 admin-only)
  const usersQuery = useQuery({ queryKey: qk.users, queryFn: api.listUsers, enabled: isAdmin === true })

  const logsQuery = useQuery({
    queryKey: qk.logs(query),
    queryFn: () => api.logs(query),
    // 筛选/翻页保留上一页不闪空;日志为实时数据,切回页面立即后台刷新
    placeholderData: (prev) => prev,
    staleTime: 0,
  })

  const logs = logsQuery.data?.items ?? []
  const hasFilter = userId !== '' || action !== ''

  return (
    <div className="space-y-4">
      <header>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">操作日志</h1>
        <p className="mt-1 text-sm text-slate-500">{isAdmin ? '全站记录' : '你的记录'}</p>
      </header>

      {/* 筛选(admin 专属:用户下拉 + 动作输入) */}
      {isAdmin ? (
        <div className="flex flex-wrap items-center gap-2">
          <Select
            className="w-40"
            ariaLabel="用户筛选"
            value={userId}
            onChange={(v) => {
              setUserId(v)
              setPage(1)
            }}
          >
            <option value="">全部用户</option>
            {(usersQuery.data ?? []).map((user) => (
              <option key={user.id} value={user.id}>
                {user.username}
              </option>
            ))}
          </Select>
          <input
            className="lp-input w-56"
            aria-label="动作筛选"
            placeholder="动作,如 site.enable"
            value={actionInput}
            onChange={(e) => setActionInput(e.target.value)}
          />
        </div>
      ) : null}

      <Card className="overflow-hidden">
        {logsQuery.isPending ? (
          <SkeletonRows rows={6} />
        ) : logsQuery.isError ? (
          <ErrorState
            message={`日志加载失败:${logsQuery.error instanceof Error ? logsQuery.error.message : '未知错误'}`}
            onRetry={() => void logsQuery.refetch()}
          />
        ) : logs.length === 0 ? (
          <EmptyState
            icon={ScrollText}
            title={hasFilter ? '没有符合条件的日志' : '暂无操作日志'}
            description={hasFilter ? '试试调整筛选条件' : undefined}
          />
        ) : (
          <>
            <div className="overflow-x-auto">
              <DataTable
                data={logs}
                rowKey={(log) => log.id}
                columns={[
                  {
                    id: 'createdAt',
                    header: '时间',
                    accessor: (log) => log.createdAt,
                    cellClassName: 'whitespace-nowrap text-xs',
                    cell: (log) => formatDateTime(log.createdAt),
                  },
                  {
                    id: 'username',
                    header: '操作人',
                    accessor: (log) => log.username,
                    cellClassName: 'whitespace-nowrap font-medium text-slate-800',
                    cell: (log) => log.username,
                  },
                  {
                    id: 'action',
                    header: '动作',
                    accessor: (log) => log.action,
                    cellClassName: 'whitespace-nowrap',
                    cell: (log) => auditActionLabel(log.action),
                  },
                  {
                    id: 'target',
                    header: '对象',
                    accessor: (log) => log.targetName,
                    cell: (log) =>
                      log.targetName ? (
                        <span className="block max-w-48 truncate" title={`${log.targetType} #${log.targetId ?? '—'}`}>
                          {log.targetName}
                        </span>
                      ) : (
                        <span className="text-slate-400">—</span>
                      ),
                  },
                  {
                    id: 'detail',
                    header: '摘要',
                    accessor: (log) => log.detail,
                    cell: (log) =>
                      log.detail ? (
                        <span className="block max-w-64 truncate text-xs text-slate-500" title={log.detail}>
                          {log.detail}
                        </span>
                      ) : (
                        <span className="text-slate-400">—</span>
                      ),
                  },
                ]}
              />
            </div>
            <Pagination
              page={page}
              pageSize={PAGE_SIZE}
              total={logsQuery.data?.total ?? 0}
              onChange={setPage}
            />
          </>
        )}
      </Card>
    </div>
  )
}
