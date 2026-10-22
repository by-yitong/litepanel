/**
 * 文件管理器路径工具与条目图标元数据(纯函数,便于复用与测试)。
 */
import type { LucideIcon } from 'lucide-react'
import { File, FileArchive, FileCode, FileImage, FileJson, FileText, Folder } from 'lucide-react'

/** 目录 + 名称 → 绝对路径(容忍目录尾部斜杠) */
export function joinPath(dir: string, name: string): string {
  return `${dir.replace(/\/+$/, '')}/${name}`
}

/** 上一级目录;根目录保持 '/' */
export function parentOf(path: string): string {
  const clean = path.replace(/\/+$/, '')
  const idx = clean.lastIndexOf('/')
  return idx <= 0 ? '/' : clean.slice(0, idx)
}

/** 末段名称;根返回 '/' */
export function baseName(path: string): string {
  const clean = path.replace(/\/+$/, '')
  if (clean === '' || clean === '/') return '/'
  const idx = clean.lastIndexOf('/')
  return clean.slice(idx + 1)
}

/** 面包屑:各级累计路径;首项为根('/') */
export function breadcrumbs(path: string): Array<{ name: string; path: string }> {
  const parts = path.replace(/\/+$/, '').split('/').filter(Boolean)
  const items: Array<{ name: string; path: string }> = [{ name: '/', path: '/' }]
  let acc = ''
  for (const part of parts) {
    acc += `/${part}`
    items.push({ name: part, path: acc })
  }
  return items
}

/** 后端支持的解压格式:.tar.gz / .tgz / .zip(不区分大小写) */
const EXTRACTABLE_RE = /\.(tar\.gz|tgz|zip)$/i

export function isExtractable(name: string): boolean {
  return EXTRACTABLE_RE.test(name)
}

const ARCHIVE_ICON_RE = /\.(tar\.gz|tgz|tar|zip|gz|bz2|xz|7z|rar)$/i
const JSON_RE = /\.json5?c?$/i
const CODE_RE =
  /\.(ts|tsx|js|jsx|mjs|cjs|go|rs|py|php|rb|java|c|h|cpp|hpp|cs|swift|kt|sh|bash|zsh|bat|ps1|sql|css|scss|less|vue|svelte|html?|astro)$/i
const IMAGE_RE = /\.(png|jpe?g|gif|svg|webp|ico|bmp|avif)$/i
const TEXT_RE = /\.(txt|md|markdown|log|conf|config|ini|env|toml|ya?ml|xml|csv|gitignore|htaccess|service|lock)$/i

/** 按名称/类型选择行首图标(文件夹蓝、其余中性灰,克制不花哨) */
export function fileIcon(name: string, isDir: boolean): { Icon: LucideIcon; className: string } {
  if (isDir) return { Icon: Folder, className: 'text-accent-ink' }
  if (ARCHIVE_ICON_RE.test(name)) return { Icon: FileArchive, className: 'text-slate-500' }
  if (JSON_RE.test(name)) return { Icon: FileJson, className: 'text-slate-400' }
  if (CODE_RE.test(name)) return { Icon: FileCode, className: 'text-slate-400' }
  if (IMAGE_RE.test(name)) return { Icon: FileImage, className: 'text-slate-400' }
  if (TEXT_RE.test(name)) return { Icon: FileText, className: 'text-slate-400' }
  return { Icon: File, className: 'text-slate-400' }
}

/** 复制建议目标:/a/b.txt → /a/b-copy.txt;目录 → /a/dir-copy */
export function suggestCopyDest(path: string, isDir: boolean): string {
  const prefix = parentOf(path).replace(/\/+$/, '')
  const name = baseName(path)
  if (isDir) return `${prefix}/${name}-copy`
  const dot = name.lastIndexOf('.')
  if (dot <= 0) return `${prefix}/${name}-copy`
  return `${prefix}/${name.slice(0, dot)}-copy${name.slice(dot)}`
}

/** 压缩建议名:单个条目去掉归档后缀后加 .tar.gz;多个用 archive.tar.gz */
export function suggestCompressDest(cwd: string, names: string[]): string {
  const prefix = cwd.replace(/\/+$/, '')
  const stripped = names.length === 1 ? names[0].replace(/\.(tar\.gz|tgz|zip)$/i, '') : ''
  return `${prefix}/${stripped || 'archive'}.tar.gz`
}

/** 解压建议目录:压缩包所在目录 + 去后缀名称 */
export function suggestExtractDest(src: string): string {
  const prefix = parentOf(src).replace(/\/+$/, '')
  const name = baseName(src)
  const stripped = name.replace(/\.(tar\.gz|tgz|zip)$/i, '')
  return `${prefix}/${stripped || name}`
}

/** 合法八进制 mode:3 位(755)或补零 4 位(0755),与后端 chmod 的解析规则对齐 */
const OCTAL_MODE_RE = /^0?[0-7]{3}$/

export function isValidOctalMode(mode: string): boolean {
  return OCTAL_MODE_RE.test(mode)
}

/** 符号权限单字符 → 权限位:x 位的 s/t 记可执行,S/T 不记;其余字符按 0 计 */
const MODE_BIT: Readonly<Record<string, number>> = { r: 4, w: 2, x: 1, s: 1, t: 1 }

/**
 * 符号权限(drwxr-xr-x)→ 4 位八进制字符串(0755),作为「修改权限」对话框的预填值。
 * 类型位与特殊位(setuid/setgid/sticky)忽略,千位恒为 0;长度异常返回 '0000'。
 *
 * 用例(纯函数,项目暂无测试框架,以注释固化预期):
 *   symbolModeToOctal('drwxr-xr-x') === '0755'
 *   symbolModeToOctal('-rw-r--r--') === '0644'
 *   symbolModeToOctal('lrwxrwxrwx') === '0777'
 *   symbolModeToOctal('-rwsr-x--t') === '0751'  // s/t 记 x,特殊位丢弃
 *   symbolModeToOctal('-rwS------') === '0600'  // S 不记 x
 *   symbolModeToOctal('') === '0000'
 */
export function symbolModeToOctal(mode: string): string {
  if (mode.length !== 10) return '0000'
  let out = ''
  for (let group = 0; group < 3; group++) {
    const triad = mode.slice(1 + group * 3, 4 + group * 3)
    let digit = 0
    for (const ch of triad) digit += MODE_BIT[ch] ?? 0
    out += digit.toString()
  }
  return `0${out}`
}
