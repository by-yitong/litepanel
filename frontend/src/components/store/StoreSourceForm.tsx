import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { storeAdminQk, storeSourceApi, type StoreSourcePayload } from '../../api/store'
import { Button } from '../ui/Button'
import { TextField } from '../ui/Field'
import { useToast } from '../ui/Toast'

/** gitUrl 前端校验:必须 https:// 开头 */
const GIT_URL_RE = /^https:\/\/\S+$/

interface FormState {
  name: string
  gitUrl: string
  branch: string
}

interface FormErrors {
  name?: string
  gitUrl?: string
}

export interface StoreSourceFormProps {
  /** 初始仓库地址(空态引导「使用官方源」时预填);组件按需挂载,关闭即重置 */
  defaultGitUrl?: string
  onClose: () => void
}

/** 应用源内联添加表单:name + gitUrl(https 校验)+ branch(默认 main) */
export function StoreSourceForm({ defaultGitUrl = '', onClose }: StoreSourceFormProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [form, setForm] = useState<FormState>(() => ({
    name: '',
    gitUrl: defaultGitUrl,
    branch: 'main',
  }))
  const [errors, setErrors] = useState<FormErrors>({})

  const createMutation = useMutation({
    mutationFn: (payload: StoreSourcePayload) => storeSourceApi.create(payload),
    onSuccess: () => {
      toast('应用源已添加,点击「同步」即可拉取应用', 'success')
      void queryClient.invalidateQueries({ queryKey: storeAdminQk.sources })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '添加失败,请重试', 'error'),
  })

  const submit = () => {
    if (createMutation.isPending) return

    const name = form.name.trim()
    const gitUrl = form.gitUrl.trim()
    const next: FormErrors = {}
    if (!name) next.name = '请输入源名称'
    if (!gitUrl) next.gitUrl = '请输入仓库地址'
    else if (!GIT_URL_RE.test(gitUrl)) next.gitUrl = '仓库地址需以 https:// 开头'

    setErrors(next)
    if (next.name || next.gitUrl) return

    createMutation.mutate({ name, gitUrl, ...(form.branch.trim() ? { branch: form.branch.trim() } : {}) })
  }

  return (
    <div className="border-b border-hairline bg-slate-50 px-5 py-4">
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <TextField
          label="源名称"
          name="store-source-name"
          placeholder="如 1Panel 官方源"
          value={form.name}
          error={errors.name}
          autoComplete="off"
          onChange={(e) => setForm((prev) => ({ ...prev, name: e.target.value }))}
        />
        <TextField
          label="分支"
          name="store-source-branch"
          hint="默认 main,可留空"
          value={form.branch}
          autoComplete="off"
          onChange={(e) => setForm((prev) => ({ ...prev, branch: e.target.value }))}
        />
      </div>
      <div className="mt-4">
        <TextField
          label="仓库地址"
          name="store-source-url"
          placeholder="https://github.com/1Panel-dev/appstore.git"
          hint="1Panel 格式的 Git 仓库,需以 https:// 开头"
          value={form.gitUrl}
          error={errors.gitUrl}
          autoComplete="off"
          className="sm:max-w-2xl"
          onChange={(e) => setForm((prev) => ({ ...prev, gitUrl: e.target.value }))}
        />
      </div>
      <div className="mt-4 flex justify-end gap-2">
        <Button variant="secondary" onClick={onClose}>
          取消
        </Button>
        <Button variant="primary" loading={createMutation.isPending} onClick={submit}>
          <Plus className="size-4" aria-hidden />
          添加
        </Button>
      </div>
    </div>
  )
}
