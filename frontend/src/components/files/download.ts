/**
 * 文件下载到本地:blob → 隐藏 <a download> 触发浏览器保存。
 * 抽自 FilesPage.handleDownload,供页面与编辑器文件栏共用;失败抛错由调用方 toast。
 */
import { filesApi } from '../../api/files'
import { baseName } from './paths'

export async function downloadFileToDisk(path: string): Promise<void> {
  const blob = await filesApi.download(path)
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = baseName(path)
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  URL.revokeObjectURL(url)
}
