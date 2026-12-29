# Sites 站点 — 扩展契约(v0.7 共享 / v0.8 配置面板 / v0.10.1 binary / v0.11 项目类型)

站点完整契约(模型字段、创建/更新校验、nginx.conf 生成)见 [docs/api.md](../api.md) 的 Sites 章节;本文档维护 v0.7 资源共享、v0.8 站点配置面板、v0.10.1 binary 站点与 v0.11 项目类型推广引入的变更,与代码同步。

## 项目类型站点(node / go / python / java / binary)

「项目类型」= v0.10.1 的 `type=binary`(二进制)+ v0.11 推广的 `node`/`go`/`python`/`java` 四类:创建站点时同步创建一个**本地进程应用**(软件「应用」体系,`mode=local`),站点以 Nginx 反代该进程监听的 `127.0.0.1:<port>`。菜单/列表与 docker 类反代站点同口径,站点列表/详情仅携带 `upstreamAppId`,应用运行状态经 `GET /apps`、`GET /apps/:id` 关联查询。

**触发条件**:`type=binary` 恒走编排;`node`/`go`/`python`/`java` 仅当请求携带任一项目字段(`command`/`port`/`runtimeId`/`env`/`useVenv`/`installDeps`)时走编排——未携带时保持旧行为(手动 `upstream` 反代等,不建应用),存量请求不受影响。v0.12 的 `openPort`/`runUser`/`envFile`/`autoRestart` 四字段**单独携带不触发编排**,仅在编排触发时读取。

### 编排流程(POST /api/v1/sites,项目类型)

1. **校验专有字段**:

   | 字段 | json 名 | 适用 | 必填 | 校验 | 违反 → 400 |
   |---|---|---|---|---|---|
   | 启动命令 | `command` | 全部项目类型 | 是 | TrimSpace 非空,≤500 字符 | binary: `二进制站点需要启动命令`;其余: `项目站点需要启动命令`;超长: `启动命令不能超过 500 个字符` |
   | 监听端口 | `port` | 全部项目类型 | 是 | 1-65535 | `监听端口需在 1-65535` |
   | 工作目录 | `workDir` | node/go/python/java 必填;binary 可选 | 见左 | 必须为绝对路径(非根目录,≤256 字符,服务端 Clean 规范化);binary 缺省时兜底 `<DataDir>/apps/<主域名归一化>`(非法字符替换为 `_`,目录自动创建) | `项目站点需要工作目录` / `工作目录必须为绝对路径` / `工作目录不能为根目录` / `工作目录不能超过 256 个字符`;binary 兜底失败: `主域名无法派生工作目录,请手动指定工作目录` |
   | 运行环境 | `runtimeId` | 可选 | 否 | 提供时须存在且 `status=ready`;node/go/python/java 要求环境名与站点类型一致,binary 不限名。**缺省时 node/go/python/java 自动解析该类型的默认 ready 运行环境(`is_default`,无则退回系统 PATH)** | `运行环境不存在` / `运行环境未就绪: <name> <version>(<status>)` / `运行环境不匹配: <type> 站点需要 <type> 运行环境` |
   | 环境变量 | `env` | 可选 | 否 | ≤50 项,原样透传给应用 | `环境变量不能超过 50 项` |
   | 虚拟环境 | `useVenv` | 仅 `type=python` | 否 | `true` 时必须同时提供 `runtimeId`(python 环境,默认解析不算);生效后应用 `venvPath = <workDir>/.venv` | 非 python: `仅 Python 站点支持虚拟环境`;缺 runtimeId: `使用虚拟环境必须指定 Python 运行环境` |
   | 安装依赖 | `installDeps` | 可选 | 否 | `true` 时创建后由异步任务按清单安装(node: `package.json` → `npm install`;python: `requirements.txt` → `pip3 install`;go/java 无清单自动跳过);应用无运行环境时使用系统 PATH 中的包管理器(任务日志注明) | — |
   | 放行端口 | `openPort` | 仅项目类型 | 否 | `true`(缺省 false)时建站成功后在防火墙放行 TCP `<port>`(best-effort:失败仅记日志,不影响建站响应);非项目类型携带 `openPort=true` → 400;删除站点时按「防火墙联动」回收 | `仅项目类型站点支持放行端口` |
   | 运行用户 | `runUser` | 可选 | 否 | ≤64 字符;非空时须为存在的系统用户;进程以该用户启动(须面板以 root 运行,非 root → 启动时 400) | `运行用户不能超过 64 个字符` / `运行用户不存在: <name>`;启动时: `设置运行用户需要面板以 root 运行` |
   | 环境文件 | `envFile` | 可选 | 否 | 绝对路径 ≤512 字符;KEY=VALUE 格式(空行/`#` 注释跳过,值可被成对单/双引号包裹);同名变量应用 `env` 覆盖 envFile(优先级:系统 < PATH 前置 < envFile < `env`);启动时文件不存在/格式错误 → 400 | `环境文件必须为绝对路径` / `环境文件不能超过 512 个字符`;启动时: `环境文件不存在: <path>` / `环境文件格式错误: <行内容>` |
   | 守护模式 | `autoRestart` | 可选 | 否 | 缺省 `false`;`true` 时进程非人为退出自动拉起(详见 [apps.md](apps.md) 守护模式节:延迟 5 秒,连续快速失败 5 次停止) | — |

2. **先建应用**:`Apps.CreateFor(viewer, mode=local, name=站点主域名(Domains[0]), command, workDir, runtimeId, env, venvPath, runUser, envFile, autoRestart, autoStart=true)`,应用归属当前登录用户;失败(应用重名等)→ **400 原样返回,尚未建站点**(如 `应用名称已存在: app.example.com`)
3. **回填后走统一建站管线**:`site.upstreamAppId = <应用 id>`,`site.upstream = "127.0.0.1:<port>"`;`mode` 推导为 `proxy`、`root` 清空,nginx.conf 输出 `location / { proxy_pass http://127.0.0.1:<port>; }` 反代段
4. **建站失败回滚**:站点创建阶段失败(如域名被占)→ 400 返回原错误,刚创建的应用经现有卸载路径回滚卸载(异步,失败仅记日志,不掩盖原错误)

### 启动策略

| 条件 | 行为 |
|---|---|
| 未用 venv 且不装依赖(`useVenv`≠true 且 `installDeps`≠true) | 建站成功后**同步启动**应用(经 `POST /apps/:id/operations` 的 start 路径);启动失败仅记日志,不回滚站点 |
| 用了 venv 或要装依赖 | 不同步启动,改为发起 **`project_init` 异步任务**(任务名「初始化项目环境 <应用名>」,targetType=`app`),**响应带 `taskId`**;任务依次:① `useVenv` 时用 runtime 的 `<installPath>/bin/python3 -m venv <venvPath>` 创建虚拟环境;② `installDeps` 时 node 检测 `<workDir>/package.json`、python 检测 `<workDir>/requirements.txt`,存在则安装(venv 场景 PATH 前置 `<venv>/bin`,装进 venv),清单缺失记日志跳过、不算失败;go/java 跳过;③ 全部成功后启动应用(启动失败仅记日志,任务仍算成功)。任一步失败 → 任务 `failed`,应用保持 `stopped`,站点已创建不受影响 |

应用创建后初始为 `stopped`,在站点页「本地进程应用」卡片启停/重启;`autoStart=true`,面板重启时自动拉起。

请求/响应示例(binary 与 python+venv):

```bash
curl -X POST -H "Authorization: Bearer <token>" -H "Content-Type: application/json" \
  -d '{"domains":["app.example.com"],"type":"binary","command":"./myserver --port 8021","workDir":"/srv/myapp","port":8021,"openPort":true,"runUser":"www-data","envFile":"/srv/myapp/.env","autoRestart":true,"httpsMode":"auto"}' \
  "http://<host>/api/v1/sites"

curl -X POST -H "Authorization: Bearer <token>" -H "Content-Type: application/json" \
  -d '{"domains":["py.example.com"],"type":"python","command":"gunicorn -b 127.0.0.1:8182 app:app","port":8182,"workDir":"/srv/pyapp","runtimeId":3,"useVenv":true,"installDeps":true,"env":[{"name":"FLASK_ENV","value":"production"}],"httpsMode":"auto"}' \
  "http://<host>/api/v1/sites"
```

```json
// 200(项目类型:data 附带 appId;taskId 仅发起 project_init 任务时非 null)
{ "code": 0, "message": "success", "data": { "site": { "id": 3, "type": "python", "mode": "proxy", "upstreamAppId": 7, "upstream": "127.0.0.1:8182", "root": "", "enabled": true, "...": "..." }, "appId": 7, "taskId": 12 } }
// 200(未触发编排的非项目类型请求,维持旧响应)
{ "code": 0, "message": "success", "data": { "site": { "id": 4, "type": "proxy", "...": "..." } } }
```

错误码(在站点通用 400/401/500 之外,项目类型专有):

| 状态 | 场景 |
|---|---|
| `400` | `二进制站点需要启动命令` / `项目站点需要启动命令`(缺 `command` 或全空白) |
| `400` | `启动命令不能超过 500 个字符` |
| `400` | `监听端口需在 1-65535`(缺 `port`、`0`、`65536` 等) |
| `400` | `项目站点需要工作目录`(node/go/python/java 缺 `workDir`)/ `工作目录必须为绝对路径` / `工作目录不能为根目录` / `工作目录不能超过 256 个字符` |
| `400` | `运行环境不存在` / `运行环境未就绪: ...` / `运行环境不匹配: <type> 站点需要 <type> 运行环境` |
| `400` | `环境变量不能超过 50 项` |
| `400` | `仅 Python 站点支持虚拟环境` / `使用虚拟环境必须指定 Python 运行环境` |
| `400` | `仅项目类型站点支持放行端口`(非项目类型携带 `openPort=true`) |
| `400` | `运行用户不能超过 64 个字符` / `运行用户不存在: <name>` |
| `400` | `环境文件必须为绝对路径` / `环境文件不能超过 512 个字符` |
| `400` | `应用名称已存在: <主域名>`(同主域名应用已存在;尚未建站点) |
| `400` | 建站阶段原错误(如 `域名已被站点 N 使用: xx`),同时刚建的应用被回滚卸载 |

### 启动配置不可改(PUT /api/v1/sites/:id)

`command`/`workDir`/`port`/`runtimeId`/`env`/`useVenv`/`installDeps` **均不在更新契约中,创建后不可修改**(PUT 携带这些字段会被忽略;需变更则删除站点重建)。v0.12 的 `openPort`/`runUser`/`envFile`/`autoRestart` 同样**创建后不可经站点更新修改**;`runUser`/`envFile`/`autoRestart` 可经 `PUT /apps/:id` 直接修改关联应用(见 [apps.md](apps.md))。`upstreamAppId`/`upstream` 沿用现有可改字段,但 binary 站点校验要求二者同时携带,清空其一 → 400 `binary 站点必须同时携带 upstreamAppId 与 upstream`。

### 删除联动卸载(DELETE /api/v1/sites/:id)

`type` 为项目类型(node/go/python/java/binary)且 `upstreamAppId` 非空时,删站成功后**联动卸载**关联应用(现有应用卸载路径:异步任务内停止 local 进程并清理应用目录,最后删除应用记录);卸载失败仅记日志,不影响删站结果。其他类型(含携带 `upstreamAppId` 的 proxy/docker 反代站)删除行为不变、不联动。

### 防火墙联动(v0.12)

项目类型站点建站时携带 `openPort=true` → 建站成功后调用防火墙 `AddRule(allow, tcp, <port>, comment=站点主域名)` 放行进程监听端口;**best-effort**:放行失败仅记日志,不回滚、不影响建站响应(响应结构与无 `openPort` 时完全一致)。放行成功后站点记录 **`openPort: true` 标记**(站点详情可见),删除站点时据此回收。

删除站点(项目类型)且**站点带 `openPort` 标记**(即建站时放行成功过)且 `upstream` 能解析出端口(形如 `127.0.0.1:<port>`)时,按规格回收 `allow/<port>/tcp` 规则(**best-effort**,失败仅记日志;规格删除不区分 Comment,建站后改过主域名也能回收):

- **ufw / iptables 模式**:删除 `allow <port>/tcp` 规则。注意规格删除可能命中同规格的其他规则(如用户手动添加的同端口放行);iptables 模式规则不持久化、重启后失效,建议安装 ufw
- **none 模式**(未检测到 ufw/iptables):跳过
- 无 `openPort` 标记的站点(未放行过/放行失败/存量站点)删除时**不触碰防火墙**

## 列表/详情响应新增字段

`GET /api/v1/sites` 与 `GET /api/v1/sites/:id` 的 Site 载荷新增两个字段(创建 `POST /sites` 响应同样返回):

```json
{
  "id": 5,
  "ownerId": 2,
  "ownerUsername": "alice",
  "shared": true,
  "sharedPerms": ["view", "manage"],
  "root": "/opt/litepanel/data/wwwroot/alice/example.com",
  "rootView": "/@shared/alice/example.com",
  "domains": ["example.com"],
  "...": "..."
}
```

- `shared`:当前请求用户是**被共享者**(非归属人、非 admin)时为 `true`;归属人/admin 行恒为 `false`。
- `sharedPerms`:当前请求用户对该站点享有的共享权限,恒含 `view`,顺序 `view`/`manage`/`delete`;**归属人/admin 行恒为 `[]`(非 null)**。
- `rootView`:站点根目录在**文件管理器中的用户视角路径**,按请求用户换算——admin → 服务端绝对路径(同 `root`);归属人 → 相对自身牢笼根(如 `/example.com`);被共享者 → `/@shared/<owner>/<目录名>`(与 [files.md](files.md) 挂载口径一致);**空串 = 无可跳转目录**(代理站无 `root`,或根目录不在请求用户可访问范围内)。站点页「打开网站目录」按钮据此跳转 `/files?path=<rootView>`。
- `openPort`(v0.12):项目站点建站携带 `openPort=true` 且防火墙放行成功后为 `true`(见「防火墙联动」节);删除站点时据此回收规则。

可见性变更(v0.7):普通用户的站点列表/详情除本人站点外,还包含**共享给自己(user 授权)或所有人(all 授权)** 的站点;未共享站点对其保持 404(不泄露存在性)。admin 行为不变(全量,`shared=false`、`sharedPerms=[]`)。

## 操作权限矩阵

归属人/admin 恒全权限;被共享者按授权档位:

| 操作 | 所需权限 | 不足时响应 |
|---|---|---|
| `GET /sites`、`GET /sites/:id` | `view`(任意授权即有) | 未共享 → `404` `站点不存在` |
| `GET /sites/:id/config`(v0.8) | `view`(任意授权即有) | 未共享 → `404` `站点不存在` |
| `GET /sites/:id/logs` | `view`(任意授权即有) | 未共享 → `404` `站点不存在` |
| `GET /sites/:id/php-logs` | `view`(任意授权即有) | 未共享 → `404` `站点不存在`;非 php 站点 → `404` `非 PHP 站点没有 PHP 错误日志` |
| `PUT /sites/:id` | `manage` | `403` `无权修改该站点` |
| `PUT /sites/:id/config`(v0.8,保存站点配置文件) | `manage` | `403` `无权修改该站点` |
| `POST /sites/:id/operations`(enable/disable) | `manage` | `403` `无权修改该站点` |
| `DELETE /sites/:id` | `delete` | `403` `无权删除该站点` |

补充:

- enable/disable 均视为「修改」,与 PUT 同档。
- 站点删除成功后,该站点的全部共享授权**级联清理**(清理失败仅记日志,不阻断删除)。
- 被共享者经 `PUT` 可修改的字段与归属人一致(域名/备注/upstream/root 等,校验规则不变);文件管理器侧的站点目录访问见 [files.md](files.md) 的 `/@shared` 挂载一节。

## 站点访问日志

### GET /api/v1/sites/:id/logs?tail=200&follow=0|1

站点访问日志只读查看(需认证;**权限=站点可见者**:归属人/admin/含 `view` 的被共享者均可读,未共享 → `404` `站点不存在`)。流式语义同通用约定:`follow=0`(默认)返回 `text/plain` 尾部 N 行;`follow=1` 返回 SSE(`text/event-stream`)持续推送。文件缺失(旧站点/尚无流量)返回空文本——接口会顺带创建空日志文件,读取不报错。

- 日志来源:每个 `enabled=true` 站点在生成的 nginx.conf 站点块内配置 `access_log ... litepanel_json`(JSON 行格式;WAF 命中行另带 litepanel_waf 字段),访问日志独立落盘
- 文件位置:`<DataDir>/logs/sites/site-<ID>.log`
- 滚动策略:`roll_size 10mb` × `roll_keep 3`(单文件 10MB,保留 3 份滚动归档)
- 删除站点(`DELETE /sites/:id`)时该站点的日志文件一并删除(删除失败仅记日志,不阻断站点删除)

## 站点 PHP 错误日志

### GET /api/v1/sites/:id/php-logs?tail=200&follow=0|1

PHP 站点(`type=php`)的错误日志只读查看(需认证;**权限=站点可见者**:归属人/admin/含 `view` 的被共享者均可读,未共享 → `404` `站点不存在`)。仅 `type=php` 站点有此日志,**其余类型 → `404` `非 PHP 站点没有 PHP 错误日志`**。流式语义同通用约定:`tail` 默认 200 行;`follow=0`(默认)返回 `text/plain` 尾部 N 行;`follow=1` 返回 SSE(`text/event-stream`)持续推送。文件缺失(尚无 PHP 报错)返回空文本——接口会顺带创建空日志文件,读取不报错。

- 日志来源:生成的 nginx.conf 中 `type=php` 站点块的 `location ~ \.php(/|$)` 内以 `fastcgi_param PHP_VALUE "error_log=<绝对路径>"` 注入,该站点每个请求的 PHP 错误(Warning/Fatal 等,纯文本行,形如 `[18-Oct-2026 09:24:51 UTC] PHP Warning: ...`)独立落盘,不再混入全局 php-fpm 日志
- 文件位置:`<DataDir>/logs/sites/site-<ID>-php.log`
- 删除站点(`DELETE /sites/:id`)时该文件及其滚动归档一并清理(清理失败仅记日志,不阻断站点删除)

请求/响应示例:

```bash
# 尾部 200 行(text/plain)
curl -H "Authorization: Bearer <token>" "http://<host>/api/v1/sites/3/php-logs"

# SSE 持续推送
curl -N -H "Authorization: Bearer <token>" "http://<host>/api/v1/sites/3/php-logs?follow=1"
```

```text
[18-Oct-2026 09:24:51 UTC] PHP Warning:  Undefined variable $x in /opt/lp/data/wwwroot/alice/php.example.com/index.php on line 3
```

错误码:

| 状态 | 场景 |
|---|---|
| `401` | 未认证 / 认证失败或已过期 |
| `404` | 站点不存在(含无权限不可见);或非 PHP 站点(`非 PHP 站点没有 PHP 错误日志`) |

## 站点配置文件(v0.8 配置面板)

v0.8 起 Nginx 配置为「主文件 + 每站独立 .conf」布局:主文件 `dataDir/nginx/nginx.conf` 含全局/http 配置、默认 server 与 `include <dataDir>/nginx/sites/*.conf`;每个站点的指令独立存放于 `dataDir/nginx/sites/site-<ID>.conf`(`enabled=false` 的站点该文件为 `# 站点已停用` 占位)。站点配置面板的 11 个功能页(域名/目录/伪静态/默认文档/重定向/反向代理/防盗链/访问限制/SSL/配置文件/日志)中,配置文件页直接读写本站 .conf:

### GET /api/v1/sites/:id/config

读取本站 .conf 当前内容(需认证;**权限=站点可见者**:归属人/admin/含 `view` 的被共享者,未共享 → `404` `站点不存在`)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "content": "example.com {\n\tencode gzip\n\troot * /srv/www\n\tfile_server\n}\n",
    "rawMode": false,
    "path": "/opt/litepanel/nginx/sites/site-3.conf"
  }
}
```

- `content`:本站 .conf 全文;文件不存在(从未生成)时按 DB 即时渲染返回,**不落盘**
- `rawMode`:`true` 表示配置文件被手动修改过(前端黄条提示:本页保存将覆盖手改并恢复面板生成)
- `path`:配置文件绝对路径(前端展示用)

### PUT /api/v1/sites/:id/config

保存本站 .conf(需认证;归属人/admin,或含 `manage` 权限的被共享者,不足 → `403` `无权修改该站点`)。body 二选一:

- `{"content": "..."}` **手改**:面板把全量配置(主文件 + 各站 .conf,本站用提交内容)组装到临时目录执行 `nginx -t`(Nginx 二进制已安装时)——**校验失败返回 `500 配置校验失败: <nginx 输出摘要>` 且不落盘,零副作用**;通过则原子落盘本站 .conf 并置 `rawMode=true`
- `{"reset": true}` **恢复面板生成**:按站点当前 DB 数据重新渲染覆盖本站 .conf,`rawMode=false`

```bash
# 手改
curl -X PUT -H "Authorization: Bearer <token>" -H "Content-Type: application/json" \
  -d '{"content": "example.com {\n\trespond \"hello\" 200\n}\n"}' \
  "http://<host>/api/v1/sites/3/config"

# 恢复面板生成
curl -X PUT -H "Authorization: Bearer <token>" -H "Content-Type: application/json" \
  -d '{"reset": true}' "http://<host>/api/v1/sites/3/config"
```

```json
// 200(返回最终内容与手改标记)
{ "code": 0, "message": "success", "data": { "ok": true, "rawMode": true, "content": "example.com {\n\trespond \"hello\" 200\n}\n" } }
// 400 content 与 reset 同时提供(或都缺省)
{ "code": 400, "message": "content 与 reset 只能提供其一", "data": null }
// 500 nginx -t/reload 失败(不落盘)
{ "code": 500, "message": "配置校验失败: <nginx 输出摘要>", "data": null }
// 403 / 404
{ "code": 403, "message": "无权修改该站点", "data": null }
{ "code": 404, "message": "站点不存在", "data": null }
```

补充语义:

- 保存成功后向 Nginx master 进程发 SIGHUP 热加载(未运行则跳过);reload 失败返回 500 带输出摘要
- 成功写入审计 `site.config`(targetType=`site`,detail=`manual` 或 `reset`)
- `PUT /sites/:id`、enable/disable 与 `{reset:true}` 都会**重新生成并覆盖**本站 .conf 并把 `rawMode` 复位 `false`

## 伪静态模板(v0.8 配置面板)

### GET /api/v1/sites/rewrite-templates

伪静态模板列表(需认证即可,无资源权限要求)。返回 6 项,按 `generic → wordpress → thinkphp → laravel → typecho → discuz_x3` 排序;`custom` 为前端固定选项,不在列表。模板 `content` 为 Nginx server 块内指令,生成配置时注入站点 server 块;`custom` 同样填写 Nginx server 块内指令(旧 Caddy 指令不兼容,须人工改写)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "items": [
      {
        "key": "generic",
        "name": "通用单入口(PHP)",
        "description": "未命中静态文件时统一回退 index.php,适用于普通单入口 PHP 应用",
        "content": "# 未命中静态文件时回退 index.php\n@fallback {\n\tnot path /index.php*\n\tnot file\n}\nrewrite @fallback /index.php"
      },
      { "key": "wordpress", "name": "WordPress", "...": "..." },
      { "key": "thinkphp", "name": "ThinkPHP", "...": "..." },
      { "key": "laravel", "name": "Laravel", "...": "..." },
      { "key": "typecho", "name": "Typecho", "...": "..." },
      { "key": "discuz_x3", "name": "Discuz! X3", "...": "..." }
    ]
  }
}
// 401
{ "code": 401, "message": "未认证", "data": null }
```

错误码:

| 状态 | 场景 |
|---|---|
| `401` | 未认证 / 认证失败或已过期 |
