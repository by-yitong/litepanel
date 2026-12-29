/**
 * 功能页:网站日志(配置弹窗左侧导航「网站日志」)。
 * 访问/错误日志页签恒显示(PHP 站点多 PHP 错误),视图与行内日志弹窗共用 SiteLogsView。
 * 查看类页面,无 manage 权限也可用(需 view)。
 */
import { SiteLogsView } from '../SiteLogsView'
import { PaneSection } from './common'
import type { PaneProps } from './types'

export function LogsPane({ site }: PaneProps) {
  return (
    <PaneSection title="网站日志">
      <SiteLogsView site={site} heightClass="h-[48vh]" />
    </PaneSection>
  )
}

export default LogsPane
