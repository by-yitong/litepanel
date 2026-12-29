import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import App from './App'
import { TaskLogProvider } from './components/tasks/TaskLogContext'
import { ThemeProvider } from './components/ui/ThemeProvider'
import { ToastProvider } from './components/ui/Toast'
import './index.css'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
      // stale-while-revalidate:30 秒内切回页面直接用缓存秒显,过期后先显缓存再后台静默刷新;
      // gcTime 20 分钟保留离页数据,避免切走稍久回来又白屏等接口。
      // 实时类查询(监控/进程/日志/任务进度)各自覆盖 staleTime: 0 + refetchInterval,不受此默认拖慢。
      staleTime: 30_000,
      gcTime: 20 * 60_000,
    },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <ToastProvider>
          <TaskLogProvider>
            <BrowserRouter>
              <App />
            </BrowserRouter>
          </TaskLogProvider>
        </ToastProvider>
      </QueryClientProvider>
    </ThemeProvider>
  </StrictMode>,
)
