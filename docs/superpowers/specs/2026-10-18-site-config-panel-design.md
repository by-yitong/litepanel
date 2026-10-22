# 站点配置面板设计(v0.8)

宝塔式站点配置:站点列表行「配置」按钮打开大弹窗,左侧 11 项功能导航、右侧内容区,每页独立保存即时生效。后端从单文件 Caddyfile 迁移为每站独立 `.conf`(import 聚合),支持配置文件手改(RawMode)与 `caddy validate` 校验管线。

## 一、交互流程

- 入口:站点列表每行「编辑」按钮改为「配置」,打开 `SiteConfigDialog`(大弹窗,左侧 nav + 右侧内容,`max-w-5xl`、内容区约 70vh)。
- 每个功能页**独立保存**:只提交本页管理的字段(PUT 语义:未传字段不修改),保存成功 = 重新生成该站配置 → validate → 落盘 → reload。
- 新建站点仍用现有 `SiteDialog`(仅创建场景);`SiteDialog` 不再承担编辑。
- 弹窗头部:主域名 + 站点类型徽章 + 启用开关(调 `POST /sites/:id/operations`)。
- 共享权限(v0.7 矩阵):查看类页(网站日志、配置文件 GET)需 `view`;一切修改(PUT 站点字段、PUT 配置文件、启停)需 `manage`;无 manage 时表单页整页只读。
- RawMode 黄条:`site.rawMode=true` 时所有表单页顶部显示警告「配置文件被手动修改过,本页保存将覆盖手改并恢复面板生成」。

### 11 个功能页

| # | 页 | 表单字段/行为 |
|---|---|---|
| 1 | 域名管理 | 域名列表(首项为主域名,可删非主项)、逐条添加、DNS 检测按钮(现有 `GET /sites/dns-check`);保存 → `PUT domains` |
| 2 | 网站目录 | 根目录(root,只读展示+可编辑)、运行目录(runDir,root 下相对子目录如 `public`)、防跨站开关(openBasedir,仅 php 站点显示);保存 → `PUT root/runDir/openBasedir` |
| 3 | 伪静态 | 模板下拉(无/通用单入口/WordPress/ThinkPHP/Laravel/Typecho/Discuz X3/自定义)、自定义文本框(选择自定义时显示);保存 → `PUT rewriteName/rewriteCustom` |
| 4 | 默认文档 | 有序 index 文件列表(增删/上下移);保存 → `PUT indexDocs` |
| 5 | 重定向 | 规则表(类型 host/path、来源、目标、301/302/307/308、启停、删除)+ 新增行;保存 → `PUT redirects` |
| 6 | 反向代理 | 上游区(proxy/docker 型站:upstream 编辑+应用选择,沿用 SiteDialog 逻辑);路径规则表(path 前缀 → target、启停、删除)+ 新增;保存 → `PUT upstream/proxyRules` |
| 7 | 防盗链 | 开关、Referer 白名单域名列表、空 Referer 放行开关、生效后缀列表;保存 → `PUT hotlink` |
| 8 | 访问限制 | 模式单选(关闭/白名单/黑名单)+ IP/CIDR 列表;保存 → `PUT accessCtl` |
| 9 | SSL | 现有三模式单选(auto/http/manual)+ manual 时证书/私钥路径;保存 → `PUT httpsMode/certPath/keyPath` |
| 10 | 配置文件 | `GET /sites/:id/config` 载入本站 .conf,等宽编辑器;「保存」→ `PUT {content}`(validate 失败报错不落盘);「恢复面板生成」→ `PUT {reset:true}`;显示配置文件绝对路径 |
| 11 | 网站日志 | 两个页签:访问日志 `GET /sites/:id/logs`(SSE)、PHP 错误日志 `GET /sites/:id/php-logs`(仅 type=php 显示页签);复用 `LogViewer` |

不做(明确排除):流量限制、防篡改、网站告警、子目录绑定、PHP 多版本。

## 二、数据模型(Site 表新增列,AutoMigrate 自动迁移)

```go
// v0.8 新增;Hotlink/AccessCtl 用指针,nil=未设置(生成时按 off 处理)
RunDir        string          `json:"runDir"`                                      // 运行目录(root 下相对子目录,清洗后不含 ".."、不以 / 开头)
OpenBasedir   bool            `json:"openBasedir"`                                 // 防跨站(仅 php 站点生效)
IndexDocs     []string        `json:"indexDocs" gorm:"serializer:json"`            // 默认文档(有序)
RewriteName   string          `json:"rewriteName" gorm:"size:32"`                  // ""|generic|wordpress|thinkphp|laravel|typecho|discuz_x3|custom
RewriteCustom string          `json:"rewriteCustom"`                               // rewriteName=custom 时的自定义 Caddy 指令(≤2000 字符)
Redirects     []SiteRedirect  `json:"redirects" gorm:"serializer:json"`            // ≤20 条
ProxyRules    []SiteProxyRule `json:"proxyRules" gorm:"serializer:json"`           // ≤20 条
Hotlink       *SiteHotlink    `json:"hotlink" gorm:"serializer:json"`
AccessCtl     *SiteAccessCtl  `json:"accessCtl" gorm:"serializer:json"`
RawMode       bool            `json:"rawMode"`                                     // 配置文件手改标记

type SiteRedirect struct {
    ID      uint   `json:"id"`
    Type    string `json:"type"`    // host | path
    From    string `json:"from"`    // path 型:以 / 开头的前缀(如 /old 或 /old/*);host 型:合法域名条目
    To      string `json:"to"`      // host 型:http(s):// 开头,不含 "{"/"}";path 型:任意非空目标
    Code    int    `json:"code"`    // 301|302|307|308
    Enabled bool   `json:"enabled"`
}
type SiteProxyRule struct {
    ID      uint   `json:"id"`
    Path    string `json:"path"`    // 以 / 开头、长度>1,前缀匹配以 * 结尾(如 /api/*)
    Target  string `json:"target"`  // host:port 或 http(s)://...
    Enabled bool   `json:"enabled"`
}
type SiteHotlink struct {
    Enabled    bool     `json:"enabled"`
    AllowEmpty bool     `json:"allowEmpty"` // true=放行空/缺失 Referer
    Domains    []string `json:"domains"`    // Referer 白名单域名,1..20
    Exts       []string `json:"exts"`       // 生效后缀,1..30,^[a-z0-9]{1,8}$;前端默认 jpg,jpeg,png,gif,webp,svg,mp4,mp3,zip,rar
}
type SiteAccessCtl struct {
    Mode string   `json:"mode"` // off | allow | deny
    IPs  []string `json:"ips"`  // 合法 IPv4/IPv6 或 CIDR,1..50
}
```

## 三、配置生成架构

### 文件布局

- `<DataDir>/caddy/Caddyfile`(主文件)= 全局块(仅端口≠80/443 时输出,现有逻辑)+ `import sites/*.conf`
- `<DataDir>/caddy/sites/site-<ID>.conf`:每站一个文件;`enabled=false` → 内容为 `# 站点已停用\n` 占位;删除站点时一并删除
- 目录:`sites` 目录必须存在(import 通配的前提)

### GenerateSiteConf(纯函数,单站 → .conf 内容)

站点块内按需注入(未启用的功能不输出任何行):

| 功能 | 生成片段 |
|---|---|
| 访问限制 allow | `@acl_deny {\n\t\tnot remote_ip <ips...>\n\t}\n\trespond @acl_deny 403` |
| 访问限制 deny | `@acl_deny {\n\t\tremote_ip <ips...>\n\t}\n\trespond @acl_deny 403` |
| 防盗链 | 三个独立 matcher 集(见下),`respond ... 403` |
| 重定向 path | `redir <prefix>* <to> <code>`(前缀语义:from 去尾部 `*` 与 `/` 后统一补 `*`,覆盖路径本身与全部子路径) |
| 重定向 host | **额外站点块**:`<from> {\n\tredir <to>{uri} <code>\n}`(自动拼 `{uri}`,站点块外) |
| 伪静态 | 模板/自定义内容逐行缩进一层注入 |
| 路径反代 | `handle <path> {\n\t\treverse_proxy <target>\n\t}` |
| 运行目录 | `root * <Root>` 或 `root * <Root>/<RunDir>` |
| 防跨站 | php_fastcgi 块内追加一行 `env PHP_ADMIN_VALUE "open_basedir=<runRoot>:/tmp:<siteLogDir>"` |
| 默认文档 | 非空时 file_server 用块形式:`file_server {\n\t\tindex <docs...>\n\t}` |
| 现有 | tls(manual)/ encode gzip / log 块 / php_fastcgi(PHP_VALUE heredoc)/ file_server / reverse_proxy 保持现状 |

防盗链 matcher 集(domains 非空时恒输出第一组;`allowEmpty=false` 时追加二、三组):

```
@hotlink_ref {
	path *.jpg *.png ...
	not header_regexp referer ^https?://([a-z0-9-]+\.)*(d1\.com|d2\.net)(:[0-9]+)?(/|$)
}
respond @hotlink_ref 403
@hotlink_absent {
	path *.jpg ...
	not header referer *
}
respond @hotlink_absent 403
@hotlink_blank {
	path *.jpg ...
	header_regexp referer ^$
}
respond @hotlink_blank 403
```

域名转正则时转义 `.`;`*.` 前缀通配由 `([a-z0-9-]+\.)*` 天然覆盖(用户填裸域即可匹配子域 Referer,文档中说明)。

### 变更管线(所有站点修改统一走)

1. 渲染该站新 .conf 内容
2. **validate**:组装全量到临时目录 `<caddyDir>/.validate-<rand>/`(主文件 + sites/ 全部副本,变更站用新内容),`caddy validate --config <dir>/Caddyfile --adapter caddyfile`;通过 → 原子落盘站点文件(与主文件,若变)→ `Reload()` → 清理临时目录;失败 → 返回带 stderr 摘要的错误,**不落盘**
3. caddy 二进制不存在(未安装/测试环境)→ 跳过 validate 直接落盘(与现状一致)
4. RawMode 语义:`RawMode=true` 的站点,`PUT /sites/:id`、enable/disable 均会**重新生成并覆盖**该站 .conf 且复位 `RawMode=false`(前端黄条已提示);`PUT /sites/:id/config {content}` 置 `RawMode=true`;`{reset:true}` 重生成并复位
5. 零启用站点:维持现有 Stop() 行为(占位文件写盘后停进程)

### 存量迁移

启动时(Recover 或服务构造后):主 Caddyfile 存在且不含 `import sites/` → 一次性迁移:写全部站点 .conf(按 DB 内容)、重写主文件、成功后置 Setting `caddy_layout = "v2"`;无 Caddyfile(未安装)不处理,首次 applyConfig 按新布局自然写入。迁移后 reload 须成功(站点不中断)。

## 四、伪静态模板(冻结内容,`service/rewrite_templates.go`)

`GET /sites/rewrite-templates` 返回如下 6 项(key/name/description/content);`custom` 不在列表,前端固定选项。

**generic / 通用单入口**(name:「通用单入口(PHP)」)
```
# 未命中静态文件时回退 index.php
@fallback {
	not path /index.php*
	not file
}
rewrite @fallback /index.php
```

**wordpress / WordPress**
```
# WordPress 固定链接
@fallback {
	not path /index.php*
	not path /wp-admin*
	not file
}
rewrite @fallback /index.php
```

**thinkphp / ThinkPHP**
```
# ThinkPHP PATHINFO 回退
@fallback {
	not path /index.php*
	not file
}
rewrite @fallback /index.php?s={path}&{query}
```

**laravel / Laravel**
```
# Laravel(运行目录设为 public)
@fallback {
	not path /index.php*
	not file
}
rewrite @fallback /index.php
```

**typecho / Typecho**
```
# Typecho 固定链接
@fallback {
	not path /index.php*
	not file
}
rewrite @fallback /index.php
```

**discuz_x3 / Discuz! X3**
```
# Discuz! X3 伪静态
@fallback {
	not path /index.php*
	not path /forum.php*
	not path /portal.php*
	not path /home.php*
	not path /archiver*
	not file
}
rewrite @fallback /index.php

@forumRewrite path_regexp forum ^/forum-(\w+)-([0-9]+)\.html$
rewrite @forumRewrite /forum.php?mod=forumdisplay&fid={re.forum.1}&page={re.forum.2}

@threadRewrite path_regexp thread ^/thread-([0-9]+)-([0-9]+)-([0-9]+)\.html$
rewrite @threadRewrite /forum.php?mod=viewthread&tid={re.thread.1}&extra=page%3D{re.thread.3}&page={re.thread.2}

@spaceRewrite path_regexp space ^/space-(username|uid)-(.+)\.html$
rewrite @spaceRewrite /home.php?mod=space&{re.space.1}={re.space.2}

@archiverRewrite path_regexp archiver ^/archiver/(fid|tid)-([0-9]+)\.html$
rewrite @archiverRewrite /archiver/index.php?action={re.archiver.1}&value={re.archiver.2}
```

## 五、API 契约(冻结)

### 扩展 PUT /api/v1/sites/:id

既有字段语义不变(指针,nil=不修改);新增可选字段,服务端校验失败 → 400:

```json
{
  "runDir": "public", "openBasedir": true,
  "indexDocs": ["index.php", "index.html"],
  "rewriteName": "wordpress", "rewriteCustom": "",
  "redirects":  [{ "id": 1, "type": "host", "from": "www.example.com", "to": "https://example.com", "code": 301, "enabled": true }],
  "proxyRules": [{ "id": 1, "path": "/api/*", "target": "127.0.0.1:3000", "enabled": true }],
  "hotlink":   { "enabled": true, "allowEmpty": false, "domains": ["example.com"], "exts": ["jpg", "png"] },
  "accessCtl": { "mode": "deny", "ips": ["1.2.3.4", "10.0.0.0/8"] }
}
```

- 成功:200 返回完整 Site(含全部新字段);随后重生成该站 .conf(validate+reload,RawMode 复位)
- 校验:见「二」各字段约束 + `rewriteName` 必须在模板集合或 ""/custom;`rewriteName=custom` 时 `rewriteCustom` 非空;redirect `to`(host 型)必须 `http(s)://` 开头且不含 `{`(生成器自动拼 `{uri}`)

### GET /api/v1/sites/:id/config

权限=站点可见者(view)。`{"content": "...", "rawMode": false, "path": "/abs/site-3.conf"}`;文件不存在 → 按 DB 即时渲染(不落盘)。

### PUT /api/v1/sites/:id/config

权限=manage。body 二选一:`{"content": "..."}`(手改,validate 通过才落盘,置 rawMode=true)或 `{"reset": true}`(重生成,rawMode=false)。成功:`{"ok": true, "rawMode": true, "content": "<最终内容>"}`;validate/reload 失败:500 带 stderr 摘要,不落盘。审计 `site.config`(detail:manual/reset)。

### GET /api/v1/sites/rewrite-templates

认证即可。`{"items": [{"key","name","description","content"}]}`(6 项,内容见「四」)。

错误码沿用现有约定(401/403/404/500);新增 400 场景全部返回中文校验消息。

## 六、后端校验规则汇总(validateRules 扩展)

- runDir:Trim "/" 后为空或不含 ".."、不以 / 开头;长度 ≤128
- indexDocs:每项 `^[A-Za-z0-9._-]+$`,1..10 项
- rewriteCustom:≤2000 字符
- redirects ≤20:code ∈ {301,302,307,308};path 型 from 以 / 开头、长度>1、无空白与 `{}`;host 型 from 过 validSiteEntry(域名或地址条目,与 §二「合法域名条目」一致)且不得与任何站点域名重复(caddy validate 兜底重复地址);to 非空(host 型另需 http(s):// 前缀、无 `{}`)
- proxyRules ≤20:path 以 / 开头、长度>1;target 非空
- hotlink.enabled 时:domains 1..20(逐项过域名校验)、exts 每项 `^[a-z0-9]{1,8}$`
- accessCtl.mode ∈ {off,allow,deny};非 off 时 ips 1..50,`net.ParseIP`/`net.ParseCIDR` 均需可解析

## 七、前端设计

- `components/sites/SiteConfigDialog.tsx`:大弹窗壳(header 状态行 + 左 nav + 右内容);nav 项带 lucide 图标
- `components/sites/config/` 目录:11 个 Pane 组件 + 共享 `types.ts`(PaneProps:`site: Site; canManage: boolean; onSaved: (site: Site) => void`)
- 每页独立保存,只提交本页字段(`updateSite(id, { ...仅本页字段 })`);成功后 `onSaved`(父级 invalidate sites 并同步弹窗内 site 状态)
- 列表行(SitesPage):「编辑」按钮替换为「配置」,打开 SiteConfigDialog;新建仍 SiteDialog;SiteDialog 去掉编辑分支
- 网站日志页:复用 `LogViewer`(SSE)与现有日志 URL;php 页签仅 `type=php`
- 配置文件页:`getSiteConfig` 载入 + 受控 textarea(等宽、可复制);保存/恢复按钮 loading 态;错误展示后端 stderr 摘要
- 性能:Pane 按 memo 化、回调稳定(useCallback)、弹窗关闭即卸载内容;沿用项目现有 UI 组件与 blue accent,不引新依赖,遵守 Hallmark(卡片分块)与 Vercel React 最佳实践
- api/types.ts:Site 扩展新字段(hotlink/accessCtl 可 null);api/client.ts 新增 `getSiteConfig` / `updateSiteConfig` / `rewriteTemplates`

## 八、测试要求(后端)

- `caddyfile_test.go`:GenerateSiteConf 每功能快照(六模板、redirect host/path、proxyRules、hotlink allowEmpty 两态、acl allow/deny、open_basedir、indexDocs、runDir、禁用占位);主文件 import 行与端口全局块
- 迁移:旧单文件布局 → v2(import + 每站文件 + Setting 标记)
- API 契约:PUT 新字段生效与校验失败 400;config GET/PUT(含 rawMode 翻转、reset);rewrite-templates
- `go build ./... && go test ./...` 全绿;文档同步:docs/api.md Sites 章节 + docs/api/website.md 新接口 + README v0.8 功能清单
