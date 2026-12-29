# LitePanel AI 操作规范

本文档写给 AI agent(以及脚本、CI):如何通过 LitePanel 部署和管理服务器上的站点与应用。
接入方式三种,任选其一,能力一致、都走同一套 HTTP API:

| 方式 | 适合场景 |
| --- | --- |
| MCP(`litepanel mcp`) | AI 客户端(Claude Code、Cursor 等)首选,工具调用 |
| CLI(`litepanel <命令>`) | shell 环境、脚本兜底 |
| HTTP API(`/api/v1/*`) | 自研程序直连;契约见 `GET /api/v1/openapi.json` |

## 铁律:一切部署必须经面板纳管

**部署网站、运行二进制、配置反向代理,只能走 MCP / CLI / API,禁止绕过面板。**

禁止事项:

- ❌ 直接编辑 nginx 配置文件(`nginx.conf`、`sites-enabled/*` 等)
- ❌ `nohup ./app &`、`screen`/`tmux` 里裸跑进程、自己写 systemd unit 拉起应用
- ❌ 手工改面板数据库、手工往面板数据目录塞文件冒充站点

理由:绕过面板的东西在面板里**看不见、管不了**——无法查看状态与日志、无法启停重启、
无法随面板备份迁移,出了问题没人知道它存在,装了面板等于没装。
经面板纳管的资源则全部可见:站点列表、应用状态、日志、启停、HTTPS、审计记录一应俱全。

面板暂时不支持的操作,正确做法是先给面板补能力(或向用户说明),而不是绕过面板图省事。

## API Token

所有 AI 操作都以 API Token 身份执行。Token 在面板网页端创建:
**设置 → API Token → 新建 Token**(每个用户只能管理自己的 Token,管理员也不能代管他人的)。

- 明文格式 `lp_` + 48 位 hex,**只在创建时显示一次**,关闭弹窗后无法再查看;库里只存哈希。
  丢了只能吊销重建。
- 列表里显示的是明文前 8 位前缀(如 `lp_ab12cd…`),用来辨认是哪个 Token。
- 吊销立即生效,使用该 Token 的调用全部被拒。

### 权限 scope

| scope | 能力 |
| --- | --- |
| `read` 只读 | 只能 GET/HEAD;写请求一律 403。唯一例外:`POST /api/v1/apply` 且 `dryRun=true` 的预演可用 |
| `write` 读写 | 可执行写操作;是否需要人工审批由 `requireApproval` 决定 |

Token 的权限上限不超过其所属账号本身:普通用户的 Token 只能操作自己的资源,
调用管理员专属接口仍是 403。给 AI 的 Token 建议按最小权限签发:只查状态给 `read`,
要部署给 `write` 并开启审批(见下)。

### 过期

创建时可选过期天数(1~3650),不选为永不过期。过期后调用返回 401。
列表里能看到每个 Token 的最后使用时间,长期不用的及时吊销。

### 调用方式

```http
Authorization: Bearer lp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
X-LitePanel-Source: cli        # 可选:cli|mcp,声明来源,审计日志据此记录;不带按 api 记
```

## 写审批模式

`write` Token 可开启「写操作需审批」(`requireApproval=true`):开启后,
该 Token 发起的每个写请求**不会立即执行**,而是进入待审批队列,接口返回 `202`:

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "approvalId": 12,
    "status": "pending",
    "message": "写请求已提交审批,批准后自动执行;GET /api/v1/approvals 查看状态与执行结果"
  }
}
```

流程:

1. AI 发起写请求 → 收到 202 + `approvalId`,请求已落库待批(此时什么都没发生)。
2. 用户在面板 **设置 → API Token → 待审批** 里看到来源(MCP/CLI/API)、Token 名、
   方法与路径,点「批准」或「拒绝」。
3. 批准后服务端自动重放原请求,执行结果记在审批记录的 `resultStatus` / `resultBody`。
4. AI 用 `GET /api/v1/approvals` 查看状态:`pending` 待批 / `approved` 执行中 /
   `rejected` 已拒绝 / `executed` 已执行(看 `resultStatus` 判断成败)。

规则与边界:

- 审批决定只能由网页/App 登录态作出,Token 不能批准自己的请求(403)。
- 批准时原 Token 若已被吊销/过期,或账号被禁用,无法执行(409),应拒绝该审批后用有效 Token 重发。
- Token/审批管理接口自身不进审批队列;`apply` 的 `dryRun` 预演也不进队列。
- 待批请求体上限 4MB,超限返回 413;大文件类操作改用网页端或不需审批的 Token。
- AI 收到 202 后不要重复发起同一写请求(会产生多条待批),应轮询审批状态等待结果。

## MCP 接入

`litepanel` 是单二进制:无子命令时启动面板服务,`litepanel mcp` 以 MCP stdio 服务运行,
内部转调面板 HTTP API。AI 客户端配置示例:

```json
{
  "mcpServers": {
    "litepanel": {
      "command": "litepanel",
      "args": ["mcp"],
      "env": {
        "LITEPANEL_URL": "http://127.0.0.1:8899",
        "LITEPANEL_TOKEN": "lp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
      }
    }
  }
}
```

- `LITEPANEL_URL`:面板地址(默认 `http://127.0.0.1:8899`)。
- `LITEPANEL_TOKEN`:上节创建的 API Token。
- 配置缺失时 MCP 服务照常启动,错误在工具调用时以 `isError` 返回,AI 能看到原因并提示用户补配置。

### 工具清单

| 工具 | 说明 |
| --- | --- |
| `site_list` | 站点列表(id、域名、类型、HTTPS 模式、启用状态) |
| `site_get` | 按 id 查站点详情 |
| `site_create` | 创建站点;类型 `static\|php\|node\|go\|python\|java\|docker\|proxy\|binary`,项目类型需 `command/workDir/port`,proxy 需 `upstream` 或 `upstreamAppId` |
| `site_update` | 更新站点(部分字段,缺失=不修改;`type` 不可改) |
| `site_delete` | 删除站点(破坏性,执行前向用户确认) |
| `site_operate` | 启用/停用站点(`enable\|disable`) |
| `app_list` | 应用列表(id、名称、模式、状态、镜像/命令) |
| `app_get` | 按 id 查应用详情 |
| `app_create` | 创建应用(`mode: docker` 跑容器 / `local` 跑本地进程) |
| `app_operate` | 启停/重启/卸载应用(`start\|stop\|restart\|uninstall`,uninstall 为异步任务) |
| `app_logs` | 应用日志尾部若干行 |
| `docker_status` | Docker 是否安装、版本、compose 支持 |
| `docker_containers` | 容器列表 |
| `cron_list` | 计划任务列表 |
| `apply` | 声明式清单收敛(幂等),见下节;先 `dryRun=true` 看计划 |
| `deploy` | 一键部署,返回 `{taskId}`,见下节 |
| `task_get` | 查异步任务详情 |
| `task_logs` | 查异步任务日志 |

## 声明式清单 apply

把期望状态写成清单,一次对齐全部资源;重复执行幂等(无差异时计划全是 `noop`)。
适合「整套环境一次部署/反复收敛」的场景。清单只作用于 Token 所属用户自己的资源,
管理员也不会跨用户收敛。

```yaml
# manifest.yaml
apps:
  - name: my-api            # 应用按 name 匹配(每用户内唯一)
    type: local             # local | docker(省略=local)
    command: ./my-api
    workdir: apps/my-api    # 家目录内路径
    port: 8080              # local 应用注入 env PORT=8080;docker 映射 host=container=8080
    autoStart: true
    env:
      NODE_ENV: production
  - name: redis
    type: docker
    image: redis:7
    port: 6379
sites:
  - domains: [api.example.com]   # 站点按主域名 domains[0] 匹配
    type: proxy
    port: 8080                   # upstream 省略时派生 127.0.0.1:<port>
    httpsMode: auto              # http | auto | manual
  - domains: [www.example.com]
    type: static
    root: www
    httpsMode: auto
```

执行:

```bash
litepanel apply -f manifest.yaml --dry-run   # 只出计划,不执行(plan)
litepanel apply -f manifest.yaml             # 按计划收敛
litepanel apply -f manifest.yaml --prune     # 额外删除清单外的本人资源
```

API 形态:`POST /api/v1/apply`,body `{manifest:{apps:[...],sites:[...]}, dryRun, prune}`。
MCP 形态:`apply` 工具,参数 `manifest`(对象)/`dryRun`/`prune`。

语义细则:

- **plan**:返回 `{plan:[{action,kind,name,changes}], applied, results:[...]}`。
  `action` 为 `create|update|noop|delete`,`changes` 列出具体差异字段。
  `dryRun=true` 时只算计划、`results` 为空,且只读 Token 也能用、不进审批队列。
  **正式执行前先 dry-run 看计划,是 AI 的默认动作。**
- **prune**:默认关。开启后,清单里没有的本人应用/站点会被删除(应用卸载为异步任务)。
  破坏性操作,开启前必须向用户确认,并先 dry-run 看清 `delete` 条目。
- **未写字段 = 不管理**:`autoStart`、`env`、`remark`、`enabled` 等缺省时更新不比对;
  字符串字段(`command`/`workdir`/`image`/`upstream`/`root`/`httpsMode`)为空串同样不管理,
  创建时按既有规则校验/兜底。例外:`env` 一旦给出即为全量期望集,多余的键会被删除。
- 站点类型:`proxy|static|php|binary|go|python|java|node`;项目类型
  (`binary/go/python/java/node`)的 `command/workdir/port/env` 作用于其关联应用。
- `results` 与 `plan` 同序,逐条给出 `ok/id/taskId/error`;单条失败不回滚已成功的条目,
  修正清单后重跑即可收敛。

## 一键 deploy

从 Git 仓库 / 本地目录 / 二进制一步部署:准备源码 → 按 runtime 推导构建与启动命令 →
建/更新应用并启动 → 建/更新站点绑域名 → HTTPS。全程异步任务,逐步日志。

```bash
# Git 来源
litepanel deploy --name my-api --source git \
  --url https://github.com/user/repo.git --ref main \
  --runtime go --domain api.example.com --port 8080 --https-mode auto

# 本地目录来源(家目录内路径)
litepanel deploy --name my-api --source dir --path apps/my-api \
  --runtime node --domain api.example.com --port 3000 --env NODE_ENV=production

# 跟进进度
litepanel task get <taskId>
litepanel task logs <taskId>
```

API 形态:`POST /api/v1/deploy`,参数校验同步完成(违规直接 400),执行走异步任务,返回 `{taskId}`:

```json
{
  "name": "my-api",
  "source": { "kind": "git", "url": "https://github.com/user/repo.git", "ref": "main" },
  "runtime": "go",
  "domain": "api.example.com",
  "port": 8080,
  "httpsMode": "auto",
  "env": { "NODE_ENV": "production" }
}
```

字段:`name`(1~64 字符,字母数字开头,仅含 `.` `_` `-`)、`source.kind`(`git|dir|binary`,
git 用 `url`+可选 `ref`,dir/binary 用家目录内 `path`)、
`runtime`(`go|node|python|java|php|binary|static`)、`domain`、
`port`(static/php 可省,其余必填,应用监听 127.0.0.1:<port> 由站点反代)、
`httpsMode`(`http|auto`,manual 需证书参数不支持,先 http/auto 部署再经站点设置上传证书)、
可选 `command`(显式启动命令,优先于 runtime 推导)、`workdir`(家目录内)、`env`。
失败停在失败步,任务日志含已完成步骤,修好后重跑同一命令即可。

## CLI 兜底

MCP 不可用时用 CLI,命令与 API 一一对应:

```bash
export LITEPANEL_URL="http://127.0.0.1:8899"
export LITEPANEL_TOKEN="lp_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"

litepanel site list
litepanel site create --domain example.com --type static --https-mode auto
litepanel site create --domain api.example.com --type proxy --upstream http://127.0.0.1:8080
litepanel site start|stop <id>        # 启用/停用
litepanel site update <id> --domain example.com --domain www.example.com  # 首个主域名,其余别名
litepanel site delete <id>

litepanel app list
litepanel app create --name my-api --mode local --command ./my-api --workdir apps/my-api
litepanel app create --name redis --mode docker --image redis:7 --port 6379:6379
litepanel app start|stop|restart <id>
litepanel app logs <id> --tail 200

litepanel docker status
litepanel docker ps
litepanel cron list
litepanel apply -f manifest.yaml --dry-run
litepanel deploy --name my-api --source git --url https://github.com/user/repo.git \
  --runtime go --domain api.example.com --port 8080
litepanel task get|logs <id>
litepanel help                        # 全部命令与旗标
```

约定:

- 连接配置优先级:`--url/--token` 旗标 > 环境变量 `LITEPANEL_URL/LITEPANEL_TOKEN`
  > `~/.config/litepanel/config.json`(`{"url":"...","token":"..."}`)> 默认 `http://127.0.0.1:8899`。
- 注意 `deploy` 的 `--url` 是 Git 地址;面板地址写在 `deploy` 之前
  (`litepanel --url http://面板 deploy --url git地址`)或用环境变量。
- `--json` 全局旗标(任意位置):机器可读 JSON 输出,错误也输出 JSON 到 stderr。AI/脚本一律带 `--json`。
- 退出码:`0` 成功,`1` API/运行错误,`2` 用法错误。
- `site create` / `app create` 支持 `--body '<JSON>'` 直接传完整请求体,旗标覆盖同名字段。

## 结构化错误

所有接口统一 envelope。成功:`{"code":0,"message":"success","data":<载荷>}`;
失败恒带 `code` / `message` / `hint` 三个字段:

```json
{
  "code": 403,
  "message": "只读 API Token 不能执行写操作",
  "hint": "改用 scope=write 的 API Token;只读 token 仅可 GET/HEAD,或 POST /api/v1/apply 且 dryRun=true 预演",
  "data": null
}
```

- `code`:同 HTTP 状态码(400 参数/业务校验、401 未认证或 Token 无效/过期、
  403 权限不足、404 不存在或无权访问、409 状态冲突、413 请求体过大、500 服务端错误)。
- `message`:发生了什么。
- `hint`:**下一步怎么做**——修复提示,可空。AI 收到错误先读 `hint` 自助修正,
  不要原样重试;`hint` 指向的接口契约在 `GET /api/v1/openapi.json`。

CLI `--json` 模式下错误同样以 `{code,message,hint}` 输出到 stderr;
MCP 工具错误以 `isError` 返回,文本含 message 与 hint。

## AI 操作清单(照此执行)

1. 先确认接入:有 Token 吗?scope 够吗?`site_list` / `litepanel site list --json` 能通吗?
2. 部署优先 `deploy`(单应用)或 `apply`(整套环境);改单个资源用 `site_*` / `app_*` 工具。
3. `apply` 先 `dryRun` 看 plan,`prune` 和删除类操作先向用户确认。
4. 写请求返回 202 = 已进审批队列:告知用户去面板批准,轮询 `GET /api/v1/approvals` 等结果,不重复发起。
5. 异步任务(`deploy`、卸载、安装类)用 `task_get` / `task_logs` 跟进到终态再汇报。
6. 报错读 `hint` 修正后重试;同一错误修不好就把 code/message/hint 原样汇报给用户。
7. **任何情况下不手改 nginx 配置、不 nohup 裸跑**——面板能力不够就停下来说明。
