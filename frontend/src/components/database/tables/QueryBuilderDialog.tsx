import { ChevronLeft, ChevronRight, Eraser, Search, Terminal } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import type {
  DbQueryCondition,
  DbQueryOperator,
  DbTableQueryPayload,
  DbTableQueryResult,
  DbTableStructure,
} from '../../../api/database'
import { Badge } from '../../ui/Badge'
import { Button } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { EmptyState } from '../../ui/EmptyState'
import { Select } from '../../ui/Select'
import { useToast } from '../../ui/Toast'
import { cellText, SqlEchoBar } from './TableManager'

/** 查询每页条数(与 TableManager 数据浏览一致,由后端分页) */
const QUERY_PAGE_SIZE = 20

/** 单列条件状态 */
interface ConditionState {
  operator: DbQueryOperator
  value: string
}

/** 操作符选项(值 = 契约枚举,顺序即展示顺序) */
const OPERATOR_OPTIONS: Array<{ value: DbQueryOperator; label: string }> = [
  { value: 'eq', label: '=' },
  { value: 'ne', label: '≠' },
  { value: 'gt', label: '>' },
  { value: 'ge', label: '≥' },
  { value: 'lt', label: '<' },
  { value: 'le', label: '≤' },
  { value: 'like', label: 'LIKE(自写通配符)' },
  { value: 'contains', label: '包含' },
  { value: 'startsWith', label: '开头为' },
  { value: 'endsWith', label: '结尾为' },
  { value: 'in', label: 'IN(逗号分隔)' },
  { value: 'null', label: 'IS NULL' },
  { value: 'notNull', label: 'IS NOT NULL' },
]

/** 值输入按操作符的占位提示(null / notNull 无值语义) */
const VALUE_PLACEHOLDER: Record<DbQueryOperator, string> = {
  eq: '值',
  ne: '值',
  gt: '值',
  ge: '值',
  lt: '值',
  le: '值',
  like: '%abc%',
  contains: '包含的文本',
  startsWith: '开头文本',
  endsWith: '结尾文本',
  in: 'a,b,c',
  null: '无需填值',
  notNull: '无需填值',
}

function isNoValueOperator(operator: DbQueryOperator): boolean {
  return operator === 'null' || operator === 'notNull'
}

/** 初始条件表:全列 '=' + 空值(打开弹窗 / 清空条件共用同一初态) */
function makeInitialConditions(columns: DbTableStructure['columns']): Record<string, ConditionState> {
  const initial: Record<string, ConditionState> = {}
  for (const col of columns) {
    initial[col.name] = { operator: 'eq', value: '' }
  }
  return initial
}

/** 收集有效条件:按结构列序排列;null / notNull 无值保留,其余 value 为空串(含纯空白)直接过滤,不发噪音 */
function collectConditions(
  columns: DbTableStructure['columns'],
  states: Record<string, ConditionState>,
): DbQueryCondition[] {
  const list: DbQueryCondition[] = []
  for (const col of columns) {
    const state = states[col.name]
    if (!state) continue
    if (isNoValueOperator(state.operator)) {
      list.push({ column: col.name, operator: state.operator, value: '' })
    } else if (state.value.trim() !== '') {
      list.push({ column: col.name, operator: state.operator, value: state.value.trim() })
    }
  }
  return list
}

export interface QueryBuilderDialogProps {
  table: string
  structure: DbTableStructure
  /** 执行查询(由管理层绑定当前表);结果与弹窗生命周期一致,不入全局缓存 */
  execute: (payload: DbTableQueryPayload) => Promise<DbTableQueryResult>
  onClose: () => void
}

/**
 * 条件查询弹窗(phpMyAdmin 搜索式,v0.9.x;仅 SQLite 接入):
 * 逐列选操作符填值 → 查询,顶部 SQL 条展示可复制的实际执行语句,下方分页只读结果。
 * 提交用 useState loading + async 直调、不走 react-query:结果由弹窗生命周期持有,
 * 关闭即弃,进全局缓存反而会留过期快照;翻页以上次提交的条件 page±1 重新 execute。
 */
export function QueryBuilderDialog({ table, structure, execute, onClose }: QueryBuilderDialogProps) {
  const { toast } = useToast()

  const [conditions, setConditions] = useState<Record<string, ConditionState>>(() =>
    makeInitialConditions(structure.columns),
  )
  const [result, setResult] = useState<DbTableQueryResult | null>(null)
  /** 上次成功查询提交的条件(翻页沿用,避免用户查询后改了输入导致翻页条件漂移) */
  const [submitted, setSubmitted] = useState<DbQueryCondition[] | null>(null)
  const [page, setPage] = useState(1)
  const [loading, setLoading] = useState(false)

  const pkNames = useMemo(() => new Set(structure.primaryKey), [structure.primaryKey])
  const totalPages = result ? Math.max(1, Math.ceil(result.total / result.pageSize)) : 1

  const setOperator = useCallback((column: string, operator: DbQueryOperator) => {
    setConditions((prev) => {
      const next = { ...prev[column], operator }
      // 切到无值操作符时清空已填内容,避免残留值被后端跳过造成误解
      if (isNoValueOperator(operator)) next.value = ''
      return { ...prev, [column]: next }
    })
  }, [])

  const setValue = useCallback((column: string, value: string) => {
    setConditions((prev) => ({ ...prev, [column]: { ...prev[column], value } }))
  }, [])

  const runQuery = useCallback(
    async (payloadConditions: DbQueryCondition[], targetPage: number) => {
      setLoading(true)
      try {
        const res = await execute({
          conditions: payloadConditions,
          page: targetPage,
          pageSize: QUERY_PAGE_SIZE,
        })
        setResult(res)
        setSubmitted(payloadConditions)
        setPage(res.page)
      } catch (err) {
        toast(`查询失败:${err instanceof Error ? err.message : '未知错误'}`, 'error')
      } finally {
        setLoading(false)
      }
    },
    [execute, toast],
  )

  const submitQuery = useCallback(() => {
    void runQuery(collectConditions(structure.columns, conditions), 1)
  }, [runQuery, structure, conditions])

  const prevPage = useCallback(() => {
    if (submitted) void runQuery(submitted, page - 1)
  }, [runQuery, submitted, page])

  const nextPage = useCallback(() => {
    if (submitted) void runQuery(submitted, page + 1)
  }, [runQuery, submitted, page])

  /** 清空条件:复位条件 / SQL 条 / 结果与页码 */
  const resetConditions = useCallback(() => {
    setConditions(makeInitialConditions(structure.columns))
    setResult(null)
    setSubmitted(null)
    setPage(1)
  }, [structure])

  return (
    <Dialog
      open
      title={<span className="font-mono">{table}</span>}
      description="按字段条件查询"
      onClose={onClose}
      widthClassName="max-w-4xl"
    >
      <div className="space-y-3">
        {/* SQL 展示条:复用表弹窗回显条(无关闭钮),查询前为占位提示 */}
        {result ? (
          <SqlEchoBar sql={result.sql} />
        ) : (
          <div className="flex items-start gap-2 rounded-lg border border-hairline bg-slate-50/60 px-3 py-2">
            <p className="flex shrink-0 items-center gap-1.5 pt-0.5 text-[11px] font-medium text-slate-500">
              <Terminal className="size-3.5 shrink-0 text-blue-600" aria-hidden />
              执行 SQL
            </p>
            <p className="min-w-0 flex-1 text-xs leading-relaxed text-slate-400">
              设置条件后点击查询,SQL 将显示在这里
            </p>
          </div>
        )}

        {/* 条件区:每列一行(列名+类型 / 操作符 / 值),窄屏逐项堆叠 */}
        {structure.columns.length === 0 ? (
          <p className="text-xs text-slate-400">未获取到表结构,无法设置条件</p>
        ) : (
          <div className="lp-scroll max-h-72 space-y-1.5 overflow-y-auto rounded-lg border border-hairline p-2">
            {structure.columns.map((col) => {
              const state = conditions[col.name] ?? { operator: 'eq' as DbQueryOperator, value: '' }
              const noValue = isNoValueOperator(state.operator)
              return (
                <div
                  key={col.name}
                  className="grid items-center gap-1.5 sm:grid-cols-[minmax(0,1fr)_8.5rem_minmax(0,1.3fr)] sm:gap-2"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5">
                      <span className="truncate font-mono text-xs font-medium text-slate-700" title={col.name}>
                        {col.name}
                      </span>
                      {pkNames.has(col.name) ? <Badge tone="blue">PK</Badge> : null}
                    </div>
                    <span className="block truncate text-[10px] text-slate-400" title={col.type}>
                      {col.type}
                    </span>
                  </div>
                  <Select
                    value={state.operator}
                    onChange={(v) => setOperator(col.name, v as DbQueryOperator)}
                    ariaLabel={`${col.name} 操作符`}
                    className="py-1.5 text-xs"
                  >
                    {OPERATOR_OPTIONS.map((op) => (
                      <option key={op.value} value={op.value}>
                        {op.label}
                      </option>
                    ))}
                  </Select>
                  <input
                    className="lp-input py-1.5 text-xs"
                    value={state.value}
                    disabled={noValue}
                    placeholder={VALUE_PLACEHOLDER[state.operator]}
                    aria-label={`${col.name} 条件值`}
                    spellCheck={false}
                    onChange={(e) => setValue(col.name, e.target.value)}
                  />
                </div>
              )
            })}
          </div>
        )}

        {/* 操作行:清空条件 + 查询 */}
        <div className="flex items-center justify-end gap-2">
          <Button size="sm" variant="secondary" disabled={loading} onClick={resetConditions}>
            <Eraser className="size-3.5" />
            清空条件
          </Button>
          <Button size="sm" variant="primary" loading={loading} onClick={submitQuery}>
            <Search className="size-3.5" />
            查询
          </Button>
        </div>

        {/* 结果区:汇总 + 分页 + 只读表格(行数超 20 由后端分页,前端不截断) */}
        {result ? (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="text-xs text-slate-500">
                共 {result.total} 条 · 第 {page} / {totalPages} 页
              </p>
              <div className="flex items-center gap-1">
                <Button size="sm" variant="secondary" disabled={loading || page <= 1} onClick={prevPage}>
                  <ChevronLeft className="size-3.5" />
                  上一页
                </Button>
                <Button size="sm" variant="secondary" disabled={loading || page >= totalPages} onClick={nextPage}>
                  下一页
                  <ChevronRight className="size-3.5" />
                </Button>
              </div>
            </div>
            {result.rows.length === 0 ? (
              <EmptyState icon={Search} title="没有匹配条件的数据" />
            ) : (
              <div className="lp-scroll overflow-x-auto">
                <table className="lp-table">
                  <thead>
                    <tr>
                      {result.columns.map((column) => (
                        <th key={column}>
                          <span className="font-mono text-xs">{column}</span>
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {result.rows.map((row, rowIndex) => (
                      <tr key={rowIndex}>
                        {row.map((cell, cellIndex) => {
                          const text = cellText(cell)
                          return (
                            <td key={cellIndex} className="max-w-64 truncate font-mono text-xs" title={text}>
                              {cell === null ? (
                                <span className="italic text-slate-400">NULL</span>
                              ) : text === '' ? (
                                '\u00a0'
                              ) : (
                                text
                              )}
                            </td>
                          )
                        })}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </>
        ) : null}
      </div>
    </Dialog>
  )
}
