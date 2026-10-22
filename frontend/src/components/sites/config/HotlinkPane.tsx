/**
 * 功能页 7:防盗链(设计文档第一节表格)。
 * 开关、Referer 白名单域名、空 Referer 放行开关、生效后缀;保存 → PUT hotlink(整对象)。
 * site.hotlink=null(未设置)按 off 起步;后缀默认 jpg…rar。
 */
import { useEffect, useState } from 'react'
import type { SiteHotlink } from '../../../api/types'
import { Switch } from '../../ui/Switch'
import { useToast } from '../../ui/Toast'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, StringListField, usePaneSave } from './common'
import type { PaneProps } from './types'

const EXT_RE = /^[a-z0-9]{1,8}$/
const DEFAULT_EXTS = ['jpg', 'jpeg', 'png', 'gif', 'webp', 'svg', 'mp4', 'mp3', 'zip', 'rar']

function hotlinkFromSite(site: SiteHotlink | null): SiteHotlink {
  return {
    enabled: site?.enabled ?? false,
    allowEmpty: site?.allowEmpty ?? false,
    domains: site?.domains ?? [],
    exts: site?.exts?.length ? site.exts : [...DEFAULT_EXTS],
  }
}

export function HotlinkPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const [hotlink, setHotlink] = useState<SiteHotlink>(() => hotlinkFromSite(site.hotlink))

  useEffect(() => {
    setHotlink(hotlinkFromSite(site.hotlink))
  }, [site])

  const patch = (changes: Partial<SiteHotlink>) => {
    setHotlink((prev) => ({ ...prev, ...changes }))
  }

  const submit = () => {
    const domains = hotlink.domains.map((d) => d.trim()).filter(Boolean)
    const exts = hotlink.exts.map((e) => e.trim().toLowerCase()).filter(Boolean)
    if (hotlink.enabled) {
      if (domains.length === 0) {
        toast('启用防盗链需至少填写一个 Referer 白名单域名', 'error')
        return
      }
      if (domains.length > 20) {
        toast('Referer 白名单域名最多 20 个', 'error')
        return
      }
      if (domains.some((d) => /\s/.test(d))) {
        toast('域名不能包含空格', 'error')
        return
      }
      if (exts.length === 0) {
        toast('生效后缀不能为空', 'error')
        return
      }
      const bad = exts.find((e) => !EXT_RE.test(e))
      if (bad) {
        toast(`后缀「${bad}」须为 1-8 位小写字母或数字`, 'error')
        return
      }
    }
    save.mutate({ hotlink: { ...hotlink, domains, exts } })
  }

  return (
    <PaneSection
      title="防盗链"
      description="仅允许指定域名 Referer 引用站内静态资源,其余返回 403"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        <div className="flex items-center justify-between gap-3 rounded-lg bg-raised px-3 py-2.5">
          <div className="min-w-0">
            <p className="text-sm font-medium text-slate-700">启用防盗链</p>
            <p className="mt-0.5 text-xs text-slate-400">关闭时不校验 Referer</p>
          </div>
          <Switch
            checked={hotlink.enabled}
            disabled={!canManage}
            label="启用防盗链"
            onChange={(checked) => patch({ enabled: checked })}
          />
        </div>

        <StringListField
          label="Referer 白名单域名"
          inputLabel="添加白名单域名"
          placeholder="如 example.com(子域名自动放行)"
          hint="填裸域即可;其子域名的 Referer 一并放行,最多 20 个"
          disabled={!canManage}
          items={hotlink.domains}
          onChange={(domains) => patch({ domains })}
        />

        <div className="flex items-center justify-between gap-3 rounded-lg bg-raised px-3 py-2.5">
          <div className="min-w-0">
            <p className="text-sm font-medium text-slate-700">放行空 Referer</p>
            <p className="mt-0.5 text-xs text-slate-400">
              直接在浏览器打开图片等无 Referer 请求是否放行(关闭将一并拦截)
            </p>
          </div>
          <Switch
            checked={hotlink.allowEmpty}
            disabled={!canManage}
            label="放行空 Referer"
            onChange={(checked) => patch({ allowEmpty: checked })}
          />
        </div>

        <StringListField
          label="生效后缀"
          inputLabel="添加生效后缀"
          placeholder="如 webp"
          hint="1-8 位小写字母或数字,最多 30 个"
          disabled={!canManage}
          items={hotlink.exts}
          onChange={(exts) => patch({ exts })}
        />
      </div>
    </PaneSection>
  )
}

export default HotlinkPane
