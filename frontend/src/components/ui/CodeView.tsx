/**
 * 共享代码/配置/日志查看组件:等宽纯文本 + 简单语法高亮。
 * - 主文字统一 text-slate-800(暗色近白 / 亮色近黑),不再用反转刻度低档(slate-200/300 在暗色是深灰,压黑底不可读)
 * - 分色:指令/关键字、变量 $xxx、字符串、数字/IP、注释;色值走 index.css 的 --color-code-*(亮暗各一套,柔和色)
 * - 背景 bg-slate-50 随主题翻转(暗 #2a2a2a / 亮近白),替代 bg-black/40(亮色下成中灰,两头文字都低对比)
 * - 分词为行级正则,无第三方高亮库;日志千行量级 useMemo 一次分词可承受
 */
import { useMemo, type ReactNode } from 'react'
import { cn } from '../../lib/format'

export type CodeLanguage = 'nginx' | 'log' | 'sql' | 'shell' | 'json' | 'ini' | 'plain'

const KEYWORDS = new Set([
  // nginx 常用指令(行首指令另有首词规则,这里覆盖行中出现的)
  'server', 'location', 'upstream', 'http', 'events', 'listen', 'server_name', 'root', 'index',
  'proxy_pass', 'proxy_set_header', 'rewrite', 'return', 'try_files', 'include', 'if', 'set',
  'ssl_certificate', 'ssl_certificate_key', 'access_log', 'error_log', 'add_header', 'expires',
  'client_max_body_size', 'fastcgi_pass', 'alias', 'deny', 'allow', 'auth_basic', 'gzip',
  // 通用 / shell / ini 值
  'true', 'false', 'null', 'on', 'off', 'yes', 'no', 'export', 'echo', 'curl', 'sudo', 'systemctl',
  // SQL
  'create', 'table', 'primary', 'key', 'not', 'auto_increment', 'default', 'unique', 'index',
  'foreign', 'references', 'constraint', 'check', 'varchar', 'int', 'integer', 'bigint', 'text',
  'datetime', 'timestamp', 'boolean', 'decimal', 'engine', 'charset', 'collate', 'comment',
  'select', 'from', 'where', 'insert', 'into', 'values', 'update', 'delete', 'drop', 'alter',
  // 日志级别 / HTTP 方法
  'info', 'debug', 'trace', 'notice', 'warn', 'warning', 'get', 'post', 'put', 'patch', 'head', 'options',
])

const ERROR_WORDS = new Set(['error', 'fatal', 'critical', 'panic', 'emerg', 'alert', 'crit', 'failed', 'exception'])

/** # 注释仅在配置类语言启用(日志/纯文本里 # 可能是锚点/编号,不吞整行);-- 注释仅 SQL */
function commentPattern(language: CodeLanguage): string {
  if (language === 'nginx' || language === 'shell') return String.raw`(?:^|\s)#.*$`
  if (language === 'ini') return String.raw`(?:^|\s)[#;].*$`
  if (language === 'sql') return String.raw`(?:^|\s)(?:#|--\s).*$`
  return String.raw`(?!)`
}

function tokenRegex(language: CodeLanguage): RegExp {
  return new RegExp(
    [
      `(?<comment>${commentPattern(language)})`,
      String.raw`(?<string>"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|` + '`(?:\\\\.|[^`\\\\])*`' + ')',
      String.raw`(?<variable>\$\{[^}]*\}|\$[A-Za-z_][\w]*|\$\d+|%[A-Za-z_][\w]*%)`,
      String.raw`(?<flag>(?<=\s)--?[A-Za-z][\w-]*)`,
      String.raw`(?<number>\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b|\b\d[\d_]*(?:\.\d+)?(?:ms|s|m|h|d|k|K|M|G|T|KB|MB|GB|%)?\b)`,
      String.raw`(?<word>[A-Za-z_][\w-]*)`,
    ].join('|'),
    'g',
  )
}

const TOKEN_CLASS: Record<string, string> = {
  comment: 'text-code-comment italic',
  string: 'text-code-string',
  variable: 'text-code-variable',
  flag: 'text-code-variable',
  number: 'text-code-number',
  keyword: 'font-medium text-code-keyword',
  error: 'font-medium text-danger-ink',
}

function wordClass(word: string, language: CodeLanguage, isFirstWord: boolean, rest: string): string | null {
  const lower = word.toLowerCase()
  if (ERROR_WORDS.has(lower)) return TOKEN_CLASS.error
  if (KEYWORDS.has(lower)) return TOKEN_CLASS.keyword
  // nginx/shell:行首首词即指令/命令名,未知指令也分色
  if (isFirstWord && (language === 'nginx' || language === 'shell')) return TOKEN_CLASS.keyword
  // ini/phpinfo:键名(后跟 = 或 =>);json:键名(后跟 :)
  if (language === 'ini' && isFirstWord && /^\s*(=>|=)/.test(rest)) return TOKEN_CLASS.keyword
  if (language === 'json' && /^\s*:/.test(rest)) return TOKEN_CLASS.keyword
  return null
}

/** 单行分词;inBlock 为跨行 /* *\/ 注释状态(就地读写) */
function highlightLine(line: string, language: CodeLanguage, state: { inBlock: boolean }, keyPrefix: string): ReactNode[] {
  const nodes: ReactNode[] = []
  let rest = line
  let seg = 0
  const push = (text: string, cls?: string | null) => {
    if (!text) return
    nodes.push(
      cls ? (
        <span key={`${keyPrefix}-${seg++}`} className={cls}>
          {text}
        </span>
      ) : (
        <span key={`${keyPrefix}-${seg++}`}>{text}</span>
      ),
    )
  }

  // 先剥块注释段,其余走行内分词
  while (rest.length > 0) {
    if (state.inBlock) {
      const end = rest.indexOf('*/')
      if (end === -1) {
        push(rest, TOKEN_CLASS.comment)
        return nodes
      }
      push(rest.slice(0, end + 2), TOKEN_CLASS.comment)
      rest = rest.slice(end + 2)
      state.inBlock = false
      continue
    }
    const start = rest.indexOf('/*')
    const chunk = start === -1 ? rest : rest.slice(0, start)
    if (chunk) highlightChunk(chunk, language, push)
    if (start === -1) break
    rest = rest.slice(start)
    state.inBlock = true
  }
  return nodes
}

function highlightChunk(
  chunk: string,
  language: CodeLanguage,
  push: (text: string, cls?: string | null) => void,
) {
  const re = tokenRegex(language)
  let last = 0
  let seenWord = false
  for (const match of chunk.matchAll(re)) {
    const idx = match.index ?? 0
    if (idx > last) push(chunk.slice(last, idx))
    const groups = match.groups ?? {}
    const kind = Object.keys(groups).find((k) => groups[k] !== undefined)
    const text = match[0]
    if (kind === 'word') {
      push(text, wordClass(text, language, !seenWord, chunk.slice(idx + text.length)))
      seenWord = true
    } else if (kind) {
      // 注释正则含前导空白,空白不染注释色
      if (kind === 'comment' && /^\s/.test(text)) {
        push(text[0])
        push(text.slice(1), TOKEN_CLASS.comment)
      } else {
        push(text, TOKEN_CLASS[kind])
      }
      if (kind !== 'comment') seenWord = true
    } else {
      push(text)
    }
    last = idx + text.length
  }
  if (last < chunk.length) push(chunk.slice(last))
}

/** 仅高亮后的行内节点(无 <pre> 外壳),供日志逐行、按钮内 SQL 等场景嵌入 */
export function HighlightedCode({ code, language = 'plain' }: { code: string; language?: CodeLanguage }) {
  const nodes = useMemo(() => {
    const state = { inBlock: false }
    const out: ReactNode[] = []
    code.split('\n').forEach((line, i) => {
      if (i > 0) out.push('\n')
      out.push(...highlightLine(line, language, state, `l${i}`))
    })
    return out
  }, [code, language])
  return <>{nodes}</>
}

export interface CodeViewProps {
  code: string
  language?: CodeLanguage
  /** 尺寸类(max-h / h 等);背景/内边距/圆角由组件统一,bare 时去掉 */
  className?: string
  /** 外层已提供背景与内边距(如日志滚动容器)时去掉自带底色/内边距/圆角 */
  bare?: boolean
  /** 默认折行;长行代码(如 curl 示例)可关掉改横滚 */
  wrap?: boolean
  /** 日志/phpinfo 长串无空格时强制断词(替代默认 break-words) */
  breakAll?: boolean
}

export function CodeView({ code, language = 'plain', className, bare = false, wrap = true, breakAll = false }: CodeViewProps) {
  return (
    <pre
      className={cn(
        'lp-scroll overflow-auto font-mono text-xs leading-relaxed text-slate-800',
        wrap ? (breakAll ? 'whitespace-pre-wrap break-all' : 'whitespace-pre-wrap break-words') : 'whitespace-pre',
        !bare && 'rounded-lg bg-slate-50 px-4 py-3',
        className,
      )}
    >
      <HighlightedCode code={code} language={language} />
    </pre>
  )
}
