/** 登录设备名推导(供 login/setup/qr-login 的 deviceName 字段使用) */

/** 从 UA 简单推导浏览器 + 系统名,如 "Chrome · Windows";解析不出回退「网页端」 */
export function describeDevice(): string {
  if (typeof navigator === 'undefined') return '网页端'
  const ua = navigator.userAgent

  const browser = (() => {
    if (/Edg\//.test(ua)) return 'Edge'
    if (/OPR\//.test(ua)) return 'Opera'
    if (/Firefox\//.test(ua)) return 'Firefox'
    if (/Chrome\//.test(ua)) return 'Chrome'
    if (/Safari\//.test(ua)) return 'Safari'
    return ''
  })()

  const os = (() => {
    if (/Windows NT/.test(ua)) return 'Windows'
    if (/Android/.test(ua)) return 'Android'
    if (/iPhone|iPad|iPod/.test(ua)) return 'iOS'
    if (/Mac OS X/.test(ua)) return 'macOS'
    if (/Linux/.test(ua)) return 'Linux'
    return ''
  })()

  if (browser && os) return `${browser} · ${os}`
  if (browser) return browser
  if (os) return `${os} 网页端`
  return '网页端'
}
