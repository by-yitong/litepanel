import type { BadgeTone } from '../components/ui/Badge'
import type { AppMode, AppStatus, RuntimeStatus, TaskStatus, TaskType } from '../api/types'

export interface StatusMeta {
  label: string
  tone: BadgeTone
}

const appStatusMap: Record<AppStatus, StatusMeta> = {
  installing: { label: '安装中', tone: 'blue' },
  running: { label: '运行中', tone: 'blue' },
  stopped: { label: '已停止', tone: 'slate' },
  uninstalling: { label: '卸载中', tone: 'blue' },
  error: { label: '异常', tone: 'red' },
  unknown: { label: '未知', tone: 'slate' },
}

export function appStatusMeta(status: AppStatus): StatusMeta {
  return appStatusMap[status] ?? appStatusMap.unknown
}

const runtimeStatusMap: Record<RuntimeStatus, StatusMeta> = {
  installing: { label: '安装中', tone: 'blue' },
  ready: { label: '可用', tone: 'blue' },
  error: { label: '异常', tone: 'red' },
  uninstalling: { label: '卸载中', tone: 'blue' },
}

export function runtimeStatusMeta(status: RuntimeStatus): StatusMeta {
  return runtimeStatusMap[status] ?? { label: '未知', tone: 'slate' }
}

const taskStatusMap: Record<TaskStatus, StatusMeta> = {
  pending: { label: '等待中', tone: 'slate' },
  queued: { label: '排队中', tone: 'slate' },
  running: { label: '运行中', tone: 'blue' },
  success: { label: '已完成', tone: 'blue' },
  failed: { label: '失败', tone: 'red' },
  canceled: { label: '已取消', tone: 'slate' },
}

export function taskStatusMeta(status: TaskStatus): StatusMeta {
  return taskStatusMap[status] ?? { label: '未知', tone: 'slate' }
}

const taskTypeMap: Record<TaskType, string> = {
  app_install: '应用安装',
  app_uninstall: '应用卸载',
  runtime_install: '运行环境安装',
  runtime_uninstall: '运行环境卸载',
  dependency: '依赖安装',
  component_install: '组件安装',
  cron: '计划任务',
  sysapp_install: '系统软件安装',
  sysapp_uninstall: '系统软件卸载',
  php_ext_install: '安装 PHP 扩展',
  php_ext_uninstall: '卸载 PHP 扩展',
  'image.pull': '拉取镜像',
  'compose.op': '容器编排',
  project_init: '初始化项目环境',
}

export function taskTypeLabel(type: string): string {
  return taskTypeMap[type as TaskType] ?? type
}

const modeMap: Record<AppMode, StatusMeta> = {
  docker: { label: 'Docker', tone: 'blue' },
  local: { label: '本地', tone: 'cyan' },
}

export function appModeMeta(mode: AppMode): StatusMeta {
  return modeMap[mode] ?? { label: mode, tone: 'slate' }
}

/** 容器 state → 徽章色(常见 docker state) */
export function containerStateMeta(state: string): StatusMeta {
  const s = state.toLowerCase()
  if (s === 'running') return { label: '运行中', tone: 'blue' }
  if (s === 'paused') return { label: '已暂停', tone: 'slate' }
  if (s === 'restarting') return { label: '重启中', tone: 'blue' }
  if (s === 'created') return { label: '已创建', tone: 'blue' }
  if (s === 'exited' || s === 'dead') return { label: '已停止', tone: 'slate' }
  return { label: state || '未知', tone: 'slate' }
}

/** 容器 id 短格式 */
export function shortContainerId(id: string): string {
  return id.length > 12 ? id.slice(0, 12) : id
}

/** 共享权限 → 徽章元数据(v0.7;'view' 恒有,未知权限回退 slate) */
const sharePermMap: Record<string, StatusMeta> = {
  view: { label: '查看', tone: 'slate' },
  manage: { label: '修改', tone: 'blue' },
  delete: { label: '卸载', tone: 'red' },
}

export function sharePermMeta(perm: string): StatusMeta {
  return sharePermMap[perm] ?? { label: perm, tone: 'slate' }
}

/** 操作日志 action(<模块>.<动作>)→ 人读标签;未命中返回原文 */
const auditActionMap: Record<string, string> = {
  'app.create': '应用·创建',
  'app.update': '应用·更新',
  'app.delete': '应用·删除',
  'app.start': '应用·启动',
  'app.stop': '应用·停止',
  'app.restart': '应用·重启',
  'site.create': '站点·创建',
  'site.update': '站点·更新',
  'site.delete': '站点·删除',
  'site.enable': '站点·启用',
  'site.disable': '站点·停用',
  'runtime.install': '运行环境·安装',
  'runtime.uninstall': '运行环境·卸载',
  'runtime.default': '运行环境·配置到命令行',
  'runtime.unlink': '运行环境·取消配置',
  'runtime.dependencies': '运行环境·依赖',
  'container.start': '容器·启动',
  'container.stop': '容器·停止',
  'container.restart': '容器·重启',
  'container.remove': '容器·删除',
  'nginx.install': 'Nginx·安装',
  'nginx.start': 'Nginx·启动',
  'nginx.stop': 'Nginx·停止',
  'nginx.restart': 'Nginx·重启',
  'phpfpm.start': 'PHP-FPM·启动',
  'phpfpm.stop': 'PHP-FPM·停止',
  'phpfpm.restart': 'PHP-FPM·重启',
  'user.create': '用户·创建',
  'user.update': '用户·更新',
  'user.delete': '用户·删除',
  'auth.password': '账号·修改密码',
}

export function auditActionLabel(action: string): string {
  return auditActionMap[action] ?? action
}

/** WAF 事件类别(冻结映射);未知类别回退原文 */
const wafCategoryMap: Record<string, string> = {
  sqli: 'SQL注入',
  xss: 'XSS攻击',
  rce: '远程代码执行',
  lfi: '本地文件包含',
  rfi: '远程文件包含',
  protocol: '协议异常',
  scanner: '恶意扫描',
  other: '其他',
}

export function wafCategoryLabel(category: string): string {
  return wafCategoryMap[category] ?? category
}

/** WAF 模式选项(全局设置与站点级面板共用;detection 推荐上线初期) */
export interface WafModeOption {
  key: 'detection' | 'blocking'
  label: string
  hint: string
}

export const WAF_MODE_OPTIONS: readonly WafModeOption[] = [
  { key: 'detection', label: '仅检测', hint: '只记录事件,不拦截请求' },
  { key: 'blocking', label: '直接拦截', hint: '命中规则立即拦截请求并返回 403' },
]

export function wafModeLabel(mode: string): string {
  return WAF_MODE_OPTIONS.find((option) => option.key === mode)?.label ?? mode
}

/** WAF 事件动作 → 徽章元数据 */
export function wafActionMeta(action: string): StatusMeta {
  if (action === 'blocked') return { label: '已拦截', tone: 'red' }
  if (action === 'detected') return { label: '仅检测', tone: 'slate' }
  return { label: action || '未知', tone: 'slate' }
}

/** 站点防护表模式徽章:开启时按模式着色(拦截红调/检测蓝调),未开启中性 */
export function wafSiteModeMeta(waf: { enabled: boolean; mode: string } | null | undefined): StatusMeta {
  if (!waf?.enabled) return { label: '未开启', tone: 'slate' }
  if (waf.mode === 'blocking') return { label: '拦截中', tone: 'red' }
  return { label: '检测中', tone: 'blue' }
}
