import { useQuery } from '@tanstack/react-query'
import { Gauge, HardDrive, Layers, Server, Tag, TerminalSquare } from 'lucide-react'
import { api, qk } from '../../api/client'
import { Card } from '../ui/Card'
import { ErrorState } from '../ui/ErrorState'
import { SkeletonCards } from '../ui/Skeleton'

/**
 * Docker 页「设置」tab:只读信息聚合(docker info),仪表盘卡片网格风格。
 */

/** 单个指标卡:label + 值 */
function InfoStat({
  icon: Icon,
  label,
  value,
  mono = false,
}: {
  icon: typeof Server
  label: string
  value: string
  mono?: boolean
}) {
  return (
    <div className="h-full rounded-xl bg-surface p-4 shadow-xs sm:p-5">
      <div className="flex items-center gap-1.5 text-xs text-slate-500">
        <Icon className="size-3.5 shrink-0" aria-hidden />
        {label}
      </div>
      <p
        className={
          mono
            ? 'mt-2 break-all font-mono text-sm font-semibold text-slate-900'
            : 'mt-1.5 truncate text-base font-semibold tracking-tight text-slate-900 sm:mt-2 sm:text-lg'
        }
        title={value}
      >
        {value}
      </p>
    </div>
  )
}

export function DockerInfoTab() {
  const infoQuery = useQuery({ queryKey: qk.dockerInfo, queryFn: api.dockerInfo })
  const info = infoQuery.data

  if (infoQuery.isPending) {
    return <SkeletonCards count={6} />
  }

  if (infoQuery.isError || !info) {
    return (
      <Card>
        <ErrorState
          message={`Docker 信息加载失败:${infoQuery.error instanceof Error ? infoQuery.error.message : '未知错误'}`}
          onRetry={() => void infoQuery.refetch()}
        />
      </Card>
    )
  }

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 sm:gap-4 xl:grid-cols-3">
        <InfoStat icon={Tag} label="Docker 版本" value={info.version || '未知'} />
        <InfoStat icon={Layers} label="Compose 版本" value={info.composeVersion || '未安装'} />
        <InfoStat icon={HardDrive} label="存储驱动" value={info.driver || '未知'} />
        <InfoStat icon={Gauge} label="cgroup 驱动" value={info.cgroupDriver || '未知'} />
        <InfoStat icon={Server} label="镜像数量" value={String(info.imagesCount)} />
        <InfoStat icon={TerminalSquare} label="数据根目录" value={info.rootDir || '未知'} mono />
      </div>

      <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
        {/* 容器计数 */}
        <Card>
          <div className="px-5 py-4">
            <p className="text-sm font-semibold text-slate-900">容器</p>
            <div className="mt-4 grid grid-cols-3 gap-3 text-center">
              <div className="rounded-lg bg-blue-500/10 px-3 py-3">
                <p className="text-xl font-semibold tabular-nums text-ok-ink">{info.containersRunning}</p>
                <p className="mt-1 text-xs text-slate-500">运行中</p>
              </div>
              <div className="rounded-lg bg-slate-400/15 px-3 py-3">
                <p className="text-xl font-semibold tabular-nums text-slate-500">{info.containersPaused}</p>
                <p className="mt-1 text-xs text-slate-500">已暂停</p>
              </div>
              <div className="rounded-lg bg-slate-400/15 px-3 py-3">
                <p className="text-xl font-semibold tabular-nums text-slate-500">{info.containersStopped}</p>
                <p className="mt-1 text-xs text-slate-500">已停止</p>
              </div>
            </div>
          </div>
        </Card>

        {/* 镜像加速器 */}
        <Card>
          <div className="px-5 py-4">
            <p className="text-sm font-semibold text-slate-900">镜像加速器</p>
            {info.mirrors.length > 0 ? (
              <ul className="mt-3 space-y-1.5">
                {info.mirrors.map((mirror) => (
                  <li key={mirror} className="min-w-0 break-all font-mono text-xs text-slate-600">
                    {mirror}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="mt-3 text-xs text-slate-400">未配置加速器</p>
            )}
          </div>
        </Card>
      </div>
    </div>
  )
}
