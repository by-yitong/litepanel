/** TTL 展示:-1 = 永久;短 TTL 精确到秒,长的按天/小时/分 */
export function formatTtl(ttlSeconds: number): string {
  if (!Number.isFinite(ttlSeconds) || ttlSeconds < 0) return '永久'
  if (ttlSeconds < 60) return `${Math.round(ttlSeconds)} 秒`
  const days = Math.floor(ttlSeconds / 86400)
  const hours = Math.floor((ttlSeconds % 86400) / 3600)
  const minutes = Math.floor((ttlSeconds % 3600) / 60)
  const parts: string[] = []
  if (days > 0) parts.push(`${days} 天`)
  if (hours > 0) parts.push(`${hours} 小时`)
  if (minutes > 0 && days === 0) parts.push(`${minutes} 分钟`)
  return parts.join(' ') || '不到 1 分钟'
}
