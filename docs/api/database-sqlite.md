# SQLite 文件库管理 API(/api/v1/db/sqlite)

SQLite 文件库管理模块(v0.8)。**文件存放于 `<DataDir>/sqlite/<name>.db`**,统一经宿主机 `sqlite3` CLI 执行(不引入 Go SQLite 驱动管理用户库)。

执行规则:

- 内部查询与控制台输出用 `sqlite3 -csv`,按 RFC 4180 解析(字段含逗号/引号/换行时双引号包裹、内嵌引号翻倍,行尾 `\r\n`);NULL 输出为空字符串;
- 单条命令 30s 超时;stderr 非空或命令失败 → 400 `SQLite 执行失败: <stderr 首行>`;超时 → 400 `SQLite 执行超时(30s)`;
- 宿主机未安装 sqlite3 → 500 `面板服务器未安装 sqlite3,请先在「系统软件商店」安装 SQLite3 或执行 apt-get install sqlite3 / dnf install sqlite`;
- 表清单查询依赖表值函数 `pragma_table_info`,需 sqlite3 ≥ 3.16(2017 年起各主流发行版均满足;更旧版本会返回 400 带服务端 stderr)。

请求/响应遵循全局 envelope:成功 `{"code":0,"message":"success","data":<载荷>}`,失败 `{"code":<HTTP码>,"message":"<原因>","data":null}`。所有接口需 `Authorization: Bearer <jwt>`。

**权限与归属**:所有端点对所有登录用户开放;admin 可见/操作全部文件库,普通用户仅自己创建的(他人资源与不存在同文案,一律 404,不泄露存在性)。写操作记审计:`sqlite.file.create` / `sqlite.file.delete` / `sqlite.file.query` / `sqlite.file.vacuum`。

## 安全规则

| 对象 | 白名单 | 说明 |
|---|---|---|
| 文件库名 name | `^[A-Za-z0-9_]+$`,1-64 字符 | 不合法 → 400;文件路径由 name 推导(`<DataDir>/sqlite/<name>.db`) |

SQL 控制台仅允许单条语句:去掉尾部 `;` 后正文仍含 `;`(含字符串字面量内的分号)→ 400 拒绝(规则与 MySQL 控制台一致)。

## 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | name 校验失败 / 重名(面板记录或磁盘文件已存在)/ 多语句或空 SQL / sqlite3 命令执行失败(信息含服务端 stderr 首行)/ 执行超时 |
| 401 | 未认证 |
| 404 | 文件库记录不存在,或非归属人访问他人资源(文案同为 `文件库不存在或无权访问`) |
| 500 | 面板数据库错误 / 面板机未安装 sqlite3 |

---

## 1. 文件库列表

### GET /api/v1/db/sqlite/files

admin 返回全部,普通用户仅返回归属自己的。`sizeBytes` 取磁盘文件大小(`os.Stat`),`tables` 逐文件执行表数统计;**磁盘文件缺失或统计失败时 `sizeBytes`/`tables` 为 `-1`(不报错)**。

```json
{
  "code": 0, "message": "success",
  "data": [
    {
      "id": 1,
      "name": "blog",
      "sizeBytes": 123,
      "tables": 8,
      "ownerId": 1,
      "ownerName": "admin",
      "createdAt": "2026-10-18T12:00:00+08:00",
      "updatedAt": "2026-10-18T12:00:00+08:00"
    },
    { "id": 2, "name": "shop", "sizeBytes": -1, "tables": -1, "ownerId": 2, "ownerName": "alice", "createdAt": "...", "updatedAt": "..." }
  ]
}
```

## 2. 创建文件库

### POST /api/v1/db/sqlite/files

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| name | string | 是 | `^[A-Za-z0-9_]+$`,1-64 字符,全局唯一 |

```json
{ "name": "blog" }
```

创建流程:记录落库 + `sqlite3 <DataDir>/sqlite/blog.db "SELECT 1;"` 生成空库文件(目录不存在时自动创建,0755)。

响应 `data`(DbSqlite 记录;`ownerName` 创建时为空,列表接口才填充):

```json
{ "code": 0, "message": "success", "data": { "id": 3, "name": "blog", "ownerId": 2, "ownerName": "", "createdAt": "2026-10-18T12:00:00+08:00", "updatedAt": "2026-10-18T12:00:00+08:00" } }
```

错误:400 `文件库名只允许 1-64 个字母、数字、下划线:"xxx"` / 400 `同名文件库已存在: blog` / 400 `同名文件库已存在: blog(磁盘文件已存在)` / 500 未安装 sqlite3。

## 3. 删除文件库

### DELETE /api/v1/db/sqlite/files/:id

归属人/admin(他人 404)。

**回收站(默认)**:`permanent` query 参数缺省 `false`,把 `<name>.db` 及伴生 `<name>.db-wal`、`<name>.db-shm` 移入回收站存储(`<DataDir>/trash/db/<key>/`),删除面板记录并写数据库回收站条目;主库文件缺失时退化为直删口径(不入回收站)。`permanent=1`(或 `true`)跳过回收站维持直删:删除面板记录并清理磁盘三个文件(文件不存在时忽略)。回收站条目的恢复/彻底删除/清空见 [trash.md](trash.md)。

响应 `data`: `{ "ok": true }`。错误:404 记录不存在或非归属人。

审计:`sqlite.file.delete`(permanent 时 detail 注明「永久删除」)。

## 4. 表清单

### GET /api/v1/db/sqlite/files/:id/tables

归属人/admin。单条 SQL 汇总表名与列数(过滤 `sqlite_%` 内部表):

```sql
SELECT m.name, count(p.cid) FROM sqlite_master m LEFT JOIN pragma_table_info(m.name) p ON 1=1
GROUP BY m.name HAVING m.type='table' AND m.name NOT LIKE 'sqlite_%';
```

```json
{ "code": 0, "message": "success", "data": [ { "name": "posts", "columns": 5 }, { "name": "users", "columns": 3 } ] }
```

错误:404 不存在或非归属人;400 sqlite3 执行失败(含 sqlite3 < 3.16 不支持 `pragma_table_info` 表值函数的场景)。

## 5. SQL 控制台

### POST /api/v1/db/sqlite/files/:id/query

请求体 `{ "sql": "SELECT id, name FROM posts" }`。归属人/admin;仅单条语句:去尾 `;` 后仍含 `;` → 400。

执行 `sqlite3 -csv -header <path> <sql>`:SELECT 语句首行输出列名(`columns`),其下为数据行;数据行最多 500 行,超出截断并标记 `truncated: true`。**非 SELECT 语句(INSERT/UPDATE/DDL 等)无输出,返回空 `columns`/`rows`**;零行结果的 SELECT 同样返回空 `columns`(sqlite3 无数据时不输出表头)。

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

错误:400 `仅支持单条语句(检测到多个分号)` / `SQL 不能为空` / `SQLite 执行失败: Error: near ...` / `SQLite 执行超时(30s)`;404 不存在或非归属人。

## 6. VACUUM 压缩

### POST /api/v1/db/sqlite/files/:id/vacuum

归属人/admin。执行 `sqlite3 <path> "VACUUM;"` 回收已删除页面的磁盘空间。响应 `data`: `{ "ok": true }`。错误:404 / 400 执行失败 / 500 未安装 sqlite3。

## 7. 表级管理(v0.8)

文件库的表结构、分页数据浏览、行级增改删与 .sql 导出/导入。全部端点对所有登录用户开放,归属沿 `GetFile` 现口径(他人资源与不存在同文案 404)。既有 `GET /files/:id/tables`(表清单,第 4 节)保留不动,新端点如下:

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/db/sqlite/files/:id/tables` | 新建表,body `DbCreateTableRequest`(v0.8.1) |
| GET | `/db/sqlite/files/:id/tables/:table` | 表结构 `DbTableStructure` |
| DELETE | `/db/sqlite/files/:id/tables/:table` | 删除表(DROP TABLE,v0.8.1) |
| GET | `/db/sqlite/files/:id/tables/:table/rows?page&pageSize&sort&order` | 分页数据 `DbRowsPage` |
| POST | `/db/sqlite/files/:id/tables/:table/query` | 条件查询(可视化搜索),返回 SQL + 分页数据 |
| POST | `/db/sqlite/files/:id/tables/:table/truncate` | 清空表(v0.8.1) |
| POST | `/db/sqlite/files/:id/rows` | 插入行,body `{"table":str,"values":{col:any}}` |
| PUT | `/db/sqlite/files/:id/rows` | 更新行,body `{"table":str,"pk":{col:any},"values":{col:any}}` |
| DELETE | `/db/sqlite/files/:id/rows` | 删除行,body `{"table":str,"pk":{col:any}}` |
| GET | `/db/sqlite/files/:id/export?table=<可空>` | 导出 .sql 附件 |
| POST | `/db/sqlite/files/:id/import` | 导入 .sql(multipart 字段 `file`) |

v0.8.3 起**全部写操作**(行级增/改/删、新建表、删除表、清空表)成功响应回传 `sql` 字段:实际执行的 SQL 语句原文,与传给 CLI 的字符串逐字一致,可用于前端回显与复制;导出/导入不回传。失败时无 `sql` 字段(仅错误响应)。

载荷类型、分页排序语义、标识符/值白名单与行写门禁与 MySQL 模块完全一致(见 [docs/api/database.md](database.md) 第 21 节;标识符引用同为反引号)。差异点:

- 表结构:`SELECT name,type,"notnull",dflt_value,pk FROM pragma_table_info('<t>')`,`default` 直存 pragma 输出文本(字符串默认自带引号,如 `"'hi'"`);`pk>0` → `key="PRI"` 并按 pk 值排序汇入 `primaryKey`;索引取 `SELECT name,sql FROM sqlite_master WHERE type='index' AND tbl_name='<t>'`,自动索引 `sql` 为 NULL → `definition` 空串,`unique` 按 `CREATE UNIQUE` 判定,`columns` 恒空数组;表清单条目的 `rows`/`sizeKB` 恒 `null`(沿用第 4 节清单,不含大小统计);
- 数据浏览:`SELECT COUNT(*)` 走普通 `-csv` 通道;行查询走 `sqlite3 -json <path> "SELECT * FROM \`t\` [ORDER BY ...] LIMIT n OFFSET m"`,stdout 为 JSON 数组,按结构列序取值。**`-json` 需 sqlite3 ≥ 3.33**(面板环境 3.40 实测通过);行写入与结构查询走普通模式(不经 -json)。

### 7.1 GET /db/sqlite/files/:id/tables/:table

```json
{
  "code": 0, "message": "success",
  "data": {
    "columns": [
      { "name": "id", "type": "INTEGER", "nullable": false, "key": "PRI", "default": null, "extra": "", "comment": "" },
      { "name": "title", "type": "TEXT", "nullable": true, "key": "", "default": "'hi'", "extra": "", "comment": "" },
      { "name": "views", "type": "INTEGER", "nullable": true, "key": "", "default": "0", "extra": "", "comment": "" }
    ],
    "indexes": [
      { "name": "sqlite_autoindex_posts_1", "unique": false, "columns": [], "definition": "" },
      { "name": "idx_title", "unique": false, "columns": [], "definition": "CREATE INDEX idx_title ON posts(title)" }
    ],
    "primaryKey": ["id"]
  }
}
```

### 7.2 GET /db/sqlite/files/:id/tables/:table/rows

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

### 7.3 POST / PUT / DELETE /db/sqlite/files/:id/rows

POST 示例 `{ "table": "posts", "values": { "title": "a'b", "views": 1 } }` 拼装 ``INSERT INTO `posts` (`title`, `views`) VALUES ('a''b', 1)``;PUT/DELETE 示例 `{ "table": "posts", "pk": { "id": 3 }, "values": { "title": "x" } }` 拼装 ``UPDATE `posts` SET `title`='x' WHERE `id`=3``。成功响应均为 `{ "ok": true, "sql": <执行语句原文> }`(v0.8.3 起,`sql` 与实际执行语句逐字一致,可用于复制),如:

```json
{ "ok": true, "sql": "INSERT INTO `posts` (`title`, `views`) VALUES ('a''b', 1)" }
```

错误:400 标识符/值类型/门禁/执行失败;404 文件库不存在或无权访问;500 未安装 sqlite3。

### 7.4 GET /db/sqlite/files/:id/export?table=<可空>

`sqlite3 -batch <path> .dump`(单表 `.dump <table>`),输出直接作为附件下发(`Content-Type: application/sql`,`Content-Disposition: attachment; filename="<文件库名>.sql"`,单表 `"<文件库名>__<table>.sql"`);超 64MB → 500 `导出内容过大`。

### 7.5 POST /db/sqlite/files/:id/import

multipart 字段 `file`,超 64MB → 400 `导入文件不能超过 64MB`;内容落临时文件(执行后删除),经 stdin 通道执行 `sqlite3 <path>`。成功响应:

```json
{ "ok": true, "message": "导入完成" }
```

### 7.6 POST /db/sqlite/files/:id/tables(v0.8.1 新建表)

请求体 `DbCreateTableRequest`(结构与 MySQL 模块一致,见 [docs/api/database.md](database.md) 21.7)。差异点:

- 类型白名单(大小写不敏感,首尾空白忽略):`INTEGER REAL TEXT BLOB NUMERIC BOOLEAN DATE DATETIME`,不在集合 → 400 `不支持的字段类型:"x"`;
- **自增列必须同时是唯一主键列**(该表主键列恰好 1 个且即自增列),否则 400 `SQLite 自增列必须是唯一主键列`;
- 表/列注释忽略(SQLite 无 COMMENT),但仍受 ≤500 字符校验;其余校验(标识符白名单/列名去重/列数 1..64/长度格式/默认值可打印 ASCII 且不含引号反斜杠分号)与 MySQL 模块一致。

SQL 生成(标识符标准双引号引用;自增列渲染为 `"id" INTEGER PRIMARY KEY AUTOINCREMENT` —— 忽略其 `type`/`length` 且不再进 `PRIMARY KEY` 子句;其余主键列 ≥1 才输出 `PRIMARY KEY`;`default` 原样注入),单条执行:

```sql
CREATE TABLE "posts" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "name" TEXT NULL DEFAULT x)
```

成功响应(v0.8.3 起 `sql` 为上述语句原文,与实际执行语句逐字一致,可用于复制):

```json
{ "ok": true, "sql": "CREATE TABLE \"posts\" (\"id\" INTEGER PRIMARY KEY AUTOINCREMENT, \"name\" TEXT NULL DEFAULT x)" }
```

错误:400 校验/SQLite 执行失败(含 stderr 首行,如重复表名 `table posts already exists`);404 文件库不存在或无权访问;500 未安装 sqlite3。

### 7.7 DELETE /db/sqlite/files/:id/tables/:table(v0.8.1 删除表)

执行 `DROP TABLE "t"`(表名白名单校验)。成功响应 `{ "ok": true, "sql": "DROP TABLE \"t\"" }`(v0.8.3 起,`sql` 与实际执行语句逐字一致,可用于复制)。错误:400 标识符/SQLite 执行失败(表不存在含 stderr 首行);404 文件库不存在或无权访问;500 未安装 sqlite3。

### 7.8 POST /db/sqlite/files/:id/tables/:table/truncate(v0.8.1 清空表)

SQLite 无 TRUNCATE,等价执行 `DELETE FROM "t"`(表不存在由 sqlite3 报错,沿 stderr→400)。成功响应(行数未知,文案固定;v0.8.3 起 `sql` 为 DELETE 语句原文,与实际执行语句逐字一致,可用于复制):

```json
{ "ok": true, "message": "已清空", "sql": "DELETE FROM \"posts\"" }
```

错误:400 标识符/SQLite 执行失败;404 文件库不存在或无权访问;500 未安装 sqlite3。

### 7.9 POST /db/sqlite/files/:id/tables/:table/query(条件查询)

可视化条件查询(phpMyAdmin 搜索式:按列选操作符填值 → 出结果 + 可复制 SQL)。归属沿 `GetFile` 现口径(登录即可,他人资源 404)。执行两步:`SELECT COUNT(*)`(普通 `-csv` 通道)算 `total` + `sqlite3 -json` 分页数据查询;`columns` 取自 `SELECT *` 实际列序(即 `PRAGMA table_info` 顺序)。

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| conditions | array | 否 | 条件列表,条件间恒 AND;column 重复合法(各生成一段 AND) |
| conditions[].column | string | 是 | 必须命中表结构列白名单(对照 `PRAGMA table_info`),不在表内 → 400(防注入) |
| conditions[].operator | string | 是 | 枚举见下表,白名单外 → 400 |
| conditions[].value | any | 否 | 一律按文本字面量处理(数字/布尔先转文本);`'` 转义为 `''` 后内联 |
| page | int | 否 | 从 1 起,缺省或小于 1 归一为 1 |
| pageSize | int | 否 | 缺省 20;负数 → 400;上限 200,超限截为 200(0 视为缺省) |

operator 语义(value 均为转义后的文本):

| operator | WHERE 片段 | 说明 |
|---|---|---|
| eq / ne / gt / ge / lt / le | `"c" = '<v>'` / `<>` / `>` / `>=` / `<` / `<=` | 右侧为转义后的字符串字面量 |
| like | `"c" LIKE '<v>'` | 用户自含 % 通配符,原样保留 |
| contains / startsWith / endsWith | `"c" LIKE '%<v>%'` / `'<v>%'` / `'%<v>'` | |
| in | `"c" IN ('a','b')` | value 按英文逗号拆分(trim、去空项);值非空但拆分后全为空项(如 `",,,"`)→ 400 |
| null / notNull | `"c" IS NULL` / `"c" IS NOT NULL` | 忽略 value |

- 空值规则:value 为空(仅空白也算空)且 operator 不是 `null`/`notNull` → 该条件跳过;全部被跳过 = 无 WHERE 全表查询。
- 安全:标识符双引号包裹并转义内部双引号,列名白名单 + 操作符白名单 + 值单引号加倍转义,用户输入不直接拼接。
- 排序:默认 `ORDER BY rowid`;执行报错且错误信息含 `rowid`(WITHOUT ROWID 表)时,去掉 ORDER BY 重试一次,`sql` 同步为重试版本。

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

响应 `data`(`sql` 为实际执行的完整语句,值内联渲染,供前端复制):

```json
{
  "code": 0, "message": "success",
  "data": {
    "sql": "SELECT * FROM \"users\" WHERE \"name\" LIKE '%abc%' AND \"age\" > '18' ORDER BY rowid LIMIT 20 OFFSET 0",
    "columns": ["id", "name", "age"],
    "total": 123,
    "page": 1,
    "pageSize": 20,
    "rows": [["1", "alice", "30"]]
  }
}
```

错误:400 表名标识符不合法 / `列不在表内: "x"` / `不支持的操作符: "x"` / `in 条件按逗号拆分后为空` / pageSize 负数 / `SQLite 执行失败: <stderr 首行>` / 执行超时;404 文件库不存在或无权访问;500 未安装 sqlite3。审计记 `sqlite.file.table.view`。

审计:表/数据查看 `sqlite.file.table.view`;建表/删表/清空 `sqlite.file.table.create` / `sqlite.file.table.drop` / `sqlite.file.table.truncate`;行写 `sqlite.file.rows.insert` / `sqlite.file.rows.update` / `sqlite.file.rows.delete`;导出 `sqlite.file.export`;导入 `sqlite.file.import`(targetType=db,targetName 为文件库名)。

## 已知限制

- `/query` 的多语句拦截是朴素规则(去尾分号后仍含 `;` 即拒绝),包含分号字符串字面量的合法单句会被误拒(与 MySQL 控制台一致)。
- CSV 输出中 NULL 与空字符串不可区分(均为空字符串)。
- 删除文件库时若磁盘文件因权限等原因清理失败,响应仍成功(记录已删,残留文件由创建接口的磁盘查重拦截,可手动清理)。
