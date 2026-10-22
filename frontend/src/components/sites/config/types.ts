import type { Site } from '../../../api/types'

/**
 * 站点配置面板各功能页共享 props(设计文档第七节冻结):
 * - site:当前站点(保存/启停成功后由弹窗壳同步为新对象)
 * - canManage:false(被共享且无 manage)时表单页整页只读
 * - onSaved:保存成功后回传最新 Site(弹窗壳更新状态,父级失效 sites 列表)
 */
export interface PaneProps {
  site: Site
  canManage: boolean
  onSaved: (site: Site) => void
}
