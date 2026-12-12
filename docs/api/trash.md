# Trash 回收站 API(/api/v1/trash)

文件管理器删除与数据库删除**默认进入回收站**:可恢复、可彻底删除、可清空;保留期默认 30 天,admin 可配置(1–365)。全部接口需认证(`Authorization: Bearer <jwt>`),响应 envelope 与全站一致:成功 `{"code":0,"message":"success","data":<载荷>}`,失败 `{"code":<HTTP>,"message":"<说明>","data":null}`。

## 通用规则

- **归属隔离**(service 层):普通用户只能看到/操作**自己入站**的条目;admin 全量。他人条目与不存在同文案 `404` `回收站条目不存在`。
- **保留期**:`GET/PUT /trash/config`;条目入站时按当时的保留天数固化 `expiresAt`,之后修改配置**不重算**已入站条目。
- **过期清理**:面板启动时与每 24 小时自动删除 `expiresAt` 已到期的条目(存储+记录)。
- **存储位置**(服务器端,不下发):`<DataDir>/trash/files/<key>/`(保原文件名)与 `<DataDir>/trash/db/<key>/`(`dump.sql` 或 `<name>.db` 系列)。
- 变更类操作成功统一返回 `data: {"ok": true}`(restore 按端点附带 `path`/`name`)。
- 入口改造(详见各模块文档):`POST /files/delete`(body `permanent`)、`DELETE /db/servers/:id/databases/:name`、`DELETE /db/pg/servers/:id/databases/:name`、`DELETE /db/sqlite/files/:id`(query `permanent`),缺省均入回收站;`permanent=1` 维持直删。

### 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | 原路径被占用 / 同名库或文件已存在 / 服务器已被删除 / retainDays 越界 / dump 或重放失败(含服务端 stderr) |
| 401 | 未认证 |
| 403 | 文件恢复原路径超出用户目录范围(`路径超出可用范围`)/ 命中只读共享挂载(`该目录为只读共享`)/ PUT config 非管理员(`需要管理员权限`) |
| 404 | 条目不存在或非本人 / 回收站文件已丢失(存储缺失,该条目自动清理) |
| 500 | 文件系统 IO / 面板数据库读写失败 |

---

## 文件回收站

### GET /api/v1/trash/files

列表:普通用户=自己入站的条目;admin=全部。条目结构:

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int | 条目 id |
| name | string | 原文件/目录名(basename) |
| origPathView | string | 删除时的用户视角路径(展示用;admin 为绝对路径) |
| isDir | bool | 是否目录 |
| size | int | 字节数;目录为递归字节总数 |
| ownerId / ownerUsername | int / string | 入站人与用户名快照 |
| deletedAt / expiresAt | string(RFC3339) | 入站时刻 / 过期时刻(入站时固化) |

```json
{
  "code": 0, "message": "success",
  "data": { "items": [
    {
      "id": 12, "name": "a.txt", "origPathView": "/site1/a.txt", "isDir": false, "size": 4096,
      "ownerId": 2, "ownerUsername": "alice",
      "deletedAt": "2026-10-23T10:00:00+08:00", "expiresAt": "2026-11-22T10:00:00+08:00"
    }
  ] }
}
```

### POST /api/v1/trash/files/:id/restore

移回原路径。规则:

- 非本人且非 admin → 404;
- 原路径(绝对)已存在 → 400 `原路径已被占用: <用户视角路径>`;
- 普通用户:原路径须可经其文件管理器视角解析且挂载可写,否则 403(只读共享固定文案 `该目录为只读共享`);
- 回收站存储文件丢失 → 404 `回收站文件已丢失`(该条目自动清理);
- 跨设备移动自动回退为复制+删除。

```json
// 200 path=恢复后的用户视角路径(admin 为绝对路径)
{ "code": 0, "message": "success", "data": { "ok": true, "path": "/site1/a.txt" } }
// 400 目标被占用
{ "code": 400, "message": "原路径已被占用: /site1/a.txt", "data": null }
// 404 存储丢失
{ "code": 404, "message": "回收站文件已丢失", "data": null }
```

### DELETE /api/v1/trash/files/:id

彻底删除单条(存储+记录);归属口径同上。响应 `data`: `{ "ok": true }`。

### DELETE /api/v1/trash/files

清空调用者可见范围(user=自己;admin=全部)。响应 `data`: `{ "ok": true }`。

审计:`trash.file.restore` / `trash.file.purge` / `trash.file.clear`(targetName 为用户视角路径)。

---

## 数据库回收站

### GET /api/v1/trash/databases

条目结构(dbType ∈ `mysql` | `postgres` | `sqlite`;sqlite 条目 `serverId=0`、`serverName=""`):

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int | 条目 id |
| serverId / serverName | int / string | 所属服务器与名称快照 |
| dbType | string | mysql \| postgres \| sqlite |
| name | string | 库/文件库名 |
| size | int | dump(mysqldump/pg_dump)或库文件字节数 |
| ownerId / ownerUsername | int / string | 原归属用户与用户名快照 |
| deletedAt / expiresAt | string(RFC3339) | 入站时刻 / 过期时刻 |

```json
{
  "code": 0, "message": "success",
  "data": { "items": [
    {
      "id": 3, "serverId": 1, "serverName": "srv-mysql", "dbType": "mysql", "name": "alice_shop", "size": 20480,
      "ownerId": 2, "ownerUsername": "alice",
      "deletedAt": "2026-10-23T10:00:00+08:00", "expiresAt": "2026-11-22T10:00:00+08:00"
    }
  ] }
}
```

### POST /api/v1/trash/databases/:id/restore

归属人/admin。按类型执行:

- **mysql / postgres**:DbServer 已不存在 → 400 `服务器已被删除,无法恢复`;库已存在 → 400 `同名数据库已存在: <库名>`;流程:重建库 → 按条目快照凭据重建专属账号(快照账号为空则跳过)→ 重放 dump → 重建归属行(`ownerId` 用原条目归属)。中途失败尽力回滚已建对象并报错。
- **sqlite**:`DbSqlite` 记录或磁盘 `.db` 文件已存在 → 400 `同名文件库已存在`;移回 `<name>.db`(含 `-wal`/`-shm`)并重建记录。
- dump/库文件丢失 → 404 `回收站文件已丢失`(该条目自动清理)。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true, "name": "alice_shop" } }
// 400 服务器已被删除
{ "code": 400, "message": "服务器已被删除,无法恢复", "data": null }
```

### DELETE /api/v1/trash/databases/:id

彻底删除单条(存储+记录)。响应 `data`: `{ "ok": true }`。

### DELETE /api/v1/trash/databases

清空可见范围(user=自己;admin=全部)。响应 `data`: `{ "ok": true }`。

审计:`trash.db.restore` / `trash.db.purge` / `trash.db.clear`(targetName 为库名)。

---

## 保留期配置

### GET /api/v1/trash/config

登录即可。响应:

```json
{ "code": 0, "message": "success", "data": { "retainDays": 30 } }
```

### PUT /api/v1/trash/config

admin-only(非管理员 403 `需要管理员权限`)。请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| retainDays | int | 是 | 1–365;越界 → 400 `retainDays 须在 1-365 之间` |

```json
// 请求
{ "retainDays": 15 }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 400 越界
{ "code": 400, "message": "retainDays 须在 1-365 之间", "data": null }
```

只影响之后入站的条目(已入站条目的 `expiresAt` 不重算)。审计:`trash.config.update`(detail 为新值)。

---

## 入口改造(各模块删除端点)

| 端点 | 参数 | 缺省行为 | permanent=1 |
|---|---|---|---|
| POST /api/v1/files/delete | body `permanent`(bool,缺省 false) | 逐条移入文件回收站(沿用绝对路径/写禁区/顶层系统目录/只读共享校验) | 维持直删 |
| DELETE /api/v1/db/servers/:id/databases/:name | query `permanent`(缺省 false) | mysqldump 整库导出到回收站 → DROP DATABASE+删专属账号 → 删归属行 → 写条目;dump 失败整个请求失败、库不动 | 维持直删 |
| DELETE /api/v1/db/pg/servers/:id/databases/:name | query `permanent`(缺省 false) | 同上(pg_dump) | 维持直删 |
| DELETE /api/v1/db/sqlite/files/:id | query `permanent`(缺省 false) | `<name>.db` 及 `-wal`/`-shm` 移入回收站 → 删记录 → 写条目 | 维持直删 |

`permanent` 为真时上述端点审计 detail 注明「永久删除」;query 形式接受 `permanent=1`(或 `true`)。各端点原有错误语义不变,详见 [files.md](files.md)、[database.md](database.md)、[database-pg.md](database-pg.md)、[database-sqlite.md](database-sqlite.md)。
