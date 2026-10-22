package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// strPtr 字符串指针助手。
func strPtr(s string) *string { return &s }

// withFakeCaddyBinary 在数据目录落一个假 caddy 二进制(validate 按参数决定成败),
// 用于验证 validate 管线的成功/失败两条路径(测试环境默认无二进制 → 跳过 validate)。
func withFakeCaddyBinary(t *testing.T, ws *WebsiteService, validateOK bool) {
	t.Helper()
	if err := os.MkdirAll(ws.caddyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$1\" = \"validate\" ]; then\n"
	if validateOK {
		script += "  exit 0\n"
	} else {
		script += "  echo 'validation error boom' >&2\n  exit 1\n"
	}
	script += "fi\nexit 0\n"
	if err := os.WriteFile(ws.binaryPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestMigrateCaddyLayout 存量单文件布局一次性迁移:写全部站点 conf(enabled 正常块/disabled 占位)、
// 重写主文件为 import 行、置 Setting caddy_layout=v2;已是 v2 布局或无主文件时不动作(幂等)。
func TestMigrateCaddyLayout(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	cfg := &config.Config{Port: "8899", DataDir: dir}
	ws := newWebsiteService(db, cfg, newTaskManager(db, dir), newDockerService(), newPHPFPMService(db, cfg))

	// 直落库两个站点(enabled + disabled),不走 CreateSite(避免其 applyConfig 按新布局写盘)
	if err := db.Create(&model.Site{
		Domains: []string{"on.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:8080", HTTPSMode: model.SiteHTTPSModeAuto, Enabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Site{
		Domains: []string{"off.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:8081", HTTPSMode: model.SiteHTTPSModeAuto, Enabled: false,
	}).Error; err != nil {
		t.Fatal(err)
	}
	// 旧布局主文件
	legacy := "# legacy v1 layout\non.example.com {\n\treverse_proxy 127.0.0.1:8080\n}\n"
	if err := os.MkdirAll(ws.caddyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.configPath, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	ws.migrateCaddyLayout()

	// 主文件已重写为 import 行
	main, err := os.ReadFile(ws.configPath)
	if err != nil {
		t.Fatalf("主文件应存在: %v", err)
	}
	if string(main) != "import sites/*.conf\n" {
		t.Fatalf("主文件应重写为 v2 布局:\n%s", main)
	}
	// enabled 站点 conf 含站点块;disabled 站点 conf 为占位
	on, err := os.ReadFile(ws.siteConfPath(1))
	if err != nil {
		t.Fatalf("enabled 站点 conf 应落盘: %v", err)
	}
	if !strings.HasPrefix(string(on), "on.example.com {") {
		t.Fatalf("enabled 站点 conf 不符:\n%s", on)
	}
	off, err := os.ReadFile(ws.siteConfPath(2))
	if err != nil {
		t.Fatalf("disabled 站点 conf 应落盘: %v", err)
	}
	if string(off) != "# 站点已停用\n" {
		t.Fatalf("disabled 站点 conf 应为占位:\n%s", off)
	}
	// Setting 标记
	var setting model.Setting
	if err := db.First(&setting, "key = ?", caddyLayoutSetting).Error; err != nil {
		t.Fatalf("应写入 caddy_layout Setting: %v", err)
	}
	if setting.Value != "v2" {
		t.Fatalf("caddy_layout 应为 v2: %s", setting.Value)
	}

	// 已是 v2 布局:迁移不再改写主文件(幂等)
	custom := "import sites/*.conf\n# hand-tuned\n"
	if err := os.WriteFile(ws.configPath, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	ws.migrateCaddyLayout()
	main, _ = os.ReadFile(ws.configPath)
	if string(main) != custom {
		t.Fatalf("v2 布局下迁移不应改写主文件:\n%s", main)
	}

	// 无主文件:迁移不动作
	if err := os.Remove(ws.configPath); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(ws.sitesDir); err != nil {
		t.Fatal(err)
	}
	ws.migrateCaddyLayout()
	if _, err := os.Stat(ws.configPath); !os.IsNotExist(err) {
		t.Fatal("无主文件时迁移不应创建主文件")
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
	if !strings.Contains(confStr, "root * "+filepath.Join(site.Root, "public")) ||
		!strings.Contains(confStr, "index index.php index.html") ||
		!strings.Contains(confStr, "# WordPress 固定链接") {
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
		"redir /old* /new 302",
		"www.cfg.example.com {",
		"redir https://cfg.example.com{uri} 301",
		"handle /api/* {",
		"@hotlink_ref {",
		"respond @acl_deny 403",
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

// TestSiteConfigPipeline validate 管线:假 caddy validate 失败 → 变更 500 且不落盘;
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
	withFakeCaddyBinary(t, ws, false)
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
	withFakeCaddyBinary(t, ws, true)
	handEdited := "# hand-marker\npipe.example.com {\n\treverse_proxy 127.0.0.1:8080\n}\n"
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
	if !strings.Contains(res.Content, "reverse_proxy 127.0.0.1:8080") {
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

// TestApplyConfigZeroEnabled 零启用站点:占位 conf 落盘、主文件保持 import 行、Stop 幂等不报错。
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
	if string(main) != "import sites/*.conf\n" {
		t.Fatalf("零启用时主文件应保持 import 行:\n%s", main)
	}
}

// TestSiteConfDeletedWithSite 删除站点:站点 conf 一并删除,主文件不再引用(重写后仅剩 import)。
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
