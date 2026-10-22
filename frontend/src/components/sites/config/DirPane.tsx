/**
 * 功能页 2:网站目录(设计文档第一节表格)。
 * 根目录 = wwwrootBase 前缀(只读)+ 可编辑后缀;运行目录 runDir 为 root 下相对子目录
 * (如 public);防跨站 openBasedir 仅 php 站点显示。保存 → PUT root/runDir/openBasedir。
 * 非 root 型站点(node/go/…/proxy,无根目录概念)整页仅显示说明。
 */
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { api, qk } from '../../../api/client'
import { effectiveSiteType, siteTypeUsesRoot } from '../site-meta'
import { Switch } from '../../ui/Switch'
import { TextField } from '../../ui/Field'
import { Spinner } from '../../ui/Spinner'
import { useToast } from '../../ui/Toast'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

export function DirPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const type = effectiveSiteType(site)
  const usesRoot = siteTypeUsesRoot(type)

  const optionsQuery = useQuery({
    queryKey: qk.siteOptions,
    queryFn: api.siteOptions,
    staleTime: 60_000,
    enabled: usesRoot,
  })
  const wwwrootBase = (optionsQuery.data?.wwwrootBase ?? '').replace(/\/+$/, '')

  const [rootSuffix, setRootSuffix] = useState('')
  const [runDir, setRunDir] = useState('')
  const [openBasedir, setOpenBasedir] = useState(false)

  // 站点对象更新(保存/启停后)即回同步服务端值;wwwrootBase 就绪后派生后缀
  useEffect(() => {
    const root = site.root
    setRootSuffix(
      wwwrootBase && root.startsWith(`${wwwrootBase}/`) ? root.slice(wwwrootBase.length + 1) : root,
    )
    setRunDir(site.runDir ?? '')
    setOpenBasedir(site.openBasedir === true)
  }, [site, wwwrootBase])

  /** 后缀(空 = 交给后端按主域名自动生成)拼接完整根目录 */
  const buildRoot = (): string => {
    const suffix = rootSuffix.trim().replace(/^\/+/, '')
    if (!suffix) return ''
    return wwwrootBase ? `${wwwrootBase}/${suffix}` : suffix
  }

  const submit = () => {
    const runDirValue = runDir.trim().replace(/^\/+/, '')
    if (runDirValue.includes('..')) {
      toast('运行目录不能包含「..」', 'error')
      return
    }
    if (runDirValue.length > 128) {
      toast('运行目录长度不能超过 128 字符', 'error')
      return
    }
    const payload: Parameters<typeof save.mutate>[0] = { root: buildRoot(), runDir: runDirValue }
    if (type === 'php') payload.openBasedir = openBasedir
    save.mutate(payload)
  }

  if (!usesRoot) {
    return (
      <PaneSection title="网站目录" description="当前站点类型通过上游地址对外提供服务,不使用网站目录">
        <p className="rounded-lg bg-slate-50 px-3 py-2.5 text-xs text-slate-500">
          该类型站点的流量经反向代理转发至上游,无需配置根目录;上游与路径代理请在「反向代理」页维护。
        </p>
      </PaneSection>
    )
  }

  const effectiveRoot = buildRoot() || site.root

  return (
    <PaneSection
      title="网站目录"
      description="站点根目录与运行目录;保存后 Caddy 立即按新目录对外服务"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        <div>
          <label htmlFor="cfg-root-suffix" className="lp-label">
            根目录
          </label>
          <div className="flex">
            {wwwrootBase ? (
              <span
                className="inline-flex max-w-48 shrink-0 items-center overflow-hidden rounded-l-lg bg-field px-2.5 font-mono text-xs text-slate-500"
                title={wwwrootBase}
              >
                <span className="min-w-0 truncate">{wwwrootBase}/</span>
              </span>
            ) : null}
            <input
              id="cfg-root-suffix"
              className={`lp-input min-w-0 flex-1 font-mono text-xs ${wwwrootBase ? 'rounded-l-none' : ''}`}
              spellCheck={false}
              disabled={!canManage || optionsQuery.isPending}
              value={rootSuffix}
              onChange={(e) => setRootSuffix(e.target.value)}
            />
          </div>
          <p className="mt-1.5 break-all text-xs text-slate-400">
            {optionsQuery.isPending ? (
              <span className="inline-flex items-center gap-1.5">
                <Spinner className="size-3" />
                根目录前缀加载中…
              </span>
            ) : (
              effectiveRoot ? `完整路径:${effectiveRoot}` : '留空则由面板按主域名生成'
            )}
          </p>
        </div>

        <TextField
          label="运行目录"
          name="cfg-run-dir"
          placeholder="留空使用根目录;如 public"
          hint="root 下的相对子目录(如框架入口所在目录),留空表示直接使用根目录"
          spellCheck={false}
          className="font-mono text-xs"
          disabled={!canManage}
          value={runDir}
          onChange={(e) => setRunDir(e.target.value)}
        />

        {type === 'php' ? (
          <div className="flex items-center justify-between gap-3 rounded-lg bg-raised px-3 py-2.5">
            <div className="min-w-0">
              <p className="text-sm font-medium text-slate-700">防跨站攻击(open_basedir)</p>
              <p className="mt-0.5 text-xs text-slate-400">
                限制 PHP 仅可访问站点目录与 /tmp,多站点间互相隔离
              </p>
            </div>
            <Switch
              checked={openBasedir}
              disabled={!canManage}
              label="防跨站攻击 open_basedir"
              onChange={setOpenBasedir}
            />
          </div>
        ) : null}
      </div>
    </PaneSection>
  )
}

export default DirPane
