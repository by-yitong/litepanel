import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { HardDrive, Plus, Sparkles, Table2, Trash2 } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'

import { useMe } from '../../../hooks/useMe'
import { sqliteApi, sqliteQk, type DbTableInfo, type SqliteFileInfo } from '../../../api/database-sqlite'
import { formatBytes, formatDateTime } from '../../../lib/format'
import { Badge } from '../../ui/Badge'
import { Button, IconButton } from '../../ui/Button'
import { Card, CardHeader } from '../../ui/Card'
import { ConfirmDialog } from '../../ui/ConfirmDialog'
import { DataTable } from '../../ui/DataTable'
import { DeleteToTrashDialog } from '../../ui/DeleteToTrashDialog'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { SkeletonRows } from '../../ui/Skeleton'
import { useToast } from '../../ui/Toast'
import { TableManager, type DbTableAdapter } from '../tables/TableManager'
import { SqliteCreateFileDialog } from './CreateFileDialog'
import { SqliteTablesDrawer } from './TablesDrawer'

/**
 * SQLite tab:文件库表格(名称/大小/表数/归属(admin)/创建时间/操作)
 * + 新建弹窗 + 表结构抽屉 + VACUUM 整理。全员按归属隔离。
 * 「查询数据」进入表级管理层(TableManager 可视化浏览:选表→浏览/筛选/编辑行)。
 */
export function SqliteTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { isAdmin } = useMe()

  const filesQuery = useQuery({ queryKey: sqliteQk.files, queryFn: sqliteApi.listFiles })

  const [createOpen, setCreateOpen] = useState(false)
  const [tablesTarget, setTablesTarget] = useState<SqliteFileInfo | null>(null)
  const [vacuumTarget, setVacuumTarget] = useState<SqliteFileInfo | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<SqliteFileInfo | null>(null)
  /** 表级管理层目标文件(v0.8;设置时整层渲染 TableManager) */
  const [manageTarget, setManageTarget] = useState<SqliteFileInfo | null>(null)

  // 表级管理 adapter:tables 列表用既有 /tables 端点映射为 DbTableInfo(契约)
  const manageFileId = manageTarget?.id ?? null
  const manageAdapter = useMemo<DbTableAdapter | null>(() => {
    if (manageFileId === null) return null
    const fileId = manageFileId
    return {
      engine: 'sqlite',
      listTables: async () => {
        const tables = await sqliteApi.listTables(fileId)
        return tables.map(
          (t): DbTableInfo => ({ name: t.name, rows: null, sizeKB: null, comment: '' }),
        )
      },
      getStructure: (table) => sqliteApi.getTableStructure(fileId, table),
      getRows: (table, page, pageSize, sort) =>
        sqliteApi.getTableRows(fileId, table, {
          page,
          pageSize,
          sort: sort?.column,
          order: sort?.order,
        }),
      // 条件查询(TableManager 据 adapter.queryTable 显隐「查询」入口)
      queryTable: (table, payload) => sqliteApi.queryTable(fileId, table, payload),
      insertRow: (table, values) => sqliteApi.insertRow(fileId, { table, values }),
      updateRow: (table, pk, values) => sqliteApi.updateRow(fileId, { table, pk, values }),
      deleteRow: (table, pk) => sqliteApi.deleteRow(fileId, { table, pk }),
      exportDb: (table) => sqliteApi.exportDatabase(fileId, table),
      importDb: async (file) => {
        const result = await sqliteApi.importDatabase(fileId, file)
        // 失效 qk 契约键(tables 前缀级联 structure / rows,同时刷新表清单抽屉缓存)
        void queryClient.invalidateQueries({ queryKey: sqliteQk.tables(fileId) })
        return result
      },
      createTable: async (payload) => {
        const result = await sqliteApi.createTable(fileId, payload)
        void queryClient.invalidateQueries({ queryKey: sqliteQk.tables(fileId) })
        return result
      },
      dropTable: async (table) => {
        const result = await sqliteApi.dropTable(fileId, table)
        void queryClient.invalidateQueries({ queryKey: sqliteQk.tables(fileId) })
        return result
      },
      truncateTable: async (table) => {
        const result = await sqliteApi.truncateTable(fileId, table)
        void queryClient.invalidateQueries({ queryKey: sqliteQk.tables(fileId) })
        return result
      },
    }
  }, [manageFileId, queryClient])

  const deleteMutation = useMutation({
    mutationFn: (v: { id: number; permanent: boolean }) => sqliteApi.deleteFile(v.id, v.permanent),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: sqliteQk.files })
      setDeleteTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const vacuumMutation = useMutation({
    mutationFn: (fileId: number) => sqliteApi.vacuum(fileId),
    onSuccess: () => {
      // 整理后文件大小变化:刷新列表呈现,同时给一条成功反馈
      void queryClient.invalidateQueries({ queryKey: sqliteQk.files })
      toast('整理完成', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '整理失败', 'error'),
  })

  const openCreate = useCallback(() => setCreateOpen(true), [])
  const closeCreate = useCallback(() => setCreateOpen(false), [])
  const closeTables = useCallback(() => setTablesTarget(null), [])

  const openVacuum = useCallback((file: SqliteFileInfo) => setVacuumTarget(file), [])
  const closeVacuum = useCallback(() => setVacuumTarget(null), [])
  const confirmVacuum = useCallback(() => {
    if (vacuumTarget) vacuumMutation.mutate(vacuumTarget.id)
  }, [vacuumMutation, vacuumTarget])

  const openDelete = useCallback((file: SqliteFileInfo) => setDeleteTarget(file), [])
  const closeDelete = useCallback(() => setDeleteTarget(null), [])
  const confirmDelete = useCallback(
    (permanent: boolean) => {
      if (deleteTarget) deleteMutation.mutate({ id: deleteTarget.id, permanent })
    },
    [deleteMutation, deleteTarget],
  )

  /** 表级管理「返回」:回到文件库列表 */
  const closeManage = useCallback(() => setManageTarget(null), [])

  const files = filesQuery.data ?? []
  const showOwnerColumn = isAdmin === true
  const vacuumingId = vacuumMutation.isPending && vacuumTarget ? vacuumTarget.id : null

  // 表级管理层(v0.8):整层替换 tab 内容
  if (manageTarget && manageAdapter) {
    return (
      <TableManager
        title={manageTarget.name}
        description={`SQLite · ${formatBytes(manageTarget.sizeBytes)} · ${manageTarget.tables} 张表`}
        adapter={manageAdapter}
        onBack={closeManage}
      />
    )
  }

  return (
    <div className="space-y-4">
      <Card className="overflow-hidden">
        <CardHeader
          title="SQLite 文件库"
          description={isAdmin ? '管理员可见全部文件;普通用户仅见自己名下的库' : '仅显示你名下的数据库文件'}
          actions={
            <Button size="sm" variant="primary" onClick={openCreate}>
              <Plus className="size-3.5" />
              新建数据库
            </Button>
          }
        />
        {filesQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : filesQuery.isError ? (
          <ErrorState
            message={`文件库列表加载失败:${filesQuery.error instanceof Error ? filesQuery.error.message : '未知错误'}`}
            onRetry={() => void filesQuery.refetch()}
          />
        ) : files.length === 0 ? (
          <EmptyState
            icon={HardDrive}
            title="暂无数据库文件"
            description="点击右上角「新建数据库」创建 SQLite 文件库"
            action={
              <Button variant="primary" onClick={openCreate}>
                <Plus className="size-4" />
                新建数据库
              </Button>
            }
          />
        ) : (
          <div className="lp-scroll overflow-x-auto">
            <DataTable
              data={files}
              rowKey={(file) => file.id}
              columns={[
                {
                  id: 'name',
                  header: '名称',
                  accessor: (file) => file.name,
                  cellClassName: 'max-w-48 truncate font-mono text-xs font-medium text-slate-900',
                  cell: (file) => <span title={file.name}>{file.name}</span>,
                },
                {
                  id: 'size',
                  header: '大小',
                  accessor: (file) => file.sizeBytes,
                  headerClassName: 'text-right',
                  cellClassName: 'whitespace-nowrap text-xs tabular-nums text-slate-600',
                  cell: (file) => formatBytes(file.sizeBytes),
                },
                {
                  id: 'tables',
                  header: '表数',
                  accessor: (file) => file.tables,
                  headerClassName: 'text-right',
                  cellClassName: 'text-xs tabular-nums text-slate-600',
                  cell: (file) => file.tables,
                },
                ...(showOwnerColumn
                  ? [
                      {
                        id: 'owner',
                        header: '归属',
                        accessor: (file: SqliteFileInfo) => file.ownerName,
                        cell: (file: SqliteFileInfo) => <Badge tone="slate">{file.ownerName || '—'}</Badge>,
                      },
                    ]
                  : []),
                {
                  id: 'createdAt',
                  header: '创建时间',
                  accessor: (file) => file.createdAt,
                  cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                  cell: (file) => formatDateTime(file.createdAt),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (file) => (
                    <div className="flex justify-end gap-1">
                      <Button size="sm" variant="secondary" onClick={() => setManageTarget(file)}>
                        <Table2 className="size-3.5" />
                        查询数据
                      </Button>
                      <Button size="sm" variant="secondary" onClick={() => setTablesTarget(file)}>
                        <Table2 className="size-3.5" />
                        表结构
                      </Button>
                      <IconButton
                        label={`整理 ${file.name}(VACUUM)`}
                        loading={vacuumingId === file.id}
                        onClick={() => openVacuum(file)}
                      >
                        <Sparkles className="size-4" />
                      </IconButton>
                      <IconButton label={`删除 ${file.name}`} tone="danger" onClick={() => openDelete(file)}>
                        <Trash2 className="size-4" />
                      </IconButton>
                    </div>
                  ),
                },
              ]}
            />
          </div>
        )}
      </Card>

      <SqliteCreateFileDialog open={createOpen} onClose={closeCreate} />

      {tablesTarget ? <SqliteTablesDrawer file={tablesTarget} onClose={closeTables} /> : null}

      <ConfirmDialog
        open={vacuumTarget !== null}
        title={`整理「${vacuumTarget?.name ?? ''}」`}
        description="将执行 VACUUM 重建数据库文件以回收空闲空间,期间该库不可写入,大文件可能耗时较长。"
        confirmText="开始整理"
        loading={vacuumMutation.isPending}
        onConfirm={confirmVacuum}
        onClose={closeVacuum}
      />

      <DeleteToTrashDialog
        open={deleteTarget !== null}
        title={`删除数据库「${deleteTarget?.name ?? ''}」`}
        description="该 SQLite 数据库文件将移入回收站,删除后可在回收站恢复。"
        permanentWarning="将立即删除该数据库文件及其全部数据,不可恢复。"
        loading={deleteMutation.isPending}
        onConfirm={confirmDelete}
        onClose={closeDelete}
      />
    </div>
  )
}
