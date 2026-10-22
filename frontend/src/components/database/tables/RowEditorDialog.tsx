import { useState } from 'react'
import type { DbColumn, DbTableStructure } from '../../../api/database'
import { Button } from '../../ui/Button'
import { Checkbox } from '../../ui/Checkbox'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/Field'

/** 数字类型(MySQL / PG / SQLite 常见命名:int / integer / bigint / decimal / numeric / float / double / real / money / bit) */
const NUMERIC_TYPE_RE = /int|dec|num|float|doub|real|money|bit/i
/** 布尔类型(PG boolean;SQLite / MySQL 极少直接命名,命中与否仅影响序列化方式) */
const BOOLEAN_TYPE_RE = /bool/i

/** 原始值 → 输入框文本(null → 空,由 NULL 勾选表达) */
function valueToText(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'boolean') return value ? 'true' : 'false'
  return String(value)
}

/**
 * 值序列化(契约):NULL 勾选 → null;布尔列转 boolean;
 * 数字列 Number 解析失败 → 原样字符串提交,由后端 / 数据库报错。
 */
function serializeValue(col: DbColumn, text: string, isNull: boolean): unknown {
  if (isNull) return null
  if (BOOLEAN_TYPE_RE.test(col.type)) {
    if (text === 'true') return true
    if (text === 'false') return false
    return text
  }
  if (NUMERIC_TYPE_RE.test(col.type)) {
    if (text !== '') {
      const parsed = Number(text)
      if (Number.isFinite(parsed)) return parsed
    }
    return text
  }
  return text
}

export interface RowEditorDialogProps {
  table: string
  structure: DbTableStructure
  /** 编辑模式的当前行(与 structure.columns 顺序对齐);null = 新增模式 */
  row: unknown[] | null
  loading: boolean
  onSubmit: (values: Record<string, unknown>) => void
  onClose: () => void
  /**
   * 写操作成功回调(v0.8.3 契约):弹窗自行持有 mutation 时,
   * 以服务端返回的实际执行 SQL 调用,把语句送回管理层回显。
   * 当前 mutation 由 TableManager 持有,回显在其 onSuccess 内完成,无需传此回调。
   */
  onExecuted?: (sql: string) => void
}

/**
 * 行编辑弹窗(新增 / 编辑共用):按结构列渲染 TextField;
 * nullable 列附「NULL」勾选;编辑模式主键列只读且不进提交值。
 * 按需挂载(父层条件渲染),每次打开重新初始化,避免后台刷新覆盖正在输入的内容。
 */
export function RowEditorDialog({ table, structure, row, loading, onSubmit, onClose }: RowEditorDialogProps) {
  const isEdit = row !== null
  const pkNames = new Set(structure.primaryKey)

  const [texts, setTexts] = useState<Record<string, string>>(() => {
    const initial: Record<string, string> = {}
    structure.columns.forEach((col, index) => {
      initial[col.name] = row !== null && index < row.length ? valueToText(row[index]) : ''
    })
    return initial
  })
  const [nulls, setNulls] = useState<Record<string, boolean>>(() => {
    const initial: Record<string, boolean> = {}
    structure.columns.forEach((col, index) => {
      initial[col.name] = row !== null && index < row.length && row[index] === null
    })
    return initial
  })

  const submit = () => {
    const values: Record<string, unknown> = {}
    for (const col of structure.columns) {
      if (isEdit && pkNames.has(col.name)) continue // 主键只读,不提交
      values[col.name] = serializeValue(col, texts[col.name] ?? '', nulls[col.name] === true)
    }
    onSubmit(values)
  }

  return (
    <Dialog
      open
      title={`${isEdit ? '编辑' : '新增'}行 · ${table}`}
      description={isEdit ? '主键字段只读;勾选 NULL 将写入空值' : '按表结构填写各字段;数字 / 布尔列将按类型解析'}
      onClose={onClose}
      widthClassName="max-w-2xl"
    >
      <div className="space-y-4">
        {structure.columns.length === 0 ? (
          <p className="text-xs text-slate-400">未获取到表结构,无法编辑字段</p>
        ) : (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            {structure.columns.map((col) => {
              const isPkReadonly = isEdit && pkNames.has(col.name)
              const isNull = nulls[col.name] === true
              return (
                <div key={col.name} className="flex items-end gap-2">
                  <TextField
                    className="min-w-0 flex-1"
                    label={col.name}
                    name={`row-editor-${col.name}`}
                    value={texts[col.name] ?? ''}
                    placeholder={BOOLEAN_TYPE_RE.test(col.type) ? 'true / false' : undefined}
                    hint={isPkReadonly ? '主键,不可修改' : `${col.type}${col.nullable ? '' : ' · 非空'}`}
                    spellCheck={false}
                    disabled={loading || isPkReadonly || isNull}
                    onChange={(e) => setTexts((prev) => ({ ...prev, [col.name]: e.target.value }))}
                  />
                  {col.nullable && !isPkReadonly ? (
                    <div className="pb-1.5">
                      <Checkbox
                        checked={isNull}
                        disabled={loading}
                        label="NULL"
                        onChange={(checked) => setNulls((prev) => ({ ...prev, [col.name]: checked }))}
                      />
                    </div>
                  ) : null}
                </div>
              )
            })}
          </div>
        )}
        <div className="flex justify-end gap-2 pt-2">
          <Button variant="secondary" onClick={onClose} disabled={loading}>
            取消
          </Button>
          <Button variant="primary" loading={loading} onClick={submit}>
            {isEdit ? '保存修改' : '插入行'}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
