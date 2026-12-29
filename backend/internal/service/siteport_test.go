package service

import (
	"testing"

	"litepanel/internal/model"
)

// TestGenerateSiteConfCustomPorts 自定义监听端口:HTTP 主体/HTTPS/跳转块/host 重定向
// 均用站点端口;地址条目自带端口不受影响;默认端口站点仍走全局端口。
func TestGenerateSiteConfCustomPorts(t *testing.T) {
	// HTTP 模式:主体块 listen 自定义端口
	site := &model.Site{
		ID: 1, Domains: []string{"cdn.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:3000", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
		ListenPort: 8080, HttpsPort: 8443,
		Redirects: []model.SiteRedirect{
			{Enabled: true, Type: "host", From: "old.example.com", To: "https://cdn.example.com", Code: 301},
		},
	}
	got := GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got, "listen 8080;", "server_name cdn.example.com;", "server_name old.example.com;")
	mustNotContain(t, got, "listen 80;", "listen 8443")

	// manual HTTPS:HTTPS 块用 httpsPort,跳转块用 listenPort 且目标带 :httpsPort
	site.HTTPSMode = model.SiteHTTPSModeManual
	site.CertPath = "/etc/ssl/site.crt"
	site.KeyPath = "/etc/ssl/site.key"
	got = GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got,
		"listen 8443 ssl;",
		"listen 8080;",
		"return 301 https://$host:8443$request_uri;",
	)
	mustNotContain(t, got, "listen 443", "listen 80;")

	// 仅自定义 HTTPS 端口:跳转块仍监听全局 80,目标带自定义端口
	site.ListenPort = 0
	got = GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got, "listen 8443 ssl;", "listen 80;", "return 301 https://$host:8443$request_uri;")

	// 仅自定义 HTTP 端口:httpsPort=0 走全局 443,跳转目标不带端口
	site.ListenPort = 8080
	site.HttpsPort = 0
	got = GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got, "listen 443 ssl;", "listen 8080;", "return 301 https://$host$request_uri;")

	// 地址条目自带端口,不受自定义端口影响
	addr := &model.Site{
		ID: 2, Domains: []string{":9090"}, Type: model.SiteTypeStatic, Mode: model.SiteModeStatic,
		Root: "/srv/site", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true, ListenPort: 8080,
	}
	got = GenerateSiteConf(addr, "", &SiteGenContext{})
	mustContain(t, got, "listen :9090;")
	mustNotContain(t, got, "listen 8080;")
}

// TestSiteCustomPortValidation 端口范围/面板冲突/HTTP 与 HTTPS 同端口/全局异协议端口冲突。
func TestSiteCustomPortValidation(t *testing.T) {
	ws := newTestWebsiteService(t) // 面板端口 8899,全局 HTTP 80 / HTTPS 443
	create := func(domain string, mode string, listenPort, httpsPort int) (*model.Site, error) {
		return ws.CreateSite(nil, &model.Site{
			Domains: []string{domain}, Type: model.SiteTypeProxy, Upstream: "127.0.0.1:3000",
			HTTPSMode: mode, ListenPort: listenPort, HttpsPort: httpsPort, Enabled: true,
		})
	}

	assertSiteErr(t, 400, "监听端口 listenPort 须为 0(默认 80)或 1-65535",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeHTTP, 65536, 0); return err }())
	assertSiteErr(t, 400, "监听端口 listenPort 须为 0(默认 80)或 1-65535",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeHTTP, -1, 0); return err }())
	assertSiteErr(t, 400, "HTTPS 端口 httpsPort 须为 0(默认 443)或 1-65535",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeHTTP, 0, 70000); return err }())
	assertSiteErr(t, 400, "端口 8899 与面板端口冲突",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeHTTP, 8899, 0); return err }())
	assertSiteErr(t, 400, "端口 8899 与面板端口冲突",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeHTTP, 0, 8899); return err }())
	// auto/manual 时生效 HTTP 与 HTTPS 端口相同(显式相同 / 一侧命中另一侧默认值)
	assertSiteErr(t, 400, "监听端口与 HTTPS 端口不能相同: 8443",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeAuto, 8443, 8443); return err }())
	assertSiteErr(t, 400, "监听端口与 HTTPS 端口不能相同: 443",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeAuto, 443, 0); return err }())
	assertSiteErr(t, 400, "监听端口与 HTTPS 端口不能相同: 80",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeAuto, 0, 80); return err }())
	// 与全局默认 server 异协议端口重合
	assertSiteErr(t, 400, "监听端口 443 与全局 HTTPS 端口冲突",
		func() error { _, err := create("a.example.com", model.SiteHTTPSModeHTTP, 443, 0); return err }())
	assertSiteErr(t, 400, "HTTPS 端口 80 与全局 HTTP 端口冲突",
		func() error {
			_, err := create("a.example.com", model.SiteHTTPSModeManual, 8080, 80)
			return err
		}())

	// 合法:自定义双端口 auto 站点
	if _, err := create("ok.example.com", model.SiteHTTPSModeAuto, 8080, 8443); err != nil {
		t.Fatalf("自定义端口站点应创建成功: %v", err)
	}
}

// TestSiteDomainPortConflicts 占用按 (域名, 生效端口):同域名同端口冲突,
// 同域名不同端口、同端口不同域名允许;明文与 SSL 同端口跨站冲突;更新排除自身。
func TestSiteDomainPortConflicts(t *testing.T) {
	ws := newTestWebsiteService(t)
	create := func(domain string, mode string, listenPort, httpsPort int) (*model.Site, error) {
		return ws.CreateSite(nil, &model.Site{
			Domains: []string{domain}, Type: model.SiteTypeProxy, Upstream: "127.0.0.1:3000",
			HTTPSMode: mode, ListenPort: listenPort, HttpsPort: httpsPort, Enabled: true,
		})
	}

	first, err := create("dup.example.com", model.SiteHTTPSModeHTTP, 8080, 0)
	if err != nil {
		t.Fatalf("首个站点创建失败: %v", err)
	}
	// 同域名 + 同端口冲突
	assertSiteErr(t, 400, "域名已被站点 1 使用: dup.example.com",
		func() error { _, err := create("dup.example.com", model.SiteHTTPSModeHTTP, 8080, 0); return err }())
	// 同域名不同端口允许
	second, err := create("dup.example.com", model.SiteHTTPSModeHTTP, 9090, 0)
	if err != nil {
		t.Fatalf("同域名不同端口应允许: %v", err)
	}
	// 同端口不同域名允许
	if _, err := create("other.example.com", model.SiteHTTPSModeHTTP, 8080, 0); err != nil {
		t.Fatalf("同端口不同域名应允许: %v", err)
	}
	// 默认端口(80)与自定义端口同域名不冲突,但再建默认端口同域名冲突
	if _, err := create("dup.example.com", model.SiteHTTPSModeHTTP, 0, 0); err != nil {
		t.Fatalf("同域名默认端口应允许: %v", err)
	}
	assertSiteErr(t, 400, "域名已被站点 4 使用: dup.example.com",
		func() error { _, err := create("dup.example.com", model.SiteHTTPSModeHTTP, 0, 0); return err }())

	// auto 站点预留 httpsPort:同域名以该端口作 HTTP 监听冲突(协议占用)
	if _, err := create("tls.example.com", model.SiteHTTPSModeAuto, 8081, 8443); err != nil {
		t.Fatalf("auto 自定义端口站点创建失败: %v", err)
	}
	assertSiteErr(t, 400, "监听端口 8443 已被站点 5 的 HTTPS 监听占用",
		func() error { _, err := create("tls.example.com", model.SiteHTTPSModeHTTP, 8443, 0); return err }())
	// 不同域名同样不允许明文占用他人 SSL 端口
	assertSiteErr(t, 400, "监听端口 8443 已被站点 5 的 HTTPS 监听占用",
		func() error { _, err := create("plain.example.com", model.SiteHTTPSModeHTTP, 8443, 0); return err }())
	// 同域名同 httpsPort 冲突(主体端口不同也不行)
	assertSiteErr(t, 400, "域名已被站点 5 使用: tls.example.com",
		func() error { _, err := create("tls.example.com", model.SiteHTTPSModeAuto, 8082, 8443); return err }())
	// 不同域名同 httpsPort 允许(SNI 区分)
	if _, err := create("tls2.example.com", model.SiteHTTPSModeAuto, 8083, 8443); err != nil {
		t.Fatalf("不同域名同 HTTPS 端口应允许: %v", err)
	}

	// 更新排除自身:改备注不改端口不自冲突;改到他人同域名端口冲突;改到空闲端口成功
	remark := "x"
	if _, err := ws.UpdateSite(first, SiteUpdate{Remark: &remark}); err != nil {
		t.Fatalf("更新自身不应冲突: %v", err)
	}
	clash := 9090
	assertSiteErr(t, 400, "域名已被站点 2 使用: dup.example.com",
		func() error { _, err := ws.UpdateSite(first, SiteUpdate{ListenPort: &clash}); return err }())
	free := 10080
	updated, err := ws.UpdateSite(first, SiteUpdate{ListenPort: &free})
	if err != nil {
		t.Fatalf("更新到空闲端口应成功: %v", err)
	}
	if updated.ListenPort != 10080 {
		t.Fatalf("listenPort 未落库: %d", updated.ListenPort)
	}
	// 更新为 0 恢复默认,但默认端口已被同域名站点 4 占用 → 冲突
	zero := 0
	assertSiteErr(t, 400, "域名已被站点 4 使用: dup.example.com",
		func() error { _, err := ws.UpdateSite(second, SiteUpdate{ListenPort: &zero}); return err }())
}
