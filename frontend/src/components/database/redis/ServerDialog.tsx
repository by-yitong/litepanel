import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Monitor } from 'lucide-react'
import { useEffect, useState } from 'react'
import { cn } from '../../../lib/format'
import {
  redisApi,
  redisQk,
  type RedisServer,
  type RedisServerKind,
  type RedisServerPayload,
} from '../../../api/database-redis'
import { Button } from '../../ui/Button'
import { Checkbox } from '../../ui/Checkbox'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/Field'
import { useToast } from '../../ui/Toast'
import { serverKindMeta } from '../meta'

/** remote = 添加/编辑远程实例(docker | remote);local = 一键接入本机服务 */
export type RedisServerDialogMode = 'remote' | 'local'

export interface RedisServerDialogProps {
  open: boolean
  /** 编辑目标;null 表示新建 */
  server: RedisServer | null
  /** 表单形态;编辑 local 记录时无论传什么均按 local 处理 */
  mode?: RedisServerDialogMode
  onClose: () => void
}

interface RedisServerFormState {
  name: string
  kind: RedisServerKind
  containerName: string
  host: string
  port: string
  password: string
  remark: string
  clearPassword: boolean
}

const emptyForm: RedisServerFormState = {
  name: '',
  kind: 'docker',
  containerName: '',
  host: '',
  port: '6379',
  password: '',
  remark: '',
  clearPassword: false,
}

/** 接入本机服务的预填表单(host/port/kind 锁定,无密码实例密码可留空) */
const localForm: RedisServerFormState = {
  name: '本机 Redis',
  kind: 'local',
  containerName: '',
  host: '127.0.0.1',
  port: '6379',
  password: '',
  remark: '',
  clearPassword: false,
}

const KIND_OPTIONS: Array<{ key: RedisServerKind; label: string; hint: string }> = [
  { key: 'docker', label: serverKindMeta.docker.label, hint: '填容器名,命令经 docker exec 执行' },
  { key: 'remote', label: serverKindMeta.remote.label, hint: '填主机与端口,需本机 redis-cli' },
]

/** 添加/编辑/接入 Redis 实例对话框(编辑时密码留空 = 保留;勾选清除 = 移除已保存密码) */
export function RedisServerDialog({ open, server, mode = 'remote', onClose }: RedisServerDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [form, setForm] = useState<RedisServerFormState>(emptyForm)
  const [errors, setErrors] = useState<Record<string, string>>({})

  /** 本机形态:接入(mode=local)或编辑 kind=local 记录(host/port/kind 锁定) */
  const isLocal = mode === 'local' || server?.kind === 'local'

  useEffect(() => {
    if (!open) return
    if (server) {
      setForm({
        name: server.name,
        kind: server.kind,
        containerName: server.containerName,
        host: server.host,
        port: server.port > 0 ? String(server.port) : '6379',
        // 编辑时留空 = 保留旧密码
        password: '',
        remark: server.remark,
        clearPassword: false,
      })
    } else {
      setForm(mode === 'local' ? localForm : emptyForm)
    }
    setErrors({})
  }, [open, server, mode])

  const createMutation = useMutation({
    mutationFn: (payload: RedisServerPayload) => redisApi.createServer(payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: redisQk.servers })
      // 接入成功用 toast 反馈;远程添加由列表刷新呈现
      if (mode === 'local' && !server) toast('本机 Redis 已接入', 'success')
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '添加失败,请重试', 'error'),
  })

  const updateMutation = useMutation({
    mutationFn: (payload: RedisServerPayload) => {
      if (!server) throw new Error('未选择实例')
      return redisApi.updateServer(server.id, payload)
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: redisQk.servers })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败,请重试', 'error'),
  })

  const validate = (): RedisServerPayload | null => {
    const next: Record<string, string> = {}
    if (!form.name.trim()) next.name = '请输入名称'
    if (!isLocal) {
      if (form.kind === 'docker' && !form.containerName.trim()) next.containerName = 'docker 接入必须填写容器名'
      if (form.kind === 'remote') {
        if (!form.host.trim()) next.host = 'remote 接入必须填写主机地址'
        const port = Number(form.port.trim() || '6379')
        if (!Number.isInteger(port) || port < 1 || port > 65535) next.port = '端口须为 1-65535 的整数'
      }
    }
    setErrors(next)
    if (Object.keys(next).length > 0) return null

    // 本机接入:host/port 固定(编辑沿用记录端口),containerName 恒空,无密码可留空
    if (isLocal) {
      return {
        name: form.name.trim(),
        kind: 'local',
        host: '127.0.0.1',
        port: server ? (server.port > 0 ? server.port : 6379) : 6379,
        containerName: '',
        password: form.password,
        remark: form.remark.trim(),
        clearPassword: server !== null && form.clearPassword,
      }
    }

    return {
      name: form.name.trim(),
      kind: form.kind,
      host: form.kind === 'remote' ? form.host.trim() : '',
      port: form.kind === 'remote' ? Number(form.port.trim() || '6379') : 0,
      containerName: form.kind === 'docker' ? form.containerName.trim() : '',
      password: form.password,
      remark: form.remark.trim(),
      clearPassword: server !== null && form.clearPassword,
    }
  }

  const submit = () => {
    const payload = validate()
    if (!payload) return
    if (server) {
      updateMutation.mutate(payload)
    } else {
      createMutation.mutate(payload)
    }
  }

  const submitting = createMutation.isPending || updateMutation.isPending

  return (
    <Dialog
      open={open}
      title={server ? `编辑实例 · ${server.name}` : isLocal ? '接入本机 Redis' : '添加远程实例'}
      description={
        isLocal
          ? '接入信息已按本机服务锁定,无密码实例密码可留空;密码仅用于面板执行命令,不回传前端'
          : '接入 Redis,密码仅用于面板执行命令,不回传前端'
      }
      onClose={onClose}
      widthClassName="max-w-xl"
    >
      <div className="space-y-4">
        <TextField
          label="名称"
          name="redis-server-name"
          placeholder="如:本机 Redis"
          value={form.name}
          error={errors.name}
          onChange={(e) => setForm((prev) => ({ ...prev, name: e.target.value }))}
        />

        {isLocal ? (
          <>
            {/* 本机接入:方式与接入点锁定展示(后端同样强制) */}
            <div>
              <p className="lp-label">接入方式</p>
              <div className="flex items-center gap-2 rounded-lg bg-slate-500/5 px-3 py-2.5">
                <Monitor className="size-4 shrink-0 text-slate-400" aria-hidden />
                <span className="text-sm font-medium text-slate-700">{serverKindMeta.local.label}</span>
                <span className="text-xs text-slate-400">已锁定,不可修改</span>
              </div>
            </div>
            <div>
              <p className="lp-label">接入点</p>
              <p className="rounded-lg bg-slate-500/5 px-3 py-2.5 font-mono text-xs text-slate-600">
                {form.host}:{form.port}
              </p>
            </div>
          </>
        ) : (
          <>
            {/* 接入方式 */}
            <div>
              <p className="lp-label">接入方式</p>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {KIND_OPTIONS.map(({ key, label, hint }) => (
                  <button
                    key={key}
                    type="button"
                    onClick={() => setForm((prev) => ({ ...prev, kind: key }))}
                    aria-pressed={form.kind === key}
                    className={cn(
                      'rounded-lg px-3 py-2.5 text-left transition-colors',
                      'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                      form.kind === key
                        ? ' bg-blue-500/15'
                        : 'hover:bg-slate-50',
                    )}
                  >
                    <span
                      className={cn(
                        'block text-sm font-medium',
                        form.kind === key ? 'text-accent-ink-hi' : 'text-slate-700',
                      )}
                    >
                      {label}
                    </span>
                    <span className="mt-0.5 block text-xs leading-snug text-slate-500">{hint}</span>
                  </button>
                ))}
              </div>
            </div>

            {form.kind === 'docker' ? (
              <TextField
                label="容器名"
                name="redis-server-container"
                placeholder="如:redis7"
                value={form.containerName}
                error={errors.containerName}
                spellCheck={false}
                className="font-mono text-xs"
                onChange={(e) => setForm((prev) => ({ ...prev, containerName: e.target.value }))}
              />
            ) : (
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-[1fr_140px]">
                <TextField
                  label="主机地址"
                  name="redis-server-host"
                  placeholder="如:192.168.1.10"
                  value={form.host}
                  error={errors.host}
                  spellCheck={false}
                  className="font-mono text-xs"
                  onChange={(e) => setForm((prev) => ({ ...prev, host: e.target.value }))}
                />
                <TextField
                  label="端口"
                  name="redis-server-port"
                  type="number"
                  min={1}
                  max={65535}
                  placeholder="6379"
                  value={form.port}
                  error={errors.port}
                  onChange={(e) => setForm((prev) => ({ ...prev, port: e.target.value }))}
                />
              </div>
            )}
          </>
        )}

        {server ? (
          <div className="space-y-2">
            <TextField
              label="密码"
              name="redis-server-password"
              type="password"
              placeholder="留空则保留已保存的密码"
              value={form.password}
              error={errors.password}
              autoComplete="new-password"
              onChange={(e) => setForm((prev) => ({ ...prev, password: e.target.value }))}
            />
            <label className="flex items-center gap-2 text-xs text-slate-600">
              <Checkbox
                checked={form.clearPassword}
                onChange={(v) => setForm((prev) => ({ ...prev, clearPassword: v }))}
              />
              清除已保存的密码(改用无密码连接)
            </label>
          </div>
        ) : (
          <TextField
            label="密码"
            name="redis-server-password"
            type="password"
            placeholder={isLocal ? 'Redis 密码' : 'Redis 密码(无密码实例可留空)'}
            hint={isLocal ? '无密码可留空' : undefined}
            value={form.password}
            error={errors.password}
            autoComplete="new-password"
            onChange={(e) => setForm((prev) => ({ ...prev, password: e.target.value }))}
          />
        )}

        <TextField
          label="备注"
          name="redis-server-remark"
          placeholder="可选,如:缓存实例"
          value={form.remark}
          onChange={(e) => setForm((prev) => ({ ...prev, remark: e.target.value }))}
        />

        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button variant="primary" loading={submitting} onClick={submit}>
            {server ? '保存修改' : isLocal ? '接入' : '添加实例'}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
