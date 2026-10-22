import { Database, HardDriveDownload, Plus } from 'lucide-react'
import { memo } from 'react'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Skeleton } from '../ui/Skeleton'

/** 引导引擎 key → 系统软件商店 appId(检测安装状态 / 打开安装抽屉用) */
export const GUIDE_APP_IDS = {
  mysql: 'mysql',
  pg: 'postgresql',
  redis: 'redis',
} as const

export type GuideEngineKey = keyof typeof GUIDE_APP_IDS

/** 引导卡骨架(端口探测 / 商店目录判定期间占位,避免空态闪烁) */
export const InstallGuideSkeleton = memo(function InstallGuideSkeleton() {
  return (
    <Card className="px-6 py-16">
      <div className="mx-auto flex max-w-md flex-col items-center gap-3">
        <Skeleton className="size-12 rounded-lg" />
        <Skeleton className="h-4 w-44" />
        <Skeleton className="h-3 w-64" />
        <Skeleton className="mt-2 h-8 w-60" />
      </div>
    </Card>
  )
})

export interface InstallGuideCardProps {
  /** 引擎展示名(标题「还没有可管理的 X」与主按钮「安装 X」) */
  engineLabel: string
  /** 商店目录中找不到对应 app 时隐藏安装按钮,仅保留远程接入 */
  canInstall?: boolean
  /** 次按钮文案(Redis tab 为「添加远程实例」) */
  remoteLabel?: string
  onInstall: () => void
  onAddRemote: () => void
}

/**
 * 首次使用引导卡:某类型「无接入记录 + 本机端口未开放 + 商店未安装」时
 * 整体替换列表区域。主按钮打开系统软件商店安装抽屉(安装完成并翻到
 * 已安装后由 tab 层失效 servers 查询,后端自动生成本机接入记录,
 * 页面随之回到正常列表);次按钮打开现有远程添加弹窗。
 * 纯展示组件:memo + 稳定回调,避免列表查询刷新引发重渲染。
 */
export const InstallGuideCard = memo(function InstallGuideCard({
  engineLabel,
  canInstall = true,
  remoteLabel = '添加远程服务器',
  onInstall,
  onAddRemote,
}: InstallGuideCardProps) {
  return (
    <Card className="px-6 py-16">
      <div className="mx-auto flex max-w-md flex-col items-center text-center">
        <div className="flex size-12 items-center justify-center rounded-lg bg-blue-500/10 text-accent-ink">
          <Database className="size-6" aria-hidden />
        </div>
        <h2 className="mt-4 text-base font-semibold tracking-tight text-slate-900">
          还没有可管理的 {engineLabel}
        </h2>
        <p className="mt-1.5 text-xs leading-relaxed text-slate-500">
          安装完成后自动接入,即可在这里管理;也可以接入已有的远程数据库。
        </p>
        <div className="mt-5 flex flex-wrap items-center justify-center gap-2">
          {canInstall ? (
            <Button variant="primary" onClick={onInstall}>
              <HardDriveDownload className="size-4" aria-hidden />
              安装 {engineLabel}
            </Button>
          ) : null}
          <Button variant={canInstall ? 'secondary' : 'primary'} onClick={onAddRemote}>
            <Plus className="size-4" aria-hidden />
            {remoteLabel}
          </Button>
        </div>
      </div>
    </Card>
  )
})
