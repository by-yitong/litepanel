# SysStore API 系统软件商店(/api/v1/sysstore)

原生系统软件安装:通过系统包管理器(dnf/yum/microdnf/apt-get/apt)+ systemd 直接安装到宿主机,**全机共用、不按用户归属**,与 Docker 应用商店(`/api/v1/store`)互补;数据库类软件(mysql/mariadb/postgresql/redis/memcached)已从 Docker 商店迁移至此原生安装。

基础前缀 `/api/v1/sysstore`,全部端点需认证(`Authorization: Bearer <jwt>`)。响应 envelope 与通用错误码见 [api.md](../api.md)。

角色权限:

- **读接口**(`GET /capability`、`GET /apps`、`GET /apps/:id`):所有登录用户可访问(前端展示商店页用)
- **写接口**(`POST /install`、`POST /uninstall`、`POST /service`):**admin-only**,普通用户 → 403 `需要管理员权限`(原生安装属系统级变更)

## 环境探测

每次请求实时探测(sudo 结果缓存 30s):

| 探测项 | 逻辑 |
|---|---|
| 包管理器 | `LookPath` 依次 dnf → yum → microdnf → apt-get → apt;dnf/yum/microdnf 归并为 `dnf` 键,apt-get/apt 归并为 `apt` 键;`pm` 字段返回实际二进制名(microdnf 展示为 `dnf`、apt-get 展示为 `apt`) |
| 安装权限 | 进程 euid==0 为真;否则 `sudo -n true`(3s 超时),结果缓存 30s |

安装/卸载命令在 euid!=0 时自动前缀 `sudo -n`;apt 系命令附加 `DEBIAN_FRONTEND=noninteractive`;查询类命令(`systemctl is-active/is-enabled`、`rpm -q`、`dpkg-query`)不走 sudo。

## 应用视图结构

```json
{
  "id": "mysql",
  "name": "MySQL",
  "category": "数据库",
  "description": "最流行的开源关系型数据库,系统级安装,全机共用",
  "service": "mysqld",
  "ports": [{ "port": 3306, "proto": "tcp", "note": "MySQL 服务" }],
  "passwordLabel": "root 密码",
  "note": "Debian 系官方源若不提供 mysql-server,将自动改用完全兼容的 MariaDB",
  "installed": {
    "id": 1,
    "status": "installed",
    "version": "8.0.39",
    "serviceActive": true,
    "serviceEnabled": true,
    "password": "aB3dE5fG7hJ9kL2m",
    "message": "",
    "package": ""
  }
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| id | string | 目录内唯一标识 |
| service | string | 按探测到的 pm 键解析出的 systemd unit 名(如 dnf→`mysqld`、apt→`mysql`);安装记录带实际服务名(apt 回退)时优先返回实际值;未检测到包管理器时为空 |
| ports | array | `{port, proto, note}` 服务端口说明 |
| passwordLabel | string | 密码字段展示名;空串表示该软件无密码概念(如 redis/memcached) |
| note | string | 安装提示(连接方式、默认行为说明) |
| installed | object\|null | 未安装时为 `null` |
| installed.status | string | `installing` / `installed` / `error` |
| installed.version | string | 包管理器安装的版本号(rpm/dpkg 查询,查询失败为空) |
| installed.serviceActive / serviceEnabled | bool | `systemctl is-active` / `is-enabled` 回查结果(按实际服务名);仅 `installed` 状态查询,`installing`/`error` 恒 false,查询失败按 false |
| installed.password | string | 安装时用户输入或服务端随机生成的密码(16 位字母数字);无密码概念软件为空 |
| installed.message | string | 安装失败原因(status=error 时非空) |
| installed.package | string | 实际安装的包名;空串 = 沿用目录默认(apt 回退安装后为实际包名,如 Debian 上 mysql 回退后为 `mariadb-server`) |

## GET /api/v1/sysstore/capability

环境能力探测(读接口,所有登录用户)。

```json
{
  "code": 0,
  "message": "success",
  "data": { "pm": "dnf", "privileged": true, "warning": "" }
}
```

- `pm`:`dnf` / `yum` / `apt` / `none`(实际探测到的二进制名,microdnf 归 `dnf`、apt-get 归 `apt`)
- `privileged`:euid==0 或免密 sudo 可用
- `warning`:两者有缺陷时非空并说明原因,如 `未检测到受支持的包管理器(dnf/yum/apt)`、`需要 root 权限或免密 sudo 才能安装系统软件`

## GET /api/v1/sysstore/apps

目录列表(读接口),固定 5 个应用,按目录顺序返回。

```json
{
  "code": 0,
  "message": "success",
  "data": [
    { "id": "mysql", "name": "MySQL", "...": "..." },
    { "id": "mariadb", "name": "MariaDB", "installed": null, "...": "..." }
  ]
}
```

## GET /api/v1/sysstore/apps/:id

单个应用视图(读接口)。

### 错误码

| HTTP | 场景 |
|---|---|
| 404 | 目录中不存在应用(`目录中不存在应用: xxx`) |

## POST /api/v1/sysstore/install

安装系统软件(admin-only)。异步任务(`type=sysapp_install`,`targetType=sysapp`,`targetId=SysApp.ID`),进度与输出见任务日志(`GET /api/v1/tasks/:id/logs`)。

### 请求

```json
{ "appId": "mysql", "password": "可选" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| appId | string | 是 | 目录 id |
| password | string | 否 | 该软件有密码概念(passwordLabel 非空)时生效;未提供则服务端生成 16 位随机密码(字母数字,无 shell 特殊字符);超过 64 位 → 400 |

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "sysApp": { "id": "mysql", "installed": { "id": 1, "status": "installing", "...": "..." }, "...": "..." },
    "taskId": 12
  }
}
```

### 安装任务流程

1. 环境复检(无包管理器/无权限 → 任务失败,`installed.status=error`)
2. apt 键先执行 `apt-get update`(实际用探测到的二进制)
3. **apt 回退探测**(仅 apt 键且应用定义了 `aptFallback`,目前仅 mysql):真实安装前执行 `<pmBin> install -y -s <pkg>` 模拟探测主包(60s 超时,探测输出不写任务日志);主包无安装候选且备用包模拟可装时,自动改用备用方案——包名/服务名/postInstall 全部替换为备用定义(如 Debian 上 mysql → `mariadb-server` / `mariadb` / `mariadb` 客户端改密命令),任务日志记录回退原因,实际包名/服务名立即写入安装记录(卸载与服务管理按落库实际值执行);主包与备用包均无候选时维持主包继续,由真实安装输出原始错误。dnf 系、未定义 `aptFallback` 的应用无此步,行为不变
4. `<pmBin> install -y <pkg>`(dnf/yum/microdnf 用探测到的二进制名;apt 回退后为实际包名)
5. `preStart` 命令逐条执行(经 `/bin/bash -c`),**失败仅告警继续**(如 `postgresql-setup --initdb` 对已初始化库报错)
6. `systemctl enable --now <svc>`(失败 → error;apt 回退后为实际服务名)
7. `postInstall` 命令(密码替换 `{{password}}` 后经 `/bin/bash -c` 执行;如 mysql/mariadb 的 `ALTER USER`、postgresql 的 `runuser -u postgres -- psql -c "ALTER USER postgres PASSWORD ..."`;apt 回退后用备用 postInstall),失败 → error
8. 版本查询:dnf 系 `rpm -q --qf %{VERSION} <pkg>`;apt 系 `dpkg-query -W -f=${Version} <pkg>`(失败版本留空,不算失败;查询的是实际安装的包名)
9. 回写 `installed` 状态;任一关键步失败 → `status=error` + `message`

apt 系真实安装失败且输出含 `no installation candidate` 或 `is not available` 时,错误信息末尾追加:`;提示:Debian 系官方源可能不收录该软件或软件源未配置,可在终端执行 apt-cache policy <包名> 排查`(其余失败输出不追加)。

上次安装失败(error 状态)的记录允许直接重装(复用记录,不返回 409)。

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | 请求参数错误 / 目录中不存在应用 / 密码超过 64 位 |
| 409 | 已安装或正在安装 |
| 500 | 数据库读写失败 / `未检测到受支持的包管理器(dnf/yum/apt)` / `需要 root 权限或免密 sudo` |

## POST /api/v1/sysstore/uninstall

卸载系统软件(admin-only)。异步任务(`type=sysapp_uninstall`)。

### 请求

```json
{ "appId": "mysql", "purge": false }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| appId | string | 是 | 目录 id |
| purge | bool | 否 | `true` 时同时清除数据目录;默认 `false` 仅卸载软件包 |

### 响应

```json
{ "code": 0, "message": "success", "data": { "taskId": 13 } }
```

### 卸载任务流程

1. `systemctl disable --now <svc>`(失败仅告警继续)
2. `<pmBin> remove -y <pkg>`
3. `purge=true` 时逐条 `rm -rf -- <dir>`:目录路径为内嵌目录中的硬编码 `/var/lib/...` 路径,代码层再校验(绝对路径、`Clean` 后不变、必须以 `/var/lib/` 为前缀),不满足则拒绝执行该条并记入任务日志
4. 删除 SysApp 安装记录

`<pkg>` / `<svc>` 优先取安装记录落库的实际值(`installed.package` 及实际服务名;apt 回退安装的应用卸载时 remove 实际包),为空时沿用目录默认。

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | 请求参数错误 / 目录中不存在应用 |
| 404 | 未安装(`未安装: MySQL`) |

## POST /api/v1/sysstore/service

服务启停(admin-only,同步执行,15s 超时),执行后回查 `is-active` / `is-enabled` 返回。`systemctl <action> <svc>` 的 `<svc>` 优先取安装记录落库的实际服务名(apt 回退安装的应用用实际 unit),为空时沿用目录默认。

### 请求

```json
{ "appId": "mysql", "action": "start" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| appId | string | 是 | 目录 id(须已安装) |
| action | string | 是 | `start` / `stop` / `restart` |

### 响应

```json
{ "code": 0, "message": "success", "data": { "serviceActive": true, "serviceEnabled": true } }
```

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | action 非法(`action 仅支持 start/stop/restart`) |
| 404 | 未安装 |
| 500 | `systemctl <action>` 执行失败(message 含命令输出摘要) |

## 当前目录清单

固定 5 个应用(mongodb 不提供:dnf/apt 官方源均无):

| id | 分类 | dnf 包 | apt 包 | dnf 服务 | apt 服务 | 端口 | 密码 |
|---|---|---|---|---|---|---|---|
| mysql | 数据库 | mysql-server | mysql-server(不可装时回退 mariadb-server) | mysqld | mysql | 3306/tcp | root 密码 |
| mariadb | 数据库 | mariadb-server | mariadb-server | mariadb | mariadb | 3306/tcp | root 密码 |
| postgresql | 数据库 | postgresql-server | postgresql | postgresql | postgresql | 5432/tcp | postgres 密码 |
| redis | 缓存 | redis | redis-server | redis | redis-server | 6379/tcp | 无(默认仅本机) |
| memcached | 缓存 | memcached | memcached | memcached | memcached | 11211/tcp | 无 |

postgresql 差异:dnf 端 preStart 先执行 `postgresql-setup --initdb`(失败告警继续);两端 postInstall 用 `runuser -u postgres -- psql` 设置 postgres 密码;数据目录 dnf `/var/lib/pgsql`、apt `/var/lib/postgresql`。mariadb postInstall 客户端 dnf 端用 `mariadb`、apt 端用 `mysql`。

mysql apt 回退(`aptFallback`):Debian 系官方源不收录 `mysql-server`(只收录 `mariadb-server`),Ubuntu/Fedora 则正常提供。apt 键安装前先模拟探测主包,主包无安装候选且备用包可装时自动改用 MariaDB(`mariadb-server` / `mariadb` unit / `mariadb` 客户端改密命令),任务日志记录回退原因;实际包名与服务名写入安装记录并透出为 `installed.package` 与视图 `service`,卸载与服务管理按实际值执行。仅 mysql 定义了回退,其余应用与 dnf 系行为不受影响。

## 注意事项

- 密码仅由字母数字组成(随机生成复用面板安全字符集),内联进 `ALTER USER` 命令无注入风险;任务日志不回显含密码的命令行。
- 安装记录(SysApp)全机单实例:`appId` 唯一索引,与 Docker 应用商店的按用户安装模型不同。
- 任务类型 `sysapp_install` / `sysapp_uninstall` 出现在任务中心,`targetType=sysapp`;audit action 为 `sysstore.install` / `sysstore.uninstall` / `sysstore.service`。
