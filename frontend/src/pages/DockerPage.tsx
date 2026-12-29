import { useQuery } from '@tanstack/react-query'
import { Container } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, qk } from '../api/client'
import { ComposeTab } from '../components/docker/ComposeTab'
import { ContainersTab } from '../components/docker/ContainersTab'
import { DockerOrphanDomains } from '../components/docker/DockerOrphanDomains'
import { DockerInfoTab } from '../components/docker/DockerInfoTab'
import { DockerInstallDialog } from '../components/docker/DockerInstallDialog'
import { ImagesTab } from '../components/docker/ImagesTab'
import { NetworksTab } from '../components/docker/NetworksTab'
import { RegistriesTab } from '../components/docker/RegistriesTab'
import { VolumesTab } from '../components/docker/VolumesTab'
import { DockerStoreSection } from '../components/store/DockerStoreSection'
import { StoreAdminSection } from '../components/store/StoreAdminSection'
import { Button } from '../components/ui/Button'
import { Card } from '../components/ui/Card'
import { EmptyState } from '../components/ui/EmptyState'
import { ErrorState } from '../components/ui/ErrorState'
import { Skeleton, SkeletonRows } from '../components/ui/Skeleton'
import { Tabs, TabsList, TabsTrigger } from '../components/ui/Tabs'
import { useMe } from '../hooks/useMe'

/**
 * /docker:Docker 中心(v0.10)。tab 互斥挂载(切走即卸载,查询与本地状态互不残留),
 * tab 状态同步到 URL ?tab=,非法值回落默认。
 * 权限:镜像/编排/网络/卷/仓库/设置/应用管理接口均 admin-only,普通用户只开放 应用商店+容器
 * (两者接口登录即可);/system/info 也是 admin-only,普通用户不发起,避免整页 403。
 */

const DOCKER_TABS = [
  { key: 'store', label: '应用商店', adminOnly: false },
  { key: 'storeadmin', label: '应用管理', adminOnly: true },
  { key: 'containers', label: '容器', adminOnly: false },
  { key: 'images', label: '本地镜像', adminOnly: true },
  { key: 'compose', label: '容器编排', adminOnly: true },
  { key: 'networks', label: '网络', adminOnly: true },
  { key: 'volumes', label: '存储卷', adminOnly: true },
  { key: 'registries', label: '仓库', adminOnly: true },
  { key: 'settings', label: '设置', adminOnly: true },
] as const

type DockerTab = (typeof DOCKER_TABS)[number]['key']

/** Docker 未装时无容器在场,全部存量绑定走兜底区 */
const NO_PRESENT_APPS: ReadonlySet<number> = new Set()

export default function DockerPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const { isAdmin, isPending: mePending } = useMe()

  const tabs = useMemo(
    () => DOCKER_TABS.filter((tab) => isAdmin || !tab.adminOnly),
    [isAdmin],
  )
  const tabParam = searchParams.get('tab')
  const activeTab: DockerTab =
    tabs.find((tab) => tab.key === tabParam)?.key ?? (isAdmin ? 'store' : 'containers')

  const switchTab = useCallback(
    (key: string) => {
      // 默认应用商店不带参数,保持 URL 干净
      setSearchParams(key === 'store' ? {} : { tab: key }, { replace: true })
    },
    [setSearchParams],
  )

  // /system/info admin-only:仅 admin 用于整页「未装 Docker」门控与版本展示
  const systemQuery = useQuery({ queryKey: qk.system, queryFn: api.systemInfo, enabled: isAdmin })
  // Docker 可用性(登录即可):普通用户据此显示「联系管理员」,不给安装按钮
  const dockerStatusQuery = useQuery({ queryKey: qk.dockerStatus, queryFn: api.dockerStatus })
  const [installOpen, setInstallOpen] = useState(false)
  const dockerVersion = systemQuery.data?.docker.version

  // me 未就绪时先骨架,避免普通用户闪一帧 admin 视图
  if (mePending || (isAdmin && systemQuery.isPending)) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-40" />
        <Card>
          <SkeletonRows rows={4} />
        </Card>
      </div>
    )
  }

  if (isAdmin && systemQuery.isError) {
    return (
      <Card>
        <ErrorState
          message={`系统信息加载失败:${systemQuery.error instanceof Error ? systemQuery.error.message : '未知错误'}`}
          onRetry={() => void systemQuery.refetch()}
        />
      </Card>
    )
  }

  if (isAdmin && systemQuery.data?.docker.installed !== true) {
    return (
      <div className="space-y-4">
        <header>
          <h1 className="text-xl font-semibold tracking-tight text-slate-900">Docker</h1>
        </header>
        <Card>
          <EmptyState
            icon={Container}
            title="未检测到 Docker"
            action={
              <Button variant="primary" onClick={() => setInstallOpen(true)}>
                安装 Docker
              </Button>
            }
          />
        </Card>
        {/* Docker 未装时存量绑定域名仍须可见可管,不随整页门控隐藏 */}
        <DockerOrphanDomains presentAppIds={NO_PRESENT_APPS} />
        <DockerInstallDialog open={installOpen} onClose={() => setInstallOpen(false)} />
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-slate-900">Docker</h1>
          {dockerVersion ? (
            <p className="mt-1 text-sm text-slate-500">Docker {dockerVersion}</p>
          ) : null}
        </div>
      </header>

      {!isAdmin && dockerStatusQuery.data?.installed !== true ? (
        <p className="rounded-xl bg-surface px-4 py-3 text-sm text-slate-600 shadow-xs">
          未检测到 Docker,请联系管理员安装。
        </p>
      ) : null}

      <Tabs value={activeTab} onValueChange={switchTab}>
        <TabsList aria-label="Docker 功能分区">
          {tabs.map(({ key, label }) => (
            <TabsTrigger key={key} value={key}>
              {label}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      {/* tab 内容互斥挂载:切走即卸载,查询与本地状态互不残留 */}
      {activeTab === 'store' ? <DockerStoreSection /> : null}
      {activeTab === 'storeadmin' ? <StoreAdminSection /> : null}
      {activeTab === 'containers' ? <ContainersTab /> : null}
      {activeTab === 'images' ? <ImagesTab /> : null}
      {activeTab === 'compose' ? <ComposeTab /> : null}
      {activeTab === 'networks' ? <NetworksTab /> : null}
      {activeTab === 'volumes' ? <VolumesTab /> : null}
      {activeTab === 'registries' ? <RegistriesTab /> : null}
      {activeTab === 'settings' ? <DockerInfoTab /> : null}
    </div>
  )
}
