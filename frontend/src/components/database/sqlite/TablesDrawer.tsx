import { useQuery } from '@tanstack/react-query'
import { Table2 } from 'lucide-react'
import { sqliteApi, sqliteQk, type SqliteFileInfo } from '../../../api/database-sqlite'
import { Drawer } from '../../ui/Drawer'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { SkeletonRows } from '../../ui/Skeleton'

function TablesBody({ fileId }: { fileId: number }) {
  const tablesQuery = useQuery({
    queryKey: sqliteQk.tables(fileId),
    queryFn: () => sqliteApi.listTables(fileId),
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
        description="在 SQL 控制台执行 CREATE TABLE 后即可在此查看"
      />
    )
  }
  return (
    <div className="lp-scroll overflow-x-auto rounded-lg">
      <table className="lp-table">
        <thead>
          <tr>
            <th>表名</th>
            <th className="text-right">列数</th>
          </tr>
        </thead>
        <tbody>
          {tables.map((table) => (
            <tr key={table.name}>
              <td className="max-w-56 truncate font-mono text-xs font-medium text-slate-900" title={table.name}>
                {table.name}
              </td>
              <td className="text-right text-xs tabular-nums text-slate-600">{table.columns}</td>
            </tr>
          ))}
        </tbody>
      </table>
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
      description={`共 ${file.tables} 张表;列数来自 PRAGMA table_info`}
      onClose={onClose}
    >
      <TablesBody fileId={file.id} />
    </Drawer>
  )
}
