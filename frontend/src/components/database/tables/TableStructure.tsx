import type { DbTableStructure } from '../../../api/database'
import { Badge } from '../../ui/Badge'
import { DataTable } from '../../ui/DataTable'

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
          <DataTable
            data={structure.columns}
            rowKey={(col) => col.name}
            empty="暂无字段"
            columns={[
              {
                id: 'name',
                header: '字段',
                accessor: (col) => col.name,
                cellClassName: 'whitespace-nowrap font-mono text-xs font-medium text-slate-900',
                cell: (col) => (
                  <span className="inline-flex items-center gap-1.5">
                    {col.name}
                    {pkNames.has(col.name) ? <Badge tone="blue">PK</Badge> : null}
                  </span>
                ),
              },
              {
                id: 'type',
                header: '类型',
                accessor: (col) => col.type,
                cellClassName: 'whitespace-nowrap font-mono text-xs text-slate-700',
                cell: (col) => col.type,
              },
              {
                id: 'nullable',
                header: '空',
                accessor: (col) => col.nullable,
                cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                cell: (col) => (col.nullable ? '是' : '否'),
              },
              {
                id: 'key',
                header: '键',
                accessor: (col) => col.key,
                cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                cell: (col) => col.key || '—',
              },
              {
                id: 'default',
                header: '默认值',
                accessor: (col) => col.default,
                cellClassName: 'whitespace-nowrap font-mono text-xs text-slate-700',
                cell: (col) =>
                  col.default === null ? (
                    <span className="italic text-slate-400">NULL</span>
                  ) : col.default === '' ? (
                    '\u00a0'
                  ) : (
                    col.default
                  ),
              },
              {
                id: 'extra',
                header: '额外',
                accessor: (col) => col.extra,
                cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                cell: (col) => col.extra || '—',
              },
              {
                id: 'comment',
                header: '注释',
                accessor: (col) => col.comment,
                cellClassName: 'max-w-48 truncate text-xs text-slate-600',
                cell: (col) => <span title={col.comment || undefined}>{col.comment || '—'}</span>,
              },
            ]}
          />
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
            <DataTable
              data={structure.indexes}
              rowKey={(idx) => idx.name}
              columns={[
                {
                  id: 'name',
                  header: '名称',
                  accessor: (idx) => idx.name,
                  cellClassName: 'whitespace-nowrap font-mono text-xs font-medium text-slate-900',
                  cell: (idx) => idx.name,
                },
                {
                  id: 'unique',
                  header: '唯一',
                  accessor: (idx) => idx.unique,
                  cellClassName: 'whitespace-nowrap',
                  cell: (idx) =>
                    idx.unique ? <Badge tone="blue">唯一</Badge> : <span className="text-xs text-slate-400">—</span>,
                },
                {
                  id: 'columns',
                  header: '列 / 定义',
                  accessor: (idx) => (idx.columns.length > 0 ? idx.columns.join(', ') : idx.definition),
                  cellClassName: 'max-w-96 truncate font-mono text-xs text-slate-700',
                  cell: (idx) => (
                    <span
                      title={idx.columns.length > 0 ? idx.definition || idx.columns.join(', ') : idx.definition}
                    >
                      {idx.columns.length > 0 ? idx.columns.join(', ') : idx.definition}
                    </span>
                  ),
                },
              ]}
            />
          </div>
        )}
      </section>
    </div>
  )
}
