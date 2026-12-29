# LitePanel API 文档 v1

面板版本 `0.1.0`。基础前缀 `/api/v1`。

## 通用约定

### 响应 envelope

- 成功:HTTP `200`,`{"code":0,"message":"success","data":<载荷>}`
- 失败:HTTP `4xx/5xx`,`{"code":<同HTTP状态码>,"message":"<错误说明>","data":null}`

```json
// 成功示例
{ "code": 0, "message": "success", "data": { "initialized": false } }
// 失败示例
{ "code": 401, "message": "未认证", "data": null }
```

### 认证

- 除 `GET /auth/status`、`POST /auth/setup`、`POST /auth/login` 外,全部接口需要 `Authorization: Bearer <jwt>`。
- SSE 接口(EventSource 无法带 header)另支持 `?token=<jwt>` 查询参数。
- 未认证或令牌过期 → `401`;账号被禁用后令牌立即失效(每次请求校验用户状态)→ `401`。
- JWT HS256(v0.13 起带 `sid` 设备会话,无限期有效,吊销/改密即失效;详见 [auth.md](auth.md));secret 首次启动随机生成并持久化;claims 含 uid/role/sid。

### 角色(v0.5)

- `role` 取 `admin` / `user`;setup 创建的首个用户为 admin,其余由 admin 创建。
- 权限总则:
  - **admin-only 接口**(下文各节标注):普通用户调用 → `403` `需要管理员权限`。
  - **归属资源**(apps/sites/tasks):普通用户仅能查看/操作自己的资源;访问他人资源(含 admin 资源)→ `404`(不泄露存在性);admin 无限制。v0.7 起,被共享给自己的站点/容器(sites/containers)按共享权限(view/manage/delete)可见可操作,详见 Shares 一节。
  - 域名全局唯一(跨用户亦冲突);应用名仅每用户内唯一。

### 流式日志

- `follow=1`:`Content-Type: text/event-stream`,每行日志一条事件 `data: <文本>\n\n`,先发送尾部 N 行,之后持续推送新行(文件类日志 1s 轮询)。
- `follow=0`(默认):`Content-Type: text/plain; charset=utf-8`,返回尾部 N 行文本。
- `tail` 参数默认 `200`。

### 状态枚举

| 实体 | 取值 |
|---|---|
| App.status | `installing` / `running` / `stopped` / `uninstalling` / `error` / `unknown` |
| App.mode | `docker` / `local` |
| Runtime.status | `installing` / `ready` / `error` / `uninstalling` |
| Runtime.name | `node` / `python` / `java` / `go` / `php` |
| Task.status | `pending` / `running` / `success` / `failed` / `canceled` |
| Task.type | `app_install` / `app_uninstall` / `runtime_install` / `runtime_uninstall` / `dependency` / `component_install` / `cron` / `sysapp_install` / `sysapp_uninstall` / `image.pull` / `compose.op` / `php_ext_install` / `php_ext_uninstall` / `store_sync` |

### 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | 参数校验失败 / 业务规则不允许(如重名、Docker 应用非停止态修改、旧密码错误、未安装 Docker 的 Docker 操作) |
| 401 | 未认证 / 令牌无效或过期 / 账号已禁用 / 登录凭据错误 |
| 403 | 普通用户调用 admin-only 接口 |
| 404 | 资源不存在(含跨用户访问他人资源) |
| 500 | 服务端内部错误 |
| 502 | 运行环境版本源拉取失败 |

---

## Auth 认证

> v0.13 会话化认证(设备会话查看/吊销、登出、App 扫码绑定、App 扫码确认网页端登录、全站会话管理)完整契约见 [docs/api/auth.md](api/auth.md)。

### GET /api/v1/auth/status

是否已初始化管理员(公开)。

```json
// 200
{ "code": 0, "message": "success", "data": { "initialized": false } }
```

### POST /api/v1/auth/setup

首次初始化管理员(公开)。已初始化 → 400;username 需 3-32 字符、以小写字母或下划线开头、只能含小写字母/数字/下划线/连字符(`^[a-z_][a-z0-9_-]{2,31}$`),且不得为系统保留名(root/www-data/nginx/mysql/postgres/redis/docker/nobody/daemon/bin/sys/systemd-network/systemd-resolve/messagebus/sshd/ftp/www/git/ubuntu/debian/centos;`admin` 允许);password ≥ 8 位,否则 400。创建管理员同步创建同名系统用户(nologin),家目录 `/home/<username>`(权限 711)。

请求:

```json
{ "username": "admin", "password": "passw0rd123" }
```

响应:

```json
// 200
{ "code": 0, "message": "success", "data": { "token": "eyJhbGciOi..." } }
// 400 已初始化
{ "code": 400, "message": "面板已初始化,禁止重复设置", "data": null }
// 400 弱密码
{ "code": 400, "message": "密码长度至少 8 位", "data": null }
```

### POST /api/v1/auth/login

登录(公开)。凭据错误 → 401;账号被禁用 → 401 `账号已被禁用`。

请求:

```json
{ "username": "admin", "password": "passw0rd123" }
```

响应:

```json
// 200
{ "code": 0, "message": "success", "data": { "token": "eyJhbGciOi..." } }
// 401
{ "code": 401, "message": "用户名或密码错误", "data": null }
{ "code": 401, "message": "账号已被禁用", "data": null }
```

### GET /api/v1/auth/me

当前用户信息(需认证)。`navPrefs` 为该用户的菜单偏好(见 [docs/api/me-preferences.md](api/me-preferences.md)),未保存过为 `null`;`avatar` 为头像三态之一(见 [docs/api/me-profile.md](api/me-profile.md)):空串 `""`(默认)、预设键 `a01`..`a12`、自定义路径 `/api/v1/avatars/<uid>.png`(上传见 [docs/api/me-avatar.md](api/me-avatar.md))。

```json
// 200
{ "code": 0, "message": "success", "data": { "id": 1, "username": "admin", "role": "admin", "navPrefs": null, "avatar": "" } }
```

---

## Dashboard 概览

### GET /api/v1/dashboard/overview

系统概览(需认证;**v0.7.3 起对全部登录用户开放只读**,此前为 admin-only)。CPU 采样耗时约 200ms。注意 `counts` 为**全站**计数;`/system/info`(系统信息卡数据源)仍为 admin-only。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "cpu": { "percent": 12.5, "cores": 16, "model": "AMD Ryzen 7 5800H" },
    "mem": { "total": 16121319424, "used": 6453395456, "percent": 40.0 },
    "swap": { "total": 17179860992, "used": 8163328 },
    "disk": { "total": 308045667328, "used": 194599354368, "percent": 64.2 },
    "load": { "load1": 2.46, "load5": 1.45, "load15": 1.07 },
    "uptime": 1959,
    "net": { "rxTotal": 115706588, "txTotal": 115706588 },
    "platform": "fedora",
    "hostname": "myhost",
    "kernel": "6.10.3-200.fc40.x86_64",
    "arch": "amd64",
    "counts": {
      "apps": 3, "appsRunning": 1, "runtimes": 2, "tasksRunning": 1,
      "containers": 5, "containersRunning": 3
    }
  }
}
```

说明:`uptime` 单位秒;`mem`/`swap`/`disk`/`net` 字节数;未安装 Docker 时 `containers`/`containersRunning` 为 0。

### GET /api/v1/dashboard/mine

个人概览(需认证;v0.5,所有人可用)。普通用户的概览页数据源;不含任何系统级指标。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "username": "alice",
    "counts": {
      "apps": 2, "appsRunning": 1, "sites": 3, "tasksRunning": 0,
      "crons": 1, "databases": 2, "containers": 1,
      "sharedSites": 1, "sharedContainers": 0
    }
  }
}
```

说明(v0.7.2 起 `counts` 新增 5 项,此前仅有前 4 项):

- `crons` / `databases`:归属自己的计划任务数、数据库归属记录数(admin 为全量计数);
- `containers`:`litepanel.owner` 标签归属自己的 Docker 容器数(admin 为全量);未安装 Docker 或守护进程异常时恒为 0,不影响其余字段;
- `sharedSites` / `sharedContainers`:共享给自己(指定用户或所有人)的站点/容器数;admin 恒为 0,不统计他人共享的资源。

---

## System 系统

### GET /api/v1/system/info

系统信息(需认证;**admin-only**,普通用户 → 403)。Docker 可用性缓存 30s。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "os": "linux",
    "platform": "fedora",
    "platformVersion": "44",
    "kernel": "7.2.9-200.fc44.x86_64",
    "arch": "amd64",
    "hostname": "fedora",
    "panelVersion": "0.1.0",
    "dataDir": "/opt/litepanel",
    "docker": { "installed": false, "version": "", "compose": false }
  }
}
```

---

## Apps 应用管理

App 模型:

```json
{
  "id": 1,
  "name": "web",
  "description": "官网",
  "mode": "docker",
  "status": "running",
  "image": "nginx:1.27",
  "ports": [ { "host": 8080, "container": 80, "protocol": "tcp" } ],
  "volumes": [ { "host": "/srv/www", "container": "/usr/share/nginx/html" } ],
  "env": [ { "name": "TZ", "value": "Asia/Shanghai" } ],
  "command": "",
  "workdir": "",
  "runtimeId": null,
  "autostart": true,
  "containerName": "lp-1-web",
  "pid": 0,
  "message": "",
  "ownerId": 1,
  "ownerUsername": "admin",
  "createdAt": "2026-10-17T22:00:00+08:00",
  "updatedAt": "2026-10-17T22:00:00+08:00"
}
```

- `ports`/`volumes`/`env` 未配置时为 `null`;`runtimeId` 为 `number|null`;`pid` 为进程号(未运行为 0);`message` 为异常信息(如进程退出码、镜像拉取失败原因)。
- `ownerId`/`ownerUsername` 为归属用户(v0.5;admin 可见所有归属,普通用户恒为自己的用户名)。
- docker 模式容器命名规则 `lp-<id>-<name>`,创建时统一打标签 `litepanel.owner=<ownerUsername>`。
- 未安装 Docker 时:创建 docker 应用与 docker 应用操作返回 400 `未安装 Docker`。

### GET /api/v1/apps

应用列表(需认证)。普通用户仅返回自己的应用;admin 返回全部。docker 模式应用在 Docker 可用时,用容器实际状态校正 `status`(仅校正 running/stopped/unknown,不覆盖 installing/uninstalling/error)。

```json
// 200
{ "code": 0, "message": "success", "data": [ { "id": 1, "...": "..." } ] }
```

### POST /api/v1/apps

创建应用(需认证)。归属当前用户(admin 创建的应用归 admin 自己)。同名校验按当前用户范围:仅与自己名下应用重名才 400。

docker 模式请求(`image` 必填;`autoStart` 缺省 `true`):

```json
{
  "name": "web",
  "description": "官网",
  "mode": "docker",
  "image": "nginx:1.27",
  "ports": [ { "host": 8080, "container": 80, "protocol": "tcp" } ],
  "volumes": [ { "host": "/srv/www", "container": "/usr/share/nginx/html" } ],
  "env": [ { "name": "TZ", "value": "Asia/Shanghai" } ],
  "autoStart": true
}
```

docker 模式响应(异步任务:docker pull → 创建并启动容器;初始 `status=installing`):

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": { "app": { "id": 2, "status": "installing", "...": "..." }, "taskId": 1 }
}
```

local 模式请求(`command`、`workdir` 必填;`autostart` 缺省 `false`;`runtimeId` 可选):

```json
{
  "name": "api",
  "description": "后端服务",
  "mode": "local",
  "command": "node server.js",
  "workdir": "/srv/api",
  "runtimeId": 1,
  "env": [ { "name": "NODE_ENV", "value": "production" } ],
  "autostart": true
}
```

local 模式响应(创建后 `status=stopped`,无任务):

```json
// 200
{ "code": 0, "message": "success", "data": { "app": { "id": 3, "status": "stopped", "...": "..." } } }
```

错误:

| HTTP | message 示例 |
|---|---|
| 400 | `应用名称已存在: web` / `Docker 应用必须指定镜像` / `本地应用必须指定启动命令` / `本地应用必须指定工作目录` / `未安装 Docker` / `不支持的应用模式: xxx` |

### GET /api/v1/apps/:id

应用详情(需认证)。不存在或非本人资源(普通用户)→ 404 `应用不存在`。

### PUT /api/v1/apps/:id

更新应用配置(需认证;仅资源归属者或 admin)。字段均可选,未提供不修改;**docker 应用仅 `status=stopped` 可修改,否则 400**;local 应用任意状态可改。

请求:

```json
{
  "description": "新描述",
  "image": "nginx:1.28",
  "ports": [ { "host": 9090, "container": 80, "protocol": "tcp" } ],
  "volumes": [ { "host": "/srv/www2", "container": "/usr/share/nginx/html" } ],
  "env": [ { "name": "TZ", "value": "UTC" } ],
  "command": "node server.js",
  "workdir": "/srv/api2",
  "autostart": false
}
```

响应:`data` 为更新后的 App。docker 应用修改后执行 `start` 操作会用新配置重建容器生效。

### POST /api/v1/apps/:id/operations

生命周期操作(需认证;仅资源归属者或 admin)。`operation` 取值:

- `start` / `stop` / `restart`:同步执行,`data` 为操作后的 App。
  - docker `start`:若旧容器存在先 `docker rm -f`,再用当前配置 `docker run` 重建(改配置后重启生效)。
  - local `start`:校验 workdir 存在、runtimeId(如传)为 ready,否则 400;`/bin/bash -c <command>` 托管子进程(独立进程组),stdout/stderr 追加 `dataDir/apps/<id>/app.log`;进程异常退出 → `status=error` + `message`。
  - local `stop`:SIGTERM 进程组,10s 未退出 SIGKILL;未运行时幂等返回当前状态。
- `uninstall`:异步任务,响应 `data:{"taskId":N}`。
  - docker:`docker rm -f` 容器(保留镜像);docker 不可用时跳过容器清理仅删记录。
  - local:停止进程并删除 `dataDir/apps/<id>` 目录。
  - 完成后删除应用记录(之后 GET → 404)。

```json
// start/stop/restart 200
{ "code": 0, "message": "success", "data": { "id": 3, "status": "running", "...": "..." } }
// uninstall 200
{ "code": 0, "message": "success", "data": { "taskId": 7 } }
// 400
{ "code": 400, "message": "工作目录不存在: /not/exist", "data": null }
```

### GET /api/v1/apps/:id/logs?tail=200&follow=0|1

应用日志(需认证,仅资源归属者或 admin,支持 `?token=`)。

- docker 应用:`docker logs`(未安装 Docker → 400 `未安装 Docker`);follow 模式 `docker logs -f` 流式转 SSE。
- local 应用:读 `dataDir/apps/<id>/app.log` 尾部 N 行;follow=1 时 1s 轮询文件增长推送 SSE。

```
# follow=1(text/event-stream)
data: [2026-10-17 22:00:01] server listening on 3000

data: [2026-10-17 22:00:05] GET /api 200

# follow=0(text/plain)
[2026-10-17 22:00:01] server listening on 3000
[2026-10-17 22:00:05] GET /api 200
```

---

## Runtimes 运行环境

Runtime 模型(原生安装到 `dataDir/runtimes/<name>/<version>`,非 Docker):

```json
{
  "id": 1,
  "name": "node",
  "version": "22.11.0",
  "flavor": "",
  "status": "ready",
  "installPath": "/opt/litepanel/runtimes/node/22.11.0",
  "binPath": "/opt/litepanel/runtimes/node/22.11.0/bin/node",
  "isDefault": true,
  "message": "",
  "createdAt": "2026-10-17T22:18:22+08:00"
}
```

- `flavor` 编译方式(新增):`""`(空串,视为 `static`)= 预编译分发包安装;`source` = 源码编译安装(仅 php,见 POST /runtimes 的 flavor 说明;支持 phpize 在线编译扩展,见 PHP 扩展管理一节)。

默认版本 symlink:`dataDir/bin/<name>` → 该版本主可执行(node→`bin/node`,python→`bin/python3`,java→`bin/java`,go→`bin/go`,php→`bin/php`)。同时设为默认的版本会「配置到命令行」:在 `/usr/local/bin/<name>` 提供同名命令(非 php 为指向该版本主可执行的符号链接;php 为 0755 sh 包装脚本,内容为 `#!/bin/sh` + `# litepanel-managed` 标记行 + `export PHPRC=<php.ini 路径>` + `exec <binPath> "$@"`),使 `php -V`、`go version` 等可直接在 shell 使用。若 `/usr/local/bin/<name>` 已存在且非面板管理(符号链接指向 `dataDir` 内路径,或普通文件内容含 `litepanel-managed` 标记行,即视为面板管理),返回 400「`/usr/local/bin/<name>` 已存在且非面板管理,请手动处理」,不覆盖。面板启动时对账:为所有 ready 且已设默认的运行环境自动重建 `/usr/local/bin/<name>`(兜住升级前已设默认的存量部署;失败仅记日志,不阻塞启动)。

### GET /api/v1/runtimes

运行环境列表(需认证;所有人可读,普通用户用于建站/建应用时选择版本)。

### GET /api/v1/runtimes/remote?name=node&flavor=

可安装版本列表(需认证,**admin-only**,普通用户 → 403),新 → 旧,≤50 条(php 例外,见下)。`name` 取 `node|python|java|go|php`,其他 → 400。`flavor` 可选:缺省/`static` → 预编译分发列表(现行为,见下);`source` → 源码编译版本列表(**仅 `name=php`**;其他环境传 `source` → 400 `该环境不支持源码编译`;非法值 → 400)。

版本源(flavor 缺省/static):node → nodejs.org/dist/index.json;go → go.dev/dl(过滤 rc/beta);java → Adoptium available_releases(显示 `jdk-<major>`);python → astral-sh/python-build-standalone latest release(x86_64 install_only 资产);php → dl.static-php.dev 分发列表(fpm 包按 arch 过滤,amd64→`linux-x86_64`、arm64→`linux-aarch64`,版本降序去重)。拉取失败 → 502。

**php 特例(flavor 缺省/static)**:列表头部固定加入 `7.4`(legacy 版本,非 static-php.dev 源——static-php.dev 无 7.x 分发,7.4 改从 Ubuntu focal 归档提取安装,见 POST /runtimes);去重不挤掉 8.x 条目,上限放宽为 51 条仅 php 场景。

**flavor=source(php)**:返回内置源码编译版本表(8.2/8.3/8.4/8.5 分支各取当前最新 patch,新 → 旧;当前为 `8.5.11` / `8.4.26` / `8.3.35` / `8.2.34`,随官方发版手动更新),不经网络拉取。

```json
// 200
{ "code": 0, "message": "success", "data": [ { "version": "26.12.0" }, { "version": "26.11.1" } ] }
// 200(flavor=source)
{ "code": 0, "message": "success", "data": [ { "version": "8.5.11" }, { "version": "8.4.26" }, { "version": "8.3.35" }, { "version": "8.2.34" } ] }
// 400 非 php 环境传 source
{ "code": 400, "message": "该环境不支持源码编译", "data": null }
```

### POST /api/v1/runtimes

安装运行环境(需认证,**admin-only**,普通用户 → 403)。异步任务:流式下载官方 tarball(任务日志周期输出已下载 MB)→ 解压(去顶层目录)→ 落位 `dataDir/runtimes/<name>/<version>` → 该 name 首个版本自动设默认并建 symlink,同步在 `/usr/local/bin/<name>` 配置到命令行(见章首说明;冲突时任务失败,`status=error` + `message`)→ `status=ready`;失败 → `status=error` + `message`。php 非 legacy 版本安装完成且设为默认时,若 `<installPath>/etc/php.ini` 缺失会创建引导文件(内容仅一行 `; litepanel-managed php.ini`)。

**php 特殊流程(cli + fpm 双包)**:从 static-php.dev 依次下载 `php-<version>-cli-linux-<arch>.tar.gz` 与 `php-<version>-fpm-linux-<arch>.tar.gz`(每个包内为单个可执行文件,分别解出 `php` 与 `php-fpm` 落位 `<installPath>/bin/` 并 chmod 0755),再依次执行 `php -v`、`php-fpm -v` 校验并记入任务日志;`binPath` 为 `<installPath>/bin/php`。

**php 7.4(legacy)特殊流程**:`version=7.4` 不走 static-php.dev,改从 Ubuntu focal 归档下载 9 个官方 deb(amd64 → `http://archive.ubuntu.com/ubuntu`,arm64 → `http://ports.ubuntu.com/ubuntu`;php7.4-cli/fpm/common/mysql/mbstring + libssl1.1、libsodium23、libapparmor1、libmysqlclient21 运行库),面板纯 Go 解包(ar + xz + tar,无外部命令)逐包提取到 `<installPath>/rootfs/`;随后生成:

- `<installPath>/php.ini`:`extension_dir="<installPath>/rootfs/usr/lib/php/20190902"`,按序加载 `mysqlnd.so` → `pdo.so` → `pdo_mysql.so` → `mysqli.so` → `mbstring.so`(顺序固定,pdo_mysql 必须在 pdo 之后)
- `<installPath>/bin/php` 与 `<installPath>/bin/php-fpm`(0755 sh 包装脚本):`export LD_LIBRARY_PATH=<installPath>/rootfs/usr/lib/<x86_64|aarch64>-linux-gnu` 与 `PHPRC=<installPath>/php.ini` 后分别 `exec rootfs/usr/bin/php7.4`、`rootfs/usr/sbin/php-fpm7.4`,`"$@"` 透传;`bin/php-fpm` 命名与 static-php.dev 安装布局一致

安装收尾执行 `bin/php -v` 校验输出须含 `PHP 7.4`(记入任务日志),`binPath` 为 `<installPath>/bin/php`;IsDefault/状态流转/失败回写与通用流程一致。

**php 源码编译安装(flavor=source)**:请求携带 `"flavor": "source"`(仅 `name=php`;其他环境 + source → 400 `该环境不支持源码编译`),`version` 须在源码编译版本表内(见 GET /runtimes/remote 的 flavor=source;表外 → 400 `不支持的源码编译版本: <v>`;7.4 仅存在于 static 流程)。同步前置:检测到受支持的包管理器(dnf/yum/apt)且具备 root 或免密 sudo,否则 400。任务(`type=runtime_install`,任务名 `编译安装 PHP <version>`)流程:

1. 工具链:LookPath 检测 `gcc`/`make`/`pkg-config`/`autoconf`,缺失则用包管理器安装(apt:`build-essential autoconf pkg-config`;dnf:`gcc gcc-c++ make autoconf pkgconf-pkg-config`),并幂等安装编译依赖库(apt:`libxml2-dev libsqlite3-dev libssl-dev libcurl4-openssl-dev libonig-dev libzip-dev libpng-dev libjpeg-dev libfreetype6-dev`;dnf:`libxml2-devel openssl-devel libcurl-devel sqlite-devel oniguruma-devel libzip-devel libpng-devel libjpeg-turbo-devel freetype-devel`);每步输出进任务日志
2. 下载源码包:首选 `https://www.php.net/distributions/php-<v>.tar.gz`,失败自动回退 `https://mirrors.nju.edu.cn/php/php-<v>.tar.gz` → 解压到 `dataDir/source/php/php-<v>`(任务开始会清理上次失败残留)
3. `./configure --prefix=<installPath> --with-config-file-path=<installPath>/etc --with-openssl --with-curl --with-zip --with-freetype --with-jpeg --with-mysqli --with-pdo-mysql --enable-mysqlnd --enable-mbstring --enable-sockets --enable-bcmath --enable-pcntl --enable-fpm --enable-opcache --disable-intl --disable-fileinfo`(参数不被该版本识别时任务直接失败,日志可见)
4. `make -jN`(N = min(逻辑核数, 物理内存GB, 8),下限 1)→ `make install`(安装到 `<installPath>`)
5. 后置:复制源码包内 `php.ini-production` → `<installPath>/etc/php.ini`(缺失时写引导文件);`ln -sf ../sbin/php-fpm <installPath>/bin/php-fpm`;下载 composer 到 `<installPath>/bin/`(可选步骤,失败仅日志警告不失败)
6. 校验 `<installPath>/bin/php -v` 与 `<installPath>/bin/php-fpm -v` → `status=ready`,`flavor=source`,`binPath=<installPath>/bin/php`;首个版本自动设默认 + 命令行配置(与通用流程一致)。失败回写 `status=error` + `message`,解压残留由下次安装清理

请求/响应:

```json
// 请求(flavor 可选,缺省 = static 预编译分发安装)
{ "name": "node", "version": "22.11.0" }
{ "name": "php", "version": "8.4.26", "flavor": "source" }
// 200
{ "code": 0, "message": "success", "data": { "runtime": { "id": 1, "status": "installing", "...": "..." }, "taskId": 1 } }
// 400 已存在
{ "code": 400, "message": "运行环境已存在: node 22.11.0", "data": null }
// 400 flavor 非法
{ "code": 400, "message": "不支持的 flavor: deb(仅支持 static/source)", "data": null }
// 400 非 php + source
{ "code": 400, "message": "该环境不支持源码编译", "data": null }
// 400 source 版本不在表内
{ "code": 400, "message": "不支持的源码编译版本: 8.9.9", "data": null }
// 400 source 环境前置不满足
{ "code": 400, "message": "源码编译安装需要 root 权限或免密 sudo", "data": null }
{ "code": 400, "message": "未检测到受支持的包管理器(dnf/yum/apt),无法源码编译安装", "data": null }
```

下载地址(amd64;arm64 映射 node→arm64、go→arm64、java→aarch64、python→aarch64、php→aarch64):

- node: `https://nodejs.org/dist/v{V}/node-v{V}-linux-x64.tar.gz`
- go: `https://go.dev/dl/go{V}.linux-amd64.tar.gz`
- java(version 存 major,如 `jdk-21`): `https://api.adoptium.net/v3/binary/latest/{major}/ga/linux/x64/jdk/hotspot/normal/eclipse`
- python: python-build-standalone latest release 匹配版本的 `browser_download_url`
- php: `https://dl.static-php.dev/static-php-cli/common/php-{V}-cli-linux-x86_64.tar.gz` 与 `.../php-{V}-fpm-linux-x86_64.tar.gz`

### POST /api/v1/runtimes/:id/default

设为默认版本(需认证,**admin-only**):更新 `dataDir/bin/<name>` symlink,并在 `/usr/local/bin/<name>` 同步提供命令(非 php 符号链接 → `binPath`;php 为 0755 sh 包装,`export PHPRC=<php.ini 路径>` 后 `exec <binPath> "$@"`;php.ini 缺失时先创建引导文件),同 name 其他版本 `isDefault` 置 false。仅 ready 状态可设,否则 400;`/usr/local/bin/<name>` 已存在且非面板管理 → 400(此时库内默认标记与现有软链不变)。

```json
// 200
{ "code": 0, "message": "success", "data": { "id": 2, "isDefault": true, "...": "..." } }
// 400 /usr/local/bin 冲突
{ "code": 400, "message": "/usr/local/bin/php 已存在且非面板管理,请手动处理", "data": null }
```

### POST /api/v1/runtimes/:id/unlink

取消配置到命令行(需认证,**admin-only**):删除 `dataDir/bin/<name>` 软链与 `/usr/local/bin/<name>` 命令(两者不存在均视为成功;`/usr/local/bin/<name>` 仅在是面板管理的条目时删除,外来文件保留不动),并把该 name **全部版本** `isDefault` 置 false。不影响安装目录与各版本可用性(依赖命令、应用引用不受牵连),之后可随时再经 `POST /runtimes/:id/default` 重新设默认。返回更新后的 runtime。

```json
// 200
{ "code": 0, "message": "success", "data": { "id": 1, "isDefault": false, "...": "..." } }
// 404
{ "code": 404, "message": "运行环境不存在", "data": null }
```

### POST /api/v1/runtimes/:id/reinstall

一键重新安装(需认证,**admin-only**):仅 `status=error`(安装失败)的运行环境可重装,按原 `name`/`version`/`flavor` 重跑安装任务(复用 POST /runtimes 的对应安装分支与全部校验;`flavor=source` 时同样做包管理器 + 特权同步前置,不满足 → 400)。状态先重置为 `installing` 并清空 `message`,随后任务内失败仍会落回 `status=error` + `message`,可再次重装。

面板启动对账:遗留任务已因重启统一判失败后,仍处于 `installing`/`uninstalling` 的运行环境记录自动改判 `error`(`message=面板重启导致任务中断,请重新安装`),避免状态永久卡死(此前既不可卸载也不可重装),之后可走本端点或 DELETE 卸载。

```json
// 200
{ "code": 0, "message": "success", "data": { "runtime": { "id": 3, "status": "installing", "...": "..." }, "taskId": 9 } }
// 400 非 error 状态
{ "code": 400, "message": "仅安装失败的运行环境可重新安装(当前状态: ready)", "data": null }
// 404
{ "code": 404, "message": "运行环境不存在", "data": null }
```

### DELETE /api/v1/runtimes/:id

卸载运行环境(需认证,**admin-only**)。异步任务:删除安装目录与记录;默认版本自动切到同 name 其他 ready 版本(同时在 `/usr/local/bin/<name>` 重新配置命令;无接替版本则删除 `dataDir/bin/<name>` 软链与 `/usr/local/bin/<name>` 面板管理条目)。**有 `app.runtimeId` 引用时 400 拒绝**。

php 额外保护(v0.16 多实例):被卸载版本的 `major.minor` 仍被任何站点(不限 enabled)`phpVersion` 引用、且该 minor 无其他 ready php 运行环境来源时 → 400;无站点引用(或同 minor 另有来源)则放行,放行时同步停掉该 minor 的 php-fpm 实例(若在运行)。

```json
// 200
{ "code": 0, "message": "success", "data": { "taskId": 8 } }
// 400 被引用
{ "code": 400, "message": "该运行环境正被 1 个应用引用,无法卸载", "data": null }
// 400 该 minor 仍被站点引用且无其他来源
{ "code": 400, "message": "仍有站点使用 PHP 8.2,请先切换这些站点的版本", "data": null }
```

### POST /api/v1/runtimes/:id/dependencies

在指定目录执行依赖命令(需认证,**admin-only**)。异步任务,输出进任务日志。`workdir` 必填(存在,否则 400);`args` 与 `command` 恰好提供其一,否则 400。

- `args` 模式:前置该环境默认包管理器(node→`npm`,python→`pip3`,go→`go`);**java / php 无默认包管理器,传 args → 400**。
- `command` 模式:经 `/bin/bash -lc` 执行。
- 两种模式 PATH 均前置该环境 binPath 所在目录。

请求/响应:

```json
// args 模式
{ "workdir": "/srv/api", "args": ["install", "--registry=https://registry.npmmirror.com"] }
// command 模式
{ "workdir": "/srv/api", "command": "npm ci && npm run build" }
// 200
{ "code": 0, "message": "success", "data": { "taskId": 9 } }
// 400(java / php)
{ "code": 400, "message": "Java 无默认包管理器,请使用 command 模式", "data": null }
{ "code": 400, "message": "PHP 无默认包管理器,请使用 command 模式", "data": null }
```

### PHP 运行环境管理(`/runtimes/:id/php/*`,全部 **admin-only**)

针对单个 PHP 运行环境的管理端点(宝塔式:模块查看、phpinfo、php.ini 配置、FPM 配置)。**通用校验**:runtime 不存在 → 404「运行环境不存在」;`name != php` 或 `status != ready` → 400。涉及执行 php 子命令的端点超时 10s;ini 文件存在时执行时注入 `PHPRC=<php.ini 路径>`。

php.ini 路径规则:php 7.4(legacy)为 `<installPath>/php.ini`(安装时生成);其他版本为 `<installPath>/etc/php.ini`(缺失时由「设为默认」「PUT ini」创建引导文件,内容仅一行 `; litepanel-managed php.ini`;**GET 不落盘**)。

#### GET /api/v1/runtimes/:id/php/modules

已加载模块列表(执行 `<binPath> -m`,按行拆分,过滤空行与 `[` 开头的分节头行)。

```json
// 200
{ "code": 0, "message": "success", "data": { "modules": ["Core", "date", "Zend OPcache"] } }
// 500 执行失败
{ "code": 500, "message": "php -m 失败: ...", "data": null }
```

#### GET /api/v1/runtimes/:id/php/info

phpinfo 原文(执行 `<binPath> -i` 的 stdout 原样返回)。

```json
// 200
{ "code": 0, "message": "success", "data": { "raw": "phpinfo()\nPHP Version => 8.4.8\n..." } }
```

#### GET /api/v1/runtimes/:id/php/ini

读取 php.ini(不落盘)。`sections` 键序固定;文件缺失时 `exists=false`、`raw=""`、sections 各值为 `null`(`disableFunctions` 为 `[]`);键在文件中缺失时对应值为 `null`。

```json
// 200(文件存在示例)
{
  "code": 0,
  "message": "success",
  "data": {
    "path": "/opt/litepanel/runtimes/php/8.4.8/etc/php.ini",
    "exists": true,
    "raw": "; litepanel-managed php.ini\nmemory_limit = 256M\n",
    "sections": {
      "upload": { "uploadMaxFilesize": "128M", "postMaxSize": null },
      "timeout": { "maxExecutionTime": "30", "maxInputTime": null, "defaultSocketTimeout": null },
      "performance": { "memoryLimit": "256M", "opcacheEnable": "1", "opcacheMemoryConsumption": null, "opcacheInternedStringsBuffer": null, "opcacheMaxAcceleratedFiles": null },
      "session": { "saveHandler": "files", "savePath": null, "gcMaxLifetime": null },
      "disableFunctions": ["exec", "system"]
    }
  }
}
```

#### PUT /api/v1/runtimes/:id/php/ini/sections

结构化部分更新 php.ini:请求体为 sections 的部分或全部(各子对象可选,**omitted 的键不动**),逐键行级 upsert(已存在的激活键原位替换值、同名激活键去重保留第一处、缺失则在文件尾追加;注释/空行/其他行保留),文件缺失先创建。校验失败 → 400 并带字段名,不落盘。

**空值语义:字符串键显式传 `""`、`disableFunctions` 显式传 `[]` = 从 ini 删除该键,回退 PHP 内置默认**(键不存在时为 no-op)。除 omitted 与空值外均须通过校验:

- `uploadMaxFilesize` / `postMaxSize` / `memoryLimit`:空串,或 `^\d+([KMG])?$`(大小写不敏感)
- `maxExecutionTime` / `maxInputTime` / `defaultSocketTimeout` / `gcMaxLifetime` / `opcacheMemoryConsumption` / `opcacheInternedStringsBuffer` / `opcacheMaxAcceleratedFiles`:空串,或非负整数
- `opcacheEnable`:空串、`0` 或 `1`
- `saveHandler`:空串,或 ≤64 字符、无空白
- `savePath`:禁换行(其余路径字符放行,空串=清除)
- `disableFunctions`:空数组=清除;非空时每项匹配 `^[A-Za-z_][A-Za-z0-9_]*$`(写入时逗号连接、无空格)

写入成功后,若该 runtime 的 major.minor 对应的 php-fpm 实例(v0.16 多实例,见 [PHP-FPM](#php-fpmphp-站点运行时))运行中,自动重启**该实例**(`restarted=true`);否则 `restarted=false`。

```json
// 请求(部分更新,只动这两个键)
{ "upload": { "uploadMaxFilesize": "256M", "postMaxSize": "256M" }, "performance": { "memoryLimit": "512M" } }
// 200
{ "code": 0, "message": "success", "data": { "restarted": false, "iniPath": "/opt/litepanel/runtimes/php/8.4.8/etc/php.ini" } }
// 400 校验失败
{ "code": 400, "message": "uploadMaxFilesize 格式非法: \"12MB\"(须为空或非负整数,可带 K/M/G 后缀)", "data": null }
```

#### PUT /api/v1/runtimes/:id/php/ini/raw

php.ini 原文整文件写入(≤512KB,超限 400;文件缺失先建目录)。写入成功后按与上一端点相同的规则自动重启 php-fpm(仅该 runtime major.minor 对应的实例)。

```json
// 请求
{ "raw": "; my php.ini\nmemory_limit = 1G\n" }
// 200
{ "code": 0, "message": "success", "data": { "restarted": false, "iniPath": "/opt/litepanel/runtimes/php/8.4.8/etc/php.ini" } }
// 400 超限
{ "code": 400, "message": "raw 超过 512KB 限制", "data": null }
```

#### GET /api/v1/runtimes/:id/php/fpm-config

读取面板托管的 php-fpm 配置(v0.16 多实例:该 runtime 的 `major.minor` 实例 conf,`dataDir/php-fpm/<major.minor>/php-fpm.conf`)。配置文件缺失时先按引导模板落盘(含慢日志 `slowlog = dataDir/php-fpm/<major.minor>/slow.log` 与 `request_slowlog_timeout = 3`)再返回;`path` 为该实例的 conf 绝对路径。

```json
// 200
{ "code": 0, "message": "success", "data": { "path": "/opt/litepanel/php-fpm/8.4/php-fpm.conf", "raw": "[global]\npid = ...\n..." } }
```

#### PUT /api/v1/runtimes/:id/php/fpm-config

更新 php-fpm 配置(v0.16:写该 runtime `major.minor` 实例的 conf):先写临时文件执行 `<php-fpm 二进制> --test --fpm-config <tmp>`(二进制按 minor 解析规则取);测试失败 → 400 附测试输出,正式配置不落盘。通过后原样写入正式路径;若该实例运行中则只自动 `restart` 它(其他实例不受影响)。

```json
// 请求(≤512KB)
{ "raw": "[global]\ndaemonize = no\n\n[www]\nlisten = /opt/litepanel/php-fpm/8.4/fpm.sock\n" }
// 200
{ "code": 0, "message": "success", "data": { "path": "/opt/litepanel/php-fpm/8.4/php-fpm.conf", "restarted": true } }
// 400 测试失败
{ "code": 400, "message": "php-fpm 配置测试失败: ERROR: ...", "data": null }
// 400 该 minor 无可用二进制
{ "code": 400, "message": "PHP 8.4 未安装或未就绪", "data": null }
```

### PHP 扩展管理(`/runtimes/:id/php/extensions*`,全部 **admin-only**)

PHP 扩展在线安装/卸载(phpize 机制,宝塔式):**仅对 `flavor=source` 的 PHP 运行环境开放**(`flavor` 为空/static → 400 `静态编译 PHP 不支持在线安装扩展`)。通用校验(全部端点):runtime 不存在 → 404「运行环境不存在」;`name != php` 或 `status != ready` → 400。同一 runtime 存在进行中的扩展任务(`type` 为 `php_ext_install`/`php_ext_uninstall` 且 `status` 为 `pending`/`running`)时,安装/卸载 → 400 `有扩展任务进行中`。安装还要求包管理器(dnf/yum/apt)与 root/免密 sudo,缺失 → 400。

内置注册表(8 项):`redis`/`apcu`/`xdebug`(zend_extension)/`mongodb`/`memcached`/`imagick`(pecl 编译,memcached/imagick 自动装系统依赖)、`opcache`(PHP 内置,仅写 ini 启用)、`ioncube`(官方 loader 包拷贝,精确版本校验在安装任务内进行,不支持时任务失败 `ionCube 暂不支持 PHP <v>`)。pecl 扩展版本按 PHP 主版本(如 `8.4`)匹配注册表,表外主版本 → 任务失败 `不支持的 PHP 版本: <v>`。

#### GET /api/v1/runtimes/:id/php/extensions

扩展列表:注册表全量 + 自定义已装扩展(解析 `etc/php.ini` 的 `extension=`/`zend_extension=` 行,`.so` 名不在注册表的以 `type="自定义(pecl)"` 追加)。`installed`:`flavor=source` 时实测 `<binPath> -m`(模块名含扩展名,不区分大小写);static 直接全 `false`。`supported`:pecl 按主版本键判定;`opcache`/`ioncube` 恒 `true`(ionCube 精确校验延迟到安装任务内)。`busy`:存在进行中扩展任务。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "flavor": "source",
    "busy": false,
    "extensions": [
      { "name": "redis", "type": "缓存器", "desc": "PHP Redis 客户端,连接与操作 Redis", "installed": true, "supported": true },
      { "name": "xdebug", "type": "调试器", "desc": "调试与性能分析扩展", "installed": false, "supported": true },
      { "name": "opcache", "type": "性能", "desc": "字节码缓存(PHP 内置,启用即用)", "installed": false, "supported": true },
      { "name": "mycustom", "type": "自定义(pecl)", "desc": "", "installed": true, "supported": true }
    ]
  }
}
// 404 / 403 / 400 同通用校验
```

#### POST /api/v1/runtimes/:id/php/extensions

安装注册表扩展(异步任务,`type=php_ext_install`,任务名 `安装扩展 <name> PHP <version>`,日志含依赖安装/phpize/configure/make 全程输出)。同步校验失败 → 400(通用校验、静态 flavor、注册表外 `不支持的扩展: <name>`、已安装 `扩展已安装: <name>`);任务内失败(pecl 下载/编译、`php -m` 校验未出现模块名并提示检查系统依赖等)→ 任务 `failed`,记录不变。

```json
// 请求
{ "name": "redis" }
// 200
{ "code": 0, "message": "success", "data": { "taskId": 12 } }
// 400 静态 flavor
{ "code": 400, "message": "静态编译 PHP 不支持在线安装扩展", "data": null }
// 400 注册表外
{ "code": 400, "message": "不支持的扩展: mcrypt", "data": null }
```

#### POST /api/v1/runtimes/:id/php/extensions/pecl

安装自定义 pecl 包(异步任务,同上类型)。`package` 须匹配 `^[a-z][a-z0-9_]*$`(≤64 字符,否则 400 `非法的 pecl 包名`);`version` 为空时自动从 `https://pecl.php.net/rest/r/<package>/latest.txt` 取最新稳定版(非 200 → 400 `pecl 上不存在该包: <package>`);`version` 非空时按指定版本安装。

```json
// 请求
{ "package": "swoole", "version": "" }
// 200
{ "code": 0, "message": "success", "data": { "taskId": 13 } }
// 400 非法包名
{ "code": 400, "message": "非法的 pecl 包名: Bad-Pkg(须匹配 ^[a-z][a-z0-9_]*$,≤64 字符)", "data": null }
// 400 pecl 无此包
{ "code": 400, "message": "pecl 上不存在该包: nosuchpkg", "data": null }
```

#### DELETE /api/v1/runtimes/:id/php/extensions/{name}

卸载扩展(异步任务,`type=php_ext_uninstall`,任务名 `卸载扩展 <name> PHP <version>`):删除 php.ini 中的加载行(`extension=` 与 `zend_extension=` 两种键、值含 `<name>.so`)→ 删除扩展目录(`<php-config --extension-dir>`)内的 `<name>.so` → 按需重启 php-fpm(v0.16:仅该 runtime major.minor 对应的实例,运行中才重启)。未安装 → 400 `未安装该扩展: <name>`。

```json
// 200
{ "code": 0, "message": "success", "data": { "taskId": 14 } }
// 400 未安装
{ "code": 400, "message": "未安装该扩展: redis", "data": null }
// 404 / 403 同通用校验
```

---

## Tasks 任务中心

Task 模型:

```json
{
  "id": 1,
  "type": "runtime_install",
  "name": "安装运行环境 node 22.11.0",
  "status": "success",
  "targetType": "runtime",
  "targetId": 1,
  "error": "",
  "userId": 1,
  "username": "admin",
  "createdAt": "2026-10-17T22:18:22+08:00",
  "startedAt": "2026-10-17T22:18:22+08:00",
  "finishedAt": "2026-10-17T22:18:45+08:00"
}
```

`targetType` 取 `app`/`runtime`/`component`,`targetId` 为对应记录 id(可为 `null`,如 Nginx 安装任务);`startedAt`/`finishedAt` 未发生时为 `null`;取消的任务 `error="已取消"`。面板重启会把遗留 `pending/running` 任务标记 `failed`,`error="面板重启导致任务中断"`。`userId`/`username` 为发起人(v0.5);普通用户仅能查看/取消自己的任务。

### GET /api/v1/tasks?status=&type=&page=1&pageSize=20

分页查询(需认证;普通用户仅自己的任务,admin 全量),按 id 倒序;`status`/`type` 可选过滤;`page` 默认 1,`pageSize` 默认 20(上限 100)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "items": [ { "id": 5, "type": "runtime_uninstall", "status": "success", "...": "..." } ],
    "total": 5
  }
}
```

### GET /api/v1/tasks/:id

任务详情(需认证;普通用户访问他人任务 → 404)。不存在 → 404 `任务不存在`。

### GET /api/v1/tasks/:id/logs?tail=200&follow=0|1

任务日志(需认证,仅发起人或 admin,支持 `?token=`),读 `dataDir/tasks/<id>.log`;follow 语义同通用约定(1s 轮询)。

### POST /api/v1/tasks/:id/cancel

取消任务(需认证;仅发起人或 admin)。仅 `pending`/`running` 可取消,否则 400 `任务已结束,无法取消`。取消机制:context + 杀子进程进程组(SIGKILL)。

```json
// 200
{ "code": 0, "message": "success", "data": { "id": 3, "status": "canceled", "error": "已取消", "...": "..." } }
// 400
{ "code": 400, "message": "任务已结束,无法取消", "data": null }
```

---

## Containers 容器(Docker)

**按归属可见(v0.6)**:所有登录用户可用;普通用户仅见带 `litepanel.owner=<自己用户名>` 标签的容器(手动 `docker run` 的无标签容器仅 admin 可见),操作与日志同样按标签校验(非自有 → 404);admin 全量。未安装 Docker 时:列表返回空数组,操作类接口返回 400 `未安装 Docker`。面板创建的容器带标签 `litepanel.owner=<username>`。

**资源共享(v0.7)**:容器还可共享给指定用户或所有人(见 [Shares](#shares-资源共享-v07));被共享(view 及以上)的容器对被共享者可见且 `shared=true`。操作权限:归属人/admin 恒全权限;被共享者 `start/stop/restart` 需 `manage`、`remove` 需 `delete`、日志需 `view`,不足 → 403 `共享权限不足`。详见 [docs/api/containers.md](api/containers.md)。

### GET /api/v1/containers

容器列表(需认证),来自 `docker ps -a --format '{{json .}}'`。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": [
    {
      "id": "a1b2c3d4e5f6",
      "name": "lp-1-web",
      "image": "nginx:1.27",
      "state": "running",
      "status": "Up 2 hours",
      "ports": "0.0.0.0:8080->80/tcp",
      "createdAt": "2026-10-17 21:00:00 +0800 CST",
      "owner": "admin",
      "shared": false
    }
  ]
}
```

`owner` 为 `litepanel.owner` 标签值(v0.6 新增,无标签为空串);`shared` 表示当前用户是被共享者而非归属人(v0.7 新增)。

### POST /api/v1/containers/:id/operations

容器操作(需认证;普通用户仅限带自己标签或被共享的容器,否则 404)。`operation` 取 `start|stop|restart|remove`(remove 为 `docker rm -f`)。被共享者权限不足 → 403 `共享权限不足`。

```json
// 请求
{ "operation": "restart" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "Docker 操作失败: No such container: xxx", "data": null }
// 403 共享权限不足
{ "code": 403, "message": "共享权限不足", "data": null }
```

### GET /api/v1/containers/:id/logs?tail=200

容器日志(需认证;归属人或被共享者(view 及以上)),`text/plain`(无 follow)。

---

## Websites 网站模块(Nginx)

面板用 Nginx 做网站反向代理/静态托管:Nginx 由系统包管理器安装,面板以子进程方式托管自己的实例(配置全部收在数据目录内),站点数据自动生成 nginx.conf 并热加载。存量 Caddy 版升级时:站点数据库记录原样保留,启动时按现有站点重新生成 Nginx 配置,旧 `dataDir/caddy/` 目录保留不删便于回滚;但 custom 伪静态与 RawMode 手改配置里的旧 Caddy 指令不会自动转换,须人工改写为 Nginx 语法。

- 二进制:系统 nginx(依次探测 `LITEPANEL_NGINX_BIN`、`/usr/sbin/nginx`、`/usr/bin/nginx`、`/usr/local/sbin/nginx`、`/usr/local/bin/nginx`、PATH、`<dataDir>/nginx/nginx`);配置:`dataDir/nginx/nginx.conf`(主文件,含全局/http 配置、默认 server 与 `include <dataDir>/nginx/sites/*.conf`,每站 server 块在 `dataDir/nginx/sites/site-<ID>.conf`);日志:`dataDir/nginx/nginx.log`;ACME webroot:`dataDir/nginx/acme-webroot`
- 监听端口默认 80/443,可用环境变量 `LITEPANEL_NGINX_HTTP_PORT` / `LITEPANEL_NGINX_HTTPS_PORT` 覆盖(兼容旧名 `LITEPANEL_CADDY_HTTP_PORT` / `LITEPANEL_CADDY_HTTPS_PORT`)
- 进程策略与本地应用一致:**面板退出时停止 Nginx**;面板启动时若已安装且存在 `enabled=true` 站点则自动拉起。用户显式 stop 后站点变更不再自动拉起,start/restart 后恢复。Nginx 启停与站点解耦:无启用站点也可启动(default_server 返回 404),停用/删除最后一个站点不自动停 Nginx,仅用户显式 stop 才停
- 站点变更统一管线:渲染全部站点 .conf → 组装到临时目录执行真 `nginx -t`(二进制已安装时;失败返回 500 带 stderr 摘要且**不落盘、不落库**)→ 通过后原子落盘 → 已运行则 SIGHUP 热加载,未运行且未显式停止则自动启动;**热加载失败返回 500**(message 含 nginx 输出摘要),站点数据已保存
- HTTPS 三模式(界面文案:关闭/手动上传/申请免费 SSL,建站默认关闭):`http` 关闭,仅 HTTP;`manual` 手动上传证书(HTTPS + HTTP 301 跳转,经 `POST /sites/cert-upload` 上传文件或粘贴 PEM,后端校验格式与证书私钥匹配后存 `<DataDir>/nginx/certs/<指纹>/` 权限 0600,返回 certPath/keyPath 再填入建站请求;手填服务器路径仍兼容);`auto` 申请免费 SSL,由 certbot 以 HTTP-01 自动签发/续期——域名必须解析到本机且 80 端口可达,**通配符域名不支持**;未签发前站点先以 HTTP 服务并保留 `/.well-known/acme-challenge/` 路径,签发成功后自动切换 HTTPS;面板每 12 小时巡检续期(到期前 30 天内续),单站签发失败有 1 小时冷却防打爆 Let's Encrypt 限流。证书位于 `/etc/letsencrypt/live/<首个域名>/`(可用 `LITEPANEL_LETSENCRYPT_DIR` 覆盖根目录)
- 站点访问日志:每个 `enabled=true` 站点块内输出 `access_log`(JSON 格式 `litepanel_json`),独立落盘到 `dataDir/logs/sites/site-<ID>.log`(10MB 滚动保留 3 份);WAF 命中请求另以 `litepanel_waf` 格式写入同文件供事件采集;查看接口见 [GET /sites/:id/logs](#get-apiv1sitesidlogstail200follow01)

### GET /api/v1/websites/status

Nginx 状态(需认证;所有人可读,普通用户用于站点页展示)。`installed` 由二进制探测判定;`running` 由面板进程句柄判定;`version` 实时执行 `nginx -v` 解析(失败为空串);`certbot` 表示 certbot 是否已安装(auto HTTPS 前提)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "nginx": {
      "installed": false,
      "version": "",
      "running": false,
      "httpPort": 80,
      "httpsPort": 443,
      "binaryPath": "/usr/sbin/nginx",
      "configPath": "/opt/litepanel/nginx/nginx.conf",
      "certbot": false
    }
  }
}
```

### POST /api/v1/websites/install

安装 Nginx(需认证,**admin-only**)。无请求体。异步任务(`type=component_install`,`targetType=component`):经系统包管理器(apt-get/dnf/yum/apk 自动探测)安装 `nginx certbot`,任务日志实时输出;安装后 best-effort 停用系统 nginx 服务(`systemctl disable --now nginx`),因为面板以子进程托管自己的实例,避免抢占 80/443;最后以 `nginx -v` 校验,certbot 缺失仅警告(auto HTTPS 不可用)。成功审计 `nginx.install`。

```json
// 200
{ "code": 0, "message": "success", "data": { "taskId": 10 } }
// 400 已安装
{ "code": 400, "message": "Nginx 已安装", "data": null }
```

### POST /api/v1/websites/operations

Nginx 生命周期操作(需认证,**admin-only**)。`operation` 取 `start|stop|restart`;未安装 → 400;`start` 前保证 nginx.conf 已按当前站点生成并通过 `nginx -t`。

```json
// 请求
{ "operation": "restart" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 未安装
{ "code": 400, "message": "Nginx 未安装", "data": null }
// 400 非法操作
{ "code": 400, "message": "不支持的操作: xxx", "data": null }
// 500 启动失败
{ "code": 500, "message": "Nginx 启动失败: ...", "data": null }
```

### GET /api/v1/websites/logs?tail=200&follow=0|1

Nginx 日志(需认证,**admin-only**,支持 `?token=`),读 `dataDir/nginx/nginx.log`,follow 语义同通用约定(text/SSE)。

### GET /api/v1/websites/config

当前生成的主 nginx.conf 全文(需认证,**admin-only**),便于调试。主文件含全局/http 配置、默认 server 与 `include .../sites/*.conf`,站点 server 块在各站点 .conf 内(站点级配置查看见 [GET /sites/:id/config](#get-apiv1sitesidconfig))。文件不存在时返回按当前站点数据即时生成的主文件内容(不落盘)。

### PHP-FPM(php 站点运行时,v0.16 多实例)

php 站点由面板托管的 php-fpm 进程承接(Nginx `fastcgi_pass`);**v0.16 起按 PHP 版本多实例**,每个 `major.minor`(如 `8.2`)一个实例,各 php 站点经 `phpVersion` 选择自己的版本:

- **实例目录** `dataDir/php-fpm/<minor>/`(如 `dataDir/php-fpm/8.2/`),内含 `php-fpm.conf`(引导配置,**仅缺失时生成**,已有配置不覆盖——含用户经 `PUT /runtimes/:id/php/fpm-config` 的修改)、`php-fpm.log`、`slow.log`(`request_slowlog_timeout = 3`)、`php-fpm.pid` 与 `fpm.sock`。遗留单文件布局 `dataDir/php-fpm/php-fpm.conf` 不删除不迁移内容,新实例全部写在子目录
- **监听地址** = `<dataDir>/php-fpm/<minor>/fpm.sock` 绝对路径(Nginx `fastcgi_pass unix:<path>;` 直连;不再使用 TCP 端口,环境变量 `LITEPANEL_PHP_FPM_ADDR` 已废弃)。无任何 ready php 运行环境时生成的 nginx.conf 仍输出占位地址 `127.0.0.1:9000`
- **minor → 二进制解析规则**(冻结):`status=ready` 且 `name=php` 的运行环境中取 `version` 前两段(major.minor)等于该 minor 的集合,`isDefault` 优先,其余取 `version` 字典序最大;二进制为 `<installPath>/bin/php-fpm`。运行环境 `version` 形如 `8.2.29`(static-php.dev)或恰好 `7.4`(legacy)
- **进程策略**与 Nginx 一致:面板退出时停止全部实例;面板启动时先做一次性回填(存量 `type=php` 且 `phpVersion` 为空的站点 → 回填默认运行环境 minor;Setting `phpfpm_multi=v1` 标记,无 ready php 运行环境时本次跳过待下次重试),再对 enabled php 站点 distinct phpVersion 逐个自动拉起(失败仅记日志);创建/enable/切换版本的 php 站点异步拉起对应实例(失败仅记日志)
- 生成的 nginx.conf 中 php 站点块输出 `root <root>;` + `index ...;` + `location ~ \.php(/|$) { fastcgi_pass unix:<socket>; ... }`

#### GET /api/v1/websites/php-fpm/status

php-fpm 实例状态(需认证)。**`data` 为数组**(v0.16 破坏性变更,原为平铺对象):列出全部已装(ready php 运行环境)的 minor,按 minor 升序;每元素 `{version, installed, running, listenAddr, binaryPath, configPath}`——`version` 为 minor;`installed` 由二进制落盘判定;`running` 由面板进程句柄判定;`listenAddr` 为 `unix/<socket>`;`binaryPath` 为该 minor 按解析规则选出的二进制(同 minor 多版本时 `isDefault` 优先、其余字典序最大);`configPath` 为实例 conf。无任何已装版本时为 `[]`。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": [
    {
      "installed": true,
      "version": "8.2",
      "running": true,
      "listenAddr": "unix//opt/litepanel/php-fpm/8.2/fpm.sock",
      "binaryPath": "/opt/litepanel/runtimes/php/8.2.29/bin/php-fpm",
      "configPath": "/opt/litepanel/php-fpm/8.2/php-fpm.conf"
    },
    {
      "installed": true,
      "version": "8.4",
      "running": false,
      "listenAddr": "unix//opt/litepanel/php-fpm/8.4/fpm.sock",
      "binaryPath": "/opt/litepanel/runtimes/php/8.4.8/bin/php-fpm",
      "configPath": "/opt/litepanel/php-fpm/8.4/php-fpm.conf"
    }
  ]
}
```

> `listenAddr` 为 `unix/` + socket 绝对路径(故呈 `unix//opt/...` 双斜杠形态);生成 Nginx 配置时转换为 `fastcgi_pass unix:<绝对路径>;`。

#### POST /api/v1/websites/php-fpm/operations

php-fpm 实例生命周期操作(需认证,**admin-only**)。`operation` 取 `start|stop|restart`;**`version`(minor)必填**,缺失或非 `major.minor` 形态 → 400。`start`/`restart` 前若配置文件缺失会自动生成引导配置(已有配置不覆盖);该 minor 无可用二进制 → 400;已在运行时 `start` 幂等,未运行时 `stop` 幂等。审计 `phpfpm.<operation>` 的 target 记 minor。

```json
// 请求
{ "operation": "restart", "version": "8.2" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 缺 version
{ "code": 400, "message": "请求参数错误: ...(validator)", "data": null }
// 400 version 非法形态
{ "code": 400, "message": "PHP 版本不合法: 8", "data": null }
// 400 该 minor 未安装
{ "code": 400, "message": "PHP 8.2 未安装或未就绪", "data": null }
// 400 非法操作
{ "code": 400, "message": "不支持的操作: xxx", "data": null }
// 500 启动失败
{ "code": 500, "message": "php-fpm 启动失败: ...", "data": null }
```

#### GET /api/v1/websites/php-fpm/logs?tail=200&follow=0|1&type=main&version=8.2

php-fpm 日志(需认证,**admin-only**,支持 `?token=`),follow 语义同通用约定(text/SSE)。**`version`(minor)必填**,缺失 → 400 `必须指定 version`,非法形态 → 400 `PHP 版本不合法: <v>`;`type=main|slow`(缺省 `main`,其他值按 `main` 处理):`main` 读 `dataDir/php-fpm/<version>/php-fpm.log`,`slow` 读慢请求日志 `dataDir/php-fpm/<version>/slow.log`。

---

## Sites 站点

Site 模型(v0.8 起含配置面板字段;`indexDocs`/`redirects`/`proxyRules` 恒为数组,`hotlink`/`accessCtl`/`waf` 未设置为 `null`):

```json
{
  "id": 1,
  "domains": ["example.com", "www.example.com"],
  "type": "proxy",
  "mode": "proxy",
  "upstreamAppId": null,
  "upstream": "127.0.0.1:8080",
  "root": "",
  "rootView": "",
  "httpsMode": "auto",
  "certPath": "",
  "keyPath": "",
  "enabled": true,
  "remark": "生产站点",
  "runDir": "",
  "openBasedir": false,
  "phpVersion": "",
  "indexDocs": [],
  "rewriteName": "",
  "rewriteCustom": "",
  "redirects": [],
  "proxyRules": [],
  "hotlink": null,
  "accessCtl": null,
  "waf": null,
  "rawMode": false,
  "ownerId": 1,
  "ownerUsername": "admin",
  "shared": false,
  "sharedPerms": [],
  "createdAt": "2026-10-17T22:40:00+08:00",
  "updatedAt": "2026-10-17T22:40:00+08:00"
}
```

- `domains` 首项为主域名;条目全局唯一(跨用户亦冲突,冲突提示 `域名已被站点 N 使用`)
- `domains` 条目支持两种形态:
  - **域名条目**:合法域名,字符集 `[a-zA-Z0-9.-]`,允许 `*.` 通配符前缀
  - **地址条目**:`:端口` 或 `IPv4:端口`(如 `:8080`、`192.168.1.10:8080`、`0.0.0.0:9000`);端口 1-65535,IPv4 四段各 0-255 且首位段不得为 0(整体 `0.0.0.0` 例外允许),拒绝前导零;纯 IPv4 无端口(如 `1.2.3.4`)不合法
  - 地址条目同样参与同站去重与跨站占用检查;static/php 站点 `root` 缺省目录名把 `:` 替换为 `_`(`:8080` → `<wwwrootBase>/_8080`);nginx.conf 中地址条目各自生成 HTTP server 块(`listen 8080;` / `listen <IP>:<端口>;`,IP/端口地址无法签发证书),域名条目仍按 `httpsMode` 处理
- `ownerId`/`ownerUsername` 为归属用户(v0.5);v0.7 起普通用户还可见共享给自己的站点(见 [Shares](#shares-资源共享-v07));未共享站点跨用户访问 → 404;admin 全量
- `shared`/`sharedPerms`(v0.7):当前用户为被共享者时 `shared=true` 且 `sharedPerms` 为其享有的权限(恒含 `view`);归属人/admin 行恒为 `false`/`[]`(非 null)。操作权限矩阵:PUT 与 enable/disable 需 `manage`(不足 → 403 `无权修改该站点`),DELETE 需 `delete`(不足 → 403 `无权删除该站点`);详见 [docs/api/website.md](api/website.md)
- `type` 站点类型,取 `static` / `php` / `node` / `go` / `python` / `java` / `docker` / `proxy` / `binary`(前端建站弹窗的 9 个分类 tab)
- `mode` 由服务端按 `type` 推导存储(`static`/`php` → `static`,其余 7 种 → `proxy`),客户端传入的 `mode` 一律忽略;`php` 类型需已安装 PHP 运行环境(见下);`binary` 类型为 v0.10.1 新增——建站即建本地进程应用,Nginx 反代至 `127.0.0.1:<port>`,详见 [POST /sites](#post-apiv1sites) 与 [docs/api/website.md](api/website.md) 的 binary 站点一节
- `php` 类型按 static 站点处理:`root` 缺省自动取 `<wwwrootBase>/<主域名>`(即 `/home/<username>/www/<主域名>`)、创建目录与占位 `index.php`(PHP 代码,输出含域名的占位页);nginx.conf 输出 `root` + `index` + `fastcgi_pass unix:<socket>`;创建/enable 后自动拉起对应版本实例。**`phpVersion`(v0.16)**:PHP 站点版本(`major.minor`,如 `8.2`),建站缺省回填默认运行环境 minor(响应中 php 站点恒非空,其他类型恒空串);版本切换见 [PUT /sites/:id](#put-apiv1sitesid),实例机制见 [PHP-FPM](#php-fpmphp-站点运行时)
- `upstreamAppId` 为 `number|null`,指向面板内应用;指向 docker 应用时生成 `proxy_pass http://127.0.0.1:<该应用第一个 host 端口>;`,否则用 `upstream` 字符串(无 scheme 自动补 `http://`)
- `httpsMode` 取 `auto`(申请免费 SSL)/`http`(关闭)/`manual`(手动上传,提供 `certPath`/`keyPath`,可先经 `POST /sites/cert-upload` 上传:multipart 字段 `cert`/`key` 文件或 JSON `{certPem,keyPem}`,响应 `{certPath,keyPath,domains,expiresAt}`,校验不过 400 不落盘)
- `remark` 备注,≤255 字符
- v0.8 配置面板字段(经 [PUT /sites/:id](#put-apiv1sitesid) 修改,全部可选、未传不修改;未启用的功能不生成任何 Nginx 指令):
  - `runDir` 运行目录:`root` 下相对子目录(如 `public`),Trim `/` 后不含 `..`、不以 `/` 开头,≤128 字符;生成 `root * <root>/<runDir>`
  - `openBasedir` 防跨站(仅 `type=php` 生效):PHP location 内追加 `fastcgi_param PHP_ADMIN_VALUE "open_basedir=<运行根目录>:/tmp:<站点日志目录>";`
  - `indexDocs` 默认文档(有序,≤10 项,每项 `^[A-Za-z0-9._-]+$`):非空时 `file_server` 输出块形式并带 `index` 行
  - `rewriteName` 伪静态:`""` / `generic` / `wordpress` / `thinkphp` / `laravel` / `typecho` / `discuz_x3` / `custom`;模板内容见 [GET /sites/rewrite-templates](#get-apiv1sitesrewrite-templates);`custom` 时 `rewriteCustom` 必填(自定义 Nginx 指令,≤2000 字符)
  - `redirects` 重定向规则(≤20 条,每条 `{id,type,from,to,code,enabled}`):`type=host` 时 `from` 为合法域名/地址条目且不得与任何站点域名重复、`to` 须 `http(s)://` 开头(生成额外站点块 `redir <to>{uri} <code>`);`type=path` 时 `from` 以 `/` 开头且长度>1、无空白与 `{}`(生成 `redir <from> <to> <code>`);`code` ∈ 301/302/307/308
  - `proxyRules` 路径反代规则(≤20 条,每条 `{id,path,target,enabled}`):`path` 以 `/` 开头、长度>1(约定以 `*` 结尾做前缀匹配,如 `/api/*`),生成 `location ^~ <path 前缀> { proxy_pass <target>; }`
  - `hotlink` 防盗链 `{enabled,allowEmpty,domains,exts}`:`enabled` 时 `domains` 1..20(逐项过域名校验,填裸域即可匹配子域 Referer)、`exts` 1..30(每项 `^[a-z0-9]{1,8}$`);生成 `@hotlink_ref` matcher(恒有)与 `@hotlink_absent`/`@hotlink_blank`(`allowEmpty=false` 时追加,拒绝空 Referer)
  - `accessCtl` 访问限制 `{mode,ips}`:`mode` ∈ `off`/`allow`/`deny`;非 `off` 时 `ips` 1..50(合法 IPv4/IPv6/CIDR),白名单(allow)生成 `not remote_ip` matcher、黑名单(deny)生成 `remote_ip` matcher,均以 `respond @acl_deny 403` 收尾
  - `waf` WAF 站点级开关 `{enabled,mode}`(整体替换,nil=不修改):`mode` ∈ `detection`/`blocking`,携带非法值 → 400 `不支持的 WAF 模式: <值>`;全局 WAF 开启且 nginx 已安装时,`enabled=true` 的站点 conf 注入内置特征规则 + `limit_req` 限流(blocking 命中返回 403,detection 仅记录;事件从站点访问日志的 `litepanel_waf` 行采集)。该实现不等价于旧版 Coraza/OWASP CRS。详见 [docs/api/waf.md](api/waf.md)
- `rawMode`(v0.8)配置文件手改标记:`PUT /sites/:id/config {content}` 置 `true`;`PUT /sites/:id`、enable/disable、`{reset:true}` 均会重新生成并覆盖站点 .conf 并复位 `false`
- `rootView` 根目录在文件管理器中的用户视角路径(按请求用户换算:admin → 绝对路径同 `root`;归属人 → `/` + 相对自身牢笼根;被共享者 → `/@shared/<owner>/<目录名>`);空串 = 无可跳转目录(代理站无 `root` 或根目录不可达),前端「打开网站目录」按钮据此跳转 `/files?path=<rootView>`;详见 [docs/api/website.md](api/website.md)

### GET /api/v1/sites

站点列表(需认证)。普通用户返回自己的站点 + 共享给自己/所有人的站点(v0.7);admin 返回全部。

### GET /api/v1/sites/options

建站可选项(需认证)。`wwwrootBase` 为 static/php 站点的默认根目录基址,任何用户(含 admin)均为 `/home/<username>/www`(字段名保留兼容;家目录基址可用 `LITEPANEL_HOME_BASE` 覆盖,默认 `/home`);`homeDir` 为当前用户家目录 `/home/<username>`。static/php 站点 root 缺省取 `<wwwrootBase>/<主域名>`。旧版 `<DataDir>/wwwroot/<username>` 目录在启动时自动迁移到家目录(`LITEPANEL_WWWROOT` 仅作迁移源,已废弃)。

```json
// 200(admin)
{ "code": 0, "message": "success", "data": { "wwwrootBase": "/home/admin/www", "homeDir": "/home/admin" } }
// 200(普通用户 alice)
{ "code": 0, "message": "success", "data": { "wwwrootBase": "/home/alice/www", "homeDir": "/home/alice" } }
```

### POST /api/v1/sites

创建站点(需认证)。归属当前用户。`type` 必填(9 枚举之一);`enabled` 缺省 `true`;`mode` 由 `type` 推导,无需也不信任客户端传入。

proxy 类类型(node/go/python/java/docker/proxy,`upstreamAppId` 与 `upstream` 必须恰好提供其一;`root` 被忽略并清空):

```json
{
  "domains": ["example.com", "www.example.com"],
  "type": "proxy",
  "upstream": "127.0.0.1:8080",
  "httpsMode": "auto",
  "remark": "反代示例"
}
```

binary 类型(v0.10.1,建站即建本地进程应用;`command`/`workDir`/`port` 为该类型专有字段,**仅 `type=binary` 时读取,其他类型一律忽略**):

```json
{
  "domains": ["app.example.com"],
  "type": "binary",
  "command": "./myserver --port 8021",
  "workDir": "/srv/myapp",
  "port": 8021,
  "httpsMode": "auto"
}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `command` | 是 | 启动命令行,TrimSpace 非空、≤500 字符 |
| `workDir` | 否 | 应用工作目录(空/缺省走应用默认处理;local 应用现有校验要求非空,缺省时返回 400 `本地应用必须指定工作目录`) |
| `port` | 是 | 监听端口 1-65535;进程须监听 `127.0.0.1:<port>`,站点反代至它 |

编排语义:

1. 服务端先创建**本地进程应用**:`Apps.Create(mode=local, name=站点主域名(Domains[0]), command, workDir, autoStart=true)`;应用创建失败(重名、缺工作目录等)→ **400 原样返回,尚未建站点**
2. 成功后回填 `site.upstreamAppId = <应用 id>`、`site.upstream = "127.0.0.1:<port>"`,再走统一建站管线(mode 推导为 `proxy`、`root` 清空、nginx.conf 输出 `proxy_pass http://127.0.0.1:<port>;` 反代段,与 node/go 等同)
3. 建站阶段失败(如域名被占)→ 400 返回原错误,**刚创建的应用被回滚卸载**(回滚失败仅记日志,不影响错误返回)
4. 应用初始为 `stopped` 状态,由用户在站点页「本地进程应用」卡片区启动;面板重启时 `autoStart=true` 自动拉起

```json
// 200(响应 site 携带 upstreamAppId 与反代 upstream)
{ "code": 0, "message": "success", "data": { "site": { "id": 3, "type": "binary", "mode": "proxy", "upstreamAppId": 7, "upstream": "127.0.0.1:8021", "root": "", "enabled": true, "...": "..." } } }
// 400 专有字段校验
{ "code": 400, "message": "二进制站点需要启动命令", "data": null }
{ "code": 400, "message": "启动命令不能超过 500 个字符", "data": null }
{ "code": 400, "message": "监听端口需在 1-65535", "data": null }
// 400 应用创建失败(原样透传;尚未建站点)
{ "code": 400, "message": "应用名称已存在: app.example.com", "data": null }
{ "code": 400, "message": "本地应用必须指定工作目录", "data": null }
```

binary 站点的 `command`/`workDir`/`port` **不在 [PUT /sites/:id](#put-apiv1sitesid) 更新契约中,创建后不可修改**(需改配置则删除站点重建);`DELETE /sites/:id` 删除 binary 站点时联动卸载关联应用(见下)。

static 类型(`root` 可省略,省略时自动取 `<wwwrootBase>/<主域名>`;地址条目 `:` 替换为 `_`,如 `:8080` → `<wwwrootBase>/_8080`):

```json
{
  "domains": ["static.example.com"],
  "type": "static",
  "root": "/srv/www",
  "httpsMode": "http"
}
```

static 类型创建时服务端会 `MkdirAll(root, 0o755)`;仅当目录为新建(之前不存在)时写入含域名的占位 `index.html`(UTF-8),已存在的 `index.html` 不会被覆盖。`php` 类型行为相同(root 缺省自动取 `<wwwrootBase>/<主域名>`),占位首页为 PHP 代码的 `index.php`(输出含域名的占位页,已存在目录不覆盖),且要求已安装 PHP 运行环境,否则 400。

地址条目建站示例(监听 IP:端口 / :端口,各自生成 HTTP server 块):

```json
{
  "domains": [":8080"],
  "type": "proxy",
  "upstream": "127.0.0.1:3000",
  "httpsMode": "auto"
}
// 生成的地址块: http://:8080 { ... }
```

php 类型(v0.16 起可携带 `phpVersion`;可空 = 默认运行环境 minor,建站时服务端回填):

```json
{
  "domains": ["wp.example.com"],
  "type": "php",
  "phpVersion": "8.2",
  "httpsMode": "auto"
}
```

manual 证书请求(`httpsMode=manual` 时 `certPath`/`keyPath` 必填且文件须存在):

```json
{
  "domains": ["secure.example.com"],
  "type": "proxy",
  "upstream": "127.0.0.1:9000",
  "httpsMode": "manual",
  "certPath": "/etc/ssl/cert.pem",
  "keyPath": "/etc/ssl/key.pem"
}
```

校验 400(`domains` 每项须为合法域名条目或地址条目,域名条目字符集 `[a-zA-Z0-9.-]` 允许 `*.` 通配符前缀;地址条目 `[:IPv4:]端口` 格式非法——如 `:0`、`:99999`、`256.1.1.1:80`、纯 `1.2.3.4`——同样报 `域名不合法`):

| HTTP | message 示例 |
|---|---|
| 400 | `必须指定域名` / `域名不合法: xx` / `域名重复: xx` / `域名已被站点 2 使用: xx` |
| 400 | `必须指定站点类型` / `不支持的站点类型: xxx` / `备注不能超过 255 个字符` |
| 400 | `PHP 运行环境未安装，请先在「运行环境」页安装 PHP`(`type=php` 且 PHP 运行环境未安装) |
| 400 | `PHP 版本未安装: 9.9`(`type=php` 且 `phpVersion` 未命中任何 ready php 运行环境的 minor) / `仅 PHP 站点支持版本`(非 php 类型携带 `phpVersion`) |
| 400 | `不支持的模式: xxx` / `static 模式必须指定 root` |
| 400 | `proxy 模式必须且只能提供 upstreamAppId 或 upstream 其一` / `上游应用不存在: 99` |
| 400 | `不支持的 httpsMode: xxx` / `manual 模式必须指定证书与私钥路径` / `证书文件不存在: /x.pem` / `私钥文件不存在: /y.pem` |
| 500 | `创建站点根目录失败: xx` / `写入占位 index.html 失败: xx` / `写入占位 index.php 失败: xx`(static/php 建目录/占位页失败) |
| 500 | `Nginx 热加载失败: <nginx 输出摘要>`(站点已保存) |

```json
// 200
{ "code": 0, "message": "success", "data": { "site": { "id": 1, "type": "proxy", "enabled": true, "...": "..." } } }
```

### GET /api/v1/sites/:id

站点详情(需认证;归属人/admin 或被共享者可见,普通用户访问未共享的他人站点 → 404)。不存在 → 404 `站点不存在`。

### PUT /api/v1/sites/:id

更新站点(需认证;归属人/admin,或含 `manage` 权限的被共享者,否则 403 `无权修改该站点`)。字段均可选,未提供不修改;`upstreamAppId` 显式传 `null` 表示清空(与未提供区分);v0.8 起配置面板字段同为可选指针,`nil` = 不修改(`hotlink`/`accessCtl`/`waf` 为整体替换,传对象即整份覆盖)。`type` 不可变:携带 `type` 且与现值不同 → 400 `站点类型不可修改`(因此 `mode` 亦不可改);`remark`/`root`/`upstream` 等可改。**`phpVersion`(v0.16)**:`nil` = 不修改;仅 `type=php` 站点可携带,非 php 站点携带 → 400 `仅 PHP 站点支持版本`;值须命中某 ready php 运行环境的 minor,否则 400 `PHP 版本未安装: <值>`;切换成功后重生成该站 .conf(`fastcgi_pass` 指向新版本实例 socket)并热加载,异步拉起新版本实例。校验规则同创建 + v0.8 面板字段校验(见模型字段说明);变更后重生成该站 .conf(`nginx -t` 通过才落盘)并热加载,`rawMode` 复位 `false`。

binary 站点(v0.10.1):`command`/`workDir`/`port` **不在更新契约中,创建后不可修改**;`upstreamAppId`/`upstream` 沿用现有字段可改,但 binary 站点校验要求二者同时携带(清空其一 → 400 `binary 站点必须同时携带 upstreamAppId 与 upstream`)。

```json
// 请求(旧字段)
{ "domains": ["new.example.com"], "upstream": "127.0.0.1:9090", "remark": "新备注" }
// 请求(v0.8 配置面板字段,均可单独提交)
{
  "runDir": "public", "openBasedir": true,
  "indexDocs": ["index.php", "index.html"],
  "rewriteName": "wordpress", "rewriteCustom": "",
  "redirects":  [{ "id": 1, "type": "host", "from": "www.example.com", "to": "https://example.com", "code": 301, "enabled": true }],
  "proxyRules": [{ "id": 1, "path": "/api/*", "target": "127.0.0.1:3000", "enabled": true }],
  "hotlink":   { "enabled": true, "allowEmpty": false, "domains": ["example.com"], "exts": ["jpg", "png"] },
  "accessCtl": { "mode": "deny", "ips": ["1.2.3.4", "10.0.0.0/8"] },
  "waf":       { "enabled": true, "mode": "blocking" }
}
// 请求(v0.16 切换 PHP 版本)
{ "phpVersion": "8.2" }
// 200(返回完整 Site,含全部新字段)
{ "code": 0, "message": "success", "data": { "id": 1, "upstream": "127.0.0.1:9090", "remark": "新备注", "runDir": "public", "phpVersion": "", "...": "..." } }
// 400 撞其他站点域名
{ "code": 400, "message": "域名已被站点 2 使用: new.example.com", "data": null }
// 400 修改类型
{ "code": 400, "message": "站点类型不可修改", "data": null }
// 400 非法 PHP 版本
{ "code": 400, "message": "PHP 版本未安装: 9.9", "data": null }
// 403 共享权限不足
{ "code": 403, "message": "无权修改该站点", "data": null }
```

v0.8 面板字段校验 400(部分):

| message |
|---|
| `运行目录不能包含 ..` / `运行目录不能超过 128 个字符` |
| `默认文档最多 10 项` / `默认文档不合法: xx` |
| `不支持的伪静态模板: xx` / `自定义伪静态内容不能为空` / `自定义伪静态内容不能超过 2000 个字符` |
| `重定向规则最多 20 条` / `重定向状态码不合法: xxx` / `重定向类型不合法: xx` |
| `重定向来源必须以 / 开头且长度大于 1: xx` / `重定向来源不能包含空白或花括号: xx` |
| `重定向来源不合法: xx` / `重定向来源与站点域名重复: xx` |
| `重定向目标不能为空` / `重定向目标不能包含花括号: xx` / `host 型重定向目标必须以 http(s):// 开头: xx` |
| `路径代理规则最多 20 条` / `路径代理规则必须以 / 开头且长度大于 1: xx` / `路径代理目标不能为空` |
| `防盗链域名数量须在 1..20 之间` / `防盗链域名不合法: xx` / `防盗链后缀数量须在 1..30 之间` / `防盗链后缀不合法: xx` |
| `不支持的访问限制模式: xx` / `IP 列表数量须在 1..50 之间` / `IP 或 CIDR 不合法: xx` |
| `不支持的 WAF 模式: xx` |

`nginx -t` 未通过时返回 `500 配置校验失败: <nginx 输出摘要>`(不落盘,站点数据已保存)。

### GET /api/v1/sites/:id/config

站点配置文件内容(v0.8;需认证;**权限=站点可见者**:归属人/admin/含 `view` 的被共享者,未共享 → 404)。返回本站 .conf(`dataDir/nginx/sites/site-<ID>.conf`)的当前内容、绝对路径与手改标记;文件不存在(从未生成)时按 DB 即时渲染返回(不落盘)。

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
// 404
{ "code": 404, "message": "站点不存在", "data": null }
```

### PUT /api/v1/sites/:id/config

保存站点配置文件(v0.8;需认证;归属人/admin,或含 `manage` 权限的被共享者,否则 403 `无权修改该站点`)。body 二选一:

- `{"content": "..."}` 手改:组装全量配置执行 `nginx -t`(二进制已安装时),**失败返回 500 带 stderr 摘要且不落盘**;通过则原子落盘并置 `rawMode=true`
- `{"reset": true}` 恢复面板生成:按 DB 数据重新渲染覆盖本站 .conf,`rawMode=false`

两者同时提供或都缺省 → 400。成功后热加载(失败 500 带摘要),审计 `site.config`(detail=`manual`/`reset`),返回最终内容。

```json
// 请求(手改)
{ "content": "example.com {\n\trespond \"hello\" 200\n}\n" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true, "rawMode": true, "content": "example.com {\n\trespond \"hello\" 200\n}\n" } }
// 请求(恢复面板生成)
{ "reset": true }
// 200
{ "code": 0, "message": "success", "data": { "ok": true, "rawMode": false, "content": "example.com {\n\tencode gzip\n\t...\n}\n" } }
// 500 validate 未通过(不落盘)
{ "code": 500, "message": "配置校验失败: <nginx 输出摘要>", "data": null }
// 403 共享权限不足
{ "code": 403, "message": "无权修改该站点", "data": null }
// 404
{ "code": 404, "message": "站点不存在", "data": null }
```

### GET /api/v1/sites/rewrite-templates

伪静态模板列表(v0.8;需认证即可)。返回 6 项(key/name/description/content),`custom` 为前端固定选项不在列表;模板内容为冻结值(生成时逐行缩进一层注入站点块)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "items": [
      { "key": "generic", "name": "通用单入口(PHP)", "description": "...", "content": "# 未命中静态文件时回退 index.php\n@fallback {\n\tnot path /index.php*\n\tnot file\n}\nrewrite @fallback /index.php" },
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

### POST /api/v1/sites/:id/operations

站点启停(需认证;归属人/admin,或含 `manage` 权限的被共享者,否则 403 `无权修改该站点`)。`operation` 取 `enable|disable`,执行后重生成 nginx.conf 并热加载,`data` 为操作后的 Site。

```json
// 请求
{ "operation": "disable" }
// 200
{ "code": 0, "message": "success", "data": { "id": 1, "enabled": false, "...": "..." } }
// 400
{ "code": 400, "message": "不支持的操作: xxx", "data": null }
```

### DELETE /api/v1/sites/:id

删除站点(需认证;归属人/admin,或含 `delete` 权限的被共享者,否则 403 `无权删除该站点`)。删除后删除该站点的访问日志文件(失败仅记日志,不阻断删除)、级联清理该站点的全部共享授权,重生成 nginx.conf 并热加载。v0.10.1:`type=binary` 站点删除成功后**联动卸载** `upstreamAppId` 指向的本地进程应用(经现有应用卸载路径,异步任务内停止进程并清理应用目录;卸载失败仅记日志,不影响删站结果);其他类型无联动行为。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 404
{ "code": 404, "message": "站点不存在", "data": null }
// 403 共享权限不足
{ "code": 403, "message": "无权删除该站点", "data": null }
```

### GET /api/v1/sites/:id/logs?tail=200&follow=0|1

站点访问日志(需认证;**权限=站点可见者**:归属人/admin/含 `view` 的被共享者,未共享 → 404),读 `dataDir/logs/sites/site-<ID>.log`(Nginx JSON 访问日志,10MB 滚动保留 3 份;删除站点时一并删除),follow 语义同通用约定(text/SSE);文件缺失返回空文本(接口顺带创建空文件)。详见 [docs/api/website.md](api/website.md) 的站点访问日志一节。

### GET /api/v1/sites/dns-check?domain=example.com

域名解析检查(需认证)。`resolved` 为 `net.LookupHost` 结果(解析失败为空数组);`localIps` 为本机所有网卡 IP;`publicIp` 为 `https://api.ipify.org` 探测的公网出口 IP(5s 超时,失败为 `null`);`match` = `resolved` 与 `localIps ∪ {publicIp}` 是否有交集,`publicIp` 为 `null` 且无交集时为 `null`(无法判定)。缺 `domain` 参数 → 400。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "domain": "example.com",
    "resolved": ["93.184.216.34"],
    "localIps": ["127.0.0.1", "192.168.1.10"],
    "publicIp": "111.8.44.71",
    "match": false
  }
}
// 400
{ "code": 400, "message": "必须指定 domain", "data": null }
```

---

## Users 用户管理(v0.5,admin-only)

普通用户调用本组接口 → 403 `需要管理员权限`。例外:`GET /users/options`(v0.7,全部登录用户)见下。

User 模型:

```json
{
  "id": 2,
  "username": "alice",
  "role": "user",
  "status": "enabled",
  "appCount": 2,
  "siteCount": 3,
  "createdAt": "2026-10-18T10:00:00+08:00"
}
```

- `role` 取 `admin` / `user`;`status` 取 `enabled` / `disabled`(禁用后该用户令牌立即失效,无法登录)
- `appCount`/`siteCount` 为名下应用/站点计数(删除保护提示用)
- 密码哈希不返回;创建/重置密码时密码 ≥ 8 位;username 需 3-32 字符、以小写字母或下划线开头、只能含小写字母/数字/下划线/连字符(`^[a-z_][a-z0-9_-]{2,31}$`),且不得为系统保留名(root/www-data/nginx/mysql/postgres/redis/docker/nobody/daemon/bin/sys/systemd-network/systemd-resolve/messagebus/sshd/ftp/www/git/ubuntu/debian/centos;`admin` 允许)(同 setup 校验)。创建用户同步创建同名系统用户(nologin),家目录 `/home/<username>`(权限 711),站点默认根 `/home/<username>/www/<主域名>`

### GET /api/v1/users

用户列表(需认证,admin-only),按 id 升序。

### POST /api/v1/users

创建用户(需认证,admin-only)。用户名校验同 setup(格式 + 系统保留名黑名单,`admin` 允许);创建成功同步创建同名系统用户(nologin)与家目录 `/home/<username>`(权限 711)。

```json
// 请求
{ "username": "alice", "password": "passw0rd123", "role": "user" }
// 200
{ "code": 0, "message": "success", "data": { "id": 2, "username": "alice", "role": "user", "...": "..." } }
// 400 重名
{ "code": 400, "message": "用户名已存在: alice", "data": null }
```

### PUT /api/v1/users/:id

更新用户(需认证,admin-only)。字段均可选:重置密码(`password`)、启停(`status`)、改角色(`role`)。

```json
// 请求(重置密码)
{ "password": "newpass12345" }
// 请求(禁用)
{ "status": "disabled" }
// 200
{ "code": 0, "message": "success", "data": { "id": 2, "status": "disabled", "...": "..." } }
// 400 禁用/降级自己
{ "code": 400, "message": "不能禁用或降级当前登录的管理员", "data": null }
// 400 最后一个管理员
{ "code": 400, "message": "系统至少需要保留一个启用的管理员", "data": null }
```

### DELETE /api/v1/users/:id

删除用户(需认证,admin-only)。**删除保护:名下仍有应用或站点 → 400**;不能删除自己。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 有资源
{ "code": 400, "message": "该用户名下仍有 2 个应用、3 个站点,请先清理后再删除", "data": null }
// 400 删除自己
{ "code": 400, "message": "不能删除当前登录用户", "data": null }
```

### GET /api/v1/users/options

共享目标候选用户(v0.7,全部登录用户可用):`status=enabled` 的用户,id 升序,仅返回 `username`/`role`。

```json
// 200
{ "code": 0, "message": "success", "data": { "users": [ { "username": "admin", "role": "admin" }, { "username": "alice", "role": "user" } ] } }
```

---

## Shares 资源共享(v0.7)

站点与 Docker 容器可共享给指定用户或所有人,权限三档 `view`(查看,恒有)/ `manage`(修改)/ `delete`(卸载);`manage`、`delete` 隐含 `view`。授权发起人为资源归属人或 admin;被共享者经文件管理器可查看被共享 static 站点的根目录(挂载到 `/@shared/<owner>/<目录名>`,含 `manage` 时可写)。

端点:`GET /shares?resourceType=&resourceKey=`(授权列表,归属人/admin)、`POST /shares`(创建/更新授权)、`DELETE /shares/:id`(撤销)、`GET /shares/mine`(我收到的授权)、`GET /users/options`(共享目标候选用户)。

完整契约(请求/响应示例、错误码、文件挂载说明)见 [docs/api/shares.md](api/shares.md);站点/容器/文件管理器侧的联动变更见 [docs/api/website.md](api/website.md) / [docs/api/containers.md](api/containers.md) / [docs/api/files.md](api/files.md)。

---

## Logs 操作日志(v0.5)

AuditLog 模型:

```json
{
  "id": 1,
  "userId": 2,
  "username": "alice",
  "action": "site.enable",
  "targetType": "site",
  "targetId": 3,
  "targetName": "example.com",
  "detail": "",
  "createdAt": "2026-10-18T11:00:00+08:00"
}
```

- `action` 命名 `<模块>.<动作>`:app.create / app.update / app.delete / app.start / app.stop / app.restart / site.create / site.update / site.config(v0.8) / site.delete / site.enable / site.disable / runtime.install / runtime.uninstall / runtime.default / runtime.unlink / runtime.dependencies / runtime.phpExtInstall / runtime.phpExtInstallPecl / runtime.phpExtUninstall / container.start|stop|restart|remove / nginx.install / nginx.start|stop|restart / phpfpm.start|stop|restart / user.create / user.update / user.delete / auth.password,另含六模块:file.*(list 除外按各写操作)、cron.create|update|delete|run|enable、db.server.* / db.database.* / db.user.* / db.grant / db.revoke / db.query、firewall.enable|rule.add|rule.delete、terminal.open、store.install,系统软件商店:sysstore.install|uninstall|service,以及共享(v0.7):share.grant / share.update / share.revoke;WAF:waf.config.update / waf.events.clear / waf.site.set(P1.5 站点防护批量设置,每个 updated 站点一条);表级管理(v0.8):db.table.view / db.rows.insert|update|delete / db.export / db.import、pg.table.view / pg.rows.insert|update|delete / pg.export / pg.import、sqlite.file.table.view / sqlite.file.rows.insert|update|delete / sqlite.file.export / sqlite.file.import;系统进程(v0.15):process.kill;商店目录与源管理(v0.17+):store.app.create|update|delete、store.source.create|delete|sync
- `targetType` 取 `app`/`site`/`runtime`/`container`/`component`/`user`/`file`/`cron`/`db`/`firewall`/`waf`/`terminal`/`sysapp`/`share`/`process`/`store`;`targetId` 可为 `null`(六模块与共享多无库表 id,以 `targetName` 为主);`targetName` 为人读名称(应用名/主域名/用户名等;共享形如 `site:example.com → bob(view,manage)`);`detail` 为补充摘要(≤255 字符,如错误信息)
- 全部写操作成功后落库(失败操作不记录)

### GET /api/v1/logs?page=1&pageSize=20&userId=&action=

操作日志分页(需认证),按 id 倒序。普通用户仅返回自己的记录(传 `userId` 过滤也只作用于自己);admin 返回全部,可按 `userId`/`action` 过滤。`page` 默认 1,`pageSize` 默认 20(上限 100)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "items": [ { "id": 5, "username": "alice", "action": "site.create", "targetName": "example.com", "...": "..." } ],
    "total": 5
  }
}
```

---

## Settings 设置

### GET /api/v1/settings

面板设置(需认证;**admin-only**,普通用户 → 403)。

```json
// 200
{ "code": 0, "message": "success", "data": { "dataDir": "/opt/litepanel", "serverPort": "8899", "panelVersion": "0.1.0" } }
```

### POST /api/v1/settings/password

修改密码(需认证)。旧密码错误 → 400;新密码 ≥ 8 位,否则 400。

```json
// 请求
{ "oldPassword": "passw0rd123", "newPassword": "newpass12345" }
// 200
{ "code": 0, "message": "success", "data": null }
// 400
{ "code": 400, "message": "旧密码错误", "data": null }
```

---

## 静态资源托管

存在前端构建产物(`LITEPANEL_DIST` 指定,或 `../frontend/dist`、`./frontend/dist`)时,非 `/api` 路径优先返回对应静态文件,未命中回退 `index.html`(SPA fallback);不存在时仅提供 API。缓存策略:`/assets/*`(文件名含内容哈希)返回 `Cache-Control: public, max-age=31536000, immutable`,其余路径与 SPA fallback 返回 `Cache-Control: no-cache`(每次回源校验,发版后浏览器立即拿到新入口)。

## v0.2 六大功能模块

以下模块的完整契约在 `docs/api/` 分文档维护(与代码同步更新):

| 模块 | 前缀 | 文档 |
|---|---|---|
| 文件管理器 | `/api/v1/files` | [docs/api/files.md](api/files.md) |
| 计划任务 | `/api/v1/crons` | [docs/api/cron.md](api/cron.md) |
| MySQL 管理 | `/api/v1/db` | [docs/api/database.md](api/database.md) |
| 终端(WebSocket) | `/api/v1/terminal/ws` | [docs/api/terminal.md](api/terminal.md) |
| 防火墙 | `/api/v1/firewall` | [docs/api/firewall.md](api/firewall.md) |
| WAF 攻击防护 | `/api/v1/waf` | [docs/api/waf.md](api/waf.md) |
| 软件商店 | `/api/v1/store` | [docs/api/store.md](api/store.md) |
| 软件商店目录管理(v0.17,admin-only) | `/api/v1/admin/store` | [docs/api/store.md](api/store.md) |
| 应用源·1Panel 仓库导入(admin-only) | `/api/v1/admin/store/sources` | [docs/api/store.md](api/store.md) |
| 系统软件商店 | `/api/v1/sysstore` | [docs/api/sysstore.md](api/sysstore.md) |
| 资源共享(v0.7) | `/api/v1/shares` | [docs/api/shares.md](api/shares.md) |
| 站点共享变更(v0.7) | `/api/v1/sites` | [docs/api/website.md](api/website.md) |
| 容器共享变更(v0.7) | `/api/v1/containers` | [docs/api/containers.md](api/containers.md) |
| Docker 管理扩展(admin-only) | `/api/v1/docker` | [docs/api/docker.md](api/docker.md) |
| 系统进程管理(v0.15,admin-only) | `/api/v1/processes` | [docs/api/process.md](api/process.md) |
| 系统资源详情(v0.15,admin-only) | `/api/v1/system/resources` | [docs/api/system-resources.md](api/system-resources.md) |
| 按用户菜单偏好 | `/api/v1/me/preferences` | [docs/api/me-preferences.md](api/me-preferences.md) |
| 个人资料-头像(v0.14) | `/api/v1/me/profile` | [docs/api/me-profile.md](api/me-profile.md) |
| 个人资料-自定义头像上传 | `/api/v1/me/avatar` | [docs/api/me-avatar.md](api/me-avatar.md) |
| 自定义头像读取 | `/api/v1/avatars/:file` | [docs/api/me-avatar.md](api/me-avatar.md) |

状态枚举补充:

- `Task.type` 新增 `cron`(计划任务执行,`targetType="cron"`,`targetId=CronJob.ID`)
- `App.storeKey`:软件商店来源标识(如 `mysql@8.0`),手动安装为空

角色权限(v0.6;本节各子文档如与此处冲突,以此处为准):

- **文件管理器 `/files`**(所有登录用户):普通用户根目录锁定家目录 `/home/<username>/`,请求路径按用户视角(`/x` → `<root>/x`)翻译并回译响应;路径穿越或符号链接逃逸 → 403 `路径超出可用范围`;首次访问自动建目录。admin 维持全盘绝对路径
- **计划任务 `/crons`**(所有登录用户):按归属隔离——普通用户仅见/管自己的任务(跨用户 → 404),响应带 `ownerId`/`ownerUsername`;执行产生的 Task 归任务所有者
- **MySQL `/db`**(读写分离):`GET /db/servers`、`GET|POST /db/servers/:id/databases`、`DELETE /db/servers/:id/databases/:name` 所有登录用户;普通用户建库实际库名自动加 `<username>_` 前缀,仅见/仅可删自己名下的库(跨用户 → 404)。服务器 CRUD/测试、`users`/`grants`/`query`(SQL 控制台)维持 **admin-only**
- **终端 `/terminal/ws`**(所有登录用户):普通用户会话工作目录 = 家目录 `/home/<username>`;注意面板以单一系统用户运行,终端即该用户完整权限,非安全隔离边界
- **防火墙 `/firewall`**:`GET /firewall/status` 所有登录用户(只读);`POST /firewall/enable` 与规则增删 **admin-only**
- **WAF `/waf`**(见 [docs/api/waf.md](api/waf.md)):`GET /waf/status`、`GET /waf/config`、`GET /waf/events`、`GET /waf/stats`、`GET /waf/sites`(P1.5 站点防护集中列表,按站点归属/共享过滤)所有登录用户;`PUT /waf/config` 与 `DELETE /waf/events` **admin-only**;`PUT /waf/sites`(P1.5 批量设置站点 WAF)登录即可、逐站校验 manage 权限
- 软件商店 `/store`:`GET /store/apps`、`GET /store/apps/:id` 所有登录用户可读;`POST /store/install` 归当前用户(安装出的应用带归属);`installed` 状态按当前用户名下应用计算(普通用户只见自己装过哪些,admin 见全部)。v0.17 起目录存 DB 并动态管理:管理员经 `/admin/store/apps` 增删改条目、经 `/admin/store/sources` 配置应用源从 1Panel 格式仓库同步导入(均 admin-only,同步为 `store_sync` 异步任务),`GET /store/assets/:file` 为公开 logo 资源路由,详见 [docs/api/store.md](api/store.md)。数据库类应用(mysql/mariadb/postgresql/redis/memcached/mongodb)已迁移至系统软件商店原生安装,Docker 目录不再包含
- 系统软件商店 `/sysstore`(见 [docs/api/sysstore.md](api/sysstore.md)):读接口(capability/apps)所有登录用户可读;写接口(install/uninstall/service)**admin-only**(原生安装全机共用,属系统级变更)

角色权限(v0.7 增补,资源共享):

- **共享管理 `POST/GET/DELETE /shares`**(归属人/admin):仅资源归属人与 admin 可对某资源授权/列授权/撤销;资源不存在或非归属 → 404 `资源不存在或无权访问`(撤销为 `共享不存在或无权访问`)
- **`GET /shares/mine` / `GET /users/options`**(所有登录用户):被共享者视角的授权列表;共享目标候选用户(仅启用用户)
- **被共享者**:站点列表/详情可见(`shared=true` + `sharedPerms`),PUT 与启停需 `manage`(403 `无权修改该站点`)、删除需 `delete`(403 `无权删除该站点`);容器列表可见(`shared=true`),启停需 `manage`、remove 需 `delete`(403 `共享权限不足`)、日志需 `view`;文件管理器经 `/@shared/<owner>/<目录名>` 访问被共享 static 站点根目录,仅 `view` 时写操作 → 403 `该目录为只读共享`

## 环境变量

| 变量 | 默认 | 说明 |
|---|---|---|
| `LITEPANEL_PORT` | `8899` | 监听端口 |
| `LITEPANEL_DATA_DIR` | `/opt/litepanel`(可写),否则 `./data` | 数据目录(数据库、应用日志、任务日志、运行环境) |
| `LITEPANEL_DIST` | `../frontend/dist` → `./frontend/dist` | 前端静态资源目录 |
| `LITEPANEL_HOME_BASE` | `/home` | 用户家目录基址(家目录 `<基址>/<username>`,权限 711;static/php 站点 `root` 缺省取 `<基址>/<username>/www/<主域名>`,`GET /api/v1/sites/options` 的 `wwwrootBase`/`homeDir` 据此返回) |
| `LITEPANEL_WWWROOT` | `<LITEPANEL_DATA_DIR>/wwwroot` | **已废弃**:仅作旧版 `<wwwroot>/<username>` 目录启动自动迁移到家目录的迁移源,不再决定站点根目录 |
| `LITEPANEL_NGINX_HTTP_PORT` | `80` | Nginx HTTP 监听端口(兼容旧名 `LITEPANEL_CADDY_HTTP_PORT`) |
| `LITEPANEL_NGINX_HTTPS_PORT` | `443` | Nginx HTTPS 监听端口(兼容旧名 `LITEPANEL_CADDY_HTTPS_PORT`) |
| `LITEPANEL_PHP_FPM_ADDR` | — | **已废弃**(v0.16 php-fpm 多实例改用 unix socket,`dataDir/php-fpm/<minor>/fpm.sock`;设置该变量不再生效) |
