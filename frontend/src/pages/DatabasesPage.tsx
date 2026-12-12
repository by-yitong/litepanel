import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Cable, Database, Plus, ServerCog } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'

import { useMe } from '../hooks/useMe'
import { useDetectLocal } from '../hooks/useDetectLocal'
import { dbApi, dbQk, type DbServer } from '../api/database'
import { sysstoreApi, sysstoreQk } from '../api/sysstore'
import { ConnInfoDrawer } from '../components/database/ConnInfoDrawer'
import { DatabasesCard } from '../components/database/DatabasesCard'
import type { DatabaseRow } from '../components/database/DatabaseTable'
import { GUIDE_APP_IDS, InstallGuideCard, InstallGuideSkeleton } from '../components/database/InstallGuideCard'
import { LocalConnectCard } from '../components/database/LocalConnectCard'
import { ServerInfoDialog } from '../components/database/ServerInfoDialog'
import { ServerCard } from '../components/database/ServerCard'
import { ServerDialog, type ServerDialogMode } from '../components/database/ServerDialog'
import { StatusChip } from '../components/database/StatusChip'
import { TableManager, type DbTableAdapter } from '../components/database/tables/TableManager'
import { DB_TYPE_TABS, serverKindMeta, serverTarget, type DbEngineKey } from '../components/database/meta'
import { PgTab } from '../components/database/pg/PgTab'
import { RedisTab } from '../components/database/redis/RedisTab'
import { SqliteTab } from '../components/database/sqlite/SqliteTab'
import { SysInstallDrawer } from '../components/sysstore/SysInstallDrawer'
import { Badge } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { Card } from '../components/ui/Card'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { Select } from '../components/ui/Select'
import { Skeleton } from '../components/ui/Skeleton'
import { Tabs, TabsList, TabsTrigger } from '../components/ui/Tabs'
import { useToast } from '../components/ui/Toast'

/** 服务器网格骨架 */
function ServerGridSkeleton() {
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
 * MySQL tab:有本机(local)服务器时默认直达库管理视图(宝塔式):
 * 头部「MySQL 数据库」+ 服务器切换器(本机默认选中 + 各远程),
 * 工具栏右侧「MySQL 状态 chip(admin,含版本号,点击开服务详情弹窗)/
 * 添加数据库 / 连接信息(仅本机)/ 管理服务器(admin)」,库表格置顶。
 * 无本机服务器时保持原流程(引导卡 / 未接入提示卡 / 服务器网格),
 * 网格层经「管理服务器」进入,「返回数据库列表」回到默认视图。
 */
function MySqlTab() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { isAdmin } = useMe()

  const serversQuery = useQuery({ queryKey: dbQk.servers, queryFn: dbApi.listServers })

  /** 默认视图当前服务器 id;null = 未手动选择(自动落到本机) */
  const [selectedId, setSelectedId] = useState<number | null>(null)
  /** 服务器网格层(admin 经「管理服务器」进入;无本机时为默认层) */
  const [gridOpen, setGridOpen] = useState(false)
  /** 新建库弹窗(工具栏「添加数据库」驱动,DatabaseTable 内受控挂载) */
  const [createDbOpen, setCreateDbOpen] = useState(false)
  const [serverDialogOpen, setServerDialogOpen] = useState(false)
  /** 弹窗形态:remote = 添加/编辑远程服务器;local = 接入本机(编辑 local 记录时自动切换) */
  const [dialogMode, setDialogMode] = useState<ServerDialogMode>('remote')
  const [editTarget, setEditTarget] = useState<DbServer | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<DbServer | null>(null)
  /** 服务详情弹窗(header 右侧 MySQL 状态 chip 驱动) */
  const [infoOpen, setInfoOpen] = useState(false)
  /** 连接信息抽屉目标(kind=local;null = 关闭) */
  const [connTarget, setConnTarget] = useState<DbServer | null>(null)
  const [installOpen, setInstallOpen] = useState(false)
  /** 表级管理层目标库(v0.8;设置时整层渲染 TableManager) */
  const [manageTarget, setManageTarget] = useState<DatabaseRow | null>(null)

  const servers = useMemo(() => serversQuery.data ?? [], [serversQuery.data])
  const localServer = useMemo(() => servers.find((s) => s.kind === 'local') ?? null, [servers])
  const hasLocalServer = localServer !== null
  /** 默认视图当前服务器:未手动选择时为本机;无本机且未选择时为 null(走网格流程) */
  const activeServer = useMemo(
    () => (selectedId === null ? localServer : servers.find((s) => s.id === selectedId) ?? null),
    [servers, selectedId, localServer],
  )
  /** 切换器选项:本机置顶,其余按列表顺序 */
  const switcherServers = useMemo(
    () => [...servers.filter((s) => s.kind === 'local'), ...servers.filter((s) => s.kind !== 'local')],
    [servers],
  )

  // 本机探测:admin、列表已加载且尚无 local 记录时才发(三 tab 共用一次查询)
  const detectQuery = useDetectLocal(isAdmin === true && serversQuery.isSuccess && !hasLocalServer)
  /** 提示卡:无 local 记录且探测到本机 3306 端口开放(探测失败静默不展示) */
  const showLocalConnect =
    isAdmin === true && serversQuery.isSuccess && !hasLocalServer && detectQuery.data?.mysql === true

  // 首次使用引导判定:admin + 无任何接入记录 + 本机端口未开放 + 商店未安装该软件
  const guideCandidate = isAdmin === true && serversQuery.isSuccess && servers.length === 0
  const portClosed = detectQuery.data?.mysql === false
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
    () => storeQuery.data?.find((a) => a.id === GUIDE_APP_IDS.mysql) ?? null,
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
    if (installedNow) void queryClient.invalidateQueries({ queryKey: dbQk.servers })
  }, [installedNow, queryClient])

  // 列表刷新后选中服务器已不存在(被删除)→ 回退到本机(无本机则回网格层)
  useEffect(() => {
    if (
      selectedId !== null &&
      !serversQuery.isPending &&
      !serversQuery.isError &&
      !servers.some((s) => s.id === selectedId)
    ) {
      setSelectedId(null)
      setManageTarget(null)
    }
  }, [selectedId, serversQuery.isPending, serversQuery.isError, servers])

  // 表级管理 adapter(依赖仅原始值,引用稳定)
  const manageServerId = activeServer?.id ?? null
  const manageDbName = manageTarget?.name ?? null
  const manageAdapter = useMemo<DbTableAdapter | null>(() => {
    if (manageServerId === null || manageDbName === null) return null
    const serverId = manageServerId
    const dbName = manageDbName
    return {
      engine: 'mysql',
      listTables: () => dbApi.listTables(serverId, dbName),
      getStructure: (table) => dbApi.getTableStructure(serverId, dbName, table),
      getRows: (table, page, pageSize, sort) =>
        dbApi.getTableRows(serverId, dbName, table, {
          page,
          pageSize,
          sort: sort?.column,
          order: sort?.order,
        }),
      // 条件查询(v0.9.x;TableManager 据此显隐「查询」入口)
      queryTable: (table, payload) => dbApi.queryTable(serverId, dbName, table, payload),
      insertRow: (table, values) => dbApi.insertRow(serverId, dbName, { table, values }),
      updateRow: (table, pk, values) => dbApi.updateRow(serverId, dbName, { table, pk, values }),
      deleteRow: (table, pk) => dbApi.deleteRow(serverId, dbName, { table, pk }),
      exportDb: (table) => dbApi.exportDatabase(serverId, dbName, table),
      importDb: async (file) => {
        const result = await dbApi.importDatabase(serverId, dbName, file)
        // 失效 qk 契约键(tables 前缀级联 structure / rows);TableManager 内部另失效自身作用域
        void queryClient.invalidateQueries({ queryKey: dbQk.tables(serverId, dbName) })
        return result
      },
      createTable: async (payload) => {
        const result = await dbApi.createTable(serverId, dbName, payload)
        void queryClient.invalidateQueries({ queryKey: dbQk.tables(serverId, dbName) })
        return result
      },
      dropTable: async (table) => {
        const result = await dbApi.dropTable(serverId, dbName, table)
        void queryClient.invalidateQueries({ queryKey: dbQk.tables(serverId, dbName) })
        return result
      },
      truncateTable: async (table) => {
        const result = await dbApi.truncateTable(serverId, dbName, table)
        void queryClient.invalidateQueries({ queryKey: dbQk.tables(serverId, dbName) })
        return result
      },
    }
  }, [manageServerId, manageDbName, queryClient])

  // 连接测试(admin-only):header 状态 chip 与服务详情弹窗共用同一查询;
  // enabled 保证仅 admin + 默认视图有激活服务器时发请求(普通用户不发,避免 403 噪音)
  const testQuery = useQuery({
    queryKey: dbQk.test(manageServerId ?? 0),
    queryFn: () => dbApi.testServer(manageServerId as number),
    enabled: isAdmin === true && manageServerId !== null && !gridOpen,
  })
  /** chip 状态映射:检测中(slate,无版本)/ 未连接(red,mono 文案)/ 运行中(emerald + 版本) */
  const chipState = testQuery.isPending
    ? { tone: 'slate' as const, pulse: false, version: undefined }
    : testQuery.isError
      ? { tone: 'red' as const, pulse: false, version: '未连接' }
      : { tone: 'emerald' as const, pulse: true, version: testQuery.data?.version || undefined }

  const openInfo = useCallback(() => setInfoOpen(true), [])
  const closeInfo = useCallback(() => setInfoOpen(false), [])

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
  const openEdit = useCallback((server: DbServer) => {
    setEditTarget(server)
    setDialogMode(server.kind === 'local' ? 'local' : 'remote')
    setServerDialogOpen(true)
  }, [])
  const closeServerDialog = useCallback(() => setServerDialogOpen(false), [])
  const closeDelete = useCallback(() => setDeleteTarget(null), [])

  const openDetail = useCallback((server: DbServer) => {
    setSelectedId(server.id)
    setCreateDbOpen(false)
    setGridOpen(false)
    setManageTarget(null)
    setInfoOpen(false)
  }, [])
  /** 网格层「管理服务器」入口(admin);返回时回退到默认视图 */
  const openGrid = useCallback(() => {
    setGridOpen(true)
    setCreateDbOpen(false)
    setManageTarget(null)
    setInfoOpen(false)
  }, [])
  const backToDefaultView = useCallback(() => setGridOpen(false), [])
  /** 无本机时从默认视图返回服务器网格 */
  const backToGrid = useCallback(() => {
    setSelectedId(null)
    setCreateDbOpen(false)
    setManageTarget(null)
    setInfoOpen(false)
  }, [])
  const openConnInfo = useCallback((server: DbServer) => setConnTarget(server), [])
  const closeConnInfo = useCallback(() => setConnTarget(null), [])
  const openInstall = useCallback(() => setInstallOpen(true), [])
  const closeInstall = useCallback(() => setInstallOpen(false), [])
  const openCreateDb = useCallback(() => setCreateDbOpen(true), [])
  const closeCreateDb = useCallback(() => setCreateDbOpen(false), [])

  /** 服务器切换器:切换数据源并复位联动状态 */
  const switchServer = useCallback((id: number) => {
    if (!Number.isFinite(id)) return
    setSelectedId(id)
    setCreateDbOpen(false)
    setManageTarget(null)
    setInfoOpen(false)
  }, [])

  /** 表级管理「返回」:回到默认库管理视图 */
  const closeManage = useCallback(() => setManageTarget(null), [])

  const deleteMutation = useMutation({
    mutationFn: (id: number) => dbApi.deleteServer(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: dbQk.servers })
      setDeleteTarget(null)
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const confirmDelete = useCallback(() => {
    if (deleteTarget) deleteMutation.mutate(deleteTarget.id)
  }, [deleteMutation, deleteTarget])

  // ---------- 第零层:首次使用引导(整体替换列表区域) ----------

  if (guideVisible) {
    return (
      <div className="space-y-4">
        {showInstallGuide ? (
          <InstallGuideCard
            engineLabel="MySQL"
            canInstall={guideApp !== null}
            onInstall={openInstall}
            onAddRemote={openCreate}
          />
        ) : (
          <InstallGuideSkeleton />
        )}
        {installOpen && guideApp ? (
          <SysInstallDrawer key={guideApp.id} app={guideApp} onClose={closeInstall} />
        ) : null}
        <ServerDialog open={serverDialogOpen} server={editTarget} mode={dialogMode} onClose={closeServerDialog} />
      </div>
    )
  }

  // ---------- 服务器列表加载中(避免默认视图 / 网格层之间闪烁) ----------

  if (serversQuery.isPending) {
    return <ServerGridSkeleton />
  }

  // ---------- 默认视图:库管理(有激活服务器且未打开网格层) ----------

  if (activeServer && !gridOpen) {
    // 表级管理层(v0.8):从库表格「管理」进入,整层替换默认视图
    if (manageTarget && manageAdapter) {
      return (
        <TableManager
          title={manageTarget.name}
          description={`MySQL · ${activeServer.username} @ ${serverTarget(activeServer)}`}
          adapter={manageAdapter}
          onBack={closeManage}
        />
      )
    }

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
              <h2 className="text-xl font-semibold tracking-tight text-slate-900">MySQL 数据库</h2>
              <Badge tone={kindMeta.tone}>{kindMeta.label}</Badge>
              {switcherServers.length > 1 ? (
                <Select
                  value={String(activeServer.id)}
                  onChange={(v) => switchServer(Number(v))}
                  ariaLabel="切换 MySQL 服务器"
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
              {activeServer.username} @ {serverTarget(activeServer)}
            </p>
            {activeServer.remark ? <p className="mt-1 text-xs text-slate-400">{activeServer.remark}</p> : null}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            {isAdmin ? (
              <StatusChip
                label="MySQL"
                title="MySQL 状态与详情"
                tone={chipState.tone}
                pulse={chipState.pulse}
                version={chipState.version}
                onClick={openInfo}
              />
            ) : null}
            <Button size="sm" variant="primary" onClick={openCreateDb}>
              <Plus className="size-3.5" />
              添加数据库
            </Button>
            {activeServer.kind === 'local' ? (
              <Button size="sm" variant="secondary" onClick={() => openConnInfo(activeServer)}>
                <Cable className="size-3.5" />
                连接信息
              </Button>
            ) : null}
            {isAdmin ? (
              <Button size="sm" variant="secondary" onClick={openGrid}>
                <ServerCog className="size-3.5" />
                管理服务器
              </Button>
            ) : null}
          </div>
        </header>

        <DatabasesCard
          serverId={activeServer.id}
          isAdmin={isAdmin}
          createOpen={createDbOpen}
          onCreateClose={closeCreateDb}
          onManage={setManageTarget}
        />

        {/* MySQL 服务详情弹窗(header 状态 chip 驱动;test 查询在 tab 层,结果下传) */}
        {activeServer ? (
          <ServerInfoDialog
            open={infoOpen && activeServer !== null}
            title="MySQL 服务"
            description="MySQL 服务器连接状态"
            kindLabel={serverKindMeta[activeServer.kind]?.label ?? '—'}
            target={serverTarget(activeServer)}
            username={activeServer.username}
            test={testQuery}
            onClose={closeInfo}
            onOpenConnInfo={activeServer.kind === 'local' ? () => openConnInfo(activeServer) : undefined}
          />
        ) : null}

        {connTarget ? (
          <ConnInfoDrawer
            engine="mysql"
            serverId={connTarget.id}
            serverName={connTarget.name}
            fetchInfo={dbApi.connInfo}
            changePassword={dbApi.changePassword}
            onClose={closeConnInfo}
          />
        ) : null}
      </div>
    )
  }

  // ---------- 服务器网格层(无本机时的默认层;有本机时经「管理服务器」进入) ----------

  return (
    <div className="space-y-4">
      {hasLocalServer ? (
        <div>
          <Button size="sm" variant="ghost" onClick={backToDefaultView}>
            <ArrowLeft className="size-3.5" />
            返回数据库列表
          </Button>
        </div>
      ) : null}

      <header className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-slate-500">
          MySQL 服务器管理{servers.length > 0 ? ` · 共 ${servers.length} 台服务器` : ''}
        </p>
        {isAdmin ? (
          <Button variant="primary" onClick={openCreate}>
            <Plus className="size-4" />
            添加远程服务器
          </Button>
        ) : null}
      </header>

      {/* 本机服务未接入提示(仅 admin,无 local 记录且探测到端口) */}
      {showLocalConnect ? <LocalConnectCard engineLabel="MySQL" onConnect={openConnectLocal} /> : null}

      {serversQuery.isError ? (
        <Card>
          <ErrorState
            message={`服务器列表加载失败:${serversQuery.error instanceof Error ? serversQuery.error.message : '未知错误'}`}
            onRetry={() => void serversQuery.refetch()}
          />
        </Card>
      ) : servers.length === 0 ? (
        <Card>
          <EmptyState
            icon={Database}
            title="暂无数据库服务器"
            description="点击「添加远程服务器」接入外部 MySQL;本机已安装的服务会被自动检测,提示一键接入。"
            action={
              isAdmin ? (
                <Button variant="primary" onClick={openCreate}>
                  <Plus className="size-4" />
                  添加远程服务器
                </Button>
              ) : undefined
            }
          />
        </Card>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
          {servers.map((server) => (
            <ServerCard
              key={server.id}
              server={server}
              onOpen={openDetail}
              onEdit={openEdit}
              onDelete={setDeleteTarget}
              onConnInfo={openConnInfo}
              isAdmin={isAdmin}
            />
          ))}
        </div>
      )}

      <ServerDialog open={serverDialogOpen} server={editTarget} mode={dialogMode} onClose={closeServerDialog} />

      {connTarget ? (
        <ConnInfoDrawer
          engine="mysql"
          serverId={connTarget.id}
          serverName={connTarget.name}
          fetchInfo={dbApi.connInfo}
          changePassword={dbApi.changePassword}
          onClose={closeConnInfo}
        />
      ) : null}

      <ConfirmDialog
        open={deleteTarget !== null}
        title={`移除服务器「${deleteTarget?.name ?? ''}」`}
        description="仅删除面板中的接入记录,不影响数据库本身与其中的数据。"
        confirmText="确认移除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={confirmDelete}
        onClose={closeDelete}
      />
    </div>
  )
}

/**
 * /databases:多类型数据库管理(MySQL | PostgreSQL | Redis | SQLite)。
 * 顶部类型 tab 样式照抄 SitesPage;tab 状态存 URL ?type=,刷新保持。
 * MySQL / PG tab 有本机服务器时默认直达库管理视图;其余三个 tab 见
 * components/database/ 对应目录。
 */
export default function DatabasesPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const typeParam = searchParams.get('type')
  const activeType: DbEngineKey =
    DB_TYPE_TABS.find((tab) => tab.key === typeParam)?.key ?? 'mysql'

  const switchType = useCallback(
    (key: DbEngineKey) => {
      // 默认 mysql 不带参数,保持 URL 干净
      setSearchParams(key === 'mysql' ? {} : { type: key }, { replace: true })
    },
    [setSearchParams],
  )

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-slate-900">数据库</h1>
          <p className="mt-1 text-sm text-slate-500">MySQL / PostgreSQL / Redis / SQLite 数据库管理</p>
        </div>
      </header>

      {/* 类型 tab(样式照抄 SitesPage 顶部类型 tab) */}
      <Tabs value={activeType} onValueChange={(v) => switchType(v as DbEngineKey)}>
        <TabsList aria-label="数据库类型">
          {DB_TYPE_TABS.map(({ key, label }) => (
            <TabsTrigger key={key} value={key}>
              {label}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      {activeType === 'mysql' ? <MySqlTab /> : null}
      {activeType === 'pg' ? <PgTab /> : null}
      {activeType === 'redis' ? <RedisTab /> : null}
      {activeType === 'sqlite' ? <SqliteTab /> : null}
    </div>
  )
}
