/**
 * PHP 管理弹窗各 tab 共用的小工具。
 */
import type { PHPFPMStatus } from '../../api/types'

/**
 * 保存 ini / fpm 配置后的统一提示(fpmInstance 为该 runtime 版本对应的实例):
 * - restarted = true:后端已重启该版本 php-fpm,立即生效;
 * - restarted = false 且该版本实例仍在运行:提示需手动重启后生效;
 * - 其余(实例未运行 / 状态未知)只报「已保存」。
 */
export function buildSaveToastMessage(
  restarted: boolean,
  fpmInstance: PHPFPMStatus | undefined,
): string {
  const parts = ['已保存']
  if (restarted) {
    parts.push('php-fpm 已重启')
  } else if (fpmInstance?.running === true) {
    parts.push('重启该版本 php-fpm 后生效')
  }
  return parts.join('·')
}
