import { useQuery } from '@tanstack/react-query'
import { Table2 } from 'lucide-react'
import { sqliteApi, sqliteQk, type SqliteFileInfo } from '../../../api/database-sqlite'
import { DataTable } from '../../ui/DataTable'
import { Drawer } from '../../ui/Drawer'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { SkeletonRows } from '../../ui/Skeleton'

function TablesBody({ fileId }: { fileId: number }) {
  const tablesQuery = useQuery({
    queryKey: sqliteQk.tables(fileId),
    queryFn: () => sqliteApi.listTables(fileId),
    // 切换文件保留上一份表清单不闪空
    placeholderData: (prev) => prev,
  })

  if (tablesQuery.isPending) return <SkeletonRows rows={4} />
  if (tablesQuery.isError) {
    return (
      <ErrorState
        message={`表清单加载失败:${tablesQuery.error instanceof Error ? tablesQuery.error.message : '未知错误'}`}
        onRetry={() => void tablesQuery.refetch()}
      />
    )
  }
  const tables = tablesQuery.data ?? []
  if (tables.length === 0) {
    return (
      <EmptyState
        icon={Table2}
        title="暂无数据表"
        description="在 SQL 控制台执行 CREATE TABLE"
      />
    )
  }
  return (
    <div className="lp-scroll overflow-x-auto rounded-lg">
      <DataTable
        data={tables}
        rowKey={(table) => table.name}
        columns={[
          {
            id: 'name',
            header: '表名',
            accessor: (table) => table.name,
            cellClassName: 'max-w-56 truncate font-mono text-xs font-medium text-slate-900',
            cell: (table) => <span title={table.name}>{table.name}</span>,
          },
          {
            id: 'columns',
            header: '列数',
            accessor: (table) => table.columns,
            headerClassName: 'text-right',
            cellClassName: 'text-right text-xs tabular-nums text-slate-600',
            cell: (table) => table.columns,
          },
        ]}
      />
    </div>
  )
}

export interface SqliteTablesDrawerProps {
  file: SqliteFileInfo
  onClose: () => void
}

/** 表清单抽屉(按需挂载:仅存在目标时渲染) */
export function SqliteTablesDrawer({ file, onClose }: SqliteTablesDrawerProps) {
  return (
    <Drawer
      open
      title={`表清单 · ${file.name}`}
      description={`共 ${file.tables} 张表`}
      onClose={onClose}
    >
      <TablesBody fileId={file.id} />
    </Drawer>
  )
}
