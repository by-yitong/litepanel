/**
 * PHP 管理弹窗 · phpinfo tab:php -i 全文渲染。
 * - 可滚动 <pre>(等宽、whitespace-pre-wrap、max-h 限制);
 * - 顶部关键字过滤输入框:前端本地按行过滤,useDeferredValue 降低大文本下受控输入的卡顿;
 * - 「复制」按钮复制原文全文。
 */
import { useQuery } from '@tanstack/react-query'
import { Copy, Info } from 'lucide-react'
import { useDeferredValue, useMemo, useState } from 'react'
import { api, qk } from '../../api/client'
import { Button } from '../../components/ui/Button'
import { ErrorState } from '../../components/ui/ErrorState'
import { Spinner } from '../../components/ui/Spinner'
import { useToast } from '../../components/ui/Toast'
import { copyText } from '../../lib/clipboard'

export function PhpInfoTab({ runtimeId }: { runtimeId: number }) {
  const { toast } = useToast()
  const [keyword, setKeyword] = useState('')

  const infoQuery = useQuery({
    queryKey: qk.phpInfo(runtimeId),
    queryFn: () => api.phpInfo(runtimeId),
    staleTime: 5 * 60_000,
  })

  const raw = infoQuery.data?.raw ?? ''
  // 输入保持响应,重过滤延迟一档(php -i 全文较大)
  const deferredKeyword = useDeferredValue(keyword)
  const filtered = useMemo(() => {
    const kw = deferredKeyword.trim().toLowerCase()
    if (!kw) return raw
    return raw
      .split('\n')
      .filter((line) => line.toLowerCase().includes(kw))
      .join('\n')
  }, [raw, deferredKeyword])

  const rawLineCount = raw === '' ? 0 : raw.split('\n').length
  const filteredLineCount = filtered === '' ? 0 : filtered.split('\n').length

  const copy = async () => {
    try {
      await copyText(raw)
      toast('已复制到剪贴板', 'success')
    } catch {
      toast('复制失败,请手动选择文本复制', 'error')
    }
  }

  if (infoQuery.isPending) {
    return (
      <div className="flex items-center justify-center py-10">
        <Spinner label="正在获取 phpinfo" />
      </div>
    )
  }
  if (infoQuery.isError) {
    return (
      <ErrorState
        message={`phpinfo 获取失败:${infoQuery.error instanceof Error ? infoQuery.error.message : '未知错误'}`}
        onRetry={() => void infoQuery.refetch()}
      />
    )
  }

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <input
          value={keyword}
          onChange={(e) => setKeyword(e.target.value)}
          placeholder="按关键字过滤行,如 memory_limit"
          aria-label="过滤 phpinfo 内容"
          className="lp-input h-9 w-64"
        />
        <span className="text-xs text-slate-400">
          {deferredKeyword.trim() ? `匹配 ${filteredLineCount} 行` : `共 ${rawLineCount} 行`}
        </span>
        <span className="flex-1" />
        <Button size="sm" variant="secondary" onClick={() => void copy()} disabled={!raw}>
          <Copy className="size-3.5" />
          复制
        </Button>
      </div>
      <pre className="lp-scroll max-h-[46vh] overflow-auto whitespace-pre-wrap break-all rounded-lg bg-black/40 px-4 py-3 font-mono text-xs leading-relaxed text-slate-200">
        {filtered || (
          <span className="flex h-full flex-col items-center justify-center gap-2 font-sans text-slate-500">
            <Info className="size-5" aria-hidden />
            {deferredKeyword.trim() ? '无匹配行' : 'phpinfo 内容为空'}
          </span>
        )}
      </pre>
    </section>
  )
}
