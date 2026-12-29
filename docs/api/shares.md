# Shares 资源共享 API(v0.7)

基础前缀 `/api/v1`,全部接口需认证(`Authorization: Bearer <jwt>`)。响应 envelope 与全站一致:成功 `{"code":0,"message":"success","data":<载荷>}`,失败 `{"code":<HTTP>,"message":"<说明>","data":null}`。

站点(site)与 Docker 容器(container)可共享给指定用户(`targetType=user`)或所有人(`targetType=all`),权限三档:

| 权限 | 含义 | 站点 | 容器 |
|---|---|---|---|
| `view` | 查看(恒有,manage/delete 隐含 view) | 列表/详情可见 | 列表可见、日志可读 |
| `manage` | 修改 | PUT 改配置、enable/disable | start/stop/restart |
| `delete` | 卸载/删除 | DELETE 删站点 | remove |

- 授权方(发起人)与 admin 可管理(列出/新建/更新/撤销)某资源的全部授权;资源归属人即天然全权限,不能把资源共享给归属人自己。
- `resourceKey`:site 为站点 ID 十进制字符串;container 为容器短 ID(`docker ps` 的 `ID` 字段)。
- 同一 `(targetType, targetUsername, resourceType, resourceKey)` 唯一:重复 POST 为更新(upsert),授权 id 不变。
- 同一资源对同一 viewer 的 user 授权与 all 授权并存时,有效权限取两者并集。

### 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | 参数缺失/枚举不合法(`资源类型不合法`、`targetType 不合法`、`perms 不能为空`、`权限值不合法: xxx`、`必须指定目标用户`、`用户不存在`、`不能共享给自己`、`参数错误`) |
| 401 | 未认证 |
| 403 | 对共享容器执行超出授权的操作(`共享权限不足`) |
| 404 | 资源不存在或非归属人(`资源不存在或无权访问`);撤销他人授权(`共享不存在或无权访问`) |
| 500 | 授权落库失败 |

---

## GET /api/v1/shares?resourceType=&resourceKey=

某资源的授权列表(管理视角,仅资源归属人或 admin;`data` 恒为数组,无授权为 `[]`)。

| 参数 | 位置 | 说明 |
|---|---|---|
| resourceType | query | `site` / `container`,必填 |
| resourceKey | query | 站点 ID 或容器短 ID,必填 |

```json
// 200
{
  "code": 0, "message": "success",
  "data": [
    {
      "id": 1,
      "targetType": "user",
      "targetUserId": 3,
      "targetUsername": "bob",
      "resourceType": "site",
      "resourceKey": "5",
      "ownerUserId": 2,
      "ownerUsername": "alice",
      "perms": "view,manage",
      "createdAt": "2026-10-18T15:00:00+08:00",
      "updatedAt": "2026-10-18T15:00:00+08:00"
    },
    {
      "id": 2,
      "targetType": "all",
      "targetUserId": 0,
      "targetUsername": "",
      "resourceType": "site",
      "resourceKey": "5",
      "ownerUserId": 2,
      "ownerUsername": "alice",
      "perms": "view",
      "createdAt": "2026-10-18T15:05:00+08:00",
      "updatedAt": "2026-10-18T15:05:00+08:00"
    }
  ]
}
// 400 缺参数 / 类型不合法
{ "code": 400, "message": "资源类型不合法", "data": null }
// 400 site 的 resourceKey 非数字
{ "code": 400, "message": "参数错误", "data": null }
// 404 资源不存在或当前用户非归属人(非 admin)
{ "code": 404, "message": "资源不存在或无权访问", "data": null }
```

- `perms` 为逗号分隔字符串,恒含 `view`,按 `view,manage,delete` 顺序。
- container 资源:Docker 未安装/列表失败按 500/降级错误返回;容器不存在或非归属 → 404 `资源不存在或无权访问`。

## POST /api/v1/shares

创建/更新授权(upsert)。资源存在性与属主校验同 GET;仅资源归属人或 admin 可发起。

请求:

```json
// 共享站点给指定用户
{
  "resourceType": "site",
  "resourceKey": "5",
  "targetType": "user",
  "targetUsername": "bob",
  "perms": ["view", "manage"]
}
// 共享容器给所有人(仅查看)
{
  "resourceType": "container",
  "resourceKey": "a1b2c3d4e5f6",
  "targetType": "all",
  "perms": ["view"]
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| resourceType | string | `site` / `container`,必填 |
| resourceKey | string | 站点 ID 十进制 / 容器短 ID,必填 |
| targetType | string | `user` / `all`,必填 |
| targetUsername | string | targetType=user 时必填;须为存在且启用的用户 |
| perms | string[] | `view` / `manage` / `delete` 至少一项;重复自动去重,存储顺序恒为 view,manage,delete |

响应(新建与更新同形;更新返回原授权 id):

```json
// 200
{ "code": 0, "message": "success", "data": { "id": 1 } }
// 400
{ "code": 400, "message": "targetType 不合法", "data": null }
{ "code": 400, "message": "必须指定目标用户", "data": null }
{ "code": 400, "message": "用户不存在", "data": null }
{ "code": 400, "message": "不能共享给自己", "data": null }
{ "code": 400, "message": "perms 不能为空", "data": null }
{ "code": 400, "message": "权限值不合法: root", "data": null }
// 404 资源不存在或非归属人
{ "code": 404, "message": "资源不存在或无权访问", "data": null }
```

审计:新建记 `share.grant`,更新记 `share.update`;`targetType` 为 `share`,`targetId` 为 `null`,`targetName` 形如 `site:example.com → bob(view,manage)` / `container:a1b2c3 → 所有用户(view)`。

## DELETE /api/v1/shares/:id

撤销授权(仅授权发起人或 admin)。撤销后被共享者立即失去该授权(再次访问按未共享处理)。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
// 404 不存在或非本人发起(且非 admin)
{ "code": 404, "message": "共享不存在或无权访问", "data": null }
```

审计:记 `share.revoke`(targetName 同上格式)。

## GET /api/v1/shares/mine

当前用户收到的全部授权(被共享者视角),按 id 升序;含 `targetType=all` 的授权。`data` 恒为数组。

```json
// 200
{
  "code": 0, "message": "success",
  "data": [
    {
      "id": 1,
      "resourceType": "site",
      "resourceKey": "5",
      "resourceName": "example.com",
      "ownerUsername": "alice",
      "perms": ["view", "manage"],
      "mountPrefix": "/@shared/alice/example.com",
      "writable": true,
      "createdAt": "2026-10-18T15:00:00+08:00"
    },
    {
      "id": 3,
      "resourceType": "container",
      "resourceKey": "a1b2c3d4e5f6",
      "resourceName": "lp-2-web",
      "ownerUsername": "alice",
      "perms": ["view"],
      "createdAt": "2026-10-18T15:10:00+08:00"
    }
  ]
}
```

字段说明:

- `resourceName`:site 为主域名(站点已删除 → 空串,授权成孤儿);container 为容器名(Docker 列表解析,未安装/列表失败 → 回退为 `resourceKey` 短 ID)。
- `perms` 为数组,恒含 `view`。
- `mountPrefix` / `writable`:仅 static 站点且根目录位于归属人家目录 `www/` 内时返回(家目录 `www/` 之外的 root 不建立挂载);container 行两字段省略。`mountPrefix` 即文件管理器挂载点 `/@shared/<ownerUsername>/<站点根目录名>`,`writable` = perms 是否含 `manage`。

## GET /api/v1/users/options

共享目标候选用户(v0.7,全部登录用户可用;`status=enabled` 的用户,id 升序):

```json
// 200
{
  "code": 0, "message": "success",
  "data": { "users": [ { "username": "admin", "role": "admin" }, { "username": "alice", "role": "user" } ] }
}
```
