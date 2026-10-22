import { dbApi, dbQk } from '../../api/database'
import { DatabaseTable, type DatabaseRow } from './DatabaseTable'

export interface DatabasesCardProps {
  serverId: number
  /** v0.6:普通用户建库自动加用户名前缀,对话框需提示实际库名 */
  isAdmin?: boolean
  /** 新建库弹窗开关(由页级工具栏「添加数据库」驱动) */
  createOpen: boolean
  onCreateClose: () => void
  /** v0.8:操作列「管理」进入表级管理层;未传则不渲染该按钮 */
  onManage?: (row: DatabaseRow) => void
}

/** 库管理区块(MySQL):绑定 dbApi / dbQk 的 DatabaseTable 共用组件 */
export function DatabasesCard({ serverId, isAdmin = true, createOpen, onCreateClose, onManage }: DatabasesCardProps) {
  return (
    <DatabaseTable
      engine="mysql"
      serverId={serverId}
      isAdmin={isAdmin}
      queryKey={dbQk.databases(serverId)}
      listDatabases={dbApi.listDatabases}
      createDatabase={dbApi.createDatabase}
      changeDatabasePassword={dbApi.changeDatabasePassword}
      dropDatabase={dbApi.dropDatabase}
      createOpen={createOpen}
      onCreateClose={onCreateClose}
      onManage={onManage}
    />
  )
}
