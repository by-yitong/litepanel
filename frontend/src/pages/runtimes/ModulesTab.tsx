/**
 * PHP 管理弹窗 · 安装扩展 tab(参考宝塔「安装扩展」布局):
 * 子分段「安装列表 / 已安装扩展 / pecl扩展安装」,数据源按安装方式分流:
 * - source(源码编译):安装列表来自 GET php/extensions(注册表 + 自定义已装扩展),
 *   支持在线安装/卸载与 pecl 自定义安装;busy 期间 5s 轮询,任务结束后状态自动刷新。
 * - static(极速安装,含旧数据空串):保持只读体验——内置状态表格(CATALOG 目录 +
 *   php -m 实测比对)+ pecl 说明空态,不出现安装按钮。
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Circle, Loader2, Puzzle, RefreshCw, X } from 'lucide-react'
import { useState } from 'react'
import { api, qk } from '../../api/client'
import type { PhpExtensionInfo } from '../../api/types'
import { useTaskLog } from '../../components/tasks/TaskLogContext'
import { Button, IconButton } from '../../components/ui/Button'
import { DataTable } from '../../components/ui/DataTable'
import { EmptyState } from '../../components/ui/EmptyState'
import { ErrorState } from '../../components/ui/ErrorState'
import { FormError, TextField } from '../../components/ui/Field'
import { SkeletonRows } from '../../components/ui/Skeleton'
import { useToast } from '../../components/ui/Toast'
import { cn } from '../../lib/format'

type SubTab = 'catalog' | 'installed' | 'pecl'

const SUB_TABS: ReadonlyArray<{ key: SubTab; label: string }> = [
  { key: 'catalog', label: '安装列表' },
  { key: 'installed', label: '已安装扩展' },
  { key: 'pecl', label: 'pecl扩展安装' },
]

/** 扩展目录(static 展示用):名称/类型/说明 + 内置判定用的模块名(小写比对)。 */
const CATALOG: ReadonlyArray<{ name: string; type: string; desc: string; matches: string[] }> = [
  { name: 'opcache', type: '缓存器', desc: '用于加速 PHP 脚本', matches: ['zend opcache', 'opcache'] },
  { name: 'redis', type: '缓存器', desc: '基于内存亦可持久化的 Key-Value 数据库', matches: ['redis'] },
  { name: 'memcache', type: '缓存器', desc: '强大的内容缓存器', matches: ['memcache'] },
  { name: 'memcached', type: '缓存器', desc: '比 memcache 支持更多高级功能', matches: ['memcached'] },
  { name: 'apcu', type: '缓存器', desc: '脚本缓存器', matches: ['apcu'] },
  { name: 'imagick', type: '通用扩展', desc: 'Imagick 高性能图形库', matches: ['imagick'] },
  { name: 'xdebug', type: '调试器', desc: '开源的 PHP 程序调试器', matches: ['xdebug'] },
  { name: 'ionCube', type: '脚本解密', desc: '用于解密 ionCube Encoder 加密脚本', matches: ['ioncube'] },
  { name: 'fileinfo', type: '通用扩展', desc: '识别文件 MIME 类型', matches: ['fileinfo'] },
  { name: 'imap', type: '邮件服务', desc: '邮件服务器必备', matches: ['imap'] },
  { name: 'mcrypt', type: '通用扩展', desc: 'mcrypt 加密/解密(PHP 7.2 起已移除)', matches: ['mcrypt'] },
  { name: 'curl', type: '网络', desc: 'HTTP/HTTPS 等网络请求', matches: ['curl'] },
  { name: 'sockets', type: '网络', desc: 'BSD Socket 通信', matches: ['sockets'] },
  { name: 'gd', type: '图形', desc: '图像处理(缩放/裁剪/水印)', matches: ['gd'] },
  { name: 'exif', type: '图形', desc: '图片 EXIF 元数据', matches: ['exif'] },
  { name: 'mbstring', type: '多字节字符串', desc: '多字节字符串处理', matches: ['mbstring'] },
  { name: 'iconv', type: '字符编码', desc: '字符集转换', matches: ['iconv'] },
  { name: 'zip', type: '压缩', desc: 'ZIP 压缩包读写', matches: ['zip'] },
  { name: 'zlib', type: '压缩', desc: 'GZIP/ZLIB 压缩', matches: ['zlib'] },
  { name: 'mysqli', type: '数据库', desc: 'MySQLi 连接', matches: ['mysqli'] },
  { name: 'pdo_mysql', type: '数据库', desc: 'PDO MySQL 驱动', matches: ['pdo_mysql'] },
  { name: 'pdo_sqlite', type: '数据库', desc: 'PDO SQLite 驱动', matches: ['pdo_sqlite'] },
  { name: 'sqlite3', type: '数据库', desc: 'SQLite3 数据库', matches: ['sqlite3'] },
  { name: 'bcmath', type: '数学', desc: '任意精度数学计算', matches: ['bcmath'] },
  { name: 'sodium', type: '加密', desc: 'libsodium 现代加密', matches: ['sodium'] },
  { name: 'intl', type: '国际化', desc: 'ICU 国际化与本地化', matches: ['intl'] },
  { name: 'pcntl', type: '进程', desc: '进程控制(CLI)', matches: ['pcntl'] },
  { name: 'posix', type: '进程', desc: 'POSIX 进程函数', matches: ['posix'] },
]

/** 已安装扩展在目录中的条目(按模块名精确匹配,匹配不到视为「其他」)。 */
function catalogEntryOf(module: string) {
  const lower = module.toLowerCase()
  return CATALOG.find((e) => e.matches.includes(lower))
}

/** 操作列文字按钮(安装=主题蓝,卸载=danger) */
const ACTION_BUTTON_BASE = cn(
  'inline-flex items-center gap-1 text-xs font-medium transition-colors',
  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
  'disabled:cursor-not-allowed disabled:opacity-40',
)

export function ModulesTab({ runtimeId }: { runtimeId: number }) {
  const [subTab, setSubTab] = useState<SubTab>('catalog')
  const queryClient = useQueryClient()

  // 扩展注册表 + 状态;busy(有扩展任务进行中)期间 5s 轮询,结束后最后一次拉取即为最终状态
  const extQuery = useQuery({
    queryKey: qk.phpExtensions(runtimeId),
    queryFn: () => api.phpExtensions(runtimeId),
    refetchInterval: (query) => (query.state.data?.busy ? 5000 : false),
  })

  // php -m 实测列表:两种安装方式的「已安装扩展」子 tab 与 static 安装列表共用
  const modulesQuery = useQuery({
    queryKey: qk.phpModules(runtimeId),
    queryFn: () => api.phpModules(runtimeId),
    staleTime: 5 * 60_000,
  })

  const isSource = extQuery.data?.flavor === 'source'
  const busy = extQuery.data?.busy === true

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: qk.phpExtensions(runtimeId) })
    void queryClient.invalidateQueries({ queryKey: qk.phpModules(runtimeId) })
  }

  const extError = extQuery.error instanceof Error ? extQuery.error.message : '未知错误'
  const modulesError = modulesQuery.error instanceof Error ? modulesQuery.error.message : '未知错误'

  return (
    <section className="space-y-3">
      <div className="flex items-center gap-2">
        <div className="flex items-center gap-1.5" role="tablist" aria-label="扩展管理">
          {SUB_TABS.map(({ key, label }) => {
            const active = key === subTab
            return (
              <button
                key={key}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setSubTab(key)}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors',
                  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-400',
                  active ? 'bg-blue-600 text-white' : 'bg-raised text-slate-600 hover:text-slate-800',
                )}
              >
                {label}
              </button>
            )
          })}
        </div>
        <IconButton
          label="刷新扩展状态"
          title="重新获取扩展安装状态"
          className="ml-auto"
          disabled={extQuery.isFetching}
          onClick={refresh}
        >
          <RefreshCw className={cn('size-4', extQuery.isFetching && 'motion-safe:animate-spin')} aria-hidden />
        </IconButton>
      </div>

      {extQuery.isPending ? (
        <SkeletonRows rows={6} />
      ) : extQuery.isError ? (
        <ErrorState
          message={`扩展信息加载失败:${extError}`}
          onRetry={() => void extQuery.refetch()}
        />
      ) : subTab === 'pecl' ? (
        isSource ? (
          <PeclInstallForm runtimeId={runtimeId} busy={busy} onSubmitted={() => setSubTab('catalog')} />
        ) : (
          <EmptyState
            icon={Puzzle}
            title="pecl 扩展安装不可用"
            description="当前 PHP 为静态编译(static-php.dev),构建内不含 phpize/php-config,无法编译安装 pecl 扩展;如需 pecl,请使用源码编译方式安装 PHP。"
          />
        )
      ) : subTab === 'installed' ? (
        modulesQuery.isPending ? (
          <SkeletonRows rows={6} />
        ) : modulesQuery.isError ? (
          <ErrorState
            message={`已安装扩展加载失败:${modulesError}`}
            onRetry={() => void modulesQuery.refetch()}
          />
        ) : (
          <InstalledTable modules={modulesQuery.data.modules} />
        )
      ) : isSource ? (
        <SourceCatalogTable runtimeId={runtimeId} extensions={extQuery.data.extensions} busy={busy} />
      ) : modulesQuery.isPending ? (
        <SkeletonRows rows={6} />
      ) : modulesQuery.isError ? (
        <ErrorState
          message={`扩展列表加载失败:${modulesError}`}
          onRetry={() => void modulesQuery.refetch()}
        />
      ) : (
        <StaticCatalogTable modules={modulesQuery.data.modules} />
      )}
    </section>
  )
}

/** 安装列表(static):目录全量行,状态列由 php -m 实测比对得出,无安装入口。 */
function StaticCatalogTable({ modules }: { modules: string[] }) {
  const builtIn = new Set(modules.map((m) => m.toLowerCase()))

  return (
    <>
      <div className="overflow-x-auto rounded-lg border border-hairline">
        <DataTable
          data={[...CATALOG]}
          rowKey={(entry) => entry.name}
          className="w-full text-left text-xs"
          rowClassName="border-b border-hairline last:border-b-0"
          columns={[
            {
              id: 'name',
              header: '名称',
              accessor: (entry) => entry.name,
              headerClassName: 'px-3 py-2 font-medium',
              cellClassName: 'px-3 py-2 font-mono text-slate-900',
              cell: (entry) => entry.name,
            },
            {
              id: 'type',
              header: '类型',
              accessor: (entry) => entry.type,
              headerClassName: 'px-3 py-2 font-medium',
              cellClassName: 'px-3 py-2 text-slate-600',
              cell: (entry) => entry.type,
            },
            {
              id: 'desc',
              header: '说明',
              accessor: (entry) => entry.desc,
              headerClassName: 'px-3 py-2 font-medium',
              cellClassName: 'px-3 py-2 text-slate-500',
              cell: (entry) => entry.desc,
            },
            {
              id: 'status',
              header: '状态',
              accessor: (entry) => Number(entry.matches.some((m) => builtIn.has(m))),
              headerClassName: 'px-3 py-2 text-center font-medium',
              cellClassName: 'px-3 py-2 text-center',
              cell: (entry) =>
                entry.matches.some((m) => builtIn.has(m)) ? (
                  <span className="inline-flex items-center gap-1 font-medium text-blue-600" title="已在此 PHP 构建内">
                    <Check className="size-3.5" aria-hidden />
                    已内置
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 text-slate-400" title="未包含在此 PHP 构建内">
                    <X className="size-3.5" aria-hidden />
                    未内置
                  </span>
                ),
            },
            {
              id: 'actions',
              header: '操作',
              headerClassName: 'px-3 py-2 text-right font-medium',
              cellClassName: 'px-3 py-2 text-right',
              cell: (entry) =>
                entry.matches.some((m) => builtIn.has(m)) ? (
                  <span className="text-slate-400">已内置</span>
                ) : (
                  <span
                    className="cursor-not-allowed text-slate-400"
                    title="静态编译 PHP 不支持运行时安装扩展"
                  >
                    不支持
                  </span>
                ),
            },
          ]}
        />
      </div>
      <div className="rounded-lg border border-hairline p-4">
        <ul className="list-disc space-y-1 pl-4 text-xs leading-relaxed text-slate-500">
          <li>当前 PHP 为静态编译,扩展已在构建期内置;列表状态来自 <code className="font-mono">php -m</code> 实测。</li>
          <li>未内置扩展无法运行时安装;如需其他扩展组合,请改用源码编译方式重新安装 PHP。</li>
          <li>opcache 等已内置的缓存扩展请只启用其中一个,可在「配置修改」中开关,避免站点异常。</li>
        </ul>
      </div>
    </>
  )
}

/** 安装列表(source):注册表 + 自定义已装扩展,支持在线安装/卸载。 */
function SourceCatalogTable({
  runtimeId,
  extensions,
  busy,
}: {
  runtimeId: number
  extensions: PhpExtensionInfo[]
  busy: boolean
}) {
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { toast } = useToast()

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: qk.phpExtensions(runtimeId) })
    void queryClient.invalidateQueries({ queryKey: qk.phpModules(runtimeId) })
  }

  const installMutation = useMutation({
    mutationFn: (name: string) => api.installPhpExtension(runtimeId, name),
    onSuccess: (ref) => {
      toast('任务已创建', 'success')
      // 自动弹出任务日志跟随编译进度;busy 轮询 + invalidate 兜底刷新状态
      openLog(ref.taskId)
      invalidate()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
  })

  const uninstallMutation = useMutation({
    mutationFn: (name: string) => api.uninstallPhpExtension(runtimeId, name),
    onSuccess: (ref) => {
      toast('任务已创建', 'success')
      openLog(ref.taskId)
      invalidate()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '操作失败', 'error'),
  })

  const mutating = installMutation.isPending || uninstallMutation.isPending

  return (
    <>
      <div className="overflow-x-auto rounded-lg border border-hairline">
        {busy ? (
          <p className="flex items-center gap-1.5 border-b border-hairline bg-blue-500/5 px-3 py-2 text-xs text-accent-ink-hi">
            <Loader2 className="size-3.5 motion-safe:animate-spin" aria-hidden />
            有扩展任务进行中,操作暂不可用…
          </p>
        ) : null}
        <DataTable
          data={extensions}
          rowKey={(ext) => ext.name}
          className="w-full text-left text-xs"
          rowClassName="border-b border-hairline last:border-b-0"
          columns={[
            {
              id: 'name',
              header: '名称',
              accessor: (ext) => ext.name,
              headerClassName: 'px-3 py-2 font-medium',
              cellClassName: 'px-3 py-2 font-mono text-slate-900',
              cell: (ext) => ext.name,
            },
            {
              id: 'type',
              header: '类型',
              accessor: (ext) => ext.type,
              headerClassName: 'px-3 py-2 font-medium',
              cellClassName: 'px-3 py-2 text-slate-600',
              cell: (ext) => ext.type || '—',
            },
            {
              id: 'desc',
              header: '说明',
              accessor: (ext) => ext.desc,
              headerClassName: 'px-3 py-2 font-medium',
              cellClassName: 'px-3 py-2 text-slate-500',
              cell: (ext) => ext.desc || '—',
            },
            {
              id: 'status',
              header: '状态',
              accessor: (ext) => (ext.installed ? 2 : ext.supported ? 1 : 0),
              headerClassName: 'px-3 py-2 text-center font-medium',
              cellClassName: 'px-3 py-2 text-center',
              cell: (ext) =>
                ext.installed ? (
                  <span className="inline-flex items-center gap-1 font-medium text-blue-600" title="已安装,可卸载">
                    <Check className="size-3.5" aria-hidden />
                    已安装
                  </span>
                ) : ext.supported ? (
                  <span className="inline-flex items-center gap-1 text-slate-400" title="未安装,可在线安装">
                    <Circle className="size-3.5" aria-hidden />
                    未安装
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 text-slate-400" title="当前 PHP 版本不支持此扩展">
                    <X className="size-3.5" aria-hidden />
                    不支持此版本
                  </span>
                ),
            },
            {
              id: 'actions',
              header: '操作',
              headerClassName: 'px-3 py-2 text-right font-medium',
              cellClassName: 'px-3 py-2 text-right',
              cell: (ext) =>
                ext.installed ? (
                  <button
                    type="button"
                    title="创建卸载任务,进度在任务日志实时查看"
                    disabled={busy || mutating}
                    onClick={() => uninstallMutation.mutate(ext.name)}
                    className={cn(ACTION_BUTTON_BASE, 'text-danger-ink hover:text-red-500')}
                  >
                    {uninstallMutation.isPending && uninstallMutation.variables === ext.name ? (
                      <Loader2 className="size-3.5 motion-safe:animate-spin" aria-hidden />
                    ) : null}
                    卸载
                  </button>
                ) : ext.supported ? (
                  <button
                    type="button"
                    title="创建编译安装任务,耗时数分钟,进度在任务日志实时查看"
                    disabled={busy || mutating}
                    onClick={() => installMutation.mutate(ext.name)}
                    className={cn(ACTION_BUTTON_BASE, 'text-blue-600 hover:text-blue-700')}
                  >
                    {installMutation.isPending && installMutation.variables === ext.name ? (
                      <Loader2 className="size-3.5 motion-safe:animate-spin" aria-hidden />
                    ) : null}
                    安装
                  </button>
                ) : (
                  <span className="text-slate-400" title="当前 PHP 版本不支持此扩展">
                    —
                  </span>
                ),
            },
          ]}
        />
      </div>
      <div className="rounded-lg border border-hairline p-4">
        <ul className="list-disc space-y-1 pl-4 text-xs leading-relaxed text-slate-500">
          <li>扩展通过在线编译安装/卸载,任务排队执行,进度可在任务日志查看,完成后列表状态自动刷新。</li>
          <li>列表没有的扩展可用「pecl扩展安装」按包名自定义安装。</li>
          <li>opcache 等缓存扩展请只启用其中一个,可在「配置修改」中开关,避免站点异常。</li>
        </ul>
      </div>
    </>
  )
}

/** pecl 包名:小写字母、数字、下划线 */
const PECL_PACKAGE_RE = /^[a-z0-9_]+$/

/** pecl 自定义扩展安装表单(仅 source 编译可用;版本留空 = 最新版)。 */
function PeclInstallForm({
  runtimeId,
  busy,
  onSubmitted,
}: {
  runtimeId: number
  busy: boolean
  onSubmitted: () => void
}) {
  const queryClient = useQueryClient()
  const { openLog } = useTaskLog()
  const { toast } = useToast()
  const [pkg, setPkg] = useState('')
  const [version, setVersion] = useState('')
  const [error, setError] = useState<string | null>(null)

  const installMutation = useMutation({
    mutationFn: () => api.installPhpExtensionPecl(runtimeId, pkg.trim(), version.trim() || undefined),
    onSuccess: (ref) => {
      toast('任务已创建', 'success')
      // 自动弹出任务日志;切回安装列表可看到排队状态
      openLog(ref.taskId)
      void queryClient.invalidateQueries({ queryKey: qk.phpExtensions(runtimeId) })
      void queryClient.invalidateQueries({ queryKey: qk.phpModules(runtimeId) })
      setError(null)
      onSubmitted()
    },
    onError: (err) => {
      setError(err instanceof Error ? err.message : '提交失败')
    },
  })

  const submit = () => {
    setError(null)
    const name = pkg.trim()
    if (!name) {
      setError('请输入 pecl 包名')
      return
    }
    if (!PECL_PACKAGE_RE.test(name)) {
      setError('包名仅支持小写字母、数字与下划线')
      return
    }
    installMutation.mutate()
  }

  return (
    <div className="rounded-lg border border-hairline p-4">
      <div className="space-y-4">
        <TextField
          label="包名"
          name="pecl-package"
          placeholder="如 redis / yac"
          hint="pecl 包名,仅支持小写字母、数字与下划线"
          value={pkg}
          onChange={(e) => setPkg(e.target.value)}
        />
        <TextField
          label="版本(选填)"
          name="pecl-version"
          placeholder="留空自动取最新版"
          value={version}
          onChange={(e) => setVersion(e.target.value)}
        />
        {busy ? (
          <p className="text-xs text-slate-500">有扩展任务进行中,请等待完成后再提交。</p>
        ) : null}
        <FormError message={error} />
        <div className="flex justify-end">
          <Button
            variant="primary"
            loading={installMutation.isPending}
            disabled={busy}
            title="创建 pecl 编译安装任务,进度在任务日志实时查看"
            onClick={submit}
          >
            安装扩展
          </Button>
        </div>
      </div>
    </div>
  )
}

/** 已安装扩展:php -m 实测列表,类型/说明查目录,未知模块标「其他」。 */
function InstalledTable({ modules }: { modules: string[] }) {
  if (modules.length === 0) {
    return (
      <EmptyState
        icon={Puzzle}
        title="未检测到已安装扩展"
        description="若列表为空可能是查询异常,可点击右上角刷新重试"
      />
    )
  }

  return (
    <div className="overflow-x-auto rounded-lg border border-hairline">
      <DataTable
        data={modules}
        rowKey={(name) => name}
        className="w-full text-left text-xs"
        rowClassName="border-b border-hairline last:border-b-0"
        columns={[
          {
            id: 'name',
            header: '名称',
            accessor: (name) => name,
            headerClassName: 'px-3 py-2 font-medium',
            cellClassName: 'px-3 py-2 font-mono text-slate-900',
            cell: (name) => name,
          },
          {
            id: 'type',
            header: '类型',
            accessor: (name) => catalogEntryOf(name)?.type ?? '其他',
            headerClassName: 'px-3 py-2 font-medium',
            cellClassName: 'px-3 py-2 text-slate-600',
            cell: (name) => catalogEntryOf(name)?.type ?? '其他',
          },
          {
            id: 'desc',
            header: '说明',
            accessor: (name) => catalogEntryOf(name)?.desc ?? '—',
            headerClassName: 'px-3 py-2 font-medium',
            cellClassName: 'px-3 py-2 text-slate-500',
            cell: (name) => catalogEntryOf(name)?.desc ?? '—',
          },
        ]}
      />
    </div>
  )
}
