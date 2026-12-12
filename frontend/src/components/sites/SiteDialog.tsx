import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Network, ShieldAlert, ShieldQuestion } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { api, normalizeEnvRows, qk, type EnvRow } from '../../api/client'
import type {
  App,
  CreateSitePayload,
  DnsCheck,
  Runtime,
  SiteHttpsMode,
  SiteType,
} from '../../api/types'
import { cn, phpMinorVersion } from '../../lib/format'
import { EnvRows } from '../apps/EnvRows'
import { useTaskLog } from '../tasks/TaskLogContext'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { SelectField, TextField } from '../ui/Field'
import { Spinner } from '../ui/Spinner'
import { Switch } from '../ui/Switch'
import { Tabs, TabsList, TabsTrigger } from '../ui/Tabs'
import { useToast } from '../ui/Toast'
import { SITE_TYPE_TABS, siteTypeIsProject, siteTypeMeta, siteTypeUsesRoot, siteTypeUsesUpstream } from './site-meta'

export interface SiteDialogProps {
  open: boolean
  /** 新建时由页面选定的类型(页面类型 tab 传入);提供则弹窗不再显示类型 tab */
  defaultType?: SiteType
  onClose: () => void
}

interface SiteFormState {
  type: SiteType
  domainsText: string
  upstream: string
  /** 关联应用 id('' = 未关联) */
  upstreamAppId: string
  /** wwwrootBase 下的相对后缀 */
  rootSuffix: string
  /** 用户手动改过后缀后不再跟随主域名 */
  rootTouched: boolean
  httpsMode: SiteHttpsMode
  certPath: string
  keyPath: string
  remark: string
  phpRuntimeId: string
  /** v0.10.1 binary:启动命令(必填 ≤500 字符,创建后不可改) */
  command: string
  /** v0.10.1 binary:监听端口(1-65535,字符串态输入) */
  port: string
  /** v0.10.1 binary:工作目录(可选) */
  workDir: string
  /** v0.11 项目式(node/go/python/java):运行环境 id('' = 系统默认环境) */
  projectRuntimeId: string
  /** v0.11 项目式:环境变量输入行 */
  projectEnv: EnvRow[]
  /** v0.11 仅 python:使用虚拟环境(.venv 固定建在项目路径下) */
  useVenv: boolean
  /** v0.11 node/python:创建后安装依赖(默认开) */
  installDeps: boolean
  /** v0.12 项目式:环境变量来源('none' 不注入 / 'inline' 逐条填写 / 'file' 从文件加载) */
  projectEnvMode: ProjectEnvMode
  /** v0.12 项目式:环境变量文件绝对路径(projectEnvMode='file' 时使用) */
  envFile: string
  /** v0.12 项目式:建站成功后在防火墙放行项目端口(默认关) */
  openPort: boolean
  /** v0.12 项目式:守护进程(默认开) */
  autoRestart: boolean
  /** v0.12 项目式:进程运行用户('' = 以面板用户运行) */
  runUser: string
}

const emptyForm: SiteFormState = {
  type: 'static',
  domainsText: '',
  upstream: '',
  upstreamAppId: '',
  rootSuffix: '',
  rootTouched: false,
  httpsMode: 'auto',
  certPath: '',
  keyPath: '',
  remark: '',
  phpRuntimeId: '',
  command: '',
  port: '',
  workDir: '',
  projectRuntimeId: '',
  projectEnv: [],
  useVenv: false,
  installDeps: true,
  projectEnvMode: 'none',
  envFile: '',
  openPort: false,
  autoRestart: true,
  runUser: '',
}

/** tab 顺序与文案见 site-meta.SITE_TYPE_TABS(与站点页共用) */

const HTTPS_OPTIONS: Array<{ key: SiteHttpsMode; label: string; hint: string }> = [
  { key: 'auto', label: '自动(推荐)', hint: '需将域名 A 记录指向本机' },
  { key: 'http', label: '仅 HTTP', hint: '不申请证书,仅明文访问' },
  { key: 'manual', label: '手动证书', hint: '自行填写证书与私钥路径' },
]

/** v0.11:项目式站点按类型的启动命令占位符 */
const PROJECT_COMMAND_PLACEHOLDER: Partial<Record<SiteType, string>> = {
  node: 'npm run start',
  go: './main',
  python: 'python main.py',
  java: 'java -jar app.jar',
}

/** v0.11:python 环境模式单选(useVenv 与选项一一对应) */
const PYTHON_ENV_MODES: Array<{ venv: boolean; label: string; hint: string }> = [
  { venv: false, label: '全局环境', hint: '使用上方所选 Python 解释器直接运行' },
  { venv: true, label: '虚拟环境(.venv)', hint: '在项目路径下创建 .venv,依赖装入其中' },
]

/** v0.12:项目式站点环境变量来源模式(指定变量与文件互斥) */
type ProjectEnvMode = 'none' | 'inline' | 'file'

/** v0.12:环境变量来源三模式单选 */
const PROJECT_ENV_MODES: Array<{ key: ProjectEnvMode; label: string; hint: string }> = [
  { key: 'none', label: '无', hint: '不注入环境变量' },
  { key: 'inline', label: '指定变量', hint: '在下方逐条填写变量' },
  { key: 'file', label: '从文件加载', hint: '读取 env 文件中的 KEY=VALUE' },
]

/** 多行文本 → 去重域名列表 */
function parseDomains(text: string): string[] {
  return Array.from(new Set(text.split('\n').map((line) => line.trim()).filter(Boolean)))
}

/** Docker 应用选项文案:应用名 + 端口映射 */
function dockerAppOptionLabel(app: App): string {
  if (app.ports.length === 0) return `${app.name}(无端口映射)`
  return `${app.name}(${app.ports.map((p) => `${p.host}:${p.container}`).join(', ')})`
}

/** 域名解析检测结果内联展示 */
function DnsResult({ result }: { result: DnsCheck }) {
  const resolvedText = result.resolved.length > 0 ? result.resolved.join('、') : '无解析记录'
  const localText = [...result.localIps, result.publicIp].filter(Boolean).join('、') || '未知'

  if (result.match === true) {
    return (
      <div className="mt-3 flex items-start gap-2 rounded-lg bg-emerald-500/10 px-3 py-2 text-xs text-ok-ink">
        <Check className="mt-0.5 size-3.5 shrink-0 text-ok-ink" aria-hidden />
        <div className="min-w-0">
          <p className="font-medium">已指向本机</p>
          <p className="mt-0.5 break-all">解析地址:{resolvedText}</p>
        </div>
      </div>
    )
  }

  if (result.match === false) {
    return (
      <div className="mt-3 flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink">
        <ShieldAlert className="mt-0.5 size-3.5 shrink-0 text-danger-ink" aria-hidden />
        <div className="min-w-0">
          <p className="font-medium">未指向本机</p>
          <p className="mt-0.5 break-all">域名解析:{resolvedText}</p>
          <p className="mt-0.5 break-all">本机 IP:{localText}</p>
        </div>
      </div>
    )
  }

  return (
    <div className="mt-3 flex items-start gap-2 rounded-lg bg-slate-50 px-3 py-2 text-xs text-slate-600">
      <ShieldQuestion className="mt-0.5 size-3.5 shrink-0 text-slate-400" aria-hidden />
      <div className="min-w-0">
        <p className="font-medium">无法判定域名是否指向本机</p>
        {result.resolved.length > 0 ? <p className="mt-0.5 break-all">域名解析:{resolvedText}</p> : null}
        {result.publicIp ? <p className="mt-0.5 break-all">公网 IP:{result.publicIp}</p> : null}
      </div>
    </div>
  )
}

/** 规划中的禁用开关行(创建数据库 / 创建 FTP) */
function PlannedSwitchRow({ label }: { label: string }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <span className="flex min-w-0 items-center gap-2 text-sm text-slate-500">
        {label}
        <Badge tone="slate">规划中</Badge>
      </span>
      <Switch checked={false} disabled onChange={() => {}} label={`${label}(规划中,暂不可用)`} />
    </div>
  )
}

/**
 * 新建站点弹窗(v0.8 起仅承担创建;已有站点的修改一律走 SiteConfigDialog 配置面板)。
 */
export function SiteDialog({ open, defaultType, onClose }: SiteDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { openLog } = useTaskLog()

  const [form, setForm] = useState<SiteFormState>(emptyForm)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [dnsChecking, setDnsChecking] = useState(false)
  const [dnsResult, setDnsResult] = useState<DnsCheck | null>(null)
  const [dnsError, setDnsError] = useState<string | null>(null)

  // 打开时重置;页面已选定类型则直接采用
  useEffect(() => {
    if (!open) return
    setForm(defaultType ? { ...emptyForm, type: defaultType } : emptyForm)
    setErrors({})
    setDnsResult(null)
    setDnsError(null)
  }, [open, defaultType])

  // 站点可选项(wwwrootBase 前缀)
  const optionsQuery = useQuery({
    queryKey: qk.siteOptions,
    queryFn: api.siteOptions,
    staleTime: 60_000,
    enabled: open,
  })
  const wwwrootBase = (optionsQuery.data?.wwwrootBase ?? '').replace(/\/+$/, '')

  const appsQuery = useQuery({ queryKey: qk.apps, queryFn: api.listApps, staleTime: 60_000, enabled: open })
  const apps = useMemo(() => appsQuery.data ?? [], [appsQuery.data])
  const localApps = useMemo(() => apps.filter((a) => a.mode === 'local'), [apps])
  const dockerApps = useMemo(() => apps.filter((a) => a.mode === 'docker'), [apps])

  // v0.10.1 binary:三字段专用分支(不显示 upstream 手填与关联应用下拉)
  const isBinary = form.type === 'binary'
  // v0.11:node/go/python/java 走项目式表单(启动命令/项目端口/项目路径/运行环境)
  const isProjectType = siteTypeIsProject(form.type) && !isBinary

  // PHP 版本下拉(v0.11 起项目类型的运行环境下拉同样需要)仅在对应 tab 拉取
  const runtimesQuery = useQuery({
    queryKey: qk.runtimes,
    queryFn: api.listRuntimes,
    staleTime: 60_000,
    enabled: open && (form.type === 'php' || isProjectType),
  })
  // RuntimeName 已含 php(v0.4);仅 ready 的环境可用于建站(installing 中同样视为不可建)
  const phpRuntimes = useMemo(
    () => (runtimesQuery.data ?? []).filter((r) => r.name === 'php'),
    [runtimesQuery.data],
  )
  const readyPhpRuntimes = useMemo(
    () => phpRuntimes.filter((r) => r.status === 'ready'),
    [phpRuntimes],
  )
  // 下拉选项按 minor 去重(同 minor 多个环境提交结果一致);is_default 项优先保留
  const readyPhpOptions = useMemo<Runtime[]>(() => {
    const byMinor = new Map<string, Runtime>()
    for (const r of readyPhpRuntimes) {
      const minor = phpMinorVersion(r.version)
      const prev = byMinor.get(minor)
      if (!prev || (!prev.isDefault && r.isDefault)) byMinor.set(minor, r)
    }
    return [...byMinor.values()]
  }, [readyPhpRuntimes])
  // v0.11 项目式:该类型 ready 的运行环境(r.name 与站点类型同名匹配)
  const readyProjectRuntimes = useMemo(
    () => (runtimesQuery.data ?? []).filter((r) => r.name === form.type && r.status === 'ready'),
    [runtimesQuery.data, form.type],
  )
  // 「无 php 运行环境」:未安装或已卸载(提示横幅的判定)
  const phpBlocked = form.type === 'php' && !runtimesQuery.isPending && phpRuntimes.length === 0
  // 提交禁用收紧:无 ready 状态的 php 环境
  const phpNotReady = form.type === 'php' && !runtimesQuery.isPending && readyPhpRuntimes.length === 0
  const phpInstalling = phpRuntimes.some((r) => r.status === 'installing')

  const firstDomain = parseDomains(form.domainsText)[0] ?? ''
  const needsUpstream = siteTypeUsesUpstream(form.type)
  const needsRoot = siteTypeUsesRoot(form.type)
  const rootPending = needsRoot && optionsQuery.isPending

  // 首个域名变化后,旧检测结果不再有效
  useEffect(() => {
    setDnsResult(null)
    setDnsError(null)
  }, [firstDomain])

  // php 多实例:默认选中 is_default 的 ready 环境(无默认标记时取第一个);用户手动选择后不再覆盖
  const defaultPhpRuntimeId = useMemo(
    () => readyPhpOptions.find((r) => r.isDefault)?.id ?? readyPhpOptions[0]?.id ?? null,
    [readyPhpOptions],
  )
  useEffect(() => {
    if (form.type !== 'php' || form.phpRuntimeId || defaultPhpRuntimeId == null) return
    setForm((prev) =>
      prev.phpRuntimeId === String(defaultPhpRuntimeId)
        ? prev
        : { ...prev, phpRuntimeId: String(defaultPhpRuntimeId) },
    )
  }, [form.type, form.phpRuntimeId, defaultPhpRuntimeId])

  // 根目录后缀默认跟随主域名,用户改过后不覆盖
  useEffect(() => {
    if (form.rootTouched) return
    setForm((prev) => (prev.rootSuffix === firstDomain ? prev : { ...prev, rootSuffix: firstDomain }))
  }, [form.rootTouched, firstDomain])

  const createMutation = useMutation({
    mutationFn: (payload: CreateSitePayload) => api.createSite(payload),
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: qk.sites })
      onClose()
      // v0.11:传了 useVenv/installDeps 时后端异步初始化项目环境,自动弹出任务日志跟随
      if (result.taskId != null) {
        toast('站点已创建,正在初始化项目环境', 'success')
        openLog(result.taskId)
      }
      // 无任务时维持现状:弹窗关闭 + 列表刷新即反馈,不发成功 toast
    },
    onError: (err) => toast(err instanceof Error ? err.message : '提交失败,请重试', 'error'),
  })

  /** 后缀(或空时按主域名兜底)拼接完整根目录;为空表示交给后端按主域名自动生成 */
  const buildRoot = (): string => {
    const suffix = form.rootSuffix.trim().replace(/^\/+/, '')
    if (!suffix) return ''
    return wwwrootBase ? `${wwwrootBase}/${suffix}` : suffix
  }

  const validate = (): boolean => {
    const next: Record<string, string> = {}
    const domains = parseDomains(form.domainsText)
    if (domains.length === 0) {
      next.domains = '请至少填写一个域名'
    } else if (domains.some((d) => /\s/.test(d))) {
      next.domains = '域名不能包含空格,请每行一个'
    }
    if (isBinary) {
      const command = form.command.trim()
      if (!command) next.command = '请输入启动命令'
      else if (command.length > 500) next.command = '启动命令不能超过 500 字符'
      const portText = form.port.trim()
      const portNum = Number(portText)
      if (!portText) next.port = '请输入监听端口'
      else if (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535) next.port = '端口需为 1-65535 的整数'
    }
    if (isProjectType) {
      const command = form.command.trim()
      if (!command) next.command = '请输入启动命令'
      else if (command.length > 500) next.command = '启动命令不能超过 500 字符'
      const portText = form.port.trim()
      const portNum = Number(portText)
      if (!portText) next.port = '请输入项目端口'
      else if (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535) next.port = '端口需为 1-65535 的整数'
      const workDir = form.workDir.trim()
      if (!workDir) next.workDir = '请输入项目路径'
      else if (!workDir.startsWith('/')) next.workDir = '项目路径需为绝对路径(以 / 开头)'
      else if (workDir.length > 256) next.workDir = '项目路径不能超过 256 字符'
      // v0.12:环境变量三模式——指定变量与文件互斥,文件模式必填绝对路径 ≤512
      if (form.projectEnvMode === 'inline') {
        if (form.projectEnv.filter((r) => r.name.trim()).length > 50) next.env = '环境变量不能超过 50 项'
      } else if (form.projectEnvMode === 'file') {
        const envFile = form.envFile.trim()
        if (!envFile) next.envFile = '请输入环境变量文件路径'
        else if (!envFile.startsWith('/')) next.envFile = '环境变量文件需为绝对路径(以 / 开头)'
        else if (envFile.length > 512) next.envFile = '环境变量文件路径不能超过 512 字符'
      }
      const runUser = form.runUser.trim()
      if (runUser.length > 64) next.runUser = '运行用户不能超过 64 字符'
      if (form.type === 'python' && form.useVenv && !form.projectRuntimeId) {
        next.projectRuntimeId = '虚拟环境需要指定 Python 版本'
      }
    }
    // 上游地址仅 docker/proxy 手填(binary 与项目类型的 upstream 均由后端按端口生成)
    if (needsUpstream && !isBinary && !isProjectType && !form.upstream.trim()) next.upstream = '请输入上游地址'
    if (form.httpsMode === 'manual') {
      if (!form.certPath.trim()) next.certPath = '请输入证书路径'
      if (!form.keyPath.trim()) next.keyPath = '请输入私钥路径'
    }
    setErrors(next)
    return Object.keys(next).length === 0
  }

  const submit = () => {
    if (!validate()) return
    const domains = parseDomains(form.domainsText)
    const remark = form.remark.trim()
    const payload: CreateSitePayload = { domains, type: form.type, httpsMode: form.httpsMode, remark }
    if (isBinary) {
      // binary:upstream 由后端按端口生成,不传 upstream/upstreamAppId
      payload.command = form.command.trim()
      payload.port = Number(form.port.trim())
      const workDir = form.workDir.trim()
      if (workDir) payload.workDir = workDir
    } else if (isProjectType) {
      // v0.11 项目式(node/go/python/java):upstream 同样由后端按端口生成
      payload.command = form.command.trim()
      payload.port = Number(form.port.trim())
      payload.workDir = form.workDir.trim()
      if (form.projectRuntimeId) payload.runtimeId = Number(form.projectRuntimeId)
      // v0.12:环境变量三模式——指定变量提交 env,文件模式提交 envFile,互斥提交
      if (form.projectEnvMode === 'inline') {
        const envVars = normalizeEnvRows(form.projectEnv)
        if (envVars.length > 0) payload.env = envVars
      } else if (form.projectEnvMode === 'file') {
        payload.envFile = form.envFile.trim()
      }
      if (form.type === 'python' && form.useVenv) payload.useVenv = true
      if ((form.type === 'node' || form.type === 'python') && form.installDeps) payload.installDeps = true
      // v0.12:放行端口 / 守护进程 / 运行用户
      if (form.openPort) payload.openPort = true
      payload.autoRestart = form.autoRestart
      const runUser = form.runUser.trim()
      if (runUser) payload.runUser = runUser
    } else if (needsUpstream) {
      payload.upstream = form.upstream.trim()
      if (form.upstreamAppId) payload.upstreamAppId = Number(form.upstreamAppId)
    } else {
      const root = buildRoot()
      if (root) payload.root = root
      // php 站点携带所选版本(minor);由所选 runtime 的 version 前两段得出
      if (form.type === 'php' && form.phpRuntimeId) {
        const runtime = readyPhpOptions.find((r) => String(r.id) === form.phpRuntimeId)
        if (runtime) payload.phpVersion = phpMinorVersion(runtime.version)
      }
    }
    if (form.httpsMode === 'manual') {
      payload.certPath = form.certPath.trim()
      payload.keyPath = form.keyPath.trim()
    }
    createMutation.mutate(payload)
  }

  const runDnsCheck = async () => {
    if (!firstDomain) return
    setDnsChecking(true)
    setDnsResult(null)
    setDnsError(null)
    try {
      setDnsResult(await api.dnsCheck(firstDomain))
    } catch (err) {
      setDnsError(err instanceof Error ? err.message : '检测失败')
    } finally {
      setDnsChecking(false)
    }
  }

  // 关联应用选项:docker → docker 应用(带端口);其余代理外的类型 → 本地应用;proxy → 全部
  const appOptions = form.type === 'docker' ? dockerApps : form.type === 'proxy' ? apps : localApps
  const appSelectHint =
    form.type === 'docker'
      ? '选择后自动填入该应用首个主机端口映射'
      : form.type === 'proxy'
        ? '全部面板应用,可选'
        : '仅列出本地运行的应用,可选'

  const onAppSelect = (value: string) => {
    let upstreamPatch: string | null = null
    if (form.type === 'docker' && value) {
      const app = dockerApps.find((a) => String(a.id) === value)
      const port = app?.ports?.[0]
      if (port) upstreamPatch = `127.0.0.1:${port.host}`
    }
    setForm((prev) => ({ ...prev, upstreamAppId: value, upstream: upstreamPatch ?? prev.upstream }))
  }

  const submitting = createMutation.isPending
  // php 有可用环境但未选版本(默认选中后仍可被手动清空)时同样禁用提交
  const phpVersionMissing =
    form.type === 'php' && !runtimesQuery.isPending && readyPhpOptions.length > 0 && !form.phpRuntimeId
  const submitDisabled = phpNotReady || phpVersionMissing || rootPending
  const submitTitle = phpNotReady
    ? phpBlocked
      ? '未安装 PHP 运行环境,请先到「运行环境」页安装'
      : 'PHP 运行环境尚未就绪,请等待安装完成'
    : phpVersionMissing
      ? '请选择 PHP 版本'
      : rootPending
        ? '正在加载站点选项…'
        : undefined

  const effectiveSuffix = form.rootSuffix.trim().replace(/^\/+/, '') || firstDomain
  const effectiveRoot = effectiveSuffix
    ? wwwrootBase
      ? `${wwwrootBase}/${effectiveSuffix}`
      : effectiveSuffix
    : ''

  return (
    <Dialog
      open={open}
      title="新建站点"
      description={
        defaultType
          ? `类型:${siteTypeMeta[defaultType]?.label ?? defaultType};填写域名即可创建,创建后可在列表「配置」中完善`
          : '选择类型并填写域名,通过 Caddy 对外提供服务'
      }
      onClose={onClose}
      widthClassName="max-w-2xl"
    >
      <div className="space-y-4">
        {/* 类型:页面已选类型则显示徽章;仅"全部"入口进入的新建才显示 tab 条 */}
        {defaultType && siteTypeMeta[defaultType] ? (
          <div className="flex items-center gap-2">
            <Badge tone={siteTypeMeta[defaultType].tone}>{siteTypeMeta[defaultType].label}</Badge>
            <span className="text-xs text-slate-400">类型已按页面所选,可在站点页顶部切换</span>
          </div>
        ) : (
          <Tabs
            value={form.type}
            onValueChange={(v) =>
              // 切类型时重置运行环境选择:各项目类型的环境列表互不通用
              setForm((prev) => ({ ...prev, type: v as SiteType, projectRuntimeId: '' }))
            }
          >
            <TabsList aria-label="站点类型" className="pb-1">
              {SITE_TYPE_TABS.map(({ key, label }) => (
                <TabsTrigger key={key} value={key}>
                  {label}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
        )}

        {/* 域名(多行) */}
        <div>
          <label htmlFor="site-domains" className="lp-label">
            域名
          </label>
          <textarea
            id="site-domains"
            className="lp-input min-h-24 resize-y"
            rows={3}
            spellCheck={false}
            placeholder={'每行一个域名,首行为主域名\n如:\nblog.example.com\nwww.example.com'}
            value={form.domainsText}
            onChange={(e) => setForm((prev) => ({ ...prev, domainsText: e.target.value }))}
          />
          {errors.domains ? (
            <p className="lp-error-text">{errors.domains}</p>
          ) : (
            <p className="mt-1.5 text-xs text-slate-400">每行一个域名,首行作为主域名</p>
          )}
        </div>

        {/* 类型相关字段 */}
        {needsRoot ? (
          <>
            {phpBlocked ? (
              <div role="note" className="rounded-lg bg-blue-500/10 px-3 py-2 text-xs text-accent-ink-hi">
                未安装 PHP 运行环境——请先到「运行环境」页安装 PHP,再创建 PHP 站点
              </div>
            ) : null}

            {form.type === 'php' ? (
              <SelectField
                label="PHP 版本"
                name="site-php-version"
                value={form.phpRuntimeId}
                hint={
                  runtimesQuery.isPending
                    ? '运行环境加载中…'
                    : readyPhpRuntimes.length === 0 && phpInstalling
                      ? 'PHP 运行环境安装中,完成后即可选择'
                      : undefined
                }
                onChange={(e) => setForm((prev) => ({ ...prev, phpRuntimeId: e.target.value }))}
              >
                {readyPhpOptions.length === 0 ? (
                  <option value="">暂无可用 PHP 运行环境</option>
                ) : (
                  <option value="">请选择版本</option>
                )}
                {readyPhpOptions.map((r) => (
                  <option key={r.id} value={r.id}>
                    PHP {phpMinorVersion(r.version)}
                    {r.isDefault ? '(默认)' : ''}
                  </option>
                ))}
              </SelectField>
            ) : null}

            <div>
              <label htmlFor="site-root-suffix" className="lp-label">
                根目录
              </label>
              <div className="flex">
                <span
                  className="inline-flex max-w-48 items-center overflow-hidden rounded-l-lg bg-slate-50 px-2.5 font-mono text-xs text-slate-500"
                  title={optionsQuery.isPending ? '根目录前缀加载中…' : wwwrootBase || undefined}
                >
                  {optionsQuery.isPending ? (
                    <Spinner className="size-3.5" />
                  ) : (
                    <span className="min-w-0 truncate">{wwwrootBase}/</span>
                  )}
                </span>
                <input
                  id="site-root-suffix"
                  className="lp-input min-w-0 flex-1 rounded-l-none font-mono text-xs"
                  spellCheck={false}
                  placeholder={firstDomain || '留空则使用主域名'}
                  value={form.rootSuffix}
                  onChange={(e) =>
                    setForm((prev) => ({ ...prev, rootSuffix: e.target.value, rootTouched: true }))
                  }
                />
              </div>
              <p className="mt-1.5 text-xs text-slate-400">
                目录不存在将自动创建并生成占位 index.html
                {effectiveRoot ? <span className="break-all">(完整路径:{effectiveRoot})</span> : null}
              </p>
            </div>

            <div className="grid grid-cols-1 gap-3 rounded-lg px-3 py-3 sm:grid-cols-2">
              <PlannedSwitchRow label="创建数据库" />
              <PlannedSwitchRow label="创建 FTP" />
            </div>
          </>
        ) : isBinary ? (
          <>
            <TextField
              label="启动命令"
              name="site-command"
              placeholder="./server --listen 127.0.0.1:9000"
              value={form.command}
              error={errors.command}
              hint="站点创建后会作为本地应用启动此命令"
              spellCheck={false}
              className="font-mono text-xs"
              onChange={(e) => setForm((prev) => ({ ...prev, command: e.target.value }))}
            />
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <TextField
                label="监听端口"
                name="site-port"
                inputMode="numeric"
                placeholder="如 9000"
                value={form.port}
                error={errors.port}
                hint={`程序需监听 127.0.0.1:${form.port.trim() || '<端口>'},站点将反代至该端口`}
                className="font-mono text-xs"
                onChange={(e) => setForm((prev) => ({ ...prev, port: e.target.value }))}
              />
              <TextField
                label="工作目录(可选)"
                name="site-workdir"
                placeholder="如 /opt/my-server"
                value={form.workDir}
                error={errors.workDir}
                hint="留空则使用应用默认目录"
                className="font-mono text-xs"
                onChange={(e) => setForm((prev) => ({ ...prev, workDir: e.target.value }))}
              />
            </div>
            <p className="-mt-2 text-xs text-slate-400">
              创建后自动注册本地进程应用并以主域名命名,删除站点将联动卸载该应用;命令、端口与工作目录创建后不可修改
            </p>
          </>
        ) : isProjectType ? (
          <>
            <TextField
              label="启动命令"
              name="site-command"
              placeholder={PROJECT_COMMAND_PLACEHOLDER[form.type]}
              value={form.command}
              error={errors.command}
              hint="站点创建后会作为本地应用启动此命令"
              spellCheck={false}
              className="font-mono text-xs"
              onChange={(e) => setForm((prev) => ({ ...prev, command: e.target.value }))}
            />
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <TextField
                label="项目端口"
                name="site-port"
                inputMode="numeric"
                placeholder="如 3000"
                value={form.port}
                error={errors.port}
                hint={`程序需监听 127.0.0.1:${form.port.trim() || '<端口>'},站点将反代至该端口`}
                className="font-mono text-xs"
                onChange={(e) => setForm((prev) => ({ ...prev, port: e.target.value }))}
              />
              <TextField
                label="项目路径"
                name="site-workdir"
                placeholder="/opt/my-app"
                value={form.workDir}
                error={errors.workDir}
                hint={
                  form.type === 'python'
                    ? '项目代码所在目录;启用虚拟环境时 .venv 将创建在该目录下'
                    : '项目代码所在目录'
                }
                spellCheck={false}
                className="font-mono text-xs"
                onChange={(e) => setForm((prev) => ({ ...prev, workDir: e.target.value }))}
              />
            </div>
            <SelectField
              label={form.type === 'python' ? 'Python 版本(全局环境解释器)' : '运行环境(可选)'}
              name="site-runtime"
              value={form.projectRuntimeId}
              error={errors.projectRuntimeId}
              hint={runtimesQuery.isPending ? '运行环境加载中…' : undefined}
              onChange={(e) => setForm((prev) => ({ ...prev, projectRuntimeId: e.target.value }))}
            >
              <option value="">系统默认环境</option>
              {readyProjectRuntimes.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name} {r.version}
                </option>
              ))}
            </SelectField>
            {form.type === 'python' ? (
              <div>
                <p className="lp-label">Python 环境模式</p>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  {PYTHON_ENV_MODES.map(({ venv, label, hint }) => (
                    <button
                      key={label}
                      type="button"
                      onClick={() => setForm((prev) => ({ ...prev, useVenv: venv }))}
                      aria-pressed={form.useVenv === venv}
                      className={cn(
                        'rounded-lg px-3 py-2.5 text-left transition-colors',
                        'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                        form.useVenv === venv ? ' bg-blue-500/15' : 'hover:bg-slate-50',
                      )}
                    >
                      <span
                        className={cn(
                          'block text-sm font-medium',
                          form.useVenv === venv ? 'text-accent-ink-hi' : 'text-slate-700',
                        )}
                      >
                        {label}
                      </span>
                      <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
                    </button>
                  ))}
                </div>
              </div>
            ) : null}
            {/* v0.12:环境变量三模式单选(无 / 指定变量 / 从文件加载,互斥提交) */}
            <div>
              <p className="lp-label">环境变量</p>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                {PROJECT_ENV_MODES.map(({ key, label, hint }) => (
                  <button
                    key={key}
                    type="button"
                    onClick={() => setForm((prev) => ({ ...prev, projectEnvMode: key }))}
                    aria-pressed={form.projectEnvMode === key}
                    className={cn(
                      'rounded-lg px-3 py-2.5 text-left transition-colors',
                      'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                      form.projectEnvMode === key ? 'bg-blue-500/15' : 'hover:bg-slate-50',
                    )}
                  >
                    <span
                      className={cn(
                        'block text-sm font-medium',
                        form.projectEnvMode === key ? 'text-accent-ink-hi' : 'text-slate-700',
                      )}
                    >
                      {label}
                    </span>
                    <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
                  </button>
                ))}
              </div>
              {form.projectEnvMode === 'inline' ? (
                <div className="mt-2">
                  <EnvRows
                    rows={form.projectEnv}
                    onChange={(rows) => setForm((prev) => ({ ...prev, projectEnv: rows }))}
                  />
                  {errors.env ? <p className="lp-error-text">{errors.env}</p> : null}
                </div>
              ) : form.projectEnvMode === 'file' ? (
                <div className="mt-2">
                  <TextField
                    label="环境变量文件"
                    name="site-envfile"
                    placeholder="/srv/myapp/.env"
                    value={form.envFile}
                    error={errors.envFile}
                    hint="绝对路径;内容为 KEY=VALUE,支持 # 注释,值可带引号"
                    spellCheck={false}
                    className="font-mono text-xs"
                    onChange={(e) => setForm((prev) => ({ ...prev, envFile: e.target.value }))}
                  />
                </div>
              ) : null}
            </div>
            {form.type === 'node' || form.type === 'python' ? (
              <div className="flex items-center justify-between rounded-lg px-4 py-3">
                <div>
                  <p className="text-sm font-medium text-slate-700">创建后安装依赖</p>
                  <p className="mt-0.5 text-xs text-slate-500">
                    {form.type === 'node'
                      ? '创建后执行 npm install'
                      : '创建后安装 requirements.txt(虚拟环境时装入 .venv)'}
                  </p>
                </div>
                <Switch
                  checked={form.installDeps}
                  onChange={(checked) => setForm((prev) => ({ ...prev, installDeps: checked }))}
                  label="创建后安装依赖"
                />
              </div>
            ) : null}
            {/* v0.12:守护进程 / 放行端口 */}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="flex items-center justify-between gap-3 rounded-lg px-4 py-3">
                <div className="min-w-0">
                  <p className="text-sm font-medium text-slate-700">守护进程</p>
                  <p className="mt-0.5 text-xs text-slate-500">进程异常退出 5 秒后自动拉起;连续快速失败会停止拉起</p>
                </div>
                <Switch
                  checked={form.autoRestart}
                  onChange={(checked) => setForm((prev) => ({ ...prev, autoRestart: checked }))}
                  label="守护进程"
                />
              </div>
              <div className="flex items-center justify-between gap-3 rounded-lg px-4 py-3">
                <div className="min-w-0">
                  <p className="text-sm font-medium text-slate-700">放行端口</p>
                  <p className="mt-0.5 text-xs text-slate-500">在防火墙放行该项目端口,需 ufw 或 iptables;程序监听 0.0.0.0 时才能从外部直连</p>
                </div>
                <Checkbox
                  checked={form.openPort}
                  onChange={(checked) => setForm((prev) => ({ ...prev, openPort: checked }))}
                  ariaLabel="放行端口"
                />
              </div>
            </div>
            <TextField
              label="运行用户(可选)"
              name="site-runuser"
              placeholder="如 www"
              value={form.runUser}
              error={errors.runUser}
              hint="留空以面板用户运行;需面板以 root 运行才生效"
              spellCheck={false}
              onChange={(e) => setForm((prev) => ({ ...prev, runUser: e.target.value }))}
            />
            <p className="-mt-2 text-xs text-slate-400">
              创建后自动注册本地进程应用并以主域名命名,删除站点将联动卸载该应用;命令、端口与项目路径创建后不可修改
            </p>
          </>
        ) : (
          <>
            <TextField
              label="上游地址"
              name="site-upstream"
              placeholder="127.0.0.1:3000"
              value={form.upstream}
              error={errors.upstream}
              spellCheck={false}
              className="font-mono text-xs"
              onChange={(e) => setForm((prev) => ({ ...prev, upstream: e.target.value }))}
            />
            <SelectField
              label="关联应用(可选)"
              name="site-app"
              value={form.upstreamAppId}
              hint={appsQuery.isPending ? '应用列表加载中…' : appSelectHint}
              onChange={(e) => onAppSelect(e.target.value)}
            >
              <option value="">不关联</option>
              {appOptions.map((app) => (
                <option key={app.id} value={app.id}>
                  {form.type === 'docker' ? dockerAppOptionLabel(app) : app.name}
                </option>
              ))}
            </SelectField>
            {form.type !== 'proxy' && form.type !== 'docker' ? (
              <p className="-mt-2 text-xs text-slate-400">适用于已在面板运行环境中部署的本项目服务</p>
            ) : null}
          </>
        )}

        {/* HTTPS 模式 */}
        <div>
          <p className="lp-label">HTTPS</p>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            {HTTPS_OPTIONS.map(({ key, label, hint }) => (
              <button
                key={key}
                type="button"
                onClick={() => setForm((prev) => ({ ...prev, httpsMode: key }))}
                aria-pressed={form.httpsMode === key}
                className={cn(
                  'rounded-lg px-3 py-2.5 text-left transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  form.httpsMode === key
                    ? ' bg-blue-500/15'
                    : 'hover:bg-slate-50',
                )}
              >
                <span
                  className={cn(
                    'block text-sm font-medium',
                    form.httpsMode === key ? 'text-accent-ink-hi' : 'text-slate-700',
                  )}
                >
                  {label}
                </span>
                <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
              </button>
            ))}
          </div>
        </div>

        {form.httpsMode === 'manual' ? (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <TextField
              label="证书路径(cert)"
              name="site-cert"
              placeholder="如 /etc/ssl/certs/site.pem"
              value={form.certPath}
              error={errors.certPath}
              spellCheck={false}
              onChange={(e) => setForm((prev) => ({ ...prev, certPath: e.target.value }))}
            />
            <TextField
              label="私钥路径(key)"
              name="site-key"
              placeholder="如 /etc/ssl/private/site.key"
              value={form.keyPath}
              error={errors.keyPath}
              spellCheck={false}
              onChange={(e) => setForm((prev) => ({ ...prev, keyPath: e.target.value }))}
            />
          </div>
        ) : null}

        {/* 备注 */}
        <TextField
          label="备注"
          name="site-remark"
          placeholder="可选,如:公司官网"
          value={form.remark}
          onChange={(e) => setForm((prev) => ({ ...prev, remark: e.target.value }))}
        />

        {/* 域名解析检测 */}
        <div className="rounded-lg p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <p className="text-sm font-medium text-slate-700">域名解析检测</p>
              <p className="mt-0.5 truncate text-xs text-slate-400">
                {firstDomain ? `将检测 ${firstDomain} 是否指向本机` : '填写域名后可检测首个域名的 A 记录'}
              </p>
            </div>
            <Button
              size="sm"
              variant="secondary"
              disabled={!firstDomain}
              loading={dnsChecking}
              onClick={() => void runDnsCheck()}
            >
              <Network className="size-3.5" />
              检测解析
            </Button>
          </div>
          {dnsChecking ? (
            <p className="mt-3 flex items-center gap-2 text-xs text-slate-500">
              <Spinner className="size-3.5" />
              正在检测 {firstDomain} …
            </p>
          ) : dnsError ? (
            <div className="mt-3 rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink">
              检测失败:{dnsError}
            </div>
          ) : dnsResult ? (
            <DnsResult result={dnsResult} />
          ) : null}
        </div>

        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button
            variant="primary"
            loading={submitting}
            disabled={submitDisabled}
            title={submitTitle}
            onClick={submit}
          >
            创建站点
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
