import { Cable, RefreshCw, ServerCog } from 'lucide-react'
import { Badge, StatusDot } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'

/** 父组件下传的连接测试查询切片(查询由 tab 层发起,弹窗自身不发请求) */
export interface ServerTestState {
  data?: { version?: string }
  isPending: boolean
  isError: boolean
  isFetching: boolean
  refetch: () => void
}

export interface ServerInfoDialogProps {
  open: boolean
  /** 弹窗标题(如「MySQL 服务」「PostgreSQL 服务」) */
  title: string
  description?: string
  /** 接入方式文案(serverKindMeta[server.kind]?.label) */
  kindLabel: string
  /** 地址(serverTarget / pgServerTarget 结果) */
  target: string
  /** 用户名;空串展示为「—」 */
  username: string
  test: ServerTestState
  onClose: () => void
  /** 传入才渲染「连接信息」按钮(仅本机入口由调用方决定) */
  onOpenConnInfo?: () => void
  /** 传入才渲染「管理远程数据库」按钮(admin;进入服务器网格层) */
  onManageRemote?: () => void
}

/**
 * 数据库服务详情弹窗(工具栏名称+状态圆点胶囊点击进入,MySQL / PostgreSQL 共用):
 * 运行状态 / 版本 / 地址 + 接入方式 / 用户名,附「测试连接」「连接信息」「管理远程数据库」操作。
 * 数据来自父组件下传的 test 查询(与 chip 共用同一缓存)。
 */
export function ServerInfoDialog({
  open,
  title,
  description,
  kindLabel,
  target,
  username,
  test,
  onClose,
  onOpenConnInfo,
  onManageRemote,
}: ServerInfoDialogProps) {
  return (
    <Dialog open={open} title={title} description={description} onClose={onClose} widthClassName="max-w-xl">
      <div className="space-y-4">
        <dl className="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-3">
          <div>
            <dt className="text-xs text-slate-500">运行状态</dt>
            <dd className="mt-1">
              {test.isPending ? (
                <Badge tone="slate">检测中</Badge>
              ) : test.isError ? (
                <Badge tone="red">连接失败</Badge>
              ) : (
                <Badge tone="blue">
                  <StatusDot tone="blue" pulse />
                  运行中
                </Badge>
              )}
            </dd>
          </div>
          <div>
            <dt className="text-xs text-slate-500">版本</dt>
            <dd className="mt-1 font-mono text-xs text-slate-700">
              {test.isError ? '—' : test.data?.version || '—'}
            </dd>
          </div>
          <div>
            <dt className="text-xs text-slate-500">地址</dt>
            <dd className="mt-1 font-mono text-xs text-slate-700">{target}</dd>
          </div>
        </dl>
        <div className="space-y-1.5 pt-3">
          <p className="truncate text-xs text-slate-500" title={kindLabel}>
            <span className="text-slate-400">接入方式:</span>
            {kindLabel}
          </p>
          <p className="truncate font-mono text-xs text-slate-500">
            <span className="text-slate-400">用户名:</span>
            {username || '—'}
          </p>
        </div>
        <div className="flex flex-wrap gap-2 pt-3">
          <Button
            size="sm"
            variant="secondary"
            loading={test.isFetching}
            onClick={() => void test.refetch()}
          >
            <RefreshCw className="size-3.5" />
            测试连接
          </Button>
          {onManageRemote ? (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                onClose()
                onManageRemote()
              }}
            >
              <ServerCog className="size-3.5" />
              管理远程数据库
            </Button>
          ) : null}
          {onOpenConnInfo ? (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                onClose()
                onOpenConnInfo()
              }}
            >
              <Cable className="size-3.5" />
              连接信息
            </Button>
          ) : null}
        </div>
      </div>
    </Dialog>
  )
}
