import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, BookOpen, Cpu, Dices, Globe, HardDriveDownload } from 'lucide-react'
import { type ComponentType, useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { qk } from '../../api/client'
import { storeApi, storeQk } from '../../api/store'
import type { StoreAppSummary } from '../../api/store'
import type { PortMapping } from '../../api/types'
import { useTaskLog } from '../tasks/TaskLogContext'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Drawer } from '../ui/Drawer'
import { ErrorState } from '../ui/ErrorState'
import { FieldGroupTitle, SelectField, TextField } from '../ui/Field'
import { Skeleton } from '../ui/Skeleton'
import { useToast } from '../ui/Toast'
import { GithubMarkIcon } from './GithubMarkIcon'

const RANDOM_CHARS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'

/** crypto 生成 [A-Za-z0-9] 随机串(默认 16 位,与后端兜底规则一致) */
function randomSecret(length = 16): string {
  const buf = new Uint32Array(length)
  crypto.getRandomValues(buf)
  let out = ''
  for (let i = 0; i < length; i++) {
    out += RANDOM_CHARS[buf[i] % RANDOM_CHARS.length]
  }
  return out
}

/** 版本短号:"8.0"→"80"、"v2.53.0"→"v2530"、"3-management"→"3management" */
function versionSlug(version: string): string {
  return version.replace(/[^0-9A-Za-z]/g, '')
}

/** 应用信息链接行:图标 + 文字链接,新窗口打开(模块级定义,避免随抽屉重渲染重建) */
function MetaLinkRow({
  icon: Icon,
  label,
  href,
}: {
  icon: ComponentType<{ className?: string }>
  label: string
  href: string
}) {
  return (
    <p className="flex min-w-0 items-center gap-2">
      <Icon className="size-3.5 shrink-0 text-slate-400" />
      <a
        href={href}
        target="_blank"
        rel="noreferrer"
        title={href}
        className="min-w-0 truncate font-medium text-accent-ink transition-colors hover:text-accent-ink-hi focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
      >
        {label}
      </a>
    </p>
  )
}

export interface StoreInstallDrawerProps {
  /** 目标应用(来自目录列表);父组件按需挂载,卸载即重置表单 */
  app: StoreAppSummary
  onClose: () => void
}

/** 应用详情 + 安装 Drawer:详情按需加载,版本切换时按模板重置表单 */
export function StoreInstallDrawer({ app, onClose }: StoreInstallDrawerProps) {
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { toast } = useToast()

  const detailQuery = useQuery({
    queryKey: storeQk.detail(app.id),
    queryFn: () => storeApi.detail(app.id),
  })
  const detail = detailQuery.data

  const versionKeys = useMemo(() => (detail ? Object.keys(detail.versions) : []), [detail])
  const [version, setVersion] = useState('')
  const activeVersion = versionKeys.includes(version) ? version : (versionKeys[0] ?? '')
  const activeTemplate = detail && activeVersion ? detail.versions[activeVersion] : undefined

  const [name, setName] = useState('')
  const [envValues, setEnvValues] = useState<Record<string, string>>({})
  const [hostPorts, setHostPorts] = useState<string[]>([])
  const [nameError, setNameError] = useState<string | null>(null)
  const [envErrors, setEnvErrors] = useState<Record<string, string>>({})
  const [portsError, setPortsError] = useState<string | null>(null)
  const [installDone, setInstallDone] = useState(false)

  // 版本切换(或详情首次就绪)→ 按模板重置表单;数据未变时模板引用稳定,不会误重置
  useEffect(() => {
    if (!activeTemplate || !activeVersion) return
    setName(`${app.id}-${versionSlug(activeVersion)}`)
    setEnvValues(Object.fromEntries(activeTemplate.env.map((def) => [def.name, def.default ?? ''])))
    setHostPorts(activeTemplate.ports.map((p) => String(p.host)))
    setNameError(null)
    setEnvErrors({})
    setPortsError(null)
  }, [activeTemplate, activeVersion, app.id])

  const installMutation = useMutation({
    mutationFn: storeApi.install,
    onSuccess: (result) => {
      setInstallDone(true)
      toast(`「${result.app.name}」安装任务已创建`, 'success')
      // 自动弹出任务日志弹窗,实时跟随镜像拉取与容器启动
      if (result.taskId != null) openLog(result.taskId)
      // 已装计数(商店列表)与应用列表都会变化
      void queryClient.invalidateQueries({ queryKey: storeQk.apps })
      void queryClient.invalidateQueries({ queryKey: qk.apps })
    },
    onError: (err) => {
      toast(err instanceof Error ? err.message : '安装失败,请重试', 'error')
    },
  })

  /** 校验并归一化端口;不合法时写入错误态并返回 null */
  const validatePorts = (): PortMapping[] | null => {
    if (!activeTemplate) return null
    const ports: PortMapping[] = []
    for (const [i, def] of activeTemplate.ports.entries()) {
      const num = Number((hostPorts[i] ?? '').trim())
      if (!Number.isInteger(num) || num <= 0 || num > 65535) {
        setPortsError('宿主机端口需为 1-65535 的整数')
        return null
      }
      ports.push({ host: num, container: def.container, protocol: def.protocol })
    }
    setPortsError(null)
    return ports
  }

  const submit = () => {
    if (!activeTemplate || !activeVersion || installMutation.isPending) return

    if (!name.trim()) {
      setNameError('请输入应用名称')
      return
    }
    setNameError(null)

    const nextEnvErrors: Record<string, string> = {}
    for (const def of activeTemplate.env) {
      // generate 项留空由服务端随机生成,不阻断提交
      if (def.required && !def.generate && !(envValues[def.name] ?? '').trim()) {
        nextEnvErrors[def.name] = `请填写${def.label}`
      }
    }
    if (Object.keys(nextEnvErrors).length > 0) {
      setEnvErrors(nextEnvErrors)
      return
    }
    setEnvErrors({})

    const ports = validatePorts()
    if (!ports) return

    // 空值视为未提供(default / generate 由后端按模板兜底)
    const env: Record<string, string> = {}
    for (const def of activeTemplate.env) {
      const value = (envValues[def.name] ?? '').trim()
      if (value) env[def.name] = value
    }

    installMutation.mutate({
      appId: app.id,
      version: activeVersion,
      name: name.trim(),
      env,
      ports: ports.length > 0 ? ports : undefined,
    })
  }

  return (
    <Drawer open title={`安装 ${app.name}`} description={app.description} onClose={onClose}>
      {detailQuery.isPending ? (
        <div className="space-y-4">
          <Skeleton className="h-14 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-24 w-full" />
        </div>
      ) : detailQuery.isError ? (
        <ErrorState
          message={`应用详情加载失败:${detailQuery.error instanceof Error ? detailQuery.error.message : '未知错误'}`}
          onRetry={() => void detailQuery.refetch()}
        />
      ) : detail && activeTemplate ? (
        <div className="space-y-5">
          {app.installed.length > 0 ? (
            <p className="rounded-lg bg-blue-50 px-4 py-2.5 text-xs text-blue-700">
              该应用已有 {app.installed.length} 个实例。再次安装将复用同一数据目录,请务必修改宿主机端口避免冲突。
            </p>
          ) : null}
          {/* 模板信息 */}
          <div className="space-y-2 rounded-lg bg-slate-50/60 px-4 py-3 text-xs">
            <div className="flex items-center gap-2">
              <Badge tone="slate">{detail.category}</Badge>
              <span className="min-w-0 flex-1 truncate text-slate-500">{detail.description}</span>
            </div>
            <div className="flex gap-2">
              <span className="w-14 shrink-0 text-slate-400">镜像</span>
              <span className="min-w-0 break-all font-mono text-slate-700">{activeTemplate.image}</span>
            </div>
            {activeTemplate.command ? (
              <div className="flex gap-2">
                <span className="w-14 shrink-0 text-slate-400">命令</span>
                <span className="min-w-0 break-all font-mono text-slate-700">{activeTemplate.command}</span>
              </div>
            ) : null}
          </div>

          {/* 应用信息(元数据;字段全空则整块不渲染) */}
          {detail.minConfig || detail.website || detail.document || detail.github ? (
            <section>
              <FieldGroupTitle>应用信息</FieldGroupTitle>
              <div className="space-y-2 rounded-lg bg-slate-50/60 px-4 py-3 text-xs">
                {detail.minConfig ? (
                  <p className="flex min-w-0 items-center gap-2">
                    <Cpu className="size-3.5 shrink-0 text-slate-400" aria-hidden />
                    <span className="shrink-0 text-slate-500">最低运行配置</span>
                    <span className="min-w-0 truncate rounded-full bg-slate-400/15 px-2 py-0.5 font-medium text-slate-600">
                      {detail.minConfig}
                    </span>
                  </p>
                ) : null}
                {detail.website ? <MetaLinkRow icon={Globe} label="官网" href={detail.website} /> : null}
                {detail.document ? (
                  <MetaLinkRow icon={BookOpen} label="项目文档" href={detail.document} />
                ) : null}
                {detail.github ? (
                  <MetaLinkRow icon={GithubMarkIcon} label="开源仓库" href={detail.github} />
                ) : null}
              </div>
            </section>
          ) : null}

          {/* 应用说明(readme,纯文本 pre-wrap 渲染;可空) */}
          {detail.readme ? (
            <section>
              <FieldGroupTitle>应用说明</FieldGroupTitle>
              <p className="whitespace-pre-wrap break-words rounded-lg bg-slate-50/60 px-4 py-3 text-xs leading-relaxed text-slate-600">
                {detail.readme}
              </p>
            </section>
          ) : null}

          {/* 版本 + 应用名 */}
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <SelectField
              label="版本"
              name="store-version"
              value={activeVersion}
              onChange={(e) => setVersion(e.target.value)}
            >
              {versionKeys.map((v) => (
                <option key={v} value={v}>
                  {v}
                </option>
              ))}
            </SelectField>
            <TextField
              label="应用名称"
              name="store-name"
              hint="应用实例名,全局唯一"
              value={name}
              error={nameError ?? undefined}
              onChange={(e) => setName(e.target.value)}
            />
          </div>

          {/* 环境变量 */}
          {activeTemplate.env.length > 0 ? (
            <section>
              <FieldGroupTitle>环境变量</FieldGroupTitle>
              <div className="space-y-3">
                {activeTemplate.env.map((def) => (
                  <div key={def.name}>
                    <label htmlFor={`store-env-${def.name}`} className="lp-label">
                      {def.label}
                      {def.required ? (
                        <span className="ml-0.5 text-red-500" aria-hidden>
                          *
                        </span>
                      ) : null}
                      <span className="ml-1.5 font-mono text-[11px] font-normal text-slate-400">
                        {def.name}
                      </span>
                    </label>
                    <div className="flex gap-2">
                      <input
                        id={`store-env-${def.name}`}
                        className="lp-input"
                        autoComplete="off"
                        value={envValues[def.name] ?? ''}
                        aria-invalid={envErrors[def.name] ? 'true' : undefined}
                        placeholder={def.generate ? '留空由服务端随机生成' : '请输入'}
                        onChange={(e) =>
                          setEnvValues((prev) => ({ ...prev, [def.name]: e.target.value }))
                        }
                      />
                      {def.generate ? (
                        <Button
                          type="button"
                          variant="secondary"
                          size="sm"
                          className="shrink-0"
                          title="生成 16 位随机字符串"
                          onClick={() =>
                            setEnvValues((prev) => ({ ...prev, [def.name]: randomSecret() }))
                          }
                        >
                          <Dices className="size-3.5" aria-hidden />
                          随机
                        </Button>
                      ) : null}
                    </div>
                    {envErrors[def.name] ? (
                      <p className="lp-error-text">{envErrors[def.name]}</p>
                    ) : null}
                  </div>
                ))}
              </div>
            </section>
          ) : null}

          {/* 端口覆盖(仅宿主机端口可改) */}
          {activeTemplate.ports.length > 0 ? (
            <section>
              <FieldGroupTitle>端口映射</FieldGroupTitle>
              <div className="space-y-2">
                {activeTemplate.ports.map((p, i) => (
                  <div
                    key={`${p.container}-${p.protocol}-${i}`}
                    className="flex items-center gap-2 rounded-lg px-3 py-2"
                  >
                    <div className="w-28 shrink-0">
                      <input
                        className="lp-input"
                        aria-label={`宿主机端口(容器端口 ${p.container})`}
                        inputMode="numeric"
                        value={hostPorts[i] ?? ''}
                        aria-invalid={portsError ? 'true' : undefined}
                        onChange={(e) =>
                          setHostPorts((prev) => prev.map((v, j) => (j === i ? e.target.value : v)))
                        }
                      />
                    </div>
                    <ArrowRight className="size-4 shrink-0 text-slate-400" aria-hidden />
                    <span className="min-w-0 flex-1 truncate font-mono text-xs text-slate-600">
                      {p.container}/{p.protocol}
                    </span>
                  </div>
                ))}
              </div>
              {portsError ? (
                <p className="lp-error-text">{portsError}</p>
              ) : (
                <p className="mt-1.5 text-xs text-slate-400">默认使用模板端口,仅宿主机端口可修改</p>
              )}
            </section>
          ) : null}

          {/* 卷只读展示 */}
          {activeTemplate.volumes.length > 0 ? (
            <section>
              <FieldGroupTitle>卷挂载</FieldGroupTitle>
              <ul className="space-y-1.5 rounded-lg bg-slate-50/60 px-4 py-3">
                {activeTemplate.volumes.map((v) => (
                  <li
                    key={`${v.host}|${v.container}`}
                    className="min-w-0 break-all font-mono text-xs text-slate-600"
                  >
                    {v.host} <span className="text-slate-400">→</span> {v.container}
                  </li>
                ))}
              </ul>
              <p className="mt-1.5 text-xs text-slate-400">{'{{dataDir}}'} 在安装时替换为面板数据目录</p>
            </section>
          ) : null}

          {installDone ? (
            <p className="rounded-lg bg-emerald-500/10 px-3 py-2 text-xs text-ok-ink">
              安装任务已创建,镜像拉取与容器启动进度已在任务日志弹窗中实时展示。
            </p>
          ) : null}

          {/* 底部操作:吸底展示,成功后切换为「查看应用」 */}
          <div className="sticky bottom-0 -mx-5 -mb-4 flex items-center justify-end gap-2 bg-surface px-5 pb-4 pt-3">
            <Button variant="secondary" onClick={onClose}>
              关闭
            </Button>
            {installDone ? (
              <Link
                to="/docker?tab=store"
                className="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg bg-blue-600 px-4 text-sm font-medium text-white shadow-xs transition-colors hover:bg-blue-700 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400"
              >
                查看应用
              </Link>
            ) : (
              <Button
                variant="primary"
                loading={installMutation.isPending}
                onClick={submit}
              >
                <HardDriveDownload className="size-4" aria-hidden />
                安装
              </Button>
            )}
          </div>
        </div>
      ) : null}
    </Drawer>
  )
}
