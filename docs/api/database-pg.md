# PostgreSQL 管理 API(/api/v1/db/pg)

PostgreSQL 服务器管理模块(v0.8)。接入记录复用 `db_servers` 表(`type = "postgres"`,与 MySQL/Redis 共表,名称全局唯一)。三种接入方式:

- `docker`:面板机上的 Docker 容器,SQL 经 `docker exec -i -e PGPASSWORD <容器名> psql ...` 执行;
- `remote`:远程主机,SQL 经宿主机 `psql -h <host> -p <port> ...` 客户端执行(面板机未安装 psql 客户端时返回 500 明确提示);
- `local`(v0.9):本机安装的 PostgreSQL,命令构造等同 remote,仅 `host` 固定 `127.0.0.1`。

**本机接入(v0.9)**:软件商店安装系统软件 `postgresql` 后,面板自动维护一条 `kind="local"` 的接入记录(名称 `本机 PostgreSQL`,用户名 `postgres`,密码取安装记录密码),列表中排最前,且每次列表前按安装状态自动同步(名称/用户名/密码/端口归标准值,备注保留);未安装或安装中不创建、不改动。手动安装在本机的 PostgreSQL 用 `GET /api/v1/db/detect-local`(见 MySQL 模块文档)探测 5432 端口后,走正常创建端点接入(`kind=local`,`host` 传任意值均被固定为 `127.0.0.1`,端口缺省 5432,`containerName` 忽略存空)。

统一走 psql 客户端 CLI(`-d postgres --csv -v ON_ERROR_STOP=1 -c <sql>`),输出按 CSV 解析(首行为列名,字段内逗号/引号由 CSV 规则处理);单条命令 30s 超时。**密码不进 argv**:统一经环境变量 `PGPASSWORD` 注入(remote 直接设 env;docker 利用 `docker exec -e PGPASSWORD` 从客户端环境继承,`ps` 观测不到密码)。命令失败时 stderr 的关键行拼入错误信息返回。

请求/响应遵循全局 envelope:成功 `{"code":0,"message":"success","data":<载荷>}`,失败 `{"code":<HTTP码>,"message":"<原因>","data":null}`。所有接口需 `Authorization: Bearer <jwt>`。

**多用户**:库的查看/创建/删除对所有登录用户开放(归属隔离在 service 层);服务器 CRUD、`test`、角色、授权、SQL 控制台、`conn-info`/`password`(连接信息与改密)为 admin-only(403)。普通用户:库列表仅返回归属自己的库(`db_databases` 表记录归属,该表与 MySQL 模块共用);建库实际库名自动加 `<username>_` 前缀;仅可删除自己名下的库(否则 404)。

**每库专属账号(v0.8)**:建库自动创建与实际库名同名的专属角色(`CREATE ROLE ... LOGIN`,授予库级 write 档权限 CONNECT, CREATE, TEMPORARY;密码缺省随机生成 16 位 `[A-Za-z0-9]`,也可自定),凭据记入 `db_databases`(admin 建库也落归属行)并在建库响应与库列表返回;删库连角色一并删除;库账号改密走 `PUT .../databases/:name/password`(归属人/admin,与删库同口径)。存量历史库归属行 Username/Password 为空,不参与账号操作。

## 安全规则

| 对象 | 白名单 | 说明 |
|---|---|---|
| 库名 / 角色名 | `^[A-Za-z0-9_]+$`;库名另限 1-64 字符 | 不合法 → 400 |
| SQL 字面量密码 | 可打印 ASCII,且不含 `'` `"` `\` | 否则 400,提示更换密码 |
| 标识符拼接 | 双引号包裹,内嵌 `"` 翻倍 | 白名单通过后的双保险 |

SQL 控制台仅允许单条语句:去掉尾部 `;` 后正文仍含 `;`(含字符串字面量内的分号)→ 400 拒绝。

## 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | 参数校验失败 / 标识符或密码不合法 / 重名 / PostgreSQL 命令执行失败(信息含服务端 stderr,如建重名库、删有依赖的角色)/ 多语句 / 连接测试失败 |
| 401 | 未认证 |
| 403 | 非管理员访问 admin-only 端点 |
| 404 | 服务器记录不存在 / 删除目标不存在或无权访问 / 该库没有面板创建的专属账号 |
| 500 | 面板数据库错误 / 面板机未安装 psql 客户端(remote 接入) |

---

## 1. 服务器列表

### GET /api/v1/db/pg/servers

所有登录用户。仅返回 `type=postgres` 的接入;密码不回传(`password` 字段 `json:"-"`);返回前触发本机库自动同步,`kind=local` 的记录排最前。

```json
{
  "code": 0, "message": "success",
  "data": [
    {
      "id": 2,
      "name": "本机 PostgreSQL",
      "type": "postgres",
      "kind": "docker",
      "host": "",
      "port": 0,
      "containerName": "pg16",
      "username": "postgres",
      "remark": "面板内置",
      "createdAt": "2026-10-18T12:00:00+08:00",
      "updatedAt": "2026-10-18T12:00:00+08:00"
    }
  ]
}
```

## 2. 新增服务器

### POST /api/v1/db/pg/servers

admin。请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | string | 是 | 唯一名称(跨 MySQL/PostgreSQL/Redis 全局唯一),重名 400 |
| kind | string | 是 | `docker` / `remote` / `local` |
| host | string | remote 必填 | 主机地址;`local` 忽略输入,服务端固定 `127.0.0.1` |
| port | int | 建议传 | 缺省/非法时服务端落 5432(remote 与 local 同) |
| containerName | string | docker 必填 | 容器名;`local` 忽略输入,存空 |
| username | string | 是 | PostgreSQL 用户名 |
| password | string | 是 | PostgreSQL 密码(执行时经 env 注入,不回传;local 接入时必填) |
| remark | string | 否 | 备注 |

```json
{ "name": "本机 PostgreSQL", "kind": "docker", "containerName": "pg16", "username": "postgres", "password": "secret", "remark": "面板内置" }
```

响应 `data`(密码不回传):

```json
{ "code": 0, "message": "success", "data": { "server": { "id": 2, "name": "本机 PostgreSQL", "type": "postgres", "kind": "docker", "containerName": "pg16", "username": "postgres", "remark": "面板内置", "createdAt": "...", "updatedAt": "..." } } }
```

错误:400 `同名服务器已存在: xxx` / `docker 接入方式必须填写容器名` / `remote 接入方式必须填写主机地址` / `kind 必须为 docker、remote 或 local` / `密码不能为空`。

## 3. 更新服务器

### PUT /api/v1/db/pg/servers/:id

admin。请求体字段同新增;**password 为空字符串 = 保留旧密码**,其余字段全量覆盖。

```json
{ "name": "本机 PostgreSQL", "kind": "docker", "containerName": "pg16", "username": "postgres", "password": "", "remark": "改备注" }
```

响应 `data`:更新后的服务器对象(同新增响应中 `server` 的结构,不额外包一层)。错误:400 重名/校验失败;404 `数据库服务器不存在`。

## 4. 删除服务器

### DELETE /api/v1/db/pg/servers/:id

admin。删除面板记录,**同时清理该服务器的 `db_databases` 归属记录**(不动真实服务器上的数据)。响应 `data`: `{ "ok": true }`。错误:404 记录不存在。

## 5. 测试连接

### POST /api/v1/db/pg/servers/:id/test

admin。执行 `SELECT version();` 验证连通,从版本串提取 `PostgreSQL x.y`,并返回结构化版本号 `version`。

响应 `data`:

```json
{ "code": 0, "message": "success", "data": { "ok": true, "message": "连接成功: PostgreSQL 16.4", "version": "16.4" } }
```

| 字段 | 说明 |
|---|---|
| ok | 恒为 `true` |
| message | 连接成功文案,语义与格式向后兼容:正则命中时为 `连接成功: PostgreSQL x.y`;未命中时为 `连接成功: <version() 原始串>` |
| version | 结构化版本号:正则(`PostgreSQL\s+(\d+(?:\.\d+)?)`)命中时为 `x.y`;未命中回退为 trim 后的 version() 原始串 |

失败 → 400 带原因(如 `PostgreSQL 执行失败: psql: error: connection to server at "10.0.0.5", port 5432 failed: FATAL:  password authentication failed for user "postgres"`);remote 接入且面板机无 psql 客户端 → 500 `面板服务器未安装 psql 客户端,请先安装(如 apt-get install postgresql-client / dnf install postgresql)或改用 Docker 方式接入`。

## 6. 库列表

### GET /api/v1/db/pg/servers/:id/databases

所有登录用户。admin 返回服务器全量(模板库已在 SQL 层排除:`WHERE NOT datistemplate`);普通用户仅返回 `db_databases` 中归属自己的库。v0.8 起条目附每库专属账号凭据(面板记账,明文返回;历史库/无归属行 → 空串)。

```json
{
  "code": 0, "message": "success",
  "data": [
    { "name": "mydb", "sizeMB": 12.3, "encoding": "UTF8", "username": "mydb", "password": "Xk3fP9mQaZ2wB7cR" },
    { "name": "shop_1", "sizeMB": 0, "encoding": "UTF8", "username": "", "password": "" }
  ]
}
```

## 7. 建库

### POST /api/v1/db/pg/servers/:id/databases

所有登录用户(归属隔离在 service 层)。请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | string | 是 | `^[A-Za-z0-9_]+$`,1-64 字符;普通用户实际库名自动加 `<username>_` 前缀(专属角色名 = 实际库名) |
| password | string | 否 | 专属角色密码;空 = 服务端随机生成 16 位 `[A-Za-z0-9]`;非空须过密码白名单(可打印 ASCII,不含 `'` `"` `\`) |

v0.8 起建库自动创建**每库专属角色**并落归属行记账凭据(admin 建库也落行),按序执行:

1. `CREATE DATABASE "<实际库名>"`;
2. `CREATE ROLE "<实际库名>" LOGIN PASSWORD '<密码>'`(角色已存在 → 400 原样含服务端 stderr,并回滚删除刚建的库与角色);
3. `GRANT CONNECT, CREATE, TEMPORARY ON DATABASE "<实际库名>" TO "<实际库名>"`(write 档库级授权,见第 14 节);
4. 归属行写 Username/Password(实际库名超 63 字符 → 400 `库名过长,无法创建同名账号(≤63): <库名>`,建库前拦截,不触达服务器)。

响应 `data`(随机密码随响应返回,列表可再查):

```json
{ "code": 0, "message": "success", "data": { "name": "alice_shop_1", "username": "alice_shop_1", "password": "Xk3fP9mQaZ2wB7cR" } }
```

错误:400 库名白名单/长度不通过;400 `库名过长,无法创建同名账号(≤63)`;400 库已存在 / 角色已存在(服务端 stderr,如 `PostgreSQL 执行失败: psql: error: ERROR:  database "shop_1" already exists`)。

## 8. 删库

### DELETE /api/v1/db/pg/servers/:id/databases/:name

归属人/admin(普通用户仅限自己名下的库,否则 404,不触达服务器)。

**回收站(默认)**:`permanent` query 参数缺省 `false`,先 `pg_dump` 整库导出到回收站存储(`<DataDir>/trash/db/<key>/dump.sql`,不受导出接口 64MB 限制),再执行删除,并写入数据库回收站条目(快照库名/专属角色凭据/归属);dump 失败 → 整个请求失败,**库不动**。`permanent=1`(或 `true`)跳过回收站维持直删。回收站条目的恢复/彻底删除/清空见 [trash.md](trash.md)。

直删(v0.8 起连专属角色一并删除)按序执行:

1. `DROP DATABASE "<name>"`(失败 → 400,含服务端 stderr);
2. 归属行有专属角色 → `REVOKE ALL PRIVILEGES ON DATABASE "<name>" FROM "<角色>"`(尽力执行:库已删除时该语句必然报错,收权已由 DROP DATABASE 隐含完成,失败忽略)→ `DROP ROLE "<角色>"`;
3. 清理归属行。

角色删除失败时**库已删除、归属行仍清理**,返回 400 `数据库已删除,但专属账号删除失败: <服务端 stderr>`,前端据此提示。历史库(归属行无角色)仅执行第 1、3 步。响应 `data`: `{ "ok": true }`。

错误:404 `数据库不存在或无权访问`;400 库名不合法;400 库不存在或仍有活动连接(服务端 stderr,如 `ERROR:  database "mydb" is being accessed by other users`);400 dump 失败(入回收站模式,库不动,含服务端 stderr)。

审计:`pg.database.drop`(permanent 时 detail 注明「永久删除」)。

## 9. 库账号改密

### PUT /api/v1/db/pg/servers/:id/databases/:name/password

归属人/admin(与删库同口径,他人 404)。修改该库专属角色密码。请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| password | string | 是 | 可打印 ASCII,且不含 `'` `"` `\`(同建库密码白名单);空密码 400 |

执行:`ALTER ROLE "<角色>" PASSWORD '<新密码>'`,成功后更新归属行 Password(库列表立即反映新密码)。

响应 `data`:

```json
{ "ok": true, "message": "密码已更新" }
```

错误:400 密码白名单不通过;400 ALTER 执行失败(服务端 stderr);404 `该库没有面板创建的专属账号`(无归属行或历史库未建账号);404 `数据库不存在或无权访问`(他人库);404 服务器不存在。

审计:`pg.dbpassword.change`(targetName 为库名)。

## 10. 角色列表

### GET /api/v1/db/pg/servers/:id/roles

admin。`SELECT rolname, rolsuper, rolcanlogin FROM pg_roles WHERE rolname NOT LIKE 'pg\_%' ORDER BY rolname`(排除 `pg_` 前缀系统角色)。

```json
{
  "code": 0, "message": "success",
  "data": [
    { "username": "postgres", "superuser": true, "canLogin": true },
    { "username": "reader", "superuser": false, "canLogin": true }
  ]
}
```

## 11. 建角色

### POST /api/v1/db/pg/servers/:id/roles

admin。请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| username | string | 是 | `^[A-Za-z0-9_]+$` |
| password | string | 是 | 可打印 ASCII,不含 `'` `"` `\` |

执行 `CREATE ROLE "reader" LOGIN PASSWORD 'P@ss123'`。响应 `data`: `{ "ok": true }`。

错误:400 用户名/密码白名单不通过(密码类错误提示"请更换密码");400 已存在等(服务端 stderr,如 `ERROR:  role "reader" already exists`)。

## 12. 改角色密码

### PUT /api/v1/db/pg/servers/:id/roles/:username

admin。角色名在路径参数(URL 编码)。请求体 `{ "password": "NewPw2026" }`。

执行 `ALTER ROLE "reader" PASSWORD 'NewPw2026'`。响应 `data`: `{ "ok": true }`。错误同建角色;400 角色不存在(服务端 stderr)。

## 13. 删角色

### DELETE /api/v1/db/pg/servers/:id/roles/:username

admin。角色名在路径参数(URL 编码)。执行 `DROP ROLE "reader"`。响应 `data`: `{ "ok": true }`。

错误:400 角色名不合法;400 角色不存在或**仍有依赖对象**(psql 报错原样返回,如 `PostgreSQL 执行失败: psql: error: ERROR:  role "reader" cannot be dropped because some objects depend on it`)。

## 14. 授权

### POST /api/v1/db/pg/servers/:id/grants

admin。请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| username | string | 是 | `^[A-Za-z0-9_]+$` |
| database | string | 是 | 合法库名(库级授权,不支持 MySQL 模块的 `"*"` 全局写法) |
| privilege | string | 是 | `all` → ALL PRIVILEGES;`read` → CONNECT;`write` → CONNECT, CREATE, TEMPORARY(PostgreSQL 的 DATABASE 对象只接受库级权限,表级 SELECT 等不可用)|

执行(以 write 为例)`GRANT CONNECT, CREATE, TEMPORARY ON DATABASE "mydb" TO "reader"`(PostgreSQL 无 FLUSH,单次调用)。响应 `data`: `{ "ok": true }`。

错误:400 `privilege 只支持 all/read/write`;400 库名/角色名不合法;400 角色或库不存在(服务端 stderr)。

## 15. 撤销授权

### DELETE /api/v1/db/pg/servers/:id/grants

admin。请求体(DELETE 带 body):

```json
{ "username": "reader", "database": "mydb" }
```

执行 `REVOKE ALL PRIVILEGES ON DATABASE "mydb" FROM "reader"`。响应 `data`: `{ "ok": true }`。错误:400 标识符不合法 / 角色不存在(服务端 stderr)。

## 16. SQL 控制台

### POST /api/v1/db/pg/servers/:id/query

admin。请求体 `{ "sql": "SELECT id, name FROM users" }`。仅单条语句:去尾 `;` 后仍含 `;` → 400。

返回首行为列名,数据行最多 500 行,超出截断并标记 `truncated: true`;字段值已按 CSV 规则解析(字段内逗号/引号还原为原值)。非查询语句(如 DDL)返回空数组或仅含命令标签的一行。

```json
{
  "code": 0, "message": "success",
  "data": {
    "columns": ["id", "name"],
    "rows": [["1", "foo"], ["2", "bar"]],
    "truncated": false
  }
}
```

错误:400 `仅支持单条语句(检测到多个分号)` / `SQL 不能为空` / `PostgreSQL 执行失败: psql: error: ERROR:  syntax error at or near ...`;404 服务器不存在。

## 17. 本机数据库探测

### GET /api/v1/db/detect-local

所有登录用户(MySQL 模块文档第 18 节为完整契约)。TCP 探测本机 `127.0.0.1` 的 3306/5432/6379,单端口 500ms 超时:

```json
{ "code": 0, "message": "success", "data": { "mysql": false, "postgres": true, "redis": false } }
```

PostgreSQL 场景读 `postgres` 字段(5432 端口);探测通过后前端提示「接入」,走 `POST /api/v1/db/pg/servers`(`kind=local`)。

## 18. 连接信息

### GET /api/v1/db/pg/servers/:id/conn-info

admin。供前端「连接信息抽屉」展示;**含明文密码**,仅 admin 可见。字段直取 `db_servers` 行(`local` 的 `host` 恒 `127.0.0.1`);`dockerHost`/`externalHost` 仅 `kind=local` 时探测,其余类型(含 docker/remote)恒为 `null`(探测口径与 MySQL 模块第 19 节一致:docker0 首个 `inet` 地址 / `ip -4 route get 8.8.8.8` 的 `src`,单条命令 3s 超时,失败 → `null` 且不影响端点):

```json
{
  "code": 0, "message": "success",
  "data": {
    "kind": "local",
    "host": "127.0.0.1",
    "port": 5432,
    "username": "postgres",
    "password": "明文密码",
    "dockerHost": "172.17.0.1",
    "externalHost": "192.168.1.5"
  }
}
```

错误:404 `数据库服务器不存在`;400 非法 id。

## 19. 修改管理密码

### PUT /api/v1/db/pg/servers/:id/password

admin。修改该服务器管理角色(`username` 字段)的密码。请求体:

```json
{ "password": "NewPw2026" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| password | string | 是 | 可打印 ASCII,且不含 `'` `"` `\`(同建角色的密码白名单);空密码 400 |

执行(按序,**任一步失败返回 400/500,已执行的部分不回滚**):

1. `ALTER ROLE "postgres" PASSWORD 'NewPw2026'`(角色名双引号包裹;失败 → 400,含服务端 stderr);
2. 双写面板记录:`db_servers.Password` 与 `sys_apps.Password`(`app_id = postgresql` 且 `status=installed` 的安装记录;无记录时跳过)。

响应 `data`:

```json
{ "ok": true, "message": "密码已更新" }
```

错误:400 密码白名单不通过;400 ALTER 执行失败(服务端 stderr);404 服务器不存在;500 面板记录更新失败。

审计:`pg.password.change`(targetName 为服务器名)。

## 20. 表级管理(v0.8)

对指定库(**仅 public schema**)的表清单、表结构、分页数据浏览、行级增改删与 .sql 导出/导入。全部端点对所有登录用户开放,归属隔离在 service 层:普通用户要求 `db_databases` 存在 `(server_id, name)` 且归属本人(未命中 404 `数据库不存在或无权访问`);admin 直通。路径与 MySQL 模块同形,前缀换 `/db/pg/servers`:

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/db/pg/servers/:id/databases/:name/tables` | 表清单 `[]DbTableInfo` |
| POST | `/db/pg/servers/:id/databases/:name/tables` | 新建表,body `DbCreateTableRequest`(v0.8.1) |
| GET | `/db/pg/servers/:id/databases/:name/tables/:table` | 表结构 `DbTableStructure` |
| DELETE | `/db/pg/servers/:id/databases/:name/tables/:table` | 删除表(DROP TABLE,v0.8.1) |
| GET | `/db/pg/servers/:id/databases/:name/tables/:table/rows?page&pageSize&sort&order` | 分页数据 `DbRowsPage` |
| POST | `/db/pg/servers/:id/databases/:name/tables/:table/query` | 可视化条件查询(见 20.10) |
| POST | `/db/pg/servers/:id/databases/:name/tables/:table/truncate` | 清空表(v0.8.1) |
| POST | `/db/pg/servers/:id/databases/:name/rows` | 插入行,body `{"table":str,"values":{col:any}}` |
| PUT | `/db/pg/servers/:id/databases/:name/rows` | 更新行,body `{"table":str,"pk":{col:any},"values":{col:any}}` |
| DELETE | `/db/pg/servers/:id/databases/:name/rows` | 删除行,body `{"table":str,"pk":{col:any}}` |
| GET | `/db/pg/servers/:id/databases/:name/export?table=<可空>` | 导出 .sql 附件 |
| POST | `/db/pg/servers/:id/databases/:name/import` | 导入 .sql(multipart 字段 `file`) |

v0.8.3 起**全部写操作**(行级增/改/删、新建表、删除表、清空表)成功响应回传 `sql` 字段:实际执行的 SQL 语句原文,与传给 CLI 的字符串逐字一致,可用于前端回显与复制;导出/导入不回传。失败时无 `sql` 字段(仅错误响应)。

内部查询经 psql 定库执行(`-d <database>` 替换库级接口硬编码的 `postgres`,其余参数一致;密码仍经 env `PGPASSWORD` 注入)。载荷类型(`DbTableInfo`/`DbTableStructure`/`DbRowsPage`)与分页排序语义、标识符/值白名单、行写门禁与 MySQL 模块完全一致(见 [docs/api/database.md](database.md) 第 21 节;标识符引用为 PG 双引号包裹)。差异点:

- 表清单:`SELECT c.relname, c.reltuples::bigint, pg_total_relation_size(c.oid), obj_description(c.oid,'pg_class') FROM pg_class c JOIN pg_namespace n ... WHERE n.nspname='public' AND c.relkind='r' ORDER BY 1`;`reltuples < 0`(未分析)→ `rows: null`;`sizeKB = pg_total_relation_size/1024`;
- 表结构:列取 `information_schema.columns`(table_schema='public');主键 `table_constraints` JOIN `key_column_usage`(按 `ordinal_position`);索引 `pg_indexes`,`definition` 为 `indexdef` 原文,`unique` 按 `CREATE UNIQUE` 判定,`columns` 恒空数组;
- 数据浏览:`SELECT COUNT(*)` 单查 `total`;行查询 `SELECT to_json(x) FROM (SELECT * FROM public."t") x [ORDER BY ...] LIMIT n OFFSET m`,逐行 JSON 解析后按结构列序取值。

### 20.1 GET /db/pg/servers/:id/databases/:name/tables

```json
{
  "code": 0, "message": "success",
  "data": [
    { "name": "posts", "rows": 42, "sizeKB": 20, "comment": "文章表" },
    { "name": "logs", "rows": null, "sizeKB": 0, "comment": "" }
  ]
}
```

### 20.2 GET /db/pg/servers/:id/databases/:name/tables/:table

```json
{
  "code": 0, "message": "success",
  "data": {
    "columns": [
      { "name": "id", "type": "integer", "nullable": false, "key": "PRI", "default": null, "extra": "", "comment": "" },
      { "name": "title", "type": "character varying", "nullable": true, "key": "", "default": null, "extra": "", "comment": "" },
      { "name": "views", "type": "integer", "nullable": true, "key": "", "default": "0", "extra": "", "comment": "" }
    ],
    "indexes": [
      { "name": "posts_pkey", "unique": true, "columns": [], "definition": "CREATE UNIQUE INDEX posts_pkey ON public.posts USING btree (id)" },
      { "name": "idx_views", "unique": false, "columns": [], "definition": "CREATE INDEX idx_views ON public.posts USING btree (views)" }
    ],
    "primaryKey": ["id"]
  }
}
```

### 20.3 GET /db/pg/servers/:id/databases/:name/tables/:table/rows

```json
{
  "code": 0, "message": "success",
  "data": {
    "total": 3, "page": 1, "pageSize": 20,
    "columns": ["id", "title", "views"],
    "rows": [[1, "hello", 3.5], [2, "world", 42], [3, null, null]]
  }
}
```

### 20.4 POST / PUT / DELETE /db/pg/servers/:id/databases/:name/rows

POST 示例 `{ "table": "posts", "values": { "title": "a'b", "views": 1 } }` 拼装 `INSERT INTO public."posts" ("title", "views") VALUES ('a''b', 1)`;PUT/DELETE 示例 `{ "table": "posts", "pk": { "id": 3 }, "values": { "title": "x" } }` 拼装 `UPDATE public."posts" SET "title"='x' WHERE "id"=3`。成功响应均为 `{ "ok": true, "sql": <执行语句原文> }`(v0.8.3 起,`sql` 与实际执行语句逐字一致,可用于复制),如:

```json
{ "ok": true, "sql": "INSERT INTO public.\"posts\" (\"title\", \"views\") VALUES ('a''b', 1)" }
```

错误码同 MySQL 模块(执行失败文案为 `PostgreSQL 执行失败: ...`)。

### 20.5 GET /db/pg/servers/:id/databases/:name/export?table=<可空>

`pg_dump --no-owner --no-privileges -h <host> -p <port> -U <user> [-t public.<table>] <db>`(docker 接入为 `docker exec -i -e PGPASSWORD <容器> pg_dump ...`);密码经 env `PGPASSWORD` 注入,不进 argv;未安装 pg_dump → 500 提示安装。响应为附件下载(`Content-Type: application/sql`,`filename="<db>.sql"`,单表 `"<db>__<table>.sql"`);超 64MB → 500 `导出内容过大`。

### 20.6 POST /db/pg/servers/:id/databases/:name/import

multipart 字段 `file`,超 64MB → 400 `导入文件不能超过 64MB`;内容落临时文件(执行后删除),经 stdin 通道执行 `psql <连接参数> -d <db> -v ON_ERROR_STOP=1 -f -`。成功响应 `{ "ok": true, "message": "导入完成" }`。错误:400 文件超限/读取失败/PostgreSQL 执行失败;404 库不存在或无权访问。

### 20.7 POST /db/pg/servers/:id/databases/:name/tables(v0.8.1 新建表)

请求体 `DbCreateTableRequest`(结构与 MySQL 模块一致,见 [docs/api/database.md](database.md) 21.7)。差异点:

- 类型白名单(大小写不敏感,首尾空白忽略,含带空格的 `DOUBLE PRECISION`):`SMALLINT INTEGER BIGINT DECIMAL NUMERIC REAL DOUBLE PRECISION CHAR VARCHAR TEXT DATE TIME TIMESTAMP TIMESTAMPTZ BOOLEAN JSON JSONB BYTEA SERIAL BIGSERIAL`,不在集合 → 400 `不支持的字段类型:"x"`;
- 其余校验(标识符白名单/列名去重/列数 1..64/长度格式/默认值可打印 ASCII 且不含引号反斜杠分号/自增必须主键/注释 ≤500)与 MySQL 模块完全一致。

SQL 生成(仅 public schema;标识符双引号引用;`autoIncrement` 列渲染为 `SERIAL` —— 忽略其 `type`/`length`,PG SERIAL 即自增整数;注释经 `COMMENT ON` 语句输出,仅对非空注释,多条用 `; ` 连接,单次 `psql -c` 执行):

```sql
CREATE TABLE public."posts" ("id" SERIAL NOT NULL, "name" VARCHAR(10) NOT NULL DEFAULT 0, PRIMARY KEY ("id")); COMMENT ON TABLE public."posts" IS '文章表'; COMMENT ON COLUMN public."posts"."name" IS '名称'
```

成功响应(v0.8.3 起 `sql` 为上述多语句原文 —— 含 `; ` 连接与 `COMMENT ON` 的同一字符串,与实际执行语句逐字一致,可用于复制):

```json
{ "ok": true, "sql": "CREATE TABLE public.\"posts\" (\"id\" SERIAL NOT NULL, \"name\" VARCHAR(10) NOT NULL DEFAULT 0, PRIMARY KEY (\"id\")); COMMENT ON TABLE public.\"posts\" IS '文章表'; COMMENT ON COLUMN public.\"posts\".\"name\" IS '名称'" }
```

错误:400 校验/PostgreSQL 执行失败(含 stderr,如重复表名 `ERROR 42P07`);404 库不存在或无权访问。

### 20.8 DELETE /db/pg/servers/:id/databases/:name/tables/:table(v0.8.1 删除表)

执行 `DROP TABLE public."t"`(表名白名单校验)。成功响应 `{ "ok": true, "sql": "DROP TABLE public.\"t\"" }`(v0.8.3 起,`sql` 与实际执行语句逐字一致,可用于复制)。错误:400 标识符/PostgreSQL 执行失败(表不存在含 stderr,如 `ERROR 42P01`);404 库不存在或无权访问。

### 20.9 POST /db/pg/servers/:id/databases/:name/tables/:table/truncate(v0.8.1 清空表)

先 `SELECT COUNT(*)` 取行数(解析失败计 -1 表示未知),再 `TRUNCATE TABLE public."t"`。成功响应(v0.8.3 起 `sql` 为 TRUNCATE 语句原文,与实际执行语句逐字一致,可用于复制):

```json
{ "ok": true, "message": "已清空 7 行", "sql": "TRUNCATE TABLE public.\"posts\"" }
```

错误:400 标识符/PostgreSQL 执行失败(表不存在含 stderr);404 库不存在或无权访问。

### 20.10 POST /db/pg/servers/:id/databases/:name/tables/:table/query(条件查询)

可视化条件查询(phpMyAdmin 搜索式),语义与 MySQL 模块 21.10 / SQLite 模块 7.9 一致。执行两步:带同一 WHERE 的 `SELECT COUNT(*)` 单查 `total` + `SELECT to_json(x) FROM (SELECT * FROM public."t" [WHERE ...]) x [ORDER BY ...] LIMIT n OFFSET m` 分页数据查询,逐行 JSON 解析后按结构列序取值;`sql` 字段回显实际执行的**数据查询**语句(含 WHERE/ORDER BY/LIMIT/OFFSET,不含 COUNT 语句)。请求体字段、operator 白名单、空值跳过规则、分页归一(pageSize 负数 400 / 超限截 200)与 21.10 完全一致(标识符为 PG 双引号引用)。与 MySQL 的差异点:

- **比较族(eq/ne/gt/ge/lt/le)与 in**:同样渲染文本字面量(`'` 加倍转义);PG 未知字面量自动按列类型解析,非法值由服务端报错 → 400 含 stderr(符合本模块惯例);
- **like 族(like/contains/startsWith/endsWith)**:仅当列类型包含 `char` 或 `text` 子串(如 character varying / text)时直接 `LIKE`;否则(数值/布尔/日期列)渲染 `"c"::text LIKE '...'` 强转,避免 PG 报 operator 不存在;
- **排序**:无用户排序参数;表有主键 → 默认 `ORDER BY <主键> ASC`,无主键 → 无 ORDER BY(不用 rowid)。

请求示例:

```json
{
  "conditions": [
    { "column": "name", "operator": "contains", "value": "abc" },
    { "column": "age", "operator": "gt", "value": "18" }
  ],
  "page": 1,
  "pageSize": 20
}
```

响应 `data`(`sql` 为实际执行的数据查询语句,值内联渲染,供前端复制):

```json
{
  "code": 0, "message": "success",
  "data": {
    "sql": "SELECT to_json(x) FROM (SELECT * FROM public.\"users\" WHERE \"name\" LIKE '%abc%' AND \"age\" > '18') x ORDER BY \"id\" ASC LIMIT 20 OFFSET 0",
    "columns": ["id", "name", "age"],
    "total": 123,
    "page": 1,
    "pageSize": 20,
    "rows": [[1, "alice", 30]]
  }
}
```

错误:400 表名标识符不合法 / `列不在表内: "x"` / `不支持的操作符: "x"` / `in 条件按逗号拆分后为空` / pageSize 负数 / `不支持的值类型` / PostgreSQL 执行失败(含服务端 stderr,如表不存在或比较值无法按列类型解析);404 库不存在或无权访问;500 面板机未安装 psql 客户端(remote/local 接入)。审计记 `pg.table.view`。

审计:表/数据查看 `pg.table.view`;建表/删表/清空 `pg.table.create` / `pg.table.drop` / `pg.table.truncate`;行写 `pg.rows.insert` / `pg.rows.update` / `pg.rows.delete`;导出 `pg.export`;导入 `pg.import`(targetType=db)。

## 已知限制

- v0.8 起建库流程对实际库名(含普通用户 `<username>_` 前缀叠加后)做 63 字符上限拦截(专属角色名 = 实际库名);第 7 节的 `CREATE DATABASE` 流程之外,直接 `POST /db/pg/servers/:id/query` 手工建库不受此限制,标识符超 63 字节仍会被服务端静默截断。
- `/query` 的多语句拦截是朴素规则(去尾分号后仍含 `;` 即拒绝),包含分号字符串字面量的合法单句会被误拒;注释中的 `--` 语句同样会被当作正文传递。
- 授权为库级(`ON DATABASE`);PostgreSQL 中库内表级权限需库属主自行 `GRANT`,本模块不管理。专属角色拥有库级 CONNECT/CREATE/TEMPORARY,库内 schema/表为角色自建自属。
