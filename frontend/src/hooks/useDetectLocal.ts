import { useQuery } from '@tanstack/react-query'
import { dbQk, detectLocal } from '../api/database'

/**
 * 本机数据库端口探测(MySQL / PostgreSQL / Redis)。
 * 三个 tab 共用同一 query key → 一次会话只探测一次(staleTime 30s);
 * enabled 由调用方控制:仅 admin 且服务器列表已加载、且该类型尚无 local 记录时才探测。
 * 探测失败静默(不渲染提示卡),不阻塞页面。
 */
export function useDetectLocal(enabled: boolean) {
  return useQuery({
    queryKey: dbQk.detectLocal,
    queryFn: detectLocal,
    enabled,
    staleTime: 30_000,
    retry: 1,
  })
}
