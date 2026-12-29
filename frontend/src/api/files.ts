/**
 * 文件管理器 API 封装(契约:docs/api/files.md,全部 15 个接口)。
 * 复用 client 的 apiRequest(JSON / FormData 自动处理)与 apiBlob(下载)。
 */
import { apiBlob, apiRequest } from './client'

/** 目录条目(list 返回;size 目录恒为 0,mode 为 drwxr-xr-x 形式) */
export interface FileEntry {
  name: string
  size: number
  isDir: boolean
  mode: string
  /** RFC3339 字符串 */
  modTime: string
}

export interface FileListResult {
  path: string
  entries: FileEntry[]
}

export interface FileContentResult {
  path: string
  size: number
  content: string
  binary: boolean
}

/** 搜索条目(有界搜索,命中条目含完整 path) */
export interface FileSearchEntry {
  path: string
  size: number
  isDir: boolean
}

export interface FileSearchResult {
  entries: FileSearchEntry[]
}

/** 变更类操作的统一返回 */
export interface FilesOkResult {
  ok: boolean
}

/** 查询键:list 按目录、content 按文件、search 按根目录+关键字 */
export const filesQk = {
  list: (path: string) => ['files', 'list', path] as const,
  /** 前缀键:任一写操作后失效全部目录列表 */
  allLists: ['files', 'list'] as const,
  content: (path: string) => ['files', 'content', path] as const,
  search: (root: string, q: string) => ['files', 'search', root, q] as const,
  /** 前缀键:写操作后失效全部搜索结果(否则删/改名后搜索页仍显旧条目) */
  allSearches: ['files', 'search'] as const,
}

function withPath(endpoint: string, path: string): string {
  return `${endpoint}?path=${encodeURIComponent(path)}`
}

function post<T>(endpoint: string, body: unknown): Promise<T> {
  return apiRequest<T>(endpoint, { method: 'POST', body: JSON.stringify(body) })
}

export const filesApi = {
  list: (path: string) => apiRequest<FileListResult>(withPath('/files/list', path)),
  readContent: (path: string) => apiRequest<FileContentResult>(withPath('/files/content', path)),
  saveContent: (path: string, content: string) =>
    apiRequest<FilesOkResult>('/files/content', { method: 'PUT', body: JSON.stringify({ path, content }) }),
  mkdir: (path: string) => post<FilesOkResult>('/files/mkdir', { path }),
  create: (path: string) => post<FilesOkResult>('/files/create', { path }),
  rename: (path: string, newPath: string) => post<FilesOkResult>('/files/rename', { path, newPath }),
  copy: (src: string, dst: string) => post<FilesOkResult>('/files/copy', { src, dst }),
  move: (src: string, dst: string) => post<FilesOkResult>('/files/move', { src, dst }),
  /** 删除:默认移入回收站可在回收站恢复;permanent=true 跳过回收站彻底删除 */
  remove: (paths: string[], permanent = false) => post<FilesOkResult>('/files/delete', { paths, permanent }),
  chmod: (paths: string[], mode: string) => post<FilesOkResult>('/files/chmod', { paths, mode }),
  compress: (paths: string[], dest: string) => post<FilesOkResult>('/files/compress', { paths, dest }),
  extract: (src: string, dest: string) => post<FilesOkResult>('/files/extract', { src, dest }),
  download: (path: string) => apiBlob(withPath('/files/download', path)),
  /** multipart 上传:单文件走 file 字段,多文件走 files[] 字段 */
  upload: (dir: string, files: File[]) => {
    const form = new FormData()
    form.append('dir', dir)
    if (files.length === 1) {
      form.append('file', files[0])
    } else {
      for (const file of files) form.append('files[]', file)
    }
    return apiRequest<FilesOkResult>('/files/upload', { method: 'POST', body: form })
  },
  search: (path: string, q: string) =>
    apiRequest<FileSearchResult>(
      `/files/search?path=${encodeURIComponent(path)}&q=${encodeURIComponent(q)}`,
    ),
}
