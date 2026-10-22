# v0.10 设计:Docker 独立菜单 + 菜单顺序调整 + 按用户菜单偏好

日期:2026-10-18。状态:契约冻结。

## 一、需求(用户原话归纳)

1. 「软件商店」页拆分:软件商店只留系统软件;Docker 独立为一级菜单,页内 8 个 tab:应用商店(docker 应用商店)、容器、本地镜像、容器编排、网络、存储卷、仓库、设置。
2. 菜单顺序:概览、站点、数据库、软件商店、Docker、文件、运行环境、终端……(其余保持现有相对顺序:应用、计划任务、操作日志、防火墙、设置);原「容器」一级菜单融合进 Docker 页。
3. 设置页支持菜单项 显示/隐藏/排序,配置按用户隔离。

## 二、导航清单(id = 路由,前后端共用此白名单)

| # | id | 名称 | 可隐藏 |
|---|----|------|--------|
| 1 | `/` | 概览 | 否(固定) |
| 2 | `/sites` | 站点 | 是 |
| 3 | `/databases` | 数据库 | 是 |
| 4 | `/store` | 软件商店 | 是 |
| 5 | `/docker` | Docker | 是 |
| 6 | `/files` | 文件 | 是 |
| 7 | `/runtimes` | 运行环境 | 是 |
| 8 | `/terminal` | 终端 | 是 |
| 9 | `/apps` | 应用 | 是 |
| 10 | `/crons` | 计划任务 | 是 |
| 11 | `/logs` | 操作日志 | 是 |
| 12 | `/firewall` | 防火墙 | 是 |
| 13 | `/settings` | 设置 | 否(固定) |

前端 `src/lib/nav.ts` 为唯一权威(图标、label、默认顺序);后端校验 id 白名单同表(13 项 hardcode)。

## 三、菜单偏好契约(每用户隔离)

数据模型:`User.NavPrefs *NavPrefs`(gorm `serializer:json`,可空=NULL=全默认)
```go
type NavPrefs struct {
    Order  []string `json:"order"`  // 白名单子集的期望顺序
    Hidden []string `json:"hidden"` // 隐藏的 id(不得含 "/" 与 "/settings")
}
```

| 方法 | 路径 | 权限 | 请求 | 响应 data |
|------|------|------|------|-----------|
| GET | /api/v1/me/preferences | 登录 | - | `{order: string[], hidden: string[]}`(未设置→两个空数组) |
| PUT | /api/v1/me/preferences | 登录 | `{order?: string[], hidden?: string[]}` | 同 GET(保存后的值) |

- PUT 校验:所有 id ∈ 白名单,去重保序;hidden 禁含 `/`、`/settings`(400「该项固定显示,不可隐藏」)。
- GET /auth/me 响应扩展:`{id, username, role, navPrefs: {order,hidden} | null}`。
- audit:`me.preferences`(PUT 成功后,action=`me.preferences`,targetType=`user`)。
- 前端合并规则(AppLayout/设置页共用):以 nav.ts 默认序为底;order 中出现的项按存储序重排;order 未覆盖的项按默认序追加;hidden 过滤;存储中的未知 id 忽略。

## 四、Docker 扩展契约(除容器外全部 admin-only)

通用:envelope 沿用 `{code,message,data}`;Docker 未安装时列表接口返回空集合、写接口 400「未安装 Docker」。

### 4.1 镜像
| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/docker/images | `{installed, compose, images:[{id, repository, tag, size, createdAt}]}`(`docker images --format '{{json .}}'`) |
| DELETE | /api/v1/docker/images/:ref | `docker rmi -f`;:ref=image id 或 repo:tag(URL 编码);audit `docker.image.remove` |
| POST | /api/v1/docker/images/pull | `{image, registryId?}` → 异步任务(taskType=`image.pull`,名「拉取镜像 <image>」),返回 `{taskId}`;registryId 命中时 image 前缀 `<url>/`;audit `docker.image.pull` |

image ref 校验:`^[a-zA-Z0-9][a-zA-Z0-9_./:-]{0,199}$`。

### 4.2 网络
| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/docker/networks | `[{name, driver, scope, internal, createdAt}]`(`docker network ls --format '{{json .}}'`) |
| POST | /api/v1/docker/networks | `{name, driver?}`(driver 默认 bridge)→ 创建 |
| DELETE | /api/v1/docker/networks/:name | 删除;内置名 bridge/host/none 拒绝 400 |

name 校验:`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`;audit `docker.network.create/remove`。

### 4.3 存储卷
| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/docker/volumes | `[{name, driver}]`(`docker volume ls --format '{{json .}}'`) |
| POST | /api/v1/docker/volumes | `{name}` → 创建 |
| DELETE | /api/v1/docker/volumes/:name | 删除 |

name 校验同网络;audit `docker.volume.create/remove`。

### 4.4 容器编排(compose)
面板托管目录:`<DataDir>/compose/<name>/docker-compose.yml`。
| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/docker/compose/projects | `{composeAvailable, projects:[{name, status, source: "panel"\|"external", configFiles: string[]}]}`(合并 `docker compose ls --format '{{json .}}'` 与托管目录;compose 不可用时仅列托管) |
| GET | /api/v1/docker/compose/:name | `{name, content}`(external 项目 400「外部编排不可编辑」) |
| POST | /api/v1/docker/compose | `{name, content}` 新建并落盘(name `^[a-z0-9][a-z0-9_-]{0,63}$`,content 非空 ≤256KB,重名 400) |
| PUT | /api/v1/docker/compose/:name | `{content}`(仅 panel) |
| POST | /api/v1/docker/compose/:name/operations | `{operation: "up"\|"stop"\|"down"}` → 异步任务(taskType=`compose.op`,名「编排 <name> <op>」),返回 `{taskId}`;`docker compose -p <name> up -d / stop / down` |
| DELETE | /api/v1/docker/compose/:name | 仅 panel:先 `down`(容错)再删目录;external 400 |

audit:`docker.compose.create/update/delete/operate`。

### 4.5 仓库(registry,面板 DB 管理)
模型:`DockerRegistry{ID, Name(uniqueIndex,size:64), URL(uniqueIndex,size:191), Username(size:128), Password(size:255,json:"-"), Auth bool, CreatedAt}`。

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/docker/registries | `[{id, name, url, username, auth, createdAt}]`(不回传 password) |
| POST | /api/v1/docker/registries | `{name, url, username?, password?, auth}`;auth=true 时用户名密码必填且先 `docker login -u <u> --password-stdin <url>`(失败 400 不落库) |
| DELETE | /api/v1/docker/registries/:id | auth=true 先 `docker logout <url>`(容错),再删记录 |

url 校验:`^[a-zA-Z0-9][a-zA-Z0-9.:-]{2,190}$`(host[:port][/path]);audit `docker.registry.create/delete`。

### 4.6 设置(信息聚合,只读)
| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/docker/info | `{installed, version, composeVersion, driver, cgroupDriver, rootDir, containersRunning, containersPaused, containersStopped, imagesCount, mirrors: []string}`(`docker info --format '{{json .}}'` + `docker compose version --short`) |

## 五、前端改动

1. `src/lib/nav.ts`:NAV_ITEMS(id/label/icon/end)+ 默认序;AppLayout 与设置页共用。
2. AppLayout:按 navPrefs 合并过滤排序;菜单移除「容器」,插入「Docker」(第 5 位)。
3. StorePage:去 tab,固定 SysStoreSection,标题「软件商店」。
4. 新 DockerPage(`/docker`):tabs 应用商店|容器|本地镜像|容器编排|网络|存储卷|仓库|设置;`?tab=` 同步;Docker 未安装整页 EmptyState。
   - 应用商店=DockerStoreSection 复用;容器=现 ContainersPage 内容抽为 DockerContainersTab(逻辑不变);其余 6 tab 新建。
5. 路由:`/containers` → `<Navigate to="/docker?tab=containers" replace />`;删除 ContainersPage 页面文件(内容迁为 tab 组件)。
6. SettingsPage:新增「菜单设置」卡/分区(所有登录用户):全部菜单项按生效顺序列表,每行 图标+名称+可见 Switch(`/`、`/settings` 固定禁用)+上移/下移;「恢复默认」;变更即 PUT 保存(静默成功、失败 toast),成功后 invalidate qk.me 使侧栏即时生效。
7. api client/types:新增 docker.* 与 me/preferences 封装、qk key;Me 类型加 navPrefs。

## 六、边界与不做

- 不做:镜像 push/save/export、网络 inspect 详情页、volume 用量统计、compose 模板市场、daemon.json 在线编辑(设置 tab 只读展示)、registry 镜像源拉取重试。
- 兼容:旧 `/containers` 深链重定向;`GET /containers` 等现有接口不动。
- 权限:docker 扩展接口一律 admin-only(容器既有 authed 语义不变);me/preferences 所有登录用户。

---

# v0.10.1 追加(2026-10-18 二轮):站点「二进制」类型 + 「应用」菜单移除

## 需求(用户原话归纳)

1. 「应用」页里的 docker 应用融合进 Docker 页(应用商店 tab 看已装实例、容器 tab 加创建入口)。
2. 本地进程应用「跟站点放一起」:站点新增「二进制」类型 tab——建站即建本地进程(启动命令+工作目录+监听端口),Caddy 反代;菜单「应用」删除。
3. 菜单白名单减为 12 项(NavMenuIDs 已由主 agent 移除 /apps,存量偏好中的 /apps 会被 Normalize 剔除)。

## 契约(冻结)

### 后端(POST /sites 增量,仅 type=binary 时读取)
- `command: string` 必填非空 ≤500 字符(启动命令行)
- `workDir: string` 可选(空 = 应用默认目录)
- `port: int` 必填 1-65535(进程须监听 127.0.0.1:<port>,站点反代至它)
- 编排:handler 先 `Apps.Create`(mode=local, name=主域名, command/workDir, autoStart)→ 成功后填 `site.UpstreamAppID/Upstream=127.0.0.1:<port>` 再走现有 CreateSite 管线;站点创建失败回滚删 app(失败仅日志)。app 重名 → 400。
- applySiteType:binary 落现有 else 分支(Mode=proxy, Root=""),caddy 按 upstream 渲染反代段,与 node/go 等同。
- DeleteSite:仅 binary 站点联动卸载 UpstreamAppID 指向的应用(失败仅日志);其他类型行为不变。
- UpdateSite:command/workDir/port 不进 update 契约 → 创建后不可改(400 语义由「字段不生效」升级为文档说明)。
- 文档:docs/api/website.md 增 binary 类型与字段、删除联动说明。

### 前端
- site-meta.ts:SITE_TYPE_TABS + `{key:'binary', label:'二进制'}`(Java 之后、Docker 之前);siteTypeMeta + binary;UPSTREAM_TYPE_SET + 'binary'。
- SiteDialog:binary 分支显示 启动命令/监听端口/工作目录 三字段(不显示 upstream 手填与关联应用下拉)。
- SitesPage:「二进制」筛选 tab 下,表格下方加「本地进程应用」卡片(GET /apps 过滤 mode=local;启停/重启/详情,无删除;「创建本地应用」按钮 = CreateAppDialog 锁 local)。
- nav.ts 删 `/apps`(12 项);`/apps` → Navigate `/sites`;**/apps/:id 详情保留**(商店已装实例仍链接);删 pages/AppsPage.tsx。
- Docker 容器 tab 头部加「创建 Docker 应用」(CreateAppDialog 锁 docker);CreateAppDialog 加可选 prop `lockType?: 'docker'|'local'`。
