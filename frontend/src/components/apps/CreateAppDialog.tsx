import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import {
  api,
  normalizeEnvRows,
  normalizePortRows,
  normalizeVolumeRows,
  qk,
  type EnvRow,
  type PortRow,
  type VolumeRow,
} from '../../api/client'
import type { AppMode, CreateAppPayload, CreateAppResult } from '../../api/types'
import { cn } from '../../lib/format'
import { AddRowButton, EnvRows } from './EnvRows'
import { useTaskLog } from '../tasks/TaskLogContext'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { FieldGroupTitle, FormError, FormRow, SelectField, TextField } from '../ui/Field'
import { Select } from '../ui/Select'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/Toast'

export interface CreateAppDialogProps {
  open: boolean
  onClose: () => void
  onCreated: (result: CreateAppResult, mode: AppMode) => void
  /** v0.10.1:传入则锁定应用模式且不可切换(站点页「创建本地应用」锁 local,Docker 页锁 docker);不传行为不变 */
  lockType?: AppMode
}

const emptyForm = {
  name: '',
  description: '',
  image: '',
  command: '',
  workdir: '',
  runtimeId: '',
  /** v0.12:进程运行用户(local;'' = 以面板用户运行) */
  runUser: '',
  /** v0.12:环境变量文件绝对路径(local;'' = 未使用) */
  envFile: '',
}

export function CreateAppDialog({ open, onClose, onCreated, lockType }: CreateAppDialogProps) {
  const { openLog } = useTaskLog()
  const { toast } = useToast()
  const runtimesQuery = useQuery({ queryKey: qk.runtimes, queryFn: api.listRuntimes, enabled: open })

  const [mode, setMode] = useState<AppMode>('docker')
  const [form, setForm] = useState(emptyForm)
  const [ports, setPorts] = useState<PortRow[]>([])
  const [volumes, setVolumes] = useState<VolumeRow[]>([])
  const [env, setEnv] = useState<EnvRow[]>([])
  const [dockerAutoStart, setDockerAutoStart] = useState(false)
  const [localAutostart, setLocalAutostart] = useState(true)
  /** v0.11:local 应用使用虚拟环境(仅选中 python 运行环境时可用) */
  const [useVenv, setUseVenv] = useState(false)
  /** v0.12:local 应用守护进程(默认关) */
  const [localAutoRestart, setLocalAutoRestart] = useState(false)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (open) {
      // 有 lockType 时以锁定模式打开(如站点页锁 local)
      setMode(lockType ?? 'docker')
      setForm(emptyForm)
      setPorts([])
      setVolumes([])
      setEnv([])
      setDockerAutoStart(false)
      setLocalAutostart(true)
      setUseVenv(false)
      setLocalAutoRestart(false)
      setErrors({})
      setFormError(null)
    }
  }, [open, lockType])

  const setField = (key: keyof typeof emptyForm) => (value: string) =>
    setForm((prev) => ({ ...prev, [key]: value }))

  const validate = (): boolean => {
    const next: Record<string, string> = {}
    if (!form.name.trim()) next.name = '请输入应用名称'
    if (mode === 'docker' && !form.image.trim()) next.image = '请输入镜像'
    if (mode === 'local') {
      if (!form.command.trim()) next.command = '请输入启动命令'
      if (!form.workdir.trim()) next.workdir = '请输入工作目录'
      // v0.12:运行用户与环境变量文件(均为可选,填了才校验)
      if (form.runUser.trim().length > 64) next.runUser = '运行用户不能超过 64 字符'
      const envFile = form.envFile.trim()
      if (envFile) {
        if (!envFile.startsWith('/')) next.envFile = '环境变量文件需为绝对路径(以 / 开头)'
        else if (envFile.length > 512) next.envFile = '环境变量文件路径不能超过 512 字符'
      }
    }
    if (normalizePortRows(ports) === null) next.ports = '端口需为 1-65535 的整数'
    setErrors(next)
    return Object.keys(next).length === 0
  }

  const onSubmit = async () => {
    setFormError(null)
    if (!validate()) return
    setSubmitting(true)
    try {
      const envVars = normalizeEnvRows(env)
      let payload: CreateAppPayload
      if (mode === 'docker') {
        payload = {
          name: form.name.trim(),
          description: form.description.trim() || undefined,
          mode: 'docker',
          image: form.image.trim(),
          ports: normalizePortRows(ports) ?? [],
          volumes: normalizeVolumeRows(volumes),
          env: envVars,
          autoStart: dockerAutoStart,
        }
      } else {
        payload = {
          name: form.name.trim(),
          description: form.description.trim() || undefined,
          mode: 'local',
          command: form.command.trim(),
          workdir: form.workdir.trim(),
          runtimeId: form.runtimeId ? Number(form.runtimeId) : undefined,
          env: envVars,
          autostart: localAutostart,
          // v0.11:选中 Python 运行环境且开启虚拟环境时,后端在工作目录创建 .venv 并在其中运行
          useVenv: useVenv && pythonRuntimeSelected ? true : undefined,
          // v0.12:守护进程 / 运行用户 / 环境变量文件
          autoRestart: localAutoRestart,
          runUser: form.runUser.trim() || undefined,
          envFile: form.envFile.trim() || undefined,
        }
      }
      const result = await api.createApp(payload)
      onCreated(result, mode)
      onClose()
      if (mode === 'docker') {
        // Docker 创建走后台安装任务:短提示 + 自动弹出任务日志跟随进度
        toast(`应用「${result.app.name}」创建成功,安装任务已提交`, 'success')
        if (result.taskId != null) openLog(result.taskId)
      } else if (result.taskId != null) {
        // v0.11:local 创建含虚拟环境时走后台初始化任务,同样弹日志跟随
        toast('应用已创建,正在创建虚拟环境', 'success')
        openLog(result.taskId)
      }
      // 本地应用创建(无任务):弹窗关闭 + 列表刷新即反馈,不发成功 toast
    } catch (err) {
      setFormError(err instanceof Error ? err.message : '创建失败,请重试')
    } finally {
      setSubmitting(false)
    }
  }

  const readyRuntimes = (runtimesQuery.data ?? []).filter((r) => r.status === 'ready')
  // v0.11:当前选中的运行环境是否为 Python(venv 开关仅在此时显示)
  const pythonRuntimeSelected = readyRuntimes.find((r) => String(r.id) === form.runtimeId)?.name === 'python'

  /** 切换运行环境;切离 Python(含切回系统默认)时关闭 venv,避免提交无效组合 */
  const onLocalRuntimeChange = (value: string) => {
    setForm((prev) => ({ ...prev, runtimeId: value }))
    const selected = readyRuntimes.find((r) => String(r.id) === value)
    if (selected?.name !== 'python') setUseVenv(false)
  }

  return (
    <Dialog
      open={open}
      title="新建应用"
      description="Docker 应用通过镜像创建容器;本地应用由面板托管子进程"
      onClose={onClose}
      widthClassName="max-w-2xl"
    >
      <div className="space-y-4">
        {/* 模式切换(有 lockType 时锁定不可切换) */}
        <div className="grid grid-cols-2 gap-1 rounded-lg bg-slate-100 p-1" role="group" aria-label="应用模式">
          {(
            [
              { key: 'docker', label: 'Docker 应用' },
              { key: 'local', label: '本地应用' },
            ] as const
          ).map(({ key, label }) => (
            <button
              key={key}
              type="button"
              aria-pressed={mode === key}
              disabled={lockType !== undefined}
              onClick={() => setMode(key)}
              className={cn(
                'rounded-md px-3 py-1.5 text-sm font-medium transition-colors',
                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                mode === key
                  ? 'bg-blue-600 text-white shadow-xs disabled:cursor-not-allowed'
                  : 'text-slate-500 hover:text-slate-700 disabled:cursor-not-allowed disabled:opacity-60 disabled:hover:text-slate-500',
              )}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TextField
            label="名称"
            name="app-name"
            placeholder="如 my-nginx"
            value={form.name}
            error={errors.name}
            onChange={(e) => setField('name')(e.target.value)}
          />
          <TextField
            label="描述(可选)"
            name="app-description"
            placeholder="一句话说明用途"
            value={form.description}
            onChange={(e) => setField('description')(e.target.value)}
          />
        </div>

        {mode === 'docker' ? (
          <>
            <TextField
              label="镜像"
              name="app-image"
              placeholder="如 nginx:1.27"
              value={form.image}
              error={errors.image}
              onChange={(e) => setField('image')(e.target.value)}
            />
            <div>
              <FieldGroupTitle
                action={<AddRowButton label="添加端口" onClick={() => setPorts([...ports, { host: '', container: '', protocol: 'tcp' }])} />}
              >
                端口映射
              </FieldGroupTitle>
              {ports.length === 0 ? (
                <p className="rounded-lg px-3 py-2.5 text-xs text-slate-400">
                  暂无端口映射
                </p>
              ) : (
                <div className="space-y-2">
                  {ports.map((row, i) => (
                    <FormRow key={i} onRemove={() => setPorts(ports.filter((_, j) => j !== i))}>
                      <input
                        className="lp-input"
                        aria-label="宿主机端口"
                        inputMode="numeric"
                        placeholder="宿主机端口"
                        value={row.host}
                        onChange={(e) => setPorts(ports.map((r, j) => (j === i ? { ...r, host: e.target.value } : r)))}
                      />
                      <input
                        className="lp-input"
                        aria-label="容器端口"
                        inputMode="numeric"
                        placeholder="容器端口"
                        value={row.container}
                        onChange={(e) =>
                          setPorts(ports.map((r, j) => (j === i ? { ...r, container: e.target.value } : r)))
                        }
                      />
                      <Select
                        className="w-24 shrink-0"
                        ariaLabel="协议"
                        value={row.protocol}
                        onChange={(v) =>
                          setPorts(
                            ports.map((r, j) =>
                              j === i ? { ...r, protocol: v as PortRow['protocol'] } : r,
                            ),
                          )
                        }
                      >
                        <option value="tcp">tcp</option>
                        <option value="udp">udp</option>
                      </Select>
                    </FormRow>
                  ))}
                </div>
              )}
              {errors.ports ? <p className="lp-error-text">{errors.ports}</p> : null}
            </div>
            <div>
              <FieldGroupTitle
                action={<AddRowButton label="添加卷" onClick={() => setVolumes([...volumes, { host: '', container: '' }])} />}
              >
                卷挂载
              </FieldGroupTitle>
              {volumes.length === 0 ? (
                <p className="rounded-lg px-3 py-2.5 text-xs text-slate-400">
                  暂无卷挂载
                </p>
              ) : (
                <div className="space-y-2">
                  {volumes.map((row, i) => (
                    <FormRow key={i} onRemove={() => setVolumes(volumes.filter((_, j) => j !== i))}>
                      <input
                        className="lp-input"
                        aria-label="宿主机路径"
                        placeholder="宿主机路径,如 /opt/data"
                        value={row.host}
                        onChange={(e) => setVolumes(volumes.map((r, j) => (j === i ? { ...r, host: e.target.value } : r)))}
                      />
                      <input
                        className="lp-input"
                        aria-label="容器内路径"
                        placeholder="容器内路径,如 /data"
                        value={row.container}
                        onChange={(e) =>
                          setVolumes(volumes.map((r, j) => (j === i ? { ...r, container: e.target.value } : r)))
                        }
                      />
                    </FormRow>
                  ))}
                </div>
              )}
            </div>
            <EnvRows rows={env} onChange={setEnv} />
            <div className="flex items-center justify-between rounded-lg px-4 py-3">
              <div>
                <p className="text-sm font-medium text-slate-700">创建后自动启动</p>
                <p className="mt-0.5 text-xs text-slate-500">镜像拉取完成后自动启动容器</p>
              </div>
              <Switch checked={dockerAutoStart} onChange={setDockerAutoStart} label="创建后自动启动" />
            </div>
          </>
        ) : (
          <>
            <TextField
              label="启动命令"
              name="app-command"
              placeholder="如 npm run start"
              value={form.command}
              error={errors.command}
              onChange={(e) => setField('command')(e.target.value)}
            />
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <TextField
                label="工作目录"
                name="app-workdir"
                placeholder="如 /opt/my-app"
                value={form.workdir}
                error={errors.workdir}
                onChange={(e) => setField('workdir')(e.target.value)}
              />
              <SelectField
                label="运行环境(可选)"
                name="app-runtime"
                value={form.runtimeId}
                onChange={(e) => onLocalRuntimeChange(e.target.value)}
                hint={runtimesQuery.isPending ? '运行环境加载中…' : undefined}
              >
                <option value="">使用系统默认环境</option>
                {readyRuntimes.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name} {r.version}
                  </option>
                ))}
              </SelectField>
            </div>
            {pythonRuntimeSelected ? (
              <div className="flex items-center justify-between rounded-lg px-4 py-3">
                <div>
                  <p className="text-sm font-medium text-slate-700">使用虚拟环境 (.venv)</p>
                  <p className="mt-0.5 text-xs text-slate-500">在工作目录创建 .venv 并在其中运行,需选择 Python 运行环境</p>
                </div>
                <Switch checked={useVenv} onChange={setUseVenv} label="使用虚拟环境" />
              </div>
            ) : null}
            {/* v0.12:守护进程 / 运行用户 / 环境变量文件 */}
            <div className="flex items-center justify-between rounded-lg px-4 py-3">
              <div>
                <p className="text-sm font-medium text-slate-700">守护进程</p>
                <p className="mt-0.5 text-xs text-slate-500">进程异常退出 5 秒后自动拉起;连续快速失败会停止拉起</p>
              </div>
              <Switch checked={localAutoRestart} onChange={setLocalAutoRestart} label="守护进程" />
            </div>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <TextField
                label="运行用户(可选)"
                name="app-runuser"
                placeholder="如 www"
                value={form.runUser}
                error={errors.runUser}
                hint="留空以面板用户运行;需面板以 root 运行才生效"
                spellCheck={false}
                onChange={(e) => setField('runUser')(e.target.value)}
              />
              <TextField
                label="环境变量文件(可选)"
                name="app-envfile"
                placeholder="/opt/my-app/.env"
                value={form.envFile}
                error={errors.envFile}
                hint="绝对路径;内容为 KEY=VALUE,支持 # 注释,值可带引号"
                spellCheck={false}
                className="font-mono text-xs"
                onChange={(e) => setField('envFile')(e.target.value)}
              />
            </div>
            <EnvRows rows={env} onChange={setEnv} />
            <div className="flex items-center justify-between rounded-lg px-4 py-3">
              <div>
                <p className="text-sm font-medium text-slate-700">开机自启动</p>
                <p className="mt-0.5 text-xs text-slate-500">面板启动时自动拉起该应用</p>
              </div>
              <Switch checked={localAutostart} onChange={setLocalAutostart} label="开机自启动" />
            </div>
          </>
        )}

        <FormError message={formError} />

        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={submitting}>
            取消
          </Button>
          <Button variant="primary" onClick={() => void onSubmit()} loading={submitting}>
            创建应用
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
