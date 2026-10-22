import type { DbTableStructure } from '../../../api/database'
import { Badge } from '../../ui/Badge'

export interface TableStructureProps {
  structure: DbTableStructure
}

/**
 * 结构视图:字段表(字段/类型/空/键/默认值/额外/注释,类型与默认值 font-mono)
 * + 索引表(名称/唯一 Badge/列或定义)。数据由父层 TableManager 的 structure 查询提供。
 */
export function TableStructure({ structure }: TableStructureProps) {
  const pkNames = new Set(structure.primaryKey)

  return (
    <div className="space-y-6 p-5">
      <section>
        <div className="mb-2 flex items-center justify-between">
          <h3 className="text-xs font-semibold tracking-wide text-slate-500">字段</h3>
          <span className="text-xs tabular-nums text-slate-400">{structure.columns.length} 个字段</span>
        </div>
        <div className="lp-scroll overflow-x-auto rounded-lg">
          <table className="lp-table">
            <thead>
              <tr>
                <th>字段</th>
                <th>类型</th>
                <th>空</th>
                <th>键</th>
                <th>默认值</th>
                <th>额外</th>
                <th>注释</th>
              </tr>
            </thead>
            <tbody>
              {structure.columns.map((col) => (
                <tr key={col.name}>
                  <td className="whitespace-nowrap font-mono text-xs font-medium text-slate-900">
                    <span className="inline-flex items-center gap-1.5">
                      {col.name}
                      {pkNames.has(col.name) ? <Badge tone="blue">PK</Badge> : null}
                    </span>
                  </td>
                  <td className="whitespace-nowrap font-mono text-xs text-slate-700">{col.type}</td>
                  <td className="whitespace-nowrap text-xs text-slate-600">{col.nullable ? '是' : '否'}</td>
                  <td className="whitespace-nowrap text-xs text-slate-600">{col.key || '—'}</td>
                  <td className="whitespace-nowrap font-mono text-xs text-slate-700">
                    {col.default === null ? (
                      <span className="italic text-slate-400">NULL</span>
                    ) : col.default === '' ? (
                      '\u00a0'
                    ) : (
                      col.default
                    )}
                  </td>
                  <td className="whitespace-nowrap text-xs text-slate-600">{col.extra || '—'}</td>
                  <td className="max-w-48 truncate text-xs text-slate-600" title={col.comment || undefined}>
                    {col.comment || '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section>
        <div className="mb-2 flex items-center justify-between">
          <h3 className="text-xs font-semibold tracking-wide text-slate-500">索引</h3>
          <span className="text-xs tabular-nums text-slate-400">{structure.indexes.length} 个索引</span>
        </div>
        {structure.indexes.length === 0 ? (
          <p className="rounded-lg bg-slate-50 px-4 py-6 text-center text-xs text-slate-400">该表没有索引</p>
        ) : (
          <div className="lp-scroll overflow-x-auto rounded-lg">
            <table className="lp-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>唯一</th>
                  <th>列 / 定义</th>
                </tr>
              </thead>
              <tbody>
                {structure.indexes.map((idx) => (
                  <tr key={idx.name}>
                    <td className="whitespace-nowrap font-mono text-xs font-medium text-slate-900">{idx.name}</td>
                    <td className="whitespace-nowrap">
                      {idx.unique ? <Badge tone="blue">唯一</Badge> : <span className="text-xs text-slate-400">—</span>}
                    </td>
                    <td
                      className="max-w-96 truncate font-mono text-xs text-slate-700"
                      title={idx.columns.length > 0 ? idx.definition || idx.columns.join(', ') : idx.definition}
                    >
                      {idx.columns.length > 0 ? idx.columns.join(', ') : idx.definition}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  )
}
