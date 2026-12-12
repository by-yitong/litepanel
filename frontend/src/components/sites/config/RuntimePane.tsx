/**
 * 功能页(仅 php 站点):运行环境 —— 查看当前 PHP 版本并在已装版本间切换。
 * - 可选项:ready 状态 php 运行环境的 version 前两段(minor)去重,默认项标注「默认」;
 * - 保存 → PUT /sites/:id { phpVersion },成功后按 onSaved 链路刷新(与其它 pane 一致)。
 */
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { api, qk } from '../../../api/client'
import { phpMinorVersion } from '../../../lib/format'
import { effectiveSiteType } from '../site-meta'
import { Badge } from '../../ui/Badge'
import { SelectField } from '../../ui/Field'
import { Spinner } from '../../ui/Spinner'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

/** 下拉选项:同 minor 多个环境合并为一项(默认标记取并集) */
interface PhpVersionOption {
  minor: string
  isDefault: boolean
}

export function RuntimePane({ site, canManage, onSaved }: PaneProps) {
  const save = usePaneSave(site, onSaved)
  const isPhp = effectiveSiteType(site) === 'php'
  const [version, setVersion] = useState(site.phpVersion ?? '')

  // 站点对象更新(保存/启停后)即回同步服务端值
  useEffect(() => {
    setVersion(site.phpVersion ?? '')
  }, [site])

  const runtimesQuery = useQuery({
    queryKey: qk.runtimes,
    queryFn: api.listRuntimes,
    staleTime: 60_000,
    enabled: isPhp,
  })

  const options = useMemo<PhpVersionOption[]>(() => {
    const byMinor = new Map<string, PhpVersionOption>()
    for (const r of runtimesQuery.data ?? []) {
      if (r.name !== 'php' || r.status !== 'ready') continue
      const minor = phpMinorVersion(r.version)
      const prev = byMinor.get(minor)
      byMinor.set(minor, { minor, isDefault: (prev?.isDefault ?? false) || r.isDefault })
    }
    // 新版本在前(字符串含数字,按数值比较避免 "8.10" < "8.2")
    return [...byMinor.values()].sort((a, b) =>
      b.minor.localeCompare(a.minor, undefined, { numeric: true }),
    )
  }, [runtimesQuery.data])

  const current = site.phpVersion ?? ''
  const unchanged = !version || version === current

  const submit = () => {
    if (unchanged) return
    save.mutate({ phpVersion: version })
  }

  if (!isPhp) {
    return (
      <PaneSection title="运行环境" description="仅 PHP 站点使用 PHP 运行环境">
        <p className="rounded-lg bg-slate-50 px-3 py-2.5 text-xs text-slate-500">
          当前站点类型不经过 PHP 解析,无运行环境配置。
        </p>
      </PaneSection>
    )
  }

  return (
    <PaneSection
      title="运行环境"
      description="站点使用的 PHP 版本;保存后 Caddy 将按新版本重新生成配置并转发"
      footer={
        canManage ? (
          <SaveFooter onSave={submit} loading={save.isPending} disabled={unchanged} />
        ) : undefined
      }
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        <div>
          <p className="lp-label">当前版本</p>
          <p className="mt-1.5">
            {current ? (
              <Badge tone="cyan">PHP {current}</Badge>
            ) : (
              <span className="text-xs text-slate-400">未指定(按面板默认 PHP 解析)</span>
            )}
          </p>
        </div>

        {runtimesQuery.isError ? (
          <div role="alert" className="rounded-lg bg-red-500/10 px-3 py-2.5 text-xs text-danger-ink">
            运行环境列表加载失败:
            {runtimesQuery.error instanceof Error ? runtimesQuery.error.message : '未知错误'}
          </div>
        ) : (
          <SelectField
            label="PHP 版本"
            name="cfg-php-version"
            value={version}
            disabled={!canManage || runtimesQuery.isPending}
            hint={
              runtimesQuery.isPending
                ? '运行环境加载中…'
                : options.length === 0
                  ? '暂无可用 PHP 运行环境,请先到「运行环境」页安装'
                  : '切换后站点请求将由对应版本的 php-fpm 实例解析'
            }
            onChange={(e) => setVersion(e.target.value)}
          >
            {runtimesQuery.isPending ? (
              <option value="">加载中…</option>
            ) : options.length === 0 ? (
              <option value="">暂无可用 PHP 运行环境</option>
            ) : (
              <>
                <option value="">请选择版本</option>
                {/* 当前版本不在可选项中(如对应环境已卸载)时保留占位,避免显示空白 */}
                {current && !options.some((o) => o.minor === current) ? (
                  <option value={current}>PHP {current}(当前)</option>
                ) : null}
                {options.map((o) => (
                  <option key={o.minor} value={o.minor}>
                    PHP {o.minor}
                    {o.isDefault ? '(默认)' : ''}
                  </option>
                ))}
              </>
            )}
          </SelectField>
        )}

        {runtimesQuery.isPending ? (
          <p className="flex items-center gap-1.5 text-xs text-slate-400">
            <Spinner className="size-3" />
            正在获取可用版本…
          </p>
        ) : null}
      </div>
    </PaneSection>
  )
}

export default RuntimePane
