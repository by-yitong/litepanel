import { Plus, Trash2 } from 'lucide-react'
import { memo, useCallback, useMemo, useRef, useState } from 'react'
import type { DbCreateTablePayload } from '../../../api/database'
import { cn } from '../../../lib/format'
import { Button } from '../../ui/Button'
import { Checkbox } from '../../ui/Checkbox'
import { Dialog } from '../../ui/Dialog'
import { FormError, TextField } from '../../ui/Field'
import { Select } from '../../ui/Select'
import type { DbTableEngine } from './TableManager'

// ---------- 冻结契约:类型选项表(设计器下拉) ----------

const TYPE_OPTIONS: Record<DbTableEngine, readonly string[]> = {
  mysql: [
    'TINYINT', 'SMALLINT', 'INT', 'BIGINT', 'DECIMAL', 'FLOAT', 'DOUBLE',
    'CHAR', 'VARCHAR', 'TEXT', 'DATE', 'DATETIME', 'TIMESTAMP', 'TIME', 'BLOB', 'JSON', 'BOOLEAN',
  ],
  pg: [
    'SMALLINT', 'INTEGER', 'BIGINT', 'DECIMAL', 'NUMERIC', 'REAL', 'DOUBLE PRECISION',
    'CHAR', 'VARCHAR', 'TEXT', 'DATE', 'TIME', 'TIMESTAMP', 'TIMESTAMPTZ',
    'BOOLEAN', 'JSON', 'JSONB', 'BYTEA', 'SERIAL', 'BIGSERIAL',
  ],
  sqlite: ['INTEGER', 'REAL', 'TEXT', 'BLOB', 'NUMERIC', 'BOOLEAN', 'DATE', 'DATETIME'],
}

// ---------- 校验(模块级正则,免每次渲染重编译) ----------

/** 标识符:字母 / 数字 / 下划线 */
const IDENT_RE = /^[A-Za-z0-9_]+$/
/** 长度:空 | 最多 4 位数字[,最多 4 位数字] */
const LENGTH_RE = /^$|^\d{1,4}(,\d{1,4})?$/

/** 默认值须为可打印 ASCII,且不含 ' " \ ; */
function isDefaultInvalid(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || code > 0x7e) return true
    const ch = value[i]
    if (ch === "'" || ch === '"' || ch === '\\' || ch === ';') return true
  }
  return false
}

// ---------- 行草稿 ----------

/** 字段行编辑态(default 空串 = 无;提交时映射 null) */
interface ColumnDraft {
  key: number
  name: string
  type: string
  length: string
  nullable: boolean
  primaryKey: boolean
  autoIncrement: boolean
  default: string
  comment: string
}

/** 单行错误(按字段;空对象 = 无错) */
interface RowErrors {
  name?: string
  type?: string
  length?: string
  default?: string
}

function emptyColumn(key: number): ColumnDraft {
  return {
    key,
    name: '',
    type: '',
    length: '',
    nullable: true,
    primaryKey: false,
    autoIncrement: false,
    default: '',
    comment: '',
  }
}

/** 初始 3 行:主键自增 id / name / created_at;类型按引擎取合法值(pg 无 INT/DATETIME,映射 INTEGER/TIMESTAMP) */
function initialColumns(engine: DbTableEngine): ColumnDraft[] {
  if (engine === 'sqlite') {
    return [
      { ...emptyColumn(1), name: 'id', type: 'INTEGER', nullable: false, primaryKey: true, autoIncrement: true },
      { ...emptyColumn(2), name: 'name', type: 'TEXT', nullable: false },
      { ...emptyColumn(3), name: 'created_at', type: 'DATETIME' },
    ]
  }
  return [
    {
      ...emptyColumn(1),
      name: 'id',
      type: engine === 'pg' ? 'INTEGER' : 'INT',
      nullable: false,
      primaryKey: true,
      autoIncrement: true,
    },
    { ...emptyColumn(2), name: 'name', type: 'VARCHAR', length: '64', nullable: false },
    { ...emptyColumn(3), name: 'created_at', type: engine === 'pg' ? 'TIMESTAMP' : 'DATETIME' },
  ]
}

// ---------- SQL 预览(复刻后端模板;仅预览用) ----------

/**
 * 生成规则(冻结):
 * - 标识符:mysql / sqlite 反引号,pg 双引号
 * - pg 自增列渲染 SERIAL(选了 BIGSERIAL 则保留)并忽略长度
 * - sqlite 自增列整列渲染为 `名` INTEGER PRIMARY KEY AUTOINCREMENT,且不进 PRIMARY KEY 子句
 * - 其余列:名 类型[长度] [NOT] NULL [DEFAULT x] [AUTO_INCREMENT(mysql)] [COMMENT 'x'(mysql)]
 * - pg 不支持内联 COMMENT:表/列注释以 ; COMMENT ON ... 语句追加
 * - mysql 表尾 ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 [COMMENT='x']
 */
function buildCreateSQL(
  engine: DbTableEngine,
  tableName: string,
  comment: string,
  columns: ColumnDraft[],
): string {
  const quote = (ident: string) => (engine === 'pg' ? `"${ident}"` : `\`${ident}\``)
  const name = tableName || 'table_name'
  const defs: string[] = []
  const pkColumns: string[] = []

  for (const col of columns) {
    const colName = col.name.trim() || 'column_name'
    // sqlite 自增列:固定形态,不进 PK 子句
    if (engine === 'sqlite' && col.autoIncrement) {
      defs.push(`${quote(colName)} INTEGER PRIMARY KEY AUTOINCREMENT`)
      continue
    }
    let type: string
    let length = ''
    if (engine === 'pg' && col.autoIncrement) {
      type = col.type === 'BIGSERIAL' ? 'BIGSERIAL' : 'SERIAL'
    } else {
      type = col.type || 'TYPE'
      const len = col.length.trim()
      if (len) length = `(${len})`
    }
    const parts = [`${quote(colName)} ${type}${length}`, col.nullable ? 'NULL' : 'NOT NULL']
    const def = col.default.trim()
    if (def) parts.push(`DEFAULT ${def}`)
    if (engine === 'mysql' && col.autoIncrement) parts.push('AUTO_INCREMENT')
    if (engine === 'mysql' && col.comment.trim()) parts.push(`COMMENT '${col.comment.trim()}'`)
    defs.push(parts.join(' '))
    if (col.primaryKey) pkColumns.push(colName)
  }
  if (pkColumns.length > 0) defs.push(`PRIMARY KEY (${pkColumns.map(quote).join(', ')})`)

  if (engine === 'mysql') {
    let tail = ') ENGINE=InnoDB DEFAULT CHARSET=utf8mb4'
    if (comment) tail += ` COMMENT='${comment}'`
    return `CREATE TABLE ${quote(name)} (\n  ${defs.join(',\n  ')}\n${tail};`
  }

  let sql = `CREATE TABLE ${quote(name)} (\n  ${defs.join(',\n  ')}\n);`
  if (engine === 'pg') {
    if (comment) sql += `\nCOMMENT ON TABLE ${quote(name)} IS '${comment}';`
    for (const col of columns) {
      const colComment = col.comment.trim()
      if (colComment) {
        sql += `\nCOMMENT ON COLUMN ${quote(name)}.${quote(col.name.trim() || 'column_name')} IS '${colComment}';`
      }
    }
  }
  return sql
}

// ---------- memo 行组件 ----------

interface ColumnRowProps {
  col: ColumnDraft
  index: number
  engine: DbTableEngine
  disabled: boolean
  error?: RowErrors
  onChange: (key: number, patch: Partial<ColumnDraft>) => void
  onRemove: (key: number) => void
}

const INPUT_CLASS = 'lp-input py-1.5 font-mono text-xs'

/** 列轨道模板(表头与行共用同一常量,保证对齐;sqlite 无注释列) */
const TRACKS_FULL = 'grid-cols-[minmax(110px,1.3fr)_138px_76px_repeat(3,40px)_minmax(96px,1fr)_minmax(96px,1fr)_36px]'
const TRACKS_SQLITE = 'grid-cols-[minmax(110px,1.3fr)_138px_76px_repeat(3,40px)_minmax(96px,1fr)_36px]'

/** 字段行(memo + 稳定回调;仅被编辑的行重渲染) */
const ColumnRow = memo(function ColumnRow({ col, index, engine, disabled, error, onChange, onRemove }: ColumnRowProps) {
  const fieldLabel = col.name.trim() || `第 ${index + 1} 个字段`
  return (
    <div
      className={cn(
        'grid items-center gap-2 border-t border-hairline px-4 py-2 first:border-t-0',
        engine === 'sqlite' ? TRACKS_SQLITE : TRACKS_FULL,
      )}
    >
      <input
        className={INPUT_CLASS}
        aria-label={`${fieldLabel} 名称`}
        aria-invalid={error?.name ? true : undefined}
        title={error?.name}
        placeholder={`field_${index + 1}`}
        value={col.name}
        spellCheck={false}
        disabled={disabled}
        onChange={(e) => onChange(col.key, { name: e.target.value })}
      />
      <Select
        value={col.type}
        placeholder="选择类型"
        ariaLabel={`${fieldLabel} 类型`}
        ariaInvalid={error?.type ? true : undefined}
        className="py-1 text-xs"
        disabled={disabled}
        onChange={(v) => onChange(col.key, { type: v })}
      >
        {TYPE_OPTIONS[engine].map((type) => (
          <option key={type} value={type}>
            {type}
          </option>
        ))}
      </Select>
      <input
        className={INPUT_CLASS}
        aria-label={`${fieldLabel} 长度`}
        aria-invalid={error?.length ? true : undefined}
        title={error?.length}
        placeholder="20 或 10,2"
        value={col.length}
        spellCheck={false}
        disabled={disabled}
        onChange={(e) => onChange(col.key, { length: e.target.value })}
      />
      <div className="flex justify-center">
        <Checkbox
          checked={col.primaryKey}
          disabled={disabled}
          ariaLabel={`${fieldLabel} 主键`}
          onChange={(checked) => onChange(col.key, { primaryKey: checked })}
        />
      </div>
      <div className="flex justify-center">
        <Checkbox
          checked={col.autoIncrement}
          disabled={disabled}
          ariaLabel={`${fieldLabel} 自增`}
          onChange={(checked) => onChange(col.key, { autoIncrement: checked })}
        />
      </div>
      <div className="flex justify-center">
        <Checkbox
          checked={col.nullable}
          disabled={disabled}
          ariaLabel={`${fieldLabel} 可空`}
          onChange={(checked) => onChange(col.key, { nullable: checked })}
        />
      </div>
      <input
        className={INPUT_CLASS}
        aria-label={`${fieldLabel} 默认值`}
        aria-invalid={error?.default ? true : undefined}
        title={error?.default}
        placeholder="CURRENT_TIMESTAMP"
        value={col.default}
        spellCheck={false}
        disabled={disabled}
        onChange={(e) => onChange(col.key, { default: e.target.value })}
      />
      {engine === 'sqlite' ? null : (
        <input
          className={INPUT_CLASS}
          aria-label={`${fieldLabel} 注释`}
          placeholder="选填"
          value={col.comment}
          disabled={disabled}
          onChange={(e) => onChange(col.key, { comment: e.target.value })}
        />
      )}
      <button
        type="button"
        title={`删除字段 ${fieldLabel}`}
        aria-label={`删除字段 ${fieldLabel}`}
        disabled={disabled}
        onClick={() => onRemove(col.key)}
        className={cn(
          'flex size-7 items-center justify-center rounded-lg text-slate-400 transition-colors',
          'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
          'hover:bg-red-500/10 hover:text-danger-ink disabled:cursor-not-allowed disabled:opacity-40',
        )}
      >
        <Trash2 className="size-3.5" aria-hidden />
      </button>
    </div>
  )
})

// ---------- 主组件 ----------

export interface CreateTableDialogProps {
  engine: DbTableEngine
  loading: boolean
  onSubmit: (payload: DbCreateTablePayload) => void
  onClose: () => void
  /**
   * 建表成功回调(v0.8.3 契约):弹窗自行持有 mutation 时,
   * 以服务端返回的实际执行 SQL 调用,把语句送回管理层回显。
   * 当前 mutation 由 TableManager 持有,回显在其 onSuccess 内完成,无需传此回调。
   */
  onExecuted?: (sql: string) => void
}

/**
 * 新建表设计器:基本区(表名 / 注释)+ 字段行编辑器 + 实时 SQL 预览。
 * 按需挂载(父层条件渲染),每次打开以引擎初始 3 行重新开始;
 * 提交前做前端校验,建表 SQL 以服务端生成为准(预览仅参考)。
 */
export function CreateTableDialog({ engine, loading, onSubmit, onClose }: CreateTableDialogProps) {
  const [tableName, setTableName] = useState('')
  const [tableComment, setTableComment] = useState('')
  const [columns, setColumns] = useState<ColumnDraft[]>(() => initialColumns(engine))
  const [rowErrors, setRowErrors] = useState<Record<number, RowErrors>>({})
  const [tableError, setTableError] = useState<string | null>(null)
  const nextKey = useRef(4) // 初始行占用 1..3

  const updateColumn = useCallback((key: number, patch: Partial<ColumnDraft>) => {
    setColumns((prev) =>
      prev.map((col) => {
        if (col.key !== key) return col
        const next = { ...col, ...patch }
        // 联动(契约):勾自增自动勾主键;取消主键联动取消自增
        if (patch.autoIncrement === true) next.primaryKey = true
        if (patch.primaryKey === false) next.autoIncrement = false
        return next
      }),
    )
    // 编辑即清该行错误提示
    setRowErrors((prev) => {
      if (!(key in prev)) return prev
      const next = { ...prev }
      delete next[key]
      return next
    })
  }, [])

  const addColumn = useCallback(() => {
    setColumns((prev) => [...prev, emptyColumn(nextKey.current++)])
  }, [])

  const removeColumn = useCallback((key: number) => {
    setColumns((prev) => prev.filter((col) => col.key !== key))
    setRowErrors((prev) => {
      if (!(key in prev)) return prev
      const next = { ...prev }
      delete next[key]
      return next
    })
  }, [])

  const preview = useMemo(
    () => buildCreateSQL(engine, tableName.trim(), tableComment.trim(), columns),
    [engine, tableName, tableComment, columns],
  )

  const errorSummary = useMemo(() => {
    const problems: string[] = []
    columns.forEach((col, index) => {
      const errs = rowErrors[col.key]
      if (!errs) return
      const parts = [
        errs.name ? `名称${errs.name}` : null,
        errs.type ? errs.type : null,
        errs.length ? `长度${errs.length}` : null,
        errs.default ? `默认值${errs.default}` : null,
      ].filter(Boolean)
      if (parts.length > 0) problems.push(`第 ${index + 1} 行字段:${parts.join('、')}`)
    })
    return problems
  }, [columns, rowErrors])

  const submit = () => {
    // 表名
    const name = tableName.trim()
    let nameError: string | null = null
    if (!name) nameError = '请输入表名'
    else if (!IDENT_RE.test(name)) nameError = '表名仅支持字母、数字、下划线'
    setTableError(nameError)

    // 逐行校验
    const nextRowErrors: Record<number, RowErrors> = {}
    columns.forEach((col) => {
      const errs: RowErrors = {}
      const colName = col.name.trim()
      if (!colName) errs.name = '未填写'
      else if (!IDENT_RE.test(colName)) errs.name = '仅支持字母、数字、下划线'
      if (!col.type) errs.type = '请选择类型'
      if (!LENGTH_RE.test(col.length.trim())) errs.length = '格式应为 20 或 10,2'
      const def = col.default.trim()
      if (def && isDefaultInvalid(def)) errs.default = "仅可打印 ASCII,且不含 ' \" \\ ;"
      if (Object.keys(errs).length > 0) nextRowErrors[col.key] = errs
    })
    setRowErrors(nextRowErrors)

    if (nameError || columns.length === 0 || Object.keys(nextRowErrors).length > 0) return

    onSubmit({
      name,
      comment: engine === 'sqlite' ? '' : tableComment.trim(),
      columns: columns.map((col) => ({
        name: col.name.trim(),
        type: col.type,
        length: col.length.trim(),
        nullable: col.nullable,
        primaryKey: col.primaryKey,
        autoIncrement: col.autoIncrement,
        default: col.default.trim() === '' ? null : col.default.trim(),
        comment: engine === 'sqlite' ? '' : col.comment.trim(),
      })),
    })
  }

  const headerGrid = engine === 'sqlite' ? TRACKS_SQLITE : TRACKS_FULL

  return (
    <Dialog
      open
      title="新建表"
      description="定义表名与字段;SQL 预览实时生成,最终以服务端生成为准"
      onClose={onClose}
      widthClassName="max-w-5xl"
    >
      <div className="space-y-4">
        {/* 基本区 */}
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TextField
            label="表名"
            name="create-table-name"
            value={tableName}
            placeholder="如 users"
            hint="字母、数字、下划线"
            error={tableError ?? undefined}
            spellCheck={false}
            disabled={loading}
            onChange={(e) => {
              setTableName(e.target.value)
              if (tableError) setTableError(null)
            }}
          />
          {engine === 'sqlite' ? null : (
            <TextField
              label="表注释"
              name="create-table-comment"
              value={tableComment}
              placeholder="选填,如 用户表"
              spellCheck={false}
              disabled={loading}
              onChange={(e) => setTableComment(e.target.value)}
            />
          )}
        </div>

        {/* 字段区 */}
        <section className="overflow-hidden rounded-xl border border-hairline">
          <div className="flex items-center justify-between gap-2 border-b border-hairline px-4 py-2.5">
            <p className="text-sm font-medium text-slate-700">字段({columns.length})</p>
            <Button size="sm" variant="secondary" disabled={loading} onClick={addColumn}>
              <Plus className="size-3.5" />
              添加字段
            </Button>
          </div>
          <div className="lp-scroll overflow-x-auto">
            <div className="min-w-[780px]">
              <div
                className={cn(
                  'grid items-center gap-2 bg-slate-50 px-4 py-2 text-[11px] font-medium tracking-wide text-slate-500',
                  headerGrid,
                )}
              >
                <span>字段名</span>
                <span>类型</span>
                <span>长度</span>
                <span className="text-center">主键</span>
                <span className="text-center">自增</span>
                <span className="text-center">可空</span>
                <span>默认值</span>
                {engine === 'sqlite' ? null : <span>注释</span>}
                <span />
              </div>
              {columns.length === 0 ? (
                <p className="px-4 py-6 text-center text-xs text-slate-400">
                  至少需要 1 个字段,点击「添加字段」开始定义
                </p>
              ) : (
                columns.map((col, index) => (
                  <ColumnRow
                    key={col.key}
                    col={col}
                    index={index}
                    engine={engine}
                    disabled={loading}
                    error={rowErrors[col.key]}
                    onChange={updateColumn}
                    onRemove={removeColumn}
                  />
                ))
              )}
            </div>
          </div>
        </section>

        {/* SQL 预览 */}
        <section className="rounded-xl border border-hairline">
          <div className="flex items-center justify-between gap-2 border-b border-hairline px-4 py-2.5">
            <p className="text-sm font-medium text-slate-700">SQL 预览</p>
            <p className="text-[11px] text-slate-400">预览仅供参考,以服务端生成为准</p>
          </div>
          <pre className="lp-scroll overflow-x-auto bg-slate-50 px-4 py-3 font-mono text-xs leading-relaxed text-slate-700">
            {preview}
          </pre>
        </section>

        {errorSummary.length > 0 ? <FormError message={errorSummary.join('；')} /> : null}

        <div className="flex justify-end gap-2 pt-1">
          <Button variant="secondary" onClick={onClose} disabled={loading}>
            取消
          </Button>
          <Button variant="primary" loading={loading} onClick={submit}>
            创建表
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
