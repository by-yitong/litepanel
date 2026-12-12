# 菜单偏好 API(/api/v1/me/preferences)

按用户保存侧边栏菜单顺序与隐藏项。两个端点**登录即可**(无需 admin),未认证 → `401`。响应 envelope 与全局一致。

## 菜单 id 白名单

共 14 项,顺序即默认序(v0.10.1 移除 `/apps`:docker 应用并入 Docker 页,本地进程应用由站点「二进制」类型承载;`/trash` 为回收站菜单,紧随 `/files`;`/waf` 为 WAF 攻击防护菜单,位于 `/firewall` 之前;存量偏好中的 `/apps` 保存时会被规范化剔除):

```
"/", "/sites", "/databases", "/store", "/docker", "/files", "/trash",
"/runtimes", "/terminal", "/crons", "/logs", "/waf", "/firewall", "/settings"
```

- `hidden` 含 `/` 或 `/settings` → 400 `该项固定显示,不可隐藏`;
- 保存前服务端规范化:剔除白名单之外的 id、按输入顺序去重(因此 GET 返回值恒为白名单子集、无重复);
- 用户从未保存过(NULL)时视为「全默认」:`GET` 返回两个空数组,前端按白名单默认序渲染。

## GET /api/v1/me/preferences

当前用户的菜单偏好(登录即可);未设置时返回两个空数组。

```json
// 200(已保存)
{
  "code": 0,
  "message": "success",
  "data": {
    "order": ["/docker", "/", "/sites"],
    "hidden": ["/store", "/logs"]
  }
}
// 200(未设置,全默认)
{ "code": 0, "message": "success", "data": { "order": [], "hidden": [] } }
```

## PUT /api/v1/me/preferences

保存菜单偏好(登录即可)。请求体两字段均可缺省,缺省视为空数组。校验失败一律 400:

- 任何 id 不在白名单 → 400 `未知的菜单项: <id>`;
- `hidden` 含 `/` 或 `/settings` → 400 `该项固定显示,不可隐藏`。

通过后规范化保存并返回同 GET 结构;成功记审计 `me.preferences`(`targetType=user`,`targetId=当前用户 id`,`targetName=用户名`)。

```json
// 请求
{ "order": ["/docker", "/", "/sites"], "hidden": ["/store"] }
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "order": ["/docker", "/", "/sites"],
    "hidden": ["/store"]
  }
}
// 400
{ "code": 400, "message": "未知的菜单项: /hack", "data": null }
{ "code": 400, "message": "该项固定显示,不可隐藏", "data": null }
```

## GET /api/v1/auth/me 响应扩展

`data` 在原 `{id, username, role}` 基础上增加 `navPrefs`:为该用户的 NavPrefs(已保存过)或 `null`(未保存)。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "id": 2,
    "username": "alice",
    "role": "user",
    "navPrefs": { "order": ["/docker", "/"], "hidden": ["/logs"] }
  }
}
// 200(未保存过)
{ "code": 0, "message": "success", "data": { "id": 2, "username": "alice", "role": "user", "navPrefs": null } }
```
