import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Clock, Eye, KeyRound, Plus, Search, Trash2 } from 'lucide-react'
import { useCallback, useState, type FormEvent } from 'react'
import { redisApi, redisQk, type RedisKeyInfo } from '../../../api/database-redis'
import { Badge } from '../../ui/Badge'
import { Button, IconButton } from '../../ui/Button'
import { Card, CardHeader } from '../../ui/Card'
import { ConfirmDialog } from '../../ui/ConfirmDialog'
import { DataTable } from '../../ui/DataTable'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Select } from '../../ui/Select'
import { SkeletonRows } from '../../ui/Skeleton'
import { useToast } from '../../ui/Toast'
import { RedisAddKeyDialog } from './AddKeyDialog'
import { RedisKeyDetailDrawer, redisKeyTypeMeta } from './KeyDetailDrawer'
import { RedisTtlDialog } from './TtlDialog'
import { formatTtl } from './ttl'

const COUNT_OPTIONS = [20, 50, 100]

export interface RedisKeysCardProps {
  serverId: number
}

/** 详情区块二:键浏览(SCAN 游标分页 + match 模式搜索 + 查看 / 改 TTL / 删除) */
export function RedisKeysCard({ serverId }: RedisKeysCardProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  // 输入态与已提交态分离:提交后才触发查询
  const [matchInput, setMatchInput] = useState('*')
  const [match, setMatch] = useState('*')
  const [count, setCount] = useState(50)
  const [cursor, setCursor] = useState('0')

  const [viewTarget, setViewTarget] = useState<RedisKeyInfo | null>(null)
  const [ttlTarget, setTtlTarget] = useState<RedisKeyInfo | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<RedisKeyInfo | null>(null)
  const [addOpen, setAddOpen] = useState(false)

  const keysQuery = useQuery({
    queryKey: redisQk.keys(serverId, cursor, match, count),
    queryFn: () => redisApi.listKeys(serverId, { cursor, match, count }),
    // 翻页/搜索时保留上一页数据,避免表格闪空
    placeholderData: (prev) => prev,
  })

  const deleteMutation = useMutation({
    mutationFn: (name: string) => redisApi.deleteKey(serverId, name),
    onSuccess: (_data, name) => {
      void queryClient.invalidateQueries({ queryKey: redisQk.keysAll(serverId) })
      void queryClient.invalidateQueries({ queryKey: redisQk.stats(serverId) })
      void queryClient.invalidateQueries({ queryKey: redisQk.key(serverId, name) })
      setDeleteTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const submitSearch = useCallback(
    (e: FormEvent) => {
      e.preventDefault()
      setMatch(matchInput.trim() || '*')
      setCursor('0')
    },
    [matchInput],
  )

  const handleCountChange = useCallback((value: number) => {
    setCount(value)
    setCursor('0')
  }, [])

  const hasNext = keysQuery.data != null && keysQuery.data.cursor !== '0'
  const nextPage = useCallback(() => {
    const next = keysQuery.data?.cursor
    if (next && next !== '0') setCursor(next)
  }, [keysQuery.data?.cursor])

  const closeView = useCallback(() => setViewTarget(null), [])
  const closeTtl = useCallback(() => setTtlTarget(null), [])
  const closeDelete = useCallback(() => setDeleteTarget(null), [])
  const openAdd = useCallback(() => setAddOpen(true), [])
  const closeAdd = useCallback(() => setAddOpen(false), [])
  const confirmDelete = useCallback(() => {
    if (deleteTarget) deleteMutation.mutate(deleteTarget.name)
  }, [deleteMutation, deleteTarget])

  const keys = keysQuery.data?.keys ?? []
  const searching = match !== '*'

  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="键"
      />
      <form className="flex flex-wrap items-end justify-between gap-3 px-5 py-4" onSubmit={submitSearch}>
        <div className="flex flex-wrap items-end gap-2">
          <div className="w-64 max-w-full">
            <label htmlFor={`redis-keys-match-${serverId}`} className="lp-label">
              匹配模式
            </label>
            <input
              id={`redis-keys-match-${serverId}`}
              className="lp-input font-mono text-xs"
              placeholder="如:user:*(* 匹配全部)"
              value={matchInput}
              spellCheck={false}
              onChange={(e) => setMatchInput(e.target.value)}
            />
          </div>
          <div className="w-28">
            <label htmlFor={`redis-keys-count-${serverId}`} className="lp-label">
              每页数量
            </label>
            <Select
              id={`redis-keys-count-${serverId}`}
              value={String(count)}
              onChange={(v) => handleCountChange(Number(v))}
            >
              {COUNT_OPTIONS.map((option) => (
                <option key={option} value={option}>
                  {option}
                </option>
              ))}
            </Select>
          </div>
          <Button type="submit" size="md" variant="primary">
            <Search className="size-3.5" />
            搜索
          </Button>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          {searching ? (
            <p className="text-xs text-slate-400">
              当前模式:<span className="font-mono text-slate-600">{match}</span>
            </p>
          ) : null}
          <Button type="button" variant="primary" onClick={openAdd}>
            <Plus className="size-3.5" />
            添加键
          </Button>
        </div>
      </form>

      {keysQuery.isPending ? (
        <SkeletonRows rows={5} />
      ) : keysQuery.isError ? (
        <ErrorState
          message={`键列表加载失败:${keysQuery.error instanceof Error ? keysQuery.error.message : '未知错误'}`}
          onRetry={() => void keysQuery.refetch()}
        />
      ) : keys.length === 0 ? (
        <EmptyState
          icon={KeyRound}
          title={searching ? '没有匹配的键' : '实例中没有键'}
          description={
            searching ? '换个匹配模式再试,或清除搜索查看全部键' : '写入数据后即可在此浏览与管理键,或点击「添加键」手动写入'
          }
        />
      ) : (
        <div className="lp-scroll overflow-x-auto">
          <DataTable
            data={keys}
            rowKey={(info) => info.name}
            columns={[
              {
                id: 'name',
                header: '名称',
                accessor: (info) => info.name,
                cellClassName: 'max-w-64 truncate font-mono text-xs font-medium text-slate-900',
                cell: (info) => <span title={info.name}>{info.name}</span>,
              },
              {
                id: 'type',
                header: '类型',
                accessor: (info) => info.type,
                cell: (info) => {
                  const typeMeta = redisKeyTypeMeta[info.type] ?? { label: info.type, tone: 'slate' as const }
                  return <Badge tone={typeMeta.tone}>{typeMeta.label}</Badge>
                },
              },
              {
                id: 'ttl',
                header: 'TTL',
                accessor: (info) => info.ttlSeconds,
                cellClassName: 'whitespace-nowrap text-xs text-slate-600',
                cell: (info) => (
                  <Badge tone={info.ttlSeconds < 0 ? 'slate' : 'blue'}>{formatTtl(info.ttlSeconds)}</Badge>
                ),
              },
              {
                id: 'actions',
                header: '操作',
                headerClassName: 'text-right',
                cell: (info) => (
                  <div className="flex justify-end gap-0.5">
                    <IconButton label={`查看键值 ${info.name}`} onClick={() => setViewTarget(info)}>
                      <Eye className="size-4" />
                    </IconButton>
                    <IconButton label={`修改 TTL ${info.name}`} onClick={() => setTtlTarget(info)}>
                      <Clock className="size-4" />
                    </IconButton>
                    <IconButton label={`删除键 ${info.name}`} tone="danger" onClick={() => setDeleteTarget(info)}>
                      <Trash2 className="size-4" />
                    </IconButton>
                  </div>
                ),
              },
            ]}
          />
        </div>
      )}

      <div className="flex items-center justify-between gap-3 border-t border-hairline px-5 py-3">
        <p className="text-xs text-slate-400">
          本页 {keys.length} 条{hasNext ? ' · 还有更多键' : ' · 已到末页'}
        </p>
        <Button
          size="sm"
          variant="secondary"
          disabled={!hasNext || keysQuery.isFetching}
          loading={keysQuery.isFetching}
          onClick={nextPage}
        >
          下一页
          <ChevronRight className="size-3.5" />
        </Button>
      </div>

      {addOpen ? (
        <RedisAddKeyDialog open serverId={serverId} onClose={closeAdd} />
      ) : null}

      {viewTarget ? (
        <RedisKeyDetailDrawer serverId={serverId} name={viewTarget.name} onClose={closeView} />
      ) : null}

      {ttlTarget ? (
        <RedisTtlDialog
          open
          serverId={serverId}
          name={ttlTarget.name}
          currentTtl={ttlTarget.ttlSeconds}
          onClose={closeTtl}
        />
      ) : null}

      <ConfirmDialog
        open={deleteTarget !== null}
        title={`删除键「${deleteTarget?.name ?? ''}」`}
        description="将执行 DEL 立即删除该键及其值,不可恢复。"
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={confirmDelete}
        onClose={closeDelete}
      />
    </Card>
  )
}
