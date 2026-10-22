import type { ReactNode } from 'react'
import { Navigate } from 'react-router-dom'
import { useMe } from '../hooks/useMe'
import { Spinner } from './ui/Spinner'

/** admin-only 路由守卫:普通用户直达地址重定向回概览,角色加载中显示占位 */
export function RequireAdmin({ children }: { children: ReactNode }) {
  const { me, isAdmin, isPending } = useMe()
  if (isPending) {
    return (
      <div className="flex h-full min-h-64 items-center justify-center">
        <Spinner />
      </div>
    )
  }
  if (!me || !isAdmin) {
    return <Navigate to="/" replace />
  }
  return <>{children}</>
}
