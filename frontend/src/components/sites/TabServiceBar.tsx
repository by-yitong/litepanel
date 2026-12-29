import { Cpu, Download, Plus, RotateCw, Settings2 } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import type { NginxStatus, Runtime, RuntimeName, SiteType } from '../../api/types'
import { runtimeStatusMeta } from '../../lib/labels'
import { cn } from '../../lib/format'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'

/**
 * 站点页工具栏内的服务/运行时指示(与新建/搜索/刷新同一行)。
 * 形态对标宝塔:只显示「名称 + 状态圆点」,整块可点击;
 * 版本、状态文字、启停/安装/管理等全部收进点击后的弹窗,不摊在工具栏里。
 * - 全部 / 反向代理 / 静态网站 / 二进制:Nginx 指示,点击打开 Nginx 服务弹窗(站点页持有)。
 * - PHP:Nginx + PHP 两个指示并排,PHP 点击打开运行时弹窗(内含 PHP-FPM 入口)。
 * - Go / Node / Python / Java:对应运行时指示,点击打开运行时弹窗。
 * 数据与操作复用站点页既有查询与接口,本组件只负责呈现。
 */

/** 运行时 tab → 运行环境名与展示名 */
const RUNTIME_TAB_META: Partial<Record<SiteType, { name: RuntimeName; label: string }>> = {
  go: { name: 'go', label: 'Go' },
  node: { name: 'node', label: 'Node.js' },
  python: { name: 'python', label: 'Python' },
  java: { name: 'java', label: 'Java' },
}

/** 指示圆点状态:运行蓝 / 停止灰 / 未安装空心 / 异常红 / 查询或安装中灰呼吸 */
type DotState = 'running' | 'stopped' | 'missing' | 'error' | 'pending'

function ServiceDot({ state }: { state: DotState }) {
  return (
    <span
      aria-hidden
      className={cn(
        'size-2 shrink-0 rounded-full',
        state === 'running' && 'bg-blue-500',
        state === 'stopped' && 'bg-slate-400',
        state === 'error' && 'bg-red-500',
        state === 'pending' && 'bg-slate-400 motion-safe:animate-pulse',
        // 未安装:空心圆点(内阴影描边,不占布局)
        state === 'missing' && 'bg-transparent shadow-[inset_0_0_0_1.5px] shadow-slate-400',
      )}
    />
  )
}

/** 工具栏指示:名称 + 状态圆点,整块可点击,悬停/按下有反馈 */
function ServiceIndicator({
  label,
  dot,
  title,
  onClick,
}: {
  label: string
  dot: DotState
  title: string
  onClick: () => void
}) {
  return (
    <button
      type="button"
      title={title}
      aria-label={title}
      onClick={onClick}
      className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-2 rounded-full bg-raised px-3.5 text-sm font-medium text-slate-700 transition duration-200 ease-out hover:bg-raised-hover hover:text-slate-900 active:scale-[0.98] active:bg-raised-active focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
    >
      {label}
      <ServiceDot state={dot} />
    </button>
  )
}

/** 跳转链接的按钮外观(与 Button sm 一致,Link 语义保留中键/右键打开) */
function linkButtonClass(variant: 'primary' | 'secondary'): string {
  const base =
    'inline-flex h-8 items-center justify-center gap-1 whitespace-nowrap rounded-lg px-2.5 text-xs font-medium transition duration-200 ease-out focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400'
  return variant === 'primary'
    ? `${base} bg-blue-600 text-white shadow-xs hover:bg-blue-700 active:bg-blue-800`
    : `${base} bg-raised text-slate-700 hover:bg-raised-hover active:bg-raised-active`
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
          <Badge key={runtime.id} tone={tone} className="font-mono">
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

export interface TabServiceBarProps {
  activeType: 'all' | SiteType
  /** Nginx 状态(GET /websites/status);undefined 为未加载完 */
  nginxStatus: NginxStatus | undefined
  nginxPending: boolean
  nginxError: boolean
  /** Nginx 安装任务是否在跑(圆点呼吸态) */
  nginxInstalling: boolean
  /** 点击 Nginx 指示:打开站点页的 Nginx 服务弹窗 */
  onNginxDetail: () => void
  /** 全部运行环境(GET /runtimes);undefined 为未加载完 */
  runtimes: Runtime[] | undefined
  runtimesPending: boolean
  runtimesError: boolean
  onRuntimesRetry: () => void
  /** PHP 弹窗内:打开 PHP-FPM 实例弹窗(各版本启停与日志) */
  onOpenPhpFpm: () => void
}

export function TabServiceBar({
  activeType,
  nginxStatus,
  nginxPending,
  nginxError,
  nginxInstalling,
  onNginxDetail,
  runtimes,
  runtimesPending,
  runtimesError,
  onRuntimesRetry,
  onOpenPhpFpm,
}: TabServiceBarProps) {
  const [runtimeOpen, setRuntimeOpen] = useState<{ name: RuntimeName; label: string } | null>(null)
  const runtimeMeta = activeType !== 'all' ? RUNTIME_TAB_META[activeType] : undefined

  const nginxDot: DotState = nginxPending
    ? 'pending'
    : nginxError
      ? 'error'
      : !nginxStatus?.installed
        ? nginxInstalling
          ? 'pending'
          : 'missing'
        : nginxStatus.running
          ? 'running'
          : 'stopped'
  const nginxStateLabel = nginxPending
    ? '查询中'
    : nginxError
      ? '状态加载失败'
      : !nginxStatus?.installed
        ? nginxInstalling
          ? '正在安装'
          : '未安装'
        : nginxStatus.running
          ? '运行中'
          : '已停止'

  /** 运行时指示(Go/Node/Python/Java 与 PHP 共用) */
  const runtimeIndicator = (name: RuntimeName, label: string) => {
    const mine = (runtimes ?? []).filter((r) => r.name === name)
    const dot: DotState = runtimesPending
      ? 'pending'
      : runtimesError
        ? 'error'
        : mine.length === 0
          ? 'missing'
          : mine.some((r) => r.status === 'ready')
            ? 'running'
            : mine.some((r) => r.status === 'installing' || r.status === 'uninstalling')
              ? 'pending'
              : 'error'
    const stateLabel = runtimesPending
      ? '查询中'
      : runtimesError
        ? '版本信息加载失败'
        : mine.length === 0
          ? '未安装'
          : mine.some((r) => r.status === 'ready')
            ? '已安装'
            : mine.some((r) => r.status === 'installing')
              ? '正在安装'
              : '异常'
    return (
      <ServiceIndicator
        label={label}
        dot={dot}
        title={`${label} ${stateLabel},点击管理`}
        onClick={() => setRuntimeOpen({ name, label })}
      />
    )
  }

  /** 运行时弹窗内容:版本/默认版本/安装/管理全部收在这里 */
  const runtimeDialogBody = () => {
    if (!runtimeOpen) return null
    const { name, label } = runtimeOpen
    const mine = (runtimes ?? []).filter((r) => r.name === name)
    const defaultRuntime = mine.find((r) => r.isDefault)
    if (runtimesPending) {
      return <p className="text-sm text-slate-400">查询中…</p>
    }
    if (runtimesError) {
      return (
        <div className="space-y-4">
          <p className="text-sm text-danger-ink">版本信息加载失败</p>
          <Button size="sm" variant="secondary" onClick={onRuntimesRetry}>
            <RotateCw className="size-3.5" />
            重试
          </Button>
        </div>
      )
    }
    if (mine.length === 0) {
      return (
        <div className="space-y-4">
          <Badge tone="slate">未安装</Badge>
          <div>
            <Link
              to={`/runtimes?install=${name}`}
              className={linkButtonClass('primary')}
              onClick={() => setRuntimeOpen(null)}
            >
              <Download className="size-3.5" />
              安装 {label}
            </Link>
          </div>
        </div>
      )
    }
    return (
      <div className="space-y-4">
        <dl className="space-y-4">
          <div>
            <dt className="text-xs text-slate-500">已装版本</dt>
            <dd className="mt-1.5">
              <VersionChips runtimes={mine} />
            </dd>
          </div>
          <div>
            <dt className="text-xs text-slate-500">默认版本</dt>
            <dd className="mt-1 font-mono text-xs text-slate-700">
              {defaultRuntime ? defaultRuntime.version : '—'}
            </dd>
          </div>
        </dl>
        <div className="flex flex-wrap gap-2">
          {name === 'php' ? (
            <Button
              size="sm"
              variant="secondary"
              title="PHP-FPM 各版本实例状态与操作"
              onClick={() => {
                setRuntimeOpen(null)
                onOpenPhpFpm()
              }}
            >
              <Cpu className="size-3.5" />
              PHP-FPM
            </Button>
          ) : (
            <Link
              to={`/runtimes?install=${name}`}
              className={linkButtonClass('secondary')}
              onClick={() => setRuntimeOpen(null)}
            >
              <Plus className="size-3.5" />
              安装版本
            </Link>
          )}
          <Link
            to={`/runtimes?name=${name}`}
            className={linkButtonClass('secondary')}
            onClick={() => setRuntimeOpen(null)}
          >
            <Settings2 className="size-3.5" />
            管理
          </Link>
        </div>
      </div>
    )
  }

  return (
    <>
      {/* key 随 tab 切换重挂载,指示淡入(lp-page-in,尊重 reduced-motion) */}
      <div key={activeType} className="lp-page-in flex min-w-0 flex-wrap items-center gap-1">
        {runtimeMeta ? (
          runtimeIndicator(runtimeMeta.name, runtimeMeta.label)
        ) : (
          <>
            <ServiceIndicator
              label="Nginx"
              dot={nginxDot}
              title={`Nginx ${nginxStateLabel},点击管理`}
              onClick={onNginxDetail}
            />
            {activeType === 'php' ? runtimeIndicator('php', 'PHP') : null}
          </>
        )}
      </div>

      {/* 运行时弹窗:版本与全部操作 */}
      <Dialog
        open={runtimeOpen !== null}
        title={runtimeOpen?.label ?? ''}
        onClose={() => setRuntimeOpen(null)}
        widthClassName="max-w-md"
      >
        {runtimeDialogBody()}
      </Dialog>
    </>
  )
}
