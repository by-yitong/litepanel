# LitePanel 轻量面板

参考 [1Panel](https://github.com/1Panel-dev/1Panel) 的轻量服务器管理面板:Go + Gin + GORM 后端,React + Tailwind 前端,单二进制部署。

## 功能(v0.1)

- **应用管理**:两种运行模式统一管理——Docker(镜像/端口/卷/环境变量,后台拉取并创建容器)与本地运行(面板托管子进程,指定命令/工作目录/运行环境);启动/停止/重启/卸载,SSE 实时日志
- **站点管理**(v0.3):基于 Nginx——未安装时站点页门控引导(安装弹窗实时日志,经系统包管理器安装 nginx+certbot,装完按钮变版本号);站点页顶部类型 tab(全部 / 静态 / PHP / Node / Go / Python / Java / Docker / 反向代理)兼做列表筛选与建站默认类型;静态站自动创建 `/home/<用户名>/www/<域名>` 根目录与占位 index.html;自动生成 nginx.conf 并热加载;HTTPS 三模式(certbot HTTP-01 自动证书 / 仅 HTTP / 手动导入证书);创建时域名解析检测
- **运行环境**:Node.js / Python / Java / Go / PHP 官方包**原生安装到系统**(非 Docker),版本管理、默认版本切换、依赖命令执行(npm/pip/go 或自定义命令);PHP 支持多版本并存——php-fpm 按版本多实例(unix socket),每个 PHP 站点可选自己的版本
- **文件管理**(v0.2 六模块):目录浏览/上传下载/编辑/复制移动/压缩解压/搜索;普通用户锁定在自己家目录 `/home/<用户名>/` 内(v0.6)
- **计划任务、MySQL 管理、Web 终端、防火墙、软件商店**(v0.2 六模块):计划任务/软件商店按用户隔离;MySQL 普通用户可管自己的库(库名自动加用户名前缀),服务器与 SQL 控制台 admin;终端普通用户经 bubblewrap 隔离并以本人映射身份(uid=100000+用户ID)运行(仅本人目录可写、共享目录按权限、系统只读,需安装 bubblewrap),管理员不受限;文件管理器视角与终端一致(家目录 /home/<用户名>,共享在 ~/​@shared);防火墙普通用户只读(v0.6)
- **多用户**(v0.5):admin/user 两级角色;应用/站点/任务按用户隔离(跨用户访问 404),每用户家目录为真实 `/home/<用户名>/`(站点默认根 `/home/<用户名>/www/<主域名>`),创建面板用户同步创建同名系统用户(nologin,家目录权限 711),用户名须 3-32 字符、小写字母或下划线开头且不得为系统保留名(`admin` 允许);docker 容器打归属标签;用户管理(创建/重置密码/禁用/删除保护)+ 操作日志审计(按人区分)
- **资源共享**(v0.7):站点与 Docker 容器可共享给指定用户或所有人,权限分查看/修改/卸载三档;被共享站点出现在列表/详情(带 shared 标记)并可按权限改配置、启停、删除;被共享容器可按权限启停/移除;被共享 static 站点的根目录挂进文件管理器 `/@shared/<归属人>/<目录名>`(仅查看权限时只读);`GET /shares/mine` 查我收到的共享,`GET /users/options` 供共享弹窗选人
- **站点配置面板**(v0.8):站点列表「配置」打开大弹窗,左侧 11 项功能导航、右侧内容区,每页独立保存即时生效——域名/网站目录(运行目录+防跨站)/伪静态(6 内置模板+自定义)/默认文档/重定向(host+path 两型)/路径反向代理/防盗链/访问限制(白名单/黑名单)/SSL/配置文件手改(RawMode 标记 + `nginx -t` 校验,失败不落盘)/网站日志;Nginx 配置为「主文件 include + 每站独立 .conf」,存量 Caddy 站点记录启动时按数据库重新生成 Nginx 配置、旧 caddy 目录保留不删
- **概览**:CPU/内存/磁盘/负载/网络/运行时间,历史折线,5s 自动刷新(admin);普通用户显示个人统计
- **容器**:Docker 容器列表与基础操作、日志(未安装 Docker 自动降级);普通用户仅见/操作自己名下容器(v0.6)
- **进程**(v0.15):系统进程实时列表(CPU/内存/状态/线程/命令行,约 200ms 采样)、搜索/筛选/排序、5s 自动刷新;结束进程(SIGTERM/SIGKILL,拒绝 init 与面板自身);整页 admin-only,结束操作记审计日志
- **任务中心**:安装/卸载/依赖任务,实时日志,可取消
- **认证**:首次 setup 创建管理员,JWT 24h;账号禁用令牌立即失效

详细设计见 [docs/design.md](docs/design.md),API 契约见 [docs/api.md](docs/api.md)。

## AI 接入(一句话)

把 [skill/SKILL.md](skill/SKILL.md) 的链接发给你的 AI,再给它面板地址和 API Token
(面板「设置 → API Token → 新建 Token」创建),它就能通过 API/MCP 建站、部署应用、
管 Docker、声明式 apply;管理员 Token 还能用内置 agent 工具读写文件、跑命令。
零依赖客户端在 [skill/litepanel_client.py](skill/litepanel_client.py),
完整规范见 [docs/ai-operations.md](docs/ai-operations.md)。

## 快速开始

### 开发模式

```bash
# 终端 1:后端(默认端口 8899,数据目录 ./backend/data)
cd backend && go run ./cmd/server

# 终端 2:前端(Vite 5173,已代理 /api → 8899)
cd frontend && npm install && npm run dev
```

打开 http://localhost:5173,首次访问进入 /setup 创建管理员。

### 生产模式(单进程托管前端)

```bash
cd frontend && npm run build          # 产出 frontend/dist
cd ../backend && go build -o litepanel ./cmd/server
./litepanel                           # 自动托管 ../frontend/dist
```

## 环境变量

| 变量 | 默认 | 说明 |
|---|---|---|
| LITEPANEL_PORT | 8899 | 监听端口 |
| LITEPANEL_DATA_DIR | /opt/litepanel(不可写则 ./data) | 数据目录(数据库/日志/运行环境) |
| LITEPANEL_DIST | ../frontend/dist | 前端产物目录(存在才托管) |
| LITEPANEL_NGINX_HTTP_PORT | 80 | Nginx HTTP 端口(非 root 环境可改高位端口;兼容旧名 LITEPANEL_CADDY_HTTP_PORT) |
| LITEPANEL_NGINX_HTTPS_PORT | 443 | Nginx HTTPS 端口(兼容旧名 LITEPANEL_CADDY_HTTPS_PORT) |
| LITEPANEL_HOME_BASE | /home | 用户家目录基址(家目录为 `<基址>/<用户名>`,站点在 `www/<主域名>/` 子目录) |
| LITEPANEL_WWWROOT | <数据目录>/wwwroot | **已废弃**:仅作旧版 `<数据目录>/wwwroot/<用户名>` 目录启动自动迁移到家目录的迁移源,不再决定站点根目录 |

数据目录布局:`litepanel.db`、`apps/<id>/app.log`、`tasks/<id>.log`、`runtimes/<name>/<version>/`、`bin/`(默认环境 symlink)、`nginx/`(nginx.conf、sites/、ACME webroot、日志与临时目录;二进制由系统包管理器安装)。用户目录不在数据目录内:每用户家目录 `/home/<用户名>/`(权限 711,同步建同名系统用户、shell 为 nologin),静态站根目录为其 `www/<主域名>/` 子目录(含占位 index.html);旧版 `<数据目录>/wwwroot/<用户名>` 目录在启动时自动迁移到家目录。

## 运行环境安装源

| 环境 | 版本源 | 安装包 |
|---|---|---|
| Node.js | nodejs.org/dist/index.json | nodejs.org 官方 tar.gz |
| Python | astral-sh/python-build-standalone releases | install_only tar.gz |
| Java | Adoptium API | Temurin JDK tar.gz |
| Go | go.dev/dl | 官方 tar.gz |
| PHP | dl.static-php.dev(common 频道) | cli + fpm 双静态包(解出 `bin/php`、`bin/php-fpm`) |

## 技术要点

- Docker 集成走 CLI + JSON 输出(不引 SDK),无 docker 时全部功能优雅降级
- SQLite 使用纯 Go 驱动(glebarez/sqlite),免 cgo,交叉编译友好
- 本地应用独立进程组托管,SIGTERM→10s→SIGKILL;面板重启自动拉起 autostart 应用并清理孤儿进程
- 异步任务:DB 记录 + 文件日志 + SSE 实时流 + 取消(杀进程组);面板重启中断的任务自动标记失败

## 已知限制(v0.7)

- 自动 HTTPS 由 certbot 以 HTTP-01 签发/续期:域名必须解析到本机且 80 端口可达,通配符域名不支持;未签发前站点先以 HTTP 服务,签发成功后自动切换 HTTPS。非 root 绑定 80/443 需 setcap 或改高位端口
- WAF 为 Nginx 内置特征规则 + limit_req 限流,不等价于旧版 Coraza/OWASP CRS,覆盖面更小,可能误报/漏报
- 存量站点 custom 伪静态与 RawMode 手改配置须人工改写为 Nginx 语法,旧 Caddy 指令不会自动转换
- 面板以普通用户运行,Nginx 与 php-fpm 由面板作为子进程托管(随面板退出而停止,重启自动拉起)
- Python 版本列表来自 python-build-standalone最新 release 的资产解析,较脆弱
- PHP 为多实例 php-fpm(v0.16):每个 major.minor 一个实例,监听 `dataDir/php-fpm/<minor>/fpm.sock`(unix socket,`LITEPANEL_PHP_FPM_ADDR` 已废弃),PHP 站点经 `phpVersion` 选择版本;PHP 版本列表不区分大版本分支(7.x/8.x 混排降序)
- Composer、站点建站弹窗内数据库/FTP 创建选项仍为预留位(MySQL 管理在独立「数据库」页)
- 多用户:普通用户全部以自己身份运行(uid=100000+用户ID,面板 root 时真降权并同步本人目录属主)——文件管理器落盘、终端、计划任务、依赖命令、本地/Docker 应用、PHP 站点(每用户 pool)均不以 root 代跑;管理员保持全权限且应用 RunUser 可配置。MySQL SQL 控制台/服务器管理、防火墙写操作、运行环境安装为 admin-only;细粒度 RBAC/配额未做
- 共享(v0.7):容器在面板外删除后其共享授权成孤儿(需手动撤销);文件管理器共享挂载仅覆盖 Root 在归属人家目录 `www/` 内的 static 站点(root 指向家目录 `www/` 之外时不建立挂载,站点配置不受影响);共享粒度为整站点/整容器,无子目录级授权

## 许可证

[MIT](LICENSE)
