import { Plus } from 'lucide-react'
import type { EnvRow } from '../../api/client'
import { FieldGroupTitle, FormRow } from '../ui/Field'

/** 「+ 添加 xx」行动按钮(动态行区域标题右侧) */
export function AddRowButton({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="inline-flex items-center gap-1 text-xs font-medium text-accent-ink transition-colors hover:text-accent-ink-hi focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
    >
      <Plus className="size-3.5" aria-hidden />
      {label}
    </button>
  )
}

/** 环境变量动态行(应用 docker / local 创建与 v0.11 项目式站点共用;模块级定义避免内联组件) */
export function EnvRows({ rows, onChange }: { rows: EnvRow[]; onChange: (rows: EnvRow[]) => void }) {
  return (
    <div>
      <FieldGroupTitle
        action={
          <AddRowButton
            label="添加变量"
            onClick={() => onChange([...rows, { name: '', value: '' }])}
          />
        }
      >
        环境变量
      </FieldGroupTitle>
      {rows.length === 0 ? (
        <p className="rounded-lg px-3 py-2.5 text-xs text-slate-400">
          暂无环境变量
        </p>
      ) : (
        <div className="space-y-2">
          {rows.map((row, i) => (
            <FormRow key={i} onRemove={() => onChange(rows.filter((_, j) => j !== i))}>
              <input
                className="lp-input"
                aria-label="变量名"
                placeholder="变量名,如 NODE_ENV"
                value={row.name}
                onChange={(e) => onChange(rows.map((r, j) => (j === i ? { ...r, name: e.target.value } : r)))}
              />
              <input
                className="lp-input"
                aria-label="变量值"
                placeholder="值"
                value={row.value}
                onChange={(e) => onChange(rows.map((r, j) => (j === i ? { ...r, value: e.target.value } : r)))}
              />
            </FormRow>
          ))}
        </div>
      )}
    </div>
  )
}
