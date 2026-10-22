/**
 * 文件编辑器语言识别:文件名 / 扩展名 → CodeMirror 语言扩展。
 * 全部条目为模块级单例(扩展是可复用的不可变值),避免每次渲染重建数组;
 * go / shell / yaml 等无官方 v6 包的语言经 StreamLanguage 桥接 legacy 模式。
 */
import { css } from '@codemirror/lang-css'
import { html } from '@codemirror/lang-html'
import { javascript } from '@codemirror/lang-javascript'
import { json } from '@codemirror/lang-json'
import { markdown } from '@codemirror/lang-markdown'
import { php } from '@codemirror/lang-php'
import { python } from '@codemirror/lang-python'
import { sql } from '@codemirror/lang-sql'
import { xml } from '@codemirror/lang-xml'
import { c, cpp } from '@codemirror/legacy-modes/mode/clike'
import { dockerFile } from '@codemirror/legacy-modes/mode/dockerfile'
import { go } from '@codemirror/legacy-modes/mode/go'
import { lua } from '@codemirror/legacy-modes/mode/lua'
import { properties } from '@codemirror/legacy-modes/mode/properties'
import { rust } from '@codemirror/legacy-modes/mode/rust'
import { shell } from '@codemirror/legacy-modes/mode/shell'
import { toml } from '@codemirror/legacy-modes/mode/toml'
import { yaml } from '@codemirror/legacy-modes/mode/yaml'
import { StreamLanguage } from '@codemirror/language'
import type { Extension } from '@codemirror/state'
import { baseName } from './paths'

export interface EditorLanguage {
  /** 工具栏徽章展示名 */
  label: string
  /** CodeMirror 语言扩展;纯文本为空数组 */
  extensions: Extension[]
}

/** 兜底:未匹配扩展名时不传语言扩展,按纯文本编辑 */
const PLAIN_TEXT: EditorLanguage = { label: '文本', extensions: [] }

const JS: EditorLanguage = { label: 'JavaScript', extensions: [javascript({ jsx: true })] }
const TS: EditorLanguage = { label: 'TypeScript', extensions: [javascript({ jsx: true, typescript: true })] }
const JSON_LANG: EditorLanguage = { label: 'JSON', extensions: [json()] }
const HTML_LANG: EditorLanguage = { label: 'HTML', extensions: [html()] }
const CSS_LANG: EditorLanguage = { label: 'CSS', extensions: [css()] }
const PHP: EditorLanguage = { label: 'PHP', extensions: [php({ plain: true })] }
const PYTHON: EditorLanguage = { label: 'Python', extensions: [python()] }
const SQL: EditorLanguage = { label: 'SQL', extensions: [sql()] }
const XML_LANG: EditorLanguage = { label: 'XML', extensions: [xml()] }
const MARKDOWN: EditorLanguage = { label: 'Markdown', extensions: [markdown()] }
const GO: EditorLanguage = { label: 'Go', extensions: [StreamLanguage.define(go)] }
const SHELL: EditorLanguage = { label: 'Shell', extensions: [StreamLanguage.define(shell)] }
const YAML: EditorLanguage = { label: 'YAML', extensions: [StreamLanguage.define(yaml)] }
const TOML: EditorLanguage = { label: 'TOML', extensions: [StreamLanguage.define(toml)] }
const INI: EditorLanguage = { label: 'INI', extensions: [StreamLanguage.define(properties)] }
const DOCKER: EditorLanguage = { label: 'Dockerfile', extensions: [StreamLanguage.define(dockerFile)] }
const C: EditorLanguage = { label: 'C', extensions: [StreamLanguage.define(c)] }
const CPP: EditorLanguage = { label: 'C++', extensions: [StreamLanguage.define(cpp)] }
const LUA: EditorLanguage = { label: 'Lua', extensions: [StreamLanguage.define(lua)] }
const RUST: EditorLanguage = { label: 'Rust', extensions: [StreamLanguage.define(rust)] }

/** 扩展名(小写)→ 语言 */
const BY_EXTENSION: Readonly<Record<string, EditorLanguage>> = {
  js: JS,
  jsx: JS,
  mjs: JS,
  ts: TS,
  tsx: TS,
  json: JSON_LANG,
  html: HTML_LANG,
  htm: HTML_LANG,
  css: CSS_LANG,
  scss: CSS_LANG,
  less: CSS_LANG,
  php: PHP,
  py: PYTHON,
  sql: SQL,
  xml: XML_LANG,
  svg: XML_LANG,
  md: MARKDOWN,
  go: GO,
  sh: SHELL,
  bash: SHELL,
  yml: YAML,
  yaml: YAML,
  toml: TOML,
  conf: INI,
  ini: INI,
  c: C,
  h: C,
  cpp: CPP,
  hpp: CPP,
  lua: LUA,
  rs: RUST,
}

/** 特殊文件名(小写精确匹配)→ 语言:Dockerfile 等无常规扩展名的文件 */
const BY_FILENAME: Readonly<Record<string, EditorLanguage>> = {
  dockerfile: DOCKER,
}

/** 按路径识别编辑语言:先匹配完整文件名,再按末段扩展名;未命中返回纯文本 */
export function editorLanguageFor(path: string): EditorLanguage {
  const name = baseName(path).toLowerCase()
  if (name in BY_FILENAME) return BY_FILENAME[name]
  const dot = name.lastIndexOf('.')
  if (dot === -1) return PLAIN_TEXT
  return BY_EXTENSION[name.slice(dot + 1)] ?? PLAIN_TEXT
}
