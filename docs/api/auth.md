# 认证与会话 API(/api/v1/auth)

认证模块(v0.13「会话化认证 + 扫码」重造)。此前为 24h 无状态 JWT;现改为**服务端设备会话**模型:

- JWT 保持 HS256,secret 首次启动随机生成并持久化(settings 表 `jwt_secret`);claims 在 `sub`/`uid`/`role` 基础上**新增 `sid`**(设备会话 id)。令牌**不含 `exp`,无限期有效**;失效的唯一途径是服务端会话吊销(手动踢出、改密自动吊销、禁用/删除用户)。
- 每次成功登录(`setup`/`login`/`app-bind`/`qr-login` 确认)都会创建一条 `auth_sessions` 记录(ID 为 32 字节随机数的 hex,64 字符):设备类型(app|web)、设备名、创建时间、最近使用时间(`LastSeenAt`,>60s 节流更新)、吊销时间(`RevokedAt`,非空即已吊销)。
- **升级说明:升级到 v0.13 后,旧版本签发的令牌(无 `sid`)一次性失效,所有端需重新登录。**

请求/响应遵循全局 envelope:成功 `{"code":0,"message":"success","data":<载荷>}`,失败 `{"code":<HTTP码>,"message":"<原因>","data":null}`。认证方式:`Authorization: Bearer <jwt>`(SSE 另支持 `?token=<jwt>`)。

## 认证门禁(authRequired 中间件)

每次请求依次校验,任一步失败即 401 并中断:

1. 令牌解析失败(伪造/签名错误)→ 401 `认证失败或已过期`;
2. 用户不存在或已删除 → 401 `认证失败或已过期`;
3. 账号已禁用 → 401 `账号已被禁用`;
4. 令牌无 `sid`(v0.13 前旧令牌)、会话不存在或已吊销 → 401 `登录已失效,请重新登录`。

校验通过后按节流规则更新会话 `LastSeenAt`(距上次记录 >60s 才写库)。

## 自动吊销规则

| 触发 | 行为 |
|---|---|
| `POST /settings/password` 改密成功 | 吊销该用户**除当前会话外**的全部会话 |
| `PUT /users/:id`(admin)重置密码 | 吊销该用户全部会话 |
| `PUT /users/:id`(admin)禁用账号 | 吊销该用户全部会话(且后续请求按禁用 401) |
| `DELETE /users/:id`(admin) | 删除该用户全部会话行 |
| `POST /auth/logout` | 吊销当前会话 |

## 二维码内容(前端拼接,后端不生成图片)

- App 扫码接入面板:`litepanel://bind?u=<面板地址origin>&t=<app-ticket>&n=<主机名>`
- App 扫码确认网页端登录:`litepanel://login?u=<面板地址origin>&k=<qrId>`

## 设备类型与设备名归一

`deviceType` 传 `app` 按 App 设备记录,其余值(含缺省)一律按 `web`;`deviceName` 去首尾空白,空 → 缺省「网页端」,超过 128 字符按字符截断。所有登录/扫码/绑定端点共用此口径。

## 审计动作

登录成功、登出、App 绑定批准/拒绝、扫码确认、设备吊销分别落审计 `auth.login`、`auth.logout`、`auth.app.bind`、`auth.app.deny`、`auth.qr.confirm`、`auth.device.revoke`(targetType=session,审计写失败不阻断业务)。

## 通用错误码

| HTTP | 场景 |
|---|---|
| 400 | 参数校验失败 / ticket 无效、过期或已用 / 二维码状态不允许确认 |
| 401 | 未认证 / 令牌无效或过期 / 账号已禁用 / 会话已失效(见门禁规则) |
| 403 | 普通用户调用 admin-only 端点 |
| 404 | 会话不存在、已吊销或非本人(不泄露存在性) |
| 429 | `app-ticket` / `qr-login` / `app-bind` 未消费内存条目超上限(各 256),稍后再试 |
| 500 | 服务端内部错误 |

---

## 1. 面板初始化

### POST /api/v1/auth/setup

首次创建管理员(公开)。已初始化 → 400;username 需 3-32 字符、以小写字母或下划线开头、只能含小写字母/数字/下划线/连字符(`^[a-z_][a-z0-9_-]{2,31}$`),且不得为系统保留名(root/www-data/nginx/mysql/postgres/redis/docker/nobody/daemon/bin/sys/systemd-network/systemd-resolve/messagebus/sshd/ftp/www/git/ubuntu/debian/centos;`admin` 允许);password ≥ 8 位,否则 400。创建管理员同步创建同名系统用户(nologin),家目录 `/home/<username>`(权限 711)。创建的会话设备为 web/「网页端」。

请求:

```json
{ "username": "admin", "password": "passw0rd123" }
```

响应:

```json
// 200
{ "code": 0, "message": "success", "data": { "token": "eyJhbGciOi...", "sessionId": "b6c3…" } }
// 400 已初始化
{ "code": 400, "message": "面板已初始化,禁止重复设置", "data": null }
```

## 2. 登录

### POST /api/v1/auth/login

登录(公开),成功创建一条设备会话。凭据错误 → 401;账号被禁用 → 401 `账号已被禁用`。

请求体:

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| username | string | 是 | 用户名 |
| password | string | 是 | 密码 |
| deviceName | string | 否 | 设备名;缺省「网页端」,≤128 字符超长截断 |
| deviceType | string | 否 | `web`(缺省)/ `app` |

```json
{ "username": "admin", "password": "passw0rd123", "deviceName": "办公电脑 Chrome", "deviceType": "web" }
```

响应:

```json
// 200
{ "code": 0, "message": "success", "data": { "token": "eyJhbGciOi...", "sessionId": "b6c3…" } }
// 401
{ "code": 401, "message": "用户名或密码错误", "data": null }
{ "code": 401, "message": "账号已被禁用", "data": null }
```

## 3. 当前用户

### GET /api/v1/auth/me

当前用户信息(需认证)。字段说明:`navPrefs` 为菜单偏好(未保存为 `null`,详见 [me-preferences.md](me-preferences.md));`avatar` 为头像三态之一——空串 `""`(默认)、预设键 `a01`..`a12`(v0.14)、自定义路径 `/api/v1/avatars/<uid>.png`,经 `PUT /api/v1/me/profile` 修改(详见 [me-profile.md](me-profile.md)),自定义头像上传见 [me-avatar.md](me-avatar.md)。

```json
// 200
{ "code": 0, "message": "success", "data": { "id": 1, "username": "admin", "role": "admin", "navPrefs": null, "avatar": "" } }
// 200(已设置头像)
{ "code": 0, "message": "success", "data": { "id": 1, "username": "admin", "role": "admin", "navPrefs": null, "avatar": "a03" } }
```

## 4. 登出

### POST /api/v1/auth/logout

吊销当前会话(需认证)。响应 `data`:

```json
{ "ok": true }
```

审计:`auth.logout`。

## 5. 我的登录设备

### GET /api/v1/auth/sessions

本人未吊销会话列表(需认证),按 `lastSeenAt` 降序;`current=true` 标记调用方自身会话。

```json
{
  "code": 0, "message": "success",
  "data": [
    { "id": "b6c3…", "deviceType": "web", "deviceName": "办公电脑 Chrome", "createdAt": "2026-10-20T10:00:00+08:00", "lastSeenAt": "2026-10-20T10:30:00+08:00", "current": true },
    { "id": "91af…", "deviceType": "app", "deviceName": "Pixel 8", "createdAt": "2026-10-19T18:00:00+08:00", "lastSeenAt": "2026-10-20T09:00:00+08:00", "current": false }
  ]
}
```

## 6. 移除登录设备

### DELETE /api/v1/auth/sessions/:id

吊销本人会话(需认证);吊销当前会话也合法(等于登出)。`:id` 为会话 id(64 字符 hex)。非本人、不存在或已吊销 → 404 `会话不存在`。响应 `data`:

```json
{ "ok": true }
```

审计:`auth.device.revoke`。

## 7. 全站会话管理(admin-only)

### GET /api/v1/auth/admin/sessions?userId=

全部用户的未吊销会话(admin;普通用户 → 403)。条目在第 5 节结构上**额外带 `username`**;`userId` 可选,传则只看该用户;非法值 → 400 `非法的 userId`。

```json
{
  "code": 0, "message": "success",
  "data": [
    { "id": "b6c3…", "username": "admin", "deviceType": "web", "deviceName": "办公电脑 Chrome", "createdAt": "2026-10-20T10:00:00+08:00", "lastSeenAt": "2026-10-20T10:30:00+08:00", "current": true }
  ]
}
```

### DELETE /api/v1/auth/admin/sessions/:id

管理员吊销任意会话(admin;普通用户 → 403)。不存在或已吊销 → 404。响应 `data`: `{ "ok": true }`。审计:`auth.device.revoke`。

## 8. App 扫码接入面板(扫码挂起 + 网页端授权,两段式)

流程:网页端生成二维码 → App 扫码发起绑定(**请求挂起**,ticket 即刻消费)→ 网页端轮询 pending 并**弹窗授权** → 批准后 App 轮询拿到长期令牌。拒绝或超时则绑定失败,原二维码作废需重新生成。

### 第一步:POST /api/v1/auth/app-ticket

签发绑定 ticket(需认证):32 位 hex、一次性、有效期 300 秒、绑定签发用户(仅存内存,面板重启后需重新生成)。

```json
// 200
{ "code": 0, "message": "success", "data": { "ticket": "9f2c…(32 hex)", "expiresAt": "2026-10-20T10:05:00+08:00" } }
```

### 第二步:POST /api/v1/auth/app-bind

App 凭扫码所得 ticket 发起绑定(公开)。校验并**立即消费** ticket,创建 `pending` 绑定请求(**本步不建会话、不返回令牌**)。

请求体:

```json
{ "ticket": "9f2c…(32 hex)", "deviceName": "Pixel 8" }
```

响应:

```json
// 200
{ "code": 0, "message": "success", "data": { "bindId": "c3a9…(32 hex)", "status": "pending", "expiresAt": "2026-10-20T10:05:00+08:00" } }
// 400(ticket 无效/过期/已用,或签发用户已被禁用/删除)
{ "code": 400, "message": "二维码已失效,请重新生成", "data": null }
```

### 第三步:GET /api/v1/auth/app-bind/pending?ticket=

网页端轮询待授权请求(需认证,建议 2s 一次):返回**当前用户**该 ticket 下的 `pending` 请求,ticket 不存在或不属于当前用户 → 404。

```json
// 200(无请求时 requests 为空数组)
{ "code": 0, "message": "success", "data": { "requests": [ { "bindId": "c3a9…(32 hex)", "deviceName": "Pixel 8", "requestedAt": "2026-10-20T10:02:11+08:00" } ] } }
```

### 第四步:POST /api/v1/auth/app-bind/:bindId/decision

网页端授权决策(需认证):请求须为 `pending` 且所属 ticket 属于当前用户(否则 404,不泄露存在性)。`approve=true` → 为发起设备创建 `deviceType=app` 的会话并置 `approved` 载荷;`approve=false` → 置 `denied`(原二维码已消费,绑定终止)。

```json
// 请求
{ "approve": true }
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
```

### 第五步:GET /api/v1/auth/app-bind/:bindId

App 轮询绑定结果(公开,建议 2s 一次)。`status` 取值:`pending` / `approved` / `denied` / `expired`。`approved` 时 `data` 附登录载荷并**立即消费**——此后对该 bindId 的轮询一律返回 `{ "status": "expired" }`;未知 bindId 同样返回 200 `{ "status": "expired" }`(不泄露存在性)。`pending` 超过 `expiresAt` 自动转 `expired`。

```json
// pending
{ "code": 0, "message": "success", "data": { "status": "pending" } }
// approved(仅首次轮询返回,载荷立即消费)
{ "code": 0, "message": "success", "data": { "status": "approved", "token": "eyJhbGciOi...", "username": "admin", "role": "admin", "sessionId": "5bd1…" } }
// denied / expired(超时、已消费、未知 bindId)
{ "code": 0, "message": "success", "data": { "status": "denied" } }
{ "code": 0, "message": "success", "data": { "status": "expired" } }
```

审计:批准 `auth.app.bind`、拒绝 `auth.app.deny`(detail 含设备名)。批准即创建 `auth_sessions` 记录,**已授权设备随之可见于「登录设备」与 admin「全站会话管理」**,可随时吊销。

## 9. App 扫码确认网页端登录(三步)

网页端展示二维码 → App 扫码确认 → 网页端轮询取令牌。

### 第一步:POST /api/v1/auth/qr-login

网页端发起(公开):创建二维码标识 `qrId`(32 位 hex,有效期 180 秒),并记住请求体中的 `deviceName`(确认建会话时使用)。

```json
// 请求
{ "deviceName": "Chrome 浏览器" }
// 200
{ "code": 0, "message": "success", "data": { "qrId": "7ad9…(32 hex)", "expiresAt": "2026-10-20T10:03:00+08:00" } }
```

### 第二步:POST /api/v1/auth/qr-login/:qrId/confirm

App 扫码确认(需认证):仅 `waiting` 且未过期可确认(已确认/已过期/未知 qrId → 400 `二维码已失效,请重新扫码`);确认后为**扫码用户**创建 `deviceType=web` 的会话(设备名用第一步存的)。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true, "deviceName": "Chrome 浏览器" } }
// 400
{ "code": 400, "message": "二维码已失效,请重新扫码", "data": null }
```

审计:`auth.qr.confirm`。

### 第三步:GET /api/v1/auth/qr-login/:qrId

网页端轮询(公开,建议 2s 一次)。`status` 取值:`waiting` / `scanned` / `confirmed` / `expired`。`confirmed` 时 `data` 附登录载荷并**立即消费**——此后对该 qrId 的轮询一律返回 `{ "status": "expired" }`;未知 qrId 同样返回 200 `{ "status": "expired" }`(不泄露存在性)。

```json
// waiting
{ "code": 0, "message": "success", "data": { "status": "waiting" } }
// confirmed(仅首次轮询返回,载荷立即消费)
{ "code": 0, "message": "success", "data": { "status": "confirmed", "token": "eyJhbGciOi...", "username": "bob", "role": "user", "sessionId": "c8e2…" } }
// expired(超时/已消费/未知 qrId)
{ "code": 0, "message": "success", "data": { "status": "expired" } }
```

## 已知限制

- ticket 与扫码状态机为内存态:面板重启后未消费的 ticket/二维码全部失效(需网页端重新生成,契约允许)。
- 防滥用上限:`app-ticket`、`qr-login` 与 `app-bind` 挂起请求的未消费内存条目各有 **256 条上限**,超限新建返回 `429`(提示稍后再试;消费、决策或过期清扫后自动腾位)。
- App 绑定挂起请求在 `expiresAt`(≈ ticket 剩余有效期)后自动转 `expired` 并清理;网页端未及时授权时 App 端按超时提示,需重新生成二维码。
- `confirmed` 二维码载荷在 `expiresAt` 起的 **10 分钟宽限期**内可被轮询消费(轮询间隔 2s,正常使用无感);超期仍未消费的条目按 `expired` 处理并从内存清理(条目内含有效令牌,不可永久驻留)。
- 令牌无限期有效,是否有效完全以服务端会话为准(可随时吊销);不再有过期重登,只在吊销/改密后需重新登录。
- `GET /auth/qr-login/:qrId` 的 `confirmed` 载荷仅首个轮询消费方可见,网页端应轮询后立即持久化令牌。
