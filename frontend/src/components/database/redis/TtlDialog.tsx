import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { redisApi, redisQk } from '../../../api/database-redis'
import { Button } from '../../ui/Button'
import { Checkbox } from '../../ui/Checkbox'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/Field'
import { useToast } from '../../ui/Toast'

export interface RedisTtlDialogProps {
  open: boolean
  serverId: number
  name: string
  /** 当前 TTL,预填到输入框;-1 = 永久 */
  currentTtl: number
  onClose: () => void
}

/** 修改 TTL 对话框:输入秒数或勾选「永久」(契约 ttlSeconds = -1) */
export function RedisTtlDialog({ open, serverId, name, currentTtl, onClose }: RedisTtlDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [ttlInput, setTtlInput] = useState('')
  const [forever, setForever] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    setForever(currentTtl < 0)
    setTtlInput(currentTtl > 0 ? String(currentTtl) : '')
    setError(null)
  }, [open, currentTtl])

  const ttlMutation = useMutation({
    mutationFn: (ttlSeconds: number) => redisApi.setKeyTtl(serverId, { name, ttlSeconds }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: redisQk.keysAll(serverId) })
      void queryClient.invalidateQueries({ queryKey: redisQk.key(serverId, name) })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '修改失败,请重试', 'error'),
  })

  const submit = () => {
    if (forever) {
      ttlMutation.mutate(-1)
      return
    }
    const ttl = Number(ttlInput.trim())
    if (!Number.isInteger(ttl) || ttl < 1) {
      setError('请输入不小于 1 的整数秒数,或勾选「永久」')
      return
    }
    setError(null)
    ttlMutation.mutate(ttl)
  }

  return (
    <Dialog
      open={open}
      title={`修改 TTL · ${name}`}
      onClose={onClose}
    >
      <div className="space-y-4">
        <TextField
          label="有效期(秒)"
          name="redis-key-ttl"
          type="number"
          min={1}
          placeholder="如:3600"
          value={forever ? '' : ttlInput}
          error={error ?? undefined}
          disabled={forever}
          onChange={(e) => setTtlInput(e.target.value)}
        />
        <label className="flex items-center gap-2 text-xs text-slate-600">
          <Checkbox checked={forever} onChange={setForever} />
          永久有效(清除过期时间)
        </label>
        <div className="flex justify-end gap-2 pt-2">
          <Button variant="secondary" onClick={onClose} disabled={ttlMutation.isPending}>
            取消
          </Button>
          <Button variant="primary" loading={ttlMutation.isPending} onClick={submit}>
            确认修改
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
