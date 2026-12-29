import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowUp,
  ChevronRight,
  Download,
  Eye,
  FilePlus,
  FolderOpen,
  FolderPlus,
  RefreshCw,
  SquarePen,
  Trash2,
} from 'lucide-react'
import { memo, useCallback, useState } from 'react'
import { filesApi, filesQk } from '../../api/files'
import type { FileEntry } from '../../api/files'
import { cn } from '../../lib/format'
import { ContextMenu, type ContextMenuItemSpec } from '../ui/ContextMenu'
import { DeleteToTrashDialog } from '../ui/DeleteToTrashDialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { IconButton } from '../ui/Button'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { downloadFileToDisk } from './download'
import { FilePathDialog } from './FilePathDialog'
import { fileIcon, joinPath, parentOf } from './paths'

/** 文件栏内的对话框状态 */
type TreeDialog =
  | { kind: 'create' }
  | { kind: 'mkdir' }
  | { kind: 'rename'; path: string; name: string }
  | { kind: 'delete'; path: string; name: string; isDir: boolean }
  | null

function errText(err: unknown, fallback: string): string {
  return err instanceof Error ? err.message : fallback
}

export interface FileTreePanelProps {
  /** 初始目录 = 首个打开文件所在目录;cwd 为面板内部独立 state(编辑器关闭即重置) */
  initialCwd: string
  /** 当前 active tab 完整路径;命中行高亮 */
  activePath: string | null
  /** 只读共享目录:新建/重命名/删除禁用,打开/下载保留 */
  readOnly: boolean
  readOnlyTitle: string
  /** 打开文件(回 FilesPage 走二进制/体积守卫后加 tab);条目带 size 供守卫判断 */
  onOpenPath: (target: { path: string; size: number }) => void
  /** 重命名成功后同步已打开 tab(弹窗负责替换路径与内容态,含目录前缀) */
  onPathRenamed: (oldPath: string, newPath: string) => void
  /** 删除成功后请求关闭受影响 tab(脏时由弹窗先确认) */
  onPathDeleted: (path: string) => void
}

/**
 * 编辑器左侧文件栏:目录浏览 + 新建 + 右键(打开/下载/重命名/删除)。
 * 列表数据走 filesQk.list(cwd),与主页面共享缓存;写操作后失效 allLists 全局刷新。
 */
const FileTreePanel = memo(function FileTreePanel({
  initialCwd,
  activePath,
  readOnly,
  readOnlyTitle,
  onOpenPath,
  onPathRenamed,
  onPathDeleted,
}: FileTreePanelProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [cwd, setCwd] = useState(initialCwd)
  const [dialog, setDialog] = useState<TreeDialog>(null)

  const listQuery = useQuery({
    queryKey: filesQk.list(cwd),
    queryFn: () => filesApi.list(cwd),
    // 进/退目录保留上一目录列表不闪空
    placeholderData: (prev) => prev,
  })
  const entries = listQuery.data?.entries ?? []

  const invalidateLists = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: filesQk.allLists })
    void queryClient.invalidateQueries({ queryKey: filesQk.allSearches })
  }, [queryClient])

  const createMutation = useMutation({
    mutationFn: filesApi.create,
    onSuccess: () => {
      invalidateLists()
      setDialog(null)
    },
    onError: (err) => toast(errText(err, '创建文件失败'), 'error'),
  })
  const mkdirMutation = useMutation({
    mutationFn: filesApi.mkdir,
    onSuccess: () => {
      invalidateLists()
      setDialog(null)
    },
    onError: (err) => toast(errText(err, '创建目录失败'), 'error'),
  })
  const renameMutation = useMutation({
    mutationFn: (v: { path: string; newPath: string }) => filesApi.rename(v.path, v.newPath),
    onSuccess: (_data, vars) => {
      invalidateLists()
      setDialog(null)
      onPathRenamed(vars.path, vars.newPath)
    },
    onError: (err) => toast(errText(err, '重命名失败'), 'error'),
  })
  const removeMutation = useMutation({
    mutationFn: (v: { paths: string[]; permanent: boolean }) => filesApi.remove(v.paths, v.permanent),
    onSuccess: (_data, vars) => {
      invalidateLists()
      setDialog(null)
      onPathDeleted(vars.paths[0])
    },
    onError: (err) => toast(errText(err, '删除失败'), 'error'),
  })

  const download = useCallback(
    (path: string) => {
      downloadFileToDisk(path).catch((err) => toast(errText(err, '下载失败'), 'error'))
    },
    [toast],
  )

  const writeItem = readOnly ? { disabled: true, title: readOnlyTitle } : {}
  // 仅只读时覆盖 title 为禁用原因;非只读保留 IconButton 自带 label 提示(与 FileEntryRow.writeProps 同法)
  const writeTitleProps = readOnly ? { title: readOnlyTitle } : undefined

  // 右键菜单项(文件 = 打开/下载/重命名/删除;目录 = 进入/下载/重命名/删除)
  const menuFor = useCallback(
    (entry: FileEntry): ContextMenuItemSpec[] => {
      const full = joinPath(cwd, entry.name)
      const items: ContextMenuItemSpec[] = entry.isDir
        ? [{ label: '进入', icon: ChevronRight, onSelect: () => setCwd(full) }]
        : [{ label: '打开', icon: Eye, onSelect: () => onOpenPath({ path: full, size: entry.size }) }]
      items.push(
        { label: '下载', icon: Download, onSelect: () => download(full) },
        {
          label: '重命名',
          icon: SquarePen,
          onSelect: () => setDialog({ kind: 'rename', path: full, name: entry.name }),
          ...writeItem,
        },
        {
          label: '删除',
          icon: Trash2,
          danger: true,
          onSelect: () => setDialog({ kind: 'delete', path: full, name: entry.name, isDir: entry.isDir }),
          ...writeItem,
        },
      )
      return items
    },
    // writeItem 由 readOnly/readOnlyTitle 派生
    [cwd, onOpenPath, download, readOnly, readOnlyTitle],
  )

  const handleDialogSubmit = useCallback(
    (value: string) => {
      if (dialog === null) return
      switch (dialog.kind) {
        case 'create':
          createMutation.mutate(value)
          break
        case 'mkdir':
          mkdirMutation.mutate(value)
          break
        case 'rename':
          // nameOnly 提交纯名称,拼回原目录
          renameMutation.mutate({ path: dialog.path, newPath: joinPath(parentOf(dialog.path), value) })
          break
        case 'delete':
          break
      }
    },
    [dialog, createMutation.mutate, mkdirMutation.mutate, renameMutation.mutate],
  )

  const handleDeleteConfirm = useCallback(
    (permanent: boolean) => {
      if (dialog?.kind !== 'delete') return
      removeMutation.mutate({ paths: [dialog.path], permanent })
    },
    [dialog, removeMutation.mutate],
  )

  const dialogBusy =
    dialog === null
      ? false
      : dialog.kind === 'create'
        ? createMutation.isPending
        : dialog.kind === 'mkdir'
          ? mkdirMutation.isPending
          : dialog.kind === 'rename'
            ? renameMutation.isPending
            : removeMutation.isPending

  return (
    <div className="flex w-60 shrink-0 flex-col overflow-hidden">
      {/* 工具行 */}
      <div className="flex items-center gap-0.5 px-2 pt-1.5">
        <IconButton label="上一级" disabled={cwd === '/'} onClick={() => setCwd(parentOf(cwd))}>
          <ArrowUp className="size-4" />
        </IconButton>
        <IconButton
          label="新建文件"
          disabled={readOnly}
          {...writeTitleProps}
          onClick={() => setDialog({ kind: 'create' })}
        >
          <FilePlus className="size-4" />
        </IconButton>
        <IconButton
          label="新建文件夹"
          disabled={readOnly}
          {...writeTitleProps}
          onClick={() => setDialog({ kind: 'mkdir' })}
        >
          <FolderPlus className="size-4" />
        </IconButton>
        <IconButton label="刷新" onClick={() => void listQuery.refetch()}>
          <RefreshCw className={cn('size-4', listQuery.isFetching && 'motion-safe:animate-spin')} />
        </IconButton>
      </div>

      {/* 当前目录路径行 */}
      <div className="px-3 pb-1.5 pt-1">
        <span className="block truncate font-mono text-xs text-slate-500" title={cwd}>
          {cwd}
        </span>
      </div>

      {/* 条目列表(后端已按目录优先 + 名称排序,不重排) */}
      <div className="lp-scroll min-h-0 flex-1 overflow-y-auto px-2 pb-2">
        {listQuery.isPending ? (
          <SkeletonRows rows={6} />
        ) : listQuery.isError ? (
          <ErrorState
            message={`目录读取失败:${listQuery.error instanceof Error ? listQuery.error.message : '未知错误'}`}
            onRetry={() => void listQuery.refetch()}
          />
        ) : entries.length === 0 ? (
          <EmptyState icon={FolderOpen} title="目录为空" />
        ) : (
          entries.map((entry) => {
            const full = joinPath(cwd, entry.name)
            const { Icon, className: iconClass } = fileIcon(entry.name, entry.isDir)
            const active = activePath === full
            return (
              <ContextMenu key={entry.name} items={menuFor(entry)}>
                <button
                  type="button"
                  className={cn(
                    'flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs transition-colors',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                    active ? 'bg-blue-500/10 text-slate-900' : 'text-slate-700 hover:bg-slate-50',
                  )}
                  title={entry.isDir ? `进入 ${entry.name}` : `打开 ${entry.name}`}
                  onClick={entry.isDir ? () => setCwd(full) : () => onOpenPath({ path: full, size: entry.size })}
                >
                  <Icon className={cn('size-4 shrink-0', iconClass)} aria-hidden />
                  <span className="min-w-0 truncate">{entry.name}</span>
                </button>
              </ContextMenu>
            )
          })
        )}
      </div>

      {/* 新建文件 / 新建文件夹 / 重命名 */}
      {dialog?.kind === 'create' ? (
        <FilePathDialog
          open
          title="新建文件"
          description="父目录必须已存在"
          label="文件路径"
          initialValue={`${cwd}/`}
          submitText="创建"
          busy={dialogBusy}
          onSubmit={handleDialogSubmit}
          onClose={() => setDialog(null)}
        />
      ) : null}
      {dialog?.kind === 'mkdir' ? (
        <FilePathDialog
          open
          title="新建文件夹"
          description="父目录不存在时自动创建"
          label="目录路径"
          initialValue={`${cwd}/`}
          submitText="创建"
          busy={dialogBusy}
          onSubmit={handleDialogSubmit}
          onClose={() => setDialog(null)}
        />
      ) : null}
      {dialog?.kind === 'rename' ? (
        <FilePathDialog
          open
          title={`重命名「${dialog.name}」`}
          description={`在 ${cwd} 内修改名称;已打开的标签页将跟随新路径`}
          label="新名称"
          initialValue={dialog.name}
          nameOnly
          submitText="重命名"
          busy={dialogBusy}
          onSubmit={handleDialogSubmit}
          onClose={() => setDialog(null)}
        />
      ) : null}

      {/* 删除确认(默认移入回收站,勾选可永久删除) */}
      {dialog?.kind === 'delete' ? (
        <DeleteToTrashDialog
          open
          title={`删除「${dialog.name}」`}
          description="将移入回收站,可在回收站恢复;到期未恢复将自动彻底删除。"
          permanentWarning={
            dialog.isDir
              ? '将递归删除该目录内全部内容,立即生效且不可恢复。'
              : '将立即彻底删除该文件,不可恢复。'
          }
          loading={removeMutation.isPending}
          onConfirm={handleDeleteConfirm}
          onClose={() => setDialog(null)}
        />
      ) : null}
    </div>
  )
})

export { FileTreePanel }
