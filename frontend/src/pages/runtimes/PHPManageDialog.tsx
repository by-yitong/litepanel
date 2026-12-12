/**
 * PHP 运行环境管理弹窗(RuntimesPage 行内「管理」入口,参考宝塔「PHP 管理」布局):
 * 左侧竖向 tab 导航 + 右侧内容区,内容按当前 tab 挂载(query 随组件卸载自动停止,无轮询残留)。
 * tab 顺序:服务 / 配置修改 / 配置文件 / FPM 配置 / 日志 / 已安装扩展 / phpinfo。
 * 样式沿用仓库设计语言:仪表盘卡片(rounded 描边)、blue-600 主题色、中文文案。
 */
import {
  Cog,
  FileCog,
  Info,
  Puzzle,
  ScrollText,
  Server,
  SlidersHorizontal,
} from 'lucide-react'
import { useState } from 'react'
import type { Runtime } from '../../api/types'
import { Dialog } from '../../components/ui/Dialog'
import type { LucideIcon } from 'lucide-react'
import { cn, phpMinorVersion } from '../../lib/format'
import { FpmConfigTab, IniFileTab } from './RawEditorTabs'
import { IniSettingsTab } from './IniSettingsTab'
import { LogsTab } from './LogsTab'
import { ModulesTab } from './ModulesTab'
import { PhpInfoTab } from './PhpInfoTab'
import { ServiceTab } from './ServiceTab'

type TabKey = 'service' | 'settings' | 'ini' | 'fpm' | 'logs' | 'modules' | 'phpinfo'

const TABS: ReadonlyArray<{ key: TabKey; label: string; icon: LucideIcon }> = [
  { key: 'service', label: '服务', icon: Server },
  { key: 'settings', label: '配置修改', icon: SlidersHorizontal },
  { key: 'ini', label: '配置文件', icon: FileCog },
  { key: 'fpm', label: 'FPM 配置', icon: Cog },
  { key: 'logs', label: '日志', icon: ScrollText },
  { key: 'modules', label: '安装扩展', icon: Puzzle },
  { key: 'phpinfo', label: 'phpinfo', icon: Info },
]

export interface PHPManageDialogProps {
  /** 受管的 php 运行环境;null 表示关闭 */
  runtime: Runtime | null
  onClose: () => void
}

export function PHPManageDialog({ runtime, onClose }: PHPManageDialogProps) {
  const [tab, setTab] = useState<TabKey>('service')

  return (
    <Dialog
      open={runtime !== null}
      title={`PHP ${runtime?.version ?? ''} 管理`}
      description={runtime ? `命令行版本:${runtime.name} ${runtime.version} · ${runtime.installPath}` : undefined}
      onClose={onClose}
      widthClassName="max-w-5xl"
    >
      {runtime !== null ? (
        <div className="flex h-[68vh] flex-col gap-4 md:flex-row md:gap-5">
          <nav
            role="tablist"
            aria-label="PHP 管理功能"
            className="lp-scroll -mx-1 flex gap-1 overflow-x-auto px-1 pb-1 md:w-40 md:shrink-0 md:flex-col md:overflow-y-auto md:pb-0"
          >
            {TABS.map(({ key, label, icon: Icon }) => {
              const active = key === tab
              return (
                <button
                  key={key}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setTab(key)}
                  className={cn(
                    'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-lg px-3 py-2 text-sm font-medium transition-colors',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                    'md:w-full md:justify-start',
                    active ? 'bg-blue-600 text-white' : 'text-slate-600 hover:bg-slate-50',
                  )}
                >
                  <Icon className="size-4" aria-hidden />
                  {label}
                </button>
              )
            })}
          </nav>
          <div className="lp-scroll min-w-0 flex-1 overflow-y-auto md:pr-1">
            {tab === 'service' ? (
              <ServiceTab runtimeId={runtime.id} version={runtime.version} />
            ) : tab === 'settings' ? (
              <IniSettingsTab runtimeId={runtime.id} runtimeVersion={runtime.version} />
            ) : tab === 'ini' ? (
              <IniFileTab runtimeId={runtime.id} runtimeVersion={runtime.version} />
            ) : tab === 'fpm' ? (
              <FpmConfigTab runtimeId={runtime.id} runtimeVersion={runtime.version} />
            ) : tab === 'logs' ? (
              <LogsTab version={phpMinorVersion(runtime.version)} />
            ) : tab === 'modules' ? (
              <ModulesTab runtimeId={runtime.id} />
            ) : (
              <PhpInfoTab runtimeId={runtime.id} />
            )}
          </div>
        </div>
      ) : null}
    </Dialog>
  )
}
