# 系统摘要 API(/api/v1/system/summary)

v0.16:移动端首页「系统信息」卡数据源,轻量系统摘要,**登录即可**(未认证 → `401`;普通用户与管理员均可访问)。响应 envelope 与全局一致。

与 admin-only 的 `/system/info` 不同:不含 DataDir / Docker 等运维信息,仅基础系统标识。

采集口径(best-effort,与 `/system/resources` 同风格):

- 单项采集失败一律降级零值/空串,**接口整体不返回 5xx**;
- `hostname`/`os`/`platform`/`platformVersion`/`kernel`/`bootTime`/`uptime` 来自 gopsutil `host.Info()`(与 `/system/info` 同源),采集失败为零值;
- `arch` 取 `runtime.GOARCH`;`panelVersion` 取面板版本号(与 `/system/info` 一致);
- `ip` 为主用出网口 IPv4:优先 `net.Dial("udp","8.8.8.8:80")` 的本端地址(UDP 不真正发包,失败继续),其次遍历网卡取第一个非 loopback 的 IPv4 地址,均失败为 `""`。

## GET /api/v1/system/summary

无请求参数。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": {
    "hostname": "myhost",
    "os": "linux",
    "platform": "debian",
    "platformVersion": "12",
    "kernel": "6.1.0-amd64",
    "arch": "amd64",
    "ip": "192.168.1.10",
    "bootTime": 1717000000,
    "uptime": 86400,
    "panelVersion": "0.7.3"
  }
}
// 401 未登录
{ "code": 401, "message": "未认证", "data": null }
```

## 响应字段

### data

| 字段 | 类型 | 说明 |
|---|---|---|
| hostname | string | 主机名(`host.Info`),拿不到为 `""` |
| os | string | 操作系统(如 `linux`),拿不到为 `""` |
| platform | string | 发行版(如 `debian`),拿不到为 `""` |
| platformVersion | string | 发行版版本(如 `12`),拿不到为 `""` |
| kernel | string | 内核版本(`host.Info` 的 `kernelVersion`),拿不到为 `""` |
| arch | string | CPU 架构(`runtime.GOARCH`) |
| ip | string | 主用出网口 IPv4;拿不到为 `""` |
| bootTime | uint64 | 开机时间(Unix 秒),拿不到为 0 |
| uptime | uint64 | 系统已运行秒数,拿不到为 0 |
| panelVersion | string | 面板版本号 |

## 错误码

| HTTP | 场景 |
|---|---|
| 401 | 未认证 / 令牌无效或过期 / 账号已禁用 |
