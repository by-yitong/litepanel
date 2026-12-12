import { lazy, Suspense } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import { AppLayout } from './components/AppLayout'
import { RequireAuth } from './components/RequireAuth'
import { Spinner } from './components/ui/Spinner'

// 路由级代码分割:recharts 等重依赖只随对应页面加载
const SetupPage = lazy(() => import('./pages/SetupPage'))
const LoginPage = lazy(() => import('./pages/LoginPage'))
const DashboardPage = lazy(() => import('./pages/DashboardPage'))
const AppDetailPage = lazy(() => import('./pages/AppDetailPage'))
const SitesPage = lazy(() => import('./pages/SitesPage'))
const RuntimesPage = lazy(() => import('./pages/RuntimesPage'))
const LogsPage = lazy(() => import('./pages/LogsPage'))
const SettingsPage = lazy(() => import('./pages/SettingsPage'))
// v0.2 六大功能页面
const FilesPage = lazy(() => import('./pages/FilesPage'))
const CronsPage = lazy(() => import('./pages/CronsPage'))
const DatabasesPage = lazy(() => import('./pages/DatabasesPage'))
const TerminalPage = lazy(() => import('./pages/TerminalPage'))
const FirewallPage = lazy(() => import('./pages/FirewallPage'))
// WAF(Web 应用防火墙):概览 / 防护事件 / 全局设置
const WafPage = lazy(() => import('./pages/WafPage'))
const StorePage = lazy(() => import('./pages/StorePage'))
// v0.10 Docker 中心(原 /containers 页面并入其「容器」tab)
const DockerPage = lazy(() => import('./pages/DockerPage'))
// 系统进程管理(admin-only)
const ProcessesPage = lazy(() => import('./pages/ProcessesPage'))
// 回收站(文件 / 数据库删除条目的恢复与彻底删除)
const TrashPage = lazy(() => import('./pages/TrashPage'))

function PageFallback() {
  return (
    <div className="flex h-full min-h-64 items-center justify-center">
      <Spinner />
    </div>
  )
}

export default function App() {
  return (
    <Suspense fallback={<PageFallback />}>
      <Routes>
        <Route path="/setup" element={<SetupPage />} />
        <Route path="/login" element={<LoginPage />} />
        <Route
          element={
            <RequireAuth>
              <AppLayout />
            </RequireAuth>
          }
        >
          <Route path="/" element={<DashboardPage />} />
          {/* v0.10.1:「应用」页移除(本地进程应用收编进站点页);深链重定向,/apps/:id 详情保留 */}
          <Route path="/apps" element={<Navigate to="/sites" replace />} />
          <Route path="/apps/:id" element={<AppDetailPage />} />
          <Route path="/store" element={<StorePage />} />
          <Route path="/sites" element={<SitesPage />} />
          <Route path="/logs" element={<LogsPage />} />
          <Route path="/settings" element={<SettingsPage />} />
          {/* v0.6 开放页面:数据与路径隔离由后端按角色处理 */}
          <Route
            path="/files"
            element={<FilesPage />}
          />
          <Route
            path="/trash"
            element={<TrashPage />}
          />
          <Route
            path="/databases"
            element={<DatabasesPage />}
          />
          <Route
            path="/runtimes"
            element={<RuntimesPage />}
          />
          <Route
            path="/terminal"
            element={<TerminalPage />}
          />
          <Route
            path="/crons"
            element={<CronsPage />}
          />
          <Route
            path="/docker"
            element={<DockerPage />}
          />
          {/* 进程管理(admin-only;非 admin 访问页面内操作隐藏,接口侧 403 兜底) */}
          <Route
            path="/processes"
            element={<ProcessesPage />}
          />
          {/* v0.10:旧 /containers 深链兼容,重定向到 Docker 页容器 tab */}
          <Route
            path="/containers"
            element={<Navigate to="/docker?tab=containers" replace />}
          />
          <Route
            path="/waf"
            element={<WafPage />}
          />
          <Route
            path="/firewall"
            element={<FirewallPage />}
          />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Suspense>
  )
}
