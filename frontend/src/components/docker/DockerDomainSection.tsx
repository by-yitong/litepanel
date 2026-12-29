/**
 * Docker 应用配置里的「域名绑定」分区(编辑应用 / 新建应用共用,无独立绑定弹窗):
 * 域名 + 容器端口(默认取应用首个已映射宿主机端口)+ HTTPS 三态(复用站点弹窗
 * HttpsModeField,手动上传走 cert-upload)+ 站点监听端口(复用 SitePortFields)。
 * 绑定即 type=docker 站点记录(upstream=127.0.0.1:<端口>,upstreamAppId=应用 id);
 * 清空域名保存 = 删除该站点记录(解绑),应用与容器不受影响。
 * 保存顺序由宿主表单负责(先应用后域名),本文件只提供校验与站点保存函数,
 * 失败抛错给宿主明确报错,不吞错误。
 */
import { api } from '../../api/client'
import type { Site, SiteHttpsMode } from '../../api/types'
import { HttpsModeField } from '../sites/HttpsModeField'
import { parseSitePortText, SitePortFields, validateSitePortText } from '../sites/SitePortFields'
import { FieldGroupTitle, SelectField, TextField } from '../ui/Field'
import { Switch } from '../ui/Switch'
import { upstreamHost, upstreamPort } from './docker-domain'

export interface DockerDomainForm {
  /** 多行域名,空 = 不绑定/解绑 */
  domainsText: string
  /** 上游宿主机端口(字符串态) */
  port: string
  httpsMode: SiteHttpsMode
  certPath: string
  keyPath: string
  listenPort: string
  httpsPort: string
  enabled: boolean
}

export const emptyDockerDomainForm: DockerDomainForm = {
  domainsText: '',
  port: '',
  httpsMode: 'http',
  certPath: '',
  keyPath: '',
  listenPort: '',
  httpsPort: '',
  enabled: true,
}

/** 已有绑定 → 表单初值;无绑定时端口默认取应用首个映射宿主机端口 */
export function dockerDomainFormFromSite(
  site: Site | null,
  defaultPort: number | null,
): DockerDomainForm {
  if (!site) {
    return { ...emptyDockerDomainForm, port: defaultPort != null ? String(defaultPort) : '' }
  }
  const port = upstreamPort(site.upstream)
  return {
    domainsText: site.domains.join('\n'),
    port: port != null ? String(port) : defaultPort != null ? String(defaultPort) : '',
    httpsMode: site.httpsMode,
    certPath: site.certPath ?? '',
    keyPath: site.keyPath ?? '',
    listenPort: site.listenPort > 0 ? String(site.listenPort) : '',
    httpsPort: site.httpsPort > 0 ? String(site.httpsPort) : '',
    enabled: site.enabled,
  }
}

/** 多行文本 → 去重域名列表(与建站弹窗一致) */
export function parseDockerDomains(text: string): string[] {
  return Array.from(new Set(text.split('\n').map((line) => line.trim()).filter(Boolean)))
}

export type DockerDomainErrors = Partial<
  Record<'domains' | 'port' | 'https' | 'listenPort' | 'httpsPort' | 'nginx', string>
>

/**
 * 校验:域名为空视为不绑定/解绑,其余字段不校验;
 * nginxInstalled 为 false 且填了域名时拦截保存(站点创建必然失败,提前明说)。
 */
export function validateDockerDomainForm(
  form: DockerDomainForm,
  nginxInstalled: boolean | null,
): DockerDomainErrors {
  const errors: DockerDomainErrors = {}
  const domains = parseDockerDomains(form.domainsText)
  if (domains.length === 0) return errors
  if (domains.some((d) => /\s/.test(d))) errors.domains = '域名不能包含空格,请每行一个'
  const portNum = Number(form.port.trim())
  if (!form.port.trim()) errors.port = '请选择容器端口'
  else if (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535) {
    errors.port = '端口需为 1-65535 的整数'
  }
  if (form.httpsMode === 'manual' && (!form.certPath.trim() || !form.keyPath.trim())) {
    errors.https = '手动上传需先上传证书与私钥并校验通过'
  }
  const listenPortError = validateSitePortText(form.listenPort)
  if (listenPortError) errors.listenPort = listenPortError
  const httpsPortError = validateSitePortText(form.httpsPort)
  if (httpsPortError) errors.httpsPort = httpsPortError
  if (nginxInstalled === false) {
    errors.nginx = '尚未安装 Nginx,无法绑定域名;请先到站点页安装,或清空域名后保存'
  }
  return errors
}

/**
 * 把域名分区保存到站点记录:空域名删记录(解绑)、有记录更新、无记录创建。
 * 返回保存后的站点(解绑/未绑定为 null);失败抛原始错误,由宿主区分
 * 「应用已保存但域名失败」等部分成功状态明确报错。
 */
export async function saveDockerDomain(
  appId: number,
  existing: Site | null,
  form: DockerDomainForm,
): Promise<Site | null> {
  const domains = parseDockerDomains(form.domainsText)
  if (domains.length === 0) {
    if (existing) await api.deleteSite(existing.id)
    return null
  }
  const upstream = `${existing ? upstreamHost(existing.upstream) : '127.0.0.1'}:${form.port.trim()}`
  const certFields =
    form.httpsMode === 'manual'
      ? { certPath: form.certPath.trim(), keyPath: form.keyPath.trim() }
      : {}
  if (existing) {
    return api.updateSite(existing.id, {
      domains,
      upstream,
      upstreamAppId: appId,
      httpsMode: form.httpsMode,
      ...certFields,
      listenPort: parseSitePortText(form.listenPort),
      httpsPort: parseSitePortText(form.httpsPort),
      enabled: form.enabled,
    })
  }
  const listenPort = parseSitePortText(form.listenPort)
  const httpsPort = parseSitePortText(form.httpsPort)
  const result = await api.createSite({
    domains,
    type: 'docker',
    upstream,
    upstreamAppId: appId,
    httpsMode: form.httpsMode,
    ...certFields,
    ...(listenPort > 0 ? { listenPort } : {}),
    ...(httpsPort > 0 ? { httpsPort } : {}),
    remark: '',
  })
  return result.site
}

export interface DockerDomainPortOption {
  host: number
  container: number
}

export function DockerDomainSection({
  value,
  onChange,
  portOptions,
  existingSite,
  nginxInstalled,
  errors,
  disabled = false,
  extraBoundCount = 0,
}: {
  value: DockerDomainForm
  onChange: (next: DockerDomainForm) => void
  /** 应用当前端口映射(编辑/新建表单里的实时值) */
  portOptions: DockerDomainPortOption[]
  /** 当前管理的绑定记录(null = 未绑定) */
  existingSite: Site | null
  nginxInstalled: boolean | null
  errors: DockerDomainErrors
  disabled?: boolean
  /** 除此处管理外还有几个存量绑定(仅提示,不在此编辑) */
  extraBoundCount?: number
}) {
  const patch = (part: Partial<DockerDomainForm>) => onChange({ ...value, ...part })
  const hasDomains = parseDockerDomains(value.domainsText).length > 0
  const selectedPort = Number(value.port.trim())
  const showCurrentPortOption =
    value.port.trim() !== '' && !portOptions.some((option) => option.host === selectedPort)

  return (
    <div className="space-y-4">
      <FieldGroupTitle>域名绑定</FieldGroupTitle>
      <div>
        <label htmlFor="docker-domain-names" className="lp-label">
          域名
        </label>
        <textarea
          id="docker-domain-names"
          className="lp-input min-h-20 resize-y"
          rows={2}
          spellCheck={false}
          disabled={disabled}
          placeholder={'每行一个域名,首行为主域名\n如:app.example.com'}
          value={value.domainsText}
          onChange={(e) => patch({ domainsText: e.target.value })}
        />
        {errors.domains ? (
          <p className="lp-error-text">{errors.domains}</p>
        ) : (
          <p className="mt-1.5 text-xs text-slate-400">
            {existingSite ? '清空域名保存即解绑,应用与容器不受影响' : '留空不绑定域名'}
            {extraBoundCount > 0 ? `;另有 ${extraBoundCount} 个绑定域名,此处管理第一个` : ''}
          </p>
        )}
        {errors.nginx ? <p className="lp-error-text">{errors.nginx}</p> : null}
        {nginxInstalled === false && !hasDomains ? (
          <p className="mt-1.5 text-xs text-slate-400">尚未安装 Nginx,绑定域名前请先到站点页安装</p>
        ) : null}
      </div>

      {hasDomains ? (
        <>
          {portOptions.length > 0 || showCurrentPortOption ? (
            <SelectField
              label="容器端口"
              name="docker-domain-port"
              value={value.port}
              error={errors.port}
              disabled={disabled}
              hint={
                showCurrentPortOption
                  ? `当前端口 ${value.port} 不在应用端口映射中,域名将反代到 127.0.0.1:${value.port}`
                  : `域名将反代到 127.0.0.1:${value.port || '<端口>'}`
              }
              onChange={(e) => patch({ port: e.target.value })}
            >
              {value.port === '' ? <option value="">请选择端口</option> : null}
              {portOptions.map((option) => (
                <option key={option.host} value={option.host}>
                  {option.host} → 容器 {option.container}
                </option>
              ))}
              {showCurrentPortOption ? <option value={value.port}>{value.port}(当前)</option> : null}
            </SelectField>
          ) : (
            <TextField
              label="容器端口"
              name="docker-domain-port"
              inputMode="numeric"
              placeholder="如 8080"
              value={value.port}
              error={errors.port}
              disabled={disabled}
              hint={`应用无端口映射时填写容器在宿主机上监听的端口,域名将反代到 127.0.0.1:${value.port.trim() || '<端口>'}`}
              className="font-mono text-xs"
              onChange={(e) => patch({ port: e.target.value })}
            />
          )}

          <HttpsModeField
            value={value.httpsMode}
            onChange={(mode) => patch({ httpsMode: mode })}
            certPath={value.certPath}
            keyPath={value.keyPath}
            onCertPathsChange={(certPath, keyPath) => patch({ certPath, keyPath })}
            currentCertPath={existingSite?.httpsMode === 'manual' ? existingSite.certPath : undefined}
            currentKeyPath={existingSite?.httpsMode === 'manual' ? existingSite.keyPath : undefined}
            disabled={disabled}
            error={errors.https}
          />

          <SitePortFields
            listenPort={value.listenPort}
            httpsPort={value.httpsPort}
            listenPortError={errors.listenPort}
            httpsPortError={errors.httpsPort}
            disabled={disabled}
            onChange={(field, fieldValue) => patch({ [field]: fieldValue })}
          />

          {existingSite ? (
            <div className="flex items-center justify-between gap-3">
              <span className="text-sm text-slate-700">启用</span>
              <Switch
                checked={value.enabled}
                onChange={(enabled) => patch({ enabled })}
                disabled={disabled}
                label="启用该域名绑定"
              />
            </div>
          ) : null}
        </>
      ) : null}
    </div>
  )
}
