import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, ExternalLink, FolderOpen, Play, RotateCw, Save, Square, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import {
  api,
  normalizeEnvRows,
  normalizePortRows,
  normalizeVolumeRows,
  qk,
  type EnvRow,
  type PortRow,
  type VolumeRow,
} from '../api/client'
import type { App, AppOperation, Site } from '../api/types'
import { LogViewer } from '../components/LogViewer'
import { boundSitesForApp } from '../components/docker/docker-domain'
import {
  DockerDomainSection,
  dockerDomainFormFromSite,
  emptyDockerDomainForm,
  saveDockerDomain,
  validateDockerDomainForm,
  type DockerDomainErrors,
  type DockerDomainForm,
} from '../components/docker/DockerDomainSection'
import { siteCanManage } from '../components/sites/site-meta'
import { useTaskLog } from '../components/tasks/TaskLogContext'
import { useMe } from '../hooks/useMe'
import { Badge, StatusDot } from '../components/ui/Badge'
import { Button, IconLink, IconButton } from '../components/ui/Button'
import { Card, CardBody, CardHeader } from '../components/ui/Card'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { ErrorState } from '../components/ui/ErrorState'
import { FieldGroupTitle, FormRow, TextField } from '../components/ui/Field'
import { Select } from '../components/ui/Select'
import { Skeleton, SkeletonRows } from '../components/ui/Skeleton'
import { Switch } from '../components/ui/Switch'
import { useToast } from '../components/ui/Toast'
import { appModeMeta, appStatusMeta } from '../lib/labels'
import { cn, formatDateTime } from '../lib/format'

function MetaRow({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="flex items-start justify-between gap-4 py-2">
      <dt className="shrink-0 text-xs text-slate-500">{label}</dt>
      <dd className={cn('min-w-0 break-all text-right text-xs font-medium text-slate-800', mono && 'font-mono')}>
        {value || '—'}
      </dd>
    </div>
  )
}

export default function AppDetailPage() {
  const { id } = useParams()
  const appId = Number(id)
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { isAdmin } = useMe()
  const { toast } = useToast()

  const appQuery = useQuery({
    queryKey: qk.app(appId),
    queryFn: () => api.getApp(appId),
    enabled: Number.isInteger(appId),
    staleTime: 0,
    refetchInterval: 5000,
  })
  const app = appQuery.data

  const [uninstallOpen, setUninstallOpen] = useState(false)
  const [pendingOp, setPendingOp] = useState<AppOperation | null>(null)

  // ---- 编辑表单(随应用切换重新初始化;轮询刷新不覆盖未保存的编辑) ----
  const [description, setDescription] = useState('')
  const [image, setImage] = useState('')
  const [command, setCommand] = useState('')
  const [workdir, setWorkdir] = useState('')
  const [ports, setPorts] = useState<PortRow[]>([])
  const [volumes, setVolumes] = useState<VolumeRow[]>([])
  const [env, setEnv] = useState<EnvRow[]>([])
  const [autostart, setAutostart] = useState(false)
  const [formError, setFormError] = useState<string | null>(null)

  // ---- 域名绑定分区(仅 Docker 应用;绑定即 type=docker 站点,与应用配置一起保存) ----
  const isDocker = app?.mode === 'docker'
  const sitesQuery = useQuery({ queryKey: qk.sites, queryFn: api.listSites, enabled: isDocker })
  const nginxQuery = useQuery({
    queryKey: qk.nginxStatus,
    queryFn: api.nginxStatus,
    staleTime: 30_000,
    enabled: isDocker,
  })
  const [domainForm, setDomainForm] = useState<DockerDomainForm>(emptyDockerDomainForm)
  const [boundSite, setBoundSite] = useState<Site | null>(null)
  const [extraBoundCount, setExtraBoundCount] = useState(0)
  const [domainErrors, setDomainErrors] = useState<DockerDomainErrors>({})
  // 域名表单快照:与当前表单不一致即视为域名有改动(运行中仅域名可保存的判定)
  const [domainSnapshot, setDomainSnapshot] = useState(() => JSON.stringify(emptyDockerDomainForm))
  const domainSeededFor = useRef<number | null>(null)

  // 站点列表就绪后按应用播种一次(轮询/保存后刷新不覆盖正在编辑的表单)
  useEffect(() => {
    if (!app || app.mode !== 'docker' || !sitesQuery.isSuccess) return
    if (domainSeededFor.current === app.id) return
    domainSeededFor.current = app.id
    const bound = boundSitesForApp(sitesQuery.data, app)
    const primary = bound[0] ?? null
    const defaultPort = app.ports.find((mapping) => mapping.protocol === 'tcp')?.host ?? null
    const seeded = dockerDomainFormFromSite(primary, defaultPort)
    setBoundSite(primary)
    setExtraBoundCount(Math.max(0, bound.length - 1))
    setDomainForm(seeded)
    setDomainSnapshot(JSON.stringify(seeded))
    setDomainErrors({})
  }, [app, sitesQuery.isSuccess, sitesQuery.data])

  const domainDirty = JSON.stringify(domainForm) !== domainSnapshot
  const domainPortOptions = useMemo(() => {
    const seen = new Set<number>()
    const options: Array<{ host: number; container: number }> = []
    for (const row of ports) {
      const host = Number(row.host)
      const container = Number(row.container)
      if (row.protocol !== 'tcp' || !Number.isInteger(host) || host < 1 || host > 65535) continue
      if (seen.has(host)) continue
      seen.add(host)
      options.push({ host, container: Number.isInteger(container) ? container : 0 })
    }
    return options
  }, [ports])

  useEffect(() => {
    if (!app) return
    setDescription(app.description)
    setImage(app.image)
    setCommand(app.command)
    setWorkdir(app.workdir)
    setPorts(app.ports.map((p) => ({ host: String(p.host), container: String(p.container), protocol: p.protocol })))
    setVolumes(app.volumes.map((v) => ({ host: v.host, container: v.container })))
    setEnv(app.env.map((e) => ({ name: e.name, value: e.value })))
    setAutostart(app.autostart)
    setFormError(null)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- 仅随应用 id 变化初始化
  }, [app?.id])

  /**
   * 保存顺序:先应用配置、后域名绑定(域名上游端口以保存后的端口映射为准)。
   * Docker 应用运行中后端拒绝改应用配置,此时跳过应用更新、只保存域名分区。
   * 部分成功必须明说:应用已保存但域名失败时报错并保留表单,再次保存只重试域名
   * (应用更新重复提交无副作用);绝不发假成功提示。
   */
  const saveMutation = useMutation({
    mutationFn: async (): Promise<{ updated: App | null; domainSaved: boolean }> => {
      if (!app) throw new Error('应用数据未加载')
      const editableNow = app.mode === 'docker' ? app.status === 'stopped' : true
      const portMappings = normalizePortRows(ports)
      if (app.mode === 'docker' && editableNow && portMappings === null) {
        throw new Error('端口需为 1-65535 的整数')
      }
      // 域名先校验:填错时应用配置也不保存,避免半套状态
      let nextDomainErrors: DockerDomainErrors = {}
      if (app.mode === 'docker' && domainDirty) {
        nextDomainErrors = validateDockerDomainForm(
          domainForm,
          nginxQuery.data ? nginxQuery.data.installed : null,
        )
        setDomainErrors(nextDomainErrors)
        if (Object.keys(nextDomainErrors).length > 0) {
          throw new Error('域名绑定填写有误,请修正后再保存(应用配置尚未保存)')
        }
      }

      let updated: App | null = null
      if (editableNow) {
        const base = { description, env: normalizeEnvRows(env), autostart }
        try {
          updated =
            app.mode === 'docker'
              ? await api.updateApp(app.id, {
                  ...base,
                  image,
                  ports: portMappings ?? [],
                  volumes: normalizeVolumeRows(volumes),
                })
              : await api.updateApp(app.id, { ...base, command, workdir })
        } catch (err) {
          throw new Error(
            `应用配置保存失败:${err instanceof Error ? err.message : '未知错误'}(域名绑定未保存)`,
          )
        }
      }

      let domainSaved = false
      if (app.mode === 'docker' && domainDirty) {
        try {
          const savedSite = await saveDockerDomain(app.id, boundSite, domainForm)
          setBoundSite(savedSite)
          setDomainSnapshot(JSON.stringify(domainForm))
          setDomainErrors({})
          domainSaved = true
        } catch (err) {
          const detail = err instanceof Error ? err.message : '未知错误'
          throw new Error(
            updated
              ? `应用配置已保存,但域名绑定保存失败:${detail}。修正后再次点保存即可重试绑定。`
              : `域名绑定保存失败:${detail}`,
          )
        }
      }
      return { updated, domainSaved }
    },
    onSuccess: ({ updated, domainSaved }) => {
      toast(
        updated && domainSaved
          ? `应用「${updated.name}」配置与域名绑定已保存`
          : updated
            ? `应用「${updated.name}」配置已保存`
            : '域名绑定已保存',
        'success',
      )
      setFormError(null)
      void queryClient.invalidateQueries({ queryKey: qk.apps })
      void queryClient.invalidateQueries({ queryKey: qk.app(appId) })
      void queryClient.invalidateQueries({ queryKey: qk.sites })
    },
    onError: (err) => {
      // 部分成功(应用已保存)时也要刷新列表反映真实状态
      void queryClient.invalidateQueries({ queryKey: qk.apps })
      void queryClient.invalidateQueries({ queryKey: qk.app(appId) })
      void queryClient.invalidateQueries({ queryKey: qk.sites })
      setFormError(err instanceof Error ? err.message : '保存失败,请重试')
      toast(err instanceof Error ? err.message : '保存失败', 'error')
    },
  })

  const opMutation = useMutation({
    mutationFn: ({ operation }: { operation: AppOperation }) => api.appOperation(appId, operation),
    onMutate: ({ operation }) => setPendingOp(operation),
    onSuccess: (result, { operation }) => {
      if (operation === 'uninstall') {
        toast('卸载任务已提交', 'info')
        // 自动弹出任务日志,实时跟随卸载进度
        if (typeof result === 'object' && result !== null && 'taskId' in result) openLog(result.taskId)
        void queryClient.invalidateQueries({ queryKey: qk.apps })
        // v0.10.1:/apps 列表页已移除,卸载后返回站点页(本地应用与站点同页管理)
        navigate('/sites', { replace: true })
        return
      }
      // start/stop/restart 的结果由状态徽章呈现,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: qk.apps })
      void queryClient.invalidateQueries({ queryKey: qk.app(appId) })
    },
    onError: (err) => {
      toast(err instanceof Error ? err.message : '操作失败', 'error')
    },
    onSettled: () => setPendingOp(null),
  })

  // v0.11:重建虚拟环境(应用须处于 stopped,后端校验;提交后自动弹出任务日志跟随)
  const venvMutation = useMutation({
    mutationFn: () => api.createAppVenv(appId),
    onSuccess: (ref) => {
      toast('虚拟环境创建任务已提交', 'success')
      openLog(ref.taskId)
      void queryClient.invalidateQueries({ queryKey: qk.app(appId) })
    },
    onError: (err) => {
      toast(err instanceof Error ? err.message : '操作失败', 'error')
    },
  })

  if (!Number.isInteger(appId)) {
    return (
      <Card>
        <ErrorState message="无效的应用 ID" />
      </Card>
    )
  }

  if (appQuery.isPending) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-48" />
        <Card>
          <SkeletonRows rows={6} />
        </Card>
      </div>
    )
  }

  if (appQuery.isError || !app) {
    return (
      <Card>
        <ErrorState
          message={`应用加载失败:${appQuery.error instanceof Error ? appQuery.error.message : '未知错误'}`}
          onRetry={() => void appQuery.refetch()}
        />
      </Card>
    )
  }

  const status = appStatusMeta(app.status)
  const mode = appModeMeta(app.mode)
  const busy = app.status === 'installing' || app.status === 'uninstalling'
  const editable = app.mode === 'docker' ? app.status === 'stopped' : true

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <Button variant="ghost" size="sm" onClick={() => navigate('/sites')} aria-label="返回站点列表">
            <ArrowLeft className="size-4" />
          </Button>
          <h1 className="min-w-0 truncate text-2xl font-semibold tracking-tight text-slate-900">{app.name}</h1>
          <div className="flex shrink-0 items-center gap-1.5">
            <Badge tone={mode.tone}>{mode.label}</Badge>
            <Badge tone={status.tone}>
              <StatusDot tone={status.tone} pulse={app.status === 'running'} />
              {status.label}
            </Badge>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <Button
            size="sm"
            disabled={busy || !(app.status === 'stopped' || app.status === 'error' || app.status === 'unknown')}
            loading={pendingOp === 'start'}
            onClick={() => opMutation.mutate({ operation: 'start' })}
          >
            <Play className="size-3.5" />
            启动
          </Button>
          <Button
            size="sm"
            disabled={busy || app.status !== 'running'}
            loading={pendingOp === 'stop'}
            onClick={() => opMutation.mutate({ operation: 'stop' })}
          >
            <Square className="size-3.5" />
            停止
          </Button>
          <Button
            size="sm"
            disabled={busy || app.status !== 'running'}
            loading={pendingOp === 'restart'}
            onClick={() => opMutation.mutate({ operation: 'restart' })}
          >
            <RotateCw className="size-3.5" />
            重启
          </Button>
          <Button size="sm" variant="danger" disabled={busy} onClick={() => setUninstallOpen(true)}>
            <Trash2 className="size-3.5" />
            卸载
          </Button>
        </div>
      </header>

      {app.status === 'error' && app.message ? (
        <div role="alert" className="rounded-lg bg-red-500/10 px-4 py-3 text-sm text-danger-ink">
          {app.message}
        </div>
      ) : null}

      <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
        {/* 基本信息 */}
        <Card>
          <CardHeader title="基本信息" />
          <CardBody>
            <dl>
              <MetaRow label="ID" value={String(app.id)} />
              {app.mode === 'docker' ? (
                <>
                  <MetaRow label="镜像" value={app.image} mono />
                  <MetaRow label="容器名" value={app.containerName} mono />
                  {app.ports.length > 0 ? (
                    <div className="flex items-start justify-between gap-4 py-2">
                      <dt className="shrink-0 text-xs text-slate-500">端口映射</dt>
                      <dd className="flex min-w-0 flex-wrap justify-end gap-x-3 gap-y-1">
                        {app.ports.map((p) => (
                          <span
                            key={`${p.host}-${p.container}-${p.protocol}`}
                            className="inline-flex items-center gap-0.5 font-mono text-xs font-medium text-slate-800"
                            title={`${p.host}:${p.container}/${p.protocol}`}
                          >
                            {p.host}:{p.container}/{p.protocol}
                            <IconLink
                              label={`访问端口 ${p.host}`}
                              href={`http://${window.location.hostname}:${p.host}`}
                            >
                              <ExternalLink className="size-3.5" />
                            </IconLink>
                          </span>
                        ))}
                      </dd>
                    </div>
                  ) : null}
                  {isAdmin && app.volumes.length > 0 ? (
                    <div className="flex items-start justify-between gap-4 py-2">
                      <dt className="shrink-0 text-xs text-slate-500">卷挂载</dt>
                      <dd className="flex min-w-0 flex-wrap justify-end gap-x-3 gap-y-1">
                        {app.volumes.map((v) => (
                          <span
                            key={`${v.host}|${v.container}`}
                            className="inline-flex min-w-0 items-center gap-0.5"
                            title={`${v.host} → ${v.container}`}
                          >
                            <span className="max-w-44 truncate font-mono text-xs font-medium text-slate-800">
                              {v.host}
                            </span>
                            <IconButton
                              label={`打开目录 ${v.host}`}
                              onClick={() => navigate(`/files?path=${encodeURIComponent(v.host)}`)}
                            >
                              <FolderOpen className="size-3.5" />
                            </IconButton>
                          </span>
                        ))}
                      </dd>
                    </div>
                  ) : null}
                </>
              ) : (
                <>
                  <MetaRow label="启动命令" value={app.command} mono />
                  <MetaRow label="工作目录" value={app.workdir} mono />
                  {/* v0.12:运行身份 / 环境文件 / 守护进程 */}
                  <MetaRow label="运行用户" value={app.runUser || '面板用户'} />
                  {app.envFile ? <MetaRow label="环境文件" value={app.envFile} mono /> : null}
                  <div className="flex items-start justify-between gap-4 py-2">
                    <dt className="shrink-0 text-xs text-slate-500">守护进程</dt>
                    <dd className="min-w-0 text-right">
                      <Badge tone={app.autoRestart ? 'blue' : 'slate'}>{app.autoRestart ? '开启' : '关闭'}</Badge>
                    </dd>
                  </div>
                  {app.venvPath ? (
                    <div className="flex items-start justify-between gap-4 py-2">
                      <dt className="shrink-0 text-xs text-slate-500">虚拟环境</dt>
                      <dd className="flex min-w-0 flex-wrap items-center justify-end gap-x-2 gap-y-1">
                        <span className="min-w-0 break-all text-right font-mono text-xs font-medium text-slate-800">
                          {app.venvPath}
                        </span>
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={app.status !== 'stopped' || venvMutation.isPending}
                          loading={venvMutation.isPending}
                          title={app.status === 'running' ? '先停止应用后再重建虚拟环境' : undefined}
                          onClick={() => venvMutation.mutate()}
                        >
                          重建虚拟环境
                        </Button>
                      </dd>
                    </div>
                  ) : null}
                  <MetaRow
                    label="运行环境"
                    value={
                      app.runtimeId === null ? '系统默认' : `运行环境 #${app.runtimeId}`
                    }
                  />
                  <MetaRow label="进程 PID" value={app.pid > 0 ? String(app.pid) : '—'} mono />
                </>
              )}
              <MetaRow label="开机自启动" value={app.autostart ? '是' : '否'} />
              <MetaRow label="创建时间" value={formatDateTime(app.createdAt)} />
              <MetaRow label="更新时间" value={formatDateTime(app.updatedAt)} />
            </dl>
          </CardBody>
        </Card>

        {/* 配置编辑 */}
        <Card>
          <CardHeader
            title="配置编辑"
            description={app.mode === 'docker' && !editable ? 'Docker 应用仅停止状态可修改应用配置,域名绑定可直接保存' : undefined}
          />
          <CardBody className="space-y-4">
            <div className="space-y-4 disabled:opacity-60" aria-disabled={!editable}>
              <TextField
                label="描述"
                name="edit-description"
                disabled={!editable}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
              />
              {app.mode === 'docker' ? (
                <>
                  <TextField
                    label="镜像"
                    name="edit-image"
                    disabled={!editable}
                    value={image}
                    onChange={(e) => setImage(e.target.value)}
                  />
                  <div>
                    <FieldGroupTitle
                      action={
                        <button
                          type="button"
                          disabled={!editable}
                          onClick={() => setPorts([...ports, { host: '', container: '', protocol: 'tcp' }])}
                          className="text-xs font-medium text-accent-ink transition-colors hover:text-accent-ink-hi focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 disabled:text-slate-400"
                        >
                          添加端口
                        </button>
                      }
                    >
                      端口映射
                    </FieldGroupTitle>
                    <div className="space-y-2">
                      {ports.map((row, i) => (
                        <FormRow
                          key={i}
                          onRemove={editable ? () => setPorts(ports.filter((_, j) => j !== i)) : undefined}
                        >
                          <input
                            className="lp-input"
                            aria-label="宿主机端口"
                            inputMode="numeric"
                            placeholder="宿主机端口"
                            disabled={!editable}
                            value={row.host}
                            onChange={(e) => setPorts(ports.map((r, j) => (j === i ? { ...r, host: e.target.value } : r)))}
                          />
                          <input
                            className="lp-input"
                            aria-label="容器端口"
                            inputMode="numeric"
                            placeholder="容器端口"
                            disabled={!editable}
                            value={row.container}
                            onChange={(e) =>
                              setPorts(ports.map((r, j) => (j === i ? { ...r, container: e.target.value } : r)))
                            }
                          />
                          <Select
                            className="w-24 shrink-0"
                            ariaLabel="协议"
                            disabled={!editable}
                            value={row.protocol}
                            onChange={(v) =>
                              setPorts(
                                ports.map((r, j) =>
                                  j === i ? { ...r, protocol: v as PortRow['protocol'] } : r,
                                ),
                              )
                            }
                          >
                            <option value="tcp">tcp</option>
                            <option value="udp">udp</option>
                          </Select>
                        </FormRow>
                      ))}
                      {ports.length === 0 ? (
                        <p className="rounded-lg px-3 py-2.5 text-xs text-slate-400">
                          暂无端口映射
                        </p>
                      ) : null}
                    </div>
                  </div>
                  <div>
                    <FieldGroupTitle
                      action={
                        <button
                          type="button"
                          disabled={!editable}
                          onClick={() => setVolumes([...volumes, { host: '', container: '' }])}
                          className="text-xs font-medium text-accent-ink transition-colors hover:text-accent-ink-hi focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 disabled:text-slate-400"
                        >
                          添加卷
                        </button>
                      }
                    >
                      卷挂载
                    </FieldGroupTitle>
                    <div className="space-y-2">
                      {volumes.map((row, i) => (
                        <FormRow
                          key={i}
                          onRemove={editable ? () => setVolumes(volumes.filter((_, j) => j !== i)) : undefined}
                        >
                          <input
                            className="lp-input"
                            aria-label="宿主机路径"
                            placeholder="宿主机路径"
                            disabled={!editable}
                            value={row.host}
                            onChange={(e) => setVolumes(volumes.map((r, j) => (j === i ? { ...r, host: e.target.value } : r)))}
                          />
                          <input
                            className="lp-input"
                            aria-label="容器内路径"
                            placeholder="容器内路径"
                            disabled={!editable}
                            value={row.container}
                            onChange={(e) =>
                              setVolumes(volumes.map((r, j) => (j === i ? { ...r, container: e.target.value } : r)))
                            }
                          />
                        </FormRow>
                      ))}
                      {volumes.length === 0 ? (
                        <p className="rounded-lg px-3 py-2.5 text-xs text-slate-400">
                          暂无卷挂载
                        </p>
                      ) : null}
                    </div>
                  </div>
                  <DockerDomainSection
                    value={domainForm}
                    onChange={setDomainForm}
                    portOptions={domainPortOptions}
                    existingSite={boundSite}
                    nginxInstalled={nginxQuery.data ? nginxQuery.data.installed : null}
                    errors={domainErrors}
                    disabled={busy || sitesQuery.isPending || sitesQuery.isError || (boundSite !== null && !siteCanManage(boundSite))}
                    extraBoundCount={extraBoundCount}
                  />
                </>
              ) : (
                <>
                  <TextField
                    label="启动命令"
                    name="edit-command"
                    disabled={!editable}
                    value={command}
                    onChange={(e) => setCommand(e.target.value)}
                  />
                  <TextField
                    label="工作目录"
                    name="edit-workdir"
                    disabled={!editable}
                    value={workdir}
                    onChange={(e) => setWorkdir(e.target.value)}
                  />
                </>
              )}

              <div>
                <FieldGroupTitle
                  action={
                    <button
                      type="button"
                      disabled={!editable}
                      onClick={() => setEnv([...env, { name: '', value: '' }])}
                      className="text-xs font-medium text-accent-ink transition-colors hover:text-accent-ink-hi focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 disabled:text-slate-400"
                    >
                      添加变量
                    </button>
                  }
                >
                  环境变量
                </FieldGroupTitle>
                <div className="space-y-2">
                  {env.map((row, i) => (
                    <FormRow key={i} onRemove={editable ? () => setEnv(env.filter((_, j) => j !== i)) : undefined}>
                      <input
                        className="lp-input"
                        aria-label="变量名"
                        placeholder="变量名"
                        disabled={!editable}
                        value={row.name}
                        onChange={(e) => setEnv(env.map((r, j) => (j === i ? { ...r, name: e.target.value } : r)))}
                      />
                      <input
                        className="lp-input"
                        aria-label="变量值"
                        placeholder="值"
                        disabled={!editable}
                        value={row.value}
                        onChange={(e) => setEnv(env.map((r, j) => (j === i ? { ...r, value: e.target.value } : r)))}
                      />
                    </FormRow>
                  ))}
                  {env.length === 0 ? (
                    <p className="rounded-lg px-3 py-2.5 text-xs text-slate-400">
                      暂无环境变量
                    </p>
                  ) : null}
                </div>
              </div>

              <div className="flex items-center justify-between rounded-lg px-4 py-3">
                <p className="text-sm font-medium text-slate-700">开机自启动</p>
                <Switch checked={autostart} onChange={setAutostart} disabled={!editable} label="开机自启动" />
              </div>

              {formError ? (
                <p role="alert" className="rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink">
                  {formError}
                </p>
              ) : null}

              <div className="flex justify-end">
                <Button
                  variant="primary"
                  disabled={!editable && !domainDirty}
                  loading={saveMutation.isPending}
                  onClick={() => saveMutation.mutate()}
                >
                  <Save className="size-4" />
                  保存配置
                </Button>
              </div>
            </div>
          </CardBody>
        </Card>
      </div>

      {/* 日志 */}
      <Card>
        <CardHeader title="运行日志" description="最近 200 行" />
        <CardBody>
          <LogViewer mode="sse" url={api.appLogsUrl(app.id)} heightClass="h-96" />
        </CardBody>
      </Card>

      <ConfirmDialog
        open={uninstallOpen}
        title={`卸载应用「${app.name}」`}
        description={
          app.mode === 'docker'
            ? '将删除容器并移除应用记录,确认后自动弹出任务日志跟进卸载进度。'
            : '将停止托管进程并移除应用记录。'
        }
        confirmText="确认卸载"
        danger
        loading={opMutation.isPending}
        onConfirm={() => {
          setUninstallOpen(false)
          opMutation.mutate({ operation: 'uninstall' })
        }}
        onClose={() => setUninstallOpen(false)}
      />
    </div>
  )
}
