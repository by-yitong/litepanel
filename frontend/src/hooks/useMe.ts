import { useQuery } from '@tanstack/react-query'
import { api, qk } from '../api/client'

/**
 * 当前登录用户(id / username / role)。
 * 与 AppLayout 等共用同一 query key,react-query 自动去重与缓存。
 */
export function useMe() {
  const query = useQuery({ queryKey: qk.me, queryFn: api.me })
  return {
    me: query.data,
    isAdmin: query.data?.role === 'admin',
    isPending: query.isPending,
    error: query.error,
  }
}
