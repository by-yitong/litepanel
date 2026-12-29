import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Braces, Coffee, FileCode2, Hexagon, Package, Plus, RefreshCw, ScrollText, Settings2, Star, Terminal, Trash2, Unlink } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, qk } from '../api/client'
import type { Runtime, RuntimeFlavor, RuntimeName, TaskPage } from '../api/types'
import { useTaskLog } from '../components/tasks/TaskLogContext'
import { Badge, StatusDot } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { Card } from '../components/ui/Card'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { DataTable } from '../components/ui/DataTable'
import { Dialog } from '../components/ui/Dialog'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { FormError, SelectField, TextField } from '../components/ui/Field'
import { SkeletonRows } from '../components/ui/Skeleton'
import { Spinner } from '../components/ui/Spinner'
import { useMe } from '../hooks/useMe'
import { useToast } from '../components/ui/Toast'
import { runtimeStatusMeta } from '../lib/labels'
import { cn, formatDateTime } from '../lib/format'
import { PHPManageDialog } from './runtimes/PHPManageDialog'

const RUNTIME_OPTIONS: Array<{ name: RuntimeName; label: string; icon: typeof Hexagon }> = [
  { name: 'node', label: 'Node.js', icon: Hexagon },
  { name: 'python', label: 'Python', icon: FileCode2 },
  { name: 'java', label: 'Java', icon: Coffee },
  { name: 'go', label: 'Go', icon: Package },
  { name: 'php', label: 'PHP', icon: Braces },
]

function runtimeIcon(name: string): typeof Hexagon {
  return RUNTIME_OPTIONS.find((r) => r.name === name)?.icon ?? Terminal
}

/** 查询参数里的运行环境名校验(非法值按未传处理) */
function parseRuntimeName(value: string | null): RuntimeName | null {
  return RUNTIME_OPTIONS.some((r) => r.name === value) ? (value as RuntimeName) : null
}

function runtimeLabel(name: RuntimeName): string {
  return RUNTIME_OPTIONS.find((r) => r.name === name)?.label ?? name
}

/** 该运行环境最新一次匹配类型任务的 id(任务列表按 id 倒序,取首个命中);无则 null。 */
function latestRuntimeTaskId(page: TaskPage | undefined, type: 'runtime_install' | 'runtime_uninstall', runtimeId: number): number | null {
  const hit = page?.items.find((t) => t.type === type && t.targetType === 'runtime' && t.targetId === runtimeId)
  return hit ? hit.id : null
}

/** PHP 安装方式选项(模块级常量,避免渲染期重复创建;推荐项在前且默认选中) */
const PHP_FLAVOR_OPTIONS: ReadonlyArray<{
  key: RuntimeFlavor
  title: string
  desc: string
  badge?: string
  tip: string
}> = [
  {
    key: 'source',
    title: '源码编译',
    desc: '支持在线安装扩展,编译约 10~30 分钟',
    badge: '推荐',
    tip: '从源码编译安装,安装后支持在线安装/卸载扩展,编译耗时 10~30 分钟',
  },
  {
    key: 'static',
    title: '极速安装',
    desc: 'static-php 预编译包,几分钟完成,不支持扩展',
    tip: '使用 static-php 预编译包快速安装,几分钟完成,不支持在线安装扩展',
  },
]

/** 安装运行环境对话框(initialName 为带参跳入时的预选环境,靠 key 重挂载生效) */
function InstallRuntimeDialog({
  open,
  initialName,
  onClose,
}: {
  open: boolean
  initialName: RuntimeName | null
  onClose: () => void
}) {
  const { openLog } = useTaskLog()
  const { toast } = useToast()
  const queryClient = useQueryClient()
  const [name, setName] = useState<RuntimeName | null>(initialName)
  const [version, setVersion] = useState('')
  // 仅 php 出现安装方式选择,源码编译为推荐默认;其他环境不传 flavor,行为不变
  const [flavor, setFlavor] = useState<RuntimeFlavor>('source')
  const withFlavor = name === 'php'
  const isSourceMode = withFlavor && flavor === 'source'

  const versionsQuery = useQuery({
    queryKey: qk.remoteVersions(name ?? '', withFlavor ? flavor : undefined),
    queryFn: () => api.remoteVersions(name as RuntimeName, withFlavor ? flavor : undefined),
    enabled: open && name !== null,
    // 切换环境/安装方式保留上一份版本列表不闪空
    placeholderData: (prev) => prev,
    staleTime: 5 * 60_000,
    retry: 1,
  })

  const installMutation = useMutation({
    mutationFn: () => {
      if (!name) throw new Error('未选择运行环境')
      return api.createRuntime(withFlavor ? { name, version, flavor } : { name, version })
    },
    onSuccess: (result) => {
      toast(`${result.runtime.name} ${result.runtime.version} 安装任务已创建`, 'success')
      void queryClient.invalidateQueries({ queryKey: qk.runtimes })
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
      // 自动弹出任务日志,实时跟随下载与解包进度
      openLog(result.taskId)
      onClose()
      setName(null)
      setVersion('')
      setFlavor('source')
    },
    onError: (err) => {
      toast(err instanceof Error ? err.message : '提交失败', 'error')
    },
  })

  const submit = () => {
    if (!name || !version) return
    installMutation.mutate()
  }

  const versions = versionsQuery.data ?? []
  const versionsError =
    versionsQuery.error instanceof Error ? versionsQuery.error.message : '未知错误'

  return (
    <Dialog open={open} title="安装运行环境" description="进度见任务日志" onClose={onClose}>
      <div className="space-y-4">
        <div>
          <p className="lp-label">选择环境</p>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-5">
            {RUNTIME_OPTIONS.map(({ name: key, label, icon: Icon }) => (
              <button
                key={key}
                type="button"
                onClick={() => {
                  setName(key)
                  setVersion('')
                  setFlavor('source')
                }}
                aria-pressed={name === key}
                className={cn(
                  'flex flex-col items-center gap-1.5 rounded-lg px-3 py-3 text-sm transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  name === key
                    ? 'bg-blue-600 text-white'
                    : 'text-slate-600 hover:bg-slate-50',
                )}
              >
                <Icon className="size-5" aria-hidden />
                {label}
              </button>
            ))}
          </div>
        </div>

        {withFlavor ? (
          <div>
            <p className="lp-label">安装方式</p>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {PHP_FLAVOR_OPTIONS.map(({ key, title, desc, badge, tip }) => {
                const active = flavor === key
                return (
                  <button
                    key={key}
                    type="button"
                    title={tip}
                    aria-pressed={active}
                    onClick={() => {
                      setFlavor(key)
                      setVersion('')
                    }}
                    className={cn(
                      'flex flex-col items-start gap-1 rounded-lg border px-3 py-2.5 text-left transition-colors',
                      'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                      active
                        ? 'border-blue-600 bg-blue-600/5'
                        : 'border-hairline text-slate-600 hover:bg-slate-50',
                    )}
                  >
                    <span className="flex items-center gap-1.5 text-sm font-medium text-slate-900">
                      {title}
                      {badge ? (
                        <span className="rounded-full bg-blue-600 px-1.5 py-0.5 text-[10px] leading-none text-white">
                          {badge}
                        </span>
                      ) : null}
                    </span>
                    <span className="text-xs leading-relaxed text-slate-500">{desc}</span>
                  </button>
                )
              })}
            </div>
          </div>
        ) : null}

        {name ? (
          versionsQuery.isPending ? (
            <div className="flex items-center justify-center gap-2 rounded-lg py-3 text-sm text-slate-500">
              <Spinner className="size-4" />
              正在获取可用版本…
            </div>
          ) : versionsQuery.isError ? (
            isSourceMode ? (
              <ErrorState
                message={`版本列表加载失败:${versionsError}`}
                onRetry={() => void versionsQuery.refetch()}
              />
            ) : (
              <div className="flex items-center justify-between gap-3 rounded-lg bg-red-500/10 px-4 py-3">
                <p className="text-xs text-danger-ink">版本列表加载失败:{versionsError}</p>
                <Button size="sm" variant="secondary" onClick={() => void versionsQuery.refetch()}>
                  <RefreshCw className="size-3.5" />
                  重试
                </Button>
              </div>
            )
          ) : versions.length === 0 && isSourceMode ? (
            <EmptyState
              icon={Package}
              title="暂无可安装版本"
              description="镜像源可能暂不可用,可重新获取"
              action={
                <Button size="sm" variant="secondary" onClick={() => void versionsQuery.refetch()}>
                  <RefreshCw className="size-3.5" />
                  重新获取
                </Button>
              }
            />
          ) : (
            <SelectField
              label="版本"
              name="runtime-version"
              value={version}
              onChange={(e) => setVersion(e.target.value)}
            >
              <option value="">请选择版本</option>
              {versions.map((v) => (
                <option key={v.version} value={v.version}>
                  {v.version}
                </option>
              ))}
            </SelectField>
          )
        ) : (
          <p className="rounded-lg px-3 py-2.5 text-xs text-slate-400">
            请先选择环境类型
          </p>
        )}

        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={installMutation.isPending}>
            取消
          </Button>
          <Button
            variant="primary"
            disabled={!name || !version}
            loading={installMutation.isPending}
            onClick={submit}
          >
            创建安装任务
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

/** 依赖安装对话框 */
function DependencyDialog({
  runtime,
  onClose,
}: {
  runtime: Runtime | null
  onClose: () => void
}) {
  const { openLog } = useTaskLog()
  const { toast } = useToast()
  const queryClient = useQueryClient()
  const [workdir, setWorkdir] = useState('')
  const [mode, setMode] = useState<'args' | 'command'>('args')
  const [args, setArgs] = useState('')
  const [command, setCommand] = useState('')
  const [error, setError] = useState<string | null>(null)

  const depMutation = useMutation({
    mutationFn: () => {
      if (!runtime) throw new Error('未选择运行环境')
      const payload =
        mode === 'args'
          ? { workdir: workdir.trim(), args: args.trim().split(/\s+/).filter(Boolean) }
          : { workdir: workdir.trim(), command: command.trim() }
      return api.installDependencies(runtime.id, payload)
    },
    onSuccess: (result) => {
      toast('依赖安装任务已创建', 'success')
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
      // 自动弹出任务日志,实时跟随依赖安装输出
      openLog(result.taskId)
      onClose()
    },
    onError: (err) => {
      setError(err instanceof Error ? err.message : '提交失败')
    },
  })

  const submit = () => {
    setError(null)
    if (!workdir.trim()) {
      setError('请输入项目目录')
      return
    }
    if (mode === 'args' && !args.trim()) {
      setError('请输入包管理器参数,如 install')
      return
    }
    if (mode === 'command' && !command.trim()) {
      setError('请输入自定义命令')
      return
    }
    depMutation.mutate()
  }

  return (
    <Dialog
      open={runtime !== null}
      title={`安装依赖 · ${runtime?.name ?? ''} ${runtime?.version ?? ''}`}
      onClose={onClose}
    >
      <div className="space-y-4">
        <TextField
          label="项目目录"
          name="dep-workdir"
          placeholder="如 /opt/my-app"
          value={workdir}
          onChange={(e) => setWorkdir(e.target.value)}
        />
        <div>
          <p className="lp-label">执行方式</p>
          <div className="grid grid-cols-2 gap-1 rounded-lg bg-slate-100 p-1">
            {(
              [
                { key: 'args', label: '包管理器参数' },
                { key: 'command', label: '自定义命令' },
              ] as const
            ).map(({ key, label }) => (
              <button
                key={key}
                type="button"
                aria-pressed={mode === key}
                onClick={() => setMode(key)}
                className={cn(
                  'rounded-md px-3 py-1.5 text-sm font-medium transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  mode === key
                    ? 'bg-blue-600 text-white shadow-xs'
                    : 'text-slate-500 hover:text-slate-700',
                )}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
        {mode === 'args' ? (
          <TextField
            label="参数"
            name="dep-args"
            placeholder={`如 install(node 为 npm 参数,空格分隔)`}
            value={args}
            onChange={(e) => setArgs(e.target.value)}
          />
        ) : (
          <TextField
            label="命令"
            name="dep-command"
            placeholder="如 npm install --registry=https://registry.npmmirror.com"
            value={command}
            onChange={(e) => setCommand(e.target.value)}
          />
        )}
        <FormError message={error} />
        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={depMutation.isPending}>
            取消
          </Button>
          <Button variant="primary" loading={depMutation.isPending} onClick={submit}>
            创建任务
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

export default function RuntimesPage() {
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { toast } = useToast()
  const { isAdmin } = useMe()

  const [searchParams, setSearchParams] = useSearchParams()
  // 站点页管理条带参跳入:?name=go 仅显示该环境;?install=go 打开安装弹窗并预选
  const nameFilter = parseRuntimeName(searchParams.get('name'))
  const installParam = parseRuntimeName(searchParams.get('install'))
  const [installOpen, setInstallOpen] = useState(false)
  const [installInitial, setInstallInitial] = useState<RuntimeName | null>(null)
  const installDialogOpen = installOpen || installParam !== null
  const installDialogInitial = installParam ?? installInitial
  const openInstall = (name?: RuntimeName) => {
    setInstallInitial(name ?? null)
    setInstallOpen(true)
  }
  const closeInstall = () => {
    setInstallOpen(false)
    setInstallInitial(null)
    if (installParam !== null) {
      const next = new URLSearchParams(searchParams)
      next.delete('install')
      setSearchParams(next, { replace: true })
    }
  }
  const clearNameFilter = () => {
    const next = new URLSearchParams(searchParams)
    next.delete('name')
    setSearchParams(next, { replace: true })
  }
  const [depTarget, setDepTarget] = useState<Runtime | null>(null)
  const [uninstallTarget, setUninstallTarget] = useState<Runtime | null>(null)
  const [phpTarget, setPhpTarget] = useState<Runtime | null>(null)

  const runtimesQuery = useQuery({
    queryKey: qk.runtimes,
    queryFn: api.listRuntimes,
    // 安装/卸载状态实时跟进,不吃全局 30 秒 staleTime
    staleTime: 0,
    refetchInterval: 5000,
  })

  const defaultMutation = useMutation({
    mutationFn: (id: number) => api.setDefaultRuntime(id),
    onSuccess: () => {
      // 配置结果由表格星标呈现,不发成功 toast
      void queryClient.invalidateQueries({ queryKey: qk.runtimes })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
  })

  const unlinkMutation = useMutation({
    mutationFn: (id: number) => api.unlinkRuntime(id),
    onSuccess: () => {
      toast('已取消命令行配置', 'success')
      void queryClient.invalidateQueries({ queryKey: qk.runtimes })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
  })

  const uninstallMutation = useMutation({
    mutationFn: (id: number) => api.deleteRuntime(id),
    onSuccess: (result) => {
      toast('卸载任务已创建', 'info')
      // 自动弹出任务日志,实时跟随卸载进度
      openLog(result.taskId)
      void queryClient.invalidateQueries({ queryKey: qk.runtimes })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
  })

  const reinstallMutation = useMutation({
    mutationFn: (id: number) => api.reinstallRuntime(id),
    onSuccess: (result) => {
      toast('重装任务已创建', 'info')
      // 自动弹出任务日志,实时跟随重装进度
      openLog(result.taskId)
      void queryClient.invalidateQueries({ queryKey: qk.runtimes })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
  })

  const runtimes = runtimesQuery.data ?? []
  const visibleRuntimes = nameFilter ? runtimes.filter((r) => r.name === nameFilter) : runtimes

  // busy/error 行「查看日志」的数据源:该环境最新一次安装/卸载任务。
  // 仅在存在对应状态行时才拉取,type 服务端过滤 + 5s 轮询跟 runtimes 对齐。
  const hasInstallLogRows = runtimes.some((r) => r.status === 'installing' || r.status === 'error')
  const hasUninstallRows = runtimes.some((r) => r.status === 'uninstalling')
  const installTasksQuery = useQuery({
    queryKey: qk.tasks({ type: 'runtime_install', page: 1, pageSize: 50 }),
    queryFn: () => api.tasks({ type: 'runtime_install', page: 1, pageSize: 50 }),
    enabled: hasInstallLogRows,
    staleTime: 0,
    refetchInterval: 5000,
  })
  const uninstallTasksQuery = useQuery({
    queryKey: qk.tasks({ type: 'runtime_uninstall', page: 1, pageSize: 50 }),
    queryFn: () => api.tasks({ type: 'runtime_uninstall', page: 1, pageSize: 50 }),
    enabled: hasUninstallRows,
    staleTime: 0,
    refetchInterval: 5000,
  })

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">运行环境</h1>
          {nameFilter ? (
            <>
              <Badge tone="blue">仅显示 {runtimeLabel(nameFilter)}</Badge>
              <Button size="sm" variant="secondary" onClick={clearNameFilter}>
                查看全部
              </Button>
            </>
          ) : null}
        </div>
        {isAdmin ? (
          <Button variant="primary" onClick={() => openInstall()}>
            <Plus className="size-4" />
            安装运行环境
          </Button>
        ) : null}
      </header>

      <Card className="overflow-hidden">
        {runtimesQuery.isPending ? (
          <SkeletonRows rows={4} />
        ) : runtimesQuery.isError ? (
          <ErrorState
            message={`运行环境加载失败:${runtimesQuery.error instanceof Error ? runtimesQuery.error.message : '未知错误'}`}
            onRetry={() => void runtimesQuery.refetch()}
          />
        ) : visibleRuntimes.length === 0 && nameFilter ? (
          <EmptyState
            icon={runtimeIcon(nameFilter)}
            title={`尚未安装 ${runtimeLabel(nameFilter)}`}
            action={
              <div className="flex flex-wrap items-center justify-center gap-2">
                <Button variant="primary" onClick={() => openInstall(nameFilter)}>
                  <Plus className="size-4" />
                  安装 {runtimeLabel(nameFilter)}
                </Button>
                {runtimes.length > 0 ? (
                  <Button variant="secondary" onClick={clearNameFilter}>
                    查看全部
                  </Button>
                ) : null}
              </div>
            }
          />
        ) : runtimes.length === 0 ? (
          <EmptyState
            icon={Package}
            title="暂无运行环境"
            description="点击「安装运行环境」添加"
            action={
              <Button variant="primary" onClick={() => openInstall()}>
                <Plus className="size-4" />
                安装运行环境
              </Button>
            }
          />
        ) : (
          <div className="overflow-x-auto">
            <DataTable
              data={visibleRuntimes}
              rowKey={(runtime) => runtime.id}
              columns={[
                {
                  id: 'name',
                  header: '环境',
                  accessor: (runtime) => runtime.name,
                  cell: (runtime) => {
                    const Icon = runtimeIcon(runtime.name)
                    return (
                      <span className="flex items-center gap-2 font-medium text-slate-900">
                        <Icon className="size-4 text-accent-ink" aria-hidden />
                        {runtime.name}
                      </span>
                    )
                  },
                },
                {
                  id: 'version',
                  header: '版本',
                  accessor: (runtime) => runtime.version,
                  cellClassName: 'font-mono text-xs',
                  cell: (runtime) => runtime.version,
                },
                {
                  id: 'isDefault',
                  header: '命令行',
                  accessor: (runtime) => Number(runtime.isDefault),
                  cell: (runtime) =>
                    runtime.isDefault ? (
                      <span
                        className="inline-flex items-center gap-1 text-xs font-medium text-accent-ink-hi"
                        title="php/node 等命令当前指向该版本"
                      >
                        <Star className="size-3.5 fill-accent-ink text-accent-ink" aria-hidden />
                        已配置
                      </span>
                    ) : (
                      <span className="text-xs text-slate-400">—</span>
                    ),
                },
                {
                  id: 'status',
                  header: '状态',
                  accessor: (runtime) => runtime.status,
                  cell: (runtime) => {
                    const status = runtimeStatusMeta(runtime.status)
                    return (
                      <>
                        <Badge tone={status.tone}>
                          <StatusDot tone={status.tone} pulse={runtime.status === 'installing'} />
                          {status.label}
                        </Badge>
                        {runtime.status === 'error' && runtime.message ? (
                          <p className="mt-1 max-w-48 truncate text-xs text-danger-ink" title={runtime.message}>
                            {runtime.message}
                          </p>
                        ) : null}
                      </>
                    )
                  },
                },
                {
                  id: 'installPath',
                  header: '安装路径',
                  accessor: (runtime) => runtime.installPath,
                  cellClassName: 'max-w-56 truncate font-mono text-xs',
                  cell: (runtime) => <span title={runtime.installPath}>{runtime.installPath}</span>,
                },
                {
                  id: 'createdAt',
                  header: '安装时间',
                  accessor: (runtime) => runtime.createdAt,
                  cellClassName: 'whitespace-nowrap text-xs',
                  cell: (runtime) => formatDateTime(runtime.createdAt),
                },
                {
                  id: 'actions',
                  header: '操作',
                  headerClassName: 'text-right',
                  cell: (runtime) => {
                    const busy = runtime.status === 'installing' || runtime.status === 'uninstalling'
                    const logTaskId =
                      runtime.status === 'uninstalling'
                        ? latestRuntimeTaskId(uninstallTasksQuery.data, 'runtime_uninstall', runtime.id)
                        : latestRuntimeTaskId(installTasksQuery.data, 'runtime_install', runtime.id)
                    return (
                      <div className="flex justify-end gap-1.5">
                        {isAdmin ? (
                          <>
                            {runtime.status === 'installing' ||
                            runtime.status === 'uninstalling' ||
                            runtime.status === 'error' ? (
                              <Button
                                size="sm"
                                variant="secondary"
                                title="查看该环境最近一次安装/卸载任务的日志"
                                disabled={logTaskId === null}
                                onClick={() => {
                                  if (logTaskId !== null) openLog(logTaskId)
                                }}
                              >
                                <ScrollText className="size-3.5" />
                                查看日志
                              </Button>
                            ) : null}
                            {runtime.isDefault ? (
                              <Button
                                size="sm"
                                variant="secondary"
                                title="删除命令软链,php/node 等命令不再指向该版本"
                                disabled={busy}
                                loading={unlinkMutation.isPending && unlinkMutation.variables === runtime.id}
                                onClick={() => unlinkMutation.mutate(runtime.id)}
                              >
                                <Unlink className="size-3.5" />
                                取消配置
                              </Button>
                            ) : runtime.status === 'ready' ? (
                              <Button
                                size="sm"
                                variant="secondary"
                                title="配置后 php/node 等命令将指向该版本"
                                loading={defaultMutation.isPending && defaultMutation.variables === runtime.id}
                                onClick={() => defaultMutation.mutate(runtime.id)}
                              >
                                配置到命令行
                              </Button>
                            ) : null}
                            {/* php 的依赖/命令操作由「管理」弹窗承接,列表不再放依赖安装入口 */}
                            {runtime.name !== 'php' && runtime.status === 'ready' ? (
                              <Button
                                size="sm"
                                variant="secondary"
                                onClick={() => setDepTarget(runtime)}
                              >
                                <Terminal className="size-3.5" />
                                依赖安装
                              </Button>
                            ) : null}
                            {runtime.name === 'php' && runtime.status === 'ready' ? (
                              <Button
                                size="sm"
                                variant="secondary"
                                title="管理 PHP 服务、配置、扩展与日志"
                                onClick={() => setPhpTarget(runtime)}
                              >
                                <Settings2 className="size-3.5" />
                                管理
                              </Button>
                            ) : null}
                            {runtime.status === 'error' ? (
                              <Button
                                size="sm"
                                variant="secondary"
                                title="按原安装方式重跑安装任务"
                                loading={reinstallMutation.isPending && reinstallMutation.variables === runtime.id}
                                onClick={() => reinstallMutation.mutate(runtime.id)}
                              >
                                <RefreshCw className="size-3.5" />
                                重新安装
                              </Button>
                            ) : null}
                            <Button
                              size="sm"
                              variant="danger"
                              disabled={busy}
                              onClick={() => setUninstallTarget(runtime)}
                            >
                              <Trash2 className="size-3.5" />
                              卸载
                            </Button>
                          </>
                        ) : null}
                      </div>
                    )
                  },
                },
              ]}
            />
          </div>
        )}
      </Card>

      {/* key 随预选环境与开关变化重挂载:带参跳入时预选生效,重开不残留上次选择 */}
      <InstallRuntimeDialog
        key={`${installDialogInitial ?? 'none'}-${installDialogOpen}`}
        open={installDialogOpen}
        initialName={installDialogInitial}
        onClose={closeInstall}
      />

      <DependencyDialog runtime={depTarget} onClose={() => setDepTarget(null)} />

      {/* key 按 runtime id 重挂载:切换目标或重开时回到「服务」tab 并重置各 tab 状态 */}
      <PHPManageDialog
        key={phpTarget?.id ?? 'closed'}
        runtime={phpTarget}
        onClose={() => setPhpTarget(null)}
      />

      <ConfirmDialog
        open={uninstallTarget !== null}
        title={`卸载 ${uninstallTarget?.name ?? ''} ${uninstallTarget?.version ?? ''}`}
        description="将删除安装目录,确认后自动弹出任务日志跟进卸载进度。引用该环境的应用需改用其他环境。"
        confirmText="确认卸载"
        danger
        loading={uninstallMutation.isPending}
        onConfirm={() => {
          if (uninstallTarget) uninstallMutation.mutate(uninstallTarget.id)
          setUninstallTarget(null)
        }}
        onClose={() => setUninstallTarget(null)}
      />
    </div>
  )
}
