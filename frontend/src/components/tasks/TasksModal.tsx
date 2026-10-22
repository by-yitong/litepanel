/**
 * 任务列表弹窗:内嵌 TasksPanel(筛选 + 表格 + 分页)。
 * open=false 时整体卸载,面板轮询随之停止。
 */
import { Dialog } from '../ui/Dialog'
import { TasksPanel } from './TasksPanel'

export interface TasksModalProps {
  open: boolean
  onClose: () => void
}

export function TasksModal({ open, onClose }: TasksModalProps) {
  if (!open) return null
  return (
    <Dialog
      open
      title="任务"
      description="安装、卸载与依赖任务的后台进度,点击行查看实时日志"
      onClose={onClose}
      widthClassName="max-w-4xl"
    >
      <TasksPanel />
    </Dialog>
  )
}
