package service

import (
	"fmt"
	"path/filepath"
	"strings"

	"litepanel/internal/model"
)

// Caddy 默认端口(与默认一致时不输出全局块)。
const (
	caddyDefaultHTTPPort  = 80
	caddyDefaultHTTPSPort = 443
)

// importLine 主文件的站点聚合 import 行(v2 布局标记,存量迁移据此判断)。
const importLine = "import sites/*.conf"

// disabledSiteConf 停用站点的占位内容(import 通配仍会加载该文件,注释不产生任何指令)。
const disabledSiteConf = "# 站点已停用\n"

// WafGenContext WAF 注入上下文(Caddyfile 生成用;nil=不注入任何 coraza_waf 内容)。
// 由 WafService 按生效判定(全局开 && 插件可用 && 存在 enabled+Waf.Enabled 站点)构造,
// 插件不可用时返回 nil 降级(站点照常服务,否则 caddy validate 失败全站挂)。
type WafGenContext struct {
	AuditDir string // <DataDir>/caddy/waf,SecAuditLog 落盘目录
}

// SiteActive 单站点 WAF 是否生效(上下文激活 && 站点已开)。
func (w *WafGenContext) SiteActive(site *model.Site) bool {
	return w != nil && site.Waf != nil && site.Waf.Enabled
}

// GenerateMainCaddyfile 生成主 Caddyfile(纯函数,v2 布局):
//   - 端口与默认不同时全局块含 { http_port X / https_port Y }
//   - wafActive(全局 WAF 生效)时全局块含 order coraza_waf first
//     (端口为默认且 wafActive 时,全局块只含 order 行;两者皆无则不输出全局块)
//   - 恒输出 import sites/*.conf(站点配置聚合自 <DataDir>/caddy/sites/site-<ID>.conf)
func GenerateMainCaddyfile(sites []model.Site, httpPort, httpsPort int, wafActive bool) string {
	parts := make([]string, 0, 2)
	var lines []string
	if httpPort != caddyDefaultHTTPPort || httpsPort != caddyDefaultHTTPSPort {
		lines = append(lines, fmt.Sprintf("\thttp_port %d", httpPort), fmt.Sprintf("\thttps_port %d", httpsPort))
	}
	if wafActive {
		lines = append(lines, "\torder coraza_waf first")
	}
	if len(lines) > 0 {
		parts = append(parts, "{\n"+strings.Join(lines, "\n")+"\n}")
	}
	parts = append(parts, importLine)
	return strings.Join(parts, "\n\n") + "\n"
}

// GenerateSiteConf 生成单个站点的 .conf 内容(纯函数):
//   - enabled=false → "# 站点已停用\n" 占位
//   - enabled=true  → 主站点地址块(见 caddySiteBlock)+ host 型重定向的额外站点块(自动拼 {uri})
//
// upstream 字段应已由调用方解析(指向 docker 应用时替换为 127.0.0.1:<host 端口>);
// waf 为 WAF 注入上下文(nil 或站点未开 → 不注入任何 coraza_waf 内容)。
func GenerateSiteConf(site *model.Site, phpFPMAddr, siteLogDir string, waf *WafGenContext) string {
	if !site.Enabled {
		return disabledSiteConf
	}
	blocks := []string{caddySiteBlock(site, phpFPMAddr, siteLogDir, waf)}
	for _, r := range site.Redirects {
		if r.Enabled && r.Type == siteRedirectHost && r.From != "" && r.To != "" {
			// host 型重定向:额外站点块,目标自动拼 {uri}(站点块外)
			blocks = append(blocks, fmt.Sprintf("%s {\n\tredir %s{uri} %d\n}", r.From, r.To, r.Code))
		}
	}
	return strings.Join(blocks, "\n") + "\n"
}

// caddySiteBlock 生成单个站点主地址块。地址条目(IP:端口 / :端口)强制 http:// 前缀,域名条目按 httpsMode。
// 站点块内按需注入 v0.8 功能(未启用的功能不输出任何行):
// WAF 生效时在 log 指令之后注入 coraza_waf 块(order first,先于全部匹配/响应指令)→
// 访问限制(@acl_deny + respond 403)→ 防盗链(@hotlink_* 三组 matcher)→ path 型重定向(redir)
// → 伪静态(模板/自定义逐行缩进一层)→ root(含运行目录)→ php_fastcgi(含 open_basedir)
// → 路径反代(handle 块)→ file_server(含 index)/ reverse_proxy。
func caddySiteBlock(site *model.Site, phpFPMAddr, siteLogDir string, waf *WafGenContext) string {
	addrs := make([]string, 0, len(site.Domains))
	for _, d := range site.Domains {
		if isSiteAddrEntry(d) {
			d = "http://" + d // 地址条目无法签证书,强制 http://
		} else if site.HTTPSMode == model.SiteHTTPSModeHTTP {
			d = "http://" + d
		}
		addrs = append(addrs, d)
	}
	var body []string
	if site.HTTPSMode == model.SiteHTTPSModeManual {
		body = append(body, fmt.Sprintf("tls %s %s", site.CertPath, site.KeyPath))
	}
	body = append(body, "encode gzip")
	if siteLogDir != "" {
		logFile := filepath.Join(siteLogDir, fmt.Sprintf("site-%d.log", site.ID))
		body = append(body, fmt.Sprintf("log {\n\t\toutput file %s {\n\t\t\troll_size 10mb\n\t\t\troll_keep 3\n\t\t}\n\t\tformat json\n\t}", logFile))
	}
	// WAF(全局生效 + 站点已开时注入;插件不可用 → waf=nil 降级不注入)
	if waf.SiteActive(site) {
		body = append(body, wafFragment(site.ID, site.Waf.Mode, waf.AuditDir))
	}
	// v0.8 访问限制(allow/deny)
	if frag := aclFragment(site.AccessCtl); frag != "" {
		body = append(body, frag)
	}
	// v0.8 防盗链
	if site.Hotlink != nil && site.Hotlink.Enabled && len(site.Hotlink.Domains) > 0 {
		body = append(body, hotlinkFragments(site.Hotlink)...)
	}
	// v0.8 path 型重定向(前缀语义:来源统一归一为 <prefix>*,同时覆盖路径本身与全部子路径)
	for _, r := range site.Redirects {
		if r.Enabled && r.Type == siteRedirectPath && r.From != "" && r.To != "" {
			body = append(body, fmt.Sprintf("redir %s %s %d", pathRedirectMatcher(r.From), r.To, r.Code))
		}
	}
	// v0.8 伪静态(模板/自定义,逐行缩进一层注入)
	if frag := rewriteFragment(site); frag != "" {
		body = append(body, frag)
	}
	if site.Mode == model.SiteModeStatic {
		// v0.8 运行目录:root * <Root> 或 root * <Root>/<RunDir>
		body = append(body, fmt.Sprintf("root * %s", siteRunRoot(site)))
		if site.Type == model.SiteTypePHP {
			body = append(body, phpFastcgiDirective(site, phpFPMAddr, siteLogDir))
		}
		// v0.8 路径反代(handle 块,先于兜底 file_server)
		body = append(body, proxyRuleFragments(site.ProxyRules)...)
		body = append(body, fileServerDirective(site))
	} else {
		body = append(body, proxyRuleFragments(site.ProxyRules)...)
		body = append(body, fmt.Sprintf("reverse_proxy %s", site.Upstream))
	}
	return fmt.Sprintf("%s {\n\t%s\n}", strings.Join(addrs, ", "), strings.Join(body, "\n\t"))
}

// 重定向类型
const (
	siteRedirectHost = "host"
	siteRedirectPath = "path"
)

// pathRedirectMatcher path 型重定向统一前缀匹配:/old、/old/、/old/* 都归一为 /old*,
// 保证「前缀跳转」语义(来源路径本身与其全部子路径都重定向)。
func pathRedirectMatcher(from string) string {
	prefix := strings.TrimSuffix(from, "*")
	prefix = strings.TrimSuffix(prefix, "/")
	return prefix + "*"
}

// siteRunRoot 站点运行根目录:root 或 root/runDir(runDir 已校验:不以 / 开头、不含 ..)。
func siteRunRoot(site *model.Site) string {
	if site.RunDir == "" {
		return site.Root
	}
	return filepath.Join(site.Root, site.RunDir)
}

// indentBlock 片段注入站点块用:除首行外每行加一层缩进(站点块 body 以 \t 连接,首行缩进由拼接处提供)。
func indentBlock(s string) string {
	return strings.ReplaceAll(s, "\n", "\n\t")
}

// aclFragment 访问限制片段(设计第三节冻结格式):
//   - allow(白名单):@acl_deny { not remote_ip <ips...> } → respond 403(拒绝白名单之外的访问)
//   - deny(黑名单):@acl_deny { remote_ip <ips...> } → respond 403
//   - off / 未设置 / IP 列表为空 → 不输出
func aclFragment(acl *model.SiteAccessCtl) string {
	if acl == nil || acl.Mode == "off" || len(acl.IPs) == 0 {
		return ""
	}
	notPrefix := ""
	if acl.Mode == "allow" {
		notPrefix = "not "
	}
	return fmt.Sprintf("@acl_deny {\n\t\t%sremote_ip %s\n\t}\n\trespond @acl_deny 403", notPrefix, strings.Join(acl.IPs, " "))
}

// wafFragment WAF 注入片段(spike 验证过的冻结格式,定制 Caddy 内嵌 coraza-caddy):
// load_owasp_crs 装载内嵌 OWASP CRS v4;directives 为单字符串参数(Caddyfile 反引号块,
// 内容不得出现反引号);SecRuleEngine 按站点模式取 On(blocking)/ DetectionOnly(detection);
// SecAuditLog 落盘 <auditDir>/audit-site-<ID>.log(JSON 行,采集器据此入库)。
func wafFragment(siteID uint, mode, auditDir string) string {
	engine := "DetectionOnly"
	if mode == model.WafModeBlocking {
		engine = "On"
	}
	auditLog := filepath.Join(auditDir, fmt.Sprintf("audit-site-%d.log", siteID))
	return "coraza_waf {\n" +
		"\t\tload_owasp_crs\n" +
		"\t\tdirectives `\n" +
		"\t\t\tInclude @coraza.conf-recommended\n" +
		"\t\t\tInclude @crs-setup.conf.example\n" +
		"\t\t\tInclude @owasp_crs/*.conf\n" +
		"\t\t\tSecRuleEngine " + engine + "\n" +
		"\t\t\tSecAuditEngine RelevantOnly\n" +
		"\t\t\tSecAuditLogRelevantStatus \".*\"\n" +
		"\t\t\tSecAuditLog " + auditLog + "\n" +
		"\t\t\tSecAuditLogFormat JSON\n" +
		"\t\t`\n" +
		"\t}"
}

// hotlinkFragments 防盗链片段(设计第三节冻结格式):domains 非空时恒输出第一组 matcher;
// allowEmpty=false 追加二、三组(拒绝空 Referer 与空白 Referer)。
// 域名转正则时转义 ".";*. 前缀通配由 ([a-z0-9-]+\.)* 天然覆盖(填裸域即可匹配子域 Referer)。
func hotlinkFragments(h *model.SiteHotlink) []string {
	if h == nil || len(h.Domains) == 0 {
		return nil
	}
	extArgs := make([]string, 0, len(h.Exts))
	for _, e := range h.Exts {
		extArgs = append(extArgs, "*."+e)
	}
	patterns := make([]string, 0, len(h.Domains))
	for _, d := range h.Domains {
		patterns = append(patterns, strings.ReplaceAll(d, ".", "\\."))
	}
	referer := fmt.Sprintf("^https?://([a-z0-9-]+\\.)*(%s)(:[0-9]+)?(/|$)", strings.Join(patterns, "|"))
	pathLine := "\t\tpath " + strings.Join(extArgs, " ")
	frags := []string{fmt.Sprintf("@hotlink_ref {\n%s\n\t\tnot header_regexp referer %s\n\t}\n\trespond @hotlink_ref 403", pathLine, referer)}
	if !h.AllowEmpty {
		frags = append(frags,
			fmt.Sprintf("@hotlink_absent {\n%s\n\t\tnot header referer *\n\t}\n\trespond @hotlink_absent 403", pathLine),
			fmt.Sprintf("@hotlink_blank {\n%s\n\t\theader_regexp referer ^$\n\t}\n\trespond @hotlink_blank 403", pathLine),
		)
	}
	return frags
}

// rewriteFragment 伪静态注入片段:模板内容或自定义内容,逐行缩进一层;未设置/模板未知 → 空串。
func rewriteFragment(site *model.Site) string {
	if site.RewriteName == "" {
		return ""
	}
	var content string
	if site.RewriteName == model.RewriteCustom {
		content = site.RewriteCustom
	} else {
		tpl, ok := rewriteTemplateByKey(site.RewriteName)
		if !ok {
			return ""
		}
		content = tpl.Content
	}
	content = strings.Trim(content, "\n")
	if strings.TrimSpace(content) == "" {
		return ""
	}
	return indentBlock(content)
}

// phpFastcgiDirective php 站点的 php_fastcgi 指令:
//   - siteLogDir 非空时为块形式,内嵌 env PHP_VALUE heredoc(独立 PHP 错误日志,兼容现状)
//   - OpenBasedir=true 时块内追加 env PHP_ADMIN_VALUE "open_basedir=<runRoot>:/tmp:<siteLogDir>"
//   - siteLogDir 为空但 OpenBasedir=true 时也输出块形式(仅含 PHP_ADMIN_VALUE 行)
//   - 两者皆无 → 单行 php_fastcgi <addr>(兼容旧行为)
func phpFastcgiDirective(site *model.Site, phpFPMAddr, siteLogDir string) string {
	adminLine := ""
	if site.OpenBasedir {
		adminLine = fmt.Sprintf("\t\tenv PHP_ADMIN_VALUE \"open_basedir=%s:/tmp:%s\"", siteRunRoot(site), siteLogDir)
	}
	if siteLogDir == "" {
		if adminLine == "" {
			return fmt.Sprintf("php_fastcgi %s", phpFPMAddr)
		}
		return fmt.Sprintf("php_fastcgi %s {\n%s\n\t}", phpFPMAddr, adminLine)
	}
	// 每站点独立 PHP 错误日志:php_fastcgi 块内经 heredoc 注入多条 PHP_VALUE
	// (error_log 定向 / log_errors=1 / display_errors=0,防报错 HTML 泄露),caddy v2.11.7 实测有效。
	phpLog := filepath.Join(siteLogDir, fmt.Sprintf("site-%d-php.log", site.ID))
	elem := fmt.Sprintf("php_fastcgi %s {\n\t\tenv PHP_VALUE <<PHPERR\nerror_log=%s\nlog_errors=1\ndisplay_errors=0\nPHPERR", phpFPMAddr, phpLog)
	if adminLine != "" {
		elem += "\n" + adminLine
	}
	elem += "\n\t}"
	return elem
}

// proxyRuleFragments 路径反代片段:handle <path> { reverse_proxy <target> }(enabled 且字段齐全)。
func proxyRuleFragments(rules []model.SiteProxyRule) []string {
	var frags []string
	for _, r := range rules {
		if r.Enabled && r.Path != "" && r.Target != "" {
			frags = append(frags, fmt.Sprintf("handle %s {\n\t\treverse_proxy %s\n\t}", r.Path, r.Target))
		}
	}
	return frags
}

// fileServerDirective 默认文档:非空时 file_server 用块形式带 index 行;为空时单行 file_server。
func fileServerDirective(site *model.Site) string {
	if len(site.IndexDocs) > 0 {
		return fmt.Sprintf("file_server {\n\t\tindex %s\n\t}", strings.Join(site.IndexDocs, " "))
	}
	return "file_server"
}
