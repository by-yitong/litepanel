package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// newWafSitesSvc 构造测试用 WAF 服务并接线 Shares(被共享站点 manage 判定需要)。
func newWafSitesSvc(t *testing.T) (*WafService, *WebsiteService) {
	t.Helper()
	svc, ws := newTestWafService(t)
	ws.Shares = newShareService(ws.DB)
	return svc, ws
}

// createWafTestSite 建测试站点(proxy 型,无目录副作用)。
func createWafTestSite(t *testing.T, svc *WafService, userID uint, domain string, enabled bool, waf *model.SiteWaf) model.Site {
	t.Helper()
	site := model.Site{
		UserID: userID, Domains: []string{domain}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:9000", Enabled: enabled, Waf: waf,
	}
	if err := svc.DB.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	return site
}

// wafEventFixture 直插事件(计数断言前置数据)。
func wafEventFixture(t *testing.T, svc *WafService, id int, siteID uint, action string) {
	t.Helper()
	ev := &model.WafEvent{
		TxID: fmt.Sprintf("T-SITES-%d-%s-%d", id, action, siteID), SiteID: siteID,
		ClientIP: "1.2.3.4", Category: "sqli", Action: action,
	}
	if err := svc.DB.Create(ev).Error; err != nil {
		t.Fatal(err)
	}
}

// findWafSiteItem 按 id 取列表项。
func findWafSiteItem(items []WafSiteItem, id uint) *WafSiteItem {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

// TestWafSitesListScope GET 口径:admin 见全部(含停用站),bob 仅归属+共享;
// blockedCount/eventCount 正确;waf=null 正常输出;按 id 升序。
func TestWafSitesListScope(t *testing.T) {
	svc, ws := newWafSitesSvc(t)
	adminSite := createWafTestSite(t, svc, 1, "admin.example.com", true, &model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking})
	adminDisabled := createWafTestSite(t, svc, 1, "disabled.example.com", false, nil)
	bobSite := createWafTestSite(t, svc, 2, "bob.example.com", true, nil)
	aliceSite := createWafTestSite(t, svc, 3, "alice.example.com", true, &model.SiteWaf{Enabled: false, Mode: model.WafModeDetection})
	// alice 共享给 bob(view,manage)
	if err := ws.Shares.Upsert(&model.ShareGrant{
		TargetType: model.ShareTypeUser, TargetUserID: 2, ResourceType: model.ShareResSite,
		ResourceKey: siteShareKey(aliceSite.ID), OwnerUserID: 3, Perms: "view,manage",
	}); err != nil {
		t.Fatal(err)
	}
	// 事件:adminSite 2 拦截 + 1 检测;bobSite 1 拦截;aliceSite 无事件
	wafEventFixture(t, svc, 1, adminSite.ID, WafEventActionBlocked)
	wafEventFixture(t, svc, 2, adminSite.ID, WafEventActionBlocked)
	wafEventFixture(t, svc, 3, adminSite.ID, WafEventActionDetected)
	wafEventFixture(t, svc, 4, bobSite.ID, WafEventActionBlocked)

	bob := &Viewer{ID: 2, Username: "bob", Role: "user"}

	// admin:全部 4 个站点(含停用),按 id 升序
	items, err := svc.ListSites(testAdminViewer)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 {
		t.Fatalf("admin 应见 4 个站点: %d", len(items))
	}
	for i := 1; i < len(items); i++ {
		if items[i-1].ID >= items[i].ID {
			t.Fatalf("应按 id 升序: %v", items)
		}
	}
	item := findWafSiteItem(items, adminSite.ID)
	if item == nil || !item.SiteEnabled || !item.CanManage || item.Shared {
		t.Fatalf("adminSite 项不符: %+v", item)
	}
	if item.Name != "admin.example.com" || item.Waf == nil || !item.Waf.Enabled || item.Waf.Mode != model.WafModeBlocking {
		t.Fatalf("adminSite waf/名称不符: %+v", item)
	}
	if item.BlockedCount != 2 || item.EventCount != 3 {
		t.Fatalf("adminSite 计数不符: blocked=%d events=%d", item.BlockedCount, item.EventCount)
	}
	item = findWafSiteItem(items, adminDisabled.ID)
	if item == nil || item.SiteEnabled {
		t.Fatalf("admin 应见停用站且 siteEnabled=false: %+v", item)
	}
	if item.Waf != nil {
		t.Fatalf("waf=nil 应原样输出: %+v", item.Waf)
	}
	if item.BlockedCount != 0 || item.EventCount != 0 {
		t.Fatalf("无事件站点计数应为 0: %+v", item)
	}
	item = findWafSiteItem(items, bobSite.ID)
	if item == nil || item.Shared || !item.CanManage {
		t.Fatalf("admin 视角 bobSite shared/canManage 不符: %+v", item)
	}

	// bob:仅归属 + 被共享(2 个),停用 admin 站不可见
	items, err = svc.ListSites(bob)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("bob 应见 2 个站点: %d (%+v)", len(items), items)
	}
	item = findWafSiteItem(items, bobSite.ID)
	if item == nil || item.Shared || !item.CanManage || item.BlockedCount != 1 || item.EventCount != 1 {
		t.Fatalf("bobSite 项不符: %+v", item)
	}
	item = findWafSiteItem(items, aliceSite.ID)
	if item == nil || !item.Shared || !item.CanManage {
		t.Fatalf("被共享站应 shared=true/canManage=true: %+v", item)
	}
	if item.Waf == nil || item.Waf.Enabled || item.Waf.Mode != model.WafModeDetection {
		t.Fatalf("aliceSite waf 不符: %+v", item.Waf)
	}
	if item.BlockedCount != 0 || item.EventCount != 0 {
		t.Fatalf("aliceSite 计数应为 0: %+v", item)
	}
}

// TestWafSitesSetBatchAppliesOnce 批量两个站点各改一次:落库正确、applyConfig 只跑一次
// (假 nginx 按 -t 调用计数)、conf 落盘含 WAF 规则、响应 updated=2。
func TestWafSitesSetBatchAppliesOnce(t *testing.T) {
	svc, ws := newWafSitesSvc(t)
	// 假 nginx:-t 调用追加一行到 marker(计数 applyConfig 次数)
	marker := filepath.Join(t.TempDir(), "validate.log")
	if err := os.MkdirAll(ws.nginxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(ws.nginxDir, "nginx")
	script := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in\n  -v) echo 'nginx version: nginx/1.24.0' >&2;;\n  -t) echo validate >> %q;;\n  *) trap '' HUP; while true; do sleep 1; done;;\nesac\nexit 0\n", marker)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LITEPANEL_NGINX_BIN", bin)
	t.Cleanup(func() { _ = ws.Stop() })
	site1 := createWafTestSite(t, svc, 1, "batch1.example.com", true, nil)
	site2 := createWafTestSite(t, svc, 1, "batch2.example.com", true, nil)

	// 先开全局 WAF(自走一次 applyConfig),清空 marker 后只统计批量设置触发的次数
	if _, err := svc.UpdateConfig(true, model.WafModeDetection); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	result, updated, err := svc.SetSites(testAdminViewer, []uint{site1.ID, site2.ID}, model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking})
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated != 2 || len(result.Skipped) != 0 {
		t.Fatalf("updated 应 2 且无 skipped: %+v", result)
	}
	if len(updated) != 2 {
		t.Fatalf("应返回 2 个 updated 站点(审计用): %d", len(updated))
	}
	// 落库正确
	for _, want := range []uint{site1.ID, site2.ID} {
		var site model.Site
		if err := svc.DB.First(&site, want).Error; err != nil {
			t.Fatal(err)
		}
		if site.Waf == nil || !site.Waf.Enabled || site.Waf.Mode != model.WafModeBlocking {
			t.Fatalf("站点 %d waf 未落库: %+v", want, site.Waf)
		}
	}
	// applyConfig 整批只跑一次(marker 恰好 1 行)
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("applyConfig 未执行(marker 缺失): %v", err)
	}
	if lines := strings.Count(strings.TrimSpace(string(data)), "validate"); lines != 1 {
		t.Fatalf("validate 应只执行 1 次: %d (%s)", lines, data)
	}
	// conf 落盘:两站均注入 WAF 规则
	for _, want := range []uint{site1.ID, site2.ID} {
		b, err := os.ReadFile(ws.siteConfPath(want))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "limit_req zone=litepanel_waf") {
			t.Fatalf("站点 %d conf 应含 WAF 规则:\n%s", want, b)
		}
	}
}

// TestWafSitesSetPermissions 权限与校验:bob 批量含自己站点+admin 站点 → 自己的更新、
// admin 的 skipped=forbidden、不存在 → not_found;mode 非法 400;ids 空 400;
// 全部 skipped 时不触发 applyConfig(无 marker)。
func TestWafSitesSetPermissions(t *testing.T) {
	svc, ws := newWafSitesSvc(t)
	marker := filepath.Join(t.TempDir(), "validate.log")
	if err := os.MkdirAll(ws.nginxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(ws.nginxDir, "nginx")
	script := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in\n  -v) echo 'nginx version: nginx/1.24.0' >&2;;\n  -t) echo validate >> %q;;\n  *) trap '' HUP; while true; do sleep 1; done;;\nesac\nexit 0\n", marker)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LITEPANEL_NGINX_BIN", bin)
	t.Cleanup(func() { _ = ws.Stop() })
	adminSite := createWafTestSite(t, svc, 1, "p-admin.example.com", true, nil)
	bobSite := createWafTestSite(t, svc, 2, "p-bob.example.com", true, nil)
	bob := &Viewer{ID: 2, Username: "bob", Role: "user"}

	// bob 批量:[自己, admin 的, 不存在]
	result, updated, err := svc.SetSites(bob, []uint{bobSite.ID, adminSite.ID, 99999}, model.SiteWaf{Enabled: true, Mode: model.WafModeDetection})
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated != 1 || len(updated) != 1 || updated[0].ID != bobSite.ID {
		t.Fatalf("bob 只应更新自己站点: %+v updated=%+v", result, updated)
	}
	if len(result.Skipped) != 2 {
		t.Fatalf("应 2 条 skipped: %+v", result.Skipped)
	}
	skip := map[uint]string{}
	for _, sk := range result.Skipped {
		skip[sk.ID] = sk.Reason
	}
	if skip[adminSite.ID] != "forbidden" || skip[99999] != "not_found" {
		t.Fatalf("skipped 原因不符: %+v", result.Skipped)
	}
	var adminRow model.Site
	if err := svc.DB.First(&adminRow, adminSite.ID).Error; err != nil {
		t.Fatal(err)
	}
	if adminRow.Waf != nil {
		t.Fatalf("无权限站点不应被修改: %+v", adminRow.Waf)
	}
	var bobRow model.Site
	if err := svc.DB.First(&bobRow, bobSite.ID).Error; err != nil {
		t.Fatal(err)
	}
	if bobRow.Waf == nil || !bobRow.Waf.Enabled {
		t.Fatalf("bob 站点应已更新: %+v", bobRow.Waf)
	}

	// mode 非法 → 400
	if _, _, err := svc.SetSites(testAdminViewer, []uint{bobSite.ID}, model.SiteWaf{Enabled: true, Mode: "off"}); err == nil {
		t.Fatal("非法 mode 应 400")
	} else if he, ok := err.(*HTTPError); !ok || he.Code != 400 {
		t.Fatalf("应 400: %v", err)
	}
	// ids 空 → 400
	if _, _, err := svc.SetSites(testAdminViewer, []uint{}, model.SiteWaf{Enabled: true, Mode: model.WafModeDetection}); err == nil {
		t.Fatal("ids 空应 400")
	} else if he, ok := err.(*HTTPError); !ok || he.Code != 400 {
		t.Fatalf("应 400: %v", err)
	}
	// ids 超 200 → 400
	many := make([]uint, 201)
	for i := range many {
		many[i] = uint(i + 1)
	}
	if _, _, err := svc.SetSites(testAdminViewer, many, model.SiteWaf{Enabled: true, Mode: model.WafModeDetection}); err == nil {
		t.Fatal("ids 超 200 应 400")
	} else if he, ok := err.(*HTTPError); !ok || he.Code != 400 {
		t.Fatalf("应 400: %v", err)
	}

	// 全部 skipped 不触发 applyConfig(先清掉前一步产生的 marker)
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, _, err := svc.SetSites(bob, []uint{adminSite.ID}, model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("全部 skipped 不应触发 applyConfig: %v", err)
	}
}
