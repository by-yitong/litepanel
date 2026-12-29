/**
 * 功能页 9:SSL(设计文档第一节表格)。
 * 与建站弹窗共用 HttpsModeField:关闭(http)/申请免费 SSL(auto)/手动上传(manual)两个互斥开关;
 * manual 走证书上传/粘贴 PEM(不再手填路径),已有 manual 站点显示当前证书路径;
 * 保存 → PUT httpsMode/certPath/keyPath。
 */
import { useEffect, useState } from 'react'
import type { SiteHttpsMode } from '../../../api/types'
import { useToast } from '../../ui/Toast'
import { HttpsModeField } from '../HttpsModeField'
import { PaneSection, RawModeBanner, ReadOnlyNote, SaveFooter, usePaneSave } from './common'
import type { PaneProps } from './types'

export function SslPane({ site, canManage, onSaved }: PaneProps) {
  const { toast } = useToast()
  const save = usePaneSave(site, onSaved)
  const [httpsMode, setHttpsMode] = useState<SiteHttpsMode>(site.httpsMode)
  const [certPath, setCertPath] = useState(site.certPath ?? '')
  const [keyPath, setKeyPath] = useState(site.keyPath ?? '')

  useEffect(() => {
    setHttpsMode(site.httpsMode)
    setCertPath(site.certPath ?? '')
    setKeyPath(site.keyPath ?? '')
  }, [site])

  const submit = () => {
    if (httpsMode === 'manual') {
      if (!certPath.trim() || !keyPath.trim()) {
        toast('手动上传需先上传证书与私钥并校验通过', 'error')
        return
      }
      save.mutate({ httpsMode, certPath: certPath.trim(), keyPath: keyPath.trim() })
      return
    }
    save.mutate({ httpsMode })
  }

  return (
    <PaneSection
      title="SSL"
      footer={canManage ? <SaveFooter onSave={submit} loading={save.isPending} /> : undefined}
    >
      <div className="space-y-4">
        {site.rawMode ? <RawModeBanner /> : null}
        {!canManage ? <ReadOnlyNote /> : null}

        <HttpsModeField
          value={httpsMode}
          onChange={setHttpsMode}
          certPath={certPath}
          keyPath={keyPath}
          onCertPathsChange={(nextCertPath, nextKeyPath) => {
            setCertPath(nextCertPath)
            setKeyPath(nextKeyPath)
          }}
          currentCertPath={site.httpsMode === 'manual' ? site.certPath : undefined}
          currentKeyPath={site.httpsMode === 'manual' ? site.keyPath : undefined}
          disabled={!canManage}
        />
      </div>
    </PaneSection>
  )
}

export default SslPane
