import { TextField } from '../ui/Field'

/** 站点自定义端口输入校验:空或 0 = 全局默认端口;非 0 须为 1-65535 整数。合法返回 null。 */
export function validateSitePortText(text: string): string | null {
  const value = text.trim()
  if (!value) return null
  if (!/^\d+$/.test(value)) return '端口须为 1-65535 的整数,留空使用默认端口'
  const port = Number(value)
  if (port > 65535) return '端口须为 1-65535 的整数,留空使用默认端口'
  return null
}

/** 端口输入文本 → 提交值(空/0 = 全局默认端口)。调用前须先过 validateSitePortText。 */
export function parseSitePortText(text: string): number {
  const value = text.trim()
  return value ? Number(value) : 0
}

export interface SitePortFieldsProps {
  listenPort: string
  httpsPort: string
  listenPortError?: string
  httpsPortError?: string
  disabled?: boolean
  onChange: (field: 'listenPort' | 'httpsPort', value: string) => void
}

/**
 * 站点监听端口 / HTTPS 端口(新建弹窗与域名管理页共用)。
 * 标签带「站点」以区别于项目类型站点的程序端口;留空 = 默认 80/443。
 */
export function SitePortFields({
  listenPort,
  httpsPort,
  listenPortError,
  httpsPortError,
  disabled,
  onChange,
}: SitePortFieldsProps) {
  return (
    <div>
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <TextField
          label="站点监听端口"
          name="site-listen-port"
          inputMode="numeric"
          autoComplete="off"
          placeholder="默认 80"
          value={listenPort}
          error={listenPortError}
          disabled={disabled}
          onChange={(e) => onChange('listenPort', e.target.value)}
        />
        <TextField
          label="HTTPS 端口"
          name="site-https-port"
          inputMode="numeric"
          autoComplete="off"
          placeholder="默认 443"
          value={httpsPort}
          error={httpsPortError}
          disabled={disabled}
          onChange={(e) => onChange('httpsPort', e.target.value)}
        />
      </div>
      <p className="mt-1.5 text-xs text-slate-400">
        留空使用默认端口;改非默认端口后需在防火墙与云安全组放行,CDN 回源端口同步修改
      </p>
    </div>
  )
}
