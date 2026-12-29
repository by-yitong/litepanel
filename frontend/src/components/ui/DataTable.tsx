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
  /** 移动端卡片标签(header 非字符串时用) */
  mobileLabel?: string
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
  /** 移动端(<sm)改卡片式列表:首列为主行,其余列标签+值两列网格,操作列整行靠右;不横滚 */
  mobileCards?: boolean
  /** 移动端卡片主行列 id(缺省首列) */
  mobilePrimary?: string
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
  mobileCards = false,
  mobilePrimary,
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

  const isActionColumn = (col: DataColumn<T>) =>
    ['actions', 'action', 'operations', 'operation', 'ops'].includes(col.id)
  const columnLabel = (col: DataColumn<T>) =>
    col.mobileLabel ?? (typeof col.header === 'string' || typeof col.header === 'number' ? String(col.header) : col.id)

  const mobileList = mobileCards ? (
    <div className="space-y-2.5 p-3 sm:hidden">
      {loading ? (
        <p className="py-8 text-center text-sm text-slate-400">{loadingText}</p>
      ) : rows.length === 0 ? (
        <p className="py-8 text-center text-sm text-slate-400">{empty ?? '暂无数据'}</p>
      ) : (
        rows.map((row) => {
          const original = row.original
          const primary = columns.find((c) => c.id === mobilePrimary) ?? columns[0]
          const rest = columns.filter((c) => c !== primary)
          return (
            <div
              key={rowKey(original, row.index)}
              className={cn(
                'rounded-xl bg-raised/60 p-3.5 transition-colors',
                onRowClick && 'cursor-pointer active:bg-raised',
                typeof rowClassName === 'function' ? rowClassName(original) : rowClassName,
              )}
              onClick={onRowClick ? () => onRowClick(original) : undefined}
            >
              {primary ? <div className="min-w-0 text-sm">{primary.cell(original, row.index)}</div> : null}
              {rest.length > 0 ? (
                <div className="mt-2.5 grid grid-cols-2 gap-x-3 gap-y-2">
                  {rest.map((col) =>
                    isActionColumn(col) ? (
                      <div key={col.id} className="col-span-2 flex flex-wrap justify-end gap-1.5 pt-0.5">
                        {col.cell(original, row.index)}
                      </div>
                    ) : (
                      <div key={col.id} className="min-w-0">
                        <p className="text-[11px] text-slate-400">{columnLabel(col)}</p>
                        <div className="mt-0.5 min-w-0 text-sm">{col.cell(original, row.index)}</div>
                      </div>
                    ),
                  )}
                </div>
              ) : null}
            </div>
          )
        })
      )}
    </div>
  ) : null

  return (
    <>
      {mobileList}
      <table className={cn('lp-table', mobileCards && 'hidden sm:table', className)}>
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
    </>
  )
}
