package service

import (
	"strings"
	"testing"

	"litepanel/internal/model"
)

// wafTestSite 带 WAF 配置的 proxy 站点。
func wafTestSite(id uint, waf *model.SiteWaf) model.Site {
	s := site([]string{"waf.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true)
	s.ID = id
	s.Waf = waf
	return s
}

// TestGenerateMainCaddyfileWaf 主文件全局块:WAF 生效时含 order coraza_waf first;
// 端口默认且 WAF 生效时全局块只含 order 行;两者皆无时不输出全局块。
func TestGenerateMainCaddyfileWaf(t *testing.T) {
	sites := []model.Site{wafTestSite(1, nil)}

	if got := GenerateMainCaddyfile(sites, 80, 443, false); got != "import sites/*.conf\n" {
		t.Fatalf("默认端口无 WAF 不应有全局块:\n%s", got)
	}

	got := GenerateMainCaddyfile(sites, 80, 443, true)
	want := "{\n\torder coraza_waf first\n}\n\nimport sites/*.conf\n"
	if got != want {
		t.Fatalf("默认端口+WAF 全局块只应含 order 行:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	got = GenerateMainCaddyfile(sites, 8080, 8443, true)
	want = "{\n\thttp_port 8080\n\thttps_port 8443\n\torder coraza_waf first\n}\n\nimport sites/*.conf\n"
	if got != want {
		t.Fatalf("自定义端口+WAF 全局块不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	got = GenerateMainCaddyfile(sites, 8080, 8443, false)
	want = "{\n\thttp_port 8080\n\thttps_port 8443\n}\n\nimport sites/*.conf\n"
	if got != want {
		t.Fatalf("自定义端口无 WAF 不应含 order 行:\n%s", got)
	}
}

// TestGenerateSiteConfWafMatrix 站点 conf 注入矩阵:
// 上下文 nil(全局关/插件不可用)× 站点 WAF 开/关 → 恒不注入;
// 上下文激活 + 站点开 → 注入,SecRuleEngine 按模式取 On/DetectionOnly,SecAuditLog 路径正确。
func TestGenerateSiteConfWafMatrix(t *testing.T) {
	ctx := &WafGenContext{AuditDir: "/data/caddy/waf"}
	on := &model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking}
	detection := &model.SiteWaf{Enabled: true, Mode: model.WafModeDetection}
	off := &model.SiteWaf{Enabled: false, Mode: model.WafModeDetection}

	// 上下文 nil(全局关或插件不可用降级):站点开了也不注入,站点照常服务
	for name, waf := range map[string]*model.SiteWaf{"站点开": on, "站点关": off, "未设置": nil} {
		s := wafTestSite(3, waf)
		if got := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil); strings.Contains(got, "coraza_waf") {
			t.Fatalf("%s + 上下文 nil 不应注入 coraza_waf:\n%s", name, got)
		}
	}
	// 上下文激活 + 站点关/未设置:不注入
	for name, waf := range map[string]*model.SiteWaf{"站点关": off, "未设置": nil} {
		s := wafTestSite(3, waf)
		if got := GenerateSiteConf(&s, "127.0.0.1:9000", "", ctx); strings.Contains(got, "coraza_waf") {
			t.Fatalf("%s + 上下文激活不应注入:\n%s", name, got)
		}
	}
	// 停用站点:占位内容,不注入
	disabled := wafTestSite(3, on)
	disabled.Enabled = false
	if got := GenerateSiteConf(&disabled, "127.0.0.1:9000", "", ctx); strings.Contains(got, "coraza_waf") {
		t.Fatalf("停用站点不应注入:\n%s", got)
	}

	// 上下文激活 + blocking 站点:黄金断言(含 SecAuditLog 路径)
	s := wafTestSite(3, on)
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "", ctx)
	want := "waf.example.com {\n" +
		"\tencode gzip\n" +
		"\tcoraza_waf {\n" +
		"\t\tload_owasp_crs\n" +
		"\t\tdirectives `\n" +
		"\t\t\tInclude @coraza.conf-recommended\n" +
		"\t\t\tInclude @crs-setup.conf.example\n" +
		"\t\t\tInclude @owasp_crs/*.conf\n" +
		"\t\t\tSecRuleEngine On\n" +
		"\t\t\tSecAuditEngine RelevantOnly\n" +
		"\t\t\tSecAuditLogRelevantStatus \".*\"\n" +
		"\t\t\tSecAuditLog /data/caddy/waf/audit-site-3.log\n" +
		"\t\t\tSecAuditLogFormat JSON\n" +
		"\t\t`\n" +
		"\t}\n" +
		"\treverse_proxy 127.0.0.1:8080\n" +
		"}\n"
	if got != want {
		t.Fatalf("blocking 注入不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	// directives 反引号块内容不得再出现反引号(块首尾定界符除外,各恰一次)
	if strings.Count(got, "`") != 2 {
		t.Fatalf("directives 反引号块应恰一对:\n%s", got)
	}

	// detection 模式:SecRuleEngine DetectionOnly
	s = wafTestSite(4, detection)
	got = GenerateSiteConf(&s, "127.0.0.1:9000", "", ctx)
	if !strings.Contains(got, "SecRuleEngine DetectionOnly") {
		t.Fatalf("detection 站点应为 DetectionOnly:\n%s", got)
	}
	if !strings.Contains(got, "/data/caddy/waf/audit-site-4.log") {
		t.Fatalf("SecAuditLog 路径应按站点 ID 派生:\n%s", got)
	}
}

// TestGenerateSiteConfWafOrder 注入位置:log 块之后、aclFragment(@acl_deny)之前。
func TestGenerateSiteConfWafOrder(t *testing.T) {
	ctx := &WafGenContext{AuditDir: "/data/caddy/waf"}
	s := wafTestSite(5, &model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking})
	s.AccessCtl = &model.SiteAccessCtl{Mode: "deny", IPs: []string{"1.2.3.4"}}
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "/data/logs/sites", ctx)
	logIdx := strings.Index(got, "log {")
	wafIdx := strings.Index(got, "coraza_waf {")
	aclIdx := strings.Index(got, "@acl_deny")
	if logIdx < 0 || wafIdx < 0 || aclIdx < 0 {
		t.Fatalf("应同时含 log/coraza_waf/@acl_deny:\n%s", got)
	}
	if !(logIdx < wafIdx && wafIdx < aclIdx) {
		t.Fatalf("注入顺序应 log < coraza_waf < acl:\n%s", got)
	}
}

// TestWafGenContextSiteActive 上下文判定:激活上下文 + 站点开 → true;其余 false。
func TestWafGenContextSiteActive(t *testing.T) {
	ctx := &WafGenContext{AuditDir: "/d"}
	on := wafTestSite(1, &model.SiteWaf{Enabled: true, Mode: model.WafModeDetection})
	off := wafTestSite(1, &model.SiteWaf{Enabled: false, Mode: model.WafModeDetection})
	none := wafTestSite(1, nil)
	if !ctx.SiteActive(&on) {
		t.Fatal("激活上下文 + 站点开应为 true")
	}
	if ctx.SiteActive(&off) || ctx.SiteActive(&none) {
		t.Fatal("站点关/未设置应为 false")
	}
	var nilCtx *WafGenContext
	if nilCtx.SiteActive(&on) {
		t.Fatal("nil 上下文应恒 false")
	}
}
