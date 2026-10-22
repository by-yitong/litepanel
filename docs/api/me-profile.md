# 个人资料 API(/api/v1/me/profile)

v0.14:个人信息抽屉的预设头像;现支持自定义上传头像并存(上传见 [me-avatar.md](me-avatar.md))。`users.avatar` 三态:**空串 `""`**(默认首字母)/ **预设键** `a01..a12` / **自定义路径** `/api/v1/avatars/<uid>.png`。端点**登录即可**(无需 admin),未认证 → `401`。响应 envelope 与全局一致。

## avatar 取值与校验规则

预设键共 12 个,固定集合:

```
a01, a02, a03, a04, a05, a06, a07, a08, a09, a10, a11, a12
```

- 合法键:写入 `users.avatar` 并在 `/auth/me` 等处原样返回;
- 合法自定义路径:匹配 `^/api/v1/avatars/[0-9]+\.png$`(由 `POST /api/v1/me/avatar` 上传产生),同样直接写入并原样返回;
- 空串 `""`:**显式传空串 = 清除头像**(恢复客户端默认首字母渲染),合法且同样落库;
- 其他任意字符串(如 `a99`、`a13`、`b01`、超长串、`/etc/passwd`、`/api/v1/avatars/abc.png` 等)→ `400 未知的头像键: <key>`,库中值不变;
- 请求体**缺 `avatar` 键**(或显式传 `null`)→ `400 缺少 avatar 字段`(选定语义:未传 ≠ 清除,清除必须显式传 `""`)。

## PUT /api/v1/me/profile

设置/清除当前用户头像(登录即可;预设键、自定义路径、清除三态任意切换)。

- 成功:保存后返回 `data` 为 `{id, username, role, avatar}` 四字段(与 `/auth/me` 字段口径一致,**不含 navPrefs**);
- 成功记审计 `me.profile`(`targetType=user`,`targetId=当前用户 id`,`targetName=用户名`)。

```json
// 请求(设置预设键)
{ "avatar": "a03" }
// 200
{
  "code": 0,
  "message": "success",
  "data": { "id": 2, "username": "alice", "role": "user", "avatar": "a03" }
}
// 请求(设置自定义路径,路径须来自 POST /me/avatar 的返回值)
{ "avatar": "/api/v1/avatars/2.png" }
// 200
{ "code": 0, "message": "success", "data": { "id": 2, "username": "alice", "role": "user", "avatar": "/api/v1/avatars/2.png" } }
// 请求(清除,恢复默认)
{ "avatar": "" }
// 200
{ "code": 0, "message": "success", "data": { "id": 2, "username": "alice", "role": "user", "avatar": "" } }
// 400 值不在白名单且非合法自定义路径
{ "code": 400, "message": "未知的头像键: a99", "data": null }
{ "code": 400, "message": "未知的头像键: /etc/passwd", "data": null }
// 400 缺 avatar 字段
{ "code": 400, "message": "缺少 avatar 字段", "data": null }
// 401 未登录
{ "code": 401, "message": "未认证", "data": null }
```

## GET /api/v1/auth/me 响应扩展

`data` 在原 `{id, username, role, navPrefs}` 基础上增加 `avatar`:三态之一原样透出——空串 `""`、预设键(如 `"a03"`)、自定义路径(如 `"/api/v1/avatars/2.png"`)。详见 [docs/api/auth.md](auth.md)。

```json
// 200(已设置)
{
  "code": 0,
  "message": "success",
  "data": { "id": 2, "username": "alice", "role": "user", "navPrefs": null, "avatar": "a03" }
}
// 200(自定义路径)
{ "code": 0, "message": "success", "data": { "id": 2, "username": "alice", "role": "user", "navPrefs": null, "avatar": "/api/v1/avatars/2.png" } }
// 200(未设置)
{ "code": 0, "message": "success", "data": { "id": 2, "username": "alice", "role": "user", "navPrefs": null, "avatar": "" } }
```
