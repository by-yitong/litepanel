import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Cable, Database, Lock, Pencil, Plus, ServerCog } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'

import { useMe } from '../../../hooks/useMe'
import { useDetectLocal } from '../../../hooks/useDetectLocal'
import { redisApi, redisQk, type RedisServer } from '../../../api/database-redis'
import { sysstoreApi, sysstoreQk } from '../../../api/sysstore'
import { ConnInfoDrawer } from '../ConnInfoDrawer'
import { GUIDE_APP_IDS, InstallGuideCard, InstallGuideSkeleton } from '../InstallGuideCard'
import { LocalConnectCard } from '../LocalConnectCard'
import { serverKindMeta } from '../meta'
import { StatusChip } from '../StatusChip'
import { SysInstallDrawer } from '../../sysstore/SysInstallDrawer'
import { Badge } from '../../ui/Badge'
import { Button } from '../../ui/Button'
import { Card } from '../../ui/Card'
import { ConfirmDialog } from '../../ui/ConfirmDialog'
import { EmptyState } from '../../ui/EmptyState'
import { ErrorState } from '../../ui/ErrorState'
import { Select } from '../../ui/Select'
import { Skeleton } from '../../ui/Skeleton'
import { useToast } from '../../ui/Toast'
import { RedisInfoDialog } from './RedisInfoDialog'
import { RedisKeysCard } from './KeysCard'
import { RedisServerCard, redisServerTarget } from './ServerCard'
import { RedisServerDialog, type RedisServerDialogMode } from './ServerDialog'

/** 实例网格骨架 */
function RedisGridSkeleton() {
  return (
    <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
      {Array.from({ length: 3 }, (_, i) => (
        <Card key={i} className="p-5">
          <Skeleton className="h-5 w-2/3" />
          <Skeleton className="mt-3 h-4 w-1/2" />
          <Skeleton className="mt-8 h-8 w-full" />
        </Card>
      ))}
    </div>
  )
}

/**
 * Redis tab(admin-only):默认直接进入本机实例的详情
 * (header 右侧 Redis 状态 chip 点击弹窗看全部 INFO 指标,视图内只保留键浏览),
 * 多实例经头部切换器切换;实例卡片网格经「管理服务器」进入,「返回实例详情」回到默认视图。
 * 普通用户进入显示空态提示,不发请求。
 */
export function RedisTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { isAdmin } = useMe()

  const serversQuery = useQuery({
    queryKey: redisQk.servers,
    queryFn: redisApi.listServers,
    // admin-only 接口:非 admin 不发请求,避免 403 噪音
    enabled: isAdmin === true,
  })

  /** 默认视图当前实例 id;null = 未手动选择(自动落到本机) */
  const [selectedId, setSelectedId] = useState<number | null>(null)
  /** 实例网格层(经「管理服务器」进入;无本机实例时为默认层) */
  const [gridOpen, setGridOpen] = useState(false)
  const [serverDialogOpen, setServerDialogOpen] = useState(false)
  /** 弹窗形态:remote = 添加/编辑远程实例;local = 接入本机(编辑 local 记录时自动切换) */
  const [dialogMode, setDialogMode] = useState<RedisServerDialogMode>('remote')
  const [editTarget, setEditTarget] = useState<RedisServer | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<RedisServer | null>(null)
  /** 连接信息抽屉目标(kind=local;null = 关闭) */
  const [connTarget, setConnTarget] = useState<RedisServer | null>(null)
  const [installOpen, setInstallOpen] = useState(false)
  /** 实例详情弹窗(header 右侧 Redis 状态 chip 驱动) */
  const [infoOpen, setInfoOpen] = useState(false)

  const servers = useMemo(() => serversQuery.data ?? [], [serversQuery.data])
  const localServer = useMemo(() => servers.find((s) => s.kind === 'local') ?? null, [servers])
  const hasLocalServer = localServer !== null
  /** 默认视图当前实例:未手动选择时为本机;无本机且未选择时为 null(走网格流程) */
  const activeServer = useMemo(
    () => (selectedId === null ? localServer : servers.find((s) => s.id === selectedId) ?? null),
    [servers, selectedId, localServer],
  )
  // INFO 指标(tab 层):header 状态 chip 与详情弹窗共用;与 RedisStatsCards 内部查询
  // 同 redisQk.stats(serverId) 键,弹窗打开时直接命中缓存不重复请求
  const statsServerId = activeServer?.id ?? null
  const statsQuery = useQuery({
    queryKey: redisQk.stats(statsServerId ?? 0),
    queryFn: () => redisApi.stats(statsServerId as number),
    enabled: statsServerId !== null,
  })
  /** chip 状态映射:检测中(slate,无版本)/ 未连接(red,mono 文案)/ 运行中(emerald + 版本) */
  const chipState = statsQuery.isPending
    ? { tone: 'slate' as const, pulse: false, version: undefined }
    : statsQuery.isError
      ? { tone: 'red' as const, pulse: false, version: '未连接' }
      : { tone: 'emerald' as const, pulse: true, version: statsQuery.data?.version || undefined }
  /** 切换器选项:本机置顶,其余按列表顺序 */
  const switcherServers = useMemo(
    () => [...servers.filter((s) => s.kind === 'local'), ...servers.filter((s) => s.kind !== 'local')],
    [servers],
  )

  // 本机探测:admin-only 接口,非 admin 不发(与 servers 查询同一 enabled 模式);
  // 列表已加载且尚无 local 记录时才探测(三 tab 共用一次查询)
  const detectQuery = useDetectLocal(isAdmin === true && serversQuery.isSuccess && !hasLocalServer)
  /** 提示卡:无 local 记录且探测到本机 6379 端口开放(探测失败静默不展示) */
  const showLocalConnect =
    isAdmin === true && serversQuery.isSuccess && !hasLocalServer && detectQuery.data?.redis === true

  // 首次使用引导判定:admin + 无任何接入记录 + 本机端口未开放 + 商店未安装该软件
  const guideCandidate = isAdmin === true && serversQuery.isSuccess && servers.length === 0
  const portClosed = detectQuery.data?.redis === false
  // 商店目录与软件商店页共用同一查询键(同 key 复用);仅引导候选且端口未开放时订阅,
  // 存在「安装中」记录时 3s 轮询直到翻到已安装 / 失败
  const storeQuery = useQuery({
    queryKey: sysstoreQk.apps,
    queryFn: sysstoreApi.list,
    enabled: guideCandidate && portClosed,
    refetchInterval: (query) =>
      query.state.data?.some((a) => a.installed?.status === 'installing') ? 3000 : false,
  })
  const guideApp = useMemo(
    () => storeQuery.data?.find((a) => a.id === GUIDE_APP_IDS.redis) ?? null,
    [storeQuery.data],
  )
  /** installed 才算已装;安装中 / 失败 / 未装 → 引导卡照常(可再次打开抽屉) */
  const appInstalled = guideApp?.installed?.status === 'installed'
  const showInstallGuide = guideCandidate && portClosed && storeQuery.isSuccess && !appInstalled
  /** 判定进行中(探测或商店目录未返回):展示引导骨架,避免空态闪烁 */
  const guideDeciding =
    guideCandidate && (detectQuery.isPending || (portClosed && storeQuery.isPending))
  const guideVisible = guideCandidate && (showInstallGuide || guideDeciding)

  // 商店状态翻到已安装 → 失效 servers,后端在本次列表请求自动生成本机接入记录,
  // servers 变化后引导条件不再成立,页面自动回到正常列表
  const installedNow = guideApp?.installed?.status === 'installed'
  useEffect(() => {
    if (installedNow) void queryClient.invalidateQueries({ queryKey: redisQk.servers })
  }, [installedNow, queryClient])

  // 列表刷新后选中实例已不存在(被删除)→ 回退到本机(无本机则回网格层)
  useEffect(() => {
    if (
      selectedId !== null &&
      !serversQuery.isPending &&
      !serversQuery.isError &&
      !servers.some((s) => s.id === selectedId)
    ) {
      setSelectedId(null)
    }
  }, [selectedId, serversQuery.isPending, serversQuery.isError, servers])

  const openCreate = useCallback(() => {
    setEditTarget(null)
    setDialogMode('remote')
    setServerDialogOpen(true)
  }, [])
  const openConnectLocal = useCallback(() => {
    setEditTarget(null)
    setDialogMode('local')
    setServerDialogOpen(true)
  }, [])
  const openEdit = useCallback((server: RedisServer) => {
    setEditTarget(server)
    setDialogMode(server.kind === 'local' ? 'local' : 'remote')
    setServerDialogOpen(true)
  }, [])
  const closeServerDialog = useCallback(() => setServerDialogOpen(false), [])
  const closeDelete = useCallback(() => setDeleteTarget(null), [])

  const openDetail = useCallback((server: RedisServer) => {
    setSelectedId(server.id)
    setGridOpen(false)
    setInfoOpen(false)
  }, [])
  /** 默认视图头部切换器:切换当前实例 */
  const switchServer = useCallback((id: number) => {
    if (!Number.isFinite(id)) return
    setSelectedId(id)
    setInfoOpen(false)
  }, [])
  /** 网格层「返回实例详情」:回到默认视图(未选实例时为本机) */
  const backToDefaultView = useCallback(() => setGridOpen(false), [])
  /** 默认视图「返回列表」(无本机时从网格选中的远程实例):回网格层 */
  const backToGrid = useCallback(() => {
    setSelectedId(null)
    setGridOpen(true)
  }, [])
  const openGrid = useCallback(() => setGridOpen(true), [])
  const openConnInfo = useCallback((server: RedisServer) => setConnTarget(server), [])
  const closeConnInfo = useCallback(() => setConnTarget(null), [])
  const openInfo = useCallback(() => setInfoOpen(true), [])
  const closeInfo = useCallback(() => setInfoOpen(false), [])
  const openInstall = useCallback(() => setInstallOpen(true), [])
  const closeInstall = useCallback(() => setInstallOpen(false), [])

  const deleteMutation = useMutation({
    mutationFn: (id: number) => redisApi.deleteServer(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: redisQk.servers })
      setDeleteTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const confirmDelete = useCallback(() => {
    if (deleteTarget) deleteMutation.mutate(deleteTarget.id)
  }, [deleteMutation, deleteTarget])

  // ---------- 普通用户:整套 admin-only,空态提示 ----------

  if (isAdmin !== true) {
    return (
      <Card>
        <EmptyState
          icon={Lock}
          title="Redis 管理需要管理员权限"
          description="实例接入与键管理仅管理员可用,可切换到其他类型查看数据库。"
        />
      </Card>
    )
  }

  // ---------- 第零层:首次使用引导(整体替换列表区域) ----------

  if (guideVisible) {
    return (
      <div className="space-y-4">
        {showInstallGuide ? (
          <InstallGuideCard
            engineLabel="Redis"
            canInstall={guideApp !== null}
            remoteLabel="添加远程实例"
            onInstall={openInstall}
            onAddRemote={openCreate}
          />
        ) : (
          <InstallGuideSkeleton />
        )}
        {installOpen && guideApp ? (
          <SysInstallDrawer key={guideApp.id} app={guideApp} onClose={closeInstall} />
        ) : null}
        <RedisServerDialog open={serverDialogOpen} server={editTarget} onClose={closeServerDialog} />
      </div>
    )
  }

  // ---------- 服务器列表加载中(避免默认视图 / 网格层之间闪烁) ----------

  if (serversQuery.isPending) {
    return <RedisGridSkeleton />
  }

  // ---------- 默认视图:实例详情(有激活实例且未打开网格层) ----------

  if (activeServer && !gridOpen) {
    const kindMeta = serverKindMeta[activeServer.kind] ?? serverKindMeta.remote
    return (
      <div className="space-y-4">
        {hasLocalServer ? null : (
          <div>
            <Button size="sm" variant="ghost" onClick={backToGrid}>
              <ArrowLeft className="size-3.5" />
              返回列表
            </Button>
          </div>
        )}

        <header className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-xl font-semibold tracking-tight text-slate-900">{activeServer.name}</h2>
              <Badge tone={kindMeta.tone}>{kindMeta.label}</Badge>
              {switcherServers.length > 1 ? (
                <Select
                  value={String(activeServer.id)}
                  onChange={(v) => switchServer(Number(v))}
                  ariaLabel="切换 Redis 实例"
                  className="w-44"
                >
                  {switcherServers.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.kind === 'local' ? '本机' : s.name}
                    </option>
                  ))}
                </Select>
              ) : null}
            </div>
            <p className="mt-1 break-all font-mono text-xs text-slate-500" title={kindMeta.hint}>
              {redisServerTarget(activeServer)}
            </p>
            {activeServer.remark ? <p className="mt-1 text-xs text-slate-400">{activeServer.remark}</p> : null}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            <StatusChip
              label="Redis"
              title="Redis 状态与详情"
              tone={chipState.tone}
              pulse={chipState.pulse}
              version={chipState.version}
              onClick={openInfo}
            />
            {activeServer.kind === 'local' ? (
              <Button size="sm" variant="secondary" onClick={() => openConnInfo(activeServer)}>
                <Cable className="size-3.5" />
                连接信息
              </Button>
            ) : null}
            <Button size="sm" variant="secondary" onClick={() => openEdit(activeServer)}>
              <Pencil className="size-3.5" />
              编辑
            </Button>
            <Button size="sm" variant="secondary" onClick={openGrid}>
              <ServerCog className="size-3.5" />
              管理服务器
            </Button>
          </div>
        </header>

        {/* Redis 实例详情弹窗(header 状态 chip 驱动;INFO 指标收进弹窗,视图只留键浏览) */}
        {activeServer ? (
          <RedisInfoDialog
            open={infoOpen && activeServer !== null}
            serverId={activeServer.id}
            onClose={closeInfo}
            onOpenConnInfo={() => openConnInfo(activeServer)}
          />
        ) : null}

        <RedisKeysCard serverId={activeServer.id} />

        <RedisServerDialog open={serverDialogOpen} server={editTarget} mode={dialogMode} onClose={closeServerDialog} />

        {connTarget ? (
          <ConnInfoDrawer
            engine="redis"
            serverId={connTarget.id}
            serverName={connTarget.name}
            fetchInfo={redisApi.connInfo}
            changePassword={redisApi.changePassword}
            onClose={closeConnInfo}
          />
        ) : null}
      </div>
    )
  }

  // ---------- 网格层:实例列表(无本机时的默认层;有本机时经「管理服务器」进入) ----------

  return (
    <div className="space-y-4">
      {hasLocalServer ? (
        <div>
          <Button size="sm" variant="ghost" onClick={backToDefaultView}>
            <ArrowLeft className="size-3.5" />
            返回实例详情
          </Button>
        </div>
      ) : null}

      <header className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-slate-500">
          Redis 服务器管理{servers.length > 0 ? ` · 共 ${servers.length} 个实例` : ''}
        </p>
        <Button variant="primary" onClick={openCreate}>
          <Plus className="size-4" />
          添加远程实例
        </Button>
      </header>

      {/* 本机服务未接入提示(无 local 记录且探测到端口) */}
      {showLocalConnect ? <LocalConnectCard engineLabel="Redis" onConnect={openConnectLocal} /> : null}

      {serversQuery.isPending ? (
        <RedisGridSkeleton />
      ) : serversQuery.isError ? (
        <Card>
          <ErrorState
            message={`实例列表加载失败:${serversQuery.error instanceof Error ? serversQuery.error.message : '未知错误'}`}
            onRetry={() => void serversQuery.refetch()}
          />
        </Card>
      ) : servers.length === 0 ? (
        <Card>
          <EmptyState
            icon={Database}
            title="暂无 Redis 实例"
            description="点击「添加远程实例」接入外部 Redis;本机已安装的服务会被自动检测,提示一键接入。"
            action={
              <Button variant="primary" onClick={openCreate}>
                <Plus className="size-4" />
                添加远程实例
              </Button>
            }
          />
        </Card>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
          {servers.map((server) => (
            <RedisServerCard
              key={server.id}
              server={server}
              onOpen={openDetail}
              onEdit={openEdit}
              onDelete={setDeleteTarget}
              onConnInfo={openConnInfo}
            />
          ))}
        </div>
      )}

      <RedisServerDialog open={serverDialogOpen} server={editTarget} onClose={closeServerDialog} />

      {connTarget ? (
        <ConnInfoDrawer
          engine="redis"
          serverId={connTarget.id}
          serverName={connTarget.name}
          fetchInfo={redisApi.connInfo}
          changePassword={redisApi.changePassword}
          onClose={closeConnInfo}
        />
      ) : null}

      <ConfirmDialog
        open={deleteTarget !== null}
        title={`移除实例「${deleteTarget?.name ?? ''}」`}
        description="仅删除面板中的接入记录,不影响 Redis 实例与其中的数据。"
        confirmText="确认移除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={confirmDelete}
        onClose={closeDelete}
      />
    </div>
  )
}
