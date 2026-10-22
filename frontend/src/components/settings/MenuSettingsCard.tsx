import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, RotateCcw } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { api, qk } from '../../api/client'
import { useMe } from '../../hooks/useMe'
import { sortNavForSettings, type NavItem } from '../../lib/nav'
import { cn } from '../../lib/format'
import { Button, IconButton } from '../ui/Button'
import { Card, CardBody, CardHeader } from '../ui/Card'
import { SkeletonRows } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/Toast'

/**
 * 菜单设置卡(v0.10,所有登录用户):
 * 全部菜单项按「当前生效顺序」排列,每行可切换可见性与上下移;
 * 任何变更立即 PUT /me/preferences(静默成功、失败 toast 并回滚本地态),
 * 成功后 invalidate qk.me 让侧栏即时生效。配置按用户隔离。
 */

interface Prefs {
  order: string[]
  hidden: string[]
}

export function MenuSettingsCard() {
  const { me } = useMe()
  const queryClient = useQueryClient()
  const { toast } = useToast()

  // 本地态以 me.navPrefs 初始化;me 晚到(直接刷新进入本页)时一次性补种
  const [prefs, setPrefs] = useState<Prefs>(() => ({
    order: me?.navPrefs?.order ?? [],
    hidden: me?.navPrefs?.hidden ?? [],
  }))
  const [seeded, setSeeded] = useState(me != null)
  useEffect(() => {
    if (!seeded && me) {
      setSeeded(true)
      setPrefs({ order: me.navPrefs?.order ?? [], hidden: me.navPrefs?.hidden ?? [] })
    }
  }, [me, seeded])

  const saveMutation = useMutation({
    mutationFn: (vars: { next: Prefs; prev: Prefs }) =>
      api.updateMyPreferences({ order: vars.next.order, hidden: vars.next.hidden }),
    onSuccess: () => {
      // 静默成功:仅失效 qk.me,侧栏合并结果即时更新
      void queryClient.invalidateQueries({ queryKey: qk.me })
    },
    onError: (err, vars) => {
      // 失败回滚本地态并提示
      setPrefs({ order: vars.prev.order, hidden: vars.prev.hidden })
      toast(err instanceof Error ? err.message : '菜单偏好保存失败,请重试', 'error')
    },
  })

  const apply = useCallback(
    (next: Prefs) => {
      // prev 取闭包中的当前值(勿在 setState updater 内触发副作用,StrictMode 下会双发)
      saveMutation.mutate({ next, prev: { order: prefs.order, hidden: prefs.hidden } })
      setPrefs(next)
    },
    [saveMutation, prefs],
  )

  /** 设置页展示顺序:默认序为底 + order 重排(不过滤 hidden) */
  const rows = useMemo(() => sortNavForSettings(prefs), [prefs])

  const toggleVisible = useCallback(
    (item: NavItem) => {
      if (item.fixed) return
      const hiddenSet = new Set(prefs.hidden)
      if (hiddenSet.has(item.id)) {
        hiddenSet.delete(item.id)
      } else {
        hiddenSet.add(item.id)
      }
      apply({ order: prefs.order, hidden: [...hiddenSet] })
    },
    [apply, prefs],
  )

  const move = useCallback(
    (item: NavItem, dir: -1 | 1) => {
      const ids = rows.map((row) => row.id)
      const index = ids.indexOf(item.id)
      const target = index + dir
      if (index < 0 || target < 0 || target >= ids.length) return
      const next = [...ids]
      next[index] = ids[target]
      next[target] = ids[index]
      apply({ order: next, hidden: prefs.hidden })
    },
    [apply, prefs.hidden, rows],
  )

  const resetDefaults = useCallback(() => {
    apply({ order: [], hidden: [] })
  }, [apply])

  return (
    <Card>
      <CardHeader
        title="菜单设置"
        description="调整侧栏菜单的显示与顺序,仅对当前账号生效;「概览」「设置」固定显示"
        actions={
          <Button size="sm" variant="secondary" onClick={resetDefaults} disabled={saveMutation.isPending}>
            <RotateCcw className="size-3.5" />
            恢复默认
          </Button>
        }
      />
      <CardBody>
        {me == null ? (
          <SkeletonRows rows={6} />
        ) : (
          <ul className="-mx-2 space-y-0.5">
            {rows.map((item, index) => {
              const Icon = item.icon
              const hiddenRow = prefs.hidden.includes(item.id)
              return (
                <li
                  key={item.id}
                  className={cn(
                    'flex items-center gap-3 rounded-lg px-2 py-2 transition-colors hover:bg-slate-50',
                    hiddenRow && 'opacity-60',
                  )}
                >
                  <Icon className="size-4 shrink-0 text-slate-500" aria-hidden />
                  <span className="min-w-0 flex-1 truncate text-sm font-medium text-slate-800">
                    {item.label}
                  </span>
                  <div className="flex shrink-0 items-center gap-0.5">
                    <IconButton
                      label={`上移 ${item.label}`}
                      disabled={saveMutation.isPending || index === 0}
                      onClick={() => move(item, -1)}
                    >
                      <ArrowUp className="size-3.5" />
                    </IconButton>
                    <IconButton
                      label={`下移 ${item.label}`}
                      disabled={saveMutation.isPending || index === rows.length - 1}
                      onClick={() => move(item, 1)}
                    >
                      <ArrowDown className="size-3.5" />
                    </IconButton>
                  </div>
                  <span className="ml-1.5 shrink-0 text-xs text-slate-400">可见</span>
                  <span className="shrink-0" title={item.fixed ? '固定显示' : undefined}>
                    <Switch
                      checked={!hiddenRow}
                      disabled={saveMutation.isPending || item.fixed}
                      onChange={() => toggleVisible(item)}
                      label={`显示 ${item.label}`}
                    />
                  </span>
                </li>
              )
            })}
          </ul>
        )}
      </CardBody>
    </Card>
  )
}
