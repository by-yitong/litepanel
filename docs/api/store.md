# 软件商店 API(/api/v1/store)

基于精选目录的一键安装,底层复用 Docker 应用引擎(`POST /api/v1/apps` 的编排逻辑)。全部用户侧端点需认证:`Authorization: Bearer <token>`。

v0.17 起目录动态化:数据源为数据库表 `store_apps`/`store_app_versions`(见[目录动态化与管理](#目录动态化与管理-v017)),内嵌 catalog.json 仅作启动 seed;管理员可经 `/api/v1/admin/store/apps` 在线增删改条目,logo 等静态资源经公开路由 `/api/v1/store/assets/:file` 提供;亦可通过[应用源](#应用源外部应用商店导入)从 1Panel 格式仓库批量导入(`source="import"`)。

响应 envelope 与全局一致:成功 `{"code":0,"message":"success","data":...}`;失败 `{"code":<http>,"message":"...","data":null}`。

## 目录 catalog.json 结构(seed 源)

内嵌于二进制(`backend/internal/service/catalog.json`,go:embed),当前 19 个应用,分类五类:开发工具 / 运维监控 / 文件共享 / 安全 / 效率,启动时按 AppKey 缺失才插入数据库(见 seed 规则)。数据库类应用(mysql/mariadb/postgresql/redis/memcached/mongodb)已迁移至系统软件商店原生安装(见 [sysstore.md](sysstore.md)),本目录不再包含。

```json
{
  "apps": [
    {
      "id": "minio",
      "name": "MinIO",
      "category": "开发工具",
      "description": "高性能自托管对象存储(S3 兼容)",
      "logo": "https://github.com/minio.png",
      "website": "https://min.io",
      "github": "https://github.com/minio/minio",
      "document": "https://min.io/docs",
      "minConfig": "1 核 / 1GB 内存",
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
| `id` | 目录内唯一标识(即库表 `appKey`),安装来源记入 `App.storeKey`(`<id>@<version>`) |
| `versions` | 版本号 → 安装模板;版本号即 key(如 `8.0`、`latest`、`v2.53.0`) |
| `image` | Docker 镜像(含 tag) |
| `ports` | 默认端口映射 `{host, container, protocol}`,protocol 为 `tcp`/`udp` |
| `env` | 环境变量定义,见下表 |
| `volumes` | 卷映射;host 支持 `{{dataDir}}` 占位符,安装时替换为面板数据目录(如 `/opt/litepanel`) |
| `command` | 可选容器启动命令(minio 需要 `server /data --console-address ":9001"`) |

> `id`/`name`/`category`/`description`/`versions` 之外,目录条目还携带元数据字段,在用户侧列表与详情中一并返回(空字符串也返回,前端按需隐藏):
>
> | 字段 | 说明 |
> |---|---|
> | `logo` | 展示用 URL(如 GitHub 头像 `https://github.com/<org>.png`)或本地资产 `/api/v1/store/assets/<id>.png`,可空 |
> | `website` | 官网地址,可空;admin 写入时非空必须 `http(s)://` 开头 |
> | `github` | 开源仓库地址,可空;admin 写入时非空必须 `http(s)://` 开头 |
> | `document` | 项目文档地址,可空;admin 写入时非空必须 `http(s)://` 开头 |
> | `minConfig` | 最低运行配置描述(如 `1 核 / 512MB 内存`),≤191 字符,可空 |
> | `readme` | 说明文本,可空 |
> | `source` | `builtin` \| `manual` \| `import` |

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
      "logo": "https://github.com/gitea.png",
      "website": "https://gitea.io",
      "github": "https://github.com/go-gitea/gitea",
      "document": "https://docs.gitea.com",
      "minConfig": "1 核 / 512MB 内存",
      "readme": "",
      "source": "builtin",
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
      "logo": "/api/v1/store/assets/minio.png",
      "website": "",
      "github": "",
      "document": "",
      "minConfig": "",
      "readme": "",
      "source": "manual",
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
    "logo": "https://github.com/minio.png",
    "website": "https://min.io",
    "github": "https://github.com/minio/minio",
    "document": "https://min.io/docs",
    "minConfig": "1 核 / 1GB 内存",
    "readme": "",
    "source": "builtin",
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

## 目录动态化与管理(v0.17)

目录数据源为数据库(表 `store_apps` / `store_app_versions`),内嵌 catalog.json 仅作启动 seed。管理员可在线添加/编辑/删除条目;1Panel 格式仓库导入(见[应用源](#应用源外部应用商店导入))同样落这两张表(`source="import"`)。

### 数据模型

`store_apps` 目录条目:

| 字段 | 类型 | 说明 |
|---|---|---|
| `id` | uint | 主键 |
| `appKey` | string(64,唯一索引) | 目录内唯一标识,即用户侧响应中的 `id` |
| `name` / `category` / `description` | string | 展示信息(category 建索引) |
| `logo` | string(255) | 展示用 URL 或 `/api/v1/store/assets/<appKey>.png`,可空 |
| `website` | string(255) | 官网地址,可空 |
| `github` | string(255) | 开源仓库地址,可空 |
| `document` | string(255) | 项目文档地址,可空 |
| `minConfig` | string(191) | 最低运行配置描述,可空 |
| `readme` | string | 说明文本,可空 |
| `source` | string(32,索引) | `builtin`(seed)/ `manual`(管理员创建)/ `import`([应用源](#应用源外部应用商店导入)导入) |

`store_app_versions` 单版本安装定义(`store_app_id` 外键 + 索引):`version`(64)、`image`(255)、`ports`/`env`/`volumes`(JSON 序列化,结构同上节模板)、`command`。回滚方式:降级删除两张表即可(纯新增表,不影响既有数据);`website`/`github`/`document`/`min_config` 四列由 AutoMigrate 自动添加(纯新增可空列,回滚置空即可,不影响既有数据)。

### Seed 规则

启动时遍历内嵌 catalog.json,按 `appKey` **缺失才插入**(`source="builtin"`):已存在的不覆盖、不删除,管理员改过的内置条目保持原样;被删除的 builtin 条目下次启动会重新插入。seed 幂等,重复启动不产生重复行。

存量部署的 builtin 行对新元数据列做**逐列回填**:`logo`/`website`/`github`/`document`/`minConfig` 五列中为空字符串(或 AutoMigrate 加列产生的 NULL)的,以种子值 UPDATE;管理员填过的值绝不覆盖;`manual`/`import` 行不回填。

### GET /api/v1/admin/store/apps

全量目录列表(含 versions 明细),**admin-only**(普通用户 → 403)。条目字段同用户侧详情(`id`/`name`/`category`/`description`/`logo`/`website`/`github`/`document`/`minConfig`/`readme`/`source`/`versions` map),按插入序返回(builtin 在前,手工/导入条目在后)。

```json
{
  "code": 0,
  "message": "success",
  "data": [ { "id": "gitea", "name": "Gitea", "logo": "https://github.com/gitea.png", "website": "https://gitea.io", "github": "https://github.com/go-gitea/gitea", "document": "https://docs.gitea.com", "minConfig": "1 核 / 512MB 内存", "readme": "", "source": "builtin", "versions": { "1": { "...": "同用户侧详情模板" } } } ]
}
```

### POST /api/v1/admin/store/apps

创建目录条目(**admin-only**),成功 HTTP 201(envelope code=0),`source="manual"`。

请求体:

```json
{
  "appKey": "uptime-flare",
  "name": "Uptime Flare",
  "category": "运维监控",
  "description": "轻量状态页",
  "logo": "/api/v1/store/assets/uptime-flare.png",
  "website": "https://uptime-flare.example.com",
  "github": "https://github.com/example/uptime-flare",
  "document": "https://docs.example.com/uptime-flare",
  "minConfig": "1 核 / 256MB 内存",
  "readme": "## 说明\n支持推送监控数据。",
  "versions": [
    {
      "version": "1.0",
      "image": "example/uptime-flare:1.0",
      "ports": [{"host": 13002, "container": 3002, "protocol": "tcp"}],
      "env": [{"name": "TOKEN", "label": "推送令牌", "required": true, "generate": true}],
      "volumes": [{"host": "{{dataDir}}/apps/data/uptime-flare", "container": "/data"}],
      "command": ""
    }
  ]
}
```

校验(失败 400):`appKey` 非空、仅 `[a-z0-9-]`、≤64 字符;`name` 非空;`website`/`github`/`document` 非空时必须以 `http://` 或 `https://` 开头;`minConfig` ≤191 字符;`versions` 至少 1 项且每项 `version`/`image` 非空、版本号不重复;`ports` 1-65535 且协议 tcp/udp(空协议归一化为 tcp);env 条目 `name` 非空。`appKey` 与既有条目(含 builtin)重复 → 409 `应用标识已存在: <appKey>`。

### PUT /api/v1/admin/store/apps/:appKey

整体更新目录条目(**admin-only**)。请求体同 POST(不含 `appKey`,body 中 `appKey` 被忽略);`logo`/`website`/`github`/`document`/`minConfig`/`readme` 等列整体更新(传空字符串即清空,校验同 POST);`versions` **删旧插新整体替换**;`source` 保留原值(`builtin` 条目同样允许编辑,编辑后仍是 builtin,seed 只回填空列、不覆盖已填值)。不存在 → 404。

```json
// 200(data 为更新后的条目,结构同用户侧详情)
{ "code": 0, "message": "success", "data": { "id": "uptime-flare", "source": "manual", "versions": { "2.0": { "...": "..." } } } }
// 404
{ "code": 404, "message": "目录中不存在应用: xxx", "data": null }
```

### DELETE /api/v1/admin/store/apps/:appKey

删除目录条目(**admin-only**),连同版本子表行一并删除。存在已安装实例(`apps.store_key` 前缀 `<appKey>@`)→ 409;不存在 → 404。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 409
{ "code": 409, "message": "应用 xxx 存在 2 个已安装实例,请先卸载后再删除", "data": null }
```

管理端点错误码汇总:

| HTTP | 场景 |
|---|---|
| 400 | appKey 为空/非法/超长、名称为空、`website`/`github`/`document` 非空但非 `http(s)://` 开头、`minConfig` 超 191 字符、versions 为空、version/image 为空、版本号重复、端口或协议非法、env 名为空 |
| 404 | `appKey` 不在目录中(PUT/DELETE) |
| 409 | POST 的 `appKey` 重复;DELETE 时存在已安装实例 |

### GET /api/v1/store/assets/:file

商店静态资源(logo 供 `<img>` 直接引用,**公开端点,无需登录**)。根目录 `<DataDir>/store/assets/`;仅允许 `.png`/`.svg`/`.jpg`/`.webp` 后缀(按后缀回 `Content-Type`,大小写不敏感);文件名拒绝路径分隔符并经 `filepath.Clean` 防穿越;目录或文件不存在、穿越形文件名一律 404 envelope。

```json
// 404(后缀不在白名单 / 文件不存在 / 穿越形)
{ "code": 404, "message": "资源不存在", "data": null }
```

资源文件由管理员直接放入 `<DataDir>/store/assets/`(上传接口暂不提供);创建条目时把 `logo` 填为 `/api/v1/store/assets/<appKey>.png` 即可引用;应用源导入的条目由同步任务自动写入。

## 应用源(外部应用商店导入)

管理员可配置 1Panel 格式的应用商店 git 仓库地址,面板在**用户自己的服务器上**拉取该仓库、转换为 LitePanel 目录条目落库(`source="import"`)。LitePanel 本体不内嵌、不分发任何源仓库内容。

### 数据模型

`store_sources` 应用源配置:

| 字段 | 类型 | 说明 |
|---|---|---|
| `id` | uint | 主键 |
| `name` | string(191) | 展示名 |
| `gitUrl` | string(255) | 仓库地址,必须以 `http://` 或 `https://` 开头 |
| `branch` | string(64) | 分支,创建时空默认 `main` |
| `status` | string(16) | `syncing`(同步中)/ `ok`(最近一次成功)/ `error`(最近一次失败) |
| `message` | string | 最近一次同步结果摘要或错误信息(含 git stderr 摘要) |
| `imported` / `skipped` | int | 最近一次成功导入 / 跳过的应用数 |
| `lastSyncAt` | datetime 可空 | 最近一次同步完成时间 |

回滚方式:删除 `store_sources` 表即可(纯新增表;已导入的目录条目在 `store_apps` 中,随表保留或手工清理)。

### GET /api/v1/admin/store/sources

全量应用源列表(**admin-only**),按 id 升序,字段同上表。

```json
{
  "code": 0, "message": "success",
  "data": [
    {
      "id": 1, "name": "1Panel 官方源", "gitUrl": "https://github.com/1Panel-dev/appstore.git",
      "branch": "main", "status": "ok", "message": "导入 42 个应用,跳过 3 个:...",
      "imported": 42, "skipped": 3, "lastSyncAt": "2026-10-23T12:00:00Z"
    }
  ]
}
```

### POST /api/v1/admin/store/sources

新增应用源(**admin-only**),成功 HTTP 201。校验(失败 400):`name` 非空;`gitUrl` 以 `http(s)://` 开头;`branch` 可空(默认 `main`),仅允许 `[A-Za-z0-9._/-]` 且不以 `-` 开头(防 git 参数注入)。

```json
// 请求
{ "name": "1Panel 官方源", "gitUrl": "https://github.com/1Panel-dev/appstore.git", "branch": "main" }
// 201(data 为新建的源行,status/message 为空,lastSyncAt=null)
```

### DELETE /api/v1/admin/store/sources/:id

删除应用源配置(**admin-only**);**已导入的目录条目保留不动**(后续由下一次其他源的同步按清理规则处理,或经 `/admin/store/apps` 管理)。不存在 → 404。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 404
{ "code": 404, "message": "应用源不存在", "data": null }
```

### POST /api/v1/admin/store/sources/:id/sync

触发同步(**admin-only**),创建异步任务(任务类型 `store_sync`,targetType `store`,targetId=源 id),成功 HTTP **202**:

```json
// 202
{ "code": 0, "message": "success", "data": { "taskId": 18 } }
// 409(该源已有 pending/running 的同步任务)
{ "code": 409, "message": "该应用源正在同步中", "data": null }
// 404
{ "code": 404, "message": "应用源不存在", "data": null }
```

任务进度与日志走既有 `GET /api/v1/tasks/:id` 与 `GET /api/v1/tasks/:id/logs`;完成时回写源的 `status`/`message`/`imported`/`skipped`/`lastSyncAt`(git 失败或未安装 git → `status=error`,message 携带输出摘要,任务置 failed)。

同步流程:

1. 浅克隆 `git clone --depth 1 -b <branch> <gitUrl> <DataDir>/store/repos/<id>`;仓库已克隆过则 `git fetch --depth 1 origin <branch>` + `git reset --hard FETCH_HEAD`。
2. 遍历 `apps/<appKey>/`(1Panel 官方布局);若仓库无 `apps/` 而根目录下直接是含 `data.yml` 的应用目录(第三方源根目录布局),同样支持。
3. 逐应用转换(见下)并 upsert 入库;结束后清理过期 `import` 条目。

### 1Panel 格式转换规则(简表)

| 项 | 规则 |
|---|---|
| 单服务限制 | `docker-compose.yml` 的 `services` 恰好 1 个服务;服务数 ≠1、含 `build:`、compose/版本级 `data.yml` 解析失败、服务缺 `image` → 该版本跳过;所有版本都被跳过 → 应用跳过 |
| 外部依赖 | 版本级 formFields 含 `type: service/apps` 字段(含 select 的嵌套 `child`)→ 该版本跳过(依赖外部已装应用,LitePanel 目录模式无法表达) |
| 应用级字段 | `name` 取 data.yml(缺省用 appKey);`description` 取 locale 的 zh 优先、无 zh 取 en,截 200 字符;`type→category` 映射:website→效率、runtime/tool→开发工具、database/server→运维监控、未知→效率;README.md 原文(>16KB 截断);logo.png 复制到 `<DataDir>/store/assets/<appKey>.png`(失败仅记任务日志) |
| 提取 website/github/document | 应用级 data.yml 的 `website`/`github`/`document` 字段(可能缺失)提取为目录条目的对应列;`minConfig` 1Panel 无此数据,导入条目恒为空 |
| 冲突时空列回填(logo/链接) | 同 AppKey 且 `source=builtin/manual` 时不再纯跳过:现有行的 `logo`/`website`/`github`/`document` 中为空的列,若仓库侧有值则回填(logo 回填时照常复制资产文件并写 `/api/v1/store/assets/<appKey>.png`);任何非空列不覆盖,不改变 `source` 与 `versions`;回填行为记任务日志(`回填内置应用 <key> 的图标/链接`),条目仍计为跳过(不入 imported) |
| 端口 | 容器侧固定;宿主侧 `${VAR}` 变量按 formFields 同名 `envKey` 取 `default`,无字段/无默认值回退为容器端口;短语法(`HOST:CONTAINER[/proto]`、`IP:HOST:CONTAINER`)与长语法(`target/published/protocol`)均支持 |
| 环境变量 | `environment` map/列表均支持(map 按键排序);字面量值 → 固定 `default`;`${VAR}` 按字段类型:password → `required+generate`(安装时随机生成);select → `default`,没有则 `values` 首项;其余 → 有 `default` 用之,`required` 透传;变量无对应字段 → 留空给用户安装时填写 |
| 卷 | 命名卷与相对路径(`./x`)重写为 `{{dataDir}}/apps/<appKey>/<basename>`(安装时经现有 `{{dataDir}}` 占位符机制替换);绝对路径原样;匿名卷丢弃 |
| 丢弃项 | `container_name`、`networks`(1panel-network)、`depends_on`、`restart`、`entrypoint` 一律不迁移;`command` 字符串/列表(空格连接)保留 |
| upsert | 已有同 AppKey 且 `source=import` → 整体替换(删旧版本插新,含 `website`/`github`/`document`;`minConfig` 仓库无此数据,不改动);`source=builtin/manual` → 空列回填后仍跳过并记录(想覆盖可先删,见上「冲突时空列回填」) |
| 清理 | 同步结束后删除 `source=import` 且 AppKey 不在本次结果中、且无已安装实例(`apps.store_key` 前缀 `<appKey>@`)的条目;有实例的保留 |
| 统计 | `imported`=成功应用数,`skipped`=跳过应用数;`message` 最多列 20 个跳过项 `appKey:原因`,超出追加 `...等 N 个` |

### 安全说明

- 拉取与转换在**用户自己的服务器**上执行(同步任务内 `git clone`),LitePanel 不代理、不缓存、不分发源仓库内容;应用镜像由用户安装时自行从镜像源拉取。
- 源地址仅允许 `http(s)://`;分支名白名单校验,防 git 参数注入;仓库克隆在 `<DataDir>/store/repos/<id>` 内,删除源不清理已克隆目录(可手工删除)。

### 手动验证(以 1Panel 官方仓库为例)

```bash
# 1. 创建源并同步
curl -X POST http://127.0.0.1:8899/api/v1/admin/store/sources \
  -H "Authorization: Bearer <admin-token>" -H "Content-Type: application/json" \
  -d '{"name":"1Panel 官方源","gitUrl":"https://github.com/1Panel-dev/appstore.git"}'
# → 201;记下 id(如 1)
curl -X POST http://127.0.0.1:8899/api/v1/admin/store/sources/1/sync \
  -H "Authorization: Bearer <admin-token>"
# → 202 {"taskId":N};git 任务日志:GET /api/v1/tasks/N/logs
# 2. 查看结果
curl http://127.0.0.1:8899/api/v1/admin/store/sources -H "Authorization: Bearer <admin-token>"
#   status=ok,message 汇总导入/跳过明细
curl http://127.0.0.1:8899/api/v1/store/apps -H "Authorization: Bearer <token>"
#   列表出现 source=import 的条目(数据库类、多服务类应用按规则被跳过属预期)
```

管理端点错误码汇总:

| HTTP | 场景 |
|---|---|
| 400 | POST 的 name 为空 / gitUrl 非 `http(s)://` / 分支名非法 |
| 404 | 源不存在(DELETE / sync) |
| 409 | 同步时该源已有进行中的同步任务 |

## 已知限制

- 同一应用多次安装会复用 catalog 中的同一数据目录与默认宿主端口,重复安装前需在表单中修改宿主机端口(界面有冲突提示);数据目录如需隔离,可先在应用管理中调整卷映射。
- 终端超限提示依赖 output 帧文案「会话数已达上限」,前端据此展示超限态。
