import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useState } from 'react'
import {
  firewallApi,
  firewallQk,
  type FirewallMode,
  type FirewallProto,
  type FirewallRuleSpec,
} from '../../api/firewall'
import { cn } from '../../lib/format'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { FormError, TextField } from '../ui/Field'
import { useToast } from '../ui/Toast'

export interface AddFirewallRuleDialogProps {
  open: boolean
  /** 当前防火墙模式,决定备注提示文案 */
  mode: FirewallMode
  onClose: () => void
}

interface SegmentOption<T extends string> {
  value: T
  label: string
  /** 选中态文字色(默认 blue;拒绝用 red) */
  selectedClass?: string
}

const actionOptions: readonly SegmentOption<'allow' | 'deny'>[] = [
  { value: 'allow', label: '允许' },
  { value: 'deny', label: '拒绝', selectedClass: 'text-danger-ink' },
]

const protoOptions: readonly SegmentOption<FirewallProto>[] = [
  { value: 'tcp', label: 'TCP' },
  { value: 'udp', label: 'UDP' },
]

/** 双格分段选择器(样式沿用 CreateAppDialog 的模式切换) */
function SegmentedControl<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: T
  options: readonly SegmentOption<T>[]
  onChange: (value: T) => void
}) {
  return (
    <div className="grid grid-cols-2 gap-1 rounded-lg bg-slate-100 p-1" role="group" aria-label={label}>
      {options.map((option) => {
        const selected = option.value === value
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={selected}
            onClick={() => onChange(option.value)}
            className={cn(
              'rounded-md px-3 py-1.5 text-sm font-medium transition-colors',
              'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
              selected
                ? cn('bg-blue-600 text-white shadow-xs', option.selectedClass ?? 'text-white')
                : 'text-slate-500 hover:text-slate-700',
            )}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}

/** 添加防火墙规则对话框:动作/协议分段单选 + 端口校验(1-65535)+ 可选备注 */
export function AddFirewallRuleDialog({ open, mode, onClose }: AddFirewallRuleDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [action, setAction] = useState<FirewallRuleSpec['action']>('allow')
  const [proto, setProto] = useState<FirewallProto>('tcp')
  const [port, setPort] = useState('')
  const [comment, setComment] = useState('')
  const [portError, setPortError] = useState<string | null>(null)
  const [formError, setFormError] = useState<string | null>(null)

  useEffect(() => {
    if (open) {
      setAction('allow')
      setProto('tcp')
      setPort('')
      setComment('')
      setPortError(null)
      setFormError(null)
    }
  }, [open])

  const addMutation = useMutation({
    mutationFn: firewallApi.addRule,
    onSuccess: () => {
      // 静默成功:弹窗关闭 + 列表刷新即反馈
      void queryClient.invalidateQueries({ queryKey: firewallQk.status })
      onClose()
    },
    onError: (err) => {
      const message = err instanceof Error ? err.message : '添加规则失败,请重试'
      setFormError(message)
      toast(message, 'error')
    },
  })

  const handleSubmit = useCallback(() => {
    setFormError(null)
    const trimmed = port.trim()
    // 只接受纯数字,拒绝 "1e3"/"0x10" 之类的 Number() 可解析形态
    if (!/^\d+$/.test(trimmed) || Number(trimmed) < 1 || Number(trimmed) > 65535) {
      setPortError('端口需为 1-65535 的整数')
      return
    }
    setPortError(null)
    addMutation.mutate({ action, port: Number(trimmed), proto, comment: comment.trim() })
  }, [action, proto, port, comment, addMutation.mutate])

  const commentHint =
    mode === 'ufw' ? '写入 ufw 规则注释,便于识别用途' : 'iptables 模式不写入备注,可留空'

  return (
    <Dialog
      open={open}
      title="添加防火墙规则"
      description="放行或拒绝指定端口的入站流量"
      onClose={onClose}
      widthClassName="max-w-md"
    >
      <div className="space-y-4">
        <div>
          <span className="lp-label">动作</span>
          <SegmentedControl label="规则动作" value={action} options={actionOptions} onChange={setAction} />
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TextField
            label="端口"
            name="firewall-port"
            inputMode="numeric"
            autoComplete="off"
            placeholder="如 22"
            value={port}
            error={portError ?? undefined}
            hint="1-65535 的整数"
            onChange={(e) => setPort(e.target.value)}
          />
          <div>
            <span className="lp-label">协议</span>
            <SegmentedControl label="规则协议" value={proto} options={protoOptions} onChange={setProto} />
          </div>
        </div>

        <TextField
          label="备注(可选)"
          name="firewall-comment"
          placeholder="如 SSH"
          value={comment}
          hint={commentHint}
          onChange={(e) => setComment(e.target.value)}
        />

        <FormError message={formError} />

        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={addMutation.isPending}>
            取消
          </Button>
          <Button variant="primary" onClick={handleSubmit} loading={addMutation.isPending}>
            添加规则
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
