import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Boxes,
  Copy,
  Check,
  Cpu,
  Download,
  ExternalLink,
  FileText,
  FolderOpen,
  Globe,
  Play,
  Plus,
  RotateCw,
  ScrollText,
  Settings2,
  Square,
  Trash2,
} from 'lucide-react'
import { memo, useCallback, useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, qk } from '../api/client'
import type { App, AppOperation, CaddyOperation, CaddyStatus, Site, SiteOperation, SiteType } from '../api/types'
import { Badge, StatusDot } from '../components/ui/Badge'
import { Button, IconButton, IconLink } from '../components/ui/Button'
import { Card, CardBody, CardHeader } from '../components/ui/Card'
import { Dialog } from '../components/ui/Dialog'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { Drawer } from '../components/ui/Drawer'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { LogViewer } from '../components/LogViewer'
import { Skeleton, SkeletonRows } from '../components/ui/Skeleton'
import { Switch } from '../components/ui/Switch'
import { Tabs, TabsList, TabsTrigger } from '../components/ui/Tabs'
import { useToast } from '../components/ui/Toast'
import { CreateAppDialog } from '../components/apps/CreateAppDialog'
import { useTaskLog } from '../components/tasks/TaskLogContext'
import { wafApi, wafQk } from '../api/waf'
import { CaddyInstallDialog, type CaddyInstallDialogMode } from '../components/sites/CaddyInstallDialog'
import { PhpFpmDialog } from '../components/sites/PhpFpmDialog'
import { SiteConfigDialog } from '../components/sites/SiteConfigDialog'
import { SiteDialog } from '../components/sites/SiteDialog'
import { SITE_TYPE_TABS, effectiveSiteType, httpsModeMeta, siteCanManage, siteTypeBadge, siteTypeUsesUpstream } from '../components/sites/site-meta'
import { useMe } from '../hooks/useMe'
import { copyText } from '../lib/clipboard'
import { cn, formatDateTime } from '../lib/format'
import { appStatusMeta, sharePermMeta, type StatusMeta } from '../lib/labels'

function caddyStateMeta(status: CaddyStatus | undefined): StatusMeta {
  if (!status?.installed) return { label: '未安装', tone: 'slate' }
  return status.running ? { label: '运行中', tone: 'emerald' } : { label: '已停止', tone: 'slate' }
}

/**
 * 站点访问地址(取首个域名条目):
 * - http(s):// 开头 → 原样
 * - ":端口"(如 :8080)→ http://<当前面板主机>:8080
 * - "IP:端口" / 普通域名 → http://<条目>
 * 空条目返回 null(不渲染按钮)
 */
function siteVisitUrl(domain: string): string | null {
  const d = domain.trim()
  if (!d) return null
  if (/^https?:\/\//i.test(d)) return d
  if (d.startsWith(':')) return `http://${window.location.hostname}${d}`
  return `http://${d}`
}

/** Caddyfile 全文(等宽展示,可复制) */
function CaddyfilePanel() {
  const { toast } = useToast()
  const [copied, setCopied] = useState(false)
  const configQuery = useQuery({
    queryKey: qk.caddyConfig,
    queryFn: api.caddyConfig,
    staleTime: 30_000,
    retry: 1,
  })

  const copy = async () => {
    const content = configQuery.data?.content
    if (content === undefined) return
    try {
      await copyText(content)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      toast('复制失败,请手动选择复制', 'error')
    }
  }

  const lineCount = useMemo(
    () => (configQuery.data?.content ?? '').split('\n').length,
    [configQuery.data?.content],
  )

  return (
    <div>
      <div className="flex items-center justify-between gap-3 pb-2">
        <span className="text-xs text-slate-500">
          {configQuery.isPending ? '加载中…' : `${lineCount} 行`}
        </span>
        <Button size="sm" variant="secondary" disabled={!configQuery.data} onClick={() => void copy()}>
          {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
          {copied ? '已复制' : '复制全文'}
        </Button>
      </div>
      {configQuery.isPending ? (
        <div className="flex h-40 items-center justify-center rounded-lg">
          <span className="text-xs text-slate-400">正在读取 Caddyfile…</span>
        </div>
      ) : configQuery.isError ? (
        <ErrorState
          message={`配置加载失败:${configQuery.error instanceof Error ? configQuery.error.message : '未知错误'}`}
          onRetry={() => void configQuery.refetch()}
        />
      ) : (
        <pre className="lp-scroll max-h-[65vh] overflow-auto whitespace-pre-wrap break-words rounded-lg bg-black/40 px-4 py-3 font-mono text-xs leading-relaxed text-slate-200">
          {configQuery.data.content || '# (空配置)'}
        </pre>
      )}
    </div>
  )
}

/** 被共享但后端未回传 sharedPerms 时的兜底(最保守:仅查看,与 site-meta 一致) */
const VIEW_ONLY_PERMS = ['view']

interface SiteRowProps {
  site: Site
  /** 上游应用名(无关联或未知为 null),原始值保证 memo 有效 */
  appName: string | null
  /** 显示归属用户列:admin 或被共享行(v0.5 + v0.7) */
  showOwner: boolean
  busy: boolean
  /** v0.8:打开站点配置面板(查看权限即可进入,面板内按权限只读) */
  onConfig: (site: Site) => void
  onDelete: (site: Site) => void
  onToggle: (id: number, operation: SiteOperation) => void
}

/** 站点行:memo 化,props 均为原始值/稳定回调,避免状态轮询引发整表重渲染 */
const SiteRow = memo(function SiteRow({ site, appName, showOwner, busy, onConfig, onDelete, onToggle }: SiteRowProps) {
  const navigate = useNavigate()
  const typeMeta = siteTypeBadge(site)
  const httpsMeta = httpsModeMeta[site.httpsMode] ?? { label: site.httpsMode, tone: 'slate' as const }
  const effectiveType = effectiveSiteType(site)
  const usesUpstream = siteTypeUsesUpstream(effectiveType)
  // php 站点在类型徽章旁展示所选 PHP 版本(旧数据 phpVersion 为空串时不显示)
  const usesPhp = effectiveType === 'php' && !!site.phpVersion
  // v0.7:被共享行按 sharedPerms 门槛显示操作;非共享行(null)全量操作
  const sharedPerms = site.shared ? (site.sharedPerms ?? VIEW_ONLY_PERMS) : null
  const canManage = siteCanManage(site)
  const canDelete = sharedPerms === null || sharedPerms.includes('delete')
  const sharedTitle =
    sharedPerms != null
      ? `共享权限:${sharedPerms.map((p) => sharePermMeta(p).label).join('、')}`
      : undefined
  return (
    <tr>
      {/* v0.8:点击域名打开配置面板;每个域名旁带独立访问图标(支持多域名) */}
      <td>
        <div className="space-y-0.5">
          {site.domains.map((d, i) => {
            const url = siteVisitUrl(d)
            return (
              <div key={`${d}-${i}`} className="flex items-center gap-1">
                <button
                  type="button"
                  title={`配置站点 ${d}${i === 0 ? '(主域名)' : ''}`}
                  onClick={() => onConfig(site)}
                  className={cn(
                    'max-w-48 truncate text-left transition-colors hover:text-blue-600 hover:underline',
                    i === 0 ? 'font-medium text-slate-900' : 'text-xs text-slate-500',
                  )}
                >
                  {d}
                </button>
                {url ? (
                  <IconLink label={`访问 ${d}`} href={url}>
                    <ExternalLink className="size-3.5" />
                  </IconLink>
                ) : null}
              </div>
            )
          })}
        </div>
      </td>
      {showOwner ? (
        <td>
          <div className="flex flex-wrap items-center gap-1.5">
            {site.shared ? (
              <span title={sharedTitle}>
                <Badge tone="cyan">共享</Badge>
              </span>
            ) : null}
            <Badge tone="slate">{site.ownerUsername}</Badge>
          </div>
        </td>
      ) : null}
      <td>
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge tone={typeMeta.tone}>{typeMeta.label}</Badge>
          {usesPhp ? <Badge tone="cyan">PHP {site.phpVersion}</Badge> : null}
        </div>
      </td>
      <td>
        {usesUpstream ? (
          appName != null ? (
            <span className="inline-flex items-center gap-1.5 text-slate-700">
              <Boxes className="size-3.5 shrink-0 text-accent-ink" aria-hidden />
              {appName}
            </span>
          ) : (
            <span className="block max-w-44 truncate font-mono text-xs" title={site.upstream}>
              {site.upstream || '—'}
            </span>
          )
        ) : (
          /* v0.8:目录图标移到根目录列,紧随路径之后 */
          <div className="flex items-center gap-1">
            <span className="block max-w-44 truncate font-mono text-xs" title={site.root}>
              {site.root || '—'}
            </span>
            {site.rootView ? (
              <IconButton
                label={`打开网站目录 ${site.rootView}`}
                onClick={() => navigate(`/files?path=${encodeURIComponent(site.rootView)}`)}
              >
                <FolderOpen className="size-3.5" />
              </IconButton>
            ) : null}
          </div>
        )}
      </td>
      <td>
        <Badge tone={httpsMeta.tone}>{httpsMeta.label}</Badge>
      </td>
      <td>
        {canManage ? (
          <Switch
            checked={site.enabled}
            disabled={busy}
            label={`启用站点 ${site.domains[0]}`}
            onChange={(checked) => onToggle(site.id, checked ? 'enable' : 'disable')}
          />
        ) : (
          <span className="text-xs text-slate-400" title="共享权限不含「修改」,无法启停">
            —
          </span>
        )}
      </td>
      <td>
        {/* v0.8:共享/日志移入配置面板,访问/目录图标移到对应列,行内仅剩配置与删除 */}
        <div className="flex justify-end gap-1.5">
          <Button size="sm" variant="secondary" onClick={() => onConfig(site)}>
            <Settings2 className="size-3.5" />
            配置
          </Button>
          {canDelete ? (
            <Button size="sm" variant="danger" disabled={busy} onClick={() => onDelete(site)}>
              <Trash2 className="size-3.5" />
              删除
            </Button>
          ) : null}
        </div>
      </td>
    </tr>
  )
})

interface InstallDialogState {
  open: boolean
  /** select=选择版本发起安装;log=查看/回放安装日志 */
  mode: CaddyInstallDialogMode
  taskId: number | null
  replay: boolean
}

interface LocalAppRowProps {
  app: App
  /** 该应用进行中的操作(null = 空闲) */
  busyOp: AppOperation | null
  onOperation: (app: App, operation: AppOperation) => void
}

/**
 * 本地进程应用行:memo 化,props 为原始值/稳定回调,5s 轮询不带动无关行重渲染。
 * 启动/停止/重启按运行态显隐;无删除按钮(删除经站点联动或应用详情页)。
 */
const LocalAppRow = memo(function LocalAppRow({ app, busyOp, onOperation }: LocalAppRowProps) {
  const status = appStatusMeta(app.status)
  const startable = app.status === 'stopped' || app.status === 'error' || app.status === 'unknown'
  const running = app.status === 'running'
  return (
    <tr>
      <td className="max-w-40">
        <span className="block truncate font-medium text-slate-900" title={app.name}>
          {app.name}
        </span>
      </td>
      <td>
        <Badge tone={status.tone}>
          <StatusDot tone={status.tone} pulse={running} />
          {status.label}
        </Badge>
      </td>
      <td className="max-w-56">
        <span className="block truncate font-mono text-xs" title={app.command}>
          {app.command || '—'}
        </span>
      </td>
      <td className="whitespace-nowrap text-xs">{formatDateTime(app.createdAt)}</td>
      <td>
        <div className="flex justify-end gap-1">
          {startable ? (
            <IconButton
              label={`启动 ${app.name}`}
              loading={busyOp === 'start'}
              onClick={() => onOperation(app, 'start')}
            >
              <Play className="size-4" />
            </IconButton>
          ) : null}
          {running ? (
            <>
              <IconButton
                label={`停止 ${app.name}`}
                loading={busyOp === 'stop'}
                onClick={() => onOperation(app, 'stop')}
              >
                <Square className="size-4" />
              </IconButton>
              <IconButton
                label={`重启 ${app.name}`}
                loading={busyOp === 'restart'}
                onClick={() => onOperation(app, 'restart')}
              >
                <RotateCw className="size-4" />
              </IconButton>
            </>
          ) : null}
          <Link
            to={`/apps/${app.id}`}
            title={`查看应用详情 ${app.name}`}
            aria-label={`查看应用详情 ${app.name}`}
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-lg text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
          >
            <ExternalLink className="size-4" />
          </Link>
        </div>
      </td>
    </tr>
  )
})

/**
 * v0.10.1:二进制类型下的「本地进程应用」卡(GET /apps 过滤 mode=local,5s 轮询与原应用页一致)。
 * 仅在 activeType === 'binary' 时挂载,查询随卡片卸载停止轮询。
 */
function LocalAppsCard() {
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { toast } = useToast()

  const [createOpen, setCreateOpen] = useState(false)
  const [pendingKey, setPendingKey] = useState<string | null>(null)

  const appsQuery = useQuery({
    queryKey: qk.apps,
    queryFn: api.listApps,
    refetchInterval: 5000,
  })
  const localApps = useMemo(
    () => (appsQuery.data ?? []).filter((a) => a.mode === 'local'),
    [appsQuery.data],
  )

  const opMutation = useMutation({
    mutationFn: ({ app, operation }: { app: App; operation: AppOperation }) =>
      api.appOperation(app.id, operation),
    onMutate: ({ app, operation }) => setPendingKey(`${app.id}:${operation}`),
    onSuccess: (result) => {
      // 任务式操作(返回 taskId)自动弹出任务日志跟随进度,与原应用页一致
      if (typeof result === 'object' && result !== null && 'taskId' in result) openLog(result.taskId)
      // start/stop/restart 的结果由状态徽章呈现,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: qk.apps })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingKey(null),
  })

  const handleOperation = useCallback(
    (app: App, operation: AppOperation) => {
      opMutation.mutate({ app, operation })
    },
    [opMutation.mutate],
  )
  const closeCreateDialog = useCallback(() => setCreateOpen(false), [])

  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="本地进程应用"
        description="二进制站点背后的本地进程,删除站点将联动卸载"
        actions={
          <Button variant="primary" size="sm" onClick={() => setCreateOpen(true)}>
            <Plus className="size-3.5" />
            创建本地应用
          </Button>
        }
      />
      {appsQuery.isPending ? (
        <SkeletonRows rows={3} />
      ) : appsQuery.isError ? (
        <ErrorState
          message={`应用列表加载失败:${appsQuery.error instanceof Error ? appsQuery.error.message : '未知错误'}`}
          onRetry={() => void appsQuery.refetch()}
        />
      ) : localApps.length === 0 ? (
        <EmptyState
          icon={Boxes}
          title="暂无本地进程应用"
          description="创建二进制站点或点击右上角新建"
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="lp-table">
            <thead>
              <tr>
                <th>名称</th>
                <th>状态</th>
                <th>启动命令</th>
                <th>创建时间</th>
                <th className="text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {localApps.map((app) => (
                <LocalAppRow
                  key={app.id}
                  app={app}
                  busyOp={
                    pendingKey != null && pendingKey.startsWith(`${app.id}:`)
                      ? (pendingKey.slice(String(app.id).length + 1) as AppOperation)
                      : null
                  }
                  onOperation={handleOperation}
                />
              ))}
            </tbody>
          </table>
        </div>
      )}

      <CreateAppDialog
        open={createOpen}
        lockType="local"
        onClose={closeCreateDialog}
        onCreated={() => {
          void queryClient.invalidateQueries({ queryKey: qk.apps })
        }}
      />
    </Card>
  )
}

export default function SitesPage() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { isAdmin } = useMe()

  const [createOpen, setCreateOpen] = useState(false)
  // v0.8:站点配置面板目标(页面级单实例,按需挂载,关闭即卸载)
  const [configTarget, setConfigTarget] = useState<Site | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Site | null>(null)
  const [logsOpen, setLogsOpen] = useState(false)
  const [configOpen, setConfigOpen] = useState(false)
  const [caddyOpen, setCaddyOpen] = useState(false)
  const [phpFpmOpen, setPhpFpmOpen] = useState(false)
  const [caddyPendingOp, setCaddyPendingOp] = useState<CaddyOperation | null>(null)
  const [pendingSiteId, setPendingSiteId] = useState<number | null>(null)
  const [installDialog, setInstallDialog] = useState<InstallDialogState>({
    open: false,
    mode: 'log',
    taskId: null,
    replay: false,
  })
  // 页面级类型 tab:筛选站点列表,并作为「新建站点」的默认类型('all' 时弹窗内自选)
  const [activeType, setActiveType] = useState<'all' | SiteType>('all')

  const statusQuery = useQuery({
    queryKey: qk.caddyStatus,
    queryFn: api.caddyStatus,
    refetchInterval: 5000,
  })

  // WAF 引擎状态:仅 WAF 版 Caddy 且服务弹窗打开时拉取(可用=绿点;异常=红点,建议重装)
  const wafStatusQuery = useQuery({
    queryKey: wafQk.status,
    queryFn: wafApi.status,
    enabled: caddyOpen && statusQuery.data?.variant === 'waf',
    refetchInterval: 5000,
  })

  const sitesQuery = useQuery({
    queryKey: qk.sites,
    queryFn: api.listSites,
  })

  // PHP-FPM 入口仅在装过 PHP 运行环境时出现(弹窗内含各版本实例状态)
  const hasPhpRuntime = useQuery({
    queryKey: qk.runtimes,
    queryFn: api.listRuntimes,
    staleTime: 60_000,
    select: (runtimes) => runtimes.some((r) => r.name === 'php'),
  }).data === true

  // 上游应用名展示 + 新建下拉共用
  const appsQuery = useQuery({ queryKey: qk.apps, queryFn: api.listApps, staleTime: 60_000 })
  const appNameById = useMemo(() => {
    const map = new Map<number, string>()
    for (const app of appsQuery.data ?? []) map.set(app.id, app.name)
    return map
  }, [appsQuery.data])

  // Caddy 安装任务是否在跑:轮询运行中任务列表
  const installingQuery = useQuery({
    queryKey: qk.tasks({ status: 'running', page: 1, pageSize: 50 }),
    queryFn: () => api.tasks({ status: 'running', page: 1, pageSize: 50 }),
    select: (page) => page.items.some((t) => t.type === 'component_install' && t.targetType === 'component'),
    refetchInterval: 5000,
  })
  const caddyInstalling = installingQuery.data === true

  const caddyOpMutation = useMutation({
    mutationFn: (operation: CaddyOperation) => api.caddyOperation(operation),
    onMutate: (operation) => setCaddyPendingOp(operation),
    onSuccess: () => {
      // 启停结果由状态徽章呈现,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: qk.caddyStatus })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setCaddyPendingOp(null),
  })

  const toggleMutation = useMutation({
    mutationFn: ({ id, operation }: { id: number; operation: SiteOperation }) => api.siteOperation(id, operation),
    onMutate: ({ id }) => setPendingSiteId(id),
    onSuccess: () => {
      // 启停结果由行内开关呈现,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: qk.sites })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
    onSettled: () => setPendingSiteId(null),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteSite(id),
    onSuccess: () => {
      // 删除结果由列表刷新呈现,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: qk.sites })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '删除失败', 'error'),
  })

  const handleToggle = useCallback(
    (id: number, operation: SiteOperation) => {
      toggleMutation.mutate({ id, operation })
    },
    [toggleMutation.mutate],
  )

  const status = statusQuery.data
  const installed = status?.installed === true
  const running = status?.running === true
  const state = caddyStateMeta(status)
  // 安装来源:standard=原版 / waf=WAF 版 / 空串不显示
  const caddyVariant = status?.variant ?? ''
  const sites = sitesQuery.data ?? []
  const filteredSites = useMemo(
    () => (activeType === 'all' ? sites : sites.filter((s) => effectiveSiteType(s) === activeType)),
    [sites, activeType],
  )
  const activeTypeLabel = SITE_TYPE_TABS.find((t) => t.key === activeType)?.label ?? ''
  // 归属列:admin 全量显示;普通用户仅被共享行需要显示属主(v0.7)
  const showOwnerColumn = isAdmin === true || sites.some((s) => s.shared === true)
  const closeCreateDialog = useCallback(() => setCreateOpen(false), [])
  const closeConfigDialog = useCallback(() => setConfigTarget(null), [])
  const closeInstallDialog = useCallback(() => {
    setInstallDialog((prev) => ({ ...prev, open: false }))
  }, [])
  // 安装任务创建成功:切到 log 模式实时跟随进度(既有任务跟随逻辑不变)
  const handleInstalled = useCallback((taskId: number) => {
    setInstallDialog({ open: true, mode: 'log', taskId, replay: false })
  }, [])

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">站点</h1>
          <p className="mt-1 text-sm text-slate-500">Caddy 站点、应用项目与反向代理管理</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {installed ? (
            <Button
              variant="secondary"
              title="Caddy 状态与操作"
              onClick={() => setCaddyOpen(true)}
            >
              <StatusDot tone={state.tone} pulse={running} />
              Caddy
              {status?.version ? <span className="font-mono text-xs text-slate-500">{status.version}</span> : null}
            </Button>
          ) : null}
          {installed && hasPhpRuntime ? (
            <Button
              variant="secondary"
              title="PHP-FPM 各版本实例状态与操作"
              onClick={() => setPhpFpmOpen(true)}
            >
              <Cpu className="size-4" />
              PHP-FPM
            </Button>
          ) : null}
        </div>
      </header>

      {statusQuery.isPending ? (
        <Card>
          <CardBody className="space-y-3">
            <Skeleton className="h-9 w-full max-w-md" />
            <Skeleton className="h-4 w-2/3" />
          </CardBody>
        </Card>
      ) : statusQuery.isError ? (
        <Card>
          <CardBody>
            <ErrorState
              message={`Caddy 状态加载失败:${statusQuery.error instanceof Error ? statusQuery.error.message : '未知错误'}`}
              onRetry={() => void statusQuery.refetch()}
            />
          </CardBody>
        </Card>
      ) : !installed ? (
        /* 未安装:页面主体为居中空态卡,安装后才能建站 */
        <Card>
          <CardBody>
            <EmptyState
              icon={Globe}
              title="尚未安装 Caddy"
              description="站点功能依赖 Caddy,安装后即可创建站点"
              action={
                <div className="flex flex-col items-center gap-3 sm:flex-row">
                  <Button
                    variant="primary"
                    disabled={caddyInstalling}
                    loading={caddyInstalling}
                    onClick={() => setInstallDialog({ open: true, mode: 'select', taskId: null, replay: false })}
                  >
                    <Download className="size-4" />
                    {caddyInstalling ? '正在安装…' : '安装 Caddy'}
                  </Button>
                  {caddyInstalling ? (
                    <Button
                      variant="secondary"
                      onClick={() => setInstallDialog({ open: true, mode: 'log', taskId: null, replay: false })}
                    >
                      <ScrollText className="size-4" />
                      查看安装日志
                    </Button>
                  ) : null}
                </div>
              }
            />
          </CardBody>
        </Card>
      ) : (
        <>
          {/* 类型 tab 与「新建」按钮同行:按钮创建当前选中类型 */}
          <div className="flex items-center justify-between gap-3">
            <Tabs
              value={activeType}
              onValueChange={(v) => setActiveType(v as 'all' | SiteType)}
              className="min-w-0 flex-1"
            >
              <TabsList aria-label="站点类型">
                {[{ key: 'all' as const, label: '全部' }, ...SITE_TYPE_TABS].map(({ key, label }) => (
                  <TabsTrigger key={key} value={key}>
                    {label}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
            <Button variant="primary" className="shrink-0" onClick={() => setCreateOpen(true)}>
              <Plus className="size-4" />
              {activeType === 'all' ? '新建站点' : `新建${activeTypeLabel}`}
            </Button>
          </div>

          {/* 站点列表卡 */}
          <Card className="overflow-hidden">
            {sitesQuery.isPending ? (
              <div className="space-y-3 p-5">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
              </div>
            ) : sitesQuery.isError ? (
              <ErrorState
                message={`站点列表加载失败:${sitesQuery.error instanceof Error ? sitesQuery.error.message : '未知错误'}`}
                onRetry={() => void sitesQuery.refetch()}
              />
            ) : sites.length === 0 ? (
              <EmptyState
                icon={Globe}
                title="暂无站点"
                description="创建静态网站、应用项目或反向代理,通过域名对外提供服务"
                action={
                  <Button variant="primary" onClick={() => setCreateOpen(true)}>
                    <Plus className="size-4" />
                    新建站点
                  </Button>
                }
              />
            ) : filteredSites.length === 0 ? (
              <EmptyState
                icon={Globe}
                title={`${activeTypeLabel}暂无站点`}
                description="可切换其他类型查看,或新建一个当前类型的站点"
                action={
                  <Button variant="primary" onClick={() => setCreateOpen(true)}>
                    <Plus className="size-4" />
                    新建{activeTypeLabel}
                  </Button>
                }
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="lp-table">
                  <thead>
                    <tr>
                      <th>域名</th>
                      {showOwnerColumn ? <th>归属</th> : null}
                      <th>类型</th>
                      <th>上游 / 根目录</th>
                      <th>HTTPS</th>
                      <th>启用</th>
                      <th className="text-right">操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filteredSites.map((site) => (
                      <SiteRow
                        key={site.id}
                        site={site}
                        appName={
                          site.upstreamAppId != null
                            ? (appNameById.get(site.upstreamAppId) ?? null)
                            : null
                        }
                        showOwner={isAdmin === true || site.shared === true}
                        busy={pendingSiteId === site.id}
                        onConfig={setConfigTarget}
                        onDelete={setDeleteTarget}
                        onToggle={handleToggle}
                      />
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Card>

          {/* v0.10.1:二进制类型下,站点表格下方展示其背后的本地进程应用 */}
          {activeType === 'binary' ? <LocalAppsCard /> : null}
        </>
      )}

      {/* 新建(v0.8 起仅创建;修改走下方配置面板) */}
      <SiteDialog
        open={createOpen}
        defaultType={activeType !== 'all' ? activeType : undefined}
        onClose={closeCreateDialog}
      />

      {/* 站点配置面板:按需挂载,关闭即卸载(共享管理/网站日志在面板内) */}
      {configTarget ? <SiteConfigDialog site={configTarget} onClose={closeConfigDialog} /> : null}

      {/* Caddy 安装弹窗(select=版本二选一安装;log=实时/回放安装日志) */}
      <CaddyInstallDialog
        open={installDialog.open}
        mode={installDialog.mode}
        taskId={installDialog.taskId}
        replay={installDialog.replay}
        onInstalled={handleInstalled}
        onClose={closeInstallDialog}
      />

      {/* PHP-FPM 实例弹窗:各版本启停与日志 */}
      <PhpFpmDialog open={phpFpmOpen} onClose={() => setPhpFpmOpen(false)} />

      {/* Caddy 服务弹窗:右上角入口的状态与全部操作(原页面大卡片) */}
      <Dialog
        open={caddyOpen}
        title="Caddy 服务"
        description="站点由 Caddy 反代服务对外提供"
        onClose={() => setCaddyOpen(false)}
        widthClassName="max-w-xl"
      >
        <div className="space-y-4">
          <dl className="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-3">
            <div>
              <dt className="text-xs text-slate-500">运行状态</dt>
              <dd className="mt-1">
                <Badge tone={state.tone}>
                  <StatusDot tone={state.tone} pulse={running} />
                  {state.label}
                </Badge>
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500">版本</dt>
              <dd className="mt-1 flex items-center gap-1.5">
                <span className="font-mono text-xs text-slate-700">{status?.version || '—'}</span>
                {/* 来源:waf=蓝调「WAF 版」;standard=中性「原版」;空串不显示 */}
                {caddyVariant ? (
                  <Badge tone={caddyVariant === 'waf' ? 'blue' : 'slate'}>
                    {caddyVariant === 'waf' ? 'WAF 版' : '原版'}
                  </Badge>
                ) : null}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500">HTTP / HTTPS 端口</dt>
              <dd className="mt-1 font-mono text-xs text-slate-700">
                {status?.httpPort ?? '—'} / {status?.httpsPort ?? '—'}
              </dd>
            </div>
            {/* WAF 版专属:引擎运行时真伪看 /waf/status 的 available(红点=异常,建议重装) */}
            {caddyVariant === 'waf' ? (
              <div>
                <dt className="text-xs text-slate-500">WAF 引擎</dt>
                <dd className="mt-1">
                  {wafStatusQuery.isPending ? (
                    <span className="text-xs text-slate-400">查询中…</span>
                  ) : wafStatusQuery.data?.available ? (
                    <Badge tone="emerald">
                      <StatusDot tone="emerald" />
                      可用
                    </Badge>
                  ) : (
                    <Badge tone="red">
                      <StatusDot tone="red" />
                      异常,建议重装
                    </Badge>
                  )}
                </dd>
              </div>
            ) : null}
          </dl>
          <div className="space-y-1.5 pt-3">
            <p className="truncate font-mono text-xs text-slate-500" title={status?.binaryPath}>
              <span className="text-slate-400">二进制:</span>
              {status?.binaryPath || '—'}
            </p>
            <p className="truncate font-mono text-xs text-slate-500" title={status?.configPath}>
              <span className="text-slate-400">配置:</span>
              {status?.configPath || '—'}
            </p>
          </div>
          <div className="flex flex-wrap gap-2 pt-3">
            <Button
              size="sm"
              variant="secondary"
              disabled={running}
              loading={caddyPendingOp === 'start'}
              onClick={() => caddyOpMutation.mutate('start')}
            >
              <Play className="size-3.5" />
              启动
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={!running}
              loading={caddyPendingOp === 'stop'}
              onClick={() => caddyOpMutation.mutate('stop')}
            >
              <Square className="size-3.5" />
              停止
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={!running}
              loading={caddyPendingOp === 'restart'}
              onClick={() => caddyOpMutation.mutate('restart')}
            >
              <RotateCw className="size-3.5" />
              重启
            </Button>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                setCaddyOpen(false)
                setInstallDialog({ open: true, mode: 'log', taskId: null, replay: true })
              }}
            >
              <Download className="size-3.5" />
              安装日志
            </Button>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                setCaddyOpen(false)
                setLogsOpen(true)
              }}
            >
              <ScrollText className="size-3.5" />
              运行日志
            </Button>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                setCaddyOpen(false)
                setConfigOpen(true)
              }}
            >
              <FileText className="size-3.5" />
              配置
            </Button>
          </div>
        </div>
      </Dialog>

      {/* Caddy 运行日志抽屉(SSE 实时) */}
      <Drawer
        open={logsOpen}
        title="Caddy 运行日志"
        description="初始加载最近 200 行,之后实时接收;可暂停跟随"
        onClose={() => setLogsOpen(false)}
      >
        {logsOpen ? <LogViewer mode="sse" url={api.caddyLogsUrl()} heightClass="h-[70vh]" /> : null}
      </Drawer>

      {/* Caddyfile 配置抽屉 */}
      <Drawer
        open={configOpen}
        title="Caddyfile 配置"
        description={status?.configPath || '当前生效的 Caddy 配置文件'}
        onClose={() => setConfigOpen(false)}
      >
        {configOpen ? <CaddyfilePanel /> : null}
      </Drawer>

      {/* 删除确认 */}
      <ConfirmDialog
        open={deleteTarget !== null}
        title={`删除站点「${deleteTarget?.domains[0] ?? ''}」`}
        description="将从 Caddy 配置中移除该站点并删除记录,不可恢复。"
        confirmText="确认删除"
        danger
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (deleteTarget) deleteMutation.mutate(deleteTarget.id)
          setDeleteTarget(null)
        }}
        onClose={() => setDeleteTarget(null)}
      />
    </div>
  )
}
