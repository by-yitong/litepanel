# 按用户外观偏好 API

模式 / 主题色 / 背景图 / 卡片透明度 / 毛玻璃模糊，按用户隔离存储
（`users.appearance` JSON 列，NULL = 全默认）。全部端点登录即可（普通用户与管理员同权）。

## 外观对象

```json
{
  "mode": "dark",
  "accent": "#2563eb",
  "bgImage": "",
  "cardOpacity": 100,
  "blur": 0
}
```

| 字段 | 取值 | 默认 |
| --- | --- | --- |
| `mode` | `dark` \| `light` \| `system`（跟随操作系统） | `dark` |
| `accent` | `#rrggbb` 六位十六进制（存小写） | `#2563eb` |
| `bgImage` | 空串（无背景）\| `http(s)://` 外链（≤2048 字符）\| `/api/v1/backgrounds/<uid>.jpg`（上传） | `""` |
| `cardOpacity` | 整数 40~100（卡片/侧栏不透明度 %） | `100` |
| `blur` | 整数 0~24（毛玻璃模糊 px） | `0` |

## GET /api/v1/me/appearance

返回当前用户外观；未设置时返回全默认对象（非 null）。存量坏数据读取时规范化
（非法字段回落默认、数值钳制到合法区间）。

## PUT /api/v1/me/appearance

部分更新：请求体字段全可选，在现值（或默认）上合并后整体校验、保存，
返回合并后的完整外观。`bgImage: ""` 为清除背景。任一字段非法 → 400。
成功记审计 `me.appearance`。

## POST /api/v1/me/background

上传背景图（与头像同模式，base64 JSON）：

```json
{ "data": "<base64>", "mime": "image/jpeg" }
```

- `mime` 白名单：`image/png` | `image/jpeg` | `image/webp`，其余 400「不支持的背景图格式」
- 解码后 ≤ 8MB，超限 400「背景图文件需 ≤ 8MB」
- 按魔数嗅探实际类型，须与声明 `mime` 一致，否则 400「背景图内容与声明格式不一致」
- 落盘 `<DataDir>/backgrounds/<uid>.jpg`（固定名，重复上传覆盖），
  外观 `bgImage` 回写为 `/api/v1/backgrounds/<uid>.jpg`
- 成功返回 `{ "bgImage": "...", "appearance": { ... } }`，记审计 `me.background`

## DELETE /api/v1/me/background

清除背景：外观 `bgImage` 置空（外链与上传均清），上传文件一并删除；
返回清除后的完整外观，记审计 `me.background.clear`。

## GET /api/v1/backgrounds/:file

读取上传背景图（登录即可）。文件名仅允许 `<纯数字>.jpg`，其余（含穿越形）与
文件不存在一律 404 envelope。`Content-Type` 按文件魔数嗅探（落盘名恒 `.jpg`，
实际可能是 png/webp 字节），带 `Cache-Control: private, no-cache`。
前端以带 token 的 fetch 拉取后转 blob URL 作背景（CSS 背景无法携带 Authorization）。

## authMe 增量

`GET /api/v1/auth/me` 增量返回 `appearance`：未设置时为 `null`
（前端据此保留本地缓存 / 旧 `litepanel-theme` 键做迁移），已设置时为规范化对象。
