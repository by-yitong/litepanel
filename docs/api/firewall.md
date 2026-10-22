# Firewall API 防火墙

基础前缀 `/api/v1/firewall`,需认证(`Authorization: Bearer <jwt>`)。响应 envelope 与通用错误码见 [api.md](../api.md)。

**多用户(v0.6)**:`GET /firewall/status` 所有登录用户可读;`POST /firewall/enable` 与规则增删为 admin-only(普通用户 → 403 `需要管理员权限`)。

## 模式探测

后端按以下优先级探测(每次请求时探测):

| 条件 | mode | 说明 |
|---|---|---|
| 存在 `ufw` 二进制 | `ufw` | 完整支持:状态/启停/增删规则 |
| 无 `ufw` 但有 `iptables` | `iptables` | 恒 `enabled=true`;规则不持久化,返回 warning;不支持启停 |
| 都不存在 | `none` | 状态接口正常返回;写接口一律 400 |

两种模式的规则已归一为统一结构,前端无需区分解析。

## 规则结构

```json
{
  "index": 1,
  "port": 22,
  "proto": "tcp",
  "action": "allow",
  "from": "Anywhere",
  "comment": "SSH",
  "spec": "[ 1] 22/tcp    ALLOW IN    Anywhere"
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| index | int | ufw:编号;iptables:`iptables -S INPUT` 输出中的序号(1 起,仅展示,删除按规格) |
| port | int | 端口;无法归一为单一端口(如端口段 `1000:2000`)时为 `0` |
| proto | string | `tcp` / `udp`;无法确定时为空字符串 |
| action | string | `allow` / `deny`;无法解析的 iptables 行为 `other` |
| from | string | 来源;ufw 默认 `Anywhere`,iptables 默认 `0.0.0.0/0` |
| comment | string | ufw 规则注释,无则空字符串 |
| spec | string | 原始规则行(ufw numbered 行 / iptables `-A` 行),原样保留 |

## GET /api/v1/firewall/status

查询防火墙状态与规则列表。

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "mode": "ufw",
    "enabled": true,
    "rules": [
      { "index": 1, "port": 22, "proto": "tcp", "action": "allow", "from": "Anywhere", "comment": "", "spec": "[ 1] 22/tcp    ALLOW IN    Anywhere" },
      { "index": 3, "port": 443, "proto": "", "action": "deny", "from": "Anywhere", "comment": "", "spec": "[ 3] 443    DENY IN    Anywhere" }
    ]
  }
}
```

iptables 模式示例(恒启用 + warning):

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "mode": "iptables",
    "enabled": true,
    "rules": [
      { "index": 1, "port": 0, "proto": "", "action": "other", "from": "0.0.0.0/0", "comment": "", "spec": "-A INPUT -i lo -j ACCEPT" },
      { "index": 2, "port": 22, "proto": "tcp", "action": "allow", "from": "0.0.0.0/0", "comment": "", "spec": "-A INPUT -p tcp -m tcp --dport 22 -j ACCEPT" }
    ],
    "warning": "iptables 模式规则不持久化,重启后失效,建议安装 ufw"
  }
}
```

none 模式示例:

```json
{ "code": 0, "message": "success", "data": { "mode": "none", "enabled": false, "rules": [], "warning": "未检测到 ufw 或 iptables" } }
```

### 错误码

| HTTP | 场景 |
|---|---|
| 500 | ufw/iptables 命令执行失败(通常为面板进程无 root 权限) |

说明:ufw 模式解析 `ufw status numbered`,enabled 由输出首行 `Status: active` 判定;`(v6)` 重复行已过滤,仅保留 v4 规则。iptables 模式解析 `iptables -S INPUT`,仅展示 INPUT 链。

## POST /api/v1/firewall/enable

启用/停用防火墙。仅 ufw 模式支持(iptables 恒启用,none 未安装)。

### 请求

```json
{ "enabled": true }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| enabled | bool | 是 | `true` 启用,`false` 停用 |

### 响应

```json
{ "code": 0, "message": "success", "data": null }
```

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | 请求体非法 / iptables 模式(「iptables 模式无需启停」)/ none 模式(提示安装) |
| 500 | ufw 命令执行失败 |

底层命令:ufw 模式执行 `ufw --force enable` / `ufw --force disable`。

## POST /api/v1/firewall/rules

添加端口规则。

### 请求

```json
{ "action": "allow", "port": 22, "proto": "tcp", "comment": "SSH" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| action | string | 是 | `allow` / `deny` |
| port | int | 是 | 1-65535 |
| proto | string | 是 | `tcp` / `udp` |
| comment | string | 否 | 规则注释,仅 ufw 模式生效;iptables 模式忽略 |

### 响应

```json
{ "code": 0, "message": "success", "data": null }
```

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | 参数校验失败(action/proto/port 非法)/ none 模式(提示安装) |
| 500 | ufw/iptables 命令执行失败 |

底层命令:

- ufw:`ufw allow 22/tcp comment 'SSH'`(无 comment 时省略 comment 段;deny 同理)
- iptables:`iptables -I INPUT 1 -p tcp --dport 22 -j ACCEPT`(deny → `-j DROP`)

## DELETE /api/v1/firewall/rules

按规格删除端口规则(请求体携带规格,与 POST 同构,comment 忽略)。

### 请求

```json
{ "action": "allow", "port": 22, "proto": "tcp" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| action | string | 是 | `allow` / `deny`,须与添加时一致 |
| port | int | 是 | 1-65535 |
| proto | string | 是 | `tcp` / `udp` |

### 响应

```json
{ "code": 0, "message": "success", "data": null }
```

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | 参数校验失败 / 规则不存在 / none 模式(提示安装) |
| 500 | ufw 命令执行失败 |

底层命令:

- ufw:`ufw --force delete allow 22/tcp`(v4/v6 规则一起删除)
- iptables:`iptables -D INPUT -p tcp --dport 22 -j ACCEPT`,循环执行直到无匹配(清掉重复插入的同规格规则)

## 两模式差异汇总

| 能力 | ufw | iptables |
|---|---|---|
| 状态查询 | `Status: active` 判定 enabled | 恒 enabled=true |
| 启停 | 支持(`--force enable/disable`) | 400「iptables 模式无需启停」 |
| 添加规则 | `allow/deny <port>/<proto> [comment ...]` | `-I INPUT 1 ... -j ACCEPT/DROP` |
| 删除规则 | `--force delete <action> <port>/<proto>` | `-D` 循环删到无匹配 |
| 规则注释 | 支持 | 忽略(不写入) |
| 持久化 | ufw 自带 | 不持久化,重启失效(status 返回 warning) |
| from 默认值 | `Anywhere` | `0.0.0.0/0` |

注意事项:

- 所有命令以 10s 超时执行,输出合并 stdout/stderr。
- ufw 模式仅同步 v4 规则列表(v6 重复行已过滤)。
- iptables 模式仅管理 INPUT 链;无法归一化(如 `-i lo`、端口段)的行以 `action:"other"` + `spec` 原样展示,不可通过本接口删除。
