# Design — LitePanel

锁定的设计系统。每次页面重设计/新增页面前先读本文件,不要按页重新发明;系统需要生长时
修订本文件,而非页面内局部覆盖。(产品与架构文档在 `docs/design.md`,与本文件分工不同。)

## Genre

modern-minimal(infra / dev-tool 仪表盘;冷静白 + 单一电蓝锚色,Stripe/Linear 一派)

## 宏结构族

- App 页(概览/应用/站点/运行环境/任务/容器/设置):**Dashboard Workbench**——
  仪表盘卡片网格(圆角 + 细描边 + 浅阴影),页头 h1 + 副述,卡片内表格/指标/表单。
- 认证页(登录/初始化):**分屏卡**——左侧石墨品牌栏(≥md)+ 右侧白色表单卡。

## 主题(Obsidian 深色 / Paper 浅色,可切换)

默认深色 Obsidian(参考深色调性卡片 UI:近黑底、卡片浮起、无重描边、大圆角);
`html[data-theme='light']` 切换到 Paper 浅色。实现:工具类全部引用 `var(--color-*)`,
浅色只需在覆盖块里重定义令牌——slate 刻度回到原值、语义墨色换深档,组件层零改动。

| 令牌 | Obsidian(dark) | Paper(light) |
|---|---|---|
| `--color-canvas` | oklch(0.152 0.012 262) 页面底 | oklch(0.968 0.003 247.9) |
| `--color-surface` | oklch(0.21 0.014 262) 卡片面 | 白 |
| `--color-chrome` | oklch(0.129 0.012 265.8) 侧栏(**两主题恒暗**) | 同左 |
| `--color-accent-ink` | blue-400(暗底强调文字) | blue-600 |
| `--color-ok/danger/info-ink` | emerald/red/cyan 亮档 | emerald-700/red-600/cyan-700 深档 |
| `--color-raised/-hover/-active` | 白 5%/10%/15%(次按钮、选中片) | 白/slate-50/slate-100 |
| `--color-hairline / field / skeleton` | 白 10% 系 | slate-200/白 系 |
| `--color-on-chrome-*` | 固定(chrome 恒暗,不随主题翻转) | 同左 |

规则:
- **无边界原则:全站禁用 border / divide / 装饰性 ring**。结构分层只靠表面色阶
  (canvas < surface < raised)与间距;输入框、次按钮、徽章、弹窗、表格行一律无描边。
  选中态用实底填充(bg-blue-600 text-white),不靠边框。唯一保留:焦点环
  (`focus-visible:outline` / 输入 `focus:ring`,可访问性硬要求,仅聚焦时出现)。
- 语义状态色 emerald/red/slate/cyan 徽章化 15% 透明底;**底色透明度两主题通用**,
  **文字一律用 ink 令牌**(text-ok-ink / text-danger-ink / text-accent-ink 等),禁止
  在组件里写死 `text-blue-300/400` 这类主题锁定的档位。
- chrome 表面(侧栏、登录品牌栏)上的前景用 `on-chrome-*` 固定令牌。
- 终端/代码块恒纯黑(`bg-black` 系),两主题不变。
- 切换:`ThemeProvider` 写 `html[data-theme]` + localStorage(`litepanel-theme`),
  index.html 头部脚本渲染前同步防闪;图表色因 SVG 属性不吃 CSS 变量,按主题取两套常量。
- 硬约束:禁紫色、琥珀/橙黄;绿色仅作"运行中"语义色;blue 一族是唯一主题色。

## Typography

- 全部系统栈(自托管离线友好,不引入 webfont 依赖):
  sans = ui-sans-serif → system-ui → PingFang SC → Microsoft YaHei → Noto Sans CJK SC;
  mono = ui-monospace → SFMono → Menlo → Consolas。
- 显示语气靠字重与排布:h1/卡片标题 600 + `tracking-tight`;数值一律 `tabular-nums`。
- 页头 h1:text-xl;卡片/弹窗标题:text-sm / text-base。禁斜体标题。

## 间距与圆角

- 4pt Tailwind 间距刻度;内容区**全宽流动不设 max-w 上限**(表格/列表贴边撑满,参考
  宝塔式密度),页边距 p-4 / lg:px-6 lg:py-5。
- 圆角声音:卡片/弹窗面板 **rounded-xl(12px,参考卡片的柔和比例)**;输入/按钮/图标
  芯片/内嵌小卡 rounded-lg(8px);徽章 rounded-full。
- 页头 h1:text-2xl 600 tracking-tight(参考图的大标题存在感);卡片/弹窗标题 text-sm / text-base。

## 响应式(移动适配)

- 断点:**lg(1024px)为导航分界**。≥lg:墨色侧栏 w-60 常驻(单态);<lg:侧栏隐藏,
  顶栏汉堡按钮 + 左滑导航抽屉(`lp-nav-panel`,bg-chrome + on-chrome 令牌,active 仍
  blue-600 实底;点导航项 / 遮罩 / Esc 关闭,跳转等退场动画结束后再路由)。
- 移动顶栏(<lg):汉堡 + LitePanel 标题 + 任务徽标(衬 chrome 底片保持 on-chrome 令牌成立)
  + 主题切换 + 头像 + 图标化退出;用户名 / 身份徽章自 sm 起恢复,桌面仍为文字退出按钮。
- 触控:`@custom-variant pointer-coarse` 下 `.lp-icon-btn`(IconButton / IconLink / TasksBadge
  已挂)命中区 ≥40×40,细指针密度不变;功能不得 hover-only(无 hover 处须有 title / aria-label
  或触屏等价入口)。
- 表格窄屏保持容器内横向滚动(`overflow-x-auto`),**不卡片化**;`lp-table` 带 `min-w-max`,
  窄屏允许表格撑开超出容器(列宽不被压缩),次要列最多隐藏 1–2 列
  (`hidden sm:table-cell`,表头与数据列必须成对同步);Button 文字一律 `whitespace-nowrap`。
- 弹窗(`ui/Dialog`)<sm 全屏展示(贴边无圆角、`h-dvh`),≥sm 恢复居中卡片;
  ConfirmDialog / FileEditorModal 自管弹层不在此列。
- viewport 含 `viewport-fit=cover`;左滑抽屉计入 `env(safe-area-inset-left/bottom)`。

## Motion

- 仅 `transition-colors`(120–200ms);进度条 transform: scaleX;状态点 motion-safe 呼吸。
- 模态/浮层动效(Radix data-state 驱动,类名在 index.css):遮罩 lp-overlay 淡入淡出、弹窗 lp-dialog-panel(上浮+缩放)、抽屉 lp-drawer-panel(右滑)、下拉 lp-pop-panel、通知 lp-toast-panel、气泡 lp-tooltip;全部仅动 transform/opacity,`prefers-reduced-motion` 降级为 ≤100ms 纯淡入淡出。
- 无滚动 reveal、无 overshoot;`prefers-reduced-motion` 下脉冲即止。

## 交互原语层

- 行为层统一用 `radix-ui`(统一包,headless):Dialog/AlertDialog、Toast、Select、Switch、Checkbox、Progress、Tabs、Tooltip;视觉仍由本文件令牌控制,封装在 `src/components/ui/*`(Select/Tabs/Tooltip/Checkbox 为薄封装,Dialog/Drawer/ConfirmDialog/Toast/Field(SelectField)/Switch 内部 Radix 化、对外 API 冻结)。
- 新增交互控件时优先从 radix-ui 取原语再套令牌样式;无边界铁律对原语同样生效(焦点环与 aria-invalid 环除外)。

## 微交互立场

- 静默成功:仅在后台任务创建(带「前往任务中心」)、取消请求确认、原地保存确认时用 toast。
- 悬停提示 800ms / 焦点 0ms;focus-visible 双像素描边即时出现,不做动画。

## CTA 声音

- 主:blue-600 实底白字 shadow-xs(active blue-800)。
- 次:白底 slate-300 描边。危险:白底红描边红字。幽灵:纯文字 hover 浅底。

## 页面配额

- App 页禁止 hero 装饰/插画/渐变/玻璃拟态——功能即页面。
- 认证页品牌栏为唯一品牌表达位:纯墨色平面 + blue-600 芯片点缀,无渐变光晕。

## 必须共享

墨色侧栏与品牌芯片、blue-600 锚色及占比、系统字体栈、CTA 声音、卡片圆角/描边/阴影
三件套、页头 h1 节奏(text-xl 600 tracking-tight + text-sm slate-500 副述)。

## 允许差异

App 页内卡片排布(指标行/图表跨度/两栏)按数据自由;宏结构族内不换族。

## Exports · Tailwind v4 @theme

```css
@theme {
  --color-canvas: oklch(0.152 0.012 262);   /* 页面底 */
  --color-surface: oklch(0.21 0.014 262);   /* 卡片面 */
  --color-chrome: oklch(0.129 0.012 265.8); /* 侧栏墨色 */
  --color-accent: oklch(0.546 0.245 262.9); /* blue-600 */
}
```

slate 全刻度在 `frontend/src/index.css` 中反转为深色蓝灰(11 档),其余色/字/距直接
引用 Tailwind 调色板名,不另造平行令牌。
