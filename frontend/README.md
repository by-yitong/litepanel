# LitePanel 前端

轻量服务器管理面板 LitePanel 的 Web 前端(React + Tailwind CSS v4 + Vite)。

## 开发

```bash
npm install
npm run dev     # 开发服务器,/api 代理到 http://localhost:8899
```

## 构建

```bash
npm run build   # tsc -b && vite build
```

## 技术栈

- React 19 + react-router-dom v6
- @tanstack/react-query v5(概览 5s 轮询、任务列表有运行中任务时 3s 轮询)
- Tailwind CSS v4(@tailwindcss/vite,无 UI 组件库,Dialog/Toast/Table 等自实现)
- recharts v2(概览页 CPU/内存历史面积图)
- lucide-react 图标

## 结构

```
src/
  api/        client.ts(fetch 封装)、types.ts(契约类型)、sse.ts(EventSource 封装)
  components/ 布局、LogViewer、ui/(Button/Badge/Card/Dialog/Drawer/Toast 等)
  pages/      setup / login / 概览 / 应用 / 应用详情 / 运行环境 / 任务 / 容器 / 设置
  lib/        格式化与状态标签映射
```

主题色 blue-600;语义状态色:运行中 emerald、错误 red、停止 slate。
