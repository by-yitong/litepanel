/**
 * 回收站页(/trash):文件 / 数据库两类删除条目的恢复与彻底删除。
 * - 顶部统计卡(仪表盘卡片风格):回收站文件数 / 数据库数 / 保留天数(admin 可改,普通用户只读)
 * - 列表与操作在共用 TrashPanel(Tab ?tab= 持久化;文件页弹窗复用同一面板)
 * - 恢复 / 删除成功后刷新列表(恢复同时失效对应源列表缓存),失败直接展示后端 message
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarClock, Database, Folder } from 'lucide-react'
import { memo, useCallback, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { trashApi, trashQk } from '../api/trash'
import { useMe } from '../hooks/useMe'
import { TrashPanel, type TrashTab } from '../components/trash/TrashPanel'
import { Button } from '../components/ui/Button'
import { Card } from '../components/ui/Card'
import { Dialog } from '../components/ui/Dialog'
import { Skeleton } from '../components/ui/Skeleton'
import { TextField } from '../components/ui/Field'
import { useToast } from '../components/ui/Toast'

// ---------- 统计卡 ----------

/** 指标小卡(样式对齐 DashboardPage MetricCard 的紧凑版) */
const StatCard = memo(function StatCard({
  icon: Icon,
  label,
  value,
  sub,
}: {
  icon: typeof Database
  label: string
  value: string
  sub?: string
}) {
  return (
    <Card className="p-5">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-xs font-medium text-slate-500">{label}</p>
          <p className="mt-2 text-2xl font-semibold tabular-nums tracking-tight text-slate-900">{value}</p>
          {sub ? (
            <p className="mt-2 truncate text-xs text-slate-500" title={sub}>
              {sub}
            </p>
          ) : null}
        </div>
        <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-blue-500/15 text-accent-ink">
          <Icon className="size-4.5" aria-hidden />
        </span>
      </div>
    </Card>
  )
})

// ---------- 保留天数编辑弹窗(admin) ----------

function RetainDaysDialog({
  open,
  initialDays,
  loading,
  onSubmit,
  onClose,
}: {
  open: boolean
  initialDays: number
  loading: boolean
  onSubmit: (days: number) => void
  onClose: () => void
}) {
  const [value, setValue] = useState(String(initialDays))
  const [error, setError] = useState('')

  // 打开时按当前配置重置草稿
  useEffect(() => {
    if (open) {
      setValue(String(initialDays))
      setError('')
    }
  }, [open, initialDays])

  const submit = () => {
    const days = Number(value.trim())
    if (!Number.isInteger(days) || days < 1 || days > 365) {
      setError('保留天数需为 1-365 的整数')
      return
    }
    onSubmit(days)
  }

  return (
    <Dialog
      open={open}
      title="回收站保留天数"
      description="回收站条目超过保留天数后自动彻底删除"
      onClose={onClose}
      widthClassName="max-w-sm"
    >
      <div className="space-y-4">
        <TextField
          label="保留天数(天)"
          name="trash-retain-days"
          type="number"
          min={1}
          max={365}
          value={value}
          error={error}
          hint="范围 1-365 天"
          disabled={loading}
          onChange={(e) => {
            setValue(e.target.value)
            if (error) setError('')
          }}
        />
        <div className="flex justify-end gap-2 pt-2">
          <Button variant="secondary" disabled={loading} onClick={onClose}>
            取消
          </Button>
          <Button variant="primary" loading={loading} onClick={submit}>
            保存
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

// ---------- 页面 ----------

export default function TrashPage() {
  const queryClient = useQueryClient()
  const { toast } = useToast()
  const { isAdmin } = useMe()
  const [searchParams, setSearchParams] = useSearchParams()

  const activeTab: TrashTab = searchParams.get('tab') === 'databases' ? 'databases' : 'files'
  const switchTab = useCallback(
    (tab: TrashTab) => {
      // 默认 files 不带参数,保持 URL 干净(与 DatabasesPage ?type= 同法)
      setSearchParams(tab === 'files' ? {} : { tab }, { replace: true })
    },
    [setSearchParams],
  )

  // 两类列表都取:顶部统计卡需要两类计数(TrashPanel 内同 key 查询自动去重)
  const filesQuery = useQuery({ queryKey: trashQk.files, queryFn: trashApi.listFiles })
  const databasesQuery = useQuery({ queryKey: trashQk.databases, queryFn: trashApi.listDatabases })
  const configQuery = useQuery({ queryKey: trashQk.config, queryFn: trashApi.config })

  const fileItems = filesQuery.data?.items ?? []
  const dbItems = databasesQuery.data?.items ?? []

  const [retainOpen, setRetainOpen] = useState(false)

  // ---- 保留天数(admin-only;接口 403 兜底) ----
  const retainMutation = useMutation({
    mutationFn: (retainDays: number) => trashApi.updateConfig(retainDays),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: trashQk.config })
      setRetainOpen(false)
      toast('保留天数已更新', 'success')
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败', 'error'),
  })

  const openRetain = useCallback(() => setRetainOpen(true), [])
  const closeRetain = useCallback(() => setRetainOpen(false), [])

  const submitRetain = useCallback(
    (days: number) => retainMutation.mutate(days),
    [retainMutation],
  )

  const retainDaysText = configQuery.isError ? '—' : `${configQuery.data?.retainDays ?? '…'} 天`

  return (
    <div className="space-y-4">
      <header>
        <h1 className="text-xl font-semibold tracking-tight text-slate-900">回收站</h1>
        <p className="mt-1 text-sm text-slate-500">
          删除的文件与数据库在保留期内可恢复,到期后自动彻底删除
        </p>
      </header>

      {/* 统计卡片 */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
        <StatCard
          icon={Folder}
          label="回收站文件"
          value={filesQuery.isError ? '—' : filesQuery.isPending ? '…' : String(fileItems.length)}
          sub={isAdmin ? '全部用户的删除条目' : '你删除的文件与目录'}
        />
        <StatCard
          icon={Database}
          label="回收站数据库"
          value={databasesQuery.isError ? '—' : databasesQuery.isPending ? '…' : String(dbItems.length)}
          sub="MySQL / PostgreSQL / SQLite"
        />
        {/* 保留天数:admin 显示修改入口,普通用户只读 */}
        <Card className="p-5">
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0">
              <p className="text-xs font-medium text-slate-500">保留天数</p>
              {configQuery.isPending ? (
                <Skeleton className="mt-3 h-8 w-16" />
              ) : (
                <p className="mt-2 text-2xl font-semibold tabular-nums tracking-tight text-slate-900">
                  {retainDaysText}
                </p>
              )}
              <p className="mt-2 truncate text-xs text-slate-500">条目到期后自动彻底删除</p>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              {isAdmin ? (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={configQuery.isPending || configQuery.isError}
                  title={configQuery.isError ? '配置加载失败,无法修改' : undefined}
                  onClick={openRetain}
                >
                  修改
                </Button>
              ) : null}
              <span className="flex size-9 items-center justify-center rounded-lg bg-blue-500/15 text-accent-ink">
                <CalendarClock className="size-4.5" aria-hidden />
              </span>
            </div>
          </div>
        </Card>
      </div>

      {/* 类型 Tab + 列表卡(与文件页回收站弹窗共用) */}
      <TrashPanel tab={activeTab} onTabChange={switchTab} />

      {/* 保留天数编辑(admin-only;入口仅 admin 可见) */}
      <RetainDaysDialog
        open={retainOpen}
        initialDays={configQuery.data?.retainDays ?? 30}
        loading={retainMutation.isPending}
        onSubmit={submitRetain}
        onClose={closeRetain}
      />
    </div>
  )
}
