# WAF API 攻击防护(WAF)

基础前缀 `/api/v1/waf`,需认证(`Authorization: Bearer <jwt>`)。响应 envelope 与通用错误码见 [api.md](../api.md)。

**权限**:状态/配置读/事件列表/统计/站点防护列表(`GET /waf/sites`)所有登录用户可读(事件与统计按站点归属/共享过滤);`PUT /waf/config` 与 `DELETE /waf/events` 为 **admin-only**(普通用户 → 403 `需要管理员权限`);`PUT /waf/sites` 登录即可,**逐站校验 manage 权限**(无权限站点按 skipped 返回,不整体 403)。

## 机制说明

WAF 基于**定制 Caddy 二进制**内嵌的 Coraza 插件(指令 `coraza_waf`,模块 ID `http.handlers.waf`,内嵌 OWASP CRS v4)。部署脚本分发的定制二进制自带插件;官方二进制不含。

- **生效判定**:`全局开关(WafConfig.Enabled) && 插件可用 && 站点开启(site.Waf.Enabled)`,三者同时满足才向该站点 Caddyfile 注入 `coraza_waf` 块
- **降级**:插件不可用(官方 Caddy / 未安装)时不注入任何 WAF 内容,站点照常服务(否则 `caddy validate` 失败会导致全站宕机)
- **插件探测**:`GET /waf/status` 每次实时执行 `<caddy> list-modules`,输出包含 `http.handlers.waf` 即可用(不缓存)
- **配置热加载**:全局配置与站点配置变更后走统一 applyConfig 管线(渲染 → `caddy validate` → 落盘 → reload)
- **事件采集**:后台采集器每 2s 扫描 `<DataDir>/caddy/waf/audit-site-<ID>.log`(Coraza 审计日志,JSON 行),解析入库;按 `txId` 唯一索引去重(面板重启后从头重读不重复);每小时清理 90 天前事件

## 数据模型

### WafConfig 全局配置(单行表)

```json
{ "id": 1, "enabled": true, "defaultMode": "detection", "updatedAt": "2026-10-23T19:30:00+08:00" }
```

| 字段 | 类型 | 说明 |
|---|---|---|
| enabled | bool | 全局开关;关闭时全部站点不注入 WAF |
| defaultMode | string | 全局默认模式 `detection`(仅记录)/ `blocking`(拦截);站点模式在 `site.waf.mode` 单独设置 |

### SiteWaf 站点级配置(Site.waf,`null`=未设置=关闭)

```json
{ "enabled": true, "mode": "blocking" }
```

经 `PUT /api/v1/sites/:id` 修改(整体替换,未提供不修改);`mode` 非 `detection`/`blocking` → 400 `不支持的 WAF 模式: <值>`。

### WafEvent 攻击事件(采集器入库)

```json
{
  "id": 1,
  "txId": "BCEHwycWlecSQVAc",
  "siteId": 3,
  "siteName": "example.com",
  "clientIp": "1.2.3.4",
  "method": "GET",
  "uri": "/?id=1%27%20OR%20%271%27%3D%271",
  "ruleIds": [942100, 949110],
  "category": "sqli",
  "action": "blocked",
  "detail": "SQL Injection Attack Detected via libinjection Matched Data: s&sos found within ARGS:id: 1' OR '1'='1",
  "createdAt": "2026-10-23T19:37:16+08:00"
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| txId | string | Coraza transaction id(唯一,防重复入库) |
| siteId / siteName | int / string | 站点 id 与主域名快照(站点已删除仍保留,名称留空) |
| clientIp / method / uri | string | 请求方信息;`uri` 截 512 字符 |
| ruleIds | int[] | 命中规则 ID(噪音规则 920350「Host header 为数字 IP」已过滤;仅剩噪音事件不入库) |
| category | string | `sqli`/`xss`/`rce`/`lfi`/`rfi`/`scanner`/`protocol`/`other`(按 attack tag 优先级取最高;未知 tag 归 `other`,原始 tag 保留在 detail) |
| action | string | `blocked`(拦截)/ `detected`(检测放行) |
| detail | string | 首条非噪音 message 的 msg + data 拼接,截 1024 字符 |
| createdAt | string | Coraza 审计日志时间(unix_timestamp 毫秒) |

## GET /api/v1/waf/status

WAF 当前状态(登录即可;`available` 实时探测,不缓存)。

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "available": true,
    "caddyRunning": true,
    "activeSites": 2,
    "globalEnabled": true,
    "defaultMode": "detection"
  }
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| available | bool | 定制 Caddy 是否内嵌 coraza_waf 插件(list-modules 探测) |
| caddyRunning | bool | Caddy 进程是否运行 |
| activeSites | int | WAF 生效站点数(全局开 && 插件可用 && 站点 enabled && site.waf.enabled) |
| globalEnabled | bool | 全局开关 |
| defaultMode | string | 全局默认模式 |

## GET /api/v1/waf/config

读取全局 WAF 配置(登录即可;首次访问自动创建默认行 `enabled=false, defaultMode=detection`)。

### 响应

```json
{ "code": 0, "message": "success", "data": { "id": 1, "enabled": false, "defaultMode": "detection", "updatedAt": "2026-10-23T19:00:00+08:00" } }
```

## PUT /api/v1/waf/config

更新全局配置(admin-only)。保存成功后走 applyConfig 管线热加载(重渲染全部站点 conf → validate → 落盘 → reload)。审计 `waf.config.update`。

### 请求

```json
{ "enabled": true, "defaultMode": "detection" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| enabled | bool | 是 | 全局开关 |
| defaultMode | string | 是 | `detection` / `blocking` |

### 响应

```json
{ "code": 0, "message": "success", "data": { "id": 1, "enabled": true, "defaultMode": "detection", "updatedAt": "2026-10-23T19:31:00+08:00" } }
```

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | `defaultMode` 非 detection/blocking(消息 `defaultMode 仅支持 detection/blocking`) |
| 403 | 非管理员 |
| 500 | 配置校验/热加载失败(caddy validate 或 reload 错误,带输出摘要) |

## GET /api/v1/waf/events

攻击事件分页列表(登录即可)。**非 admin 仅返回自己有权限的站点**(归属或被共享,与站点列表口径一致);admin 返回全部。按 id 倒序。

### 查询参数

| 参数 | 类型 | 默认 | 说明 |
|---|---|---|---|
| siteId | int | - | 按站点过滤(非 admin 传他人站点 → 空结果) |
| category | string | - | `sqli`/`xss`/`rce`/`lfi`/`rfi`/`protocol`/`scanner`/`other` |
| action | string | - | `blocked` / `detected` |
| ip | string | - | 精确匹配来源 IP |
| page | int | 1 | 页码 |
| pageSize | int | 20 | 每页条数,上限 100(非法值回退 20) |

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "items": [ { "id": 12, "txId": "BCEHwycWlecSQVAc", "siteId": 3, "siteName": "example.com", "clientIp": "1.2.3.4", "method": "GET", "uri": "/?id=1%27", "ruleIds": [942100, 949110], "category": "sqli", "action": "blocked", "detail": "SQL Injection Attack ...", "createdAt": "2026-10-23T19:37:16+08:00" } ],
    "total": 57,
    "page": 1,
    "pageSize": 20
  }
}
```

## DELETE /api/v1/waf/events

清空全部攻击事件(admin-only)。审计 `waf.events.clear`。

### 响应

```json
{ "code": 0, "message": "success", "data": null }
```

### 错误码

| HTTP | 场景 |
|---|---|
| 403 | 非管理员 |

## GET /api/v1/waf/stats

攻击统计(登录即可;非 admin 限自己可见站点)。TOP 均 5 条,统计范围近 N 天(含今日,按面板本地时区逐日聚合)。

### 查询参数

| 参数 | 类型 | 默认 | 说明 |
|---|---|---|---|
| days | int | 7 | `1` / `7` / `30`;其他值按默认 7 处理 |

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "today": { "events": 12, "blocked": 5, "detected": 7 },
    "series": [
      { "date": "2026-10-17", "events": 3, "blocked": 1 },
      { "date": "2026-10-23", "events": 12, "blocked": 5 }
    ],
    "topCategories": [ { "name": "sqli", "count": 8 }, { "name": "xss", "count": 4 } ],
    "topIps": [ { "ip": "1.2.3.4", "count": 6 } ],
    "topSites": [ { "siteId": 3, "name": "example.com", "count": 9 } ]
  }
}
```

| 字段 | 说明 |
|---|---|
| today | 今日计数(events/blocked/detected) |
| series | 近 N 天逐日计数(`date` 为 `YYYY-MM-DD`,events/blocked) |
| topCategories | 类别 TOP5(按次数降序) |
| topIps | 来源 IP TOP5 |
| topSites | 站点 TOP5(名称优先取站点现主域名,站点已删时用事件快照) |

## 站点级配置(WAF 开关)

站点 WAF 经 `PUT /api/v1/sites/:id` 的 `waf` 字段设置(见 [api.md](../api.md) Sites 章节):

```json
// 请求(整体替换,未提供不修改)
{ "waf": { "enabled": true, "mode": "blocking" } }
// 400 非法模式
{ "code": 400, "message": "不支持的 WAF 模式: off", "data": null }
```

生效后该站点 conf 注入(WAF 生效时):

```
coraza_waf {
	load_owasp_crs
	directives `
		Include @coraza.conf-recommended
		Include @crs-setup.conf.example
		Include @owasp_crs/*.conf
		SecRuleEngine On
		SecAuditEngine RelevantOnly
		SecAuditLogRelevantStatus ".*"
		SecAuditLog <DataDir>/caddy/waf/audit-site-<ID>.log
		SecAuditLogFormat JSON
	`
}
```

- `SecRuleEngine`:`mode=blocking` → `On`,`detection` → `DetectionOnly`
- 主 Caddyfile 全局块追加 `order coraza_waf first`(WAF 生效时)
- 删除站点时同步删除 `audit-site-<ID>.log`

## GET /api/v1/waf/sites

站点防护集中列表(P1.5「网站防护」一张表):viewer 可见站点的 WAF 状态与拦截计数。**权限**:所有登录用户;非 admin 仅返回自己可见站点(归属 + 被共享,与事件列表口径一致),admin 返回全部(含停用站点)。按站点 id 升序。

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "items": [
      {
        "id": 4,
        "name": "blog.com",
        "domains": ["blog.com", "120.46.214.182:702"],
        "type": "static",
        "siteEnabled": true,
        "shared": false,
        "canManage": true,
        "waf": { "enabled": true, "mode": "detection" },
        "blockedCount": 7,
        "eventCount": 15
      }
    ]
  }
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int | 站点 id |
| name | string | 主域名(`domains[0]`;空 domains 用 `站点#<id>`) |
| domains | string[] | 站点域名列表 |
| type | string | 站点类型(static/php/proxy/…) |
| siteEnabled | bool | 站点自身启停(`Site.Enabled`,区别于 WAF 开关) |
| shared | bool | 当前 viewer 是否被共享者(非归属人;admin 恒 false) |
| canManage | bool | 可否修改该站点 WAF(admin/归属人恒 true;被共享者按 `manage` 授权) |
| waf | object \| null | 站点级 WAF 配置 `{enabled,mode}`;未设置为 `null` |
| blockedCount | int | 累计拦截事件数(action=blocked;无事件为 0) |
| eventCount | int | 累计事件总数(无事件为 0) |

### 错误码

| HTTP | 场景 |
|---|---|
| 401 | 未认证 |
| 500 | 查询站点/统计事件失败 |

## PUT /api/v1/waf/sites

批量设置站点 WAF 配置(登录即可;**逐站校验 manage 权限**,单站开关=批量 of 1)。校验通过的站点整体替换 `site.waf` 并保存;有任一变更走一次 applyConfig 管线(**整批只热加载一次**),全部 skipped 时不触发。审计:每个 updated 站点一条 `waf.site.set`(`targetType=site`,detail 形如 `enabled=true,mode=blocking`)。

### 请求

```json
{ "ids": [4, 8], "waf": { "enabled": true, "mode": "blocking" } }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| ids | int[] | 是 | 站点 id 列表,非空且 ≤200 |
| waf | object | 是 | `{enabled, mode}` 整体替换;`mode` ∈ `detection`/`blocking` |

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": { "updated": 2, "skipped": [{ "id": 9, "reason": "forbidden" }] }
}
```

| 字段 | 说明 |
|---|---|
| updated | 成功更新的站点数 |
| skipped | 跳过列表:`id` + `reason`(`not_found` 站点不存在 / `forbidden` 无 manage 权限) |

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | `ids` 为空、`ids` 超过 200 个,或 `waf.mode` 非 detection/blocking(消息 `mode 仅支持 detection/blocking`) |
| 401 | 未认证 |
| 500 | 保存站点 / 配置校验 / 热加载失败(caddy validate 或 reload 错误,带输出摘要) |
