import { useMemo, useState, type ReactNode } from 'react'
import {
  flexRender,
  getCoreRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type SortingState,
} from '@tanstack/react-table'
import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react'
import { cn } from '../../lib/format'

/**
 * 共享数据表(TanStack Table v8 列定义驱动):
 * - 列定义 + 表头排序(有 accessor 的列默认可排序,数值/时间按原始值排)
 * - 沿用 lp-table 视觉(无边框、背景分层),外层由调用方包 overflow-x-auto 横滚
 * - 空状态/加载态/行点击/行样式/单元格样式均可定制,行操作列用普通列 cell 渲染
 */
export interface DataColumn<T> {
  id: string
  header: ReactNode
  /** 排序取值(原始值);不给则该列不可排序 */
  accessor?: (row: T) => unknown
  cell: (row: T, index: number) => ReactNode
  sortable?: boolean
  headerClassName?: string
  cellClassName?: string | ((row: T) => string | undefined)
}

export interface DataTableProps<T> {
  data: T[]
  columns: DataColumn<T>[]
  rowKey: (row: T, index: number) => string | number
  empty?: ReactNode
  loading?: boolean
  loadingText?: string
  onRowClick?: (row: T) => void
  rowClassName?: string | ((row: T) => string | undefined)
  className?: string
  initialSorting?: SortingState
}

export function DataTable<T>({
  data,
  columns,
  rowKey,
  empty,
  loading = false,
  loadingText = '加载中…',
  onRowClick,
  rowClassName,
  className,
  initialSorting,
}: DataTableProps<T>) {
  const [sorting, setSorting] = useState<SortingState>(initialSorting ?? [])

  const columnDefs = useMemo<ColumnDef<T>[]>(
    () =>
      columns.map((col) => ({
        id: col.id,
        accessorFn: col.accessor ? (row: T) => col.accessor!(row) : undefined,
        header: () => col.header,
        cell: ({ row }) => col.cell(row.original, row.index),
        enableSorting: col.sortable ?? Boolean(col.accessor),
        meta: col,
      })),
    [columns],
  )

  const table = useReactTable({
    data,
    columns: columnDefs,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  const rows = table.getRowModel().rows

  return (
    <table className={cn('lp-table', className)}>
      <thead>
        {table.getHeaderGroups().map((headerGroup) => (
          <tr key={headerGroup.id}>
            {headerGroup.headers.map((header) => {
              const col = header.column.columnDef.meta as DataColumn<T>
              const sorted = header.column.getIsSorted()
              const canSort = header.column.getCanSort()
              return (
                <th key={header.id} className={col.headerClassName}>
                  {canSort ? (
                    <button
                      type="button"
                      className="inline-flex cursor-pointer items-center gap-1 transition-colors hover:text-slate-700"
                      onClick={header.column.getToggleSortingHandler()}
                      title="点击排序"
                    >
                      {flexRender(header.column.columnDef.header, header.getContext())}
                      {sorted === 'asc' ? (
                        <ArrowUp className="size-3" />
                      ) : sorted === 'desc' ? (
                        <ArrowDown className="size-3" />
                      ) : (
                        <ArrowUpDown className="size-3 opacity-40" />
                      )}
                    </button>
                  ) : (
                    flexRender(header.column.columnDef.header, header.getContext())
                  )}
                </th>
              )
            })}
          </tr>
        ))}
      </thead>
      <tbody>
        {loading ? (
          <tr>
            <td colSpan={columns.length} className="py-8 text-center text-slate-400">
              {loadingText}
            </td>
          </tr>
        ) : rows.length === 0 ? (
          <tr>
            <td colSpan={columns.length} className="py-8 text-center text-slate-400">
              {empty ?? '暂无数据'}
            </td>
          </tr>
        ) : (
          rows.map((row) => (
            <tr
              key={rowKey(row.original, row.index)}
              className={cn(
                'transition-colors hover:bg-raised',
                onRowClick && 'cursor-pointer',
                typeof rowClassName === 'function' ? rowClassName(row.original) : rowClassName,
              )}
              onClick={onRowClick ? () => onRowClick(row.original) : undefined}
            >
              {row.getVisibleCells().map((cell) => {
                const col = cell.column.columnDef.meta as DataColumn<T>
                return (
                  <td
                    key={cell.id}
                    className={
                      typeof col.cellClassName === 'function'
                        ? col.cellClassName(row.original)
                        : col.cellClassName
                    }
                  >
                    {flexRender(cell.column.columnDef.cell, cell.getContext())}
                  </td>
                )
              })}
            </tr>
          ))
        )}
      </tbody>
    </table>
  )
}
