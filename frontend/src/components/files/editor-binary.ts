/**
 * 编辑器打开前置守卫(纯函数):按扩展名拦截二进制文件,并定义文本编辑的体积阈值。
 * 后端契约(docs/api/files.md):/files/content 对「超过 2MB」或「二进制(非 UTF-8 / 含 NUL)」
 * 返回 400;这里在前端提前拦截,避免「先弹窗再吃 400」,后端错误态仍作为兜底保留在编辑器内。
 */

/** 可在线编辑的文本大小上限:后端对超过 2MB 的文件拒绝读取 */
export const MAX_TEXT_BYTES = 2 * 1024 * 1024

/** 超过该体积的文本关闭语法高亮(降低 CodeMirror 解析开销,状态栏显示「纯文本(大文件)」) */
export const HIGHLIGHT_MAX_BYTES = 512 * 1024

/** 已知二进制扩展名表(svg 属文本可在线编辑,不在表内;.tar.gz 命中 gz) */
const BINARY_EXTENSIONS: ReadonlySet<string> = new Set([
  // 图片
  'png', 'jpg', 'jpeg', 'gif', 'webp', 'ico', 'bmp', 'avif', 'heic',
  // 归档
  'zip', 'gz', 'tar', 'tgz', 'bz2', 'xz', '7z', 'rar', 'jar', 'war', 'iso', 'img', 'deb', 'rpm',
  // 可执行 / 目标文件
  'exe', 'dll', 'so', 'bin', 'dylib', 'o', 'a', 'pyc', 'class',
  // 音视频
  'mp4', 'mkv', 'mov', 'avi', 'webm', 'mp3', 'flac', 'wav', 'ogg', 'm4a',
  // 字体
  'woff', 'woff2', 'ttf', 'otf', 'eot',
  // 二进制文档
  'pdf', 'doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx',
  // 数据库
  'sqlite', 'sqlite3', 'db', 'db3',
])

/** 按扩展名判定是否按二进制拦截(无扩展名 / 点开头的隐藏文件视为文本) */
export function isProbablyBinary(name: string): boolean {
  const dot = name.lastIndexOf('.')
  if (dot === -1) return false
  return BINARY_EXTENSIONS.has(name.slice(dot + 1).toLowerCase())
}
