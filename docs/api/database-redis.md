# Redis 管理 API(/api/v1/db/redis)

Redis 实例管理模块(v0.8)。接入记录复用 `db_servers` 表(`type=redis`,与 MySQL/PostgreSQL 共用,名称全表唯一),数据面全部经 `redis-cli` 执行,不引入 Go Redis 客户端。三种接入方式:

- `docker`:面板机上的 Docker 容器,命令经 `docker exec -i [-e REDISCLI_AUTH=<密码>] <容器名> redis-cli --raw <子命令...>` 执行;
- `remote`:远程主机,命令经宿主机 `redis-cli --raw -h <host> -p <port> <子命令...>` 执行,密码经环境变量 `REDISCLI_AUTH` 注入(不进 argv,避免 `ps` 泄漏;面板机未安装 redis-cli 时返回 500 明确提示);
- `local`(v0.9):本机安装的 Redis,命令构造等同 remote,仅 `host` 固定 `127.0.0.1`。

**本机接入(v0.9)**:软件商店安装系统软件 `redis` 后,面板自动维护一条 `kind="local"` 的接入记录(名称 `本机 Redis`,无用户名,默认无密码存空),列表中排最前,且每次列表前按安装状态自动同步(名称/用户名/密码/端口归标准值,备注保留);未安装或安装中不创建、不改动。手动安装在本机的 Redis 用 `GET /api/v1/db/detect-local`(见 MySQL 模块文档)探测 6379 端口后,走正常创建端点接入(`kind=local`,`host` 传任意值均被固定为 `127.0.0.1`,端口缺省 6379,`containerName` 忽略存空,无密码实例 `password` 可为空)。

单条命令 30s 超时;失败返回 400 `Redis 执行失败: <stderr 首个非空行>`,超时返回 400 `Redis 执行超时(30s)`。

请求/响应遵循全局 envelope:成功 `{"code":0,"message":"success","data":<载荷>}`,失败 `{"code":<HTTP码>,"message":"<原因>","data":null}`。所有 `/db/redis/*` 接口需 `Authorization: Bearer <jwt>` 且 **admin-only**(普通用户 403);唯一例外是跨模块的本机数据库探测 `GET /db/detect-local`(所有登录用户,见第 13 节)。

Redis 无密码实例是合法态:创建/更新时 `password` 可为空。

## 安全规则

| 对象 | 规则 | 说明 |
|---|---|---|
| key 名 | 非空、≤1024 字节、不含换行符 | 否则 400;子命令参数经 argv 直传不经 shell,无注入面 |
| SCAN match | ≤256 字节、不含换行符,缺省 `*` | 否则 400 |
| SCAN cursor | 非负整数字符串,缺省 `0` | `0` 表示遍历开始/结束 |
| SCAN count | 整数 1-200,缺省 50 | 越界值被钳制(<1 → 50,>200 → 200),不报错 |
| SET value | ≤65536 字节 | 否则 400 |
| 新增 key type | `string` / `list` / `set` / `zset` / `hash` | 否则 400 |
| 新增 key 载荷 | key 名同上规则;key 与全部成员字符串不含 NUL;string 值与单项成员字符串 ≤64KB;集合成员 1-1000 个 | 否则 400 |
| host | `^[A-Za-z0-9._%]+$` | 同 MySQL 模块 |
| ttlSeconds | `>0`=EXPIRE 秒数;`<0`=PERSIST(永久);`0` 非法 | 400 提示 |

## 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | 参数校验失败 / 重名 / redis-cli 执行失败(信息含服务端 stderr 关键行)/ 连接测试失败 / 仅 string 可改值 |
| 401 | 未认证 |
| 403 | 非管理员 |
| 404 | 服务器记录不存在 / key 不存在 |
| 500 | 面板数据库错误 / 面板机未安装 redis-cli(remote 接入) |

---

## 1. 实例列表

### GET /api/v1/db/redis/servers

仅返回 `type=redis` 的接入记录;密码不回传(`password` 字段 `json:"-"`);返回前触发本机库自动同步,`kind=local` 的记录排最前。

```json
{
  "code": 0, "message": "success",
  "data": [
    {
      "id": 3,
      "name": "本机缓存",
      "type": "redis",
      "kind": "docker",
      "host": "",
      "port": 0,
      "containerName": "redis7",
      "username": "",
      "remark": "面板内置缓存",
      "createdAt": "2026-10-18T12:00:00+08:00",
      "updatedAt": "2026-10-18T12:00:00+08:00"
    }
  ]
}
```

## 2. 新增实例

### POST /api/v1/db/redis/servers

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | string | 是 | 唯一名称(db_servers 全表唯一,与 MySQL/PG 实例也不可重名),重名 400 |
| kind | string | 是 | `docker` / `remote` / `local` |
| host | string | remote 必填 | 主机地址,白名单 `^[A-Za-z0-9._%]+$`;`local` 忽略输入,服务端固定 `127.0.0.1` |
| port | int | 建议传 | 缺省/非法时服务端落 6379(remote 与 local 同) |
| containerName | string | docker 必填 | 容器名;`local` 忽略输入,存空 |
| password | string | 否 | Redis 密码;无 auth 实例留空(local 同) |
| remark | string | 否 | 备注 |

无 `username` 字段(Redis 无用户概念,存空)。

```json
{ "name": "本机缓存", "kind": "docker", "containerName": "redis7", "password": "secret", "remark": "面板内置缓存" }
```

响应 `data`(密码不回传):

```json
{ "code": 0, "message": "success", "data": { "id": 3, "name": "本机缓存", "type": "redis", "kind": "docker", "containerName": "redis7", "username": "", "remark": "面板内置缓存", "createdAt": "...", "updatedAt": "..." } }
```

错误:400 `同名服务器已存在: xxx` / `docker 接入方式必须填写容器名` / `remote 接入方式必须填写主机地址` / `kind 必须为 docker、remote 或 local` / host 白名单不通过(remote)。

审计:`redis.server.create`。

## 3. 更新实例

### PUT /api/v1/db/redis/servers/:id

请求体字段同新增,另加:

| 字段 | 类型 | 说明 |
|---|---|---|
| clearPassword | bool | `true` 时置空密码(适配「从有密码改为无密码」) |

密码语义(需区分三种情况):

- `password` 非空 → 更新为新密码(优先级最高,此时 `clearPassword` 被忽略);
- `password` 空 + `clearPassword=false` → **保留旧密码**;
- `password` 空 + `clearPassword=true` → **置空密码**。

```json
{ "name": "本机缓存", "kind": "docker", "containerName": "redis7", "password": "", "clearPassword": true, "remark": "改为无密码实例" }
```

响应 `data`:更新后的实例对象(同新增响应 `data` 的结构)。错误:400 重名/校验失败;404 `数据库服务器不存在`。

审计:`redis.server.update`(清空密码时 detail 为 `清空密码`)。

## 4. 删除实例

### DELETE /api/v1/db/redis/servers/:id

仅删除面板记录,不动真实服务器、不删数据。响应 `data`: `{ "ok": true }`。错误:404 记录不存在。

审计:`redis.server.delete`。

## 5. 测试连接

### POST /api/v1/db/redis/servers/:id/test

执行 `redis-cli PING`。

```json
{ "code": 0, "message": "success", "data": { "message": "连接成功: PONG" } }
```

失败 → 400 带原因(如 `Redis 执行失败: WRONGPASS invalid username-password pair or user is disabled.` 或 `Redis 执行失败: Could not connect to Redis at 10.0.0.5:6379: Connection refused`);remote 接入且面板机无 redis-cli → 500 `面板服务器未安装 redis-cli,请先安装(如 apt-get install redis-tools / dnf install redis)或改用 Docker 方式接入`。

## 6. INFO 概览

### GET /api/v1/db/redis/servers/:id/stats

服务端分节执行 `INFO server` / `INFO clients` / `INFO memory` / `INFO persistence` / `INFO keyspace` 并合并解析(`connected_clients`、`aof_enabled` 分别在 clients/persistence 段;key=value 按 `\r\n`/`\n` 逐行解析)。`totalKeys` 为 keyspace 各 db 的 keys 求和;不执行 `CONFIG GET`(部分托管环境权限不足)。

```json
{
  "code": 0, "message": "success",
  "data": {
    "version": "7.2.4",
    "uptimeSeconds": 3600,
    "connectedClients": 8,
    "usedMemoryBytes": 2097152,
    "maxMemoryBytes": 1073741824,
    "maxMemoryPolicy": "allkeys-lru",
    "totalKeys": 16,
    "keysPerDb": [
      { "db": 0, "keys": 3 },
      { "db": 1, "keys": 12 },
      { "db": 2, "keys": 1 }
    ],
    "aofEnabled": true
  }
}
```

`maxMemoryBytes: 0` 表示未设置 maxmemory。错误:400 执行失败;404 实例不存在。

## 7. Key 列表(游标扫描)

### GET /api/v1/db/redis/servers/:id/keys?cursor=0&match=*&count=50

执行 `redis-cli --raw SCAN <cursor> MATCH <match> COUNT <count>`;`--raw` 输出首行为新 cursor(`"0"` = 遍历完成),其后为 key 列表。每个 key 追加一次 `TYPE <key>` 与 `PTTL <key>`:`PTTL -1` → `ttlSeconds: -1`(永久);`PTTL -2`(遍历间隙被删除)的 key 跳过;毫秒值向下取整为秒。

```json
{
  "code": 0, "message": "success",
  "data": {
    "cursor": "17",
    "keys": [
      { "name": "user:1", "type": "string", "ttlSeconds": -1 },
      { "name": "sess:abc", "type": "hash", "ttlSeconds": 300 }
    ]
  }
}
```

| 参数 | 类型 | 说明 |
|---|---|---|
| cursor | string | 缺省 `0`;非负整数,否则 400 |
| match | string | 缺省 `*`;≤256 字节且不含换行,否则 400 |
| count | int | 缺省 50;1-200(越界钳制);非整数 400 |

翻页方式:把响应 `cursor` 作为下一次请求的 `cursor` 传入,直到返回 `"0"`。错误:400 参数/执行失败;404 实例不存在。

## 8. Key 详情

### GET /api/v1/db/redis/servers/:id/key?name=user:1

先执行 `TYPE <key>`(`none` → 404 `key 不存在`),再 `PTTL <key>` 取过期,按类型取值:

| type | 取值命令 | value 格式 |
|---|---|---|
| string | `GET`(截断 4096 字节) | 原文(截断/含 NUL/非 UTF-8 时截断到合法前缀并以 `…` 结尾) |
| list | `LLEN` + `LRANGE 0 9` | `12 项: v1 \| v2 \| …`(取前 10 项,更多补 `\| …`) |
| hash | `HLEN` + `HKEYS`(取前 10 字段) | `15 个字段: f1, f2, …`(更多补 `, …`) |
| set | `SCARD` | `42 个成员` |
| zset | `ZCARD` | `7 个成员` |
| 其他(stream 等) | — | `(暂不支持 <type> 类型的预览)` |

```json
{
  "code": 0, "message": "success",
  "data": { "name": "user:1", "type": "string", "ttlSeconds": -1, "value": "{\"id\":1,\"name\":\"foo\"}" }
}
```

`ttlSeconds: -1` 表示永久。错误:400 key 名不合法/执行失败;404 `key 不存在`(或实例不存在)。

## 9. 修改 Key TTL

### PUT /api/v1/db/redis/servers/:id/key

请求体 `{ "name": "sess:abc", "ttlSeconds": 3600 }`:

- `ttlSeconds > 0` → 执行 `EXPIRE <name> <ttlSeconds>`;
- `ttlSeconds < 0` → 执行 `PERSIST <name>`(设为永久);
- `ttlSeconds = 0` → 400 `ttlSeconds 须为非零:正数=过期秒数,负数=设为永久`。

服务端返回 `0`(key 不存在)→ 404 `key 不存在`。响应 `data`: `{ "ok": true }`。

审计:`redis.key.ttl.update`(detail 含实例名与 ttl 值)。

## 10. 在线改值

### PUT /api/v1/db/redis/servers/:id/key/value

请求体 `{ "name": "config:mode", "value": "strict" }`(value ≤65536 字节,可含换行,经单个 argv 原样透传)。

先 `TYPE <name>` 校验:仅 `string` 可改,其余类型(含 key 不存在的 `none`)→ 400 `仅 string 类型可在线改值`;随后执行 `SET <name> <value>`。响应 `data`: `{ "ok": true }`。

错误:400 非 string / value 超长;404 实例不存在。审计:`redis.key.value.update`(审计不记录 value 内容)。

## 11. 删除 Key

### DELETE /api/v1/db/redis/servers/:id/key?name=sess:abc

执行 `DEL <name>`(幂等,key 不存在也返回成功)。响应 `data`: `{ "ok": true }`。错误:400 key 名不合法;404 实例不存在。

审计:`redis.key.del`(detail 为实例名)。

## 12. 新增 Key

### POST /api/v1/db/redis/servers/:id/keys

v0.8.2 新增。先 `EXISTS <key>` 预检(已存在 → 400 零写入),再按类型执行**一条**写命令,`ttlSeconds` 非 nil 且 `>0` 时补一条 `EXPIRE`;EXPIRE 失败(或返回 0)则 `DEL <key>` 回滚后返回错误,不残留半成品。全部参数经 argv 字面量传参,无注入面。

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| key | string | 是 | key 名(规则同安全表:非空、≤1024 字节、不含换行) |
| type | string | 是 | `string` / `list` / `set` / `zset` / `hash`,否则 400 |
| ttlSeconds | int\|null | 否 | 缺省/`null`/`0`/负数 = 永久;`>0` = 过期秒数 |
| value | string | string 时生效 | 值本体,**允许空串**,≤65536 字节 |
| items | array | 集合类型必填 | 成员列表(1-1000 项),结构见下 |

`items` 单项结构:

| 字段 | 类型 | 说明 |
|---|---|---|
| member | string | zset 成员 / hash 字段名(`zset`、`hash` 必填非空) |
| value | string | list/set 元素 / hash 字段值(`list`、`set` 必填非空;hash 字段值可空串) |
| score | number | zset 分数(仅 `zset` 使用) |

各类型执行的命令与 items 取值:

| type | 命令 | items 取值 |
|---|---|---|
| string | `SET key value` | 不用 items |
| list | `RPUSH key v1 … vn` | 每项取 `value` |
| set | `SADD key v1 … vn` | 每项取 `value`(重复成员由 Redis 去重) |
| zset | `ZADD key s1 m1 s2 m2 …` | 每项 `score`+`member`,score 经最短十进制格式化(如 `1.5`) |
| hash | `HSET key f1 v1 f2 v2 …` | 每项 `member`(字段名)+`value` |

分类型请求示例:

```json
{ "key": "greet", "type": "string", "value": "hello world", "ttlSeconds": 3600 }
```

```json
{ "key": "queue:jobs", "type": "list", "items": [ { "value": "job1" }, { "value": "job2" } ] }
```

```json
{ "key": "tags", "type": "set", "items": [ { "value": "a" }, { "value": "b" } ] }
```

```json
{ "key": "rank", "type": "zset", "items": [ { "member": "alice", "score": 1.5 }, { "member": "bob", "score": 2 } ] }
```

```json
{ "key": "user:1", "type": "hash", "items": [ { "member": "name", "value": "foo" }, { "member": "email", "value": "" } ] }
```

响应 `data`:

```json
{ "ok": true, "message": "key 已创建" }
```

错误(均 400,除 404 外):`类型仅支持 string/list/set/zset/hash` / `不能包含 NUL 字符`(key 或任一成员字符串)/ `值不能超过 64KB`(string 值或单项成员字符串)/ `成员数量须为 1-1000` / `成员值不能为空`(list/set)/ `成员名不能为空`(zset/hash)/ `key 已存在: "<key>"` / `Redis 执行失败: …`(写命令或 EXPIRE 失败,后者已 DEL 回滚);404 实例不存在;key 名规则同安全表。执行命令总数:预检 1 + 写入 1(+TTL 时 EXPIRE 1)。

审计:`redis.key.create`(targetType=db,detail 含实例名与类型)。

## 13. 本机数据库探测

### GET /api/v1/db/detect-local

所有登录用户(MySQL 模块文档第 17 节为完整契约;本模块全部端点 admin-only,但该探测端点对全部登录用户开放)。TCP 探测本机 `127.0.0.1` 的 3306/5432/6379,单端口 500ms 超时:

```json
{ "code": 0, "message": "success", "data": { "mysql": false, "postgres": false, "redis": true } }
```

Redis 场景读 `redis` 字段(6379 端口);探测通过后前端提示「接入」,走 `POST /api/v1/db/redis/servers`(`kind=local`)。

## 14. 连接信息

### GET /api/v1/db/redis/servers/:id/conn-info

admin。供前端「连接信息抽屉」展示;**含明文密码**(无密码实例 `password` 为空串),仅 admin 可见。字段直取 `db_servers` 行(Redis 无 username,恒空串;`local` 的 `host` 恒 `127.0.0.1`);`dockerHost`/`externalHost` 仅 `kind=local` 时探测,其余类型(含 docker/remote)恒为 `null`(探测口径与 MySQL 模块文档第 18 节一致:docker0 首个 `inet` 地址 / `ip -4 route get 8.8.8.8` 的 `src`,单条命令 3s 超时,失败 → `null` 且不影响端点):

```json
{
  "code": 0, "message": "success",
  "data": {
    "kind": "local",
    "host": "127.0.0.1",
    "port": 6379,
    "username": "",
    "password": "明文密码",
    "dockerHost": "172.17.0.1",
    "externalHost": "192.168.1.5"
  }
}
```

错误:404 `数据库服务器不存在`;400 非法 id。

## 15. 修改实例密码

### PUT /api/v1/db/redis/servers/:id/password

admin。修改实例访问密码(`CONFIG SET requirepass` + `CONFIG REWRITE`);**空字符串 = 取消密码**,合法。请求体:

```json
{ "password": "NewPw123" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| password | string | 是 | 非空时长度 1-128 字符且不含空格/制表符/换行等空白字符;空串 = 取消密码 |

执行(按序,**任一步失败返回 400/500,已执行的部分不回滚**):

1. `CONFIG SET requirepass <password>`(空串传空参数撤销密码;失败 → 400);
2. `CONFIG REWRITE` 持久化到配置文件——**改密后旧密码立即失效,REWRITE 以新密码认证**;取消密码后无需认证。REWRITE 失败时**仍算成功**(密码已生效),仅 `message` 提示手动更新;
3. 双写面板记录:`db_servers.Password` 与 `sys_apps.Password`(`app_id = redis` 且 `status=installed` 的安装记录;无记录时跳过;取消密码时写空串)。

响应 `data`(两种口径):

```json
{ "ok": true, "message": "密码已更新并持久化" }
```

```json
{ "ok": true, "message": "密码已生效,但写入配置文件失败,重启后可能失效,请手动更新 requirepass" }
```

错误:400 密码含空白/超长;400 `Redis 执行失败: ...`(CONFIG SET 失败,如 WRONGPASS 权限不足);404 实例不存在;500 面板记录更新失败。REWRITE 失败不是错误(见上)。

审计:`redis.password.change`(targetName 为服务器名)。

## 已知限制

- docker 接入方式的密码经 `docker exec -e REDISCLI_AUTH=<密码>` 的 argv 传递,面板同机的其他本地用户可经 `ps` 观测到;remote 接入方式密码仅经环境变量注入,不受此影响。生产环境建议 remote 接入或独占主机。
- Key 列表对每个 key 追加 `TYPE`/`PTTL` 两次命令调用,大 count(200)时一次请求最多产生 401 次子进程调用,容器接入方式下耗时明显;无批量协议支持,属 CLI 通道的固有限制。
- `--raw` 输出按行解析:值本身包含换行符的 string 值只保留到首个换行前的内容(已由截断规则标注),list/hash 元素包含换行符时行数统计可能偏大。
- Key 详情对 stream 等未列类型不提供预览,仅返回类型与 TTL。
