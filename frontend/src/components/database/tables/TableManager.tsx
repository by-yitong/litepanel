import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Database,
  Download,
  Eraser,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Table2,
  Terminal,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import {
  memo,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type MouseEvent as ReactMouseEvent,
} from 'react'
import type {
  DbCreateTablePayload,
  DbRowsPage,
  DbTableInfo,
  DbTableQueryPayload,
  DbTableQueryResult,
  DbTableStructure,
  DbTruncateResult,
  DbWriteResult,
} from '../../../api/database'
import { cn, formatBytes } from '../../../lib/format'
import { copyText } from '../../../lib/clipboard'
import { Badge } from '../../ui/Badge'
import { Button, IconButton } from '../../ui/Button'
import { Card, CardHeader } from '../../ui/Card'
import { ConfirmDialog } from '../../ui/ConfirmDialog'
import { Dialog } from '../../ui/Dialog'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Skeleton, SkeletonRows } from '../../ui/Skeleton'
import { Tabs, TabsList, TabsTrigger } from '../../ui/Tabs'
import { useToast } from '../../ui/Toast'
import { CreateTableDialog } from './CreateTableDialog'
import { QueryBuilderDialog } from './QueryBuilderDialog'
import { RowEditorDialog } from './RowEditorDialog'
import { TableStructure } from './TableStructure'

/** 数据页固定每页条数(契约) */
const PAGE_SIZE = 20

// ---------- 适配器接口(冻结;三个 tab 分别以 dbApi / pgApi / sqliteApi 实现) ----------

/** 引擎标识:驱动新建表设计器的类型选项与 SQL 预览形态 */
export type DbTableEngine = 'mysql' | 'pg' | 'sqlite'

export interface DbTableAdapter {
  engine: DbTableEngine
  listTables(): Promise<DbTableInfo[]>
  getStructure(table: string): Promise<DbTableStructure>
  getRows(
    table: string,
    page: number,
    pageSize: number,
    sort?: { column: string; order: 'asc' | 'desc' },
  ): Promise<DbRowsPage>
  /** 条件查询(v0.9.x):SQLite 已实现;MySQL / PG 未接入 —— 方法缺省时「查询」按钮自动隐藏,后续引擎接入即出现 */
  queryTable?(table: string, payload: DbTableQueryPayload): Promise<DbTableQueryResult>
  insertRow(table: string, values: Record<string, unknown>): Promise<DbWriteResult>
  updateRow(table: string, pk: Record<string, unknown>, values: Record<string, unknown>): Promise<DbWriteResult>
  deleteRow(table: string, pk: Record<string, unknown>): Promise<DbWriteResult>
  exportDb(table?: string): Promise<Blob>
  importDb(file: File): Promise<unknown>
  createTable(payload: DbCreateTablePayload): Promise<DbWriteResult>
  dropTable(table: string): Promise<DbWriteResult>
  truncateTable(table: string): Promise<DbTruncateResult>
}

export interface TableManagerProps {
  title: string
  description?: string
  adapter: DbTableAdapter
  onBack: () => void
}

// ---------- 工具 ----------

/** 单元格展示文本(null → NULL,布尔 → true/false);QueryBuilderDialog 等结果表复用 */
export function cellText(value: unknown): string {
  if (value === null) return 'NULL'
  if (typeof value === 'boolean') return value ? 'true' : 'false'
  return String(value)
}

/** 表元信息一行文本:N 行 · 大小(缺失项跳过,可能为空串) */
function tableMeta(table: DbTableInfo): string {
  return [
    table.rows !== null ? `${table.rows} 行` : null,
    table.sizeKB !== null ? formatBytes(table.sizeKB * 1024) : null,
  ]
    .filter(Boolean)
    .join(' · ')
}

/** 从数据行中按主键列名提取定位键;列缺失(不在查询结果中)返回 null */
function buildPk(
  columns: string[],
  row: unknown[],
  primaryKey: string[],
): Record<string, unknown> | null {
  const pk: Record<string, unknown> = {}
  for (const name of primaryKey) {
    const index = columns.indexOf(name)
    if (index < 0 || index >= row.length) return null
    pk[name] = row[index]
  }
  return pk
}

/** Blob 触发浏览器下载(用后即 revoke) */
function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  URL.revokeObjectURL(url)
}

/** 导出文件名:标题去非法字符作基名,空则回退 database */
function exportFilename(title: string, table?: string): string {
  const base = title.replace(/[^\w.-]+/g, '-').replace(/^-+|-+$/g, '') || 'database'
  return table ? `${base}-${table}.sql` : `${base}.sql`
}

// ---------- memo 行组件 ----------

interface DataRowProps {
  row: unknown[]
  /** 表有主键才允许行级编辑 / 删除 */
  canLocate: boolean
  onEdit: (row: unknown[]) => void
  onDelete: (row: unknown[]) => void
}

/** 数据行(memo + 稳定回调;行引用来自 query 缓存,浅比较即可跳过无关重渲染) */
const DataRow = memo(function DataRow({ row, canLocate, onEdit, onDelete }: DataRowProps) {
  const locateHint = canLocate ? undefined : '该表没有主键,无法定位行'
  return (
    <tr>
      {row.map((cell, index) => {
        const text = cellText(cell)
        return (
          <td key={index} className="max-w-64 truncate font-mono text-xs" title={text}>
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
      <td className="whitespace-nowrap text-right">
        <div className="flex justify-end gap-1">
          <Button size="sm" variant="secondary" disabled={!canLocate} title={locateHint} onClick={() => onEdit(row)}>
            <Pencil className="size-3.5" />
            编辑
          </Button>
          <Button size="sm" variant="danger" disabled={!canLocate} title={locateHint} onClick={() => onDelete(row)}>
            <Trash2 className="size-3.5" />
            删除
          </Button>
        </div>
      </td>
    </tr>
  )
})

interface TableListItemProps {
  table: DbTableInfo
  onSelect: (name: string) => void
}

/**
 * 表列表项(memo;附行数 / 大小元信息)。点击打开表操作弹窗;
 * 无行内破坏性操作、无选中态,右侧 ChevronRight 提示可进入。
 */
const TableListItem = memo(function TableListItem({ table, onSelect }: TableListItemProps) {
  const meta = tableMeta(table)
  return (
    <button
      type="button"
      onClick={() => onSelect(table.name)}
      title={table.comment ? `${table.name} — ${table.comment}` : table.name}
      className={cn(
        'group/titem flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-left transition-colors',
        'hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
      )}
    >
      <span className="min-w-0 flex-1">
        <span className="block truncate font-mono text-xs font-medium text-slate-700">{table.name}</span>
        {meta ? <span className="mt-0.5 block text-[10px] text-slate-400">{meta}</span> : null}
      </span>
      <ChevronRight
        className="size-4 shrink-0 text-slate-300 transition-colors group-hover/titem:text-slate-500"
        aria-hidden
      />
    </button>
  )
})

// ---------- SQL 回显条(v0.8.3) ----------

interface SqlEchoBarProps {
  sql: string
  /** 缺省时不渲染关闭按钮(查询弹窗顶部复用时 SQL 条随结果存活,无需手动关闭) */
  onClose?: () => void
}

/**
 * 「执行 SQL」回显条:浅底圆角条,mono 文本单行截断(title 悬浮全文),
 * 点击展开多行、再点收起(划选文本不触发收起,保证可手动复制);
 * 右侧复制(Clipboard API + 2s 已复制回显)+ 关闭(onClose 缺省时不渲染关闭钮,供查询弹窗复用)。
 * memo + 内聚回调;同一时刻仅挂载一处(表弹窗内 / 页面级 / 查询弹窗)。
 */
export const SqlEchoBar = memo(function SqlEchoBar({ sql, onClose }: SqlEchoBarProps) {
  const { toast } = useToast()
  const [copied, setCopied] = useState(false)
  const [expanded, setExpanded] = useState(false)

  const copy = useCallback(async () => {
    try {
      await copyText(sql)
      setCopied(true)
      toast('SQL 已复制', 'success')
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('复制失败,请手动选择复制', 'error')
    }
  }, [sql, toast])

  const toggleExpanded = useCallback((e: ReactMouseEvent<HTMLButtonElement>) => {
    // 展开态下划选文本松开也会派发 click,此时不收起
    const selection = window.getSelection()
    if (selection !== null && !selection.isCollapsed && e.currentTarget.contains(selection.anchorNode)) return
    setExpanded((v) => !v)
  }, [])

  return (
    <div className="flex items-start gap-2 rounded-lg border border-hairline bg-slate-50/60 px-3 py-2">
      <p className="flex shrink-0 items-center gap-1.5 pt-0.5 text-[11px] font-medium text-slate-500">
        <Terminal className="size-3.5 shrink-0 text-blue-600" aria-hidden />
        执行 SQL
      </p>
      <button
        type="button"
        onClick={toggleExpanded}
        title={sql}
        aria-expanded={expanded}
        aria-label={expanded ? '收起 SQL 全文' : '展开查看完整 SQL'}
        className={cn(
          'min-w-0 flex-1 select-text rounded text-left text-slate-700 transition-colors',
          'hover:text-slate-900',
          'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
        )}
      >
        {expanded ? (
          <code className="lp-scroll block max-h-48 overflow-y-auto whitespace-pre-wrap break-all font-mono text-xs leading-relaxed">
            {sql}
          </code>
        ) : (
          <code className="block truncate font-mono text-xs leading-relaxed">{sql}</code>
        )}
      </button>
      <div className="flex shrink-0 items-center gap-0.5">
        <IconButton label={copied ? '已复制' : '复制 SQL'} className="size-6" onClick={() => void copy()}>
          {copied ? (
            <Check className="size-3.5 text-blue-600" aria-hidden />
          ) : (
            <Copy className="size-3.5" aria-hidden />
          )}
        </IconButton>
        {onClose ? (
          <IconButton label="关闭 SQL 回显" className="size-6" onClick={onClose}>
            <X className="size-3.5" aria-hidden />
          </IconButton>
        ) : null}
      </div>
    </div>
  )
})

// ---------- 主组件 ----------

type DataView = 'data' | 'structure'

interface EditorState {
  mode: 'insert' | 'update'
  /** 编辑模式的当前行(与 structure.columns 对齐);新增为 null */
  row: unknown[] | null
}

/**
 * 表级管理层(v0.9,整层替换所在 tab 内容):单卡表列表(搜索 + 新建),
 * 点击表名打开操作弹窗(数据浏览 / 行级增改删 / 结构 / 导出当前表 / 清空 / 删除)。
 * 顶栏保留返回 / 标题 / 导入 / 导出库。三引擎(MySQL / PG / SQLite)经 DbTableAdapter 接入。
 */
export function TableManager({ title, description, adapter, onBack }: TableManagerProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  // 查询键作用域:mount 级唯一(useId),引擎无关且不与 tab 层 qk 冲突;
  // 内部失效统一走 baseKey 前缀,导入后 tables / structure / rows 全部刷新
  const scope = useId()
  const baseKey = useMemo(() => ['db-table-manager', scope] as const, [scope])

  const [search, setSearch] = useState('')
  /** 弹窗打开的表(non null 即开弹窗);关闭 / 表消失时复位为 null */
  const [selectedTable, setSelectedTable] = useState<string | null>(null)
  const [view, setView] = useState<DataView>('data')
  const [page, setPage] = useState(1)
  const [sort, setSort] = useState<{ column: string; order: 'asc' | 'desc' } | null>(null)
  const [editor, setEditor] = useState<EditorState | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<unknown[] | null>(null)
  /** 新建表设计器(v0.8.1) */
  const [createOpen, setCreateOpen] = useState(false)
  /** 条件查询弹窗(v0.9.x;仅 adapter.queryTable 已实现的引擎展示入口) */
  const [queryOpen, setQueryOpen] = useState(false)
  /** 表级操作确认目标:删除 / 清空(仅从弹窗工具条触发) */
  const [tableAction, setTableAction] = useState<{ table: string; kind: 'drop' | 'truncate' } | null>(null)
  /** 最近一次成功写操作的 SQL 回显(v0.8.3;null = 无回显,新操作覆盖,失败不动) */
  const [lastSql, setLastSql] = useState<string | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)

  const tablesQuery = useQuery({
    queryKey: [...baseKey, 'tables'],
    queryFn: () => adapter.listTables(),
  })
  const structureQuery = useQuery({
    queryKey: [...baseKey, 'structure', selectedTable],
    queryFn: () => adapter.getStructure(selectedTable as string),
    enabled: selectedTable !== null,
  })
  const rowsQuery = useQuery({
    queryKey: [...baseKey, 'rows', selectedTable, page, sort?.column ?? null, sort?.order ?? null],
    queryFn: () => adapter.getRows(selectedTable as string, page, PAGE_SIZE, sort ?? undefined),
    enabled: selectedTable !== null,
  })

  const tables = tablesQuery.data ?? null
  const structure = structureQuery.data ?? null
  const rowsPage = rowsQuery.data ?? null
  const primaryKey = structure?.primaryKey ?? []
  const canLocateRow = primaryKey.length > 0
  const total = rowsPage?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  // 删除末页最后一行等导致页超界 → 自动回退
  useEffect(() => {
    if (!rowsPage) return
    const bounded = Math.max(1, Math.ceil(rowsPage.total / PAGE_SIZE))
    if (page > bounded) setPage(bounded)
  }, [rowsPage, page])

  // 导入 / 刷新后选中表已不存在(如被 DROP)→ 复位(弹窗随之关闭)
  useEffect(() => {
    if (!tables || selectedTable === null) return
    if (!tables.some((t) => t.name === selectedTable)) {
      setSelectedTable(null)
      setSort(null)
      setPage(1)
      setQueryOpen(false)
    }
  }, [tables, selectedTable])

  const invalidateAll = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: baseKey })
  }, [queryClient, baseKey])

  // ---------- 写操作(全部 toast 成败) ----------

  const insertMutation = useMutation({
    mutationFn: (input: { table: string; values: Record<string, unknown> }) =>
      adapter.insertRow(input.table, input.values),
    onSuccess: (result) => {
      setEditor(null)
      if (result.sql) setLastSql(result.sql)
      invalidateAll()
      toast('已新增 1 行', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '新增失败', 'error'),
  })

  const updateMutation = useMutation({
    mutationFn: (input: { table: string; pk: Record<string, unknown>; values: Record<string, unknown> }) =>
      adapter.updateRow(input.table, input.pk, input.values),
    onSuccess: (result) => {
      setEditor(null)
      if (result.sql) setLastSql(result.sql)
      invalidateAll()
      toast('修改已保存', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败', 'error'),
  })

  const deleteMutation = useMutation({
    mutationFn: (input: { table: string; pk: Record<string, unknown> }) => adapter.deleteRow(input.table, input.pk),
    onSuccess: (result) => {
      setDeleteTarget(null)
      if (result.sql) setLastSql(result.sql)
      invalidateAll()
      toast('已删除 1 行', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const exportMutation = useMutation({
    mutationFn: (table: string | undefined) => adapter.exportDb(table),
    onSuccess: (blob, table) => {
      downloadBlob(blob, exportFilename(title, table))
      toast('导出成功,已开始下载', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '导出失败', 'error'),
  })

  const importMutation = useMutation({
    mutationFn: (file: File) => adapter.importDb(file),
    onSuccess: (result) => {
      invalidateAll()
      const message = (result as { message?: string } | null)?.message
      toast(message || '导入成功', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '导入失败', 'error'),
  })

  const createTableMutation = useMutation({
    mutationFn: (payload: DbCreateTablePayload) => adapter.createTable(payload),
    onSuccess: (result, payload) => {
      setCreateOpen(false)
      if (result.sql) setLastSql(result.sql)
      // 打开新表操作弹窗并失效列表 / 结构 / 数据(前缀级联)
      selectTable(payload.name)
      invalidateAll()
      toast(`表 ${payload.name} 已创建`, 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '创建表失败', 'error'),
  })

  const dropTableMutation = useMutation({
    mutationFn: (table: string) => adapter.dropTable(table),
    onSuccess: (result, table) => {
      setTableAction(null)
      if (result.sql) setLastSql(result.sql)
      // 删除的是当前打开的表 → 关闭弹窗并复位(回显条随 state 留存,落回页面级位置)
      if (selectedTable === table) {
        setSelectedTable(null)
        setSort(null)
        setPage(1)
      }
      invalidateAll()
      toast(`表 ${table} 已删除`, 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除表失败', 'error'),
  })

  const truncateTableMutation = useMutation({
    mutationFn: (table: string) => adapter.truncateTable(table),
    onSuccess: (result, table) => {
      setTableAction(null)
      if (result.sql) setLastSql(result.sql)
      invalidateAll()
      toast(result.message || `表 ${table} 已清空`, 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '清空表失败', 'error'),
  })

  // ---------- 回调(稳定引用,喂给 memo 行组件) ----------

  const selectTable = useCallback((name: string) => {
    setSelectedTable(name)
    setPage(1)
    setSort(null)
    setView('data')
    setQueryOpen(false)
  }, [])

  /** 关闭 SQL 回显条 */
  const closeSqlEcho = useCallback(() => setLastSql(null), [])

  const closeTableDialog = useCallback(() => {
    setSelectedTable(null)
    setSort(null)
    setPage(1)
    setQueryOpen(false)
  }, [])

  const toggleSort = useCallback((column: string) => {
    setSort((prev) =>
      prev && prev.column === column
        ? { column, order: prev.order === 'asc' ? 'desc' : 'asc' }
        : { column, order: 'asc' },
    )
  }, [])

  const prevPage = useCallback(() => setPage((p) => Math.max(1, p - 1)), [])
  const nextPage = useCallback(() => setPage((p) => p + 1), [])

  const openInsert = useCallback(() => setEditor({ mode: 'insert', row: null }), [])
  const openUpdate = useCallback((row: unknown[]) => setEditor({ mode: 'update', row }), [])
  const closeEditor = useCallback(() => setEditor(null), [])
  const openDelete = useCallback((row: unknown[]) => setDeleteTarget(row), [])
  const closeDelete = useCallback(() => setDeleteTarget(null), [])

  const openCreate = useCallback(() => setCreateOpen(true), [])
  const closeCreate = useCallback(() => setCreateOpen(false), [])
  const openQuery = useCallback(() => setQueryOpen(true), [])
  const closeQuery = useCallback(() => setQueryOpen(false), [])
  /** 条件查询执行器:绑定当前打开的表(adapter.queryTable 已接入 MySQL/PG/SQLite) */
  const executeTableQuery = useCallback(
    (payload: DbTableQueryPayload): Promise<DbTableQueryResult> => {
      const queryTable = adapter.queryTable
      if (!queryTable || selectedTable === null) return Promise.reject(new Error('当前引擎不支持条件查询'))
      return queryTable.call(adapter, selectedTable, payload)
    },
    [adapter, selectedTable],
  )
  const submitCreate = useCallback(
    (payload: DbCreateTablePayload) => createTableMutation.mutate(payload),
    [createTableMutation],
  )
  const openDropTable = useCallback((table: string) => setTableAction({ table, kind: 'drop' }), [])
  const openTruncateTable = useCallback((table: string) => setTableAction({ table, kind: 'truncate' }), [])
  const closeTableAction = useCallback(() => setTableAction(null), [])
  const confirmTableAction = useCallback(() => {
    if (!tableAction) return
    if (tableAction.kind === 'drop') dropTableMutation.mutate(tableAction.table)
    else truncateTableMutation.mutate(tableAction.table)
  }, [tableAction, dropTableMutation, truncateTableMutation])

  const submitEditor = useCallback(
    (values: Record<string, unknown>) => {
      if (!selectedTable) return
      if (editor?.mode === 'update' && editor.row && rowsPage) {
        const pk = buildPk(rowsPage.columns, editor.row, primaryKey)
        if (!pk) {
          toast('无法定位该行:主键列不在查询结果中', 'error')
          return
        }
        updateMutation.mutate({ table: selectedTable, pk, values })
        return
      }
      insertMutation.mutate({ table: selectedTable, values })
    },
    [selectedTable, editor, rowsPage, primaryKey, updateMutation, insertMutation, toast],
  )

  const confirmDelete = useCallback(() => {
    if (!selectedTable || !deleteTarget || !rowsPage) return
    const pk = buildPk(rowsPage.columns, deleteTarget, primaryKey)
    if (!pk) {
      toast('无法定位该行:主键列不在查询结果中', 'error')
      return
    }
    deleteMutation.mutate({ table: selectedTable, pk })
  }, [selectedTable, deleteTarget, rowsPage, primaryKey, deleteMutation, toast])

  const triggerImport = useCallback(() => fileInputRef.current?.click(), [])
  const handleFileChange = useCallback(
    (e: ChangeEvent<HTMLInputElement>) => {
      const file = e.target.files?.[0]
      // 复位 value,便于再次选择同一文件
      e.target.value = ''
      if (!file) return
      if (!file.name.toLowerCase().endsWith('.sql')) {
        toast('仅支持导入 .sql 文件', 'error')
        return
      }
      importMutation.mutate(file)
    },
    [importMutation, toast],
  )

  const switchView = useCallback((v: string) => setView(v === 'structure' ? 'structure' : 'data'), [])
  const refreshRows = useCallback(() => void rowsQuery.refetch(), [rowsQuery])
  /** 弹窗工具条「刷新」按当前视图生效:数据视图刷行,结构视图刷表结构 */
  const refreshCurrent = useCallback(() => {
    if (view === 'structure') void structureQuery.refetch()
    else void rowsQuery.refetch()
  }, [view, rowsQuery, structureQuery])

  const filteredTables = useMemo(() => {
    if (!tables) return []
    const keyword = search.trim().toLowerCase()
    if (!keyword) return tables
    return tables.filter((t) => t.name.toLowerCase().includes(keyword))
  }, [tables, search])

  // 弹窗工具条按钮进行中的表操作(派生布尔;ConfirmDialog 确认按钮同样转圈)
  const droppingTable =
    dropTableMutation.isPending && tableAction?.kind === 'drop' ? tableAction.table : null
  const truncatingTable =
    truncateTableMutation.isPending && tableAction?.kind === 'truncate' ? tableAction.table : null
  const tableActionPending = droppingTable !== null || truncatingTable !== null

  const deletePkText =
    deleteTarget && rowsPage
      ? Object.entries(buildPk(rowsPage.columns, deleteTarget, primaryKey) ?? {})
          .map(([k, v]) => `${k}=${cellText(v)}`)
          .join(' · ')
      : ''

  /** 弹窗打开表的元信息(行数 · 大小),用于 description 与工具条 */
  const selectedInfo = useMemo(
    () => (tables && selectedTable ? (tables.find((t) => t.name === selectedTable) ?? null) : null),
    [tables, selectedTable],
  )
  const selectedMeta = selectedInfo ? tableMeta(selectedInfo) : ''

  const editorReady = selectedTable !== null && structure !== null
  const insertTitle = !editorReady
    ? '表结构未就绪,暂不能新增行'
    : view !== 'data'
      ? '切到「数据」视图后可新增行'
      : undefined
  const insertDisabled = !editorReady || view !== 'data'

  const errorMessage = (err: unknown, fallback: string) =>
    err instanceof Error ? err.message : fallback

  return (
    <div className="space-y-4">
      {/* 顶栏:返回 + 标题 + 导入 / 导出库(导出当前表已移入表操作弹窗) */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <Button size="sm" variant="ghost" onClick={onBack}>
            <ArrowLeft className="size-3.5" />
            返回
          </Button>
          <div className="min-w-0">
            <h2 className="truncate text-lg font-semibold tracking-tight text-slate-900">{title}</h2>
            {description ? <p className="truncate text-xs text-slate-500">{description}</p> : null}
          </div>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <input
            ref={fileInputRef}
            type="file"
            accept=".sql"
            className="hidden"
            aria-label="选择要导入的 .sql 文件"
            onChange={handleFileChange}
          />
          <Button size="sm" variant="secondary" loading={importMutation.isPending} onClick={triggerImport}>
            <Upload className="size-3.5" />
            导入
          </Button>
          <Button
            size="sm"
            variant="secondary"
            loading={exportMutation.isPending}
            onClick={() => exportMutation.mutate(undefined)}
          >
            <Download className="size-3.5" />
            导出库
          </Button>
        </div>
      </div>

      {/* SQL 回显条(页面级锚点):表弹窗关闭时落回此处(如删表成功关弹窗后) */}
      {selectedTable === null && lastSql !== null ? (
        <SqlEchoBar sql={lastSql} onClose={closeSqlEcho} />
      ) : null}

      {/* 表列表单卡:搜索 + 新建 + 全宽列表;点击表打开操作弹窗 */}
      <Card>
        <CardHeader
          title="数据表"
          description={tables ? `共 ${tables.length} 张` : undefined}
          actions={
            <>
              <div className="relative w-44 sm:w-56">
                <Search
                  className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-slate-400"
                  aria-hidden
                />
                <input
                  className="lp-input py-1.5 pl-8 text-xs"
                  placeholder="搜索表名"
                  value={search}
                  spellCheck={false}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </div>
              <Button size="sm" variant="primary" onClick={openCreate}>
                <Plus className="size-3.5" />
                新建表
              </Button>
            </>
          }
        />
        <div className="space-y-1 p-2">
          {tablesQuery.isPending ? (
            <div className="space-y-2 p-1">
              {Array.from({ length: 6 }, (_, i) => (
                <Skeleton key={i} className="h-11 w-full" />
              ))}
            </div>
          ) : tablesQuery.isError ? (
            <ErrorState
              message={`数据表列表加载失败:${errorMessage(tablesQuery.error, '未知错误')}`}
              onRetry={() => void tablesQuery.refetch()}
            />
          ) : filteredTables.length === 0 ? (
            search.trim() ? (
              <p className="px-3 py-6 text-center text-xs text-slate-400">没有匹配「{search.trim()}」的表</p>
            ) : (
              <EmptyState
                icon={Table2}
                title="暂无数据表"
                description="点击上方「新建表」创建,或导入 .sql"
              />
            )
          ) : (
            filteredTables.map((table) => (
              <TableListItem key={table.name} table={table} onSelect={selectTable} />
            ))
          )}
        </div>
      </Card>

      {/* 表操作弹窗:数据 / 结构视图 + 行级增改删 + 导出当前表 / 清空 / 删除 */}
      <Dialog
        open={selectedTable !== null}
        onClose={closeTableDialog}
        title={selectedTable ? <span className="font-mono">{selectedTable}</span> : ''}
        description={selectedMeta || undefined}
        widthClassName="max-w-6xl"
      >
        <div className="space-y-3">
          {/* SQL 回显条(弹窗锚点):置于工具条之上,数据 / 结构视图均可见 */}
          {lastSql !== null ? <SqlEchoBar sql={lastSql} onClose={closeSqlEcho} /> : null}

          {/* 工具条:视图 Tabs + 表级操作(flex-wrap 保证窄屏换行) */}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Tabs value={view} onValueChange={switchView}>
              <TabsList aria-label="表视图">
                <TabsTrigger value="data">数据</TabsTrigger>
                <TabsTrigger value="structure">结构</TabsTrigger>
              </TabsList>
            </Tabs>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                size="sm"
                variant="primary"
                disabled={insertDisabled}
                title={insertTitle}
                onClick={openInsert}
              >
                <Plus className="size-3.5" />
                新增行
              </Button>
              {adapter.queryTable ? (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={structure === null}
                  title={structure === null ? '表结构未就绪,暂不能查询' : undefined}
                  onClick={openQuery}
                >
                  <Search className="size-3.5" />
                  查询
                </Button>
              ) : null}
              <Button size="sm" variant="secondary" onClick={refreshCurrent}>
                <RefreshCw className="size-3.5" />
                刷新
              </Button>
              <Button
                size="sm"
                variant="secondary"
                loading={exportMutation.isPending}
                disabled={selectedTable === null}
                onClick={() => selectedTable && exportMutation.mutate(selectedTable)}
              >
                <Download className="size-3.5" />
                导出当前表
              </Button>
              <Button
                size="sm"
                variant="danger"
                loading={selectedTable !== null && truncatingTable === selectedTable}
                disabled={tableActionPending || selectedTable === null}
                onClick={() => selectedTable && openTruncateTable(selectedTable)}
              >
                <Eraser className="size-3.5" />
                清空
              </Button>
              <Button
                size="sm"
                variant="danger"
                loading={selectedTable !== null && droppingTable === selectedTable}
                disabled={tableActionPending || selectedTable === null}
                onClick={() => selectedTable && openDropTable(selectedTable)}
              >
                <Trash2 className="size-3.5" />
                删除表
              </Button>
            </div>
          </div>

          {view === 'data' ? (
            <>
              {rowsQuery.isPending ? (
                <SkeletonRows rows={6} />
              ) : rowsQuery.isError ? (
                <ErrorState
                  message={`数据加载失败:${errorMessage(rowsQuery.error, '未知错误')}`}
                  onRetry={refreshRows}
                />
              ) : !rowsPage || rowsPage.rows.length === 0 ? (
                <EmptyState
                  icon={Database}
                  title="暂无数据"
                  description="该表还没有数据,点击上方「新增行」插入第一条"
                />
              ) : (
                <div className="lp-scroll overflow-x-auto">
                  <table className="lp-table">
                    <thead>
                      <tr>
                        {rowsPage.columns.map((column) => (
                          <th key={column}>
                            <button
                              type="button"
                              onClick={() => toggleSort(column)}
                              title="点击按此列排序"
                              className="inline-flex items-center gap-1.5 rounded font-mono text-xs transition-colors hover:text-slate-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
                            >
                              {column}
                              {primaryKey.includes(column) ? <Badge tone="blue">PK</Badge> : null}
                              {sort?.column === column ? (
                                sort.order === 'asc' ? (
                                  <ArrowUp className="size-3" aria-label="升序" />
                                ) : (
                                  <ArrowDown className="size-3" aria-label="降序" />
                                )
                              ) : null}
                            </button>
                          </th>
                        ))}
                        <th className="text-right">操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {rowsPage.rows.map((row, index) => (
                        <DataRow
                          key={index}
                          row={row}
                          canLocate={canLocateRow}
                          onEdit={openUpdate}
                          onDelete={openDelete}
                        />
                      ))}
                    </tbody>
                  </table>
                </div>
              )}

              {/* 分页栏:内容流末尾 */}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-xs text-slate-500">
                  共 {total} 条 · 第 {page} / {totalPages} 页
                </p>
                <div className="flex items-center gap-1">
                  <Button size="sm" variant="secondary" disabled={page <= 1} onClick={prevPage}>
                    <ChevronLeft className="size-3.5" />
                    上一页
                  </Button>
                  <Button size="sm" variant="secondary" disabled={page >= totalPages} onClick={nextPage}>
                    下一页
                    <ChevronRight className="size-3.5" />
                  </Button>
                </div>
              </div>
            </>
          ) : structureQuery.isPending ? (
            <SkeletonRows rows={6} />
          ) : structureQuery.isError ? (
            <ErrorState
              message={`表结构加载失败:${errorMessage(structureQuery.error, '未知错误')}`}
              onRetry={() => void structureQuery.refetch()}
            />
          ) : structure ? (
            /* 抵消弹窗内容区内边距,与数据视图表格左右对齐 */
            <div className="-mx-5 -mb-4">
              <TableStructure structure={structure} />
            </div>
          ) : null}
        </div>
      </Dialog>

      {editor && structure && selectedTable ? (
        <RowEditorDialog
          table={selectedTable}
          structure={structure}
          row={editor.row}
          loading={insertMutation.isPending || updateMutation.isPending}
          onSubmit={submitEditor}
          onClose={closeEditor}
        />
      ) : null}

      {queryOpen && structure && selectedTable !== null && adapter.queryTable ? (
        <QueryBuilderDialog
          table={selectedTable}
          structure={structure}
          execute={executeTableQuery}
          onClose={closeQuery}
        />
      ) : null}

      {createOpen ? (
        <CreateTableDialog
          engine={adapter.engine}
          loading={createTableMutation.isPending}
          onSubmit={submitCreate}
          onClose={closeCreate}
        />
      ) : null}

      <ConfirmDialog
        open={tableAction !== null}
        title={
          tableAction?.kind === 'drop' ? `删除表 ${tableAction.table}` : `清空表 ${tableAction?.table ?? ''}`
        }
        description={
          tableAction?.kind === 'drop'
            ? '将执行 DROP TABLE,表结构与数据全部毁损,不可恢复。'
            : '将清空该表全部数据,表结构保留。'
        }
        confirmText={tableAction?.kind === 'drop' ? '确认删除' : '确认清空'}
        danger
        loading={dropTableMutation.isPending || truncateTableMutation.isPending}
        onConfirm={confirmTableAction}
        onClose={closeTableAction}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        title={`删除 ${selectedTable ?? ''} 中的行`}
        description={`将删除该行数据${deletePkText ? `(主键 ${deletePkText})` : ''},操作不可恢复。`}
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={confirmDelete}
        onClose={closeDelete}
      />
    </div>
  )
}
