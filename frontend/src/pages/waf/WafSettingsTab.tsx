/**
 * WAF 全局设置 tab(写操作仅 admin;非 admin 只读):
 * 总开关 + 默认模式二选一 + 保存(有变更才可用);保存成功失效全部 waf 查询
 * (status/config/stats/事件列表级联刷新)。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Lock } from 'lucide-react'
import { useEffect, useState } from 'react'
import { wafApi, wafQk, type WafMode } from '../../api/waf'
import { Button } from '../../components/ui/Button'
import { Card, CardBody, CardHeader } from '../../components/ui/Card'
import { ErrorState } from '../../components/ui/ErrorState'
import { SkeletonRows } from '../../components/ui/Skeleton'
import { Switch } from '../../components/ui/Switch'
import { useToast } from '../../components/ui/Toast'
import { useMe } from '../../hooks/useMe'
import { cn, formatDateTime } from '../../lib/format'
import { WAF_MODE_OPTIONS } from '../../lib/labels'

/** 只读说明:非 admin 可看不可改 */
function AdminOnlyNote() {
  return (
    <div className="flex items-start gap-2 rounded-lg bg-slate-50 px-3 py-2.5 text-xs leading-relaxed text-slate-500">
      <Lock className="mt-0.5 size-3.5 shrink-0" aria-hidden />
      <p>WAF 全局配置仅管理员可修改,以下内容只读</p>
    </div>
  )
}

export function WafSettingsTab() {
  const { isAdmin } = useMe()
  const { toast } = useToast()
  const queryClient = useQueryClient()

  const configQuery = useQuery({ queryKey: wafQk.config, queryFn: wafApi.config })
  const config = configQuery.data

  /** null = 未修改,跟随服务端;编辑后保存前为本地草稿 */
  const [draft, setDraft] = useState<{ enabled: boolean; mode: WafMode } | null>(null)

  // 保存成功(或任何来源)取回新 config 后回到未修改态
  useEffect(() => {
    setDraft(null)
  }, [config])

  const dirty =
    draft != null && config != null && (draft.enabled !== config.enabled || draft.mode !== config.defaultMode)
  const effective: { enabled: boolean; mode: WafMode } | null =
    draft ?? (config ? { enabled: config.enabled, mode: config.defaultMode } : null)

  const saveMutation = useMutation({
    mutationFn: (payload: { enabled: boolean; defaultMode: WafMode }) => wafApi.updateConfig(payload),
    onSuccess: () => {
      toast('WAF 全局配置已保存', 'success')
      // 级联:status / config / stats / 事件列表
      void queryClient.invalidateQueries({ queryKey: ['waf'] })
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败,请重试', 'error'),
  })

  const controlsDisabled = !isAdmin || configQuery.isPending || saveMutation.isPending || effective == null

  const submit = () => {
    if (effective == null) return
    saveMutation.mutate({ enabled: effective.enabled, defaultMode: effective.mode })
  }

  if (configQuery.isPending) {
    return (
      <Card>
        <SkeletonRows rows={4} />
      </Card>
    )
  }

  if (configQuery.isError || config == null || effective == null) {
    return (
      <Card>
        <ErrorState
          message={`WAF 配置加载失败:${configQuery.error instanceof Error ? configQuery.error.message : '未知错误'}`}
          onRetry={() => void configQuery.refetch()}
        />
      </Card>
    )
  }

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="全局设置"
          description={config.updatedAt ? `上次更新:${formatDateTime(config.updatedAt)}` : '修改后对所有站点生效'}
        />
        <CardBody className="space-y-4">
          {!isAdmin ? <AdminOnlyNote /> : null}

          {/* 总开关 */}
          <div className="flex items-center justify-between gap-3 rounded-lg bg-raised px-3 py-2.5">
            <div className="min-w-0">
              <p className="text-sm font-medium text-slate-700">启用 WAF</p>
              <p className="mt-0.5 text-xs text-slate-400">
                {effective.enabled ? 'WAF 引擎按各站点开关与模式运行' : '关闭后所有站点防护停用'}
              </p>
            </div>
            <Switch
              checked={effective.enabled}
              disabled={controlsDisabled}
              label="启用 WAF"
              onChange={(checked) => setDraft({ enabled: checked, mode: effective.mode })}
            />
          </div>

          {/* 默认模式 */}
          <div>
            <p className="lp-label">默认防护模式</p>
            <div className="mt-1.5 grid grid-cols-1 gap-2 sm:grid-cols-2">
              {WAF_MODE_OPTIONS.map(({ key, label, hint }) => (
                <button
                  key={key}
                  type="button"
                  disabled={controlsDisabled}
                  aria-pressed={effective.mode === key}
                  onClick={() => setDraft({ enabled: effective.enabled, mode: key })}
                  className={cn(
                    'rounded-lg px-3 py-2.5 text-left transition-colors',
                    'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                    'disabled:cursor-not-allowed',
                    effective.mode === key ? 'bg-blue-500/15' : 'hover:bg-raised-hover',
                  )}
                >
                  <span
                    className={cn(
                      'block text-sm font-medium',
                      effective.mode === key ? 'text-accent-ink-hi' : 'text-slate-700',
                    )}
                  >
                    {label}
                    {key === 'detection' ? <span className="ml-1.5 text-xs font-normal text-slate-400">推荐</span> : null}
                  </span>
                  <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
                </button>
              ))}
            </div>
            <p className="mt-1.5 text-xs text-slate-400">新开启的站点默认沿用此模式,站点内可单独调整</p>
          </div>

          {isAdmin ? (
            <div className="flex items-center justify-end gap-2 pt-1">
              <Button size="sm" variant="primary" loading={saveMutation.isPending} disabled={!dirty} onClick={submit}>
                保存
              </Button>
            </div>
          ) : null}
        </CardBody>
      </Card>

      {/* 站点级入口提示 */}
      <Card>
        <CardBody>
          <p className="text-xs leading-relaxed text-slate-500">
            站点级防护需逐站开启:前往「网站 → 站点配置 → WAF」,为每个站点单独开启并选择防护模式。
          </p>
        </CardBody>
      </Card>
    </div>
  )
}
