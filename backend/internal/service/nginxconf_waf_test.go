package service

import (
	"strings"
	"testing"

	"litepanel/internal/model"
)

// TestGenerateSiteConfWafMatrix WAF 注入矩阵:上下文 nil/站点关 → 不注入;blocking 含 403,detection 不含。
func TestGenerateSiteConfWafMatrix(t *testing.T) {
	site := &model.Site{
		ID: 3, Domains: []string{"waf.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:8080", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
		Waf: &model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking},
	}
	ctx := &SiteGenContext{SiteLogDir: "/data/logs/sites"}
	if got := GenerateSiteConf(site, "", ctx); strings.Contains(got, "limit_req") {
		t.Fatalf("WAF 上下文 nil 不应注入:\n%s", got)
	}
	ctx.Waf = &WafGenContext{}
	got := GenerateSiteConf(site, "", ctx)
	mustContain(t, got,
		"limit_req zone=litepanel_waf burst=20 nodelay;",
		"access_log /data/logs/sites/site-3.log litepanel_waf;",
		`set $waf_rule "1001";`,
		`set $waf_category "sqli";`,
		`if ($waf_rule != "") { return 403; }`,
	)
	// detection:记录不拦截
	site.Waf.Mode = model.WafModeDetection
	got = GenerateSiteConf(site, "", ctx)
	mustContain(t, got, "limit_req zone=litepanel_waf")
	mustNotContain(t, got, `if ($waf_rule != "") { return 403; }`)
	// 站点关
	site.Waf.Enabled = false
	if got := GenerateSiteConf(site, "", ctx); strings.Contains(got, "limit_req") {
		t.Fatalf("站点 WAF 关不应注入:\n%s", got)
	}
}

// TestWafGenContextSiteActive 上下文判定。
func TestWafGenContextSiteActive(t *testing.T) {
	ctx := &WafGenContext{}
	on := &model.Site{Waf: &model.SiteWaf{Enabled: true}}
	off := &model.Site{Waf: &model.SiteWaf{Enabled: false}}
	none := &model.Site{}
	if !ctx.SiteActive(on) || ctx.SiteActive(off) || ctx.SiteActive(none) {
		t.Fatal("SiteActive 判定不符")
	}
	var nilCtx *WafGenContext
	if nilCtx.SiteActive(on) {
		t.Fatal("nil 上下文不应激活")
	}
}
