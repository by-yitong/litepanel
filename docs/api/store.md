# 软件商店 API(/api/v1/store)

基于内嵌精选目录(catalog.json)的一键安装,底层复用 Docker 应用引擎(`POST /api/v1/apps` 的编排逻辑)。全部端点需认证:`Authorization: Bearer <token>`。

响应 envelope 与全局一致:成功 `{"code":0,"message":"success","data":...}`;失败 `{"code":<http>,"message":"...","data":null}`。

## 目录 catalog.json 结构

随二进制 go:embed 内嵌(`backend/internal/service/catalog.json`),当前 19 个应用,分类五类:开发工具 / 运维监控 / 文件共享 / 安全 / 效率。数据库类应用(mysql/mariadb/postgresql/redis/memcached/mongodb)已迁移至系统软件商店原生安装(见 [sysstore.md](sysstore.md)),本目录不再包含。

```json
{
  "apps": [
    {
      "id": "minio",
      "name": "MinIO",
      "category": "开发工具",
      "description": "高性能自托管对象存储(S3 兼容)",
      "versions": {
        "latest": {
          "image": "minio/minio:latest",
          "ports": [
            {"host": 9000, "container": 9000, "protocol": "tcp"},
            {"host": 9001, "container": 9001, "protocol": "tcp"}
          ],
          "env": [
            {"name": "MINIO_ROOT_USER", "label": "管理员用户名", "required": true, "generate": false},
            {"name": "MINIO_ROOT_PASSWORD", "label": "管理员密码", "required": true, "generate": true}
          ],
          "volumes": [{"host": "{{dataDir}}/apps/data/minio", "container": "/data"}],
          "command": "server /data --console-address \":9001\""
        }
      }
    }
  ]
}
```

字段说明:

| 字段 | 说明 |
|---|---|
| `id` | 目录内唯一标识,安装来源记入 `App.storeKey`(`<id>@<version>`) |
| `versions` | 版本号 → 安装模板;版本号即 key(如 `8.0`、`latest`、`v2.53.0`) |
| `image` | Docker 镜像(含 tag) |
| `ports` | 默认端口映射 `{host, container, protocol}`,protocol 为 `tcp`/`udp` |
| `env` | 环境变量定义,见下表 |
| `volumes` | 卷映射;host 支持 `{{dataDir}}` 占位符,安装时替换为面板数据目录(如 `/opt/litepanel`) |
| `command` | 可选容器启动命令(minio 需要 `server /data --console-address ":9001"`) |

env 条目字段:

| 字段 | 说明 |
|---|---|
| `name` | 环境变量名 |
| `label` | 前端表单展示名 |
| `required` | 是否必填;必填缺失且无 `generate`/`default` 时安装返回 400 |
| `generate` | `true` 时前端展示「随机生成」按钮;后端兜底:必填且未提供则服务端生成 16 位随机密码 |
| `default` | 固定默认值(可选字段,如 phpmyadmin 的 `PMA_ARBITRARY=1`);用户未提供且未覆盖时使用 |

## GET /api/v1/store/apps

返回目录列表 + 每个应用的已安装实例(`installed` 按 `apps.store_key LIKE '<id>@%'` 前缀匹配)。

响应示例:

```json
{
  "code": 0,
  "message": "success",
  "data": [
    {
      "id": "gitea",
      "name": "Gitea",
      "category": "开发工具",
      "description": "轻量自托管 Git 服务",
      "versions": ["1"],
      "installed": [
        {"appId": 3, "name": "git-1", "version": "1"}
      ]
    },
    {
      "id": "minio",
      "name": "MinIO",
      "category": "开发工具",
      "description": "高性能自托管对象存储(S3 兼容)",
      "versions": ["latest"],
      "installed": []
    }
  ]
}
```

## GET /api/v1/store/apps/:id

单个应用完整详情(含版本模板)。`:id` 为目录 id。

- 成功:HTTP 200,`data` 为该应用的完整定义(`versions` 为「版本号 → 模板」对象,结构同上节)。
- 失败:`id` 不存在时 HTTP 404 `{"code":404,"message":"目录中不存在应用: xxx","data":null}`。

响应示例(截取):

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "id": "minio",
    "name": "MinIO",
    "category": "开发工具",
    "description": "高性能自托管对象存储(S3 兼容)",
    "versions": {
      "latest": {
        "image": "minio/minio:latest",
        "ports": [
          {"host": 9000, "container": 9000, "protocol": "tcp"},
          {"host": 9001, "container": 9001, "protocol": "tcp"}
        ],
        "env": [
          {"name": "MINIO_ROOT_USER", "label": "管理员用户名", "required": true, "generate": false},
          {"name": "MINIO_ROOT_PASSWORD", "label": "管理员密码", "required": true, "generate": true}
        ],
        "volumes": [{"host": "{{dataDir}}/apps/data/minio", "container": "/data"}],
        "command": "server /data --console-address \":9001\""
      }
    }
  }
}
```

## POST /api/v1/store/install

按模板安装目录应用。校验顺序:目录/版本 → 名称 → env → 端口 → 卷目录创建 → 创建应用(docker pull→run 异步任务)→ 回写 `store_key`。

请求体:

```json
{
  "appId": "minio",
  "version": "latest",
  "name": "my-minio",
  "env": {"MINIO_ROOT_USER": "admin", "MINIO_ROOT_PASSWORD": "mypassword"},
  "ports": [{"host": 19000, "container": 9000, "protocol": "tcp"}]
}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `appId` | 是 | 目录 id |
| `version` | 是 | 版本号(目录 `versions` 的 key) |
| `name` | 是 | 应用实例名,全局唯一 |
| `env` | 否 | 仅允许模板内变量;同名覆盖模板;空值视为未提供 |
| `ports` | 否 | 非空则**整体替换**模板端口(校验 1-65535 与 tcp/udp,空协议按 tcp);为空用模板端口 |

env 组装规则(逐条按模板顺序):payload 提供非空值 → 覆盖;否则有 `default` → 用默认值;`required` 缺失 → `generate=true` 服务端生成 16 位随机值,否则 400;非必填未提供 → 不注入。

响应示例(docker 应用创建成功并返回安装任务):

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "app": {
      "id": 4, "name": "my-minio", "mode": "docker", "status": "installing",
      "image": "minio/minio:latest", "storeKey": "minio@latest",
      "ports": [{"host": 19000, "container": 9000, "protocol": "tcp"}],
      "volumes": [{"host": "/opt/litepanel/apps/data/minio", "container": "/data"}],
      "env": [{"name": "MINIO_ROOT_PASSWORD", "value": "mypassword"}],
      "autostart": true, "...": "其余字段同 App 模型"
    },
    "taskId": 12
  }
}
```

任务为 nil 时(理论上 store 只装 docker 应用,不会出现)仅返回 `{"app": ...}`。任务进度用既有 `GET /api/v1/tasks/:id` 与 `GET /api/v1/tasks/:id/logs` 跟踪。

错误码:

| HTTP | 场景 |
|---|---|
| 400 | 请求参数错误 / 版本不存在 / 应用名称为空或已存在 / 缺少必填环境变量 `<name>` / 模板外环境变量 / 非法端口或协议 / 未安装 Docker |
| 404 | `appId` 不在目录中 |
| 500 | 数据目录创建失败 / 数据库读写失败 |

## 当前目录清单

| id | 分类 | 版本 | 镜像 | 默认 host 端口 |
|---|---|---|---|---|
| gitea | 开发工具 | 1 | gitea/gitea:1 | 3080、2222 |
| rabbitmq | 开发工具 | 3-management | rabbitmq:3-management | 5672、15672 |
| minio | 开发工具 | latest | minio/minio:latest | 9000、9001 |
| uptime-kuma | 运维监控 | 1 | louislam/uptime-kuma:1 | 3001 |
| grafana | 运维监控 | 11.1.0 | grafana/grafana:11.1.0 | 3000 |
| prometheus | 运维监控 | v2.53.0 | prom/prometheus:v2.53.0 | 9090 |
| netdata | 运维监控 | latest | netdata/netdata:latest | 19999 |
| dozzle | 运维监控 | latest | amir20/dozzle:latest | 9999 |
| portainer-ce | 运维监控 | 2.21.4 | portainer/portainer-ce:2.21.4 | 9443 |
| nextcloud | 文件共享 | 29 | nextcloud:29 | 8080 |
| syncthing | 文件共享 | 1 | syncthing/syncthing:1 | 8384 |
| alist | 文件共享 | latest | xhofe/alist:latest | 5244 |
| transmission | 文件共享 | latest | linuxserver/transmission:latest | 9091 |
| vaultwarden | 安全 | 1.33.0 | vaultwarden/server:1.33.0 | 8222 |
| it-tools | 效率 | latest | corentinth/it-tools:latest | 8282 |
| n8n | 效率 | latest | n8nio/n8n:latest | 5678 |
| adminer | 效率 | 4 | adminer:4 | 8181 |
| phpmyadmin | 效率 | 5 | phpmyadmin:5 | 8182 |
| jellyfin | 效率 | latest | jellyfin/jellyfin:latest | 8096 |

安装时 host 端口可通过 `ports` 覆盖;与其他已装应用端口冲突时需覆盖其一。

数据库类应用(mysql/mariadb/postgresql/redis/memcached/mongodb)已迁移至系统软件商店(`/api/v1/sysstore`,见 [sysstore.md](sysstore.md))原生安装,本目录不再提供。

## 已知限制

- 同一应用多次安装会复用 catalog 中的同一数据目录与默认宿主端口,重复安装前需在表单中修改宿主机端口(界面有冲突提示);数据目录如需隔离,可先在应用管理中调整卷映射。
- 终端超限提示依赖 output 帧文案「会话数已达上限」,前端据此展示超限态。
