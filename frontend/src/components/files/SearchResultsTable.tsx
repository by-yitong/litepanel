import { Download, Locate, Pencil } from 'lucide-react'
import type { FileSearchEntry } from '../../api/files'
import { cn } from '../../lib/format'
import { formatBytes } from '../../lib/format'
import { IconButton } from '../ui/Button'
import { DataTable } from '../ui/DataTable'
import { baseName, fileIcon } from './paths'

export interface SearchResultsTableProps {
  entries: FileSearchEntry[]
  onLocate: (entry: FileSearchEntry) => void
  /** 传完整条目:调用方用 path + size 走二进制/体积守卫后再打开编辑器 */
  onEdit: (entry: FileSearchEntry) => void
  onDownload: (path: string) => void
}

/** 搜索结果表:显示完整路径列;行内可定位到所在目录 / 编辑 / 下载 */
export function SearchResultsTable({ entries, onLocate, onEdit, onDownload }: SearchResultsTableProps) {
  return (
    <div className="overflow-x-auto">
      <DataTable
        data={entries}
        rowKey={(entry) => entry.path}
        columns={[
          {
            id: 'name',
            header: '名称',
            accessor: (entry) => baseName(entry.path),
            cell: (entry) => {
              const { Icon, className: iconClass } = fileIcon(baseName(entry.path), entry.isDir)
              return (
                <span className="flex min-w-0 items-center gap-2">
                  <Icon className={cn('size-4 shrink-0', iconClass)} aria-hidden />
                  <span className="max-w-56 truncate font-medium text-slate-900" title={entry.path}>
                    {baseName(entry.path)}
                  </span>
                </span>
              )
            },
          },
          {
            id: 'path',
            header: '路径',
            accessor: (entry) => entry.path,
            cellClassName: 'max-w-96 truncate font-mono text-xs text-slate-500',
            cell: (entry) => <span title={entry.path}>{entry.path}</span>,
          },
          {
            id: 'size',
            header: '大小',
            accessor: (entry) => entry.size,
            cellClassName: 'whitespace-nowrap text-xs text-slate-500',
            cell: (entry) => (entry.isDir ? '—' : formatBytes(entry.size)),
          },
          {
            id: 'actions',
            header: '操作',
            headerClassName: 'text-right',
            cell: (entry) => (
              <div className="flex justify-end gap-0.5">
                <IconButton
                  label={entry.isDir ? `打开目录 ${entry.path}` : `定位到 ${entry.path} 所在目录`}
                  onClick={() => onLocate(entry)}
                >
                  <Locate className="size-4" />
                </IconButton>
                {!entry.isDir ? (
                  <>
                    <IconButton label={`编辑 ${entry.path}`} onClick={() => onEdit(entry)}>
                      <Pencil className="size-4" />
                    </IconButton>
                    <IconButton label={`下载 ${entry.path}`} onClick={() => onDownload(entry.path)}>
                      <Download className="size-4" />
                    </IconButton>
                  </>
                ) : null}
              </div>
            ),
          },
        ]}
      />
    </div>
  )
}
