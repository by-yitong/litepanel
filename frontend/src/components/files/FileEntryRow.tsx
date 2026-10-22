import {
  Archive,
  ArchiveRestore,
  Copy,
  Download,
  FolderInput,
  KeyRound,
  Pencil,
  SquarePen,
  Trash2,
} from 'lucide-react'
import { memo } from 'react'
import type { FileEntry } from '../../api/files'
import { cn } from '../../lib/format'
import { formatBytes, formatDateTime } from '../../lib/format'
import { IconButton } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { MoreMenu, type MenuItemSpec } from '../ui/MoreMenu'
import { fileIcon, isExtractable, joinPath } from './paths'

/** 行操作:edit/download 仅文件;extract 仅可解压后缀 */
export type FileRowAction =
  | 'edit'
  | 'download'
  | 'rename'
  | 'copy'
  | 'move'
  | 'chmod'
  | 'compress'
  | 'extract'
  | 'delete'

export interface FileEntryRowProps {
  entry: FileEntry
  /** 所属目录(绝对路径) */
  dir: string
  selected: boolean
  /** 只读共享目录内禁用全部写操作按钮,下载/编辑保留(v0.7) */
  writeDisabled?: boolean
  /** 禁用原因(作为禁用按钮的 title 提示) */
  writeDisabledTitle?: string
  /** 目录单击/回车进入;文件单击/回车打开编辑抽屉 */
  onOpen: (entry: FileEntry) => void
  onToggle: (path: string, selected: boolean) => void
  onAction: (action: FileRowAction, entry: FileEntry) => void
}

/** 列表行:memo 化,props 全为原始值/稳定回调,勾选时不带动无关行重渲染。
 * 行内操作收敛为:文件行 = 下载/编辑/⋯/删除,目录行 = ⋯/删除;写操作收进 MoreMenu。
 */
const FileEntryRow = memo(function FileEntryRow({
  entry,
  dir,
  selected,
  writeDisabled = false,
  writeDisabledTitle = '当前在只读共享目录',
  onOpen,
  onToggle,
  onAction,
}: FileEntryRowProps) {
  const fullPath = joinPath(dir, entry.name)
  const { Icon, className: iconClass } = fileIcon(entry.name, entry.isDir)
  const extractable = !entry.isDir && isExtractable(entry.name)
  // 写操作按钮统一附加的禁用态(title 覆盖 IconButton 默认 label 提示)
  const writeProps = writeDisabled ? { disabled: true, title: writeDisabledTitle } : undefined
  // 菜单内写操作项与行内按钮同一禁用规则(title 透传禁用原因)
  const writeItem = { disabled: writeDisabled, title: writeDisabled ? writeDisabledTitle : undefined }
  const menuItems: MenuItemSpec[] = [
    { label: '重命名', icon: SquarePen, onSelect: () => onAction('rename', entry), ...writeItem },
    { label: '复制', icon: Copy, onSelect: () => onAction('copy', entry), ...writeItem },
    { label: '移动', icon: FolderInput, onSelect: () => onAction('move', entry), ...writeItem },
    { label: '修改权限', icon: KeyRound, onSelect: () => onAction('chmod', entry), ...writeItem },
    { label: '压缩', icon: Archive, onSelect: () => onAction('compress', entry), ...writeItem },
    ...(extractable
      ? [{ label: '解压', icon: ArchiveRestore, onSelect: () => onAction('extract', entry), ...writeItem }]
      : []),
  ]

  return (
    <tr
      className={cn(
        'transition-colors',
        selected ? 'bg-blue-500/10 hover:bg-blue-500/15' : 'hover:bg-slate-50',
      )}
    >
      <td className="w-10">
        <Checkbox
          checked={selected}
          onChange={(v) => onToggle(fullPath, v)}
          ariaLabel={`选择 ${entry.name}`}
        />
      </td>
      <td>
        <button
          type="button"
          className="group flex min-w-0 items-center gap-2 rounded text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
          title={entry.isDir ? `进入目录 ${entry.name}` : `编辑文件 ${entry.name}`}
          onClick={() => onOpen(entry)}
        >
          <Icon className={cn('size-4 shrink-0', iconClass)} aria-hidden />
          <span
            className={cn(
              'max-w-72 truncate group-hover:underline group-hover:underline-offset-2',
              entry.isDir ? 'font-medium text-slate-900' : 'text-slate-700',
            )}
          >
            {entry.name}
          </span>
        </button>
      </td>
      <td className="whitespace-nowrap text-right text-xs tabular-nums text-slate-500">
        {entry.isDir ? '—' : formatBytes(entry.size)}
      </td>
      <td className="hidden whitespace-nowrap font-mono text-xs text-slate-500 sm:table-cell">
        {entry.mode}
      </td>
      <td className="hidden whitespace-nowrap text-xs text-slate-500 sm:table-cell">
        {formatDateTime(entry.modTime)}
      </td>
      <td>
        <div className="flex justify-end gap-0.5">
          {!entry.isDir ? (
            <>
              <IconButton label={`下载 ${entry.name}`} onClick={() => onAction('download', entry)}>
                <Download className="size-4" />
              </IconButton>
              <IconButton label={`编辑 ${entry.name}`} onClick={() => onAction('edit', entry)}>
                <Pencil className="size-4" />
              </IconButton>
            </>
          ) : null}
          <MoreMenu label={`更多操作 ${entry.name}`} items={menuItems} />
          <IconButton
            label={`删除 ${entry.name}`}
            tone="danger"
            onClick={() => onAction('delete', entry)}
            {...writeProps}
          >
            <Trash2 className="size-4" />
          </IconButton>
        </div>
      </td>
    </tr>
  )
})

export { FileEntryRow }
