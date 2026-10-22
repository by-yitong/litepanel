import { pgApi, pgQk } from '../../../api/database-pg'
import { DatabaseTable, type DatabaseRow } from '../DatabaseTable'

export interface PgDatabasesCardProps {
  serverId: number
  /** 普通用户建库自动加用户名前缀,对话框需提示实际库名 */
  isAdmin?: boolean
  /** 新建库弹窗开关(由页级工具栏「添加数据库」驱动) */
  createOpen: boolean
  onCreateClose: () => void
  /** v0.8:操作列「管理」进入表级管理层;未传则不渲染该按钮 */
  onManage?: (row: DatabaseRow) => void
}

/** 库管理区块(PostgreSQL):绑定 pgApi / pgQk 的 DatabaseTable 共用组件 */
export function PgDatabasesCard({ serverId, isAdmin = true, createOpen, onCreateClose, onManage }: PgDatabasesCardProps) {
  return (
    <DatabaseTable
      engine="pg"
      serverId={serverId}
      isAdmin={isAdmin}
      queryKey={pgQk.databases(serverId)}
      listDatabases={pgApi.listDatabases}
      createDatabase={pgApi.createDatabase}
      changeDatabasePassword={pgApi.changeDatabasePassword}
      dropDatabase={pgApi.dropDatabase}
      createOpen={createOpen}
      onCreateClose={onCreateClose}
      onManage={onManage}
    />
  )
}
