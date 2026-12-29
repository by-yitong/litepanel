import {
  Braces,
  Coffee,
  Cpu,
  Download,
  FileCode2,
  Hexagon,
  Package,
  Play,
  Plus,
  RotateCw,
  ScrollText,
  Server,
  Settings2,
  Square,
  Star,
} from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import type { NginxOperation, NginxStatus, Runtime, RuntimeName, SiteType } from '../../api/types'
import { runtimeStatusMeta } from '../../lib/labels'
import { Badge, StatusDot, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'

/**
 * 站点页工具栏内的服务/运行时管理区(与新建/搜索/刷新同一行,紧凑呈现)。
 * - 全部 / 反向代理 / PHP 项目 / 静态网站 / 二进制:Nginx 状态/版本/启停/详情,
 *   未安装显示未安装 + 安装入口;PHP tab 同行附 PHP 版本 + PHP-FPM/管理入口。
 * - Go / Node / Python / Java:对应运行时已装版本/默认版本/安装与管理入口,
 *   未安装明确显示未安装 + 安装入口;管理与安装带参跳运行环境页(?name= / ?install=)。
 * 数据与操作全部复用站点页既有查询与接口,本组件只负责呈现。
 */

/** 运行时 tab → 运行环境名与展示名(图标与运行环境页一致) */
const RUNTIME_TAB_META: Partial<Record<SiteType, { name: RuntimeName; label: string; icon: typeof Package }>> = {
  go: { name: 'go', label: 'Go', icon: Package },
  node: { name: 'node', label: 'Node.js', icon: Hexagon },
  python: { name: 'python', label: 'Python', icon: FileCode2 },
  java: { name: 'java', label: 'Java', icon: Coffee },
}

/** 跳转链接的按钮外观(与 Button sm 一致,Link 语义保留中键/右键打开) */
function linkButtonClass(variant: 'primary' | 'secondary'): string {
  const base =
    'inline-flex h-8 items-center justify-center gap-1 whitespace-nowrap rounded-lg px-2.5 text-xs font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400'
  return variant === 'primary'
    ? `${base} bg-blue-600 text-white shadow-xs hover:bg-blue-700 active:bg-blue-800`
    : `${base} bg-raised text-slate-700 hover:bg-raised-hover active:bg-raised-active`
}

/** 管理条单行:左状态区 + 右操作区,窄屏自动换行 */
function BarRow({ children, actions }: { children: ReactNode; actions?: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1.5">
      {children}
      {actions ? <div className="flex flex-wrap items-center gap-1.5">{actions}</div> : null}
    </div>
  )
}

function BarTitle({ icon: Icon, children }: { icon: typeof Server; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-1.5 text-sm font-semibold text-slate-900">
      <Icon className="size-4 text-accent-ink" aria-hidden />
      {children}
    </span>
  )
}

/** 已装版本 chips:默认版本蓝底带星标,非 ready 状态附状态文案 */
function VersionChips({ runtimes }: { runtimes: Runtime[] }) {
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      {runtimes.map((runtime) => {
        const status = runtimeStatusMeta(runtime.status)
        const tone: BadgeTone =
          runtime.status === 'error' ? 'red' : runtime.isDefault ? 'blue' : 'slate'
        return (
          <Badge
            key={runtime.id}
            tone={tone}
            className="font-mono"
            // title 拼状态说明:默认标记/异常原因悬停可见,不占条内空间
          >
            <span
              className="inline-flex items-center gap-1"
              title={[
                runtime.isDefault ? '命令行默认版本' : null,
                runtime.status !== 'ready' ? status.label : null,
                runtime.status === 'error' && runtime.message ? runtime.message : null,
              ]
                .filter(Boolean)
                .join(' · ') || undefined}
            >
              {runtime.isDefault ? (
                <Star className="size-3 fill-accent-ink text-accent-ink" aria-hidden />
              ) : null}
              {runtime.version}
              {runtime.isDefault ? <span className="font-sans">默认</span> : null}
              {runtime.status !== 'ready' ? <span className="font-sans">{status.label}</span> : null}
            </span>
          </Badge>
        )
      })}
    </span>
  )
}

/** 运行时状态点:有可用版本蓝点,仅安装/卸载中蓝点呼吸,全异常红点 */
function runtimeDot(runtimes: Runtime[]): { tone: BadgeTone; pulse: boolean } {
  if (runtimes.some((r) => r.status === 'ready')) return { tone: 'blue', pulse: false }
  if (runtimes.some((r) => r.status === 'installing' || r.status === 'uninstalling'))
    return { tone: 'blue', pulse: true }
  return { tone: 'red', pulse: false }
}

export interface TabServiceBarProps {
  activeType: 'all' | SiteType
  /** Nginx 状态(GET /websites/status);undefined 为未加载完 */
  nginxStatus: NginxStatus | undefined
  nginxPending: boolean
  nginxError: boolean
  /** Nginx 安装任务是否在跑(未安装态的按钮文案/日志入口) */
  nginxInstalling: boolean
  nginxPendingOp: NginxOperation | null
  onNginxOperation: (operation: NginxOperation) => void
  onNginxInstall: () => void
  onNginxInstallLog: () => void
  onNginxDetail: () => void
  /** 打开 Nginx 全局错误日志(admin-only;不传则不显示入口) */
  onNginxLogs?: () => void
  onNginxRetry: () => void
  /** 全部运行环境(GET /runtimes);undefined 为未加载完 */
  runtimes: Runtime[] | undefined
  runtimesPending: boolean
  runtimesError: boolean
  onRuntimesRetry: () => void
  /** PHP tab:打开 PHP-FPM 实例弹窗(各版本启停与日志) */
  onOpenPhpFpm: () => void
}

export function TabServiceBar({
  activeType,
  nginxStatus,
  nginxPending,
  nginxError,
  nginxInstalling,
  nginxPendingOp,
  onNginxOperation,
  onNginxInstall,
  onNginxInstallLog,
  onNginxDetail,
  onNginxLogs,
  onNginxRetry,
  runtimes,
  runtimesPending,
  runtimesError,
  onRuntimesRetry,
  onOpenPhpFpm,
}: TabServiceBarProps) {
  const runtimeMeta = activeType !== 'all' ? RUNTIME_TAB_META[activeType] : undefined

  /** 运行时一行(Go/Node/Python/Java 与 PHP 共用;PHP 多一个 PHP-FPM 弹窗入口) */
  const runtimeRow = (name: RuntimeName, label: string, Icon: typeof Package) => {
    const mine = (runtimes ?? []).filter((r) => r.name === name)
    if (runtimesPending) {
      return (
        <BarRow>
          <StatusDot tone="slate" pulse />
          <BarTitle icon={Icon}>{label}</BarTitle>
          <span className="text-xs text-slate-400">查询中…</span>
        </BarRow>
      )
    }
    if (runtimesError) {
      return (
        <BarRow
          actions={
            <Button size="sm" variant="secondary" onClick={onRuntimesRetry}>
              <RotateCw className="size-3.5" />
              重试
            </Button>
          }
        >
          <StatusDot tone="red" />
          <BarTitle icon={Icon}>{label}</BarTitle>
          <span className="text-xs text-danger-ink">版本信息加载失败</span>
        </BarRow>
      )
    }
    if (mine.length === 0) {
      return (
        <BarRow
          actions={
            <Link to={`/runtimes?install=${name}`} className={linkButtonClass('primary')}>
              <Download className="size-3.5" />
              安装 {label}
            </Link>
          }
        >
          <StatusDot tone="slate" />
          <BarTitle icon={Icon}>{label}</BarTitle>
          <Badge tone="slate">未安装</Badge>
        </BarRow>
      )
    }
    const dot = runtimeDot(mine)
    return (
      <BarRow
        actions={
          <>
            {name === 'php' ? (
              <Button size="sm" variant="secondary" title="PHP-FPM 各版本实例状态与操作" onClick={onOpenPhpFpm}>
                <Cpu className="size-3.5" />
                PHP-FPM
              </Button>
            ) : null}
            {name !== 'php' ? (
              <Link to={`/runtimes?install=${name}`} className={linkButtonClass('secondary')}>
                <Plus className="size-3.5" />
                安装版本
              </Link>
            ) : null}
            <Link to={`/runtimes?name=${name}`} className={linkButtonClass('secondary')}>
              <Settings2 className="size-3.5" />
              管理
            </Link>
          </>
        }
      >
        <StatusDot tone={dot.tone} pulse={dot.pulse} />
        <BarTitle icon={Icon}>{label}</BarTitle>
        <VersionChips runtimes={mine} />
      </BarRow>
    )
  }

  /** Nginx 一行:未安装给安装入口;已装给状态/版本/启停(无站点也可启动,不加站点数限制) */
  const nginxRow = () => {
    if (nginxPending) {
      return (
        <BarRow>
          <StatusDot tone="slate" pulse />
          <BarTitle icon={Server}>Nginx</BarTitle>
          <span className="text-xs text-slate-400">查询中…</span>
        </BarRow>
      )
    }
    if (nginxError) {
      return (
        <BarRow
          actions={
            <Button size="sm" variant="secondary" onClick={onNginxRetry}>
              <RotateCw className="size-3.5" />
              重试
            </Button>
          }
        >
          <StatusDot tone="red" />
          <BarTitle icon={Server}>Nginx</BarTitle>
          <span className="text-xs text-danger-ink">状态加载失败</span>
        </BarRow>
      )
    }
    if (!nginxStatus?.installed) {
      return (
        <BarRow
          actions={
            <>
              {nginxInstalling ? (
                <Button size="sm" variant="secondary" onClick={onNginxInstallLog}>
                  <ScrollText className="size-3.5" />
                  查看安装日志
                </Button>
              ) : null}
              <Button
                size="sm"
                variant="primary"
                disabled={nginxInstalling}
                loading={nginxInstalling}
                onClick={onNginxInstall}
              >
                <Download className="size-3.5" />
                {nginxInstalling ? '正在安装…' : '安装 Nginx'}
              </Button>
            </>
          }
        >
          <StatusDot tone="slate" />
          <BarTitle icon={Server}>Nginx</BarTitle>
          <Badge tone="slate">未安装</Badge>
        </BarRow>
      )
    }
    const running = nginxStatus.running
    return (
      <BarRow
        actions={
          <>
            <Button
              size="sm"
              variant="secondary"
              disabled={running}
              loading={nginxPendingOp === 'start'}
              onClick={() => onNginxOperation('start')}
            >
              <Play className="size-3.5" />
              启动
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={!running}
              loading={nginxPendingOp === 'stop'}
              onClick={() => onNginxOperation('stop')}
            >
              <Square className="size-3.5" />
              停止
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={!running}
              loading={nginxPendingOp === 'restart'}
              onClick={() => onNginxOperation('restart')}
            >
              <RotateCw className="size-3.5" />
              重启
            </Button>
            {onNginxLogs ? (
              <Button size="sm" variant="secondary" title="Nginx 全局错误日志" onClick={onNginxLogs}>
                <ScrollText className="size-3.5" />
                错误日志
              </Button>
            ) : null}
            <Button size="sm" variant="secondary" title="端口、WAF、错误日志与配置" onClick={onNginxDetail}>
              <Settings2 className="size-3.5" />
              详情
            </Button>
          </>
        }
      >
        <span title={running ? 'Nginx 运行中' : 'Nginx 已停止'}><StatusDot tone={running ? 'blue' : 'slate'} pulse={running} /></span>
        <BarTitle icon={Server}>Nginx</BarTitle>
        {nginxStatus.version ? (
          <span className="font-mono text-xs text-slate-500">{nginxStatus.version}</span>
        ) : null}
      </BarRow>
    )
  }

  return (
    // key 随 tab 切换重挂载,内容淡入上移(lp-page-in,尊重 reduced-motion)
    <div key={activeType} className="lp-page-in flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1.5">
      {runtimeMeta ? (
        runtimeRow(runtimeMeta.name, runtimeMeta.label, runtimeMeta.icon)
      ) : (
        <>
          {nginxRow()}
          {activeType === 'php' ? runtimeRow('php', 'PHP', Braces) : null}
        </>
      )}
    </div>
  )
}
