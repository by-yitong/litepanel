/**
 * 复制文本到剪贴板:优先 Clipboard API(仅 HTTPS/localhost 安全上下文可用),
 * HTTP 访问时回退 execCommand 离屏 textarea;两者都失败抛错,由调用方提示手动复制。
 */
export async function copyText(text: string): Promise<void> {
  if (window.isSecureContext && navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text)
      return
    } catch {
      // 权限拒绝等场景落到回退方案
    }
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  ta.style.position = 'fixed'
  ta.style.top = '0'
  ta.style.left = '-9999px'
  document.body.appendChild(ta)
  ta.focus()
  ta.select()
  ta.setSelectionRange(0, text.length)
  let copied = false
  try {
    copied = document.execCommand('copy')
  } catch {
    copied = false
  }
  document.body.removeChild(ta)
  if (!copied) throw new Error('copy failed')
}
