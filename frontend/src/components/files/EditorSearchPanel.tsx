import { findNext, findPrevious, replaceAll, replaceNext, SearchQuery, setSearchQuery } from '@codemirror/search'
import type { EditorView } from '@uiw/react-codemirror'
import { ChevronDown, ChevronUp, X } from 'lucide-react'
import { memo, useCallback, useEffect, useMemo, useState, type KeyboardEvent, type RefObject } from 'react'
import { cn } from '../../lib/format'
import { Button, IconButton } from '../ui/Button'

/** 匹配计数迭代上限,超出显示「5000+」 */
const COUNT_LIMIT = 5000

interface MatchCount {
  total: number
  current: number
}

export interface EditorSearchPanelProps {
  /** CodeMirror 视图实例(未就绪为 null,此时导航/替换按钮禁用) */
  view: EditorView | null
  /** 活动 tab 文档文本:编辑/替换后触发计数重算(防抖,渲染路径外执行) */
  docText: string
  /** Ctrl/Cmd+F 再次唤起时聚焦并全选搜索词 */
  searchInputRef: RefObject<HTMLInputElement | null>
  showReplace: boolean
  onToggleReplace: () => void
  onClose: () => void
}

/**
 * 编辑器搜索替换浮层(中文,参照 VS Code 布局,替代 CodeMirror 默认英文小面板):
 * 程序化驱动 @codemirror/search 的 SearchQuery / findNext / replaceNext / replaceAll;
 * 匹配高亮由容器已挂载的 search() 扩展负责,本组件只负责查询、导航与计数。
 */
const EditorSearchPanel = memo(function EditorSearchPanel({
  view,
  docText,
  searchInputRef,
  showReplace,
  onToggleReplace,
  onClose,
}: EditorSearchPanelProps) {
  const [query, setQuery] = useState('')
  const [replacement, setReplacement] = useState('')
  const [regexp, setRegexp] = useState(false)
  const [caseSensitive, setCaseSensitive] = useState(false)
  const [wholeWord, setWholeWord] = useState(false)
  const [count, setCount] = useState<MatchCount | null>(null)
  const [overflow, setOverflow] = useState(false)

  const buildQuery = useCallback(
    () =>
      new SearchQuery({
        search: query,
        replace: replacement,
        regexp,
        caseSensitive,
        wholeWord,
      }),
    [query, replacement, regexp, caseSensitive, wholeWord],
  )

  // 非法正则(如未闭合的括号):输入框标红,导航/替换命令拒绝执行
  const queryValid = useMemo(() => query === '' || buildQuery().valid, [query, buildQuery])

  // 迭代 cursor 统计匹配数与当前序号(光标前命中数 + 1);上限 5000 防大文档卡顿
  const recount = useCallback((target: EditorView, q: SearchQuery) => {
    if (q.search === '' || !q.valid) {
      setOverflow(false)
      setCount(null)
      return
    }
    let total = 0
    let before = 0
    const head = target.state.selection.main.head
    const iter = q.getCursor(target.state.doc)
    let next = iter.next()
    while (!next.done && total < COUNT_LIMIT) {
      if (next.value.from < head) before += 1
      total += 1
      next = iter.next()
    }
    setOverflow(!next.done)
    setCount(total === 0 ? null : { total, current: Math.min(before + 1, total) })
  }, [])

  // 查询词 / 开关 / 文档变化 → 150ms 防抖后应用查询并重算计数(不进入渲染路径)
  useEffect(() => {
    if (view === null) {
      // 编辑器随未加载 tab 卸载:计数清零,避免展示上一个 tab 的残留
      setCount(null)
      setOverflow(false)
      return
    }
    const timer = window.setTimeout(() => {
      const q = buildQuery()
      view.dispatch({ effects: setSearchQuery.of(q) })
      recount(view, q)
    }, 150)
    return () => window.clearTimeout(timer)
  }, [view, buildQuery, recount, docText])

  // 应用最新查询后执行命令并立即重算(Enter/按钮的即时反馈)
  // 注意必须先判 q.valid:@codemirror/search 的命令对 invalid 查询会调用 openSearchPanel
  // 唤出内置英文面板并用 defaultSearchQuery 覆盖当前查询(searchCommand 包装行为)
  const runCommand = useCallback(
    (command: (v: EditorView) => boolean) => {
      if (view === null || query === '') return
      const q = buildQuery()
      if (!q.valid) return
      view.dispatch({ effects: setSearchQuery.of(q) })
      command(view)
      recount(view, q)
    },
    [view, query, buildQuery, recount],
  )

  const goNext = useCallback(() => runCommand(findNext), [runCommand])
  const goPrev = useCallback(() => runCommand(findPrevious), [runCommand])
  const doReplace = useCallback(() => runCommand(replaceNext), [runCommand])
  const doReplaceAll = useCallback(() => runCommand(replaceAll), [runCommand])

  // Enter = 下一个,Shift+Enter = 上一个
  const handleSearchKeyDown = useCallback(
    (e: KeyboardEvent<HTMLInputElement>) => {
      if (e.key !== 'Enter') return
      e.preventDefault()
      if (e.shiftKey) goPrev()
      else goNext()
    },
    [goNext, goPrev],
  )

  const navDisabled = view === null || query === ''
  const countText =
    query === ''
      ? '-/-'
      : overflow
        ? `${count?.current ?? 1}/${COUNT_LIMIT}+`
        : count === null
          ? '无结果'
          : `${count.current}/${count.total}`

  const chipClass = (on: boolean) =>
    cn(
      'h-7 min-w-7 rounded-md px-1.5 font-mono text-xs transition-colors',
      'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
      on ? 'bg-blue-600 text-white' : 'bg-raised text-slate-500 hover:bg-raised-hover',
    )

  return (
    <div
      data-state="open"
      role="search"
      aria-label="编辑器搜索替换"
      className="lp-pop-panel absolute right-3 top-2 z-20 w-[22rem] max-w-[calc(100%-1.5rem)] rounded-xl bg-surface p-2 shadow-lg"
    >
      {/* 行1:搜索词 + 导航 + 计数 + 展开/收起替换 + 关闭;Esc 由弹窗 Content 的 onEscapeKeyDown 统一接管 */}
      <div className="flex items-center gap-1">
        <input
          ref={searchInputRef}
          className="lp-input h-9 min-w-0 flex-1"
          placeholder="搜索"
          aria-label="搜索内容"
          aria-invalid={query !== '' && !queryValid ? 'true' : undefined}
          spellCheck={false}
          autoFocus
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={handleSearchKeyDown}
          onFocus={(e) => e.currentTarget.select()}
        />
        <IconButton label="上一个(Shift+Enter)" disabled={navDisabled} onClick={goPrev}>
          <ChevronUp className="size-4" />
        </IconButton>
        <IconButton label="下一个(Enter)" disabled={navDisabled} onClick={goNext}>
          <ChevronDown className="size-4" />
        </IconButton>
        <span className="w-16 shrink-0 text-center text-xs tabular-nums text-slate-500">{countText}</span>
        <IconButton
          label={showReplace ? '收起替换(Ctrl/Cmd+H)' : '展开替换(Ctrl/Cmd+H)'}
          onClick={onToggleReplace}
        >
          {showReplace ? <ChevronUp className="size-4" /> : <ChevronDown className="size-4" />}
        </IconButton>
        <IconButton label="关闭搜索" onClick={onClose}>
          <X className="size-4" />
        </IconButton>
      </div>

      {/* 行2:替换词 + 替换 / 全部替换 */}
      {showReplace ? (
        <div className="mt-2 flex items-center gap-1">
          <input
            className="lp-input h-9 min-w-0 flex-1"
            placeholder="替换"
            aria-label="替换为"
            spellCheck={false}
            value={replacement}
            onChange={(e) => setReplacement(e.target.value)}
          />
          <Button size="sm" variant="secondary" disabled={navDisabled} onClick={doReplace}>
            替换
          </Button>
          <Button size="sm" variant="secondary" disabled={navDisabled} onClick={doReplaceAll}>
            全部替换
          </Button>
        </div>
      ) : null}

      {/* 开关行:正则 / 区分大小写 / 全词 */}
      <div className="mt-2 flex items-center gap-1.5">
        <button type="button" className={chipClass(regexp)} aria-pressed={regexp} title="正则表达式" onClick={() => setRegexp((v) => !v)}>
          .*
        </button>
        <button
          type="button"
          className={chipClass(caseSensitive)}
          aria-pressed={caseSensitive}
          title="区分大小写"
          onClick={() => setCaseSensitive((v) => !v)}
        >
          Aa
        </button>
        <button type="button" className={chipClass(wholeWord)} aria-pressed={wholeWord} title="全词匹配" onClick={() => setWholeWord((v) => !v)}>
          {'\\b'}
        </button>
      </div>
    </div>
  )
})

export { EditorSearchPanel }
