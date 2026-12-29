package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// strPtr 字符串指针助手。
func strPtr(s string) *string { return &s }

// TestMigrateLegacyCaddy 存量 Caddy 目录存在时按站点数据生成 Nginx 配置,旧目录保留;幂等。
func TestMigrateLegacyCaddy(t *testing.T) {
	ws := newTestWebsiteService(t)
	if err := ws.DB.Create(&model.Site{
		Domains: []string{"on.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:8080", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := ws.DB.Create(&model.Site{
		Domains: []string{"off.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:8081", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: false,
	}).Error; err != nil {
		t.Fatal(err)
	}
	legacyDir := filepath.Join(ws.Cfg.DataDir, "caddy")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "Caddyfile"), []byte("# legacy\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ws.migrateLegacyCaddy()

	main, err := os.ReadFile(ws.configPath)
	if err != nil {
		t.Fatalf("nginx.conf 应生成: %v", err)
	}
	if !strings.Contains(string(main), "include ") {
		t.Fatalf("主配置不符:\n%s", main)
	}
	on, err := os.ReadFile(ws.siteConfPath(1))
	if err != nil || !strings.Contains(string(on), "server_name on.example.com;") {
		t.Fatalf("enabled 站点 conf 不符: %v\n%s", err, on)
	}
	off, err := os.ReadFile(ws.siteConfPath(2))
	if err != nil || string(off) != "# 站点已停用\n" {
		t.Fatalf("disabled 站点 conf 应为占位: %v\n%s", err, off)
	}
	// 幂等:已生成后不再改写
	custom := "# hand-tuned\n"
	if err := os.WriteFile(ws.configPath, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	ws.migrateLegacyCaddy()
	main, _ = os.ReadFile(ws.configPath)
	if string(main) != custom {
		t.Fatalf("迁移幂等失败:\n%s", main)
	}
}

// TestUpdateSiteConfigPanelFields 配置面板字段:PUT 生效与 conf 重生成、RawMode 复位、
// 全量校验规则 400(设计第六节)。
func TestUpdateSiteConfigPanelFields(t *testing.T) {
	ws := newTestWebsiteService(t)
	site, err := ws.CreateSite(nil, &model.Site{
		Domains: []string{"cfg.example.com"}, Type: model.SiteTypeStatic, HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
	})
	if err != nil {
		t.Fatalf("创建站点失败: %v", err)
	}

	// PUT 运行目录/默认文档/伪静态 → 生效并重生成 conf
	runDir := "public"
	docs := []string{"index.php", "index.html"}
	rewrite := "wordpress"
	updated, err := ws.UpdateSite(site, SiteUpdate{RunDir: &runDir, IndexDocs: &docs, RewriteName: &rewrite})
	if err != nil {
		t.Fatalf("更新面板字段失败: %v", err)
	}
	if updated.RunDir != "public" || updated.RewriteName != "wordpress" || len(updated.IndexDocs) != 2 {
		t.Fatalf("面板字段未生效: %+v", updated)
	}
	conf, err := os.ReadFile(ws.siteConfPath(site.ID))
	if err != nil {
		t.Fatalf("站点 conf 应重生成: %v", err)
	}
	confStr := string(conf)
	if !strings.Contains(confStr, "root "+filepath.Join(site.Root, "public")+";") ||
		!strings.Contains(confStr, "index index.php index.html;") ||
		!strings.Contains(confStr, "try_files $uri $uri/ /index.php?$query_string;") {
		t.Fatalf("conf 应含运行目录/默认文档/伪静态:\n%s", confStr)
	}

	// 手工置 RawMode=true 后,PUT 站点字段 → 重新生成覆盖并复位 false
	if err := ws.DB.Model(site).Update("raw_mode", true).Error; err != nil {
		t.Fatal(err)
	}
	remark := "raw reset"
	updated, err = ws.UpdateSite(site, SiteUpdate{Remark: &remark})
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if updated.RawMode {
		t.Fatal("PUT /sites/:id 后 RawMode 应复位 false")
	}

	// 重定向/路径反代/防盗链/访问限制生效
	redirs := []model.SiteRedirect{
		{ID: 1, Type: "host", From: "www.cfg.example.com", To: "https://cfg.example.com", Code: 301, Enabled: true},
		{ID: 2, Type: "path", From: "/old", To: "/new", Code: 302, Enabled: true},
	}
	rules := []model.SiteProxyRule{{ID: 1, Path: "/api/*", Target: "127.0.0.1:3000", Enabled: true}}
	hl := &model.SiteHotlink{Enabled: true, AllowEmpty: true, Domains: []string{"cfg.example.com"}, Exts: []string{"jpg", "png"}}
	acl := &model.SiteAccessCtl{Mode: "deny", IPs: []string{"10.0.0.0/8", "192.168.1.1"}}
	updated, err = ws.UpdateSite(site, SiteUpdate{Redirects: &redirs, ProxyRules: &rules, Hotlink: hl, AccessCtl: acl})
	if err != nil {
		t.Fatalf("更新重定向/反代/防盗链/访问限制失败: %v", err)
	}
	conf, _ = os.ReadFile(ws.siteConfPath(site.ID))
	confStr = string(conf)
	for _, frag := range []string{
		"location ^~ /old {",
		"return 302 /new;",
		"server_name www.cfg.example.com;",
		"return 301 https://cfg.example.com$request_uri;",
		"location ^~ /api/ {",
		"valid_referers none blocked cfg.example.com;",
		"deny 10.0.0.0/8;",
	} {
		if !strings.Contains(confStr, frag) {
			t.Fatalf("conf 应包含 %q:\n%s", frag, confStr)
		}
	}

	// enable/disable 同样复位 RawMode
	if err := ws.DB.Model(site).Update("raw_mode", true).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := ws.OperateSite(testAdminViewer, site.ID, "disable"); err != nil {
		t.Fatalf("disable 失败: %v", err)
	}
	var raw bool
	if err := ws.DB.Model(site).Select("raw_mode").Scan(&raw).Error; err != nil {
		t.Fatal(err)
	}
	if raw {
		t.Fatal("enable/disable 后 RawMode 应复位 false")
	}
	// 恢复启用
	if _, err := ws.OperateSite(testAdminViewer, site.ID, "enable"); err != nil {
		t.Fatalf("enable 失败: %v", err)
	}
}

// TestUpdateSiteConfigPanelValidation 面板字段校验规则 400 汇总(设计第六节)。
func TestUpdateSiteConfigPanelValidation(t *testing.T) {
	ws := newTestWebsiteService(t)
	site, err := ws.CreateSite(nil, &model.Site{
		Domains: []string{"v.example.com"}, Type: model.SiteTypeStatic, HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
	})
	if err != nil {
		t.Fatalf("创建站点失败: %v", err)
	}
	docsPtr := func(d ...string) *[]string { x := []string(d); return &x }
	// UpdateSite 会原地修改传入对象,校验失败后内存值被污染;每条断言重新加载站点
	fresh := func() *model.Site {
		s2, err := ws.GetSite(testAdminViewer, site.ID)
		if err != nil {
			t.Fatalf("重新加载站点失败: %v", err)
		}
		return s2
	}
	up := func(s2 *model.Site, req SiteUpdate) error {
		_, err := ws.UpdateSite(s2, req)
		return err
	}

	assertSiteErr(t, 400, "运行目录不能包含 ..", up(fresh(), SiteUpdate{RunDir: strPtr("../etc")}))
	assertSiteErr(t, 400, "运行目录不能超过 128 个字符", up(fresh(), SiteUpdate{RunDir: strPtr(strings.Repeat("a", 129))}))
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = "index.html"
	}
	assertSiteErr(t, 400, "默认文档最多 10 项", up(fresh(), SiteUpdate{IndexDocs: &eleven}))
	assertSiteErr(t, 400, "默认文档不合法: bad name", up(fresh(), SiteUpdate{IndexDocs: docsPtr("bad name")}))
	assertSiteErr(t, 400, "不支持的伪静态模板: nope", up(fresh(), SiteUpdate{RewriteName: strPtr("nope")}))
	assertSiteErr(t, 400, "自定义伪静态内容不能为空", up(fresh(), SiteUpdate{RewriteName: strPtr(model.RewriteCustom), RewriteCustom: strPtr("   ")}))
	assertSiteErr(t, 400, "自定义伪静态内容不能超过 2000 个字符", up(fresh(), SiteUpdate{RewriteName: strPtr(model.RewriteCustom), RewriteCustom: strPtr(strings.Repeat("a", 2001))}))
	redir := func(r model.SiteRedirect) error {
		rs := []model.SiteRedirect{r}
		return up(fresh(), SiteUpdate{Redirects: &rs})
	}
	assertSiteErr(t, 400, "重定向状态码不合法: 300", redir(model.SiteRedirect{Type: "path", From: "/old", To: "/new", Code: 300, Enabled: true}))
	assertSiteErr(t, 400, "重定向来源必须以 / 开头且长度大于 1: old", redir(model.SiteRedirect{Type: "path", From: "old", To: "/new", Code: 301, Enabled: true}))
	assertSiteErr(t, 400, "重定向来源不能包含空白或花括号: /o ld", redir(model.SiteRedirect{Type: "path", From: "/o ld", To: "/new", Code: 301, Enabled: true}))
	assertSiteErr(t, 400, "重定向来源不合法: bad_domain", redir(model.SiteRedirect{Type: "host", From: "bad_domain", To: "https://x.com", Code: 301, Enabled: true}))
	assertSiteErr(t, 400, "重定向来源与站点域名重复: v.example.com", redir(model.SiteRedirect{Type: "host", From: "v.example.com", To: "https://x.com", Code: 301, Enabled: true}))
	assertSiteErr(t, 400, "host 型重定向目标必须以 http(s):// 开头: x.com", redir(model.SiteRedirect{Type: "host", From: "www.v.example.com", To: "x.com", Code: 301, Enabled: true}))
	assertSiteErr(t, 400, "重定向目标不能为空", redir(model.SiteRedirect{Type: "path", From: "/old", To: " ", Code: 301, Enabled: true}))
	assertSiteErr(t, 400, "重定向类型不合法: jump", redir(model.SiteRedirect{Type: "jump", From: "/old", To: "/new", Code: 301, Enabled: true}))
	rule := func(pr model.SiteProxyRule) error {
		rs := []model.SiteProxyRule{pr}
		return up(fresh(), SiteUpdate{ProxyRules: &rs})
	}
	assertSiteErr(t, 400, "路径代理规则必须以 / 开头且长度大于 1: api", rule(model.SiteProxyRule{Path: "api", Target: "127.0.0.1:3000", Enabled: true}))
	assertSiteErr(t, 400, "路径代理目标不能为空", rule(model.SiteProxyRule{Path: "/api/*", Target: " ", Enabled: true}))
	hotlink := func(h *model.SiteHotlink) error {
		return up(fresh(), SiteUpdate{Hotlink: h})
	}
	assertSiteErr(t, 400, "防盗链域名数量须在 1..20 之间", hotlink(&model.SiteHotlink{Enabled: true, Domains: nil, Exts: []string{"jpg"}}))
	assertSiteErr(t, 400, "防盗链域名不合法: bad_domain", hotlink(&model.SiteHotlink{Enabled: true, Domains: []string{"bad_domain"}, Exts: []string{"jpg"}}))
	assertSiteErr(t, 400, "防盗链后缀不合法: JPEG", hotlink(&model.SiteHotlink{Enabled: true, Domains: []string{"x.com"}, Exts: []string{"JPEG"}}))
	aclErr := func(a *model.SiteAccessCtl) error {
		return up(fresh(), SiteUpdate{AccessCtl: a})
	}
	assertSiteErr(t, 400, "不支持的访问限制模式: block", aclErr(&model.SiteAccessCtl{Mode: "block", IPs: []string{"1.2.3.4"}}))
	assertSiteErr(t, 400, "IP 列表数量须在 1..50 之间", aclErr(&model.SiteAccessCtl{Mode: "deny", IPs: nil}))
	assertSiteErr(t, 400, "IP 或 CIDR 不合法: 999.1.1.1", aclErr(&model.SiteAccessCtl{Mode: "deny", IPs: []string{"999.1.1.1"}}))

	// 校验失败不改库(runDir 非法时原值保留,仍为空)
	assertSiteErr(t, 400, "运行目录不能包含 ..", up(fresh(), SiteUpdate{RunDir: strPtr("a/../b")}))
	var runDir string
	if err := ws.DB.Model(site).Select("run_dir").Scan(&runDir).Error; err != nil {
		t.Fatal(err)
	}
	if runDir != "" {
		t.Fatalf("校验失败不应修改库中 runDir: %q", runDir)
	}
}

// TestSiteConfigPipeline validate 管线:假 nginx -t 失败 → 变更 500 且不落盘;
// 通过 → 原子落盘 + conf 内容正确;config 手改置 RawMode,reset 复位。
func TestSiteConfigPipeline(t *testing.T) {
	ws := newTestWebsiteService(t)
	// 无二进制(测试环境默认):跳过 validate,创建即落盘
	site, err := ws.CreateSite(nil, &model.Site{
		Domains: []string{"pipe.example.com"}, Type: model.SiteTypeProxy, Upstream: "127.0.0.1:8080", HTTPSMode: model.SiteHTTPSModeAuto, Enabled: true,
	})
	if err != nil {
		t.Fatalf("创建站点失败: %v", err)
	}
	// 装上 validate 恒失败的假二进制:变更返回 500 且不落盘
	withFakeNginxBinary(t, ws, false)
	if _, err := ws.UpdateSite(site, SiteUpdate{Remark: strPtr("x")}); err == nil {
		t.Fatal("validate 失败的变更应返回错误")
	} else if !strings.Contains(err.Error(), "配置校验失败") || !strings.Contains(err.Error(), "validation error boom") {
		t.Fatalf("错误应带 stderr 摘要: %v", err)
	}
	conf, err := os.ReadFile(ws.siteConfPath(site.ID))
	if err != nil {
		t.Fatalf("站点 conf 应存在: %v", err)
	}
	if strings.Contains(string(conf), "# hand-marker") {
		t.Fatalf("validate 失败不应落盘:\n%s", conf)
	}

	// 换成 validate 通过的假二进制:config 手改 → 落盘 + RawMode=true
	withFakeNginxBinary(t, ws, true)
	handEdited := "# hand-marker\nserver {\n    listen 80;\n    server_name pipe.example.com;\n    location / { proxy_pass http://127.0.0.1:8080; }\n}\n"
	res, err := ws.UpdateSiteConfig(site, UpdateSiteConfigRequest{Content: &handEdited})
	if err != nil {
		t.Fatalf("config 手改失败: %v", err)
	}
	if !res.RawMode || res.Content != handEdited || res.Path != ws.siteConfPath(site.ID) {
		t.Fatalf("config 手改返回不符: %+v", res)
	}
	got, _ := os.ReadFile(ws.siteConfPath(site.ID))
	if string(got) != handEdited {
		t.Fatalf("手改内容应落盘:\n%s", got)
	}

	// GET config:文件在手 → 返回手改内容与 rawMode=true
	gotCfg, err := ws.GetSiteConfig(site)
	if err != nil {
		t.Fatalf("读取 config 失败: %v", err)
	}
	if !gotCfg.RawMode || gotCfg.Content != handEdited {
		t.Fatalf("GET config 不符: %+v", gotCfg)
	}

	// reset → 重生成覆盖,RawMode=false
	res, err = ws.UpdateSiteConfig(site, UpdateSiteConfigRequest{Reset: true})
	if err != nil {
		t.Fatalf("config reset 失败: %v", err)
	}
	if res.RawMode {
		t.Fatal("reset 后 RawMode 应为 false")
	}
	if strings.Contains(res.Content, "# hand-marker") {
		t.Fatalf("reset 应重生成面板配置:\n%s", res.Content)
	}
	if !strings.Contains(res.Content, "proxy_pass http://127.0.0.1:8080;") {
		t.Fatalf("reset 内容应为面板生成的站点块:\n%s", res.Content)
	}

	// 二选一约束
	if _, err := ws.UpdateSiteConfig(site, UpdateSiteConfigRequest{}); err == nil {
		t.Fatal("content 与 reset 都缺应报错")
	}
	content := "# both"
	if _, err := ws.UpdateSiteConfig(site, UpdateSiteConfigRequest{Content: &content, Reset: true}); err == nil {
		t.Fatal("content 与 reset 同时提供应报错")
	}
}

// TestApplyConfigZeroEnabled 零启用站点:占位 conf 落盘、主配置保持 include/default_server。
func TestApplyConfigZeroEnabled(t *testing.T) {
	ws := newTestWebsiteService(t)
	site, err := ws.CreateSite(nil, &model.Site{
		Domains: []string{"zero.example.com"}, Type: model.SiteTypeProxy, Upstream: "127.0.0.1:8080", HTTPSMode: model.SiteHTTPSModeAuto,
	})
	if err != nil {
		t.Fatalf("创建站点失败: %v", err)
	}
	if _, err := ws.OperateSite(testAdminViewer, site.ID, "disable"); err != nil {
		t.Fatalf("disable 失败: %v", err)
	}
	off, err := os.ReadFile(ws.siteConfPath(site.ID))
	if err != nil {
		t.Fatalf("站点 conf 应存在: %v", err)
	}
	if string(off) != "# 站点已停用\n" {
		t.Fatalf("disable 后 conf 应为占位:\n%s", off)
	}
	main, err := os.ReadFile(ws.configPath)
	if err != nil {
		t.Fatalf("主文件应存在: %v", err)
	}
	if !strings.Contains(string(main), "include ") {
		t.Fatalf("零启用时主配置应保持 include:\n%s", main)
	}
}

// TestSiteConfDeletedWithSite 删除站点:站点 conf 一并删除。
func TestSiteConfDeletedWithSite(t *testing.T) {
	ws := newTestWebsiteService(t)
	site, err := ws.CreateSite(nil, &model.Site{
		Domains: []string{"del.example.com"}, Type: model.SiteTypeProxy, Upstream: "127.0.0.1:8080", HTTPSMode: model.SiteHTTPSModeAuto,
	})
	if err != nil {
		t.Fatalf("创建站点失败: %v", err)
	}
	if _, err := os.Stat(ws.siteConfPath(site.ID)); err != nil {
		t.Fatalf("创建后站点 conf 应存在: %v", err)
	}
	if err := ws.DeleteSite(testAdminViewer, site.ID); err != nil {
		t.Fatalf("删除站点失败: %v", err)
	}
	if _, err := os.Stat(ws.siteConfPath(site.ID)); !os.IsNotExist(err) {
		t.Fatalf("删除站点后 conf 应一并删除: %v", err)
	}
}

// TestNginxDecoupledFromSites Nginx 启停与站点解耦:
// 无站点可启动;停用最后一个站点仍运行;显式 stop 后站点变更不自动拉起;
// 显式 start 后恢复。
func TestNginxDecoupledFromSites(t *testing.T) {
	ws := newTestWebsiteService(t)
	withFakeNginxBinary(t, ws, true)

	// 无任何站点:允许启动(default_server 兜底),状态显示运行中
	if err := ws.Operate("start"); err != nil {
		t.Fatalf("无站点启动 Nginx 应成功: %v", err)
	}
	if !ws.IsRunning() || !ws.Status().Running {
		t.Fatal("无站点时 Nginx 应为运行中")
	}

	// 建站 → 停用最后一个站点:Nginx 仍运行
	site, err := ws.CreateSite(nil, &model.Site{
		Domains: []string{"only.example.com"}, Type: model.SiteTypeProxy, Upstream: "127.0.0.1:8080", HTTPSMode: model.SiteHTTPSModeHTTP,
	})
	if err != nil {
		t.Fatalf("创建站点失败: %v", err)
	}
	if _, err := ws.OperateSite(testAdminViewer, site.ID, "disable"); err != nil {
		t.Fatalf("disable 失败: %v", err)
	}
	if !ws.IsRunning() {
		t.Fatal("停用最后一个站点后 Nginx 不应自动停止")
	}

	// 显式 stop 后启用站点:不自动拉起
	if err := ws.Operate("stop"); err != nil {
		t.Fatal(err)
	}
	if ws.IsRunning() {
		t.Fatal("显式 stop 后应停止")
	}
	if _, err := ws.OperateSite(testAdminViewer, site.ID, "enable"); err != nil {
		t.Fatalf("enable 失败: %v", err)
	}
	if ws.IsRunning() {
		t.Fatal("显式 stop 后站点变更不应自动拉起 Nginx")
	}

	// 显式 start 恢复
	if err := ws.Operate("start"); err != nil {
		t.Fatal(err)
	}
	if !ws.IsRunning() {
		t.Fatal("显式 start 后应运行")
	}
}
