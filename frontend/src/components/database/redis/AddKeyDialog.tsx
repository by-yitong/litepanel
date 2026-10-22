import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { memo, useCallback, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  redisApi,
  redisQk,
  type RedisAddKeyPayload,
  type RedisKeyItem,
  type RedisKeyType,
} from '../../../api/database-redis'
import { cn } from '../../../lib/format'
import { Badge } from '../../ui/Badge'
import { Button } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { FormError, TextField } from '../../ui/Field'
import { Select } from '../../ui/Select'
import { useToast } from '../../ui/Toast'
import { redisKeyTypeMeta } from './KeyDetailDrawer'

// ---------- 常量与校验助手(模块级,免每次渲染重建) ----------

const TYPE_OPTIONS: readonly RedisKeyType[] = ['string', 'list', 'set', 'zset', 'hash']
const MAX_ITEMS = 1000
const MAX_ITEM_BYTES = 64 * 1024

const encoder = new TextEncoder()
/** 字符串字节长度(UTF-8),用于 64KB 单项上限校验 */
function byteLength(text: string): number {
  return encoder.encode(text).length
}

/** textarea 文本 → 元素数组:按行拆分、去首尾空白、滤除空行(保证每项非空) */
function parseLines(input: string): string[] {
  return input
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '')
}

/** zset 分数:空 = 0;非法数字 = null(调用方报错) */
function parseScore(input: string): number | null {
  const text = input.trim()
  if (!text) return 0
  const score = Number(text)
  return Number.isFinite(score) ? score : null
}

// ---------- 行草稿 ----------

/** zset 成员行(member 必填,score 空默认 0) */
interface ZsetDraft {
  key: number
  member: string
  score: string
}

/** hash 字段行(member = 字段名必填,value 可空) */
interface HashDraft {
  key: number
  member: string
  value: string
}

/** 单行错误(按字段;空对象 = 无错) */
interface RowErrors {
  member?: string
  score?: string
  value?: string
}

function emptyZsetRow(key: number): ZsetDraft {
  return { key, member: '', score: '' }
}

function emptyHashRow(key: number): HashDraft {
  return { key, member: '', value: '' }
}

// ---------- 通用小组件(模块级定义,避免内联组件) ----------

const ROW_INPUT_CLASS = 'lp-input py-1.5 font-mono text-xs'

/** zset 行轨道:成员 | 分数 | 删除 */
const ZSET_TRACKS = 'grid-cols-[minmax(0,1fr)_112px_36px]'
/** hash 行轨道:字段名 | 值 | 删除 */
const HASH_TRACKS = 'grid-cols-[minmax(0,1fr)_minmax(0,1fr)_36px]'

function RowRemoveButton({ label, disabled, onClick }: { label: string; disabled: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      title={label}
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'flex size-7 items-center justify-center rounded-lg text-slate-400 transition-colors',
        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
        'hover:bg-red-500/10 hover:text-danger-ink disabled:cursor-not-allowed disabled:opacity-40',
      )}
    >
      <Trash2 className="size-3.5" aria-hidden />
    </button>
  )
}

/** 行编辑区外框:标题 + 计数 + 添加按钮 + 表头 + 行列表 */
interface EditorSectionProps {
  title: string
  count: number
  addLabel: string
  onAdd: () => void
  disabled: boolean
  headerGrid: string
  header: ReactNode
  children: ReactNode
}

function EditorSection({ title, count, addLabel, onAdd, disabled, headerGrid, header, children }: EditorSectionProps) {
  return (
    <section className="overflow-hidden rounded-xl border border-hairline">
      <div className="flex items-center justify-between gap-2 border-b border-hairline px-4 py-2.5">
        <p className="text-sm font-medium text-slate-700">
          {title}({count})
        </p>
        <Button size="sm" variant="secondary" type="button" disabled={disabled} onClick={onAdd}>
          <Plus className="size-3.5" />
          {addLabel}
        </Button>
      </div>
      <div
        className={cn(
          'grid items-center gap-2 bg-slate-50 px-4 py-2 text-[11px] font-medium tracking-wide text-slate-500',
          headerGrid,
        )}
      >
        {header}
      </div>
      {children}
    </section>
  )
}

// ---------- memo 行组件(仅被编辑的行重渲染) ----------

interface ZsetRowProps {
  row: ZsetDraft
  index: number
  disabled: boolean
  error?: RowErrors
  onChange: (key: number, patch: Partial<ZsetDraft>) => void
  onRemove: (key: number) => void
}

const ZsetRow = memo(function ZsetRow({ row, index, disabled, error, onChange, onRemove }: ZsetRowProps) {
  const rowLabel = row.member.trim() || `第 ${index + 1} 个成员`
  return (
    <div className={cn('grid items-center gap-2 border-t border-hairline px-4 py-2 first:border-t-0', ZSET_TRACKS)}>
      <input
        className={ROW_INPUT_CLASS}
        aria-label={`${rowLabel} 成员`}
        aria-invalid={error?.member ? true : undefined}
        title={error?.member}
        placeholder={`member_${index + 1}`}
        value={row.member}
        spellCheck={false}
        disabled={disabled}
        onChange={(e) => onChange(row.key, { member: e.target.value })}
      />
      <input
        className={ROW_INPUT_CLASS}
        type="number"
        step="any"
        aria-label={`${rowLabel} 分数`}
        aria-invalid={error?.score ? true : undefined}
        title={error?.score}
        placeholder="0"
        value={row.score}
        disabled={disabled}
        onChange={(e) => onChange(row.key, { score: e.target.value })}
      />
      <RowRemoveButton label={`删除成员 ${rowLabel}`} disabled={disabled} onClick={() => onRemove(row.key)} />
    </div>
  )
})

interface HashRowProps {
  row: HashDraft
  index: number
  disabled: boolean
  error?: RowErrors
  onChange: (key: number, patch: Partial<HashDraft>) => void
  onRemove: (key: number) => void
}

const HashRow = memo(function HashRow({ row, index, disabled, error, onChange, onRemove }: HashRowProps) {
  const rowLabel = row.member.trim() || `第 ${index + 1} 个字段`
  return (
    <div className={cn('grid items-center gap-2 border-t border-hairline px-4 py-2 first:border-t-0', HASH_TRACKS)}>
      <input
        className={ROW_INPUT_CLASS}
        aria-label={`${rowLabel} 字段名`}
        aria-invalid={error?.member ? true : undefined}
        title={error?.member}
        placeholder={`field_${index + 1}`}
        value={row.member}
        spellCheck={false}
        disabled={disabled}
        onChange={(e) => onChange(row.key, { member: e.target.value })}
      />
      <input
        className={ROW_INPUT_CLASS}
        aria-label={`${rowLabel} 值`}
        aria-invalid={error?.value ? true : undefined}
        title={error?.value}
        placeholder="可留空"
        value={row.value}
        spellCheck={false}
        disabled={disabled}
        onChange={(e) => onChange(row.key, { value: e.target.value })}
      />
      <RowRemoveButton label={`删除字段 ${rowLabel}`} disabled={disabled} onClick={() => onRemove(row.key)} />
    </div>
  )
})

// ---------- 主组件 ----------

export interface RedisAddKeyDialogProps {
  open: boolean
  serverId: number
  onClose: () => void
}

/**
 * 添加键对话框:键名 / 类型 / TTL + 按类型切换的值编辑区
 * (string 整段文本,list/set 每行一个元素,zset/hash 行编辑器)。
 * 按需挂载(父层条件渲染),每次打开重新开始;类型切换重置值编辑区;
 * 前端先做契约校验(必填 / 无 NUL / 1..1000 项 / 每项非空 / 单项 ≤64KB),后端兜底。
 */
export function RedisAddKeyDialog({ open, serverId, onClose }: RedisAddKeyDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [keyName, setKeyName] = useState('')
  const [type, setType] = useState<RedisKeyType>('string')
  const [ttlInput, setTtlInput] = useState('')
  const [stringValue, setStringValue] = useState('')
  const [linesValue, setLinesValue] = useState('')
  const [zsetRows, setZsetRows] = useState<ZsetDraft[]>(() => [emptyZsetRow(1)])
  const [hashRows, setHashRows] = useState<HashDraft[]>(() => [emptyHashRow(1)])
  const nextKey = useRef(2) // 初始行占用 1

  const [keyError, setKeyError] = useState<string | null>(null)
  const [ttlError, setTtlError] = useState<string | null>(null)
  const [valueError, setValueError] = useState<string | null>(null)
  const [rowErrors, setRowErrors] = useState<Record<number, RowErrors>>({})

  const createMutation = useMutation({
    mutationFn: (payload: RedisAddKeyPayload) => redisApi.createKey(serverId, payload),
    onSuccess: (_result, payload) => {
      void queryClient.invalidateQueries({ queryKey: redisQk.keysAll(serverId) })
      void queryClient.invalidateQueries({ queryKey: redisQk.stats(serverId) })
      toast(`键「${payload.key}」已创建`, 'success')
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '创建失败,请重试', 'error'),
  })

  const creating = createMutation.isPending
  const typeMeta = redisKeyTypeMeta[type]

  /** textarea → items 解析(提交校验与载荷共用) */
  const lineItems = useMemo(() => parseLines(linesValue), [linesValue])

  const clearRowError = useCallback((key: number) => {
    setRowErrors((prev) => {
      if (!(key in prev)) return prev
      const next = { ...prev }
      delete next[key]
      return next
    })
  }, [])

  /** 类型切换(契约):值编辑区整体重置,键名与 TTL 保留 */
  const handleTypeChange = useCallback((value: string) => {
    setType(value as RedisKeyType)
    setStringValue('')
    setLinesValue('')
    setZsetRows([emptyZsetRow(nextKey.current++)])
    setHashRows([emptyHashRow(nextKey.current++)])
    setValueError(null)
    setRowErrors({})
  }, [])

  const updateZsetRow = useCallback(
    (key: number, patch: Partial<ZsetDraft>) => {
      setZsetRows((prev) => prev.map((row) => (row.key === key ? { ...row, ...patch } : row)))
      clearRowError(key)
    },
    [clearRowError],
  )

  const addZsetRow = useCallback(() => {
    setZsetRows((prev) => [...prev, emptyZsetRow(nextKey.current++)])
  }, [])

  const removeZsetRow = useCallback(
    (key: number) => {
      setZsetRows((prev) => prev.filter((row) => row.key !== key))
      clearRowError(key)
    },
    [clearRowError],
  )

  const updateHashRow = useCallback(
    (key: number, patch: Partial<HashDraft>) => {
      setHashRows((prev) => prev.map((row) => (row.key === key ? { ...row, ...patch } : row)))
      clearRowError(key)
    },
    [clearRowError],
  )

  const addHashRow = useCallback(() => {
    setHashRows((prev) => [...prev, emptyHashRow(nextKey.current++)])
  }, [])

  const removeHashRow = useCallback(
    (key: number) => {
      setHashRows((prev) => prev.filter((row) => row.key !== key))
      clearRowError(key)
    },
    [clearRowError],
  )

  /** 行错误汇总(zset 成员 / hash 字段),提交后展示 */
  const rowErrorSummary = useMemo(() => {
    const memberLabel = type === 'zset' ? '成员' : '字段'
    const rows = type === 'zset' ? zsetRows : hashRows
    const problems: string[] = []
    rows.forEach((row, index) => {
      const errs = rowErrors[row.key]
      if (!errs) return
      const parts = [
        errs.member ? `${memberLabel}${errs.member}` : null,
        errs.score ? `分数${errs.score}` : null,
        errs.value ? `值${errs.value}` : null,
      ].filter(Boolean)
      if (parts.length > 0) problems.push(`第 ${index + 1} 行:${parts.join('、')}`)
    })
    return problems
  }, [type, zsetRows, hashRows, rowErrors])

  const submit = () => {
    // 键名:必填、无 NUL、≤64KB
    const name = keyName.trim()
    let nextKeyError: string | null = null
    if (!name) nextKeyError = '请输入键名'
    else if (name.includes('\u0000')) nextKeyError = '键名不能包含 NUL 字符'
    else if (byteLength(name) > MAX_ITEM_BYTES) nextKeyError = '键名不能超过 64KB'
    setKeyError(nextKeyError)

    // TTL:留空或 0 = 永久(null);其余须为非负整数
    let ttlSeconds: number | null = null
    let nextTtlError: string | null = null
    const ttlText = ttlInput.trim()
    if (ttlText) {
      const ttl = Number(ttlText)
      if (!Number.isInteger(ttl) || ttl < 0) nextTtlError = 'TTL 需为不小于 0 的整数秒数'
      else ttlSeconds = ttl === 0 ? null : ttl
    }
    setTtlError(nextTtlError)

    // 值区:按类型校验并构造 items
    let nextValueError: string | null = null
    const nextRowErrors: Record<number, RowErrors> = {}
    const items: RedisKeyItem[] = []

    if (type === 'string') {
      if (byteLength(stringValue) > MAX_ITEM_BYTES) nextValueError = '值不能超过 64KB'
    } else if (type === 'list' || type === 'set') {
      if (lineItems.length === 0) nextValueError = '至少填写一个元素(每行一个)'
      else if (lineItems.length > MAX_ITEMS) nextValueError = `元素数量超过上限 ${MAX_ITEMS}`
      else if (lineItems.some((line) => byteLength(line) > MAX_ITEM_BYTES)) {
        nextValueError = '单个元素不能超过 64KB'
      }
      for (const line of lineItems) items.push({ member: '', value: line, score: 0 })
    } else if (type === 'zset') {
      for (const row of zsetRows) {
        const errs: RowErrors = {}
        const member = row.member.trim()
        if (!member) errs.member = '未填写'
        else if (byteLength(member) > MAX_ITEM_BYTES) errs.member = '超过 64KB'
        const score = parseScore(row.score)
        if (score === null) errs.score = '需为数字'
        if (Object.keys(errs).length > 0) nextRowErrors[row.key] = errs
        items.push({ member, value: '', score: score ?? 0 })
      }
      if (zsetRows.length === 0) nextValueError = '至少需要 1 个成员,点击「添加成员」开始定义'
    } else {
      for (const row of hashRows) {
        const errs: RowErrors = {}
        const member = row.member.trim()
        if (!member) errs.member = '未填写'
        else if (byteLength(member) > MAX_ITEM_BYTES) errs.member = '超过 64KB'
        if (byteLength(row.value) > MAX_ITEM_BYTES) errs.value = '超过 64KB'
        if (Object.keys(errs).length > 0) nextRowErrors[row.key] = errs
        items.push({ member, value: row.value, score: 0 })
      }
      if (hashRows.length === 0) nextValueError = '至少需要 1 个字段,点击「添加字段」开始定义'
    }
    setValueError(nextValueError)
    setRowErrors(nextRowErrors)

    if (nextKeyError || nextTtlError || nextValueError || Object.keys(nextRowErrors).length > 0) return

    createMutation.mutate({
      key: name,
      type,
      ttlSeconds,
      value: type === 'string' ? stringValue : '',
      items: type === 'string' ? [] : items,
    })
  }

  return (
    <Dialog
      open={open}
      title="添加键"
      description="写入新键与初始值;键已存在时后端将拒绝写入"
      onClose={onClose}
      widthClassName="max-w-xl"
    >
      <div className="space-y-4">
        {/* 基本区:键名 / 类型 / TTL */}
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TextField
            label="键名"
            name="redis-add-key-name"
            className="sm:col-span-2 [&_input]:font-mono [&_input]:text-xs"
            placeholder="如 user:42"
            error={keyError ?? undefined}
            spellCheck={false}
            disabled={creating}
            value={keyName}
            onChange={(e) => {
              setKeyName(e.target.value)
              if (keyError) setKeyError(null)
            }}
          />
          <div>
            <label htmlFor={`redis-add-key-type-${serverId}`} className="lp-label">
              类型
            </label>
            <div className="flex items-center gap-2">
              <Select
                id={`redis-add-key-type-${serverId}`}
                value={type}
                className="w-auto min-w-0 flex-1"
                disabled={creating}
                onChange={handleTypeChange}
              >
                {TYPE_OPTIONS.map((option) => (
                  <option key={option} value={option}>
                    {redisKeyTypeMeta[option].label}
                  </option>
                ))}
              </Select>
              <Badge tone={typeMeta.tone}>{typeMeta.label}</Badge>
            </div>
            <p className="mt-1.5 text-xs text-slate-400">不同类型对应不同的值编辑方式</p>
          </div>
          <TextField
            label="TTL(秒)"
            name="redis-add-key-ttl"
            type="number"
            min={0}
            placeholder="如 3600"
            hint="留空或 0 = 永久有效,单位秒"
            error={ttlError ?? undefined}
            disabled={creating}
            value={ttlInput}
            onChange={(e) => {
              setTtlInput(e.target.value)
              if (ttlError) setTtlError(null)
            }}
          />
        </div>

        {/* 值编辑区:按类型切换 */}
        {type === 'string' ? (
          <div>
            <label htmlFor={`redis-add-value-string-${serverId}`} className="lp-label">
              值
            </label>
            <textarea
              id={`redis-add-value-string-${serverId}`}
              className="lp-input min-h-28 resize-y font-mono text-xs leading-relaxed"
              rows={5}
              placeholder={'可写多行文本,如:\nhello world'}
              value={stringValue}
              spellCheck={false}
              disabled={creating}
              aria-invalid={valueError ? true : undefined}
              onChange={(e) => {
                setStringValue(e.target.value)
                if (valueError) setValueError(null)
              }}
            />
            {valueError ? (
              <p className="lp-error-text">{valueError}</p>
            ) : (
              <p className="mt-1.5 text-xs text-slate-400">整段文本作为 string 键值</p>
            )}
          </div>
        ) : null}

        {type === 'list' || type === 'set' ? (
          <div>
            <label htmlFor={`redis-add-value-lines-${serverId}`} className="lp-label">
              元素({typeMeta.label})
            </label>
            <textarea
              id={`redis-add-value-lines-${serverId}`}
              className="lp-input min-h-32 resize-y font-mono text-xs leading-relaxed"
              rows={6}
              placeholder={'每行一个元素,如:\napple\nbanana'}
              value={linesValue}
              spellCheck={false}
              disabled={creating}
              aria-invalid={valueError ? true : undefined}
              onChange={(e) => {
                setLinesValue(e.target.value)
                if (valueError) setValueError(null)
              }}
            />
            {valueError ? (
              <p className="lp-error-text">{valueError}</p>
            ) : (
              <p className="mt-1.5 text-xs text-slate-400">每行一个元素,至少一行,最多 {MAX_ITEMS} 个</p>
            )}
          </div>
        ) : null}

        {type === 'zset' ? (
          <EditorSection
            title="成员"
            count={zsetRows.length}
            addLabel="添加成员"
            onAdd={addZsetRow}
            disabled={creating}
            headerGrid={ZSET_TRACKS}
            header={
              <>
                <span>成员</span>
                <span>分数</span>
                <span />
              </>
            }
          >
            {zsetRows.length === 0 ? (
              <p className="px-4 py-6 text-center text-xs text-slate-400">
                至少需要 1 个成员,点击「添加成员」开始定义
              </p>
            ) : (
              zsetRows.map((row, index) => (
                <ZsetRow
                  key={row.key}
                  row={row}
                  index={index}
                  disabled={creating}
                  error={rowErrors[row.key]}
                  onChange={updateZsetRow}
                  onRemove={removeZsetRow}
                />
              ))
            )}
          </EditorSection>
        ) : null}

        {type === 'hash' ? (
          <EditorSection
            title="字段"
            count={hashRows.length}
            addLabel="添加字段"
            onAdd={addHashRow}
            disabled={creating}
            headerGrid={HASH_TRACKS}
            header={
              <>
                <span>字段名</span>
                <span>值</span>
                <span />
              </>
            }
          >
            {hashRows.length === 0 ? (
              <p className="px-4 py-6 text-center text-xs text-slate-400">
                至少需要 1 个字段,点击「添加字段」开始定义
              </p>
            ) : (
              hashRows.map((row, index) => (
                <HashRow
                  key={row.key}
                  row={row}
                  index={index}
                  disabled={creating}
                  error={rowErrors[row.key]}
                  onChange={updateHashRow}
                  onRemove={removeHashRow}
                />
              ))
            )}
          </EditorSection>
        ) : null}

        {type === 'zset' || type === 'hash' ? (
          <>
            {valueError ? <FormError message={valueError} /> : null}
            {rowErrorSummary.length > 0 ? <FormError message={rowErrorSummary.join(';')} /> : null}
          </>
        ) : null}

        <div className="flex justify-end gap-2 pt-1">
          <Button variant="secondary" onClick={onClose} disabled={creating}>
            取消
          </Button>
          <Button variant="primary" loading={creating} onClick={submit}>
            创建键
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
