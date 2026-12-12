package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"litepanel/internal/model"
)

// findWafSitesItem 从 GET /waf/sites 响应 items 里按 id 取一项。
func findWafSitesItem(t *testing.T, e *env, token string, id int) map[string]any {
	t.Helper()
	resp := e.do(t, http.MethodGet, "/api/v1/waf/sites", nil, token)
	out := expectEnvelope(t, resp, 200)
	items := out["data"].(map[string]any)["items"].([]any)
	for _, raw := range items {
		item := raw.(map[string]any)
		if int(item["id"].(float64)) == id {
			return item
		}
	}
	return nil
}

// wafSitesSet PUT /waf/sites 便捷封装,返回 data。
func wafSitesSet(t *testing.T, e *env, token string, ids []int, waf map[string]any) (int, []any, map[string]any) {
	t.Helper()
	resp := e.do(t, http.MethodPut, "/api/v1/waf/sites", map[string]any{"ids": ids, "waf": waf}, token)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	updated := int(data["updated"].(float64))
	skipped, _ := data["skipped"].([]any)
	return updated, skipped, data
}

// TestWafSitesAPI 集中列表与批量设置:admin 见全部(含停用站),bob 仅归属+共享;
// blockedCount/eventCount 计数;批量两个站点一次热加载;逐 updated 站点审计 waf.site.set;
// 无权限站点 skipped=forbidden;ids 空 / mode 非法 → 400。
func TestWafSitesAPI(t *testing.T) {
	e := newEnv(t)
	bobToken, _ := createUserViaAPI(t, e, "bob")
	aliceToken, _ := createUserViaAPI(t, e, "alice")

	adminSite, _ := shareCreateStaticSite(t, e, e.token, "waf-a.example.com")
	// 停用 admin 站点(admin 列表仍应可见,siteEnabled=false)
	resp := e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/sites/%d/operations", adminSite), map[string]string{"operation": "disable"}, e.token)
	expectEnvelope(t, resp, 200)
	bobSite, _ := shareCreateStaticSite(t, e, bobToken, "waf-b.example.com")
	aliceSite, _ := shareCreateStaticSite(t, e, aliceToken, "waf-c.example.com")
	// alice 共享给 bob(view,manage)
	shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": strconv.Itoa(aliceSite),
		"targetType": "user", "targetUsername": "bob", "perms": []string{"view", "manage"},
	})

	// 事件:adminSite 2 拦截 + 1 检测;bobSite 1 拦截
	wafInsertEvent(t, e, adminSite, "waf-a.example.com", "sqli", "blocked")
	wafInsertEvent(t, e, adminSite, "waf-a.example.com", "sqli", "blocked")
	wafInsertEvent(t, e, adminSite, "waf-a.example.com", "xss", "detected")
	wafInsertEvent(t, e, bobSite, "waf-b.example.com", "sqli", "blocked")

	// admin 列表:全部 3 个站点(含停用),计数正确,waf=null 正常输出
	item := findWafSitesItem(t, e, e.token, adminSite)
	if item == nil {
		t.Fatal("admin 应见 adminSite")
	}
	if item["siteEnabled"] != false || item["shared"] != false || item["canManage"] != true {
		t.Fatalf("adminSite 字段不符: %v", item)
	}
	if item["blockedCount"] != float64(2) || item["eventCount"] != float64(3) {
		t.Fatalf("adminSite 计数不符: %v", item)
	}
	if item["name"] != "waf-a.example.com" || item["type"] != "static" {
		t.Fatalf("adminSite name/type 不符: %v", item)
	}
	if item["waf"] != nil {
		t.Fatalf("未设置 waf 应为 null: %v", item["waf"])
	}
	if item := findWafSitesItem(t, e, e.token, aliceSite); item == nil {
		t.Fatal("admin 应见 aliceSite")
	}

	// bob 列表:仅归属 + 被共享
	resp = e.do(t, http.MethodGet, "/api/v1/waf/sites", nil, bobToken)
	out := expectEnvelope(t, resp, 200)
	items := out["data"].(map[string]any)["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("bob 应见 2 个站点: %v", items)
	}
	item = findWafSitesItem(t, e, bobToken, aliceSite)
	if item == nil || item["shared"] != true || item["canManage"] != true {
		t.Fatalf("被共享站应 shared=true/canManage=true: %v", item)
	}
	if item := findWafSitesItem(t, e, bobToken, bobSite); item == nil || item["shared"] != false {
		t.Fatalf("归属站应 shared=false: %v", item)
	}

	// bob 批量设置自己+被共享站(批量 of 2):updated=2,无 skipped
	updated, skipped, _ := wafSitesSet(t, e, bobToken, []int{bobSite, aliceSite}, map[string]any{"enabled": true, "mode": "blocking"})
	if updated != 2 || len(skipped) != 0 {
		t.Fatalf("updated 应 2 且无 skipped: updated=%d skipped=%v", updated, skipped)
	}
	for _, id := range []int{bobSite, aliceSite} {
		var site model.Site
		if err := e.panel.DB.First(&site, id).Error; err != nil {
			t.Fatal(err)
		}
		if site.Waf == nil || !site.Waf.Enabled || site.Waf.Mode != "blocking" {
			t.Fatalf("站点 %d waf 未落库: %+v", id, site.Waf)
		}
	}
	// 列表回显新 waf 与计数
	item = findWafSitesItem(t, e, bobToken, bobSite)
	waf := item["waf"].(map[string]any)
	if waf["enabled"] != true || waf["mode"] != "blocking" {
		t.Fatalf("waf 未回显: %v", waf)
	}

	// 审计:每个 updated 站点一条 waf.site.set(targetType=site,主域名,实际值 detail)
	var logs []model.AuditLog
	if err := e.panel.DB.Where("action = ?", "waf.site.set").Order("id ASC").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 {
		t.Fatalf("应 2 条 waf.site.set 审计: %d", len(logs))
	}
	if logs[0].TargetType != "site" || logs[0].TargetID == nil || *logs[0].TargetID != uint(bobSite) ||
		logs[0].TargetName != "waf-b.example.com" || logs[0].Detail != "enabled=true,mode=blocking" {
		b, _ := json.Marshal(logs[0])
		t.Fatalf("审计记录不符: %s", b)
	}

	// bob 批量含 admin 站点 → 自己的更新、admin 的 skipped=forbidden
	updated, skipped, _ = wafSitesSet(t, e, bobToken, []int{bobSite, adminSite}, map[string]any{"enabled": false, "mode": "detection"})
	if updated != 1 || len(skipped) != 1 {
		t.Fatalf("updated 应 1、skipped 应 1: updated=%d skipped=%v", updated, skipped)
	}
	sk := skipped[0].(map[string]any)
	if int(sk["id"].(float64)) != adminSite || sk["reason"] != "forbidden" {
		t.Fatalf("admin 站点应 skipped=forbidden: %v", sk)
	}
	// 不存在的 id → skipped=not_found
	updated, skipped, _ = wafSitesSet(t, e, e.token, []int{99999}, map[string]any{"enabled": true, "mode": "detection"})
	if updated != 0 || len(skipped) != 1 || skipped[0].(map[string]any)["reason"] != "not_found" {
		t.Fatalf("不存在站点应 skipped=not_found: updated=%d skipped=%v", updated, skipped)
	}

	// 400:ids 空 / mode 非法
	resp = e.do(t, http.MethodPut, "/api/v1/waf/sites", map[string]any{"ids": []int{}, "waf": map[string]any{"enabled": true, "mode": "blocking"}}, e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPut, "/api/v1/waf/sites", map[string]any{"ids": []int{bobSite}, "waf": map[string]any{"enabled": true, "mode": "off"}}, e.token)
	expectEnvelope(t, resp, 400)
}
