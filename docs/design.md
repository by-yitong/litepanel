# LitePanel 设计文档(v0.1)

参考 [1Panel](https://github.com/1Panel-dev/1Panel) 的轻量服务器管理面板:单二进制 Go 后端 + React 前端。

## 用户交互流程

1. 首次访问 → /setup 创建管理员 → 进入面板
2. 概览页看 CPU/内存/磁盘/网络/负载、应用与环境计数,每 5 秒自动刷新
3. 应用管理:
   - 新建应用时选模式:Docker(填镜像/端口/卷/环境变量,后台拉镜像建容器)或 本地(填命令/工作目录/运行环境,面板托管子进程)
   - 统一操作:启动/停止/重启/卸载(带确认),详情页看实时日志(SSE)
4. 运行环境:选 Node/Python/Java/Go + 版本 → 后台任务下载官方 tarball 原生安装到系统目录(非 Docker);可设默认版本、卸载;对任一环境在指定目录执行依赖命令(npm/pip/go)
5. 任务中心:所有安装/卸载/依赖任务的状态与实时日志,可取消
6. 容器页:Docker 容器列表与基础操作(未装 Docker 时显示提示)
7. 设置:系统信息、修改密码

## 架构

- 后端:Go + Gin + GORM + SQLite(纯 Go 驱动 glebarez/sqlite,免 cgo),默认端口 8899;存在 frontend/dist 时托管前端(SPA fallback);开发时 Vite 代理 /api
- Docker 集成:不引 Docker SDK,直接 exec `docker` CLI(`--format json` 流式解析);无 docker 二进制时优雅降级(installed=false)
- 本地应用:面板托管子进程(独立进程组),日志落 `dataDir/apps/<id>/app.log`;面板重启时 autostart 应用自动拉起,非 autostart 标记为 stopped
- 运行环境:官方 tarball(.tar.gz)流式下载 → 解压(去顶层目录)→ 安装到 `dataDir/runtimes/<name>/<version>` → `dataDir/bin/<name>` 与 `/usr/local/bin/<name>` 均指向默认版本(dataDir/bin 供面板内部进程注入 PATH;/usr/local/bin 让用户 shell 直接可用;php 为带 PHPRC 的 sh 包装脚本,其余为符号链接;/usr/local/bin 已存在非面板管理文件时 400 拒绝)
- PHP 双安装方式(flavor):`static`=static-php.dev 预编译单文件(极速,分钟级,扩展已焊死不可在线安装);`source`=php.net 源码现场编译(8.2/8.3/8.4/8.5 最新 patch,表内维护;系统 dev 依赖经 apt/dnf 幂等安装,configure→make -jN(核数与内存封顶)→落位 dataDir/runtimes/php/<ver>(bin/php、bin/phpize、bin/php-config、etc/php.ini=php.ini-production、sbin/php-fpm 链入 bin)→composer;10~30 分钟,任务日志 SSE 可视可取消)。`POST /runtimes` 带 flavor,旧记录空串视为 static
- PHP 扩展在线安装(仅 source flavor,宝塔机制):注册表(php_ext_data.go,pecl 编译/copy 拷贝/config 配置三 kind)→ 任务:装系统依赖 → pecl.php.net tarball → phpize → configure(--with-php-config)→ make install → ini 写 extension=/zend_extension= 行 → `php -m` 校验 → 重启 fpm;卸载=删 ini 行(IniRemoveMatching)+删 .so;首批 redis/apcu/xdebug/mongodb/memcached/imagick + opcache(配置)+ ionCube(拷贝)+ 自定义 pecl 包(rest API 取 latest)
- PHP 管理(admin-only,`/runtimes/:id/php/*`):`php -m` 扩展列表(静态编译不支持在线装扩展/pecl)、`php -i` phpinfo、php.ini 结构化 sections + 原文编辑(空值=删键回退内置默认,保存后按需自动重启 php-fpm)、php-fpm.conf 编辑(先 `--test` 校验再落盘)、主/慢日志(main=php-fpm.log,slow=slow.log)
- php-fpm:单实例 `127.0.0.1:9000` 托管默认版本;引导配置**仅缺失时生成**(含 slowlog),已有配置不覆盖
- 任务:DB 记录 + 文件日志(`dataDir/tasks/<id>.log`),goroutine 执行,SSE 实时日志流,可取消
- 认证:JWT(HS256,24h),secret 随机生成存 settings 表;SSE 接口支持 ?token=

## 数据目录

```
dataDir/(默认 /opt/litepanel,不可写则 ./data,可用 LITEPANEL_DATA_DIR 覆盖)
  litepanel.db
  apps/<id>/app.log
  tasks/<id>.log
  runtimes/<name>/<version>/...
  bin/(默认运行环境 symlink)
  php-fpm/(php-fpm.conf、php-fpm.log、slow.log、pid)
```

## 数据模型(表)

- users:id, username, password(bcrypt), created_at
- apps:id, name(唯一), description, mode(docker/local), status, image, ports/volumes/env(JSON), command, workdir, runtime_id, autostart, container_name, pid, message, created_at, updated_at
- runtimes:id, name(node/python/java/go), version, status, install_path, bin_path, is_default, message, created_at
- tasks:id, type, name, status, target_type, target_id, error, created_at, started_at, finished_at
- settings:key, value(jwt_secret 等)

字段与 JSON 结构以 docs/api.md 契约为准(冻结 v1)。

## 任务拆分

| 子任务 | 执行者 | 目录 | 依赖 |
|---|---|---|---|
| A 后端全部 + docs/api.md + 单测 | backend-go | litepanel/backend | 契约冻结后即可开工 |
| B 前端全部页面 + api client | frontend-web | litepanel/frontend | 契约冻结后即可开工 |

A/B 目录互不重叠,并行派发;完成后主 agent 集成验收(构建/测试/契约审查)。

## 关键决策

- 不用 Docker SDK:CLI + JSON 输出,依赖少、无版本地狱
- SQLite 纯 Go 驱动:免 cgo,交叉编译友好
- 本机(开发环境)无 Docker:所有 docker 路径按未安装降级,不阻塞其他功能
- 运行环境一律 .tar.gz(std 库可解压,无 xz 依赖)
- 主题色 blue;禁紫色、琥珀/橙黄、绿色作主题色(语义状态色除外)

## v0.1 非目标

建站/反向代理(→ v0.2 已完成,见下)、数据库管理、文件管理器、Web 终端、计划任务、多用户、应用商店市场、多节点。

## v0.2:网站模块(原 Caddy,现已换 Nginx)

- 引擎:Nginx;面板经系统包管理器(apt/dnf/yum/apk)安装 nginx+certbot,以子进程托管(dataDir/nginx 下只放配置/日志/临时目录),系统 nginx 服务会被停用以免抢占 80/443
- 站点模型:domains + mode(proxy→应用端口/自定义地址 | static→根目录)+ httpsMode(auto/http/manual)
- nginx.conf 由纯函数生成(端口 env 覆盖:LITEPANEL_NGINX_HTTP_PORT/HTTPS_PORT,兼容旧 CADDY 名),站点变更先 `nginx -t` 校验再 SIGHUP 热加载;自动 HTTPS 由 certbot HTTP-01 签发续期(通配符不支持)
- 创建站点附域名解析检测(域名 A 记录 vs 本机网卡/公网 IP)
- 契约与实现见 docs/api.md 的 Websites/Sites 章节

## v0.3(2026-10-17):站点分类与安装门控

**后端**
- `Site` 新增 `Type`(static/php/node/go/python/java/docker/proxy,8 枚举)与 `Remark`;`Mode`(proxy|static)降级为执行方式,由 Type 推导(static/php→static,其余→proxy),nginx.conf 生成逻辑不变;旧数据迁移时按 Mode 回填 Type。
- wwwroot:配置新增 `WWWRoot`(env `LITEPANEL_WWWROOT`,默认 `<DataDir>/wwwroot`);新端点 `GET /api/v1/sites/options` 返回 wwwrootBase。
- static 站点:root 缺省 `WWWRoot/<主域名>`,创建时自动建目录并写入占位 index.html(目录已存在则不覆盖);php 类型暂拒绝(400,待 PHP 运行环境模块);PUT 中 type 不可变。

**前端**
- 站点页安装门控:未装 Nginx 时居中引导卡 + 新建按钮禁用;安装弹窗实时日志(SSE),关闭可再从「安装日志」回放(follow=0 走 text 模式 fetch);装完头部按钮变版本徽章。
- 「新建站点」按钮与类型 tab 同行(右侧),文案跟随当前类型(如「新建Node 项目」),页头只留 Nginx 入口。
- Nginx 状态卡收进右上角入口:头部「Nginx + 版本」按钮(带运行状态点)点开弹窗,含状态/端口/路径与启停/重启/日志/配置全部操作;页面主体只保留类型 tab 与站点列表。
- 类型 tab 位于站点页(而非弹窗):页面顶部「全部 + 8 类型」筛选条,选中类型同时是「新建站点」的默认类型(弹窗内不再显示 tab;「全部」入口进入时弹窗内仍可选)。
- 建站弹窗按类型分表单:静态/PHP(根目录 wwwrootBase 前缀+后缀、PHP 版本下拉、数据库/FTP 预留位)、Node/Go/Python/Java(上游+本地应用)、Docker(应用下拉自动填上游端口)、反向代理;编辑模式 type 只读。

## v0.4(2026-10-18):PHP 运行环境

**后端**
- PHP 并入运行环境体系:版本源 dl.static-php.dev(common 频道,7.x~8.5 混排降序);安装任务下载 cli+fpm 双静态包,解出 `bin/php`、`bin/php-fpm` 双校验(-v);php 无默认包管理器(dependencies 仅 command 模式);存在 PHP 站点时禁止卸载 php 运行时。
- 新增 `PHPFPMService`(php_fpm.go):照 Nginx 子进程托管模式(独立进程组、SIGTERM→10s→SIGKILL);监听 `127.0.0.1:9000`(env `LITEPANEL_PHP_FPM_ADDR`);配置 `<DataDir>/php-fpm/php-fpm.conf`(pm dynamic);Recover:已装且存在 enabled PHP 站点自动拉起;Shutdown 一并停止。
- 新端点:`GET/POST /api/v1/websites/php-fpm/status|operations` 与 `GET /websites/php-fpm/logs`(SSE/text,同 Nginx 日志)。
- 站点接入:php 类型放行(未装 php 运行时 400「PHP 运行环境未安装,请先在「运行环境」页安装 PHP」);php→mode=static,root 缺省 `WWWRoot/<主域名>` + 占位 index.html(与 static 一致);nginx.conf 的 php 站点输出 `fastcgi_pass unix:<socket>`;创建/启用 PHP 站点后异步拉起 php-fpm(失败仅日志)。
- 修复:站点创建的目录副作用(建 root/写 index.html)移至全部校验通过之后,400 请求不再留下半成品目录。

**前端**
- 运行环境页新增 PHP 卡片(name=php,与 Node/Python 同套安装/默认版本流程)。
- 建站弹窗 PHP tab 点亮:无 ready 的 php 运行时时横幅引导到「运行环境」页且提交禁用(installing 中同样禁用);PHP 版本下拉列 ready 运行时(仅展示,不入库——单实例 php-fpm 用默认版本);root 行为与 static 一致。
- 站点页头部 Nginx 入口旁并排「PHP-FPM + 版本」入口(仅已安装时显示):点开弹窗含状态/监听地址/路径与启停重启,运行日志走 SSE 抽屉。

**验证**:隔离实例全链路——安装 php 8.4.8(cli+fpm 落位)→建 PHP 站点(root+占位页自动生成、php-fpm 自动拉起、nginx.conf 含 fastcgi_pass)→ curl Host 请求 info.php 返回 `PHP_OK 8.4.8`;卸载保护/installing 拦截/400 无目录副作用均覆盖;`gofmt`/`build`/`vet`/`test`(含 -race 双跑)全绿。

## v0.5(2026-10-18):多用户与数据隔离

方案:逻辑隔离——共享 SQLite 与 Nginx,资源表加归属列 + 查询按当前用户过滤,admin 旁路;不采用每用户独立数据目录/Nginx 的物理隔离(端口冲突、资源翻倍)。

**角色与认证**

- User 新增 `role`(admin/user)与 `status`(enabled/disabled);setup 创建的首个用户为 admin,普通用户由 admin 在用户管理页创建
- JWT claims 增加 uid/role;中间件每次请求查库校验用户存在且未禁用(禁用账号令牌立即失效,不必等 24h 过期)
- 启动迁移:存量 App/Site/Task 中 user_id=0 的行回填为首个 admin 的 id

**数据归属**

- App/Site/Task 新增 `user_id`(索引);普通用户仅见、仅可操作自己的资源;admin 全量可见可管;跨用户资源一律 404(不泄露存在性)
- App.Name 从全局唯一放宽为每用户内唯一(复合唯一索引 user_id+name);站点域名仍全局唯一(Nginx 一域名一站)
- wwwroot 布局改为 `<wwwroot>/<username>/<主域名>`;存量站点目录不迁移(root 存绝对路径,继续有效);GET /sites/options 对普通用户返回 `<wwwroot>/<username>` 作为 wwwrootBase
- 统一注入 viewer{ID,Username,Role,IsAdmin} + Scope(db,viewer) 查询帮助函数,作为后续模块的标准隔离模式

**权限矩阵**

- admin-only:用户管理全部、运行环境写操作(安装/卸载/设默认/依赖命令;列表普通用户只读可用,远程版本查询 admin-only)、Nginx 安装/启停/配置文件/日志(状态查询对所有人开放)、php-fpm 启停、容器页全部接口、系统信息与系统监控
- 概览:普通用户仅返回自己的应用/站点/任务计数(无 CPU/内存等系统指标);admin 现状不变
- Docker:面板创建的容器统一打标签 `litepanel.owner=<username>`;容器页仅 admin 有入口,普通用户经应用页间接操作自己的容器

**操作日志(审计)**

- 新表 audit_logs:id, user_id, username, action(如 app.create / site.enable / user.disable), target_type, target_id, target_name, detail, created_at
- 所有写操作成功后经统一 Audit() 帮助函数落库(应用/站点/运行环境/容器/Nginx/php-fpm/用户管理/密码修改)
- GET /api/v1/logs 分页:普通用户只见自己的;admin 见全部、可按用户筛选;本期不做保留期清理

**用户管理**

- 设置页新增「用户管理」tab(admin):用户列表(角色/状态/名下应用与站点计数)、创建用户(用户名+密码+角色)、重置密码、禁用/启用、删除
- 删除保护:名下仍有应用或站点 → 400 提示先清理;admin 不可禁用/删除自己;至少保留一个启用的 admin

**前端**

- 顶栏用户名 + 角色徽章;导航按角色裁剪:普通用户无「容器」「运行环境」「用户管理」入口,概览显示个人统计卡片
- 新增「操作日志」页:时间/操作人/动作/对象/摘要列表,admin 可按用户筛选
- 普通用户设置页仅保留修改密码

**六大模块隔离规则(与并行开发的 v0.6 六模块对接)**

并行会话已交付文件/计划任务/MySQL/终端/防火墙/商店六模块的处理器与前端页面,但后端路由未接线;v0.5 后端改造负责接线并加初始角色门控,完整按用户隔离排在下一批:

- **v0.5 接线即生效的门控**:文件管理器、计划任务、MySQL 管理、终端、防火墙五组接口 admin-only(shell/全盘文件/系统配置对普通用户不可开放);软件商店目录人人可读,安装走 AppService 归当前用户,installed 状态按当前用户应用计算
- **下一批(files/db/cron 按用户开放时)**:文件管理器普通用户根目录锁定 `<wwwroot>/<username>/`,一切路径解析必须落在该前缀内(沿用现有穿越防护);MySQL 的 DbServer 仍 admin-only,`db_databases` 新表记录库归属(server_id + name + user_id),普通用户仅见/建/删自己名下的库,SQL 控制台维持 admin-only;计划任务加 user_id 且执行改为受限 shell(或白名单),普通用户仅见/管自己的任务
- 终端/防火墙长期 admin-only(PTY 是全机器权限;受控白名单命令留待后续版本)

**未来模块衔接**

- 后续新模块落地时:表天生带 user_id,复用 viewer + Scope 模式;文件类根目录一律按用户锁定并做路径穿越防护;终端类功能默认 admin-only(或做受控命令白名单)

**非目标(v0.5)**

- 不做开放注册、细粒度 RBAC(资源级授权/共享)、操作日志导出与保留策略、多租户配额。

## v0.6(2026-10-18):六大模块对普通用户开放

用户决策:普通用户也要能使用文件管理/终端/数据库/运行环境/计划任务/容器/防火墙。延续 v0.5 原则——**系统级资源"只可用不可管"**,开放使用面、收紧管理面:

- **文件管理器**(authed):普通用户根目录锁定 `<wwwroot>/<username>/`(即 WWWRootBase);用户视角路径 `/x` 在服务端翻译为 `<root>/x`,响应路径回译回用户视角;Clean 后逃逸或经符号链接逃出 root → 403 `路径超出可用范围`;首次访问自动建目录。admin 维持全盘绝对路径。
- **终端**(authed):普通用户 PTY 工作目录 = `<wwwroot>/<username>`(启动前自动创建);admin 不变。**已知边界**:面板以单一系统用户运行,终端即该 OS 用户的完整权限,不是安全隔离边界(文档明示)。
- **MySQL**(读写分离):GET /db/servers 与 库的查看/创建/删除对所有登录用户开放;服务器 CRUD/测试、MySQL 用户/授权、SQL 控制台维持 admin-only。新表 `db_databases`(server_id+name 唯一 + user_id)记录库归属;普通用户建库实际库名自动加 `<username>_` 前缀(防跨用户冲突),仅见/仅可删自己名下的库;admin 全量。
- **计划任务**(authed):CronJob 加 user_id,唯一性放宽为每用户内唯一(迁移删除 name 单列唯一索引,存量回填 admin);普通用户仅见/管自己的任务,调度与立即执行产生的 Task 归属任务所有者;响应带 ownerId/ownerUsername。
- **容器**(authed):列表与操作放开;普通用户仅见带 `litepanel.owner=<自己>` 标签的容器(无标签容器仅 admin 可见),操作/日志同样按标签校验;ContainerItem 增加 owner 字段。
- **防火墙**(读放写收):GET /firewall/status 所有登录用户可看;启停与规则增删维持 admin-only。
- **运行环境/商店**:v0.5 已达目标态(列表可用、写操作 admin-only;商店人人可装),无后端改动。

审计照旧经 viewer 记录操作人;普通用户越权访问他人资源 → 404,admin-only → 403(总则不变)。

**非目标(v0.6)**:不做终端命令白名单/受控 shell、不做库级 SQL 按归属过滤的控制台、不做文件配额。

## v0.7(2026-10-18):资源共享

站点与 Docker 容器可共享给指定用户或所有人,权限分 `view` / `manage` / `delete`(manage、delete 隐含 view)。

### 数据模型

新表 `share_grants`(AutoMigrate,无历史数据迁移;回滚即 DROP TABLE):

- 唯一键 `(target_type, target_user_id, resource_type, resource_key)`:`target_type` 取 `user`(指定用户,`target_user_id` 为其 id)/ `all`(所有人,`target_user_id=0`)
- `resource_type` 取 `site`(`resource_key` = 站点 ID 十进制)/ `container`(`resource_key` = 容器短 ID);`owner_user_id` 为共享发起人快照(撤销授权按此校验:发起人或 admin)
- `perms` 逗号分隔串,恒含 view,存储顺序 view,manage,delete;重复授权同键 upsert(以最后一次为准,不并集)

`Site` 增非持久字段 `shared` / `sharedPerms`(列表/详情序列化前填充,归属/admin 行恒 `[]` 非 null)。

### 权限模型

- 站点:归属人/admin 恒全权限;被共享者 `view` → 列表/详情可见(未共享仍 404 不泄露存在性),`manage` → PUT + enable/disable(403 `无权修改该站点`),`delete` → DELETE(403 `无权删除该站点`);站点删除级联清理其全部授权(失败仅记日志)
- 容器:归属标签/admin 恒全权限;被共享者 `view` → 列表(`shared=true`)+ 日志,`manage` → start/stop/restart,`delete` → remove(不足 → 403 `共享权限不足`)
- 有效权限 = 该 viewer 的 user 授权与 all 授权(若同时存在)的并集;命中任意授权即有 view
- 授权管理(GET/POST/DELETE /shares)仅资源归属人与 admin;`GET /shares/mine` 为被共享者视角;`GET /users/options`(全部登录用户)返回启用用户清单供共享弹窗选择

### 挂载命名空间(@shared)

被共享的 static 站点根目录挂进文件管理器用户视角:`/@shared/<ownerUsername>/<站点根目录名>`(`/shares/mine` 的 `mountPrefix` 与 FilesJail 挂载共用同一实现)。要点:

- **整段前缀匹配**:`/@shared/a/ex` 不匹配挂载 `/@shared/a/example`,未命中前缀的路径照旧落到用户自身根目录解析
- **逃逸防护**:挂载内 Clean 后超出该站点根目录、或经符号链接逃出 → 403 `路径超出可用范围`(以挂载自身 root 为校验基准,不依赖用户根目录)
- **只读控制**:授权含 manage 才可写;写类端点命中只读挂载 → 403 `该目录为只读共享`(copy/compress/extract 仅校验写入目标,源可读)
- **遮蔽说明**:`/@shared` 是保留命名空间,但仅挂载前缀本身被接管——若用户在自己根目录下恰好创建了名为 `@shared` 的真实目录,该目录**不可再经 `/@shared/...` 前缀访问**(前缀优先按挂载表解析/落到自身根目录的 `@shared` 子树时与真实目录混叠),属已知边界;用户自建同名目录不受删除,仅路径视角重叠
- proxy 站点无根目录不挂载;授权撤销/站点删除后挂载即时消失(按请求实时计算,无缓存)

### 已知边界

- 容器在面板外被删除后,其共享授权成为孤儿(`resourceName` 回退为短 ID),需手动撤销;面板内 remove 不做级联清理(容器删除入口不经过面板 DB)
- 挂载安全边界:共享挂载仅覆盖 Root 位于面板 wwwroot 内的 static 站点(`ShareMountPrefixFor` 统一判定,mine 与文件管理器同口径)。admin/归属人把 root 指到 wwwroot 之外时,站点本身仍可共享(站点配置照常生效),但文件管理器不为其建立挂载——防持 manage 的被共享者改 root 到任意路径借共享浏览全盘
- 共享粒度为整站点/整容器,不支持子目录级或字段级授权

## v0.7.1 站点基址统一

`WWWRootBase`/`wwwrootBaseOf` 统一规则:**任何用户(含 admin)的静态站点默认根目录基址都是 `<wwwroot>/<username>`**(v0.5~v0.7 admin 曾为 wwwroot 根,导致 wwwroot 根下混排用户目录与 admin 站点目录)。

- 只影响**新建**站点的默认 root 推导;存量站点 root 已落库,不受影响、不迁移
- admin 的文件管理器本就无牢笼(全盘绝对路径)、共享挂载按落库 root 计算,均不受影响
- 站点更新时清空 root 的自动回填,admin 站点同样回填到 `<wwwroot>/<admin 用户名>/<主域名>`

## /home 家目录模型(取代 wwwroot 布局)

每用户目录从 `<DataDir>/wwwroot/<username>` 改为真实家目录 `/home/<username>`;上文各版本条目中的 wwwroot 描述为历史记录,现行口径以本节为准。

- 创建面板用户(含 setup 首个管理员)同步创建同名系统用户,shell 为 nologin;家目录 `/home/<username>` 权限 711。家目录基址可用 `LITEPANEL_HOME_BASE` 覆盖(默认 `/home`)。
- 站点默认根目录为家目录下的 `www/` 子目录:`/home/<username>/www/<主域名>`。`GET /sites/options` 的 `wwwrootBase` 字段保留兼容,值变为 `/home/<username>/www`,并新增 `homeDir`(`/home/<username>`)。
- 用户名校验:`^[a-z_][a-z0-9_-]{2,31}$`(3-32 字符,小写字母或下划线开头),且不得为系统保留名(root、www-data、nginx、mysql、postgres、redis、docker、nobody、daemon、bin、sys、systemd-network、systemd-resolve、messagebus、sshd、ftp、www、git、ubuntu、debian、centos);`admin` 为面板默认管理员名,允许使用。前端创建用户表单与 Setup 页、移动端创建用户表单同步同一校验与中文提示。
- 文件管理器普通用户牢笼根、终端工作目录均为家目录 `/home/<username>`;共享挂载仅覆盖 Root 位于归属人家目录 `www/` 内的 static 站点。
- 旧目录迁移:启动时自动把旧版 `<DataDir>/wwwroot/<username>` 迁移到家目录;`LITEPANEL_WWWROOT` 已废弃,仅作旧目录迁移源,不再决定站点根目录。
