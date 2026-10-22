import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Monitor } from 'lucide-react'
import { useEffect, useState } from 'react'
import { cn } from '../../../lib/format'
import { pgApi, pgQk, type PgServer, type PgServerKind, type PgServerPayload } from '../../../api/database-pg'
import { Button } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/Field'
import { useToast } from '../../ui/Toast'
import { serverKindMeta } from '../meta'

/** remote = 添加/编辑远程服务器(docker | remote);local = 一键接入本机服务 */
export type PgServerDialogMode = 'remote' | 'local'

export interface PgServerDialogProps {
  open: boolean
  /** 编辑目标;null 表示新建 */
  server: PgServer | null
  /** 表单形态;编辑 local 记录时无论传什么均按 local 处理 */
  mode?: PgServerDialogMode
  onClose: () => void
}

interface PgServerFormState {
  name: string
  kind: PgServerKind
  containerName: string
  host: string
  port: string
  username: string
  password: string
  remark: string
}

const emptyForm: PgServerFormState = {
  name: '',
  kind: 'docker',
  containerName: '',
  host: '',
  port: '5432',
  username: 'postgres',
  password: '',
  remark: '',
}

/** 接入本机服务的预填表单(host/port/kind 锁定,仅需补密码) */
const localForm: PgServerFormState = {
  name: '本机 PostgreSQL',
  kind: 'local',
  containerName: '',
  host: '127.0.0.1',
  port: '5432',
  username: 'postgres',
  password: '',
  remark: '',
}

const KIND_OPTIONS: Array<{ key: PgServerKind; label: string; hint: string }> = [
  { key: 'docker', label: serverKindMeta.docker.label, hint: '填容器名,SQL 经 docker exec 执行' },
  { key: 'remote', label: serverKindMeta.remote.label, hint: '填主机与端口,需本机 psql 客户端' },
]

/** 添加/编辑/接入 PostgreSQL 服务器对话框 */
export function PgServerDialog({ open, server, mode = 'remote', onClose }: PgServerDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [form, setForm] = useState<PgServerFormState>(emptyForm)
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
        port: server.port > 0 ? String(server.port) : '5432',
        username: server.username,
        // 编辑时留空 = 保留旧密码
        password: '',
        remark: server.remark,
      })
    } else {
      setForm(mode === 'local' ? localForm : emptyForm)
    }
    setErrors({})
  }, [open, server, mode])

  const createMutation = useMutation({
    mutationFn: (payload: PgServerPayload) => pgApi.createServer(payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: pgQk.servers })
      // 接入成功用 toast 反馈;远程添加由列表刷新呈现
      if (mode === 'local' && !server) toast('本机 PostgreSQL 已接入', 'success')
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '添加失败,请重试', 'error'),
  })

  const updateMutation = useMutation({
    mutationFn: (payload: PgServerPayload) => {
      if (!server) throw new Error('未选择服务器')
      return pgApi.updateServer(server.id, payload)
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: pgQk.servers })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败,请重试', 'error'),
  })

  const validate = (): PgServerPayload | null => {
    const next: Record<string, string> = {}
    if (!form.name.trim()) next.name = '请输入名称'
    if (!isLocal) {
      if (form.kind === 'docker' && !form.containerName.trim()) next.containerName = 'docker 接入必须填写容器名'
      if (form.kind === 'remote') {
        if (!form.host.trim()) next.host = 'remote 接入必须填写主机地址'
        const port = Number(form.port.trim() || '5432')
        if (!Number.isInteger(port) || port < 1 || port > 65535) next.port = '端口须为 1-65535 的整数'
      }
    }
    if (!form.username.trim()) next.username = '请输入用户名'
    if (!server && !form.password) next.password = '请输入密码'
    setErrors(next)
    if (Object.keys(next).length > 0) return null

    // 本机接入:host/port 固定(编辑沿用记录端口),containerName 恒空
    if (isLocal) {
      return {
        name: form.name.trim(),
        kind: 'local',
        host: '127.0.0.1',
        port: server ? (server.port > 0 ? server.port : 5432) : 5432,
        containerName: '',
        username: form.username.trim(),
        password: form.password,
        remark: form.remark.trim(),
      }
    }

    return {
      name: form.name.trim(),
      kind: form.kind,
      host: form.kind === 'remote' ? form.host.trim() : '',
      port: form.kind === 'remote' ? Number(form.port.trim() || '5432') : 0,
      containerName: form.kind === 'docker' ? form.containerName.trim() : '',
      username: form.username.trim(),
      password: form.password,
      remark: form.remark.trim(),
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
      title={server ? `编辑服务器 · ${server.name}` : isLocal ? '接入本机 PostgreSQL' : '添加远程服务器'}
      description={
        isLocal
          ? '接入信息已按本机服务锁定,仅需填写访问密码;密码仅用于面板执行 SQL,不回传前端'
          : '接入 PostgreSQL,密码仅用于面板执行 SQL,不回传前端'
      }
      onClose={onClose}
      widthClassName="max-w-xl"
    >
      <div className="space-y-4">
        <TextField
          label="名称"
          name="pg-server-name"
          placeholder="如:本机 PostgreSQL"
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
                name="pg-server-container"
                placeholder="如:postgres16"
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
                  name="pg-server-host"
                  placeholder="如:192.168.1.10"
                  value={form.host}
                  error={errors.host}
                  spellCheck={false}
                  className="font-mono text-xs"
                  onChange={(e) => setForm((prev) => ({ ...prev, host: e.target.value }))}
                />
                <TextField
                  label="端口"
                  name="pg-server-port"
                  type="number"
                  min={1}
                  max={65535}
                  placeholder="5432"
                  value={form.port}
                  error={errors.port}
                  onChange={(e) => setForm((prev) => ({ ...prev, port: e.target.value }))}
                />
              </div>
            )}
          </>
        )}

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TextField
            label="用户名"
            name="pg-server-username"
            placeholder="postgres"
            value={form.username}
            error={errors.username}
            spellCheck={false}
            onChange={(e) => setForm((prev) => ({ ...prev, username: e.target.value }))}
          />
          <TextField
            label="密码"
            name="pg-server-password"
            type="password"
            placeholder={server ? '留空则不修改密码' : 'PostgreSQL 密码'}
            value={form.password}
            error={errors.password}
            autoComplete="new-password"
            onChange={(e) => setForm((prev) => ({ ...prev, password: e.target.value }))}
          />
        </div>

        <TextField
          label="备注"
          name="pg-server-remark"
          placeholder="可选,如:面板内置"
          value={form.remark}
          onChange={(e) => setForm((prev) => ({ ...prev, remark: e.target.value }))}
        />

        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button variant="primary" loading={submitting} onClick={submit}>
            {server ? '保存修改' : isLocal ? '接入' : '添加服务器'}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
