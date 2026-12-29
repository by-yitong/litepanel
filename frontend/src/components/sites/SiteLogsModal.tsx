/**
 * 站点日志弹窗(站点行内「日志」入口,页面级单实例、按需挂载):
 * 访问/错误日志页签恒显示(PHP 站点多 PHP 错误),视图与配置弹窗「网站日志」共用 SiteLogsView。
 * 层级:外层 relative z-[55] 包裹,高于页面内 z-50 弹窗(与 TasksModal 同做法)。
 */
import type { Site } from '../../api/types'
import { Dialog } from '../ui/Dialog'
import { SiteLogsView, type SiteLogTab } from './SiteLogsView'

export interface SiteLogsModalProps {
  site: Site
  /** 初始页签(缺省访问日志) */
  initialTab?: SiteLogTab
  onClose: () => void
}

export function SiteLogsModal({ site, initialTab, onClose }: SiteLogsModalProps) {
  return (
    <div className="relative z-[55]">
      <Dialog
        open={true}
        title={`站点日志 · ${site.domains[0] ?? ''}`}
        onClose={onClose}
        widthClassName="max-w-3xl"
      >
        <SiteLogsView site={site} initialTab={initialTab} heightClass="h-[56vh]" />
      </Dialog>
    </div>
  )
}
