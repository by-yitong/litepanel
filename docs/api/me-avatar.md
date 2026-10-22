# 自定义头像 API(/api/v1/me/avatar、/api/v1/avatars/:file)

自定义头像的上传与读取。端点**登录即可**(无需 admin),未认证 → `401`。除成功读取返回文件字节本身外,响应 envelope 与全局一致。

与预设头像(v0.14,见 [me-profile.md](me-profile.md))并存:同一 `users.avatar` 字段三态——

| 态 | 取值示例 | 含义 |
|---|---|---|
| 默认 | `""` | 客户端按首字母渲染 |
| 预设键 | `a01`..`a12` | 客户端内置预设图 |
| 自定义路径 | `/api/v1/avatars/2.png` | 本接口上传,服务端存图 |

## 上传约束

- `mime` 仅允许 `image/png` / `image/jpeg` / `image/webp`,其余 → `400 不支持的头像格式`;
- `data` 为图片字节的 base64 编码(容忍空白字符与无 padding 的标准字母表),解码失败 → `400`;
- `data` 解码后为空 → `400 头像数据不能为空`;
- 解码后字节数 ≤ 256KB,超出 → `400 头像文件需 ≤ 256KB`;请求体整体上限 512KB(base64 后约 1.37 倍),超限 → `400`;
- 服务端不做重采样与裁剪(客户端压缩/缩放后上传),解码字节原样落盘;
- 固定存储为 `<数据目录>/avatars/<uid>.png`(`uid` = 当前登录用户 id):jpeg/webp 内容同样按该名落盘,重复上传覆盖,不产生垃圾文件;
- 写入 `users.avatar` 并对外返回的固定路径为 `/api/v1/avatars/<uid>.png`。

## POST /api/v1/me/avatar

上传自定义头像(登录即可)。

- 成功:图片落盘 + `users.avatar` 更新为返回路径(`/auth/me`、`GET /users` 等原样透出);记审计 `me.avatar`(`targetType=user`,`targetId=当前用户 id`,`targetName=用户名`);
- 目录创建/写文件/数据库失败 → `500`(统一 envelope)。

```json
// 请求
{ "data": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "mime": "image/png" }
// 200
{ "code": 0, "message": "success", "data": { "avatar": "/api/v1/avatars/2.png" } }
// 400 格式不支持
{ "code": 400, "message": "不支持的头像格式", "data": null }
// 400 base64 非法
{ "code": 400, "message": "头像数据 base64 解码失败", "data": null }
// 400 超过 256KB
{ "code": 400, "message": "头像文件需 ≤ 256KB", "data": null }
// 401 未登录
{ "code": 401, "message": "未认证", "data": null }
```

## GET /api/v1/avatars/:file

读取自定义头像(登录即可),返回文件字节本身,`Content-Type: image/png`。

- `:file` 仅接受 `<纯数字>.png`(即上传时的固定命名),其余(含 `../` 等穿越形、`abc.png` 等非数字名)一律 `404`;
- 文件不存在 → `404`(响应为统一 envelope `{"code":404,"message":"头像不存在","data":null}`)。

```json
// 404 文件名非法或不存在
{ "code": 404, "message": "头像不存在", "data": null }
// 401 未登录
{ "code": 401, "message": "未认证", "data": null }
```
