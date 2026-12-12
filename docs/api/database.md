# MySQL 管理 API(/api/v1/db)

MySQL/MariaDB 服务器管理模块。三种接入方式:

- `docker`:面板机上的 Docker 容器,SQL 经 `docker exec -i <容器名> mysql ...` 执行;
- `remote`:远程主机,SQL 经宿主机 `mysql -h <host> -P <port> ...` 客户端执行(面板机未安装 mysql 客户端时返回 500 明确提示);
- `local`(v0.9):本机安装的 MySQL/MariaDB,命令构造等同 remote,仅 `host` 固定 `127.0.0.1`(见下方「本机接入」)。

**本机接入(v0.9)**:

- 软件商店(系统软件 `mysql` / `mariadb`)安装后,面板自动维护一条 `kind="local"` 的接入记录(名称 `本机 MySQL`,用户名 `root`,密码取安装记录密码),在各类型列表中排最前;每次打开服务器列表会按安装状态自动同步(名称/用户名/密码/端口归标准值,备注保留)。卸载或安装中状态不自动创建、也不改动已有记录。
- 手动安装在本机的 MySQL:前端先调 `GET /api/v1/db/detect-local` 探测 3306 端口,提示用户「接入」——填密码后走正常创建端点(`kind=local`)。

统一走 mysql 客户端 CLI,所有内部查询使用 `--batch -N` 输出 TSV(SQL 控制台带表头);单条命令 30s 超时;stderr 中的 `mysql: [Warning] Using a password ...` 警告行被过滤,其余错误内容拼入错误信息返回。

请求/响应遵循全局 envelope:成功 `{"code":0,"message":"success","data":<载荷>}`,失败 `{"code":<HTTP码>,"message":"<原因>","data":null}`。所有接口需 `Authorization: Bearer <jwt>`。

**多用户(v0.6)**:`GET /db/servers` 与库的查看/创建/删除对所有登录用户开放;服务器 CRUD、`POST /db/servers/:id/test`、`users`/`grants`/`query`、`conn-info`/`password`(连接信息与改密)为 admin-only(403)。普通用户:库列表仅返回归属自己的库(新表 `db_databases` 记录归属);建库实际库名自动加 `<username>_` 前缀,重名 → 400;仅可删除自己名下的库(否则 404)。

**每库专属账号(v0.8)**:建库自动创建与实际库名同名的专属账号(`'<库名>'@'localhost'`,授权 ALL PRIVILEGES;密码缺省随机生成 16 位 `[A-Za-z0-9]`,也可自定),凭据记入 `db_databases`(admin 建库也落归属行)并在建库响应与库列表返回;删库连账号一并删除;库账号改密走 `PUT .../databases/:name/password`(归属人/admin,与删库同口径)。存量历史库归属行 Username/Password 为空,不参与账号操作。

## 安全规则

| 对象 | 白名单 | 说明 |
|---|---|---|
| 库名 / 用户名 / 字符集 | `^[A-Za-z0-9_]+$` | 不合法 → 400 |
| host | `^[A-Za-z0-9._%]+$` | 支持 `%` 通配与 IP/域名 |
| SQL 字面量密码 | 可打印 ASCII,且不含 `'` `"` `\` | 否则 400,提示更换密码 |
| 标识符拼接 | 反引号包裹,内嵌 `` ` `` 翻倍 | 白名单通过后的双保险 |

SQL 控制台仅允许单条语句:去掉尾部 `;` 后正文仍含 `;`(含字符串字面量内的分号)→ 400 拒绝。

## 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | 参数校验失败 / 标识符或密码不合法 / 重名 / MySQL 命令执行失败(信息含服务端 stderr)/ 多语句 / 连接测试失败 |
| 401 | 未认证 |
| 404 | 服务器记录不存在 / 删除目标不存在或无权访问 / 该库没有面板创建的专属账号 |
| 500 | 面板数据库错误 / 面板机未安装 mysql 客户端(remote 接入) |

---

## 1. 服务器列表

### GET /api/v1/db/servers

所有登录用户。密码不回传(`password` 字段 `json:"-"`);返回前触发本机库自动同步(见「本机接入」),`kind=local` 的记录排最前。

```json
{
  "code": 0, "message": "success",
  "data": [
    {
      "id": 1,
      "name": "本机 MySQL",
      "kind": "docker",
      "host": "",
      "port": 0,
      "containerName": "mysql8",
      "username": "root",
      "remark": "面板内置",
      "createdAt": "2026-10-17T12:00:00+08:00",
      "updatedAt": "2026-10-17T12:00:00+08:00"
    }
  ]
}
```

## 2. 新增服务器

### POST /api/v1/db/servers

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | string | 是 | 唯一名称,重名 400 |
| kind | string | 是 | `docker` / `remote` / `local` |
| host | string | remote 必填 | 主机地址;`local` 忽略输入,服务端固定 `127.0.0.1` |
| port | int | 建议传 | 缺省/非法时服务端落 3306(remote 与 local 同) |
| containerName | string | docker 必填 | 容器名;`local` 忽略输入,存空 |
| username | string | 是 | MySQL 用户名 |
| password | string | 是 | MySQL 密码(local 接入时必填,与 docker/remote 一致) |
| remark | string | 否 | 备注 |

```json
{ "name": "本机自装库", "kind": "local", "username": "root", "password": "secret", "remark": "" }
```

响应 `data`(密码不回传):

```json
{ "code": 0, "message": "success", "data": { "server": { "id": 1, "name": "本机 MySQL", "kind": "local", "host": "127.0.0.1", "port": 3306, "containerName": "", "username": "root", "remark": "面板内置", "createdAt": "...", "updatedAt": "..." } } }
```

错误:400 `同名服务器已存在: xxx` / `docker 接入方式必须填写容器名` / `remote 接入方式必须填写主机地址` / `kind 必须为 docker、remote 或 local` / `密码不能为空`。

## 3. 更新服务器

### PUT /api/v1/db/servers/:id

请求体字段同新增;**password 为空字符串 = 保留旧密码**,其余字段全量覆盖。

```json
{ "name": "本机 MySQL", "kind": "docker", "containerName": "mysql8", "username": "root", "password": "", "remark": "改备注" }
```

响应 `data`:更新后的服务器对象(同新增响应中 `server` 的结构,不额外包一层)。

错误:400 重名/校验失败;404 `数据库服务器不存在`。

## 4. 删除服务器

### DELETE /api/v1/db/servers/:id

仅删除面板记录,不动真实服务器。响应 `data`: `{ "ok": true }`。错误:404 记录不存在。

## 5. 测试连接

### POST /api/v1/db/servers/:id/test

执行 `SELECT VERSION()` 验证连通。

```json
{ "code": 0, "message": "success", "data": { "ok": true, "version": "8.0.36" } }
```

失败 → 400 带原因(如 `MySQL 执行失败: ERROR 1045 (28000): Access denied for user 'root'@'localhost' (using password: YES)`);remote 接入且面板机无 mysql 客户端 → 500 `面板服务器未安装 mysql 客户端...`。

## 6. 库列表

### GET /api/v1/db/servers/:id/databases

来自 `information_schema`(SCHEMATA 汇总 TABLES 大小),滤除 `information_schema` / `performance_schema` / `mysql` / `sys`。v0.8 起条目附每库专属账号凭据(面板记账,明文返回;历史库/无归属行 → 空串);普通用户仅返回归属自己的库(口径不变)。

```json
{
  "code": 0, "message": "success",
  "data": [
    { "name": "mydb", "sizeMB": 12.3, "charset": "utf8mb4", "username": "mydb", "password": "Xk3fP9mQaZ2wB7cR" },
    { "name": "shop_1", "sizeMB": 0, "charset": "utf8mb4", "username": "", "password": "" }
  ]
}
```

## 7. 建库

### POST /api/v1/db/servers/:id/databases

所有登录用户(归属隔离在 service 层)。请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | string | 是 | `^[A-Za-z0-9_]+$`;普通用户实际库名自动加 `<username>_` 前缀(专属账号名 = 实际库名) |
| charset | string | 否 | 缺省 `utf8mb4` |
| password | string | 否 | 专属账号密码;空 = 服务端随机生成 16 位 `[A-Za-z0-9]`;非空须过密码白名单(可打印 ASCII,不含 `'` `"` `\`) |

v0.8 起建库自动创建**每库专属账号**并落归属行记账凭据(admin 建库也落行),按序执行:

1. ``CREATE DATABASE `<实际库名>` CHARACTER SET <charset>``;
2. ``CREATE USER `<实际库名>`@`localhost` IDENTIFIED BY '<密码>'``(账号已存在 → 400 原样含服务端 stderr,并回滚删除刚建的库与账号);
3. ``GRANT ALL PRIVILEGES ON `<实际库名>`.* TO `<实际库名>`@`localhost` ``;
4. `FLUSH PRIVILEGES`;
5. 归属行写 Username/Password(实际库名超 32 字符 → 400 `库名过长,无法创建同名账号(≤32): <库名>`,建库前拦截,不触达服务器)。

响应 `data`(随机密码随响应返回,列表可再查):

```json
{ "code": 0, "message": "success", "data": { "name": "alice_shop_1", "username": "alice_shop_1", "password": "Xk3fP9mQaZ2wB7cR" } }
```

错误:400 库名/字符集/密码白名单不通过;400 `库名过长,无法创建同名账号(≤32)`;400 库已存在 / 账号已存在(服务端 stderr,如 `MySQL 执行失败: ERROR 1007 (HY000): Can't create database 'shop_1'; database exists`、`ERROR 1396 ... Operation CREATE USER failed`)。

## 8. 删库

### DELETE /api/v1/db/servers/:id/databases/:name

归属人/admin(普通用户仅限自己名下的库,否则 404,不触达服务器)。

**回收站(默认)**:`permanent` query 参数缺省 `false`,先 `mysqldump` 整库导出到回收站存储(`<DataDir>/trash/db/<key>/dump.sql`,不受导出接口 64MB 限制),再执行删除,并写入数据库回收站条目(快照库名/专属账号凭据/归属);dump 失败 → 整个请求失败,**库不动**。`permanent=1`(或 `true`)跳过回收站维持直删。回收站条目的恢复/彻底删除/清空见 [trash.md](trash.md)。

直删(v0.8 起连专属账号一并删除)按序执行:

1. ``DROP DATABASE `<name>` ``(失败 → 400,含服务端 stderr);
2. 归属行有专属账号 → ``DROP USER `<账号>`@`localhost` ``(DROP USER 隐含收回其全部授权);
3. 清理归属行。

账号删除失败时**库已删除、归属行仍清理**,返回 400 `数据库已删除,但专属账号删除失败: <服务端 stderr>`,前端据此提示。历史库(归属行无账号)仅执行第 1、3 步。响应 `data`: `{ "ok": true }`。

错误:404 `数据库不存在或无权访问`;400 库名不合法;400 库不存在(服务端 stderr);400 dump 失败(入回收站模式,库不动,含服务端 stderr)。

审计:`db.database.drop`(permanent 时 detail 注明「永久删除」)。

## 9. 库账号改密

### PUT /api/v1/db/servers/:id/databases/:name/password

归属人/admin(与删库同口径,他人 404)。修改该库专属账号密码。请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| password | string | 是 | 可打印 ASCII,且不含 `'` `"` `\`(同建库密码白名单);空密码 400 |

执行(按序):``ALTER USER `<账号>`@`localhost` IDENTIFIED BY '<新密码>'`` → `FLUSH PRIVILEGES`,成功后更新归属行 Password(库列表立即反映新密码)。

响应 `data`:

```json
{ "ok": true, "message": "密码已更新" }
```

错误:400 密码白名单不通过;400 ALTER 执行失败(服务端 stderr);404 `该库没有面板创建的专属账号`(无归属行或历史库未建账号);404 `数据库不存在或无权访问`(他人库);404 服务器不存在。

审计:`db.dbpassword.change`(targetName 为库名)。

## 10. 用户列表

### GET /api/v1/db/servers/:id/users

`SELECT User, Host FROM mysql.user ORDER BY User, Host`。

```json
{ "code": 0, "message": "success", "data": [ { "username": "reader", "host": "%" }, { "username": "root", "host": "localhost" } ] }
```

## 11. 建用户

### POST /api/v1/db/servers/:id/users

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| username | string | 是 | `^[A-Za-z0-9_]+$` |
| password | string | 是 | 可打印 ASCII,不含 `'` `"` `\` |
| host | string | 否 | 缺省 `%` |

执行 ``CREATE USER `reader`@`%` IDENTIFIED BY 'P@ss123'``。响应 `data`: `{ "ok": true }`。

错误:400 用户名/host/密码白名单不通过(密码类错误提示"请更换密码");400 已存在等(服务端 stderr)。

## 12. 改用户密码

### PUT /api/v1/db/servers/:id/users

请求体同建用户 `{ "username": "reader", "host": "%", "password": "NewPw2026" }`。

执行 ``ALTER USER `reader`@`%` IDENTIFIED BY 'NewPw2026'``。响应 `data`: `{ "ok": true }`。错误同上。

## 13. 删用户

### DELETE /api/v1/db/servers/:id/users?username=reader&host=%25

host 缺省 `%`;查询参数需 URL 编码。

执行 ``DROP USER `reader`@`%` ``。响应 `data`: `{ "ok": true }`。错误:400 标识符不合法;400 用户不存在(服务端 stderr)。

## 14. 查看授权

### GET /api/v1/db/servers/:id/grants?username=reader&host=%25

执行 ``SHOW GRANTS FOR `reader`@`%` ``。每条授权返回原文与提取出的库(`` `db`.* `` → 库名;`*.*` → `"*"`;表级授权解析不出 → `""`)。

```json
{
  "code": 0, "message": "success",
  "data": [
    { "raw": "GRANT USAGE ON *.* TO `reader`@`%`", "database": "*" },
    { "raw": "GRANT SELECT ON `mydb`.* TO `reader`@`%`", "database": "mydb" }
  ]
}
```

## 15. 授权

### POST /api/v1/db/servers/:id/grants

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| username | string | 是 | `^[A-Za-z0-9_]+$` |
| host | string | 否 | 缺省 `%` |
| database | string | 是 | 合法库名,或 `"*"` 表示全局(`*.*`) |
| privilege | string | 是 | `all` → ALL PRIVILEGES;`read` → SELECT;`write` → SELECT,INSERT,UPDATE,DELETE |

执行(以 write 为例)``GRANT SELECT,INSERT,UPDATE,DELETE ON `mydb`.* TO `reader`@`%` `` 并紧跟 `FLUSH PRIVILEGES`(两次调用)。响应 `data`: `{ "ok": true }`。

错误:400 `privilege 只支持 all/read/write`;400 库名不合法;400 目标用户不存在(服务端 stderr)。

## 16. 撤销授权

### DELETE /api/v1/db/servers/:id/grants

请求体(DELETE 带 body):`{ "username": "reader", "host": "%", "database": "mydb" }`。

执行 ``REVOKE ALL PRIVILEGES ON `mydb`.* FROM `reader`@`%` `` 并紧跟 `FLUSH PRIVILEGES`。响应 `data`: `{ "ok": true }`。

## 17. SQL 控制台

### POST /api/v1/db/servers/:id/query

请求体 `{ "sql": "SELECT id, name FROM users" }`。仅单条语句:去尾 `;` 后仍含 `;` → 400。

返回首行为列名,数据行最多 500 行,超出截断并标记 `truncated: true`;字段值已按 `--batch` 规则反转义(`\\`→`\`、`\t`→TAB、`\n`→换行;`NULL` 字面量原样)。非查询语句返回空数组。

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

错误:400 `仅支持单条语句(检测到多个分号)` / `SQL 不能为空` / `MySQL 执行失败: ERROR 1064 ...`;404 服务器不存在。

## 18. 本机数据库探测

### GET /api/v1/db/detect-local

所有登录用户。TCP 探测本机(`127.0.0.1`)数据库默认端口:MySQL 3306 / PostgreSQL 5432 / Redis 6379,单端口 500ms 超时,连接拒绝/超时均视为未监听(`false`)。用于前端提示用户「接入」手动安装在本机的数据库(接入仍走正常创建端点,`kind=local`)。

```json
{ "code": 0, "message": "success", "data": { "mysql": true, "postgres": false, "redis": false } }
```

无额外参数与错误码(未认证 401 除外);探测只看端口可连性,不代表密码/账号可用。

## 19. 连接信息

### GET /api/v1/db/servers/:id/conn-info

admin。供前端「连接信息抽屉」展示;**含明文密码**,仅 admin 可见。字段直取 `db_servers` 行(`local` 的 `host` 恒 `127.0.0.1`);`dockerHost`/`externalHost` 仅 `kind=local` 时探测,其余类型(含 docker/remote)恒为 `null`:

- `dockerHost`:执行 `ip -4 addr show docker0` 解析首个 `inet` IPv4 地址(容器内访问宿主机数据库的入口);命令不存在/docker0 不存在/解析失败 → `null`;
- `externalHost`:执行 `ip -4 route get 8.8.8.8` 解析 `src X.X.X.X`(本机出口地址);失败 → `null`。

探测单条命令 3s 超时,失败不影响端点(仍 200,对应字段 `null`)。

```json
{
  "code": 0, "message": "success",
  "data": {
    "kind": "local",
    "host": "127.0.0.1",
    "port": 3306,
    "username": "root",
    "password": "明文密码",
    "dockerHost": "172.17.0.1",
    "externalHost": "192.168.1.5"
  }
}
```

docker/remote 接入时:`"host"`/`"port"`/`"username"` 取行内值(docker 接入 `port` 可能为 0、`username` 为配置值),`"dockerHost": null, "externalHost": null`。

错误:404 `数据库服务器不存在`;400 非法 id。

## 20. 修改管理密码

### PUT /api/v1/db/servers/:id/password

admin。修改该服务器管理账号(`username` 字段)的密码。请求体:

```json
{ "password": "NewPw2026" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| password | string | 是 | 可打印 ASCII,且不含 `'` `"` `\`(同建用户的密码白名单);空密码 400 |

执行(按序,**任一步失败返回 400/500,已执行的部分不回滚**):

1. ``ALTER USER `root`@`localhost` IDENTIFIED BY 'NewPw2026'``(失败 → 400,含服务端 stderr);
2. ``ALTER USER `root`@`%` IDENTIFIED BY 'NewPw2026'``(失败**仅忽略**,兼容仅存在 localhost 账号的安装);
3. 双写面板记录:`db_servers.Password` 与 `sys_apps.Password`(`app_id IN (mysql, mariadb)` 且 `status=installed` 的安装记录;无记录时跳过)。

响应 `data`:

```json
{ "ok": true, "message": "密码已更新" }
```

错误:400 密码白名单不通过;400 ALTER 执行失败(服务端 stderr);404 服务器不存在;500 面板记录更新失败。改密成功后旧密码立即失效,后续面板操作使用新密码。

审计:`db.password.change`(targetName 为服务器名)。

## 21. 表级管理(v0.8)

对指定库的表清单、表结构、分页数据浏览、行级增改删与 .sql 导出/导入。**全部端点对所有登录用户开放,归属隔离在 service 层**:普通用户要求 `db_databases` 存在 `(server_id, name)` 且归属本人(未命中 404 `数据库不存在或无权访问`,与删库同口径);admin 直通(可管任意库)。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/db/servers/:id/databases/:name/tables` | 表清单 `[]DbTableInfo` |
| POST | `/db/servers/:id/databases/:name/tables` | 新建表,body `DbCreateTableRequest`(v0.8.1) |
| GET | `/db/servers/:id/databases/:name/tables/:table` | 表结构 `DbTableStructure` |
| DELETE | `/db/servers/:id/databases/:name/tables/:table` | 删除表(DROP TABLE,v0.8.1) |
| GET | `/db/servers/:id/databases/:name/tables/:table/rows?page&pageSize&sort&order` | 分页数据 `DbRowsPage` |
| POST | `/db/servers/:id/databases/:name/tables/:table/query` | 可视化条件查询(见 21.10) |
| POST | `/db/servers/:id/databases/:name/tables/:table/truncate` | 清空表(v0.8.1) |
| POST | `/db/servers/:id/databases/:name/rows` | 插入行,body `{"table":str,"values":{col:any}}` |
| PUT | `/db/servers/:id/databases/:name/rows` | 更新行,body `{"table":str,"pk":{col:any},"values":{col:any}}` |
| DELETE | `/db/servers/:id/databases/:name/rows` | 删除行,body `{"table":str,"pk":{col:any}}` |
| GET | `/db/servers/:id/databases/:name/export?table=<可空>` | 导出 .sql 附件 |
| POST | `/db/servers/:id/databases/:name/import` | 导入 .sql(multipart 字段 `file`) |

v0.8.3 起**全部写操作**(行级增/改/删、新建表、删除表、清空表)成功响应回传 `sql` 字段:实际执行的 SQL 语句原文,与传给 CLI 的字符串逐字一致,可用于前端回显与复制;导出/导入不回传。失败时无 `sql` 字段(仅错误响应)。

安全规则(违规一律 400,且不触达 CLI):

- 库名/表名/`values`/`pk` 的列键/`sort` 全部须匹配 `^[A-Za-z0-9_]+$`,违规 400 `标识符仅支持字母、数字与下划线`;
- 值仅支持 string / number / boolean / null(JSON 数字按 float64 处理,整数值渲染 `1` 而非 `1.0`;字符串单引号加倍为 `''`,标准 SQL);其他类型 400 `不支持的值类型`;
- 全部 SQL 由服务端拼装(标识符反引号包裹),任何接口不接受用户原始 SQL 片段;
- 行写门禁:update/delete 的 `pk` 键集合必须与该表实际主键集合**完全一致**(先查结构);表无主键 → 400 `该表没有主键,无法定位行`;insert/update 的 `values` 为空 → 400 `values 不能为空`。

分页与排序(`rows` 端点查询参数):

- `page` 缺省 1(小于 1 归一为 1);`pageSize` 缺省 20,非整数或超出 1..200 → 400 `pageSize 须为 1-200 之间的整数`;
- `sort`/`order` 必须成对出现(只传一个 → 400 `sort 与 order 必须同时提供`),`order` 仅 `asc`/`desc`(大小写不敏感,非法值 400 `order 仅支持 asc 或 desc`);`sort` 须命中表结构列(否则 400 `排序字段不在表结构中: "x"`);
- 未指定排序且表有主键 → 默认 `ORDER BY <主键> ASC`;无主键 → 无 ORDER BY。

### 21.1 GET /db/servers/:id/databases/:name/tables

执行 `SELECT TABLE_NAME, TABLE_ROWS, ROUND((DATA_LENGTH+INDEX_LENGTH)/1024,1), TABLE_COMMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA='<db>' AND TABLE_TYPE='BASE TABLE' ORDER BY TABLE_NAME`。`rows` 为 MySQL 统计近似值,`sizeKB` 保留 1 位小数;统计未知时对应字段为 `null`。

```json
{
  "code": 0, "message": "success",
  "data": [
    { "name": "posts", "rows": 42, "sizeKB": 12.5, "comment": "文章表" },
    { "name": "users", "rows": null, "sizeKB": null, "comment": "" }
  ]
}
```

### 21.2 GET /db/servers/:id/databases/:name/tables/:table

列信息取 `information_schema.COLUMNS`(按 `ORDINAL_POSITION`),主键列 `key="PRI"` 并汇入 `primaryKey`;`default` 为 SQL 文本,无默认 → `null`(空串默认为 `""`)。索引取 `information_schema.STATISTICS`(`NON_UNIQUE=0` → `unique=true`,列按 `SEQ_IN_INDEX` 排序;`definition` 恒空串)。内部查询经 `-D <db>` 定库执行。

```json
{
  "code": 0, "message": "success",
  "data": {
    "columns": [
      { "name": "id", "type": "int unsigned", "nullable": false, "key": "PRI", "default": null, "extra": "auto_increment", "comment": "" },
      { "name": "title", "type": "varchar(200)", "nullable": true, "key": "", "default": null, "extra": "", "comment": "标题" },
      { "name": "views", "type": "int", "nullable": true, "key": "", "default": "0", "extra": "", "comment": "" }
    ],
    "indexes": [
      { "name": "PRIMARY", "unique": true, "columns": ["id"], "definition": "" },
      { "name": "idx_views", "unique": false, "columns": ["views"], "definition": "" }
    ],
    "primaryKey": ["id"]
  }
}
```

### 21.3 GET /db/servers/:id/databases/:name/tables/:table/rows

先查结构(列序/主键/排序白名单),`SELECT COUNT(*)` 单查 `total`,行查询 `SELECT JSON_ARRAY(\`c1\`,...) FROM \`db\`.\`t\` [ORDER BY ...] LIMIT n OFFSET m`,逐行 JSON 解析。**要求 MySQL ≥ 5.7 / MariaDB ≥ 10.2(JSON_ARRAY)**。`rows` 元素仅 string / number / boolean / null。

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

### 21.4 POST / PUT / DELETE /db/servers/:id/databases/:name/rows

POST 请求体示例(列键确定性排序后拼装):

```json
{ "table": "posts", "values": { "title": "a'b", "views": 1, "draft": true } }
```

拼装 ``INSERT INTO `blog`.`posts` (`draft`, `title`, `views`) VALUES (TRUE, 'a''b', 1)``。PUT/DELETE 请求体示例:

```json
{ "table": "posts", "pk": { "id": 3 }, "values": { "title": "x", "deleted": true } }
```

拼装 ``UPDATE `blog`.`posts` SET `deleted`=TRUE, `title`='x' WHERE `id`=3``;DELETE 只需 `table`+`pk`。成功响应均为 `{ "ok": true, "sql": <执行语句原文> }`(v0.8.3 起,`sql` 与实际执行语句逐字一致,可用于复制),如:

```json
{ "ok": true, "sql": "INSERT INTO `blog`.`posts` (`draft`, `title`, `views`) VALUES (TRUE, 'a''b', 1)" }
```

错误:400 标识符/值类型/门禁;404 库不存在或无权访问;400 MySQL 执行失败(含服务端 stderr,如列不存在)。

### 21.5 GET /db/servers/:id/databases/:name/export?table=<可空>

`mysqldump --single-transaction --default-character-set=utf8mb4 -h <host> -P <port> -u <user> <db> [<table>]`(docker 接入为 `docker exec -i -e MYSQL_PWD <容器> mysqldump ...`)。**密码经环境变量 `MYSQL_PWD` 注入,不进 argv**;remote/local 面板机未安装 mysqldump → 500 提示安装。响应为附件下载:`Content-Type: application/sql`,`Content-Disposition: attachment; filename="<db>.sql"`(单表 `"<db>__<table>.sql"`);导出内容超 64MB → 500 `导出内容过大`。

### 21.6 POST /db/servers/:id/databases/:name/import

multipart 字段名 `file`,上传 .sql 文件;超 64MB → 400 `导入文件不能超过 64MB`。内容落临时文件(执行后立即删除),经 stdin 通道执行 `mysql <连接参数> -D <db>`(密码经 `MYSQL_PWD` env 注入)。成功响应:

```json
{ "ok": true, "message": "导入完成" }
```

错误:400 文件超限/读取失败/MySQL 执行失败(含服务端 stderr);404 库不存在或无权访问。

### 21.7 POST /db/servers/:id/databases/:name/tables(v0.8.1 新建表)

请求体 `DbCreateTableRequest`:

```json
{
  "name": "posts",
  "comment": "文章表",
  "columns": [
    { "name": "id", "type": "bigint", "length": "", "nullable": false, "primaryKey": true, "autoIncrement": true, "default": null, "comment": "" },
    { "name": "title", "type": "varchar", "length": "200", "nullable": true, "primaryKey": false, "autoIncrement": false, "default": "abc", "comment": "标题" },
    { "name": "score", "type": "decimal", "length": "10,2", "nullable": false, "primaryKey": false, "autoIncrement": false, "default": null, "comment": "" }
  ]
}
```

字段语义:`name`/`columns` 必填;`length` 为 `""` / `"10"` / `"10,2"`;`default` 为 `null` 表示无默认,否则为 SQL 文本(如 `CURRENT_TIMESTAMP`),渲染时原样注入 `DEFAULT` 后(不加引号);`comment` 为注释。

校验规则(违规一律 400,且不触达 CLI):

- 表名/列名须匹配 `^[A-Za-z0-9_]+$`;列名不得重复 `字段名重复:"x"`;列数 1..64(空 → `至少需要 1 个字段`,超 64 → `字段数不能超过 64`);
- 类型白名单(大小写不敏感,首尾空白忽略):`TINYINT SMALLINT INT BIGINT DECIMAL FLOAT DOUBLE CHAR VARCHAR TEXT DATE DATETIME TIMESTAMP TIME BLOB JSON BOOLEAN`,不在集合 → 400 `不支持的字段类型:"x"`;
- `length` 须为空或匹配 `^\d{1,4}(,\d{1,4})?$`,违规 400 `长度格式应为 20 或 10,2`;
- `default` 非 null 时仅支持可打印 ASCII,且不含单引号/双引号/反斜杠/分号,违规 400 `默认值仅支持可打印 ASCII,不能包含引号、反斜杠与分号`;
- `autoIncrement` 的列必须同时 `primaryKey=true`,否则 400 `自增字段必须同时是主键`;
- 表/列注释 ≤500 字符(超长 400 `注释不能超过 500 字符`),渲染时 `'` 加倍为 `''`。

服务端拼装单条语句执行(标识符反引号引用;`AUTO_INCREMENT` 置于 `DEFAULT` 之后;有主键列才输出 `PRIMARY KEY`(按列定义顺序);表注释为空则省略末尾 `COMMENT='...'`):

```sql
CREATE TABLE `blog`.`posts` (`id` BIGINT NOT NULL AUTO_INCREMENT, `title` VARCHAR(200) NULL DEFAULT abc COMMENT '标题', `score` DECIMAL(10,2) NOT NULL, PRIMARY KEY (`id`)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='文章表'
```

成功响应(v0.8.3 起 `sql` 为上述语句原文,与实际执行语句逐字一致,可用于复制):

```json
{ "ok": true, "sql": "CREATE TABLE `blog`.`posts` (`id` BIGINT NOT NULL AUTO_INCREMENT, `title` VARCHAR(200) NULL DEFAULT abc COMMENT '标题', `score` DECIMAL(10,2) NOT NULL, PRIMARY KEY (`id`)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='文章表'" }
```

错误:400 校验/MySQL 执行失败(含 stderr,如重复表名 `ERROR 1050`);404 库不存在或无权访问。

### 21.8 DELETE /db/servers/:id/databases/:name/tables/:table(v0.8.1 删除表)

执行 `DROP TABLE \`db\`.\`t\``(表名白名单校验同上)。成功响应 `{ "ok": true, "sql": "DROP TABLE \`db\`.\`t\`" }`(v0.8.3 起,`sql` 与实际执行语句逐字一致,可用于复制)。错误:400 标识符/MySQL 执行失败(表不存在含 stderr,如 `ERROR 1051`);404 库不存在或无权访问。

### 21.9 POST /db/servers/:id/databases/:name/tables/:table/truncate(v0.8.1 清空表)

先 `SELECT COUNT(*)` 取行数(解析失败计 -1 表示未知),再 `TRUNCATE TABLE \`db\`.\`t\``。成功响应(v0.8.3 起 `sql` 为 TRUNCATE 语句原文,与实际执行语句逐字一致,可用于复制):

```json
{ "ok": true, "message": "已清空 7 行", "sql": "TRUNCATE TABLE `blog`.`posts`" }
```

错误:400 标识符/MySQL 执行失败(表不存在含 stderr);404 库不存在或无权访问。

### 21.10 POST /db/servers/:id/databases/:name/tables/:table/query(条件查询)

可视化条件查询(phpMyAdmin 搜索式:按列选操作符填值 → 出结果 + 可复制 SQL),语义与 SQLite 模块 7.9 完全一致。执行两步:带同一 WHERE 的 `SELECT COUNT(*)` 单查 `total` + `SELECT JSON_ARRAY(\`c1\`,...) FROM \`db\`.\`t\` [WHERE ...] [ORDER BY ...] LIMIT n OFFSET m` 分页数据查询(要求 MySQL ≥ 5.7 / MariaDB ≥ 10.2,与 21.3 相同);`columns` 取表结构列序,`rows` 逐行 JSON 解析。**值全部渲染为文本字面量(单引号加倍),比较由 MySQL 隐式类型转换兜底**;`sql` 字段回显实际执行的**数据查询**语句(含 WHERE/ORDER BY/LIMIT/OFFSET,不含 COUNT 语句)。

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| conditions | array | 否 | 条件列表,条件间恒 AND;column 重复合法(各生成一段 AND) |
| conditions[].column | string | 是 | 必须命中表结构列白名单(information_schema.COLUMNS),不在表内 → 400(防注入) |
| conditions[].operator | string | 是 | 枚举见下表,白名单外 → 400 |
| conditions[].value | any | 否 | 一律按文本字面量处理(数字/布尔先转文本);`'` 转义为 `''` 后内联 |
| page | int | 否 | 从 1 起,缺省或小于 1 归一为 1 |
| pageSize | int | 否 | 缺省 20;负数 → 400 `pageSize 须为正整数`;上限 200,超限截为 200(0 视为缺省) |

operator 语义(value 均为转义后的文本;标识符反引号引用):

| operator | WHERE 片段 | 说明 |
|---|---|---|
| eq / ne / gt / ge / lt / le | `` `c` = '<v>' `` / `<>` / `>` / `>=` / `<` / `<=` | 右侧为字符串字面量,MySQL 隐式类型转换兜底 |
| like | `` `c` LIKE '<v>' `` | 用户自含 % 通配符,原样保留 |
| contains / startsWith / endsWith | `` `c` LIKE '%<v>%' `` / `` `c` LIKE '<v>%' `` / `` `c` LIKE '%<v>' `` | |
| in | `` `c` IN ('a', 'b') `` | value 按英文逗号拆分(trim、去空项);值非空但拆分后全为空项(如 `",,,"`)→ 400 |
| null / notNull | `` `c` IS NULL `` / `` `c` IS NOT NULL `` | 忽略 value |

- 空值规则:value 为空(仅空白也算空)且 operator 不是 `null`/`notNull` → 该条件跳过;全部被跳过 = 无 WHERE 全表查询。
- 排序:无用户排序参数;表有主键 → 默认 `ORDER BY <主键> ASC`,无主键 → 无 ORDER BY(**不用 rowid**,那是 SQLite 特有)。
- 安全:列名白名单 + 操作符白名单 + 值单引号加倍转义,用户输入不直接拼接。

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
    "sql": "SELECT JSON_ARRAY(`id`, `name`, `age`) FROM `shop`.`users` WHERE `name` LIKE '%abc%' AND `age` > '18' ORDER BY `id` ASC LIMIT 20 OFFSET 0",
    "columns": ["id", "name", "age"],
    "total": 123,
    "page": 1,
    "pageSize": 20,
    "rows": [[1, "alice", 30]]
  }
}
```

错误:400 表名标识符不合法 / `列不在表内: "x"` / `不支持的操作符: "x"` / `in 条件按逗号拆分后为空` / pageSize 负数 / `不支持的值类型` / MySQL 执行失败(含服务端 stderr,如表不存在);404 库不存在或无权访问;500 面板机未安装 mysql 客户端(remote/local 接入)。审计记 `db.table.view`。

审计:表/数据查看 `db.table.view`;建表/删表/清空 `db.table.create` / `db.table.drop` / `db.table.truncate`;行写 `db.rows.insert` / `db.rows.update` / `db.rows.delete`;导出 `db.export`;导入 `db.import`(targetType=db,targetName 为 `<库>` 或 `<库>.<表>`)。

## 已知限制

- MySQL 密码通过 mysql 客户端命令行参数传递(argv),面板同机的其他本地用户可经 `ps` 观测到;生产环境建议面板独占主机或以容器方式接入。每库专属账号的建号/改密 SQL(含密码字面量)同样走 argv,观测口径相同。
- `/query` 的多语句拦截是朴素规则(去尾分号后仍含 `;` 即拒绝),包含分号字符串字面量的合法单句会被误拒。
