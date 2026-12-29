# WAF API 攻击防护(WAF)

基础前缀 `/api/v1/waf`,需认证(`Authorization: Bearer <jwt>`)。响应 envelope 与通用错误码见 [api.md](../api.md)。

**权限**:状态/配置读/事件列表/统计/站点防护列表(`GET /waf/sites`)所有登录用户可读(事件与统计按站点归属/共享过滤);`PUT /waf/config` 与 `DELETE /waf/events` 为 **admin-only**(普通用户 → 403 `需要管理员权限`);`PUT /waf/sites` 登录即可,**逐站校验 manage 权限**(无权限站点按 skipped 返回,不整体 403)。

## 机制说明

WAF 基于 Nginx 原生能力实现:**内置特征规则 + `limit_req` 限流**,不依赖任何第三方模块。规则以 `if` + 变量赋值形式注入站点 server 块,对请求 URI、参数、User-Agent、Referer 等做特征匹配(SQL 注入、XSS、命令执行、路径穿越、扫描器 UA、协议异常共 6 类,规则 ID 1001–1006),并以 `limit_req zone=litepanel_waf burst=20 nodelay` 做每 IP 限流(主配置定义 `limit_req_zone ... rate=10r/s`)。

> **与旧版的差距(重要)**:旧版 Caddy 方案内嵌 Coraza + OWASP CRS v4,是完整 WAF 引擎;Nginx 内置规则只是特征匹配 + 限流,**不等价**,覆盖面明显更小,可能误报/漏报。需要强防护请在前面再叠一层专业 WAF/CDN。

- **生效判定**:`全局开关(WafConfig.Enabled) && nginx 已安装 && 站点开启(site.Waf.Enabled)`,三者同时满足才向该站点 conf 注入 WAF 片段
- **模式**:`blocking` 命中返回 403;`detection` 仅记录放行
- **可用性探测**:`GET /waf/status` 的 `available` = nginx 是否已安装
- **配置热加载**:全局配置与站点配置变更后走统一 applyConfig 管线(渲染 → `nginx -t` → 落盘 → SIGHUP)
- **事件采集**:命中请求以 `litepanel_waf` JSON 格式写入站点访问日志 `dataDir/logs/sites/site-<ID>.log`;后台采集器每 2s 增量扫描该日志,解析带 `waf_rule` 的行入库,按 `txId`(nginx `$request_id`)唯一索引去重;每小时清理 90 天前事件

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
  "txId": "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6",
  "siteId": 3,
  "siteName": "example.com",
  "clientIp": "1.2.3.4",
  "method": "GET",
  "uri": "/?id=1%27%20OR%20%271%27%3D%271",
  "ruleIds": [1001],
  "category": "sqli",
  "action": "blocked",
  "detail": "uri 命中 sqli 特征",
  "createdAt": "2026-10-23T19:37:16+08:00"
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| txId | string | nginx `$request_id`(唯一,防重复入库;缺失时以站点/时间/IP 拼接) |
| siteId / siteName | int / string | 站点 id 与主域名快照(站点已删除仍保留,名称留空) |
| clientIp / method / uri | string | 请求方信息;`uri` 截 512 字符 |
| ruleIds | int[] | 命中规则 ID(1001 sqli / 1002 xss / 1003 rce / 1004 lfi / 1005 scanner / 1006 protocol) |
| category | string | `sqli`/`xss`/`rce`/`lfi`/`scanner`/`protocol`/`other`(多规则命中取优先级最高者,sqli 最高;未知归 `other`) |
| action | string | `blocked`(拦截)/ `detected`(检测放行) |
| detail | string | 命中说明(规则类别与命中位置),截 1024 字符 |
| createdAt | string | 访问日志行时间 |

## GET /api/v1/waf/status

WAF 当前状态(登录即可;`available` 实时探测,不缓存)。

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "available": true,
    "nginxRunning": true,
    "activeSites": 2,
    "globalEnabled": true,
    "defaultMode": "detection"
  }
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| available | bool | nginx 是否已安装(WAF 内置规则的前提) |
| nginxRunning | bool | Nginx 进程是否运行 |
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

更新全局配置(admin-only)。保存成功后走 applyConfig 管线热加载(重渲染全部站点 conf → `nginx -t` → 落盘 → SIGHUP)。审计 `waf.config.update`。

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
| 500 | 配置校验/热加载失败(nginx validate 或 reload 错误,带输出摘要) |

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
    "items": [ { "id": 12, "txId": "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6", "siteId": 3, "siteName": "example.com", "clientIp": "1.2.3.4", "method": "GET", "uri": "/?id=1%27", "ruleIds": [1001], "category": "sqli", "action": "blocked", "detail": "SQL Injection Attack ...", "createdAt": "2026-10-23T19:37:16+08:00" } ],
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

生效后该站点 conf 注入(WAF 生效时,示意):

```
# LitePanel WAF:内置特征规则 + 限流(不等价于 OWASP CRS)
limit_req zone=litepanel_waf burst=20 nodelay;
set $waf_rule "";
set $waf_category "";
# ... 6 类特征规则(if 匹配 URI/参数/UA/Referer,后命中覆盖先命中,sqli 优先级最高)
if ($waf_rule != "") {
    # blocking 模式:return 403;detection 模式:仅记录
}
access_log <DataDir>/logs/sites/site-<ID>.log litepanel_waf if=$waf_log;
```

- 命中行写入站点访问日志(`litepanel_waf` JSON 格式),采集器据此入库事件;`status=403` 记 `blocked`,否则 `detected`
- 删除站点时同步删除其访问日志(含 WAF 命中行)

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
| 500 | 保存站点 / 配置校验 / 热加载失败(nginx validate 或 reload 错误,带输出摘要) |
