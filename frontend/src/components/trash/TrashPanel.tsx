/**
 * 回收站面板(/trash 页与文件页弹窗共用):文件/数据库 Tab + 列表卡 + 行级恢复/彻底删除 + 清空。
 * Tab 受控(页面用 ?tab= 持久化,弹窗用内部状态);恢复成功失效对应源列表缓存,
 * 失败直接展示后端 message;统计卡与保留天数配置在 /trash 页,不在此面板。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Database, FileText, Folder, Inbox, RotateCcw, Trash2 } from 'lucide-react'
import { useCallback, useState } from 'react'
import { dbQk } from '../../api/database'
import { pgQk } from '../../api/database-pg'
import { sqliteQk } from '../../api/database-sqlite'
import { filesQk } from '../../api/files'
import { trashApi, trashQk, type TrashDatabaseItem, type TrashFileItem } from '../../api/trash'
import { useMe } from '../../hooks/useMe'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Button, IconButton } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { DataTable } from '../ui/DataTable'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { SkeletonRows } from '../ui/Skeleton'
import { Tabs, TabsList, TabsTrigger } from '../ui/Tabs'
import { useToast } from '../ui/Toast'
import { formatBytes, formatDateTime } from '../../lib/format'

export type TrashTab = 'files' | 'databases'

/** 数据库类型 → 徽章(与 DatabasesPage 类型 tab 同名) */
const DB_TYPE_META: Record<TrashDatabaseItem['dbType'], { label: string; tone: BadgeTone }> = {
  mysql: { label: 'MySQL', tone: 'blue' },
  postgres: { label: 'PostgreSQL', tone: 'cyan' },
  sqlite: { label: 'SQLite', tone: 'slate' },
}

/** 彻底删除目标(文件 / 数据库两类共用一个确认框) */
interface PurgeTarget {
  kind: TrashTab
  id: number
  name: string
}

// ---------- 面板 ----------

export interface TrashPanelProps {
  /** 当前 Tab(受控;页面 ?tab= 持久化 / 弹窗内部状态) */
  tab: TrashTab
  onTabChange: (tab: TrashTab) => void
}

export function TrashPanel({ tab, onTabChange }: TrashPanelProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { isAdmin } = useMe()

  const filesQuery = useQuery({ queryKey: trashQk.files, queryFn: trashApi.listFiles })
  const databasesQuery = useQuery({ queryKey: trashQk.databases, queryFn: trashApi.listDatabases })

  const fileItems = filesQuery.data?.items ?? []
  const dbItems = databasesQuery.data?.items ?? []

  const [purgeTarget, setPurgeTarget] = useState<PurgeTarget | null>(null)
  /** 清空目标(由对应列表卡头部按钮设置;null = 关闭) */
  const [clearKind, setClearKind] = useState<TrashTab | null>(null)

  const invalidateTrash = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: trashQk.all })
  }, [queryClient])

  // ---- 文件:恢复 / 彻底删除 / 清空 ----
  // 恢复成功同时失效文件列表缓存(原目录列表会出现该条目)
  const restoreFileMutation = useMutation({
    mutationFn: (id: number) => trashApi.restoreFile(id),
    onSuccess: (result) => {
      invalidateTrash()
      void queryClient.invalidateQueries({ queryKey: filesQk.allLists })
      void queryClient.invalidateQueries({ queryKey: filesQk.allSearches })
      toast(`已恢复到 ${result.path}`, 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '恢复失败', 'error'),
  })
  const purgeFileMutation = useMutation({
    mutationFn: (id: number) => trashApi.deleteFile(id),
    onSuccess: () => {
      invalidateTrash()
      setPurgeTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })
  const clearFilesMutation = useMutation({
    mutationFn: () => trashApi.clearFiles(),
    onSuccess: () => {
      invalidateTrash()
      setClearKind(null)
      toast('文件回收站已清空', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '清空失败', 'error'),
  })

  // ---- 数据库:恢复 / 彻底删除 / 清空 ----
  // 恢复成功同时失效三类库列表缓存(MySQL / PG 各服务器级联 + SQLite 文件列表)
  const restoreDbMutation = useMutation({
    mutationFn: (id: number) => trashApi.restoreDatabase(id),
    onSuccess: (result) => {
      invalidateTrash()
      void queryClient.invalidateQueries({ queryKey: dbQk.servers })
      void queryClient.invalidateQueries({ queryKey: pgQk.servers })
      void queryClient.invalidateQueries({ queryKey: sqliteQk.files })
      toast(`已恢复数据库 ${result.name}`, 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '恢复失败', 'error'),
  })
  const purgeDbMutation = useMutation({
    mutationFn: (id: number) => trashApi.deleteDatabase(id),
    onSuccess: () => {
      invalidateTrash()
      setPurgeTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })
  const clearDbsMutation = useMutation({
    mutationFn: () => trashApi.clearDatabases(),
    onSuccess: () => {
      invalidateTrash()
      setClearKind(null)
      toast('数据库回收站已清空', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '清空失败', 'error'),
  })

  // ---- 行操作稳定回调 ----
  const handleRestoreFile = useCallback(
    (item: TrashFileItem) => restoreFileMutation.mutate(item.id),
    [restoreFileMutation],
  )
  const handlePurgeFile = useCallback(
    (item: TrashFileItem) => setPurgeTarget({ kind: 'files', id: item.id, name: item.name }),
    [],
  )
  const handleRestoreDb = useCallback(
    (item: TrashDatabaseItem) => restoreDbMutation.mutate(item.id),
    [restoreDbMutation],
  )
  const handlePurgeDb = useCallback(
    (item: TrashDatabaseItem) => setPurgeTarget({ kind: 'databases', id: item.id, name: item.name }),
    [],
  )

  const confirmPurge = useCallback(() => {
    if (!purgeTarget) return
    if (purgeTarget.kind === 'files') purgeFileMutation.mutate(purgeTarget.id)
    else purgeDbMutation.mutate(purgeTarget.id)
  }, [purgeTarget, purgeFileMutation, purgeDbMutation])

  const closePurge = useCallback(() => setPurgeTarget(null), [])
  const closeClear = useCallback(() => setClearKind(null), [])
  const confirmClear = useCallback(() => {
    if (clearKind === 'files') clearFilesMutation.mutate()
    else if (clearKind === 'databases') clearDbsMutation.mutate()
  }, [clearKind, clearFilesMutation, clearDbsMutation])

  // ---- 派生态:行级执行中(mutation.variables 为该行 id) ----
  const restoringFileId = restoreFileMutation.isPending ? restoreFileMutation.variables : null
  const purgingFileId = purgeFileMutation.isPending ? purgeFileMutation.variables : null
  const restoringDbId = restoreDbMutation.isPending ? restoreDbMutation.variables : null
  const purgingDbId = purgeDbMutation.isPending ? purgeDbMutation.variables : null

  const purgeBusy = purgeTarget?.kind === 'files' ? purgeFileMutation.isPending : purgeDbMutation.isPending
  const clearBusy = clearKind === 'files' ? clearFilesMutation.isPending : clearDbsMutation.isPending
  const clearCount = clearKind === 'files' ? fileItems.length : dbItems.length

  return (
    <div className="space-y-3">
      {/* 类型 tab(样式照抄 DatabasesPage 顶部类型 tab) */}
      <Tabs value={tab} onValueChange={(v) => onTabChange(v as TrashTab)}>
        <TabsList aria-label="回收站类型">
          <TabsTrigger value="files">文件</TabsTrigger>
          <TabsTrigger value="databases">数据库</TabsTrigger>
        </TabsList>
      </Tabs>

      {tab === 'files' ? (
        <Card className="overflow-hidden">
          <CardHeader
            title="文件回收站"
            description={
              isAdmin
                ? '管理员可见全部用户的删除条目;恢复时回到原路径'
                : '仅显示你删除的文件与目录;恢复时回到原路径'
            }
            actions={
              <Button
                size="sm"
                variant="danger"
                disabled={filesQuery.isPending || fileItems.length === 0}
                loading={clearFilesMutation.isPending}
                onClick={() => setClearKind('files')}
              >
                <Trash2 className="size-3.5" />
                清空回收站
              </Button>
            }
          />
          {filesQuery.isPending ? (
            <SkeletonRows rows={5} />
          ) : filesQuery.isError ? (
            <ErrorState
              message={`回收站文件加载失败:${filesQuery.error instanceof Error ? filesQuery.error.message : '未知错误'}`}
              onRetry={() => void filesQuery.refetch()}
            />
          ) : fileItems.length === 0 ? (
            <EmptyState
              icon={Inbox}
              title="回收站是空的"
              description="保留期内可恢复"
            />
          ) : (
            <div className="lp-scroll overflow-x-auto">
              <DataTable
                data={fileItems}
                rowKey={(item) => item.id}
                columns={[
                  {
                    id: 'name',
                    header: '名称',
                    accessor: (item) => item.name,
                    cellClassName: 'max-w-44',
                    cell: (item) => (
                      <div className="flex min-w-0 items-center gap-1.5">
                        {item.isDir ? (
                          <Folder className="size-4 shrink-0 text-accent-ink" aria-hidden />
                        ) : (
                          <FileText className="size-4 shrink-0 text-slate-400" aria-hidden />
                        )}
                        <span className="truncate font-mono text-xs font-medium text-slate-900" title={item.name}>
                          {item.name}
                        </span>
                      </div>
                    ),
                  },
                  {
                    id: 'origPath',
                    header: '原路径',
                    accessor: (item) => item.origPathView,
                    cellClassName: 'max-w-52 truncate font-mono text-xs text-slate-500',
                    cell: (item) => <span title={item.origPathView}>{item.origPathView}</span>,
                  },
                  {
                    id: 'size',
                    header: '大小',
                    accessor: (item) => item.size,
                    headerClassName: 'text-right',
                    cellClassName: 'whitespace-nowrap text-right text-xs tabular-nums text-slate-600',
                    cell: (item) => formatBytes(item.size),
                  },
                  ...(isAdmin
                    ? [
                        {
                          id: 'owner',
                          header: '归属',
                          accessor: (item: TrashFileItem) => item.ownerUsername,
                          cell: (item: TrashFileItem) => <Badge tone="slate">{item.ownerUsername || '—'}</Badge>,
                        },
                      ]
                    : []),
                  {
                    id: 'deletedAt',
                    header: '删除时间',
                    accessor: (item) => item.deletedAt,
                    cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                    cell: (item) => formatDateTime(item.deletedAt),
                  },
                  {
                    id: 'expiresAt',
                    header: '到期时间',
                    accessor: (item) => item.expiresAt,
                    cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                    cell: (item) => formatDateTime(item.expiresAt),
                  },
                  {
                    id: 'actions',
                    header: '操作',
                    headerClassName: 'text-right',
                    cell: (item) => {
                      const busy = restoringFileId === item.id || purgingFileId === item.id
                      return (
                        <div className="flex items-center justify-end gap-1">
                          <Button size="sm" variant="secondary" disabled={busy} onClick={() => handleRestoreFile(item)}>
                            <RotateCcw className="size-3.5" />
                            恢复
                          </Button>
                          <IconButton
                            label={`彻底删除 ${item.name}`}
                            tone="danger"
                            disabled={busy}
                            onClick={() => handlePurgeFile(item)}
                          >
                            <Trash2 className="size-4" />
                          </IconButton>
                        </div>
                      )
                    },
                  },
                ]}
              />
            </div>
          )}
        </Card>
      ) : (
        <Card className="overflow-hidden">
          <CardHeader
            title="数据库回收站"
            description={
              isAdmin
                ? '管理员可见全部用户的删除条目;恢复失败原因见提示'
                : '仅显示你删除的数据库;恢复失败原因见提示'
            }
            actions={
              <Button
                size="sm"
                variant="danger"
                disabled={databasesQuery.isPending || dbItems.length === 0}
                loading={clearDbsMutation.isPending}
                onClick={() => setClearKind('databases')}
              >
                <Trash2 className="size-3.5" />
                清空回收站
              </Button>
            }
          />
          {databasesQuery.isPending ? (
            <SkeletonRows rows={5} />
          ) : databasesQuery.isError ? (
            <ErrorState
              message={`回收站数据库加载失败:${databasesQuery.error instanceof Error ? databasesQuery.error.message : '未知错误'}`}
              onRetry={() => void databasesQuery.refetch()}
            />
          ) : dbItems.length === 0 ? (
            <EmptyState
              icon={Database}
              title="回收站是空的"
              description="保留期内可恢复"
            />
          ) : (
            <div className="lp-scroll overflow-x-auto">
              <DataTable
                data={dbItems}
                rowKey={(item) => item.id}
                columns={[
                  {
                    id: 'name',
                    header: '数据库',
                    accessor: (item) => item.name,
                    cellClassName: 'max-w-44 truncate font-mono text-xs font-medium text-slate-900',
                    cell: (item) => <span title={item.name}>{item.name}</span>,
                  },
                  {
                    id: 'dbType',
                    header: '类型',
                    accessor: (item) => item.dbType,
                    cell: (item) => {
                      const typeMeta = DB_TYPE_META[item.dbType]
                      return <Badge tone={typeMeta?.tone ?? 'slate'}>{typeMeta?.label ?? item.dbType}</Badge>
                    },
                  },
                  {
                    id: 'serverName',
                    header: '服务器',
                    accessor: (item) => item.serverName,
                    cellClassName: 'max-w-40 truncate text-xs text-slate-600',
                    cell: (item) => <span title={item.serverName}>{item.serverName || '—'}</span>,
                  },
                  {
                    id: 'size',
                    header: '大小',
                    accessor: (item) => item.size,
                    headerClassName: 'text-right',
                    cellClassName: 'whitespace-nowrap text-right text-xs tabular-nums text-slate-600',
                    cell: (item) => formatBytes(item.size),
                  },
                  ...(isAdmin
                    ? [
                        {
                          id: 'owner',
                          header: '归属',
                          accessor: (item: TrashDatabaseItem) => item.ownerUsername,
                          cell: (item: TrashDatabaseItem) => (
                            <Badge tone="slate">{item.ownerUsername || '—'}</Badge>
                          ),
                        },
                      ]
                    : []),
                  {
                    id: 'deletedAt',
                    header: '删除时间',
                    accessor: (item) => item.deletedAt,
                    cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                    cell: (item) => formatDateTime(item.deletedAt),
                  },
                  {
                    id: 'expiresAt',
                    header: '到期时间',
                    accessor: (item) => item.expiresAt,
                    cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                    cell: (item) => formatDateTime(item.expiresAt),
                  },
                  {
                    id: 'actions',
                    header: '操作',
                    headerClassName: 'text-right',
                    cell: (item) => {
                      const busy = restoringDbId === item.id || purgingDbId === item.id
                      return (
                        <div className="flex items-center justify-end gap-1">
                          <Button size="sm" variant="secondary" disabled={busy} onClick={() => handleRestoreDb(item)}>
                            <RotateCcw className="size-3.5" />
                            恢复
                          </Button>
                          <IconButton
                            label={`彻底删除 ${item.name}`}
                            tone="danger"
                            disabled={busy}
                            onClick={() => handlePurgeDb(item)}
                          >
                            <Trash2 className="size-4" />
                          </IconButton>
                        </div>
                      )
                    },
                  },
                ]}
              />
            </div>
          )}
        </Card>
      )}

      {/* 彻底删除确认(文件 / 数据库共用) */}
      <ConfirmDialog
        open={purgeTarget !== null}
        title={`彻底删除「${purgeTarget?.name ?? ''}」`}
        description="将立即彻底删除,不可恢复;此操作不经过回收站。"
        confirmText="彻底删除"
        danger
        loading={purgeBusy}
        onConfirm={confirmPurge}
        onClose={closePurge}
      />

      {/* 清空确认(按点击来源区分两类) */}
      <ConfirmDialog
        open={clearKind !== null}
        title={clearKind === 'files' ? '清空文件回收站' : '清空数据库回收站'}
        description={`将彻底删除全部 ${clearCount} 项,不可恢复。`}
        confirmText="清空回收站"
        danger
        loading={clearBusy}
        onConfirm={confirmClear}
        onClose={closeClear}
      />
    </div>
  )
}
