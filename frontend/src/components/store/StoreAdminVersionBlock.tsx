import { Plus, Trash2 } from 'lucide-react'
import { memo } from 'react'
import type { PortRow, VolumeRow } from '../../api/client'
import { Button, IconButton } from '../ui/Button'
import { FieldGroupTitle, TextField } from '../ui/Field'
import { Select } from '../ui/Select'
import { Switch } from '../ui/Switch'

/** 环境变量定义编辑行(对应契约 env 元素,default 为可空字符串) */
export interface AdminEnvDefRow {
  name: string
  label: string
  required: boolean
  generate: boolean
  default: string
}

/** 版本编辑块模型:端口/挂载复用 client.ts 的字符串输入行,提交时归一化 */
export interface AdminVersionRow {
  version: string
  image: string
  command: string
  ports: PortRow[]
  volumes: VolumeRow[]
  env: AdminEnvDefRow[]
}

export function emptyAdminVersionRow(): AdminVersionRow {
  return { version: '', image: '', command: '', ports: [], volumes: [], env: [] }
}

export interface AdminVersionErrors {
  version?: string
  image?: string
  ports?: string
  volumes?: string
  env?: string
}

export interface StoreAdminVersionBlockProps {
  index: number
  row: AdminVersionRow
  errors: AdminVersionErrors
  /** 行内容变化(index 为版本块下标;回调保持稳定,memo 隔离兄弟块) */
  onChange: (index: number, row: AdminVersionRow) => void
  onRemove: (index: number) => void
}

/** 单个版本编辑块:版本/镜像/命令 + 端口、环境变量定义、卷挂载动态行 */
export const StoreAdminVersionBlock = memo(function StoreAdminVersionBlock({
  index,
  row,
  errors,
  onChange,
  onRemove,
}: StoreAdminVersionBlockProps) {
  const patch = (p: Partial<AdminVersionRow>) => onChange(index, { ...row, ...p })

  const updatePort = (i: number, p: Partial<PortRow>) =>
    patch({ ports: row.ports.map((x, j) => (j === i ? { ...x, ...p } : x)) })
  const addPort = () =>
    patch({ ports: [...row.ports, { host: '', container: '', protocol: 'tcp' as const }] })
  const removePort = (i: number) => patch({ ports: row.ports.filter((_, j) => j !== i) })

  const updateVolume = (i: number, p: Partial<VolumeRow>) =>
    patch({ volumes: row.volumes.map((x, j) => (j === i ? { ...x, ...p } : x)) })
  const addVolume = () => patch({ volumes: [...row.volumes, { host: '', container: '' }] })
  const removeVolume = (i: number) => patch({ volumes: row.volumes.filter((_, j) => j !== i) })

  const updateEnv = (i: number, p: Partial<AdminEnvDefRow>) =>
    patch({ env: row.env.map((x, j) => (j === i ? { ...x, ...p } : x)) })
  const addEnv = () =>
    patch({ env: [...row.env, { name: '', label: '', required: false, generate: false, default: '' }] })
  const removeEnv = (i: number) => patch({ env: row.env.filter((_, j) => j !== i) })

  return (
    <div className="rounded-xl border border-hairline p-4">
      <div className="mb-3 flex items-center justify-between">
        <p className="text-sm font-medium text-slate-700">版本 {index + 1}</p>
        <Button size="sm" variant="danger" onClick={() => onRemove(index)}>
          <Trash2 className="size-3.5" aria-hidden />
          删除此版本
        </Button>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <TextField
          label="版本号"
          name={`admin-version-${index}`}
          placeholder="如 8.0"
          value={row.version}
          error={errors.version}
          onChange={(e) => patch({ version: e.target.value })}
        />
        <TextField
          label="镜像"
          name={`admin-image-${index}`}
          placeholder="如 mysql:8.0"
          value={row.image}
          error={errors.image}
          onChange={(e) => patch({ image: e.target.value })}
        />
      </div>

      {/* 端口映射 */}
      <section className="mt-4">
        <FieldGroupTitle>端口映射</FieldGroupTitle>
        {row.ports.length === 0 ? (
          <p className="text-xs text-slate-400">无端口映射</p>
        ) : (
          <div className="space-y-2">
            {row.ports.map((p, i) => (
              <div key={i} className="flex items-center gap-2">
                <input
                  className="lp-input w-28 font-mono"
                  aria-label={`版本 ${index + 1} 第 ${i + 1} 条端口宿主机端口`}
                  inputMode="numeric"
                  autoComplete="off"
                  placeholder="宿主机"
                  value={p.host}
                  onChange={(e) => updatePort(i, { host: e.target.value })}
                />
                <span className="shrink-0 text-slate-400" aria-hidden>
                  →
                </span>
                <input
                  className="lp-input w-28 font-mono"
                  aria-label={`版本 ${index + 1} 第 ${i + 1} 条端口容器端口`}
                  inputMode="numeric"
                  autoComplete="off"
                  placeholder="容器"
                  value={p.container}
                  onChange={(e) => updatePort(i, { container: e.target.value })}
                />
                <Select
                  className="w-24"
                  ariaLabel={`版本 ${index + 1} 第 ${i + 1} 条端口协议`}
                  value={p.protocol}
                  onChange={(v) => updatePort(i, { protocol: v === 'udp' ? 'udp' : 'tcp' })}
                >
                  <option value="tcp">tcp</option>
                  <option value="udp">udp</option>
                </Select>
                <IconButton label="删除此端口" onClick={() => removePort(i)}>
                  <Trash2 className="size-4" aria-hidden />
                </IconButton>
              </div>
            ))}
          </div>
        )}
        {errors.ports ? <p className="lp-error-text">{errors.ports}</p> : null}
        <Button size="sm" className="mt-2" onClick={addPort}>
          <Plus className="size-3.5" aria-hidden />
          添加端口
        </Button>
      </section>

      {/* 环境变量定义 */}
      <section className="mt-4">
        <FieldGroupTitle>环境变量定义</FieldGroupTitle>
        {row.env.length === 0 ? (
          <p className="text-xs text-slate-400">无环境变量</p>
        ) : (
          <div className="space-y-3">
            {row.env.map((e, i) => (
              <div key={i} className="space-y-2.5 rounded-lg bg-slate-50/60 p-3">
                <div className="flex items-start gap-2">
                  <input
                    className="lp-input font-mono"
                    aria-label={`版本 ${index + 1} 第 ${i + 1} 个环境变量名`}
                    autoComplete="off"
                    placeholder="变量名,如 MYSQL_ROOT_PASSWORD"
                    value={e.name}
                    onChange={(ev) => updateEnv(i, { name: ev.target.value })}
                  />
                  <input
                    className="lp-input"
                    aria-label={`版本 ${index + 1} 第 ${i + 1} 个环境变量显示名`}
                    autoComplete="off"
                    placeholder="显示名,如 Root 密码"
                    value={e.label}
                    onChange={(ev) => updateEnv(i, { label: ev.target.value })}
                  />
                  <div className="shrink-0 pt-1">
                    <IconButton label="删除此环境变量" onClick={() => removeEnv(i)}>
                      <Trash2 className="size-4" aria-hidden />
                    </IconButton>
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
                  <input
                    className="lp-input w-56 font-mono"
                    aria-label={`版本 ${index + 1} 第 ${i + 1} 个环境变量默认值`}
                    autoComplete="off"
                    placeholder="默认值(可空)"
                    value={e.default}
                    onChange={(ev) => updateEnv(i, { default: ev.target.value })}
                  />
                  <label className="flex items-center gap-2 text-xs font-medium text-slate-600">
                    <Switch
                      checked={e.required}
                      onChange={(v) => updateEnv(i, { required: v })}
                      label="安装时必填"
                    />
                    必填
                  </label>
                  <label className="flex items-center gap-2 text-xs font-medium text-slate-600">
                    <Switch
                      checked={e.generate}
                      onChange={(v) => updateEnv(i, { generate: v })}
                      label="留空自动生成"
                    />
                    留空自动生成
                  </label>
                </div>
              </div>
            ))}
          </div>
        )}
        {errors.env ? <p className="lp-error-text">{errors.env}</p> : null}
        <Button size="sm" className="mt-2" onClick={addEnv}>
          <Plus className="size-3.5" aria-hidden />
          添加环境变量
        </Button>
      </section>

      {/* 卷挂载 */}
      <section className="mt-4">
        <FieldGroupTitle>卷挂载</FieldGroupTitle>
        {row.volumes.length === 0 ? (
          <p className="text-xs text-slate-400">无卷挂载</p>
        ) : (
          <div className="space-y-2">
            {row.volumes.map((v, i) => (
              <div key={i} className="flex items-center gap-2">
                <input
                  className="lp-input font-mono"
                  aria-label={`版本 ${index + 1} 第 ${i + 1} 条挂载宿主机路径`}
                  autoComplete="off"
                  placeholder="宿主机路径,如 {{dataDir}}/mysql"
                  value={v.host}
                  onChange={(e) => updateVolume(i, { host: e.target.value })}
                />
                <span className="shrink-0 text-slate-400" aria-hidden>
                  →
                </span>
                <input
                  className="lp-input font-mono"
                  aria-label={`版本 ${index + 1} 第 ${i + 1} 条挂载容器路径`}
                  autoComplete="off"
                  placeholder="容器路径,如 /var/lib/mysql"
                  value={v.container}
                  onChange={(e) => updateVolume(i, { container: e.target.value })}
                />
                <IconButton label="删除此挂载" onClick={() => removeVolume(i)}>
                  <Trash2 className="size-4" aria-hidden />
                </IconButton>
              </div>
            ))}
          </div>
        )}
        {errors.volumes ? <p className="lp-error-text">{errors.volumes}</p> : null}
        <p className="mt-1.5 text-xs text-slate-400">{'{{dataDir}}'} 在安装时替换为面板数据目录</p>
        <Button size="sm" className="mt-2" onClick={addVolume}>
          <Plus className="size-3.5" aria-hidden />
          添加挂载
        </Button>
      </section>

      <div className="mt-4">
        <TextField
          label="启动命令(可选)"
          name={`admin-command-${index}`}
          placeholder="留空使用镜像默认入口"
          value={row.command}
          onChange={(e) => patch({ command: e.target.value })}
        />
      </div>
    </div>
  )
})
