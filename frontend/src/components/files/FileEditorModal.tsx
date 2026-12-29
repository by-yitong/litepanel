import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import CodeMirror, { EditorView, keymap, Prec, type Extension, type ViewUpdate } from '@uiw/react-codemirror'
import { SearchQuery, search, setSearchQuery } from '@codemirror/search'
import { Maximize2, Minimize2, Minus, Plus, RotateCw, WrapText, X } from 'lucide-react'
import { Dialog as DialogPrimitive } from 'radix-ui'
import {
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from 'react'
import { filesApi, filesQk } from '../../api/files'
import { cn, formatBytes } from '../../lib/format'
import { Badge } from '../ui/Badge'
import { Button, IconButton } from '../ui/Button'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { ErrorState } from '../ui/ErrorState'
import { Spinner } from '../ui/Spinner'
import { useTheme } from '../ui/ThemeProvider'
import { useToast } from '../ui/Toast'
import { EditorSearchPanel } from './EditorSearchPanel'
import { FileTreePanel } from './FileTreePanel'
import { HIGHLIGHT_MAX_BYTES } from './editor-binary'
import { editorLanguageFor } from './editor-language'
import { searchMatchHighlight } from './editor-search-highlight'
import { baseName, fileIcon, parentOf } from './paths'

/** 编辑器会话:已打开 tab 路径 + 激活项(路径态在 FilesPage,内容/脏态在弹窗内部) */
export interface EditorSession {
  tabs: string[]
  active: string | null
}

export interface FileEditorModalProps {
  /** null = 关闭(内容不挂载,lazy chunk 行为不变) */
  session: EditorSession | null
  onSessionChange: (s: EditorSession) => void
  /** 关整个编辑器;弹窗内部先做脏确认 */
  onClose: () => void
  /** 文件栏/搜索入口打开文件:回 FilesPage 走二进制与体积守卫后加 tab */
  onOpenPath: (target: { path: string; size: number }) => void
  /** 只读共享目录判定(FilesPage 派发,文件栏写操作禁用) */
  readOnly?: boolean
  readOnlyTitle?: string
}

/** 单个 tab 的内容态:initial = 首拉文本(脏比较基准);loaded=false 时按需(重)拉取 */
interface TabContent {
  text: string
  initial: string
  loaded: boolean
  size: number
}

/** 脏定义:tab 文本 !== 首拉文本 */
function tabIsDirty(entry: TabContent | undefined): boolean {
  return entry !== undefined && entry.loaded && entry.text !== entry.initial
}

/** 脏确认场景:关整个编辑器 / 刷新脏内容 / 关单个(或被删除波及的)脏 tab */
type ConfirmAction = { kind: 'exit' } | { kind: 'refresh' } | { kind: 'tabs'; paths: string[] } | null

const FONT_SIZE_KEY = 'litepanel.editor.fontSize'
const WRAP_KEY = 'litepanel.editor.wrap'
const DEFAULT_FONT_SIZE = 13
const MIN_FONT_SIZE = 11
const MAX_FONT_SIZE = 24
const EMPTY_TABS: string[] = []
/* 关掉默认英文搜索面板快捷键,Ctrl+F/H 由容器接管自建中文面板;
 * 必须模块级常量:字面量会让 useCodeMirror 的 reconfigure effect 每次渲染(含每次输入)重跑 */
const BASIC_SETUP = { searchKeymap: false }

/* 切 tab 键位(Ctrl/Cmd+Alt+←/→)做成 CM keymap + Prec.highest:
 * 默认 keymap 的 Alt-Arrow 会先命中 cursorGroupLeft(光标跳词),CM 在 target 层
 * preventDefault 但不 stopPropagation,容器 onKeyDown 拦不住「跳词 + 切 tab」同时发生;
 * 命令经模块级 latest-ref 调 React 回调,回调身份变化不重建扩展。 */
const cycleTabHolder: { current: ((dir: 1 | -1) => void) | null } = { current: null }
const TAB_CYCLE_EXTENSIONS: Extension = Prec.highest(
  keymap.of([
    {
      key: 'Mod-Alt-ArrowLeft',
      run: () => {
        if (cycleTabHolder.current === null) return false
        cycleTabHolder.current(-1)
        return true
      },
    },
    {
      key: 'Mod-Alt-ArrowRight',
      run: () => {
        if (cycleTabHolder.current === null) return false
        cycleTabHolder.current(1)
        return true
      },
    },
  ]),
)

function clampFontSize(n: number): number {
  return Math.min(MAX_FONT_SIZE, Math.max(MIN_FONT_SIZE, n))
}

function readPrefFontSize(): number {
  try {
    const raw = localStorage.getItem(FONT_SIZE_KEY)
    const n = raw === null ? NaN : Number(raw)
    return Number.isFinite(n) ? clampFontSize(n) : DEFAULT_FONT_SIZE
  } catch {
    return DEFAULT_FONT_SIZE
  }
}

function readPrefWrap(): boolean {
  try {
    return localStorage.getItem(WRAP_KEY) === '1'
  } catch {
    return false
  }
}

function writePref(key: string, value: string): void {
  try {
    localStorage.setItem(key, value)
  } catch {
    /* 隐私模式等存储不可用时仅当前会话生效 */
  }
}

/** md 以下默认隐藏文件栏(与 Tailwind md 断点一致,打开时判定一次即可) */
function defaultTreeOpen(): boolean {
  return typeof window === 'undefined' ? true : window.matchMedia('(min-width: 768px)').matches
}

/* ---- Tab 栏(memo:光标移动/输入不带动重渲染,仅 tabs/脏集合变化时更新) ---- */

const TabBar = memo(function TabBar({
  tabs,
  active,
  dirtyPaths,
  onSelect,
  onClose,
}: {
  tabs: string[]
  active: string | null
  dirtyPaths: string[]
  onSelect: (path: string) => void
  onClose: (path: string) => void
}) {
  const dirty = useMemo(() => new Set(dirtyPaths), [dirtyPaths])
  return (
    <div aria-label="已打开的文件" className="lp-scroll flex h-9 shrink-0 items-center gap-1 overflow-x-auto px-2">
      {tabs.map((p) => {
        const name = baseName(p)
        const { Icon, className: iconClass } = fileIcon(name, false)
        const isActive = p === active
        const isDirty = dirty.has(p)
        return (
          // 中键抬起(auxclick)= 关该 tab;mouseDown 仅 preventDefault 阻止自动滚动,拖出不算关
          <div
            key={p}
            onMouseDown={(e) => {
              if (e.button === 1) e.preventDefault()
            }}
            onAuxClick={(e) => {
              if (e.button === 1) {
                e.preventDefault()
                onClose(p)
              }
            }}
            className={cn(
              'group flex h-8 shrink-0 items-center gap-0.5 rounded-lg pl-2.5 pr-1 text-xs transition-colors',
              isActive ? 'bg-raised text-slate-900' : 'text-slate-500 hover:bg-slate-50',
            )}
          >
            <button
              type="button"
              title={p}
              aria-current={isActive ? 'true' : undefined}
              onClick={() => onSelect(p)}
              className="flex min-w-0 items-center gap-1.5 rounded focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
            >
              <Icon className={cn('size-3.5 shrink-0', iconClass)} aria-hidden />
              <span className="max-w-40 truncate">{name}</span>
              {/* 脏点:脏时显示,悬停让位给关闭按钮(VS Code 惯例) */}
              {isDirty ? <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-accent-ink group-hover:hidden" /> : null}
            </button>
            <button
              type="button"
              title={`关闭 ${name}`}
              aria-label={`关闭 ${name}`}
              onClick={() => onClose(p)}
              className={cn(
                'flex size-5 shrink-0 items-center justify-center rounded opacity-0 transition-opacity',
                'hover:bg-slate-100 hover:text-slate-700 focus-visible:opacity-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 group-hover:opacity-100 group-focus-within:opacity-100',
              )}
            >
              <X className="size-3" aria-hidden />
            </button>
          </div>
        )
      })}
    </div>
  )
})

/* ---- 状态栏(memo:光标/行号之外的状态变化不重渲染;Ln/Col 订阅自 CodeMirror onUpdate) ---- */

const EditorStatusBar = memo(function EditorStatusBar({
  cursor,
  languageLabel,
  sizeText,
  wrap,
  fontSize,
  onToggleWrap,
  onFontSizeDelta,
}: {
  cursor: { line: number; col: number }
  languageLabel: string
  sizeText: string
  wrap: boolean
  fontSize: number
  onToggleWrap: () => void
  onFontSizeDelta: (delta: number) => void
}) {
  return (
    <div className="flex h-7 shrink-0 items-center gap-3 px-3 text-xs text-slate-500">
      <span className="whitespace-nowrap tabular-nums">
        Ln {cursor.line}, Col {cursor.col}
      </span>
      <span className="truncate" title={languageLabel}>
        {languageLabel}
      </span>
      <span className="hidden sm:inline">UTF-8</span>
      <span className="whitespace-nowrap tabular-nums">{sizeText}</span>
      <span className="ml-auto flex items-center gap-0.5">
        <IconButton
          label={wrap ? '关闭自动换行' : '开启自动换行'}
          aria-pressed={wrap}
          onClick={onToggleWrap}
          className={cn('size-7!', wrap && 'bg-blue-500/10 text-accent-ink hover:bg-blue-500/15 hover:text-accent-ink')}
        >
          <WrapText className="size-4" />
        </IconButton>
        <IconButton label="减小字号(Ctrl/Cmd+-)" onClick={() => onFontSizeDelta(-1)} className="size-7!">
          <Minus className="size-4" />
        </IconButton>
        <span className="min-w-6 text-center tabular-nums" aria-live="polite" aria-label={`字号 ${fontSize}`}>
          {fontSize}
        </span>
        <IconButton label="增大字号(Ctrl/Cmd+=)" onClick={() => onFontSizeDelta(1)} className="size-7!">
          <Plus className="size-4" />
        </IconButton>
      </span>
    </div>
  )
})

/**
 * 多文件代码编辑工作台(居中大模态):CodeMirror 6 + 多 tab + 左侧文件栏 + 中文搜索替换浮层。
 * 路径态(session)由 FilesPage 持有并通过 onSessionChange 回写;文本内容/错误态/加载态由本组件
 * 内部 Map 管理——react-query 仅负责未加载 tab 的首拉,拉到即落本地,已加载 tab 切换不重拉(脏编辑不丢)。
 * 快捷键(Ctrl/Cmd):S 保存、F/H 搜索/替换、B 文件栏、=/-/0 字号、Alt+←/→ 切 tab。
 */
export function FileEditorModal({
  session,
  onSessionChange,
  onClose,
  onOpenPath,
  readOnly = false,
  readOnlyTitle = '当前在只读共享目录,写操作不可用',
}: FileEditorModalProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { theme } = useTheme()

  const tabs = session?.tabs ?? EMPTY_TABS
  const active = session?.active ?? null

  const [contents, setContents] = useState<Map<string, TabContent>>(() => new Map())
  const [fullscreen, setFullscreen] = useState(false)
  const [treeOpen, setTreeOpen] = useState(defaultTreeOpen)
  const [fontSize, setFontSize] = useState(readPrefFontSize)
  const [wrap, setWrap] = useState(readPrefWrap)
  const [searchOpen, setSearchOpen] = useState(false)
  const [searchShowReplace, setSearchShowReplace] = useState(false)
  const [confirmAction, setConfirmAction] = useState<ConfirmAction>(null)
  const [view, setView] = useState<EditorView | null>(null)
  const [cursor, setCursor] = useState({ line: 1, col: 1 })
  const searchInputRef = useRef<HTMLInputElement | null>(null)

  // 事件回调里读取最新内容态的 latest-ref(避免回调随输入重建、带动 memo 子树重渲染)
  const contentsRef = useRef(contents)
  useLayoutEffect(() => {
    contentsRef.current = contents
  })

  useEffect(() => {
    writePref(FONT_SIZE_KEY, String(fontSize))
  }, [fontSize])
  useEffect(() => {
    writePref(WRAP_KEY, wrap ? '1' : '0')
  }, [wrap])

  const activeEntry = active !== null ? contents.get(active) : undefined
  const dirty = tabIsDirty(activeEntry)

  // 每渲染派生脏集合(tabs/contents 不变时 useMemo 保持稳定,供 TabBar memo 生效)
  const dirtyPaths = useMemo(
    () => tabs.filter((p) => tabIsDirty(contents.get(p))),
    [tabs, contents],
  )
  const anyDirty = dirtyPaths.length > 0

  // ---- 未加载 tab 的首拉:仅 active 且本地未标记 loaded 时启用 ----
  const contentQuery = useQuery({
    queryKey: filesQk.content(active ?? ''),
    queryFn: () => filesApi.readContent(active as string),
    enabled: active !== null && !(contents.get(active)?.loaded ?? false),
  })

  // 拉到即写入本地 map 并标记 loaded;已加载 tab 的缓存刷新不回写(脏编辑不丢)
  useEffect(() => {
    const data = contentQuery.data
    if (data === undefined || active === null) return
    setContents((prev) => {
      const cur = prev.get(active)
      if (cur?.loaded) return prev
      const next = new Map(prev)
      next.set(active, { text: data.content, initial: data.content, loaded: true, size: data.size })
      return next
    })
  }, [contentQuery.data, active])

  // 读取失败(二进制 / 超 2MB / 不存在):toast 一次,编辑器内保留错误态(后端 400 兜底)
  const lastErrorRef = useRef<string | null>(null)
  useEffect(() => {
    if (!contentQuery.isError) {
      lastErrorRef.current = null
      return
    }
    const message = contentQuery.error instanceof Error ? contentQuery.error.message : '文件读取失败'
    if (lastErrorRef.current !== message) {
      lastErrorRef.current = message
      toast(message, 'error')
    }
  }, [contentQuery.isError, contentQuery.error, toast])

  // ---- 保存:仅保存 active tab,成功后以提交文本为新基准并失效列表与内容缓存 ----
  const saveMutation = useMutation({
    mutationFn: (v: { path: string; text: string }) => filesApi.saveContent(v.path, v.text),
    onSuccess: (_data, vars) => {
      setContents((prev) => {
        const cur = prev.get(vars.path)
        if (!cur) return prev
        const next = new Map(prev)
        next.set(vars.path, { ...cur, text: vars.text, initial: vars.text })
        return next
      })
      toast('已保存', 'success')
      void queryClient.invalidateQueries({ queryKey: filesQk.allLists })
      void queryClient.invalidateQueries({ queryKey: filesQk.allSearches })
      // 同步内容缓存,关闭再开不闪旧值
      void queryClient.invalidateQueries({ queryKey: filesQk.content(vars.path) })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败', 'error'),
  })
  const saving = saveMutation.isPending

  const handleSave = useCallback(() => {
    if (active === null || saving) return
    const entry = contentsRef.current.get(active)
    if (entry === undefined || !entry.loaded || entry.text === entry.initial) return
    saveMutation.mutate({ path: active, text: entry.text })
  }, [active, saving, saveMutation.mutate])

  // ---- tab 管理 ----
  const removeTabs = useCallback(
    (paths: string[]) => {
      if (session === null) return
      const drop = new Set(paths)
      const nextTabs = session.tabs.filter((p) => !drop.has(p))
      if (nextTabs.length === 0) {
        // 最后一个 tab 关闭 = 关整个编辑器
        onClose()
        return
      }
      let nextActive = session.active
      if (nextActive === null || drop.has(nextActive)) {
        const idx = session.tabs.findIndex((p) => drop.has(p))
        nextActive = nextTabs[Math.min(Math.max(idx, 0), nextTabs.length - 1)]
      }
      setContents((prev) => {
        const next = new Map(prev)
        for (const p of paths) next.delete(p)
        return next
      })
      onSessionChange({ tabs: nextTabs, active: nextActive })
    },
    [session, onSessionChange, onClose],
  )

  const handleTabClose = useCallback(
    (p: string) => {
      if (tabIsDirty(contentsRef.current.get(p))) {
        setConfirmAction({ kind: 'tabs', paths: [p] })
        return
      }
      removeTabs([p])
    },
    [removeTabs],
  )

  const handleTabSelect = useCallback(
    (p: string) => {
      if (session === null || session.active === p) return
      onSessionChange({ ...session, active: p })
    },
    [session, onSessionChange],
  )

  const cycleTab = useCallback(
    (dir: 1 | -1) => {
      if (session === null || session.tabs.length < 2 || session.active === null) return
      const idx = session.tabs.indexOf(session.active)
      const next = (idx + dir + session.tabs.length) % session.tabs.length
      onSessionChange({ ...session, active: session.tabs[next] })
    },
    [session, onSessionChange],
  )
  // CM keymap 命令经此调用最新切 tab 回调(latest-ref 模式)
  useLayoutEffect(() => {
    cycleTabHolder.current = cycleTab
  }, [cycleTab])

  // ---- 文件栏联动:重命名同步 tab 路径(含子路径前缀),删除关闭受影响 tab ----
  const handlePathRenamed = useCallback(
    (oldPath: string, newPath: string) => {
      const mapPath = (p: string): string =>
        p === oldPath
          ? newPath
          : p.startsWith(`${oldPath}/`)
            ? newPath + p.slice(oldPath.length)
            : p
      setContents((prev) => {
        let changed = false
        const next = new Map<string, TabContent>()
        for (const [p, entry] of prev) {
          const np = mapPath(p)
          if (np !== p) changed = true
          // 干净条目标记重拉(以新路径刷新);脏条目保留编辑内容(重拉会丢修改)
          next.set(np, np !== p && entry.loaded && entry.text === entry.initial ? { ...entry, loaded: false } : entry)
        }
        return changed ? next : prev
      })
      if (session !== null) {
        onSessionChange({
          tabs: session.tabs.map(mapPath),
          active: session.active === null ? null : mapPath(session.active),
        })
      }
    },
    [session, onSessionChange],
  )

  const handlePathDeleted = useCallback(
    (deletedPath: string) => {
      const affected = tabs.filter((p) => p === deletedPath || p.startsWith(`${deletedPath}/`))
      if (affected.length === 0) return
      const hasDirty = affected.some((p) => tabIsDirty(contentsRef.current.get(p)))
      if (hasDirty) {
        setConfirmAction({ kind: 'tabs', paths: affected })
        return
      }
      removeTabs(affected)
    },
    [tabs, removeTabs],
  )

  // ---- 刷新内容:脏时先确认;重拉期间保留旧文本展示 ----
  const refreshActiveContent = useCallback(() => {
    if (active === null) return
    setContents((prev) => {
      const cur = prev.get(active)
      if (!cur) return prev
      const next = new Map(prev)
      next.set(active, { ...cur, loaded: false })
      return next
    })
    void queryClient.invalidateQueries({ queryKey: filesQk.content(active) })
  }, [active, queryClient])

  const handleRefreshClick = useCallback(() => {
    const entry = active === null ? undefined : contentsRef.current.get(active)
    if (entry === undefined) {
      // 首拉失败的错误态:刷新按钮等同重试
      void contentQuery.refetch()
      return
    }
    if (tabIsDirty(entry)) setConfirmAction({ kind: 'refresh' })
    else refreshActiveContent()
  }, [active, refreshActiveContent, contentQuery])

  const retryActive = useCallback(() => {
    void contentQuery.refetch()
  }, [contentQuery])

  // ---- 关闭整个编辑器(任一 tab 脏先确认) ----
  const requestClose = useCallback(() => {
    if (saving) return
    if (anyDirty) {
      setConfirmAction({ kind: 'exit' })
      return
    }
    onClose()
  }, [saving, anyDirty, onClose])

  // ---- 编辑与光标 ----
  const handleTextChange = useCallback(
    (value: string) => {
      if (active === null) return
      setContents((prev) => {
        const cur = prev.get(active)
        if (cur === undefined || cur.text === value) return prev
        const next = new Map(prev)
        next.set(active, { ...cur, text: value })
        return next
      })
    },
    [active],
  )

  // Ln/Col:仅真变化时 setState(React 对相同 state 跳过渲染)
  const handleUpdate = useCallback((vu: ViewUpdate) => {
    const head = vu.state.selection.main.head
    const line = vu.state.doc.lineAt(head)
    const col = head - line.from + 1
    setCursor((prev) => (prev.line === line.number && prev.col === col ? prev : { line: line.number, col }))
  }, [])

  const handleCreateEditor = useCallback((v: EditorView) => setView(v), [])

  // 编辑器随未加载/错误态卸载时清掉过期 view 引用(实例已由 @uiw 销毁)
  const editorVisible = !contentQuery.isError && activeEntry !== undefined
  useEffect(() => {
    if (!editorVisible) setView((prev) => (prev === null ? prev : null))
  }, [editorVisible])

  // ---- 扩展:语言包(大文件关闭) + 换行 + search 状态(程序化搜索/替换) + 自建匹配高亮 + 切 tab 键位 ----
  const highlightOff = (activeEntry?.size ?? 0) > HIGHLIGHT_MAX_BYTES
  const extensions = useMemo<Extension[]>(() => {
    const exts: Extension[] = [search(), searchMatchHighlight, TAB_CYCLE_EXTENSIONS]
    if (!highlightOff) {
      const lang = editorLanguageFor(active ?? '')
      if (lang.extensions.length > 0) exts.push(...lang.extensions)
    }
    if (wrap) exts.push(EditorView.lineWrapping)
    return exts
  }, [highlightOff, active, wrap])

  const languageLabel = highlightOff ? '纯文本(大文件)' : editorLanguageFor(active ?? '').label

  // ---- 字号 / 换行 ----
  const changeFontSize = useCallback((delta: number) => {
    setFontSize((prev) => clampFontSize(prev + delta))
  }, [])
  const resetFontSize = useCallback(() => setFontSize(DEFAULT_FONT_SIZE), [])
  const toggleWrap = useCallback(() => setWrap((v) => !v), [])

  // ---- 搜索面板开关(Ctrl/Cmd+F 聚焦既有输入并全选;H 顺带展开替换行) ----
  const openSearch = useCallback(
    (withReplace: boolean) => {
      if (withReplace) setSearchShowReplace(true)
      if (searchOpen) {
        searchInputRef.current?.focus()
        searchInputRef.current?.select()
      }
      setSearchOpen(true)
    },
    [searchOpen],
  )
  // 关面板同时清空编辑器内查询:自建高亮插件按查询字段渲染,不清会残留高亮
  const closeSearch = useCallback(() => {
    setSearchOpen(false)
    if (view !== null) {
      view.dispatch({ effects: setSearchQuery.of(new SearchQuery({ search: '' })) })
    }
  }, [view])
  const toggleReplaceRow = useCallback(() => setSearchShowReplace((v) => !v), [])

  // ---- 快捷键(容器 onKeyDown 统一捕获,preventDefault 阻止浏览器默认) ----
  const handleKeyDown = useCallback(
    (e: KeyboardEvent<HTMLDivElement>) => {
      if (!(e.ctrlKey || e.metaKey)) return
      const key = e.key
      const owned =
        key === 's' || key === 'S' || key === 'f' || key === 'F' || key === 'h' || key === 'H' ||
        key === 'b' || key === 'B' || key === '=' || key === '+' || key === '-' || key === '0'
      if (!owned) {
        // Ctrl/Cmd+Alt+←/→ 切 tab:焦点在编辑器内由 CM keymap(Prec.highest)处理,
        // 这里只在焦点不在编辑器时兜底,避免 CM 已处理后冒泡上来导致一次按键切两个 tab
        const target = e.target as HTMLElement | null
        if (target !== null && target.isContentEditable) return
        if (e.altKey && key === 'ArrowLeft') {
          e.preventDefault()
          cycleTab(-1)
        } else if (e.altKey && key === 'ArrowRight') {
          e.preventDefault()
          cycleTab(1)
        }
        return
      }
      // 仍阻止浏览器默认(如 Ctrl+F 页内查找),但纯输入框(路径/搜索词)内不触发编辑器动作
      e.preventDefault()
      const target = e.target as HTMLElement | null
      if (target !== null && !target.isContentEditable && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return
      switch (key) {
        case 's':
        case 'S':
          handleSave()
          return
        case 'f':
        case 'F':
          openSearch(false)
          return
        case 'h':
        case 'H':
          openSearch(true)
          return
        case 'b':
        case 'B':
          setTreeOpen((v) => !v)
          return
        case '=':
        case '+':
          changeFontSize(1)
          return
        case '-':
          changeFontSize(-1)
          return
        case '0':
          resetFontSize()
          return
      }
    },
    [handleSave, openSearch, changeFontSize, resetFontSize, cycleTab],
  )

  const activeName = active === null ? '' : baseName(active)

  return (
    <>
      <DialogPrimitive.Root
        open={session !== null}
        onOpenChange={(o) => {
          if (!o) requestClose()
        }}
      >
        <DialogPrimitive.Portal>
          <DialogPrimitive.Overlay
            className={cn(
              'lp-overlay fixed inset-0 z-50 flex items-center justify-center bg-black/60',
              fullscreen ? 'p-0' : 'p-4',
            )}
          >
            <DialogPrimitive.Content
              className={cn(
                'lp-dialog-panel flex flex-col overflow-hidden border border-hairline bg-surface shadow-2xl outline-none',
                fullscreen ? 'h-screen w-screen max-w-none rounded-none' : 'h-[85vh] w-full max-w-6xl rounded-xl',
              )}
              onKeyDown={handleKeyDown}
              onEscapeKeyDown={(e) => {
                // 搜索面板开着时 Esc 只关面板:preventDefault 阻断 Radix 关弹窗
                //(DismissableLayer 在 document capture 阶段监听,冒泡层 stopPropagation 拦不到)
                if (searchOpen) {
                  e.preventDefault()
                  closeSearch()
                }
              }}
              /* 未传 description 时显式置空,避免 Radix 控制台告警 */
              {...(session ? {} : { 'aria-describedby': undefined })}
            >
              {/* Header:标题/路径 + 保存/刷新/全屏/关闭(替代旧头部 X 与底部按钮重复) */}
              <div className="flex items-center gap-2 px-4 py-2.5">
                <div className="min-w-0 flex-1">
                  <DialogPrimitive.Title className="truncate text-sm font-semibold text-slate-900" title={activeName}>
                    {activeName}
                  </DialogPrimitive.Title>
                  <DialogPrimitive.Description className="truncate text-xs text-slate-500" title={active ?? ''}>
                    {active}
                  </DialogPrimitive.Description>
                </div>
                {dirty ? <Badge tone="blue">未保存</Badge> : null}
                <Button
                  size="sm"
                  variant="primary"
                  loading={saving}
                  disabled={!dirty}
                  title="Ctrl/Cmd+S"
                  onClick={handleSave}
                >
                  保存
                </Button>
                <IconButton label="刷新内容(有未保存修改时先确认)" onClick={handleRefreshClick}>
                  <RotateCw className="size-4" />
                </IconButton>
                <IconButton
                  label={fullscreen ? '退出全屏' : '全屏切换'}
                  onClick={() => setFullscreen((v) => !v)}
                >
                  {fullscreen ? <Minimize2 className="size-4" /> : <Maximize2 className="size-4" />}
                </IconButton>
                <IconButton label="关闭" onClick={requestClose}>
                  <X className="size-4" />
                </IconButton>
              </div>

              {/* Tab 栏 */}
              {tabs.length > 0 ? (
                <TabBar tabs={tabs} active={active} dirtyPaths={dirtyPaths} onSelect={handleTabSelect} onClose={handleTabClose} />
              ) : null}

              {/* 主体:文件栏 + 编辑区 */}
              <div className="flex min-h-0 flex-1">
                {treeOpen ? (
                  <FileTreePanel
                    initialCwd={parentOf(active ?? '/')}
                    activePath={active}
                    readOnly={readOnly}
                    readOnlyTitle={readOnlyTitle}
                    onOpenPath={onOpenPath}
                    onPathRenamed={handlePathRenamed}
                    onPathDeleted={handlePathDeleted}
                  />
                ) : null}
                <div className="relative min-h-0 min-w-0 flex-1">
                  {contentQuery.isError ? (
                    <div className="flex h-full items-center justify-center">
                      <ErrorState
                        message={`文件读取失败:${contentQuery.error instanceof Error ? contentQuery.error.message : '未知错误'}`}
                        onRetry={retryActive}
                      />
                    </div>
                  ) : activeEntry === undefined ? (
                    <div className="flex h-full items-center justify-center">
                      <Spinner label="正在读取文件" />
                    </div>
                  ) : (
                    <CodeMirror
                      value={activeEntry.text}
                      height="100%"
                      theme={theme === 'dark' ? 'dark' : 'light'}
                      extensions={extensions}
                      basicSetup={BASIC_SETUP}
                      onChange={handleTextChange}
                      onUpdate={handleUpdate}
                      onCreateEditor={handleCreateEditor}
                      aria-label={`编辑 ${activeName}`}
                      className="h-full w-full [&_.cm-editor]:h-full [&_.cm-editor]:font-mono"
                      style={{ fontSize: `${fontSize}px` }}
                    />
                  )}
                  {searchOpen ? (
                    <EditorSearchPanel
                      view={view}
                      docText={activeEntry?.text ?? ''}
                      searchInputRef={searchInputRef}
                      showReplace={searchShowReplace}
                      onToggleReplace={toggleReplaceRow}
                      onClose={closeSearch}
                    />
                  ) : null}
                </div>
              </div>

              {/* 状态栏 */}
              <EditorStatusBar
                cursor={cursor}
                languageLabel={languageLabel}
                sizeText={formatBytes(activeEntry?.size ?? 0)}
                wrap={wrap}
                fontSize={fontSize}
                onToggleWrap={toggleWrap}
                onFontSizeDelta={changeFontSize}
              />
            </DialogPrimitive.Content>
          </DialogPrimitive.Overlay>
        </DialogPrimitive.Portal>
      </DialogPrimitive.Root>

      {/* 脏确认:关编辑器 / 刷新脏内容 / 关脏 tab(含被删除波及的) */}
      <ConfirmDialog
        open={confirmAction !== null}
        title="放弃未保存的修改?"
        description="未保存的编辑内容将丢失。"
        confirmText="放弃修改"
        danger
        onConfirm={() => {
          const action = confirmAction
          setConfirmAction(null)
          if (action === null) return
          if (action.kind === 'exit') onClose()
          else if (action.kind === 'refresh') refreshActiveContent()
          else removeTabs(action.paths)
        }}
        onClose={() => setConfirmAction(null)}
      />
    </>
  )
}
