# Runtimes 运行环境 — 契约(v0.11 useVenv)

运行环境完整契约(模型字段、安装/默认版本/卸载、依赖命令、PHP 管理)见 [docs/api.md](../api.md) 的 Runtimes 章节;本文档维护 v0.11 引入的 `useVenv` 变更,并汇总常用接口速览,与代码同步。

## GET /api/v1/runtimes

运行环境列表(需认证;所有登录用户可读,用于建站/建应用时选择版本)。响应 `data` 为 Runtime 数组。

```bash
curl -H "Authorization: Bearer <token>" "http://<host>/api/v1/runtimes"
```

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": [
    { "id": 3, "name": "python", "version": "3.13.1", "status": "ready", "installPath": "/opt/litepanel/runtimes/python/3.13.1", "binPath": "/opt/litepanel/runtimes/python/3.13.1/bin/python3", "isDefault": true, "message": "", "createdAt": "2026-10-18T22:00:00+08:00" }
  ]
}
// 401
{ "code": 401, "message": "未认证", "data": null }
```

- `status`:`installing` | `ready` | `error` | `uninstalling`;仅 `ready` 可被站点/应用引用与执行依赖命令。

## POST /api/v1/runtimes/:id/dependencies

在指定目录执行依赖命令(需认证,**admin-only**,普通用户 → 403)。异步任务,输出进任务日志。

请求字段:

| 字段 | json 名 | 必填 | 说明 |
|---|---|---|---|
| 工作目录 | `workdir` | 是 | 必须已存在,否则 400 `工作目录不存在: <path>` |
| 参数 | `args` | 与 `command` 二选一 | 前置该环境默认包管理器(node→`npm`、python→`pip3`、go→`go`;java/php 无 → 400) |
| 命令 | `command` | 与 `args` 二选一 | 经 `/bin/bash -lc` 执行 |
| 使用虚拟环境 | `useVenv` | 否(v0.11) | `true` 时要求 `<workdir>/.venv/bin` 目录已存在,否则 400 `虚拟环境不存在,请先在工作目录创建 .venv`;存在时任务 PATH 前置 `<workdir>/.venv/bin`(优先于该环境 bin 目录) |

- `args` 与 `command` 恰好提供其一,否则 400 `args 与 command 必须恰好提供其一`。
- runtime 不存在 → 404 `运行环境不存在`;`status != ready` → 400 `运行环境未就绪(当前: <status>)`。
- 任务 env PATH 前置顺序:`useVenv=true` 时 `<workdir>/.venv/bin` → `<runtime bin 目录>` → `$PATH`;否则 `<runtime bin 目录>` → `$PATH`。
- 响应 `{"taskId": N}`,任务进度经 `GET /tasks/:id`、`GET /tasks/:id/logs` 查询。

请求/响应示例:

```bash
# node 依赖安装(venv 场景多用于 python,此处演示 args 模式)
curl -X POST -H "Authorization: Bearer <token>" -H "Content-Type: application/json" \
  -d '{"workdir":"/srv/api","args":["install","--registry=https://registry.npmmirror.com"]}' \
  "http://<host>/api/v1/runtimes/3/dependencies"

# python 依赖装进虚拟环境
curl -X POST -H "Authorization: Bearer <token>" -H "Content-Type: application/json" \
  -d '{"workdir":"/srv/api","command":"pip3 install -r requirements.txt","useVenv":true}' \
  "http://<host>/api/v1/runtimes/3/dependencies"
```

```json
// 200
{ "code": 0, "message": "success", "data": { "taskId": 30 } }
// 400
{ "code": 400, "message": "虚拟环境不存在,请先在工作目录创建 .venv", "data": null }
{ "code": 400, "message": "工作目录不存在: /not/exist", "data": null }
{ "code": 400, "message": "Java 无默认包管理器,请使用 command 模式", "data": null }
{ "code": 400, "message": "args 与 command 必须恰好提供其一", "data": null }
// 403 / 404
{ "code": 403, "message": "需要管理员权限", "data": null }
{ "code": 404, "message": "运行环境不存在", "data": null }
```

## 其他端点速览

以下端点契约与 [docs/api.md](../api.md) Runtimes 章节一致,此处仅列路径与方法:

| 端点 | 方法 | 权限 |
|---|---|---|
| `/api/v1/runtimes/remote?name=<name>` | GET | admin |
| `/api/v1/runtimes` | POST(admin,安装) | admin |
| `/api/v1/runtimes/:id/default` | POST | admin |
| `/api/v1/runtimes/:id/unlink` | POST | admin |
| `/api/v1/runtimes/:id` | DELETE(卸载,异步) | admin |
| `/api/v1/runtimes/:id/php/modules` / `php/info` / `php/ini` / `php/fpm-config` 等 | GET/PUT | admin |
