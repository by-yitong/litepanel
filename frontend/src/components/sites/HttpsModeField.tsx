/**
 * HTTPS 模式字段(建站弹窗与站点配置 SSL 页共用):
 * 两个互斥开关——「申请免费 SSL」(auto,certbot)与「手动上传」(manual);
 * 都不打开 = 关闭(http,默认)。手动上传走 POST /sites/cert-upload 真上传:
 * 证书与私钥各可选文件或粘贴 PEM(二选一,混合亦可),后端校验通过后
 * 把返回的 certPath/keyPath 交回父表单,随建站/保存一起提交;不再提供手填服务器路径。
 */
import { Check, ShieldAlert, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api } from '../../api/client'
import type { CertUploadResult, SiteHttpsMode } from '../../api/types'
import { cn, formatDateTime } from '../../lib/format'
import { Button } from '../ui/Button'
import { Spinner } from '../ui/Spinner'
import { Switch } from '../ui/Switch'
import { httpsModeOptionLabel } from './site-meta'

export interface HttpsModeFieldProps {
  value: SiteHttpsMode
  onChange: (mode: SiteHttpsMode) => void
  /** 当前将随表单提交的证书/私钥路径(上传成功后由本组件回填;已有 manual 站点为其原路径) */
  certPath: string
  keyPath: string
  onCertPathsChange: (certPath: string, keyPath: string) => void
  /** 已有 manual 站点的原证书路径(仅展示「当前证书」并可恢复;建站时不传) */
  currentCertPath?: string
  currentKeyPath?: string
  disabled?: boolean
  /** 父表单校验错误(如未上传就提交) */
  error?: string
}

interface PemSideProps {
  label: string
  fileLabel: string
  placeholder: string
  file: File | null
  pem: string
  disabled?: boolean
  onFileChange: (file: File | null) => void
  onPemChange: (pem: string) => void
}

/** 证书/私钥单侧输入:选文件或粘贴 PEM,二选一即可 */
function PemSide({ label, fileLabel, placeholder, file, pem, disabled, onFileChange, onPemChange }: PemSideProps) {
  const inputRef = useRef<HTMLInputElement>(null)
  return (
    <div className="min-w-0">
      <p className="lp-label">{label}</p>
      <div className="flex min-w-0 items-center gap-2">
        <button
          type="button"
          disabled={disabled}
          onClick={() => inputRef.current?.click()}
          className={cn(
            'inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg bg-raised px-3 text-xs font-medium text-slate-700 transition-colors',
            'hover:bg-raised-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
            'disabled:cursor-not-allowed disabled:text-slate-400',
          )}
        >
          <Upload className="size-3.5" aria-hidden />
          {fileLabel}
        </button>
        <span className="min-w-0 truncate text-xs text-slate-500" title={file?.name}>
          {file ? file.name : '未选择文件'}
        </span>
        <input
          ref={inputRef}
          type="file"
          className="hidden"
          aria-hidden="true"
          tabIndex={-1}
          disabled={disabled}
          onChange={(e) => {
            onFileChange(e.target.files?.[0] ?? null)
            e.target.value = ''
          }}
        />
      </div>
      <textarea
        className="lp-input mt-2 min-h-20 resize-y font-mono text-xs"
        rows={3}
        spellCheck={false}
        disabled={disabled}
        placeholder={placeholder}
        aria-label={`${label} PEM 内容`}
        value={pem}
        onChange={(e) => onPemChange(e.target.value)}
      />
    </div>
  )
}

export function HttpsModeField({
  value,
  onChange,
  certPath,
  keyPath,
  onCertPathsChange,
  currentCertPath,
  currentKeyPath,
  disabled,
  error,
}: HttpsModeFieldProps) {
  const [certFile, setCertFile] = useState<File | null>(null)
  const [keyFile, setKeyFile] = useState<File | null>(null)
  const [certPem, setCertPem] = useState('')
  const [keyPem, setKeyPem] = useState('')
  const [uploading, setUploading] = useState(false)
  const [uploadError, setUploadError] = useState<string | null>(null)
  const [uploaded, setUploaded] = useState<CertUploadResult | null>(null)

  // 切换到另一站点(已有证书路径变化)时清掉上一站点的上传输入与结果
  useEffect(() => {
    setCertFile(null)
    setKeyFile(null)
    setCertPem('')
    setKeyPem('')
    setUploadError(null)
    setUploaded(null)
  }, [currentCertPath, currentKeyPath])

  /** 输入内容一变,已上传/原有路径都不再代表当前内容:清空待提交路径,逼用户重新上传校验(可恢复当前证书) */
  const invalidatePaths = () => {
    setUploaded(null)
    setUploadError(null)
    if (certPath || keyPath) onCertPathsChange('', '')
  }

  const hasCertInput = certFile !== null || certPem.trim() !== ''
  const hasKeyInput = keyFile !== null || keyPem.trim() !== ''
  const canUpload = hasCertInput && hasKeyInput && !uploading && !disabled
  const hasCurrent = Boolean(currentCertPath && currentKeyPath)
  const usingCurrent = hasCurrent && certPath === currentCertPath && keyPath === currentKeyPath

  const upload = async () => {
    if (!canUpload) return
    setUploading(true)
    setUploadError(null)
    try {
      // 两侧都是文件走 multipart;任一侧粘贴(或混合)则读出文件文本统一走 JSON PEM
      const result =
        certFile && keyFile
          ? await api.uploadSiteCert({ certFile, keyFile })
          : await api.uploadSiteCert({
              certPem: certFile ? await certFile.text() : certPem,
              keyPem: keyFile ? await keyFile.text() : keyPem,
            })
      setUploaded(result)
      onCertPathsChange(result.certPath, result.keyPath)
    } catch (err) {
      setUploaded(null)
      onCertPathsChange('', '')
      setUploadError(err instanceof Error ? err.message : '证书上传失败,请重试')
    } finally {
      setUploading(false)
    }
  }

  const restoreCurrent = () => {
    setCertFile(null)
    setKeyFile(null)
    setCertPem('')
    setKeyPem('')
    setUploadError(null)
    setUploaded(null)
    onCertPathsChange(currentCertPath ?? '', currentKeyPath ?? '')
  }

  const switches: Array<{ mode: 'auto' | 'manual'; hint: string }> = [
    { mode: 'auto', hint: 'certbot 自动签发续期,需域名解析到本机;通配符不支持' },
    { mode: 'manual', hint: '上传证书与私钥文件,或粘贴 PEM 内容' },
  ]

  return (
    <div>
      <div className="flex items-center justify-between gap-3">
        <p className="lp-label">HTTPS</p>
        <span className="text-xs text-slate-400">当前:{httpsModeOptionLabel[value]}</span>
      </div>
      <div className="space-y-2">
        {switches.map(({ mode, hint }) => (
          <div
            key={mode}
            className={cn(
              'flex items-center justify-between gap-3 rounded-lg px-3 py-2.5 transition-colors',
              value === mode ? 'bg-blue-500/10' : 'bg-slate-50',
            )}
          >
            <div className="min-w-0">
              <p className={cn('text-sm font-medium', value === mode ? 'text-accent-ink-hi' : 'text-slate-700')}>
                {httpsModeOptionLabel[mode]}
              </p>
              <p className="mt-0.5 text-xs leading-snug text-slate-500">{hint}</p>
            </div>
            <Switch
              checked={value === mode}
              disabled={disabled}
              label={httpsModeOptionLabel[mode]}
              onChange={(checked) => onChange(checked ? mode : 'http')}
            />
          </div>
        ))}
      </div>

      {value === 'manual' ? (
        <div className="mt-3 space-y-3">
          {hasCurrent ? (
            <div className="rounded-lg bg-slate-50 px-3 py-2 text-xs text-slate-600">
              <p className="font-medium text-slate-700">当前证书</p>
              <p className="mt-0.5 break-all font-mono">证书:{currentCertPath}</p>
              <p className="mt-0.5 break-all font-mono">私钥:{currentKeyPath}</p>
              {!usingCurrent && !uploaded ? (
                <button
                  type="button"
                  disabled={disabled}
                  onClick={restoreCurrent}
                  className="mt-1.5 font-medium text-accent-ink transition-colors hover:text-accent-ink-hi focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400 disabled:cursor-not-allowed disabled:text-slate-400"
                >
                  恢复当前证书
                </button>
              ) : null}
            </div>
          ) : null}

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <PemSide
              label="证书(cert)"
              fileLabel="选择证书文件"
              placeholder={'或粘贴证书 PEM\n-----BEGIN CERTIFICATE-----'}
              file={certFile}
              pem={certPem}
              disabled={disabled}
              onFileChange={(file) => {
                setCertFile(file)
                invalidatePaths()
              }}
              onPemChange={(pem) => {
                setCertPem(pem)
                invalidatePaths()
              }}
            />
            <PemSide
              label="私钥(key)"
              fileLabel="选择私钥文件"
              placeholder={'或粘贴私钥 PEM\n-----BEGIN PRIVATE KEY-----'}
              file={keyFile}
              pem={keyPem}
              disabled={disabled}
              onFileChange={(file) => {
                setKeyFile(file)
                invalidatePaths()
              }}
              onPemChange={(pem) => {
                setKeyPem(pem)
                invalidatePaths()
              }}
            />
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <Button size="sm" variant="secondary" disabled={!canUpload} loading={uploading} onClick={() => void upload()}>
              <Upload className="size-3.5" aria-hidden />
              上传并校验
            </Button>
            <span className="text-xs text-slate-400">证书与私钥各选文件或粘贴其一即可,校验通过后随表单提交</span>
          </div>

          {uploading ? (
            <p className="flex items-center gap-2 text-xs text-slate-500">
              <Spinner className="size-3.5" />
              正在上传并校验证书…
            </p>
          ) : uploadError ? (
            <div role="alert" className="flex items-start gap-2 rounded-lg bg-red-500/10 px-3 py-2 text-xs text-danger-ink">
              <ShieldAlert className="mt-0.5 size-3.5 shrink-0" aria-hidden />
              <p className="min-w-0 break-all">上传失败:{uploadError}</p>
            </div>
          ) : uploaded ? (
            <div className="flex items-start gap-2 rounded-lg bg-blue-500/10 px-3 py-2 text-xs text-ok-ink">
              <Check className="mt-0.5 size-3.5 shrink-0" aria-hidden />
              <div className="min-w-0">
                <p className="font-medium">证书已上传并校验通过</p>
                <p className="mt-0.5 break-all">
                  域名:{uploaded.domains.length > 0 ? uploaded.domains.join('、') : '—'}
                </p>
                <p className="mt-0.5">到期时间:{formatDateTime(uploaded.expiresAt)}</p>
              </div>
            </div>
          ) : null}
          {error ? <p className="lp-error-text">{error}</p> : null}
        </div>
      ) : null}
    </div>
  )
}
