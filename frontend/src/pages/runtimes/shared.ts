/**
 * PHP 管理弹窗各 tab 共用的小工具。
 */
import type { PHPFPMStatus } from '../../api/types'

/**
 * 保存 ini / fpm 配置后的统一提示:
 * - restarted = true:后端已重启 php-fpm,立即生效;
 * - restarted = false 且 fpm 正运行的是其他版本:提示需重启 fpm 才对该版本生效;
 * - 其余(未运行 fpm / 即当前版本)只报「已保存」。
 */
export function buildSaveToastMessage(
  restarted: boolean,
  fpmStatus: PHPFPMStatus | undefined,
  runtimeVersion: string,
): string {
  const parts = ['已保存']
  if (restarted) {
    parts.push('php-fpm 已重启')
  } else if (
    fpmStatus?.running === true &&
    fpmStatus.version &&
    fpmStatus.version !== runtimeVersion
  ) {
    parts.push('该版本非 fpm 运行版本,重启 fpm 后生效')
  }
  return parts.join('·')
}
