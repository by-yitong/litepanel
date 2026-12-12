import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus, Save } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { normalizePortRows } from '../../api/client'
import {
  storeAdminApi,
  storeAdminQk,
  storeQk,
  type AdminStoreApp,
  type AdminStoreAppPayload,
  type AdminStoreVersion,
  type StoreAppSource,
} from '../../api/store'
import type { VolumeMapping } from '../../api/types'
import { Button } from '../ui/Button'
import { Drawer } from '../ui/Drawer'
import { FieldGroupTitle, FormError, SelectField, TextField } from '../ui/Field'
import { useToast } from '../ui/Toast'
import { STORE_CATEGORIES } from './category'
import {
  emptyAdminVersionRow,
  StoreAdminVersionBlock,
  type AdminVersionErrors,
  type AdminVersionRow,
} from './StoreAdminVersionBlock'

/** appKey 规则(契约):小写字母 / 数字 / 连字符 */
const APP_KEY_RE = /^[a-z0-9-]+$/

/** 外链地址规则:非空时需 http(s):// 前缀 */
const URL_RE = /^https?:\/\/.+/

interface AdminAppFormState {
  appKey: string
  name: string
  category: string
  description: string
  readme: string
  logo: string
  /** 元数据(契约:可空串,空则用户侧不渲染) */
  website: string
  github: string
  document: string
  minConfig: string
  /** 契约 body 含 source:新增为 manual(手动创建),编辑回传原值 */
  source: StoreAppSource
  versions: AdminVersionRow[]
}

/** 编辑态:从管理端条目转表单行;新建态:单个空版本块起步 */
function initState(app: AdminStoreApp | null): AdminAppFormState {
  if (!app) {
    return {
      appKey: '',
      name: '',
      category: STORE_CATEGORIES[0],
      description: '',
      readme: '',
      logo: '',
      website: '',
      github: '',
      document: '',
      minConfig: '',
      source: 'manual',
      versions: [emptyAdminVersionRow()],
    }
  }
  return {
    appKey: app.appKey,
    name: app.name,
    category: app.category,
    description: app.description,
    readme: app.readme,
    logo: app.logo,
    // ?? '' 兜底:后端字段灰度期间响应可能缺键,避免受控输入拿到 undefined
    website: app.website ?? '',
    github: app.github ?? '',
    document: app.document ?? '',
    minConfig: app.minConfig ?? '',
    source: app.source,
    versions: app.versions.map((v) => ({
      version: v.version,
      image: v.image,
      command: v.command ?? '',
      ports: v.ports.map((p) => ({
        host: String(p.host),
        container: String(p.container),
        protocol: p.protocol,
      })),
      volumes: v.volumes.map((x) => ({ host: x.host, container: x.container })),
      env: v.env.map((e) => ({
        name: e.name,
        label: e.label,
        required: e.required,
        generate: e.generate,
        default: e.default ?? '',
      })),
    })),
  }
}

/** 校验并归一化版本区:错误写入 errors(键形如 v0:version),返回由合法块构成的数据 */
function collectVersions(
  rows: AdminVersionRow[],
  errors: Record<string, string>,
): AdminStoreVersion[] {
  if (rows.length === 0) errors.versions = '请至少添加一个版本'
  const out: AdminStoreVersion[] = []
  rows.forEach((row, i) => {
    const version = row.version.trim()
    const image = row.image.trim()
    if (!version) errors[`v${i}:version`] = '请输入版本号'
    if (!image) errors[`v${i}:image`] = '请输入镜像'

    // 复用既有归一化:整行空白跳过;非整数 / 越界 / 只填一半 → null
    const ports = normalizePortRows(row.ports)
    if (ports == null) errors[`v${i}:ports`] = '端口需为 1-65535 的整数,宿主机与容器端口成对填写'

    const volumes: VolumeMapping[] = []
    for (const v of row.volumes) {
      const host = v.host.trim()
      const container = v.container.trim()
      if (!host && !container) continue
      if (!host || !container) {
        errors[`v${i}:volumes`] = '挂载的宿主机路径与容器路径需成对填写'
        break
      }
      volumes.push({ host, container })
    }

    let envError = false
    const env = row.env
      .filter((e) => e.name.trim() || e.label.trim() || e.default.trim())
      .map((e) => {
        if (!e.name.trim()) {
          envError = true
          return null
        }
        return {
          name: e.name.trim(),
          label: e.label.trim(),
          required: e.required,
          generate: e.generate,
          ...(e.default.trim() ? { default: e.default } : {}),
        }
      })
      .filter((e): e is NonNullable<typeof e> => e != null)
    if (envError) errors[`v${i}:env`] = '环境变量定义需填写变量名'

    if (version && image && ports != null && !envError) {
      out.push({
        version,
        image,
        ports,
        env,
        volumes,
        ...(row.command.trim() ? { command: row.command.trim() } : {}),
      })
    }
  })
  return out
}

export interface StoreAdminAppDrawerProps {
  /** 编辑目标;null = 新增(挂载即重置表单) */
  app: AdminStoreApp | null
  onClose: () => void
}

/** 管理端应用新增/编辑抽屉:基本信息 + 版本列表,提交 POST(含 appKey)/ PUT(不含) */
export function StoreAdminAppDrawer({ app, onClose }: StoreAdminAppDrawerProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [form, setForm] = useState<AdminAppFormState>(() => initState(app))
  const [errors, setErrors] = useState<Record<string, string>>({})

  // 版本块增删改:回调保持稳定(函数式 setState),兄弟块 memo 不失效
  const updateVersion = useCallback((index: number, row: AdminVersionRow) => {
    setForm((prev) => ({ ...prev, versions: prev.versions.map((v, i) => (i === index ? row : v)) }))
  }, [])
  const removeVersion = useCallback((index: number) => {
    setForm((prev) => ({ ...prev, versions: prev.versions.filter((_, i) => i !== index) }))
    // 结构变化后按索引的错误键会错位,直接清空校验态
    setErrors({})
  }, [])
  const addVersion = useCallback(() => {
    setForm((prev) => ({ ...prev, versions: [...prev.versions, emptyAdminVersionRow()] }))
    setErrors({})
  }, [])

  const patch = (p: Partial<Omit<AdminAppFormState, 'versions'>>) =>
    setForm((prev) => ({ ...prev, ...p }))

  // 按版本块拆分的错误对象:依赖 errors 与版本数,期间保持引用稳定
  const versionErrors = useMemo<AdminVersionErrors[]>(
    () =>
      form.versions.map((_, i) => ({
        version: errors[`v${i}:version`],
        image: errors[`v${i}:image`],
        ports: errors[`v${i}:ports`],
        volumes: errors[`v${i}:volumes`],
        env: errors[`v${i}:env`],
      })),
    [errors, form.versions.length],
  )

  const saveMutation = useMutation({
    mutationFn: (payload: AdminStoreAppPayload) =>
      app
        ? storeAdminApi.update(app.appKey, payload)
        : storeAdminApi.create({ ...payload, appKey: form.appKey.trim() }),
    onSuccess: () => {
      toast(app ? `应用「${form.name.trim()}」已更新` : `应用「${form.name.trim()}」已创建`, 'success')
      // 管理列表与用户侧商店目录(storeQk.apps 为详情键前缀,级联失效)都刷新
      void queryClient.invalidateQueries({ queryKey: storeAdminQk.apps })
      void queryClient.invalidateQueries({ queryKey: storeQk.apps })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '保存失败,请重试', 'error'),
  })

  const submit = () => {
    if (saveMutation.isPending) return

    const next: Record<string, string> = {}
    const appKey = form.appKey.trim()
    if (!app) {
      if (!appKey) next.appKey = '请输入应用标识'
      else if (!APP_KEY_RE.test(appKey)) next.appKey = '仅允许小写字母、数字与连字符'
    }
    if (!form.name.trim()) next.name = '请输入应用名称'

    const website = form.website.trim()
    if (website && !URL_RE.test(website)) next.website = '地址需以 http:// 或 https:// 开头'
    const github = form.github.trim()
    if (github && !URL_RE.test(github)) next.github = '地址需以 http:// 或 https:// 开头'
    const document = form.document.trim()
    if (document && !URL_RE.test(document)) next.document = '地址需以 http:// 或 https:// 开头'

    const versions = collectVersions(form.versions, next)
    setErrors(next)
    if (Object.keys(next).length > 0) return

    saveMutation.mutate({
      name: form.name.trim(),
      category: form.category,
      description: form.description.trim(),
      readme: form.readme,
      logo: form.logo.trim(),
      website,
      github,
      document,
      minConfig: form.minConfig.trim(),
      source: form.source,
      versions,
    })
  }

  return (
    <Drawer
      open
      title={app ? `编辑应用 ${app.name}` : '新增应用'}
      description={app ? `appKey:${app.appKey}(不可修改)` : '添加后即刻出现在应用商店目录'}
      onClose={onClose}
    >
      <div className="space-y-5">
        {errors.versions ? <FormError message={errors.versions} /> : null}

        {/* 基本信息 */}
        <section className="space-y-4">
          <FieldGroupTitle>基本信息</FieldGroupTitle>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <TextField
              label="应用标识 appKey"
              name="admin-app-key"
              hint={app ? undefined : '小写字母、数字与连字符,创建后不可修改'}
              placeholder={app ? undefined : '如 vaultwarden'}
              value={form.appKey}
              error={errors.appKey}
              disabled={app != null}
              autoComplete="off"
              onChange={(e) => patch({ appKey: e.target.value })}
            />
            <TextField
              label="应用名称"
              name="admin-app-name"
              placeholder="如 Vaultwarden"
              value={form.name}
              error={errors.name}
              onChange={(e) => patch({ name: e.target.value })}
            />
          </div>
          <SelectField
            label="分类"
            name="admin-app-category"
            value={form.category}
            onChange={(e) => patch({ category: e.target.value })}
          >
            {STORE_CATEGORIES.map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </SelectField>
          <TextField
            label="简介"
            name="admin-app-description"
            placeholder="一句话描述,展示在商店卡片"
            value={form.description}
            onChange={(e) => patch({ description: e.target.value })}
          />
          <div>
            <label htmlFor="admin-app-readme" className="lp-label">
              应用说明(可选)
            </label>
            <textarea
              id="admin-app-readme"
              className="lp-input min-h-28 resize-y"
              rows={5}
              placeholder="多行纯文本,展示在安装抽屉的「应用说明」区块"
              value={form.readme}
              onChange={(e) => patch({ readme: e.target.value })}
            />
          </div>
          <TextField
            label="Logo 地址(可选)"
            name="admin-app-logo"
            placeholder="https://example.com/logo.png 或 /api/v1/store/assets/xxx.png"
            hint="留空时商店卡片回退分类图标"
            value={form.logo}
            autoComplete="off"
            onChange={(e) => patch({ logo: e.target.value })}
          />
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <TextField
              label="官网地址(可选)"
              name="admin-app-website"
              placeholder="https://example.com"
              hint="展示在商店卡片与安装抽屉,留空不显示"
              value={form.website}
              error={errors.website}
              autoComplete="off"
              inputMode="url"
              onChange={(e) => patch({ website: e.target.value })}
            />
            <TextField
              label="开源地址(可选)"
              name="admin-app-github"
              placeholder="https://github.com/org/repo"
              value={form.github}
              error={errors.github}
              autoComplete="off"
              inputMode="url"
              onChange={(e) => patch({ github: e.target.value })}
            />
            <TextField
              label="文档地址(可选)"
              name="admin-app-document"
              placeholder="https://docs.example.com"
              value={form.document}
              error={errors.document}
              autoComplete="off"
              inputMode="url"
              onChange={(e) => patch({ document: e.target.value })}
            />
            <TextField
              label="最低运行配置(可选)"
              name="admin-app-min-config"
              placeholder="1 核 / 512MB 内存"
              hint="展示在安装抽屉,留空不显示"
              value={form.minConfig}
              autoComplete="off"
              onChange={(e) => patch({ minConfig: e.target.value })}
            />
          </div>
        </section>

        {/* 版本列表 */}
        <section className="space-y-3">
          <FieldGroupTitle
            action={
              <Button size="sm" onClick={addVersion}>
                <Plus className="size-3.5" aria-hidden />
                添加版本
              </Button>
            }
          >
            版本列表
          </FieldGroupTitle>
          {form.versions.map((row, i) => (
            <StoreAdminVersionBlock
              key={i}
              index={i}
              row={row}
              errors={versionErrors[i] ?? {}}
              onChange={updateVersion}
              onRemove={removeVersion}
            />
          ))}
        </section>

        {/* 底部操作:吸底 */}
        <div className="sticky bottom-0 -mx-5 -mb-4 flex items-center justify-end gap-2 bg-surface px-5 pb-4 pt-3">
          <Button variant="secondary" onClick={onClose}>
            取消
          </Button>
          <Button variant="primary" loading={saveMutation.isPending} onClick={submit}>
            <Save className="size-4" aria-hidden />
            保存
          </Button>
        </div>
      </div>
    </Drawer>
  )
}
