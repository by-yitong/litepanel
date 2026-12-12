/**
 * 回收站弹窗(文件页右上角入口):内嵌共用 TrashPanel,默认文件 Tab。
 * 面板内的彻底删除/清空确认框经 Radix Portal 叠加在本弹窗之上(后挂载者居顶)。
 */
import { useCallback, useState } from 'react'
import { Dialog } from '../ui/Dialog'
import { TrashPanel, type TrashTab } from './TrashPanel'

export function TrashDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [tab, setTab] = useState<TrashTab>('files')
  const handleTabChange = useCallback((t: TrashTab) => setTab(t), [])
  return (
    <Dialog
      open={open}
      title="回收站"
      description="删除的文件与数据库在保留期内可恢复,到期后自动彻底删除"
      onClose={onClose}
      widthClassName="max-w-3xl"
    >
      <TrashPanel tab={tab} onTabChange={handleTabChange} />
    </Dialog>
  )
}
