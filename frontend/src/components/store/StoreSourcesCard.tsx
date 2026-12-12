import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { GitBranch, Plus } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError } from '../../api/client'
import {
  storeAdminQk,
  storeQk,
  storeSourceApi,
  type StoreSource,
} from '../../api/store'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { ConfirmDialog } from '../ui/ConfirmDialog'
import { EmptyState } from '../ui/EmptyState'
import { ErrorState } from '../ui/ErrorState'
import { SkeletonRows } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { StoreSourceForm } from './StoreSourceForm'
import { StoreSourceRow } from './StoreSourceRow'

/** 存在同步中的源时 5 秒轮询(先例:SysStoreSection 动态 refetchInterval) */
const SYNC_POLL_MS = 5000

/** 空态引导:1Panel 官方应用商店源 */
const OFFICIAL_SOURCE_URL = 'https://github.com/1Panel-dev/appstore.git'

const EMPTY_SYNCING_IDS: ReadonlySet<number> = new Set()

/**
 * 「应用源」管理卡:添加外部应用商店源(1Panel 格式 git 仓库)、触发同步、删除。
 * 同步为异步任务:202 后本地置 syncing 开启轮询,状态回到 ok/error 时
 * 失效管理端与用户侧商店应用列表(导入的应用要出现在商店里)。
 */
export function StoreSourcesCard() {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const sourcesQuery = useQuery({
    queryKey: storeAdminQk.sources,
    queryFn: storeSourceApi.list,
    // 仅存在同步中的源时轮询,全部结束自动停止
    refetchInterval: (query) =>
      query.state.data?.some((s) => s.status === 'syncing') ? SYNC_POLL_MS : false,
  })
  const sources = sourcesQuery.data ?? []

  // 添加表单:defaultGitUrl 供空态「使用官方源」预填,按需挂载即重置
  const [formOpen, setFormOpen] = useState(false)
  const [formGitUrl, setFormGitUrl] = useState('')
  const [removeTarget, setRemoveTarget] = useState<StoreSource | null>(null)

  const syncMutation = useMutation({
    mutationFn: (source: StoreSource) => storeSourceApi.sync(source.id),
    onSuccess: (_data, source) => {
      // 202 已受理:本地先置 syncing,轮询随之开启;状态流转由轮询接力
      queryClient.setQueryData<StoreSource[]>(storeAdminQk.sources, (prev) =>
        prev
          ? prev.map((s) => (s.id === source.id ? { ...s, status: 'syncing' as const } : s))
          : prev,
      )
      toast(`已开始同步「${source.name}」,进度可在任务中心查看`, 'info')
    },
    onError: (err, source) => {
      // 409(该源已在同步中,本地状态滞后)等:展示后端 message 并刷新对齐
      toast(err instanceof Error ? err.message : `同步「${source.name}」失败,请重试`, 'error')
      if (err instanceof ApiError && err.status === 409) {
        void queryClient.invalidateQueries({ queryKey: storeAdminQk.sources })
      }
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (source: StoreSource) => storeSourceApi.remove(source.id),
    onSuccess: (_data, source) => {
      toast(`源「${source.name}」已删除,已导入的应用会保留`, 'success')
      setRemoveTarget(null)
      void queryClient.invalidateQueries({ queryKey: storeAdminQk.sources })
    },
    onError: (err, source) => {
      toast(err instanceof Error ? err.message : `删除「${source.name}」失败,请重试`, 'error')
    },
  })

  // 同步完成检测:上一轮 syncing、本轮已离开的源 → 商店列表(管理端 + 用户侧)失效重拉
  const syncingIdsRef = useRef<ReadonlySet<number>>(EMPTY_SYNCING_IDS)
  const sourcesData = sourcesQuery.data
  useEffect(() => {
    if (!sourcesData) return
    const syncing = new Set(
      sourcesData.filter((s) => s.status === 'syncing').map((s) => s.id),
    )
    const prev = syncingIdsRef.current
    if (prev.size > 0 && [...prev].some((id) => !syncing.has(id))) {
      void queryClient.invalidateQueries({ queryKey: storeAdminQk.apps })
      void queryClient.invalidateQueries({ queryKey: storeQk.apps })
    }
    syncingIdsRef.current = syncing
  }, [sourcesData, queryClient])

  const openCreate = useCallback(() => {
    setFormGitUrl('')
    setFormOpen(true)
  }, [])
  const openCreateOfficial = useCallback(() => {
    setFormGitUrl(OFFICIAL_SOURCE_URL)
    setFormOpen(true)
  }, [])
  const closeForm = useCallback(() => setFormOpen(false), [])
  const openRemove = useCallback((source: StoreSource) => setRemoveTarget(source), [])
  const closeRemove = useCallback(() => setRemoveTarget(null), [])

  // mutate 引用稳定(react-query v5),包一层 useCallback 供 memo 行组件消费
  const syncMutate = syncMutation.mutate
  const handleSync = useCallback((source: StoreSource) => syncMutate(source), [syncMutate])

  // 非管理员触达:403 静默隐藏本卡(外层 apps 查询 403 会隐藏整个 tab)
  if (sourcesQuery.isError) {
    const err = sourcesQuery.error
    if (err instanceof ApiError && err.status === 403) return null
    return (
      <Card className="overflow-hidden">
        <CardHeader title="应用源" description="添加外部应用商店源并同步到商店目录" />
        <ErrorState
          message={`应用源加载失败:${err instanceof Error ? err.message : '未知错误'}`}
          onRetry={() => void sourcesQuery.refetch()}
        />
      </Card>
    )
  }

  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="应用源"
        description="添加 1Panel 格式的外部应用商店源,同步后应用自动进入商店目录"
        actions={
          <Button size="sm" variant="primary" onClick={openCreate}>
            <Plus className="size-3.5" aria-hidden />
            添加源
          </Button>
        }
      />

      {formOpen ? <StoreSourceForm defaultGitUrl={formGitUrl} onClose={closeForm} /> : null}

      {sourcesQuery.isPending ? (
        <SkeletonRows rows={3} />
      ) : sources.length === 0 && !formOpen ? (
        <EmptyState
          icon={GitBranch}
          title="暂无应用源"
          description={`添加外部应用商店源并同步,即可批量导入应用。可先使用 1Panel 官方源:${OFFICIAL_SOURCE_URL}`}
          action={
            <Button variant="primary" size="sm" onClick={openCreateOfficial}>
              <Plus className="size-3.5" aria-hidden />
              使用官方源
            </Button>
          }
        />
      ) : sources.length > 0 ? (
        <ul className="divide-y divide-hairline">
          {sources.map((source) => (
            <StoreSourceRow key={source.id} source={source} onSync={handleSync} onDelete={openRemove} />
          ))}
        </ul>
      ) : null}

      <ConfirmDialog
        open={removeTarget != null}
        title={`删除应用源「${removeTarget?.name ?? ''}」`}
        description="仅移除该源记录,已导入的应用会保留在商店目录,可在下方「应用管理」中继续维护。"
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (removeTarget) deleteMutation.mutate(removeTarget)
        }}
        onClose={closeRemove}
      />
    </Card>
  )
}
