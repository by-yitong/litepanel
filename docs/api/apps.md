# Apps 应用 — 契约(v0.11 venv / 本地进程 / v0.12 运行用户·环境文件·守护)

应用完整契约(docker/local 模型字段、创建/更新校验、生命周期操作)见 [docs/api.md](../api.md) 的 Apps 章节;本文档维护 v0.11 引入的 Python 虚拟环境(venv)与 v0.12 引入的运行用户(`runUser`)、环境变量文件(`envFile`)、守护模式(`autoRestart`)相关变更,与代码同步,并汇总应用接口速览。

## App 模型新增字段(v0.11 / v0.12)

```json
{
  "id": 7,
  "name": "py.example.com",
  "mode": "local",
  "status": "running",
  "command": "gunicorn -b 127.0.0.1:8182 app:app",
  "workdir": "/srv/pyapp",
  "runtimeId": 3,
  "venvPath": "/srv/pyapp/.venv",
  "runUser": "www-data",
  "envFile": "/srv/pyapp/.env",
  "autoRestart": true,
  "env": [ { "name": "FLASK_ENV", "value": "production" } ],
  "autostart": true,
  "...": "..."
}
```

- `venvPath`:Python 虚拟环境绝对路径,**空串 = 不使用**;约定 `<workdir>/.venv`。
- venv 生效时,应用启动(`start`/`restart`)的进程 PATH 前置顺序为 `<venvPath>/bin` → `<runtime bin 目录>` → `$PATH`(venv 优先);`<venvPath>/bin` 不是目录 → 400 `虚拟环境不存在,请先创建: <venvPath>`。
- `runUser`(v0.12):运行用户,**空串 = 以面板进程用户运行**。非空时进程以该用户身份启动(Linux,含补充组),要求**面板以 root 运行**——非 root → 400 `设置运行用户需要面板以 root 运行`;用户不存在 → 400 `运行用户不存在: <name>`(≤64 字符,创建/更新时校验)。**安全边界**:以其他用户运行时,对工作目录/项目文件的读写权限由使用者自行保障(面板不做授权调整)。
- `envFile`(v0.12):环境变量文件绝对路径,**空串 = 无**(≤512 字符,创建/更新时校验须绝对路径)。KEY=VALUE 格式:每行 TrimSpace 后,空行与 `#` 开头注释行跳过;无 `=` 的行 → 启动 400 `环境文件格式错误: <行内容>`;键名须匹配 `^[A-Za-z_][A-Za-z0-9_]*$`,违规行 → 启动 400 `环境文件格式错误(键名不合法): <行内容>`;键两侧空白去除;值可被成对单/双引号包裹(剥离,引号内原样保留);**纯 Go 解析,不经 shell source**。同名变量优先级:**系统环境 < PATH 前置(venv/runtime)< envFile < 应用 `env` 数组**。启动时文件不存在 → 400 `环境文件不存在: <path>`。
- `autoRestart`(v0.12):守护模式,缺省 `false`。进程**非人为退出**时自动拉起,行为见下节。

## 守护模式(autoRestart,v0.12)

`autoRestart=true` 的 local 应用,进程退出且非主动停止时:

1. 面板日志记录「进程退出(守护模式),5 秒后自动拉起」,延迟 **5 秒**后重读该应用最新 DB 行;
2. **以 DB 为准**:仅当最新行 `autoRestart=true` 且 `status` 为 `running`/`error` 才拉起——应用已被删除、被显式停止(`status=stopped`)或守护已关闭则不再拉起;
3. **连续快速失败保护**:进程存活 <10 秒即退出的连续拉起达 **5 次** → `status=error`、`message=守护拉起连续失败,已停止自动拉起`,停止拉起;进程存活 ≥10 秒时计数复位;
4. 人为 `stop`、面板退出时的 StopAll(置 `stopping`)不会触发拉起;**显式停止在延迟窗口内同样生效**——`stop` 时即使进程已崩溃(无活动进程)也会落库 `stopped`,阻断窗口内 pending 的自动拉起;
5. 守护拉起本身失败(如工作目录/venv/运行环境问题)→ `status=error`、`message=守护拉起失败: <原因>`,不再继续尝试。

```json
// 守护放弃拉起后的应用状态
{ "id": 7, "status": "error", "message": "守护拉起连续失败,已停止自动拉起", "...": "..." }
```

## GET /api/v1/apps

应用列表(需认证)。普通用户仅返回自己的应用;admin 返回全部。响应 `data` 为 App 数组。

```bash
curl -H "Authorization: Bearer <token>" "http://<host>/api/v1/apps"
```

```json
// 200
{ "code": 0, "message": "success", "data": [ { "id": 7, "mode": "local", "...": "..." } ] }
// 401
{ "code": 401, "message": "未认证", "data": null }
```

## POST /api/v1/apps

创建应用(需认证,归属当前用户)。请求字段见 [docs/api.md](../api.md);**v0.11 新增 `useVenv`**、**v0.12 新增 `runUser`/`envFile`/`autoRestart`**(后三者**仅 `mode=local` 读取**,docker 请求携带不校验、不生效):

| 字段 | json 名 | 校验 | 违反 → 400 |
|---|---|---|---|
| 使用虚拟环境 | `useVenv` | `true` 时必须提供 `runtimeId`,且指向 `status=ready` 的 **python** 运行环境;`venvPath` 自动置 `<workdir>/.venv` | `使用虚拟环境必须指定 Python 运行环境` / `运行环境不存在` / `运行环境未就绪: <name> <version>(<status>)` / `仅 Python 运行环境支持虚拟环境` |
| 运行用户 | `runUser` | 可选,≤64 字符;非空时须为存在的系统用户(两侧空白去除;root 要求在启动时校验) | `运行用户不能超过 64 个字符` / `运行用户不存在: <name>` |
| 环境文件 | `envFile` | 可选,须绝对路径,≤512 字符(两侧空白去除) | `环境文件必须为绝对路径` / `环境文件不能超过 512 个字符` |
| 守护模式 | `autoRestart` | 可选布尔,缺省 `false`;行为见「守护模式」节 | — |

- `useVenv=true`:创建成功后自动发起 **`project_init` 异步任务**(任务名「初始化项目环境 <应用名>」,targetType=`app`):用 runtime 的 `<installPath>/bin/python3 -m venv <venvPath>` 创建虚拟环境 → `<workdir>/requirements.txt` 存在则 `pip3 install -r requirements.txt` 装进 venv(缺失记日志跳过,不算失败)→ **不自动启动应用**(保持「本地应用创建后不自动启动」的现状,`status=stopped`)。响应 `{app, taskId}`。
- `useVenv` 非 true:行为不变。local 模式响应 `{app}`;docker 模式响应 `{app, taskId}`(安装任务)。

请求/响应示例:

```bash
curl -X POST -H "Authorization: Bearer <token>" -H "Content-Type: application/json" \
  -d '{"name":"api","mode":"local","command":"python main.py","workdir":"/srv/api","runtimeId":3,"useVenv":true,"env":[{"name":"PORT","value":"9000"}]}' \
  "http://<host>/api/v1/apps"
```

```json
// 200(useVenv=true)
{ "code": 0, "message": "success", "data": { "app": { "id": 9, "status": "stopped", "venvPath": "/srv/api/.venv", "...": "..." }, "taskId": 15 } }
// 200(useVenv 缺省/false,local 模式,维持旧响应)
{ "code": 0, "message": "success", "data": { "app": { "id": 10, "status": "stopped", "...": "..." } } }
// 400
{ "code": 400, "message": "使用虚拟环境必须指定 Python 运行环境", "data": null }
{ "code": 400, "message": "仅 Python 运行环境支持虚拟环境", "data": null }
{ "code": 400, "message": "运行用户不存在: www-data2", "data": null }
{ "code": 400, "message": "环境文件必须为绝对路径", "data": null }
{ "code": 400, "message": "应用名称已存在: api", "data": null }
```

## PUT /api/v1/apps/:id

更新应用配置(需认证;仅资源归属者或 admin)。完整请求字段见 [docs/api.md](../api.md);**v0.12 新增 `runUser`/`envFile`/`autoRestart` 三个可选字段**,校验与错误文案同上表,增量语义:

- **指针语义:nil = 不修改**(携带即整体替换该字段,空串清除)。
- **仅 local 应用生效**:docker 应用携带这三个字段会被忽略(不校验、不落库)。
- 运行中修改**下次启动生效**(`envFile`/`runUser` 在 `start`/`restart` 时读取;`autoRestart` 立即影响守护行为)。

```bash
curl -X PUT -H "Authorization: Bearer <token>" -H "Content-Type: application/json" \
  -d '{"runUser":"www-data","envFile":"/srv/api/.env","autoRestart":true}' \
  "http://<host>/api/v1/apps/9"
```

```json
// 200
{ "code": 0, "message": "success", "data": { "id": 9, "runUser": "www-data", "envFile": "/srv/api/.env", "autoRestart": true, "...": "..." } }
// 400
{ "code": 400, "message": "运行用户不能超过 64 个字符", "data": null }
{ "code": 400, "message": "环境文件不能超过 512 个字符", "data": null }
// 404(应用不存在或非本人资源)
{ "code": 404, "message": "应用不存在", "data": null }
```

## POST /api/v1/apps/:id/venv

为本地应用创建 Python 虚拟环境并发起依赖安装(v0.11 新端点,需认证;**权限 = 归属人或 admin**,普通用户访问他人应用 → 404)。

- 校验(顺序):`mode != local` → 400 `仅本地应用支持虚拟环境`;`status == running` → 400 `应用运行中,无法创建虚拟环境`;`runtimeId` 为空 → 400 `使用虚拟环境必须指定 Python 运行环境`;`runtimeId` 须指向 `status=ready` 的 python 运行环境(400 同上表)。
- `venvPath` 为空时按 `<workdir>/.venv` 兜底并回填落库。
- 发起 `project_init` 异步任务:创建 venv → `<workdir>/requirements.txt` 存在则装进 venv(缺失跳过)→ **不启动应用**。任务失败(如 python3 创建 venv 失败)→ 任务 `failed`,应用保持原状态。

```bash
curl -X POST -H "Authorization: Bearer <token>" "http://<host>/api/v1/apps/9/venv"
```

```json
// 200
{ "code": 0, "message": "success", "data": { "taskId": 21 } }
// 400
{ "code": 400, "message": "应用运行中,无法创建虚拟环境", "data": null }
{ "code": 400, "message": "仅本地应用支持虚拟环境", "data": null }
// 404(应用不存在或非本人资源)
{ "code": 404, "message": "应用不存在", "data": null }
// 401
{ "code": 401, "message": "未认证", "data": null }
```

任务进度经 `GET /tasks/:id`、`GET /tasks/:id/logs` 查询(venv/依赖安装的命令输出进任务日志)。

## POST /api/v1/apps/:id/operations

生命周期操作(需认证;仅资源归属者或 admin)。`operation` 取值与完整语义见 [docs/api.md](../api.md);v0.11 对 **local `start`/`restart`** 的增量:

- `venvPath` 非空时:先校验 `<venvPath>/bin` 为目录,否则 400 `虚拟环境不存在,请先创建: <venvPath>`;存在则进程 PATH 前置 `<venvPath>/bin`(优先于 runtime bin)。
- runtimeId(如传)仍须为 ready 运行环境,否则 400;环境变量注入进程的逻辑不变(`env` 逐项追加)。

v0.12 对 **local `start`/`restart`** 的增量:

- `envFile` 非空时:解析并注入环境变量(格式与优先级见「App 模型新增字段」);文件不存在 → 400 `环境文件不存在: <path>`,格式错误 → 400 `环境文件格式错误: <行内容>`。
- `runUser` 非空时:进程以该用户启动——用户不存在 → 400 `运行用户不存在: <name>`;面板非 root → 400 `设置运行用户需要面板以 root 运行`。
- `autoRestart=true` 时进程退出由守护接管(见「守护模式」节)。

```json
// start/stop/restart 200
{ "code": 0, "message": "success", "data": { "id": 9, "status": "running", "...": "..." } }
// 400
{ "code": 400, "message": "虚拟环境不存在,请先创建: /srv/api/.venv", "data": null }
```

## GET /api/v1/apps/:id/logs?tail=200&follow=0|1

应用日志(需认证,仅资源归属者或 admin,支持 `?token=`)。docker 应用读 `docker logs`;local 应用读 `dataDir/apps/<id>/app.log` 尾部 N 行,`follow=1` 时 SSE 持续推送。完整契约见 [docs/api.md](../api.md)。

```bash
# 尾部 200 行(text/plain)
curl -H "Authorization: Bearer <token>" "http://<host>/api/v1/apps/9/logs"

# SSE 持续推送
curl -N -H "Authorization: Bearer <token>" "http://<host>/api/v1/apps/9/logs?follow=1"
```

```text
[2026-10-18 22:00:01] * Serving Flask app 'app'
```

错误码:

| 状态 | 场景 |
|---|---|
| `401` | 未认证 / 认证失败或已过期 |
| `404` | 应用不存在(含无权限不可见) |
| `400` | docker 应用且未安装 Docker(`未安装 Docker`) |
