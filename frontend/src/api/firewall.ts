/**
 * 防火墙 API:契约见 docs/api/firewall.md(已冻结)。
 * mode 探测:ufw 优先,其次 iptables(none 为未安装);写接口在 none 模式下一律 400。
 */
import { apiRequest } from './client'

export type FirewallMode = 'ufw' | 'iptables' | 'none'

/** 归一化动作:allow/deny 可管理;other 为无法归一的 iptables 行,仅展示、不可删 */
export type FirewallRuleAction = 'allow' | 'deny' | 'other'

export type FirewallProto = 'tcp' | 'udp'

export interface FirewallRule {
  index: number
  /** 无法归一为单一端口(如端口段)时为 0 */
  port: number
  /** tcp / udp;无法确定时为空字符串 */
  proto: string
  action: FirewallRuleAction
  from: string
  comment: string
  /** 原始规则行(ufw numbered 行 / iptables -A 行) */
  spec: string
}

export interface FirewallStatus {
  mode: FirewallMode
  enabled: boolean
  rules: FirewallRule[]
  warning?: string
}

/** 添加/删除规则规格(DELETE 时 comment 忽略) */
export interface FirewallRuleSpec {
  action: 'allow' | 'deny'
  port: number
  proto: FirewallProto
  comment?: string
}

/** 查询键工厂(独立于 client.ts 的 qk,不改动既有文件) */
export const firewallQk = {
  status: ['firewall-status'] as const,
}

export const firewallApi = {
  status: () => apiRequest<FirewallStatus>('/firewall/status'),
  setEnabled: (enabled: boolean) =>
    apiRequest<null>('/firewall/enable', { method: 'POST', body: JSON.stringify({ enabled }) }),
  addRule: (spec: FirewallRuleSpec) =>
    apiRequest<null>('/firewall/rules', { method: 'POST', body: JSON.stringify(spec) }),
  deleteRule: (spec: FirewallRuleSpec) =>
    apiRequest<null>('/firewall/rules', { method: 'DELETE', body: JSON.stringify(spec) }),
}
