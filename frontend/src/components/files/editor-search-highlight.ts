/**
 * 编辑器搜索匹配高亮(不依赖 @codemirror/search 内置面板)。
 * 内置 searchHighlighter 仅在 panel 打开时渲染(dist/index.js:819 `if (!panel || ...) return`),
 * 自定义中文面板只 dispatch setSearchQuery、panel 恒 null → 自建 StateField 镜像查询 +
 * ViewPlugin 按可视范围生成 Decoration.mark,样式用 blue 淡底两主题通用。
 */
import { SearchQuery, setSearchQuery } from '@codemirror/search'
import {
  Decoration,
  EditorView,
  RangeSetBuilder,
  StateField,
  ViewPlugin,
  type DecorationSet,
  type Extension,
  type ViewUpdate,
} from '@uiw/react-codemirror'

/** 单可视范围迭代上限沿用搜索计数的 5000(总量同样封顶,防大文档卡顿) */
const DECORATION_LIMIT = 5000

/** 镜像最新查询:setSearchQuery effect 驱动,与内置面板是否打开无关 */
const currentQueryField = StateField.define<SearchQuery>({
  create: () => new SearchQuery({ search: '' }),
  update(value, tr) {
    for (const effect of tr.effects) {
      if (effect.is(setSearchQuery)) return effect.value
    }
    return value
  },
})

const matchMark = Decoration.mark({ class: 'cm-searchMatch' })

function buildMatchDecorations(view: EditorView, query: SearchQuery): DecorationSet {
  if (query.search === '' || !query.valid) return Decoration.none
  const builder = new RangeSetBuilder<Decoration>()
  let total = 0
  for (const { from, to } of view.visibleRanges) {
    const iter = query.getCursor(view.state.doc, from, to)
    let next = iter.next()
    while (!next.done && total < DECORATION_LIMIT) {
      const { from: mf, to: mt } = next.value
      // RangeSetBuilder 要求有序不重叠:visibleRanges 天然有序;跳过零宽匹配(如 a*)
      if (mt > mf) {
        builder.add(mf, mt, matchMark)
        total += 1
      }
      next = iter.next()
    }
  }
  return builder.finish()
}

/**
 * 搜索匹配高亮扩展(模块级单例,挂进编辑器 extensions,不随输入重建)。
 * 重建时机:文档变化 / 可视区滚动 / 查询字段变化。
 */
export const searchMatchHighlight: Extension = [
  currentQueryField,
  EditorView.theme({
    '.cm-searchMatch': { backgroundColor: 'color-mix(in oklab, var(--color-blue-500) 25%, transparent)' },
  }),
  ViewPlugin.fromClass(
    class {
      decorations: DecorationSet
      constructor(view: EditorView) {
        this.decorations = buildMatchDecorations(view, view.state.field(currentQueryField))
      }
      update(update: ViewUpdate) {
        const before = update.startState.field(currentQueryField)
        const after = update.state.field(currentQueryField)
        if (update.docChanged || update.viewportChanged || before !== after) {
          this.decorations = buildMatchDecorations(update.view, after)
        }
      }
    },
    { decorations: (v) => v.decorations },
  ),
]
