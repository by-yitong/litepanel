# Docker 管理 API(/api/v1/docker)

Docker 管理扩展:镜像、网络、存储卷、compose 编排、镜像仓库与信息总览。**全部端点仅 admin 可用**,普通用户调用 → `403 需要管理员权限`;未认证 → `401`。认证方式与全局一致:`Authorization: Bearer <token>`。

响应 envelope 与全局一致:成功 `{"code":0,"message":"success","data":...}`;失败 `{"code":<http>,"message":"...","data":null}`。

## 通用约定

- **Docker 未安装时**(daemon 不可达按未安装处理,可用性缓存 30s):
  - 列表接口返回空集合(images 的 `installed=false`、networks/volumes 为 `[]`;compose 项目仍返回面板托管目录,`composeAvailable=false`;registries 为面板 DB 配置,不依赖 Docker,照常返回);
  - 全部写接口返回 `400 未安装 Docker`。
- **统一名字校验** `^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`(网络/存储卷/仓库名);镜像引用 `^[a-zA-Z0-9][a-zA-Z0-9_./:-]{0,199}$`;编排项目名 `^[a-z0-9][a-z0-9_-]{0,63}$`(小写);仓库地址 `^[a-zA-Z0-9][a-zA-Z0-9.:-]{2,190}$`(host[:port],不含 scheme,存储时去尾部 `/`)。
- 所有 Docker 命令均以参数数组方式执行(无 shell 拼接)。
- 写操作成功后记操作日志(audit),`targetId` 恒为 `null`,以 `targetName` 为主。

| 模块 | audit action | targetType | targetName |
|---|---|---|---|
| 镜像 | `docker.image.remove` / `docker.image.pull` | `image` | 镜像引用 |
| 网络 | `docker.network.create` / `docker.network.remove` | `network` | 网络名 |
| 存储卷 | `docker.volume.create` / `docker.volume.remove` | `volume` | 卷名 |
| 编排 | `docker.compose.create` / `docker.compose.update` / `docker.compose.operate`(detail=操作) / `docker.compose.delete` | `compose` | 项目名 |
| 仓库 | `docker.registry.create` / `docker.registry.delete` | `registry` | 仓库名 |

新增任务类型:`Task.type` 取值增加 `image.pull`(拉取镜像,`targetType=image`,`targetId=null`)与 `compose.op`(编排操作,`targetType=compose`,`targetId=null`)。

---

## 镜像

### GET /api/v1/docker/images

镜像列表,来自 `docker images --format '{{json .}}'`(`id` 去 `sha256:` 前缀后截 12 位,`createdAt` 为 CLI 原样字符串)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "installed": true,
    "compose": true,
    "images": [
      { "id": "a1b2c3d4e5f6", "repository": "nginx", "tag": "1.27", "size": "187.69MB", "createdAt": "2026-10-17 21:00:00 +0800 CST" }
    ]
  }
}
// 200(未安装 Docker)
{ "code": 0, "message": "success", "data": { "installed": false, "compose": false, "images": [] } }
```

### DELETE /api/v1/docker/images/:ref

删除镜像(`docker rmi -f <ref>`;`:ref` 经 URL 编码传递,如 `library%2Fnginx%3A1.27`)。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "非法镜像引用", "data": null }
{ "code": 400, "message": "删除镜像失败: No such image: xxx", "data": null }
```

### POST /api/v1/docker/images/pull

拉取镜像(异步任务)。`image` 必填;`registryId` 可选:非 0 时查仓库表,命中则以 `<url>/<image>` 为最终引用(去尾部 `/`),查不到 → `404 仓库不存在`。任务名「拉取镜像 <最终ref>」(`type=image.pull`),拉取输出进任务日志。

```json
// 请求
{ "image": "nginx:1.27", "registryId": 2 }
// 200
{ "code": 0, "message": "success", "data": { "taskId": 12 } }
// 400
{ "code": 400, "message": "非法镜像引用", "data": null }
{ "code": 400, "message": "未安装 Docker", "data": null }
// 404
{ "code": 404, "message": "仓库不存在", "data": null }
```

---

## 网络

### GET /api/v1/docker/networks

网络列表,来自 `docker network ls --format '{{json .}}'`(CLI 未提供的字段为零值)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": [
    { "name": "bridge", "driver": "bridge", "scope": "local", "internal": false, "createdAt": "2026-10-17 21:00:00 +0800 CST" }
  ]
}
```

### POST /api/v1/docker/networks

创建网络(`docker network create [--driver <d>] <name>`)。`name` 走统一名字校验;拒绝内置名 `bridge`/`host`/`none`;`driver` 可选,只允许 `bridge`/`overlay`/`macvlan`/`host`/`none`,缺省 `bridge`。

```json
// 请求
{ "name": "lp-net", "driver": "bridge" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "名称不合法: -bad", "data": null }
{ "code": 400, "message": "内置网络不可创建", "data": null }
{ "code": 400, "message": "不支持的 driver: xxx", "data": null }
```

### DELETE /api/v1/docker/networks/:name

删除网络(`docker network rm <name>`)。内置名拒绝。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "内置网络不可删除", "data": null }
```

---

## 存储卷

### GET /api/v1/docker/volumes

存储卷列表,来自 `docker volume ls --format '{{json .}}'`。

```json
// 200
{ "code": 0, "message": "success", "data": [ { "name": "lp_data", "driver": "local" } ] }
```

### POST /api/v1/docker/volumes

创建存储卷(`docker volume create <name>`);`name` 走统一名字校验。

```json
// 请求
{ "name": "lp_data" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "名称不合法: has space", "data": null }
```

### DELETE /api/v1/docker/volumes/:name

删除存储卷(`docker volume rm <name>`)。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "删除存储卷失败: ...", "data": null }
```

---

## 容器编排(compose)

托管目录 `<DataDir>/compose/<name>/docker-compose.yml`;`source` 取 `panel`(面板托管)或 `external`(外部)。

### GET /api/v1/docker/compose/projects

编排项目列表:合并 `docker compose ls --format '{{json .}}'`(字段 Name/Status/ConfigFiles)与托管目录扫描;compose 命令不可用或失败时仅返回托管目录(`status` 置空);同名以 panel 为准(`source`/`configFiles` 取托管,`status` 在 compose ls 可用时取实际状态)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "composeAvailable": true,
    "projects": [
      { "name": "blog", "status": "running(2)", "source": "panel", "configFiles": ["/opt/litepanel/compose/blog/docker-compose.yml"] },
      { "name": "legacy", "status": "exited(1)", "source": "external", "configFiles": ["/srv/legacy/docker-compose.yml"] }
    ]
  }
}
```

### GET /api/v1/docker/compose/:name

读取单个编排内容;panel 项目返回 yml 原文。

```json
// 200
{ "code": 0, "message": "success", "data": { "name": "blog", "content": "services:\n  web:\n    image: nginx:1.27\n" } }
// 400(在 compose ls 命中但托管目录没有)
{ "code": 400, "message": "外部编排不可编辑", "data": null }
// 404
{ "code": 404, "message": "编排不存在", "data": null }
```

### POST /api/v1/docker/compose

新建托管编排。`name` 校验 `^[a-z0-9][a-z0-9_-]{0,63}$`;已存在同名目录 → 400;`content` 非空、UTF-8、≤256KB。服务端 `MkdirAll(0o755)` 后写 `docker-compose.yml`。

```json
// 请求
{ "name": "blog", "content": "services:\n  web:\n    image: nginx:1.27\n" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "编排名称不合法: Blog", "data": null }
{ "code": 400, "message": "编排已存在: blog", "data": null }
{ "code": 400, "message": "编排内容不能为空", "data": null }
{ "code": 400, "message": "编排内容必须是 UTF-8 文本", "data": null }
{ "code": 400, "message": "编排内容不能超过 256KB", "data": null }
```

### PUT /api/v1/docker/compose/:name

更新托管编排;`content` 校验同创建;仅 panel 目录存在的项目可改(否则 404/400 同 GET 语义)。

```json
// 请求
{ "content": "services:\n  web:\n    image: nginx:1.28\n" }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 / 404
{ "code": 400, "message": "外部编排不可编辑", "data": null }
{ "code": 404, "message": "编排不存在", "data": null }
```

### POST /api/v1/docker/compose/:name/operations

编排操作(异步任务,`type=compose.op`,任务名「编排 <name> <op>」)。`operation` 取 `up`(`docker compose -p <name> up -d`)/ `stop`(`... stop`)/ `down`(`... down`)。项目不存在(托管无目录且 compose ls 无)→ 400。

```json
// 请求
{ "operation": "up" }
// 200
{ "code": 0, "message": "success", "data": { "taskId": 15 } }
// 400
{ "code": 400, "message": "不支持的操作: restart", "data": null }
{ "code": 400, "message": "编排不存在", "data": null }
{ "code": 400, "message": "编排名称不合法: Blog", "data": null }
```

### DELETE /api/v1/docker/compose/:name

删除托管编排:仅 panel 项目可删(否则 400,不存在 404);先 `docker compose -p <name> down`(容错,失败继续)再删除托管项目目录。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "仅面板托管的编排可删除", "data": null }
// 404
{ "code": 404, "message": "编排不存在", "data": null }
```

---

## 镜像仓库(registry)

DockerRegistry 模型(密码不返回):

```json
{
  "id": 1,
  "name": "aliyun",
  "url": "registry.cn-hangzhou.aliyuncs.com",
  "username": "user@example.com",
  "auth": true,
  "createdAt": "2026-10-18T12:00:00+08:00"
}
```

### GET /api/v1/docker/registries

仓库列表(DB 配置,id 升序;不依赖 Docker 是否安装)。

### POST /api/v1/docker/registries

创建仓库。`name` 走统一名字校验;`url` 校验 `^[a-zA-Z0-9][a-zA-Z0-9.:-]{2,190}$` 且存储时去尾部 `/`;`name` 或 `url` 任一重复 → 400。`auth=true` 时 `username`/`password` 必填非空,先执行 `docker login -u <user> --password-stdin <url>`(密码经 stdin 传入;失败 → 400 且不落库)。

```json
// 请求
{ "name": "aliyun", "url": "registry.cn-hangzhou.aliyuncs.com/", "username": "user@example.com", "password": "secret", "auth": true }
// 200(data 为单条对象,同 GET 行结构)
{
  "code": 0,
  "message": "success",
  "data": { "id": 1, "name": "aliyun", "url": "registry.cn-hangzhou.aliyuncs.com", "username": "user@example.com", "auth": true, "createdAt": "2026-10-18T12:00:00+08:00" }
}
// 400
{ "code": 400, "message": "名称/地址已存在", "data": null }
{ "code": 400, "message": "非法仓库地址: https://docker.io", "data": null }
{ "code": 400, "message": "启用认证时用户名与密码必填", "data": null }
{ "code": 400, "message": "Docker 登录失败: ...", "data": null }
```

### DELETE /api/v1/docker/registries/:id

删除仓库;`auth=true` 时先 `docker logout <url>`(容错,忽略错误)再删。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400
{ "code": 400, "message": "非法的 id", "data": null }
// 404
{ "code": 404, "message": "仓库不存在", "data": null }
```

---

## 信息

### GET /api/v1/docker/info

Docker 信息总览:`docker info --format '{{json .}}'` 取 Driver/CgroupDriver/DockerRootDir/ContainersRunning/ContainersPaused/ContainersStopped/Images/RegistryConfig.Mirrors;`version`/`composeVersion` 用 `docker version` + `docker compose version --short`(失败置空)。未安装时仅 `installed=false`,其余零值。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "installed": true,
    "version": "27.3.1",
    "composeVersion": "2.29.7",
    "driver": "overlay2",
    "cgroupDriver": "systemd",
    "rootDir": "/var/lib/docker",
    "containersRunning": 3,
    "containersPaused": 0,
    "containersStopped": 5,
    "imagesCount": 12,
    "mirrors": ["https://docker.m.daocloud.io"]
  }
}
// 200(未安装)
{ "code": 0, "message": "success", "data": { "installed": false, "version": "", "composeVersion": "", "driver": "", "cgroupDriver": "", "rootDir": "", "containersRunning": 0, "containersPaused": 0, "containersStopped": 0, "imagesCount": 0, "mirrors": [] } }
```

### GET /api/v1/docker/status

Docker 可用性(登录即可):`{ installed, version, compose }`。普通用户据此提示联系管理员。

### POST /api/v1/docker/install

可视化安装 Docker(admin-only):创建 `component_install` 任务异步执行,优先官方 Docker 仓库安装
`docker-ce/docker-ce-cli/containerd.io/docker-buildx-plugin/docker-compose-plugin`,
官方源不可达时回退发行版包(apt: `docker.io`+`docker-compose-v2`;dnf/yum: `docker`/`moby-engine`;
apk: `docker`+`docker-cli-compose`),装后 `systemctl enable --now docker`(Alpine 走 OpenRC),
校验 `docker version` 与 `docker compose version`。已安装时 400。返回 `{ taskId }`,进度看任务日志。
