---
name: litepanel
description: 通过 LitePanel 面板管理服务器:建站、部署应用、Docker、计划任务、声明式 apply、一键 deploy,以及管理员 agent 工具(读写文件/跑命令)。用户给出面板地址和 API Token 后使用。
---

# LitePanel AI 接入

LitePanel 是轻量服务器管理面板。AI 通过 **API Token** 操作面板,部署的站点/应用
全部在面板里可见可管(状态、日志、启停、HTTPS、审计)。

**铁律:部署网站、运行二进制、配置反向代理只能走面板 API/MCP/CLI。**
禁止直接改 nginx 配置、禁止 `nohup` 裸跑进程、禁止手改面板数据库。
面板不支持的操作先向用户说明,不要绕过面板。

## 一句话接入

用户把本文件链接发给你,并给出两样东西:

1. **面板地址**:如 `http://服务器IP:8899` 或绑定的域名
2. **API Token**:`lp_` 开头,在面板「设置 → API Token → 新建 Token」创建,只显示一次

拿到后先验证连通(见下),再干活。Token 不要写进仓库、不要打印到公开日志。

## 方式一:客户端脚本(推荐,零依赖)

同目录 `litepanel_client.py`(Python 3 标准库):

```bash
export LITEPANEL_URL="http://服务器IP:8899"
export LITEPANEL_TOKEN="lp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"

python3 litepanel_client.py sites            # 站点列表
python3 litepanel_client.py apps             # 应用列表
python3 litepanel_client.py docker-status    # Docker 状态
python3 litepanel_client.py agent-tools      # agent 工具清单(管理员)
python3 litepanel_client.py get /sites    # 任意 GET /api/v1/<path>
python3 litepanel_client.py post /apply '{"manifest":{"apps":[],"sites":[]},"dryRun":true}'
python3 litepanel_client.py agent exec '{"command":"hostname"}'   # 管理员
```

也可以用 `--url` / `--token` 参数代替环境变量。输出为 JSON,失败时打印
`code/message/hint` 并以非零码退出——**先读 hint 再修正,不要原样重试**。

## 方式二:MCP(支持 MCP 的 AI 客户端首选)

`litepanel` 单二进制自带 MCP stdio 服务。需要服务器上的 `litepanel` 二进制
(面板安装目录里,或从本仓库构建),在 AI 客户端配置:

```json
{
  "mcpServers": {
    "litepanel": {
      "command": "litepanel",
      "args": ["mcp"],
      "env": {
        "LITEPANEL_URL": "http://服务器IP:8899",
        "LITEPANEL_TOKEN": "lp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
      }
    }
  }
}
```

工具:`site_list/site_get/site_create/site_update/site_delete/site_operate`、
`app_list/app_get/app_create/app_operate/app_logs`、
`docker_status/docker_containers`、`cron_list`、
`apply`(声明式清单)、`deploy`(一键部署)、`task_get/task_logs`、
`gofpm_status/gofpm_operate/gofpm_settings/gofpm_logs`(Go 进程池),
以及管理员专属 `agent_*`(见下)。

## 方式三:HTTP API 直连

```http
GET /api/v1/sites
Authorization: Bearer lp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
```

- 完整契约:`GET /api/v1/openapi.json`(Token 可读)
- 统一 envelope:成功 `{"code":0,"message":"success","data":...}`;
  失败带 `code/message/hint`,hint 是下一步怎么做
- 可选头 `X-LitePanel-Source: cli|mcp` 声明来源,审计日志据此记录

常用接口:

| 接口 | 说明 |
| --- | --- |
| `GET/POST /api/v1/sites` | 站点列表 / 创建(类型 static/php/node/go/python/java/docker/proxy/binary) |
| `GET/PUT/DELETE /api/v1/sites/:id` | 站点详情 / 更新 / 删除 |
| `POST /api/v1/sites/:id/operations` | 启用/停用站点 |
| `GET/POST /api/v1/apps` | 应用列表 / 创建(mode: docker 容器 / local 本地进程) |
| `POST /api/v1/apps/:id/operations` | start/stop/restart/uninstall |
| `GET /api/v1/apps/:id/logs` | 应用日志 |
| `GET /api/v1/docker/status`、`GET /api/v1/containers` | Docker 状态 / 容器列表 |
| `GET /api/v1/crons` | 计划任务列表 |
| `POST /api/v1/apply` | 声明式清单收敛(见下) |
| `POST /api/v1/deploy` | 一键部署,返回 `{taskId}` |
| `GET /api/v1/tasks/:id`、`GET /api/v1/tasks/:id/logs` | 异步任务与日志 |
| `GET /api/v1/approvals` | 写审批状态 |
| `GET /api/v1/agent/tools`、`POST /api/v1/agent/tools/:name` | agent 工具(管理员) |

字段细节以 `openapi.json` 为准,不要凭记忆猜字段名。

## 声明式 apply(整套环境一次对齐,幂等)

```json
POST /api/v1/apply
{
  "manifest": {
    "apps": [
      {"name": "my-api", "type": "local", "command": "./my-api",
       "workdir": "apps/my-api", "port": 8080, "autoStart": true},
      {"name": "redis", "type": "docker", "image": "redis:7", "port": 6379}
    ],
    "sites": [
      {"domains": ["api.example.com"], "type": "proxy", "port": 8080, "httpsMode": "auto"},
      {"domains": ["www.example.com"], "type": "static", "root": "www", "httpsMode": "auto"}
    ]
  },
  "dryRun": true,
  "prune": false
}
```

- **先 `dryRun=true` 看 plan**(create/update/noop/delete + 差异字段),确认后再正式执行;
  只读 Token 也能 dryRun。
- `prune=true` 会删除清单外的本人资源,破坏性,开启前必须向用户确认。
- 未写字段 = 不管理;`env` 一旦给出即全量期望集。重复执行幂等。

一键部署单个应用用 `POST /api/v1/deploy`(git/dir/binary 来源 + runtime + 域名),
异步任务,用 `task_get/task_logs` 跟进到终态再汇报。

## agent 工具(仅管理员 Token)

内置 server-agent:直接读写服务器文件、跑命令、后台任务,12 个工具:
`read_file/write_file/edit_file/list_dir/exec/grep/job_start/job_status/job_list/job_kill/system_info/process_list`。

```http
POST /api/v1/agent/tools/exec
{"command": "hostname", "timeout_sec": 60}
```

- **等同 root 权限**,只有管理员账号的 write Token 能调,普通用户 403;
  每次调用落审计日志。
- 长构建用 `job_start` 后台跑,`job_status` 查输出尾部;输出默认截断防刷屏。
- 能用站点/应用 API 完成的事优先走 API(面板可见可管),agent 工具用于
  API 覆盖不到的服务器操作。

## 权限与安全

- Token scope:`read` 只读(写请求 403,dryRun 除外);`write` 可写。
  Token 权限不超过所属账号:普通用户只能操作自己的资源。
- `write` Token 可开启「写操作需审批」:写请求返回 `202 + approvalId` 进入待批队列,
  用户在面板批准后自动执行。收到 202 不要重复发起,轮询 `GET /api/v1/approvals`。
- **管理员 write Token 权限极大**(可建站、管 Docker、调 agent 工具等同 root),
  只给信任的 AI/脚本;按最小权限签发,只查状态给 read,要部署给 write+审批。
- Token 可设过期天数;泄露立即在面板吊销(立即生效)并重建。
- 面板地址是明文 HTTP 时 Token 在网络上明文传输,建议面板套 HTTPS 或限来源 IP。

## AI 操作清单

1. 验证接入:`sites` 能通吗?Token scope 够吗?
2. 部署优先 `deploy`(单应用)或 `apply`(整套);改单个资源用站点/应用接口。
3. `apply` 先 dryRun;删除/prune 先向用户确认。
4. 202 = 进审批队列,告知用户批准,轮询结果,不重复发起。
5. 异步任务跟进到终态再汇报;报错读 hint 修正,修不好原样汇报 code/message/hint。
6. 任何情况下不手改 nginx、不 nohup 裸跑。

完整规范见仓库 `docs/ai-operations.md`。
