# 六功能开发计划(2026-10-17,契约冻结)

对标 mdserver-web 补齐:文件管理器、计划任务、MySQL 管理、终端、防火墙、软件商店。

## 集成约定(并行开发不冲突的关键)

- 后端每个功能只新增两个文件:`backend/internal/service/<feature>.go`(导出 `XService` + `NewXService(...)`)、`backend/internal/api/<feature>.go`(导出 `RegisterXRoutes(g *gin.RouterGroup, svc *service.XService)`)。
- **禁止改动** `router.go / service/panel.go / model/model.go / docs/api.md / go.mod / go.sum / frontend/**`;由主 agent 最后统一接线。
- 依赖已预装:后端 `gorilla/websocket v1.5.3`、`creack/pty v1.1.24`;前端 `@xterm/xterm`、`@xterm/addon-fit`。
- 新增数据模型(已在 model.go):`CronJob`、`DbServer`、`App.StoreKey`、`TaskTypeCron`。
- 前端每个功能只新增:`pages/<Feature>Page.tsx`、`api/<feature>.ts`(用 client.ts 的 `apiRequest/apiBlob/apiText/wsUrl/getToken`)、`components/<feature>/` 目录;路由与侧栏由主 agent 接线。
- API 文档:后端各写 `docs/api/<feature>.md`,主 agent 汇总进 docs/api.md。
- 路由统一挂认证组;终端 WS 用 `?token=`(authRequired 已支持)。

## 1. 文件管理器 /api/v1/files

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | /files/list?path=&all=0 | 目录列表(目录优先按名排序;all=1 含隐藏) |
| GET | /files/content?path= | 读文本文件(>2MB 或二进制 → 400) |
| PUT | /files/content | 保存文本 `{path,content}` |
| POST | /files/mkdir `{path}` | 新建目录 |
| POST | /files/create `{path}` | 新建空文件 |
| POST | /files/rename `{path,newPath}` | 重命名/移动单项 |
| POST | /files/copy `{src,dst}` | 复制(目录递归) |
| POST | /files/move `{src,dst}` | 移动(目录递归) |
| POST | /files/delete `{paths[]}` | 批量删除(递归,缺失跳过) |
| POST | /files/chmod `{paths[],mode}` | mode 形如 "0644" |
| POST | /files/compress `{paths[],dest}` | 打包 tar.gz |
| POST | /files/extract `{src,dest}` | 解压 .tar.gz/.tgz/.zip |
| GET | /files/download?path= | 附件下载(c.FileAttachment) |
| POST | /files/upload | multipart:`dir`+`file`,覆盖同名 |
| GET | /files/search?path=&q=&limit=200 | 有界搜索(最多 5s / limit 条) |

写操作拒绝 `/proc /sys /dev` 前缀;路径必须绝对。entry:`{name,size,isDir,mode,modTime}`。变更类响应统一 `{"ok":true}`。

## 2. 计划任务 /api/v1/crons

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | /crons | 列表(附计算出的 nextRunAt) |
| POST | /crons `{name,spec,type,command,enabled}` | 新建(spec 必须可解析) |
| PUT | /crons/:id | 更新 |
| DELETE | /crons/:id | 删除(不动历史任务) |
| POST | /crons/:id/run | 立即执行 → `{taskId}` |
| POST | /crons/:id/enabled `{enabled}` | 启停 |
| GET | /crons/:id/runs | 最近 20 次执行(按 targetType=cron,targetID 过滤 Task) |
| POST | /crons/validate `{spec}` | `{valid,nextRuns:[3 个时间]}` |

- 自研 5 字段 cron 解析(支持 `* , - /`),**不加依赖**;调度器 20s tick,漏跑不补,运行中不重入。
- 执行复用 TaskManager:任务类型 `cron`,shell → 写 `<dataDir>/crons/<id>.sh` 后 `bash` 执行;url → HTTP GET 30s 超时,记录状态码。
- 构造即启动:`NewCronService(db, dataDir, tasks)`。

## 3. MySQL 管理 /api/v1/db

服务器模型 `DbServer`(kind: docker|remote)。SQL 执行统一抽象为可注入 `runCmd`,便于测试:
- docker:`docker exec -i <容器> mysql -u<U> -p<P> --default-character-set=utf8mb4 --batch -N -e <sql>`
- remote:`mysql -h <host> -P <port> ...`(宿主机无 mysql 客户端 → 明确报错)
- stderr 中 `Using a password` 警告忽略;`--batch` TSV 需正确反转义 `\\ \t \n`,`NULL` 字面量保留。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET/POST | /db/servers、/db/servers/:id(PUT/DELETE) | 服务器 CRUD(密码 `json:"-"`,PUT 空密码=不改) |
| POST | /db/servers/:id/test | `{ok,version}`(SELECT VERSION()) |
| GET | /db/servers/:id/databases | 库列表(information_schema 汇总大小/字符集,滤系统库) |
| POST | /db/servers/:id/databases `{name,charset}` | CREATE DATABASE |
| DELETE | /db/servers/:id/databases/:name | DROP DATABASE |
| GET | /db/servers/:id/users | `SELECT User,Host FROM mysql.user` |
| POST | /db/servers/:id/users `{username,password,host}` | CREATE USER |
| PUT | /db/servers/:id/users `{username,host,password}` | ALTER USER 改密 |
| DELETE | /db/servers/:id/users?username=&host= | DROP USER |
| GET | /db/servers/:id/grants?username=&host= | SHOW GRANTS(解析为数组) |
| POST | /db/servers/:id/grants `{username,host,database,privilege}` | privilege: all/read/write → GRANT |
| DELETE | /db/servers/:id/grants `{username,host,database}` | REVOKE ALL |
| POST | /db/servers/:id/query `{sql}` | 单条语句 → `{columns,rows}`,最多 500 行 |

标识符反引号转义(内嵌 `` ` `` 翻倍);库名 `^[A-Za-z0-9_]+$`、用户名 `^[A-Za-z0-9_]+$`、host `^[A-Za-z0-9._%]+$`;query 拒绝多语句(去尾 `;` 后仍含 `;` → 400)。

## 4. 终端 /api/v1/terminal

- `GET /terminal/ws?token=`(WebSocket,gorilla/websocket):PTY(creack/pty)跑 `/bin/bash`(缺失回退 `/bin/sh`),env `TERM=xterm-256color`。
- 协议(JSON):c→s `{type:"input",data}`、`{type:"resize",cols,rows}`;s→c `{type:"output",data}`(UTF-8 有损)、`{type:"exit",code}`。
- WS 关闭 → 杀进程组;并发会话上限 5(超限回 `{type:"exit",code:-1}` + 错误消息后关闭);不做断线重连。
- `NewTerminalService()` 无依赖。

## 5. 防火墙 /api/v1/firewall

探测:有 `ufw` → mode=ufw;否则有 `iptables` → mode=iptables(无持久化,返回 warning);都无 → mode=none(接口 400 提示安装)。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | /firewall/status | `{mode,enabled,rules[],warning?}` |
| POST | /firewall/enable `{enabled}` | 仅 ufw(iptables 模式 400) |
| POST | /firewall/rules `{action,port,proto,comment?}` | allow/deny + tcp/udp |
| DELETE | /firewall/rules `{action,port,proto}` | ufw 按规则规格删;iptables 按 -D 删 |

- ufw:状态解析 `ufw status numbered`;删除 `ufw --force delete allow|deny <port>/<proto>`。
- iptables:规则列表解析 `iptables -S INPUT`;加规则 `-I INPUT -p <proto> --dport <port> -j ACCEPT|DROP`。

## 6. 软件商店 /api/v1/store

目录 `backend/internal/service/catalog.json`(go:embed),条目:`{id,name,category,description,versions:{"8.0":{image,ports[],env[{name,label,required,generate}],volumes[]}}}`;卷 host 路径支持 `{{dataDir}}` 占位符(安装时替换)。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | /store/apps | 目录 + installed 状态(按 App.StoreKey 前缀 `<id>@` 匹配) |
| GET | /store/apps/:id | 单个详情(含版本模板) |
| POST | /store/install `{appId,version,name,env:{},ports?}` | 校验模板 → 复用 `AppService.Create(AppSpec)` → 回写 `store_key=<id>@<ver>` → `{app,taskId}` |

- 目录约 25-30 个常用 Docker 应用:mysql、mariadb、postgres、redis、memcached、mongodb、gitea、minio、rabbitmq、uptime-kuma、grafana、prometheus、dozzle、netdata、nextcloud、syncthing、alist、vaultwarden、phpmyadmin、adminer、it-tools、umami、n8n、jellyfin、transmission、portainer-ce 等,分类:数据库/开发工具/运维监控/文件共享/安全/效率。
- `NewStoreService(db, apps, cfg)`。

## 前端页面(均在认证布局内,仪表盘卡片风,禁紫/琥珀色系)

| 路由 | 页面 | 要点 |
|---|---|---|
| /files | FilesPage | 面包屑+表格、上传/新建/重命名/复制/移动/压缩/解压/删除/下载、文本编辑 Drawer、搜索 |
| /crons | CronsPage | 任务表、新建/编辑 Dialog(spec 校验+未来 3 次预览)、立即执行、启停 Switch、执行历史(跳任务) |
| /databases | DatabasesPage | 服务器卡片、添加/测试连接;详情:库/用户/授权/SQL 控制台四个区块 |
| /terminal | TerminalPage | xterm.js + fit,新建/断开会话 |
| /firewall | FirewallPage | 状态卡(启停需确认)、规则表、添加规则 Dialog |
| /store | StorePage | 分类 tab + 搜索 + 应用卡片网格、详情 Drawer(版本/环境变量/端口覆盖 + 安装) |
