import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Archive,
  ArchiveRestore,
  ArrowUp,
  ChevronRight,
  Copy,
  Download,
  FilePlus,
  FileSearch,
  FolderInput,
  FolderOpen,
  FolderPlus,
  FolderSymlink,
  Home,
  KeyRound,
  Lock,
  Pencil,
  RefreshCw,
  Search,
  SquarePen,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type DragEvent,
  type FormEvent,
} from 'react'
import { useSearchParams } from 'react-router-dom'
import { api } from '../api/client'
import { filesApi, filesQk } from '../api/files'
import type { FileEntry, FileSearchEntry } from '../api/files'
import { isWithinMount, sharesApi, sharesQk } from '../api/shares'
import { FileChmodDialog } from '../components/files/FileChmodDialog'
// 编辑工作台带 CodeMirror 语言包,懒加载拆包:仅在首次打开编辑器时拉取
const FileEditorModal = lazy(() =>
  import('../components/files/FileEditorModal').then((m) => ({ default: m.FileEditorModal })),
)
import { downloadFileToDisk } from '../components/files/download'
import { isProbablyBinary, MAX_TEXT_BYTES } from '../components/files/editor-binary'
import type { EditorSession } from '../components/files/FileEditorModal'
import type { FileRowAction } from '../components/files/FileEntryRow'
import { FilePathDialog } from '../components/files/FilePathDialog'
import { SearchResultsTable } from '../components/files/SearchResultsTable'
import { TrashDialog } from '../components/trash/TrashDialog'
import {
  baseName,
  breadcrumbs,
  fileIcon,
  isExtractable,
  joinPath,
  parentOf,
  suggestCompressDest,
  suggestCopyDest,
  suggestExtractDest,
} from '../components/files/paths'
import { Button, IconButton } from '../components/ui/Button'
import { Card, CardHeader } from '../components/ui/Card'
import { Checkbox } from '../components/ui/Checkbox'
import { DataTable } from '../components/ui/DataTable'
import { DeleteToTrashDialog } from '../components/ui/DeleteToTrashDialog'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { MoreMenu, type MenuItemSpec } from '../components/ui/MoreMenu'
import { SkeletonRows } from '../components/ui/Skeleton'
import { useToast } from '../components/ui/Toast'
import { cn, formatBytes, formatDateTime } from '../lib/format'

/** 路径输入对话框的触发源(compress 支持多选批量) */
type PathDialog =
  | { kind: 'mkdir' }
  | { kind: 'create' }
  | { kind: 'rename'; entry: FileEntry }
  | { kind: 'copy'; entry: FileEntry }
  | { kind: 'move'; entry: FileEntry }
  | { kind: 'extract'; entry: FileEntry }
  | { kind: 'compress'; paths: string[]; names: string[] }

interface DialogShape {
  title: string
  description: string
  label: string
  initialValue: string
  submitText: string
  placeholder?: string
}

function errText(err: unknown, fallback: string): string {
  return err instanceof Error ? err.message : fallback
}

/** 行操作中的写操作集合:只读共享目录内全部拦截(后端仍会兜底 403) */
const WRITE_ACTIONS: ReadonlySet<FileRowAction> = new Set([
  'rename',
  'copy',
  'move',
  'chmod',
  'compress',
  'extract',
  'delete',
])

/** 按对话框类型推导标题 / 初始值 / 提交文案 */
function buildDialogShape(d: PathDialog, cwd: string): DialogShape {
  const prefix = cwd.replace(/\/+$/, '')
  switch (d.kind) {
    case 'mkdir':
      return {
        title: '新建文件夹',
        description: '父目录不存在时自动创建;同名路径已存在则失败',
        label: '目录路径',
        initialValue: `${prefix}/`,
        submitText: '创建',
      }
    case 'create':
      return {
        title: '新建文件',
        description: '父目录必须已存在',
        label: '文件路径',
        initialValue: `${prefix}/`,
        submitText: '创建',
      }
    case 'rename':
      return {
        title: `重命名「${d.entry.name}」`,
        description: `在当前目录内修改名称(${cwd});如需移动到其他目录请使用「移动」`,
        label: '新名称',
        initialValue: d.entry.name,
        submitText: '重命名',
      }
    case 'copy':
      return {
        title: `复制「${d.entry.name}」`,
        description: `源:${joinPath(cwd, d.entry.name)}`,
        label: '目标路径',
        initialValue: suggestCopyDest(joinPath(cwd, d.entry.name), d.entry.isDir),
        submitText: '复制',
      }
    case 'move':
      return {
        title: `移动「${d.entry.name}」`,
        description: `源:${joinPath(cwd, d.entry.name)}`,
        label: '目标路径',
        initialValue: '',
        placeholder: '/目标/绝对/路径',
        submitText: '移动',
      }
    case 'compress': {
      const namesText =
        d.names.length > 5 ? `${d.names.slice(0, 5).join('、')} 等 ${d.names.length} 项` : d.names.join('、')
      return {
        title: d.names.length === 1 ? `压缩「${d.names[0]}」` : `压缩 ${d.names.length} 项`,
        description: `打包为 tar.gz:${namesText}`,
        label: '压缩包路径',
        initialValue: suggestCompressDest(cwd, d.names),
        submitText: '压缩',
      }
    }
    case 'extract':
      return {
        title: `解压「${d.entry.name}」`,
        description: `压缩包:${joinPath(cwd, d.entry.name)};目标目录不存在会自动创建`,
        label: '解压到目录',
        initialValue: suggestExtractDest(joinPath(cwd, d.entry.name)),
        submitText: '解压',
      }
  }
}

export default function FilesPage() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const [searchParams, setSearchParams] = useSearchParams()

  // 当前用户:普通用户默认进家目录 /home/<用户名>(与终端一致),管理员进 /
  const meQuery = useQuery({ queryKey: ['auth', 'me'], queryFn: api.me, staleTime: 60_000 })
  const homePath =
    meQuery.data && meQuery.data.role !== 'admin' ? `/home/${meQuery.data.username}` : null

  // 路径态:初始目录支持 ?path=/xxx(应用卷目录等入口跳转),仅首挂载取一次;
  // 无参数时等 me 返回后按角色定默认目录(path 为 '' 表示未定,暂不请求列表)
  const [path, setPath] = useState(() => {
    const initial = searchParams.get('path')
    return initial !== null && initial.startsWith('/') ? initial : ''
  })
  useEffect(() => {
    if (path === '' && meQuery.data) setPath(homePath ?? '/')
  }, [path, meQuery.data, homePath])
  const [pathEditing, setPathEditing] = useState(false)
  const [pathDraft, setPathDraft] = useState('')

  // 进入后立即清掉 URL 参数:防止刷新/分享时跳回初始目录
  useEffect(() => {
    if (searchParams.has('path')) setSearchParams({}, { replace: true })
    // eslint-disable-next-line react-hooks/exhaustive-deps -- 仅首挂载清理一次
  }, [])

  // 搜索:输入框与已提交关键字分离,提交后切换到搜索结果视图
  const [searchInput, setSearchInput] = useState('')
  const [searchSubmitted, setSearchSubmitted] = useState<string | null>(null)

  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [deleteTarget, setDeleteTarget] = useState<string[] | null>(null)
  /** 回收站弹窗(右上角入口) */
  const [trashOpen, setTrashOpen] = useState(false)
  /** 编辑器会话(多 tab 路径态);null = 编辑器关闭(内容不挂载) */
  const [session, setSession] = useState<EditorSession | null>(null)
  const [pathDialog, setPathDialog] = useState<PathDialog | null>(null)
  /** chmod 对话框目标:单条带符号权限用于预填,批量无统一权限 */
  const [chmodTarget, setChmodTarget] = useState<{
    paths: string[]
    label: string
    symbol: string | null
  } | null>(null)
  const uploadInputRef = useRef<HTMLInputElement>(null)

  /** 回收站弹窗开合(稳定引用,供头部按钮与弹窗 onClose 共用) */
  const openTrash = useCallback(() => setTrashOpen(true), [])
  const closeTrash = useCallback(() => setTrashOpen(false), [])

  // 拖拽上传:深度计数防止子元素进出闪烁(dragenter++/dragleave--,归零关)
  const dragDepth = useRef(0)
  const [dragActive, setDragActive] = useState(false)

  const listQuery = useQuery({
    queryKey: filesQk.list(path),
    queryFn: () => filesApi.list(path),
    enabled: path !== '',
    // 进/退目录保留上一目录列表不闪空
    placeholderData: (prev) => prev,
  })

  const searchActive = searchSubmitted !== null
  const searchQuery = useQuery({
    queryKey: filesQk.search(path, searchSubmitted ?? ''),
    queryFn: () => filesApi.search(path, searchSubmitted as string),
    enabled: searchActive && path !== '',
    // 换关键词重搜保留上次结果不闪空
    placeholderData: (prev) => prev,
  })

  // v0.7:我被共享的资源中带挂载前缀的(仅 static/php 站点),作为「共享目录」入口
  const mySharesQuery = useQuery({
    queryKey: sharesQk.mine,
    queryFn: sharesApi.mine,
    staleTime: 30_000,
  })
  const sharedMounts = useMemo(
    () => (mySharesQuery.data ?? []).filter((s) => s.mountPrefix != null && s.mountPrefix !== ''),
    [mySharesQuery.data],
  )
  // 当前目录是否位于某个非可写挂载内(整段前缀判断)→ 禁用全部写操作
  const readOnlyMount = useMemo(() => {
    for (const share of sharedMounts) {
      if (share.writable === true) continue
      if (isWithinMount(path, share.mountPrefix ?? '')) return share
    }
    return null
  }, [sharedMounts, path])
  const readOnly = readOnlyMount != null
  const readOnlyTitle = '当前在只读共享目录,写操作不可用'

  const invalidateLists = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: filesQk.allLists })
    void queryClient.invalidateQueries({ queryKey: filesQk.allSearches })
  }, [queryClient])

  // ---- 变更类操作:成功后失效列表;对话框类成功后关闭;错误一律 toast ----
  const mkdirMutation = useMutation({
    mutationFn: filesApi.mkdir,
    onSuccess: () => {
      invalidateLists()
      setPathDialog(null)
    },
    onError: (err) => toast(errText(err, '创建目录失败'), 'error'),
  })
  const createMutation = useMutation({
    mutationFn: filesApi.create,
    onSuccess: () => {
      invalidateLists()
      setPathDialog(null)
    },
    onError: (err) => toast(errText(err, '创建文件失败'), 'error'),
  })
  const renameMutation = useMutation({
    mutationFn: (v: { path: string; newPath: string }) => filesApi.rename(v.path, v.newPath),
    onSuccess: () => {
      invalidateLists()
      setSelected(new Set())
      setPathDialog(null)
    },
    onError: (err) => toast(errText(err, '重命名失败'), 'error'),
  })
  const copyMutation = useMutation({
    mutationFn: (v: { src: string; dst: string }) => filesApi.copy(v.src, v.dst),
    onSuccess: (_data, vars) => {
      invalidateLists()
      setSelected(new Set())
      setPathDialog(null)
      toast(`已复制到 ${vars.dst}`, 'success')
    },
    onError: (err) => toast(errText(err, '复制失败'), 'error'),
  })
  const moveMutation = useMutation({
    mutationFn: (v: { src: string; dst: string }) => filesApi.move(v.src, v.dst),
    onSuccess: (_data, vars) => {
      invalidateLists()
      setSelected(new Set())
      setPathDialog(null)
      toast(`已移动到 ${vars.dst}`, 'success')
    },
    onError: (err) => toast(errText(err, '移动失败'), 'error'),
  })
  const removeMutation = useMutation({
    mutationFn: (v: { paths: string[]; permanent: boolean }) => filesApi.remove(v.paths, v.permanent),
    onSuccess: () => {
      invalidateLists()
      setSelected(new Set())
      setDeleteTarget(null)
    },
    onError: (err) => toast(errText(err, '删除失败'), 'error'),
  })
  const compressMutation = useMutation({
    mutationFn: (v: { paths: string[]; dest: string }) => filesApi.compress(v.paths, v.dest),
    onSuccess: (_data, vars) => {
      invalidateLists()
      setPathDialog(null)
      toast(`已生成 ${vars.dest}`, 'success')
    },
    onError: (err) => toast(errText(err, '压缩失败'), 'error'),
  })
  const extractMutation = useMutation({
    mutationFn: (v: { src: string; dest: string }) => filesApi.extract(v.src, v.dest),
    onSuccess: (_data, vars) => {
      invalidateLists()
      setPathDialog(null)
      toast(`已解压到 ${vars.dest}`, 'success')
    },
    onError: (err) => toast(errText(err, '解压失败'), 'error'),
  })
  const chmodMutation = useMutation({
    mutationFn: (v: { paths: string[]; mode: string }) => filesApi.chmod(v.paths, v.mode),
    onSuccess: (_data, vars) => {
      invalidateLists()
      setSelected(new Set())
      setChmodTarget(null)
      toast(`已将 ${vars.paths.length} 项权限修改为 ${vars.mode}`, 'success')
    },
    onError: (err) => toast(errText(err, '修改权限失败'), 'error'),
  })
  const uploadMutation = useMutation({
    mutationFn: (v: { dir: string; files: File[] }) => filesApi.upload(v.dir, v.files),
    onSuccess: (_data, vars) => {
      invalidateLists()
      toast(`已上传 ${vars.files.length} 个文件`, 'success')
    },
    onError: (err) => toast(errText(err, '上传失败'), 'error'),
  })

  // ---- 稳定回调(传入 memo 化的行组件)----
  const navigate = useCallback(
    (to: string) => {
      // 普通用户不越出家目录:面包屑/上一级跳到 / 或 /home 时收回家目录
      const dest =
        homePath && to !== homePath && !to.startsWith(`${homePath}/`) && !to.startsWith('/@shared')
          ? homePath
          : to
      setSelected(new Set())
      setSearchInput('')
      setSearchSubmitted(null)
      setPath(dest)
    },
    [homePath],
  )

  const handleToggle = useCallback((filePath: string, next: boolean) => {
    setSelected((prev) => {
      const set = new Set(prev)
      if (next) set.add(filePath)
      else set.delete(filePath)
      return set
    })
  }, [])

  const handleDownload = useCallback(
    async (filePath: string) => {
      try {
        await downloadFileToDisk(filePath)
      } catch (err) {
        toast(errText(err, '下载失败'), 'error')
      }
    },
    [toast],
  )

  // 打开编辑器前置守卫:二进制扩展名 / 超 2MB 直接 toast 引导下载,不弹编辑器(后端 400 仍是兜底)
  const openInEditor = useCallback(
    (target: { path: string; size: number }) => {
      if (isProbablyBinary(baseName(target.path))) {
        toast('二进制文件不支持在线编辑,请使用下载查看', 'error')
        return
      }
      if (target.size > MAX_TEXT_BYTES) {
        toast('文件超过 2MB,不支持在线编辑,请使用下载查看', 'error')
        return
      }
      setSession((prev) => {
        if (prev === null) return { tabs: [target.path], active: target.path }
        if (prev.active === target.path) return prev
        const tabs = prev.tabs.includes(target.path) ? prev.tabs : [...prev.tabs, target.path]
        return { tabs, active: target.path }
      })
    },
    [toast],
  )

  const closeEditor = useCallback(() => setSession(null), [])

  const handleOpen = useCallback(
    (entry: FileEntry) => {
      const fullPath = joinPath(path, entry.name)
      if (entry.isDir) navigate(fullPath)
      else openInEditor({ path: fullPath, size: entry.size })
    },
    [path, navigate, openInEditor],
  )

  const handleAction = useCallback(
    (action: FileRowAction, entry: FileEntry) => {
      // 只读共享目录:写操作直接拦截(按钮已禁用,此处兜底);后端仍会二次校验 403
      if (readOnly && WRITE_ACTIONS.has(action)) return
      const fullPath = joinPath(path, entry.name)
      switch (action) {
        case 'edit':
          openInEditor({ path: fullPath, size: entry.size })
          break
        case 'download':
          void handleDownload(fullPath)
          break
        case 'rename':
        case 'copy':
        case 'move':
        case 'extract':
          setPathDialog({ kind: action, entry })
          break
        case 'compress':
          setPathDialog({ kind: 'compress', paths: [fullPath], names: [entry.name] })
          break
        case 'chmod':
          setChmodTarget({ paths: [fullPath], label: entry.name, symbol: entry.mode })
          break
        case 'delete':
          setDeleteTarget([fullPath])
          break
      }
    },
    [path, readOnly, handleDownload, openInEditor],
  )

  const handleLocate = useCallback(
    (entry: FileSearchEntry) => {
      navigate(entry.isDir ? entry.path : parentOf(entry.path))
    },
    [navigate],
  )
  // 搜索结果携带 size,与目录行点击走同一守卫
  const handleSearchEdit = useCallback(
    (entry: FileSearchEntry) => openInEditor({ path: entry.path, size: entry.size }),
    [openInEditor],
  )

  const handleDialogSubmit = useCallback(
    (value: string) => {
      if (!pathDialog) return
      const fullPath = 'entry' in pathDialog ? joinPath(path, pathDialog.entry.name) : ''
      switch (pathDialog.kind) {
        case 'mkdir':
          mkdirMutation.mutate(value)
          break
        case 'create':
          createMutation.mutate(value)
          break
        case 'rename':
          // 对话框 nameOnly 模式提交的是纯文件名,这里拼回当前目录的完整路径
          renameMutation.mutate({ path: fullPath, newPath: joinPath(path, value) })
          break
        case 'copy':
          copyMutation.mutate({ src: fullPath, dst: value })
          break
        case 'move':
          moveMutation.mutate({ src: fullPath, dst: value })
          break
        case 'compress':
          compressMutation.mutate({ paths: pathDialog.paths, dest: value })
          break
        case 'extract':
          extractMutation.mutate({ src: fullPath, dest: value })
          break
      }
    },
    // mutate 引用稳定(react-query v5),不随每次渲染变化
    [
      pathDialog,
      path,
      mkdirMutation.mutate,
      createMutation.mutate,
      renameMutation.mutate,
      copyMutation.mutate,
      moveMutation.mutate,
      compressMutation.mutate,
      extractMutation.mutate,
    ],
  )

  const handleChmodSubmit = useCallback(
    (mode: string) => {
      if (chmodTarget) chmodMutation.mutate({ paths: chmodTarget.paths, mode })
    },
    [chmodTarget, chmodMutation.mutate],
  )

  // ---- 拖拽上传:Card 的 API 冻结(className/children),事件挂在卡片外层包裹 div 上 ----
  // 深度计数只针对文件拖拽(文本拖拽不进出计数),避免跨窗口边界漏发 leave 时残留计数
  const handleDragEnter = useCallback(
    (e: DragEvent<HTMLDivElement>) => {
      if (!e.dataTransfer.types.includes('Files')) return
      // onDragOver 必须 preventDefault,否则 drop 不触发;enter 这里先放行后续 over
      e.preventDefault()
      dragDepth.current += 1
      if (!readOnly) setDragActive(true)
    },
    [readOnly],
  )
  const handleDragOver = useCallback((e: DragEvent<HTMLDivElement>) => {
    if (e.dataTransfer.types.includes('Files')) e.preventDefault()
  }, [])
  const handleDragLeave = useCallback((e: DragEvent<HTMLDivElement>) => {
    if (!e.dataTransfer.types.includes('Files')) return
    dragDepth.current -= 1
    if (dragDepth.current <= 0) {
      dragDepth.current = 0
      setDragActive(false)
    }
  }, [])
  const handleDrop = useCallback(
    (e: DragEvent<HTMLDivElement>) => {
      if (!e.dataTransfer.types.includes('Files')) return
      e.preventDefault()
      dragDepth.current = 0
      setDragActive(false)
      if (readOnly) {
        toast(readOnlyTitle, 'error')
        return
      }
      const files = Array.from(e.dataTransfer.files)
      if (files.length > 0) uploadMutation.mutate({ dir: path, files })
    },
    [readOnly, path, toast, uploadMutation.mutate],
  )

  // ---- 工具栏行为 ----
  const refresh = () => {
    void listQuery.refetch()
    if (searchActive) void searchQuery.refetch()
  }

  const submitPathEdit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const v = pathDraft.trim()
    setPathEditing(false)
    navigate(v === '' ? '/' : v.startsWith('/') ? v : `/${v}`)
  }

  const handleSearchSubmit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const q = searchInput.trim()
    setSearchSubmitted(q === '' ? null : q)
  }

  const exitSearch = () => {
    setSearchSubmitted(null)
    setSearchInput('')
  }

  const openBatchCompress = () => {
    const paths = Array.from(selected)
    setPathDialog({ kind: 'compress', paths, names: paths.map(baseName) })
  }

  const openBatchChmod = () => {
    setChmodTarget({ paths: Array.from(selected), label: `已选 ${selected.size} 项`, symbol: null })
  }

  // ---- 派生态 ----
  const entries = listQuery.data?.entries ?? []
  const searchEntries = searchQuery.data?.entries ?? []
  const fetching = listQuery.isFetching || searchQuery.isFetching
  const allSelected =
    entries.length > 0 && entries.every((entry) => selected.has(joinPath(path, entry.name)))

  const handleToggleAll = () => {
    setSelected((prev) => {
      if (allSelected) return new Set()
      const set = new Set(prev)
      for (const entry of entries) set.add(joinPath(path, entry.name))
      return set
    })
  }

  const dialogBusyByKind: Record<PathDialog['kind'], boolean> = {
    mkdir: mkdirMutation.isPending,
    create: createMutation.isPending,
    rename: renameMutation.isPending,
    copy: copyMutation.isPending,
    move: moveMutation.isPending,
    extract: extractMutation.isPending,
    compress: compressMutation.isPending,
  }

  return (
    <div className="space-y-4">
      <header className="flex items-start justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-slate-900">文件</h1>
        </div>
        {/* 回收站入口:弹出共用回收站面板(默认文件 Tab),恢复成功会自动刷新当前目录列表 */}
        <Button size="sm" variant="secondary" className="shrink-0" onClick={openTrash}>
          <Trash2 className="size-3.5" />
          回收站
        </Button>
      </header>

      {/* 共享目录入口(v0.7):仅被共享且带挂载前缀的站点渲染,点击进入对应目录 */}
      {sharedMounts.length > 0 ? (
        <section aria-label="共享目录" className="flex flex-wrap items-center gap-1.5">
          <span className="mr-1 text-xs font-medium text-slate-500">共享目录</span>
          {sharedMounts.map((share) => {
            const active = isWithinMount(path, share.mountPrefix ?? '')
            return (
              <button
                key={share.id}
                type="button"
                aria-current={active ? 'true' : undefined}
                title={
                  share.writable === true
                    ? `${share.mountPrefix}(可写)`
                    : `只读共享:${share.mountPrefix}`
                }
                onClick={() => navigate(share.mountPrefix ?? '/')}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs font-medium transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  active
                    ? 'bg-blue-500/15 text-accent-ink-hi'
                    : 'bg-raised text-slate-600 hover:bg-raised-hover',
                )}
              >
                <FolderSymlink className="size-3.5 shrink-0" aria-hidden />
                <span className="max-w-48 truncate">
                  {share.ownerUsername} / {share.resourceName}
                </span>
                {share.writable !== true ? (
                  <Lock className="size-3 shrink-0 text-slate-400" aria-label="只读" />
                ) : null}
              </button>
            )
          })}
        </section>
      ) : null}

      {/* 只读共享目录提示条(v0.7) */}
      {readOnlyMount ? (
        <div
          role="note"
          className="flex items-center gap-2.5 rounded-xl bg-surface px-4 py-3 shadow-xs"
        >
          <Lock className="size-4 shrink-0 text-slate-400" aria-hidden />
          <p className="min-w-0 text-sm text-slate-600">
            当前在只读共享目录
            <span className="text-slate-400">
              ({readOnlyMount.ownerUsername} 共享的 {readOnlyMount.resourceName}),写操作不可用,如需修改请联系所有者
            </span>
          </p>
        </div>
      ) : null}

      {/* 文件卡:工具区 + 搜索/目录视图合一;拖拽事件挂在包裹 div(Card 的 API 冻结不收事件) */}
      <div onDragEnter={handleDragEnter} onDragOver={handleDragOver} onDragLeave={handleDragLeave} onDrop={handleDrop}>
        <Card className="relative overflow-hidden">
          {/* 工具区:行1 路径导航 + 计数 + 导航按钮;行2 写操作 + 搜索 */}
          <div className="space-y-3 p-4">
            <div className="flex flex-wrap items-center gap-2">
              {pathEditing ? (
                <form className="flex min-w-0 flex-1 items-center gap-2" onSubmit={submitPathEdit}>
                  <input
                    className="lp-input min-w-0 flex-1 font-mono text-xs"
                    value={pathDraft}
                    spellCheck={false}
                    autoFocus
                    aria-label="目录绝对路径"
                    placeholder="/home/<用户名>/www"
                    onChange={(e) => setPathDraft(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Escape') setPathEditing(false)
                    }}
                  />
                  <Button size="sm" variant="primary" type="submit">
                    跳转
                  </Button>
                  <Button size="sm" variant="secondary" type="button" onClick={() => setPathEditing(false)}>
                    取消
                  </Button>
                </form>
              ) : (
                <>
                  <nav
                    aria-label="当前路径"
                    className="lp-scroll -mx-1 flex min-w-0 flex-1 items-center overflow-x-auto px-1"
                  >
                    {breadcrumbs(path).map((seg, idx, arr) => {
                      const isLast = idx === arr.length - 1
                      return (
                        <span key={seg.path} className="flex shrink-0 items-center gap-0.5">
                          {idx > 0 ? (
                            <ChevronRight className="size-3.5 shrink-0 text-slate-300" aria-hidden />
                          ) : null}
                          {isLast ? (
                            <span
                              className="max-w-52 truncate rounded px-1.5 py-0.5 text-sm font-medium text-slate-900"
                              title={seg.path}
                            >
                              {seg.name}
                            </span>
                          ) : (
                            <button
                              type="button"
                              className="flex items-center gap-1 rounded px-1.5 py-0.5 text-sm text-accent-ink transition-colors hover:bg-blue-500/10 hover:text-accent-ink-hi focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                              title={seg.path}
                              onClick={() => navigate(seg.path)}
                            >
                              {idx === 0 ? <Home className="size-3.5" aria-hidden /> : null}
                              <span className="max-w-40 truncate">{seg.name}</span>
                            </button>
                          )}
                        </span>
                      )
                    })}
                  </nav>
                  {!listQuery.isPending && !searchActive ? (
                    <span className="whitespace-nowrap text-xs text-slate-500">{entries.length} 项</span>
                  ) : null}
                  <div className="flex shrink-0 items-center gap-1">
                    <IconButton
                      label="编辑路径"
                      onClick={() => {
                        setPathDraft(path)
                        setPathEditing(true)
                      }}
                    >
                      <SquarePen className="size-4" />
                    </IconButton>
                    <IconButton
                      label="上一级"
                      disabled={path === '/' || path === homePath}
                      onClick={() => navigate(parentOf(path))}
                    >
                      <ArrowUp className="size-4" />
                    </IconButton>
                    <IconButton label="刷新" onClick={refresh}>
                      <RefreshCw className={cn('size-4', fetching && 'motion-safe:animate-spin')} />
                    </IconButton>
                  </div>
                </>
              )}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  variant="primary"
                  loading={uploadMutation.isPending}
                  disabled={readOnly}
                  title={readOnly ? readOnlyTitle : '上传到当前目录'}
                  onClick={() => uploadInputRef.current?.click()}
                >
                  <Upload className="size-4" />
                  上传
                </Button>
                <Button
                  variant="secondary"
                  disabled={readOnly}
                  title={readOnly ? readOnlyTitle : undefined}
                  onClick={() => setPathDialog({ kind: 'mkdir' })}
                >
                  <FolderPlus className="size-4" />
                  新建文件夹
                </Button>
                <Button
                  variant="secondary"
                  disabled={readOnly}
                  title={readOnly ? readOnlyTitle : undefined}
                  onClick={() => setPathDialog({ kind: 'create' })}
                >
                  <FilePlus className="size-4" />
                  新建文件
                </Button>
              </div>
              <form
                role="search"
                aria-label="文件搜索"
                className="flex items-center gap-2"
                onSubmit={handleSearchSubmit}
              >
                <div className="relative">
                  <Search
                    className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-slate-400"
                    aria-hidden
                  />
                  <input
                    type="search"
                    className="lp-input h-9 w-56 pl-8"
                    placeholder="搜索当前目录"
                    title={`在 ${path} 下搜索`}
                    value={searchInput}
                    aria-label="搜索关键字"
                    onChange={(e) => setSearchInput(e.target.value)}
                  />
                </div>
                <Button size="sm" variant="secondary" type="submit">
                  <Search className="size-3.5" />
                  搜索
                </Button>
              </form>
            </div>

            {/* 隐藏的上传入口:多选,上传到当前目录 */}
            <input
              ref={uploadInputRef}
              type="file"
              multiple
              className="hidden"
              aria-hidden="true"
              tabIndex={-1}
              onChange={(e) => {
                const files = Array.from(e.target.files ?? [])
                if (files.length > 0 && !readOnly) uploadMutation.mutate({ dir: path, files })
                e.target.value = ''
              }}
            />
          </div>

          {searchActive ? (
            <>
              <CardHeader
                title={`搜索「${searchSubmitted}」`}
                description={`根目录 ${path} · 命中 ${searchEntries.length} 项`}
                actions={
                  <Button size="sm" variant="secondary" onClick={exitSearch}>
                    <X className="size-3.5" />
                    退出搜索
                  </Button>
                }
              />
              {searchQuery.isPending ? (
                <SkeletonRows rows={6} />
              ) : searchQuery.isError ? (
                <ErrorState
                  message={`搜索失败:${searchQuery.error instanceof Error ? searchQuery.error.message : '未知错误'}`}
                  onRetry={() => void searchQuery.refetch()}
                />
              ) : searchEntries.length === 0 ? (
                <EmptyState
                  icon={FileSearch}
                  title="未找到匹配结果"
                  description={`在 ${path} 下没有名称包含「${searchSubmitted}」的条目`}
                />
              ) : (
                <SearchResultsTable
                  entries={searchEntries}
                  onLocate={handleLocate}
                  onEdit={handleSearchEdit}
                  onDownload={handleDownload}
                />
              )}
            </>
          ) : (
            <>
              {/* 批量操作条:勾选后出现,蓝底淡填充选中反馈 */}
              {selected.size > 0 ? (
                <div className="mx-4 mb-3 flex flex-wrap items-center gap-2 rounded-lg bg-blue-500/10 px-3 py-2">
                  <span className="text-xs font-medium text-slate-900">已选 {selected.size} 项</span>
                  <div className="ml-auto flex flex-wrap items-center gap-2">
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={readOnly}
                      title={readOnly ? readOnlyTitle : undefined}
                      onClick={openBatchCompress}
                    >
                      <Archive className="size-3.5" />
                      压缩
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={readOnly}
                      title={readOnly ? readOnlyTitle : undefined}
                      onClick={openBatchChmod}
                    >
                      <KeyRound className="size-3.5" />
                      权限
                    </Button>
                    <Button
                      size="sm"
                      variant="danger"
                      disabled={readOnly}
                      title={readOnly ? readOnlyTitle : undefined}
                      onClick={() => setDeleteTarget(Array.from(selected))}
                    >
                      <Trash2 className="size-3.5" />
                      删除
                    </Button>
                    <Button size="sm" variant="ghost" onClick={() => setSelected(new Set())}>
                      取消选择
                    </Button>
                  </div>
                </div>
              ) : null}
              {listQuery.isPending ? (
                <SkeletonRows rows={8} />
              ) : listQuery.isError ? (
                <ErrorState
                  message={`目录读取失败:${listQuery.error instanceof Error ? listQuery.error.message : '未知错误'}`}
                  onRetry={() => void listQuery.refetch()}
                />
              ) : entries.length === 0 ? (
                <EmptyState
                  icon={FolderOpen}
                  title="目录为空"
                  description="上传文件或新建文件夹"
                  action={
                    <div className="flex flex-wrap items-center justify-center gap-2">
                      <Button
                        variant="primary"
                        disabled={readOnly}
                        title={readOnly ? readOnlyTitle : undefined}
                        onClick={() => uploadInputRef.current?.click()}
                      >
                        <Upload className="size-4" />
                        上传文件
                      </Button>
                      <Button
                        variant="secondary"
                        disabled={readOnly}
                        title={readOnly ? readOnlyTitle : undefined}
                        onClick={() => setPathDialog({ kind: 'mkdir' })}
                      >
                        <FolderPlus className="size-4" />
                        新建文件夹
                      </Button>
                    </div>
                  }
                />
              ) : (
                <div className="overflow-x-auto">
                  <DataTable
                    data={entries}
                    rowKey={(entry) => `${path}/${entry.name}`}
                    rowClassName={(entry) =>
                      selected.has(joinPath(path, entry.name))
                        ? 'bg-blue-500/10 hover:bg-blue-500/15'
                        : undefined
                    }
                    columns={[
                      {
                        id: 'select',
                        header: (
                          <Checkbox
                            checked={allSelected}
                            onChange={handleToggleAll}
                            ariaLabel="全选当前目录条目"
                          />
                        ),
                        headerClassName: 'w-10',
                        cellClassName: 'w-10',
                        cell: (entry) => (
                          <Checkbox
                            checked={selected.has(joinPath(path, entry.name))}
                            onChange={(v) => handleToggle(joinPath(path, entry.name), v)}
                            ariaLabel={`选择 ${entry.name}`}
                          />
                        ),
                      },
                      {
                        id: 'name',
                        header: '名称',
                        accessor: (entry) => entry.name,
                        cell: (entry) => {
                          const { Icon, className: iconClass } = fileIcon(entry.name, entry.isDir)
                          return (
                            <button
                              type="button"
                              className="group flex min-w-0 items-center gap-2 rounded text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                              title={entry.isDir ? `进入目录 ${entry.name}` : `编辑文件 ${entry.name}`}
                              onClick={() => handleOpen(entry)}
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
                          )
                        },
                      },
                      {
                        id: 'size',
                        header: '大小',
                        accessor: (entry) => entry.size,
                        headerClassName: 'text-right',
                        cellClassName: 'whitespace-nowrap text-right text-xs tabular-nums text-slate-500',
                        cell: (entry) => (entry.isDir ? '—' : formatBytes(entry.size)),
                      },
                      {
                        id: 'mode',
                        header: '权限',
                        accessor: (entry) => entry.mode,
                        headerClassName: 'hidden sm:table-cell',
                        cellClassName: 'hidden whitespace-nowrap font-mono text-xs text-slate-500 sm:table-cell',
                        cell: (entry) => entry.mode,
                      },
                      {
                        id: 'modTime',
                        header: '修改时间',
                        accessor: (entry) => entry.modTime,
                        headerClassName: 'hidden sm:table-cell',
                        cellClassName: 'hidden whitespace-nowrap text-xs text-slate-500 sm:table-cell',
                        cell: (entry) => formatDateTime(entry.modTime),
                      },
                      {
                        id: 'actions',
                        header: '操作',
                        headerClassName: 'text-right',
                        cell: (entry) => {
                          const extractable = !entry.isDir && isExtractable(entry.name)
                          // 写操作按钮统一附加的禁用态(title 覆盖 IconButton 默认 label 提示)
                          const writeProps = readOnly
                            ? { disabled: true, title: readOnlyTitle }
                            : undefined
                          // 菜单内写操作项与行内按钮同一禁用规则(title 透传禁用原因)
                          const writeItem = {
                            disabled: readOnly,
                            title: readOnly ? readOnlyTitle : undefined,
                          }
                          const menuItems: MenuItemSpec[] = [
                            { label: '重命名', icon: SquarePen, onSelect: () => handleAction('rename', entry), ...writeItem },
                            { label: '复制', icon: Copy, onSelect: () => handleAction('copy', entry), ...writeItem },
                            { label: '移动', icon: FolderInput, onSelect: () => handleAction('move', entry), ...writeItem },
                            { label: '修改权限', icon: KeyRound, onSelect: () => handleAction('chmod', entry), ...writeItem },
                            { label: '压缩', icon: Archive, onSelect: () => handleAction('compress', entry), ...writeItem },
                            ...(extractable
                              ? [{ label: '解压', icon: ArchiveRestore, onSelect: () => handleAction('extract', entry), ...writeItem }]
                              : []),
                          ]
                          return (
                            <div className="flex justify-end gap-0.5">
                              {!entry.isDir ? (
                                <>
                                  <IconButton
                                    label={`下载 ${entry.name}`}
                                    onClick={() => handleAction('download', entry)}
                                  >
                                    <Download className="size-4" />
                                  </IconButton>
                                  <IconButton
                                    label={`编辑 ${entry.name}`}
                                    onClick={() => handleAction('edit', entry)}
                                  >
                                    <Pencil className="size-4" />
                                  </IconButton>
                                </>
                              ) : null}
                              <MoreMenu label={`更多操作 ${entry.name}`} items={menuItems} />
                              <IconButton
                                label={`删除 ${entry.name}`}
                                tone="danger"
                                onClick={() => handleAction('delete', entry)}
                                {...writeProps}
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
            </>
          )}

          {/* 拖拽上传覆盖层:仅条件渲染,不加新动画 */}
          {dragActive ? (
            <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center bg-canvas/70">
              <span className="rounded-lg bg-blue-600 px-4 py-2 text-sm font-medium text-white shadow-xs">
                松开上传到当前目录
              </span>
            </div>
          ) : null}
        </Card>
      </div>

      {/* 多文件编辑工作台(代码高亮);关着不挂载,配合 lazy 才能不加载编辑器分包 */}
      {session !== null ? (
        <Suspense fallback={null}>
          <FileEditorModal
            session={session}
            onSessionChange={setSession}
            onClose={closeEditor}
            onOpenPath={openInEditor}
            readOnly={readOnly}
            readOnlyTitle={readOnlyTitle}
          />
        </Suspense>
      ) : null}

      {/* 路径输入对话框:新建 / 重命名 / 复制 / 移动 / 压缩 / 解压 */}
      {pathDialog ? (
        <FilePathDialog
          open
          {...buildDialogShape(pathDialog, path)}
          nameOnly={pathDialog.kind === 'rename'}
          busy={dialogBusyByKind[pathDialog.kind]}
          onSubmit={handleDialogSubmit}
          onClose={() => setPathDialog(null)}
        />
      ) : null}

      {/* 修改权限对话框(单项 / 批量) */}
      {chmodTarget ? (
        <FileChmodDialog
          open
          target={chmodTarget.label}
          currentSymbol={chmodTarget.symbol}
          busy={chmodMutation.isPending}
          onSubmit={handleChmodSubmit}
          onClose={() => setChmodTarget(null)}
        />
      ) : null}

      {/* 删除确认(单项 / 批量;默认移入回收站,勾选可永久删除) */}
      <DeleteToTrashDialog
        open={deleteTarget !== null}
        title={
          deleteTarget !== null && deleteTarget.length === 1
            ? `删除「${baseName(deleteTarget[0])}」`
            : `删除 ${deleteTarget?.length ?? 0} 项`
        }
        description="将所选文件与目录移入回收站,可在回收站恢复;到期未恢复将自动彻底删除。"
        permanentWarning="将递归删除所选文件与目录(含目录内全部内容),立即生效且不可恢复。"
        loading={removeMutation.isPending}
        onConfirm={(permanent) => {
          if (deleteTarget) removeMutation.mutate({ paths: deleteTarget, permanent })
        }}
        onClose={() => setDeleteTarget(null)}
      />

      {/* 回收站弹窗(恢复成功经 filesQk.allLists 失效自动刷新目录) */}
      <TrashDialog open={trashOpen} onClose={closeTrash} />
    </div>
  )
}
