/**
 * 面板用户名校验(与后端一致):创建面板用户会同步创建同名系统用户(nologin),
 * 家目录 /home/<username>,故用户名须满足系统用户名格式并避开系统保留名。
 * `admin` 为面板默认管理员名,允许使用。
 */

/** 3-32 字符,小写字母或下划线开头,其余为小写字母/数字/下划线/连字符 */
export const USERNAME_PATTERN = /^[a-z_][a-z0-9_-]{2,31}$/

/** 系统保留名,禁止用作面板用户名(与后端黑名单一致) */
export const RESERVED_USERNAMES: ReadonlySet<string> = new Set([
  'root',
  'www-data',
  'nginx',
  'mysql',
  'postgres',
  'redis',
  'docker',
  'nobody',
  'daemon',
  'bin',
  'sys',
  'systemd-network',
  'systemd-resolve',
  'messagebus',
  'sshd',
  'ftp',
  'www',
  'git',
  'ubuntu',
  'debian',
  'centos',
  'sync',
  'games',
  'man',
  'lp',
  'mail',
  'news',
  'uucp',
  'proxy',
  'backup',
  'list',
  'irc',
  'gnats',
  'systemd-timesync',
  'nfsnobody',
  'polkitd',
  'usbmux',
  'avahi',
  'colord',
  'pulse',
  'gdm',
  'sddm',
  'lightdm',
])

/** 用户名输入框下方提示文案 */
export const USERNAME_HINT =
  '3-32 个字符,小写字母或下划线开头,只能含小写字母、数字、下划线和连字符;将同步创建系统用户,家目录 /home/<用户名>'

/** 校验用户名(传入已 trim 的值),合法返回 null,否则返回中文错误提示 */
export function validateUsername(name: string): string | null {
  if (name.length < 3 || name.length > 32) return '用户名需 3-32 个字符'
  if (!USERNAME_PATTERN.test(name)) {
    return '用户名须以小写字母或下划线开头,只能含小写字母、数字、下划线和连字符'
  }
  if (RESERVED_USERNAMES.has(name)) return '该用户名为系统保留名,不能使用'
  return null
}
