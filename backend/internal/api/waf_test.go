package api_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"litepanel/internal/model"
)

// wafInsertEvent 直接向库插入 WAF 事件(API 权限测试前置数据)。
func wafInsertEvent(t *testing.T, e *env, siteID int, siteName, category, action string) {
	t.Helper()
	ev := &model.WafEvent{
		TxID:   fmt.Sprintf("T-%d-%s-%s-%d", siteID, category, action, time.Now().UnixNano()),
		SiteID: uint(siteID), SiteName: siteName, ClientIP: "1.2.3.4", Method: "GET", URI: "/?q=1",
		RuleIDs: []int{942100}, Category: category, Action: action, Detail: "test",
	}
	if err := e.panel.DB.Create(ev).Error; err != nil {
		t.Fatalf("插入 WAF 事件失败: %v", err)
	}
}

// TestWafConfigAPI GET 默认配置 / PUT 非法 mode 400 / PUT 权限(普通用户 403)/ 合法更新生效。
func TestWafConfigAPI(t *testing.T) {
	e := newEnv(t)

	// 默认配置:disabled + detection
	resp := e.do(t, http.MethodGet, "/api/v1/waf/config", nil, e.token)
	out := expectEnvelope(t, resp, 200)
	cfg := out["data"].(map[string]any)
	if cfg["enabled"] != false || cfg["defaultMode"] != "detection" {
		t.Fatalf("默认配置不符: %v", cfg)
	}

	// status:无 caddy 二进制 → available=false
	resp = e.do(t, http.MethodGet, "/api/v1/waf/status", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	st := out["data"].(map[string]any)
	if st["available"] != false || st["caddyRunning"] != false || st["activeSites"] != float64(0) {
		t.Fatalf("无 caddy 时 status 不符: %v", st)
	}
	if st["globalEnabled"] != false || st["defaultMode"] != "detection" {
		t.Fatalf("status 全局字段不符: %v", st)
	}

	// 非法 mode → 400
	resp = e.do(t, http.MethodPut, "/api/v1/waf/config", map[string]any{"enabled": true, "defaultMode": "auto"}, e.token)
	expectEnvelope(t, resp, 400)

	// 普通用户 → 403
	bobToken, _ := createUserViaAPI(t, e, "bob")
	resp = e.do(t, http.MethodPut, "/api/v1/waf/config", map[string]any{"enabled": true, "defaultMode": "blocking"}, bobToken)
	expectEnvelope(t, resp, 403)

	// 合法更新(admin)→ 生效
	resp = e.do(t, http.MethodPut, "/api/v1/waf/config", map[string]any{"enabled": true, "defaultMode": "blocking"}, e.token)
	out = expectEnvelope(t, resp, 200)
	cfg = out["data"].(map[string]any)
	if cfg["enabled"] != true || cfg["defaultMode"] != "blocking" {
		t.Fatalf("更新未生效: %v", cfg)
	}
	resp = e.do(t, http.MethodGet, "/api/v1/waf/config", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["enabled"] != true {
		t.Fatal("GET 应反映更新后的配置")
	}
}

// TestWafEventsPermissionAPI 事件列表/统计权限:bob 仅见自己归属站点的事件,admin 全量;
// 分页字段 page/pageSize 返回。
func TestWafEventsPermissionAPI(t *testing.T) {
	e := newEnv(t)
	bobToken, _ := createUserViaAPI(t, e, "bob")

	// admin 与 bob 各建一个站点(经 API,归属隔离)
	adminSite, _ := shareCreateStaticSite(t, e, e.token, "admin-waf.example.com")
	bobSite, _ := shareCreateStaticSite(t, e, bobToken, "bob-waf.example.com")

	wafInsertEvent(t, e, adminSite, "admin-waf.example.com", "sqli", "blocked")
	wafInsertEvent(t, e, bobSite, "bob-waf.example.com", "xss", "detected")

	// bob:仅自己站点
	resp := e.do(t, http.MethodGet, "/api/v1/waf/events?page=1&pageSize=20", nil, bobToken)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	if data["total"] != float64(1) || data["page"] != float64(1) || data["pageSize"] != float64(20) {
		t.Fatalf("bob 事件分页不符: %v", data)
	}
	items := data["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["siteId"] != float64(bobSite) {
		t.Fatalf("bob 应只见自己站点事件: %v", items)
	}

	// bob 指定他人 siteId → 空
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/waf/events?siteId=%d", adminSite), nil, bobToken)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["total"] != float64(0) {
		t.Fatal("bob 过滤他人站点应为空")
	}

	// admin:全量
	resp = e.do(t, http.MethodGet, "/api/v1/waf/events", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["total"] != float64(2) {
		t.Fatalf("admin 应见全部: %v", out["data"])
	}

	// 筛选:category=xss → 仅 bob 那条(admin 视角)
	resp = e.do(t, http.MethodGet, "/api/v1/waf/events?category=xss", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	items = out["data"].(map[string]any)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["category"] != "xss" {
		t.Fatalf("category 筛选不符: %v", items)
	}

	// stats:bob topSites 仅自己站点;today 计数正确
	resp = e.do(t, http.MethodGet, "/api/v1/waf/stats?days=7", nil, bobToken)
	out = expectEnvelope(t, resp, 200)
	stats := out["data"].(map[string]any)
	tops := stats["topSites"].([]any)
	if len(tops) != 1 || tops[0].(map[string]any)["siteId"] != float64(bobSite) {
		t.Fatalf("bob stats topSites 不符: %v", tops)
	}
	today := stats["today"].(map[string]any)
	if today["events"] != float64(1) || today["detected"] != float64(1) {
		t.Fatalf("bob stats today 不符: %v", today)
	}
	if len(stats["series"].([]any)) != 7 {
		t.Fatalf("series 应 7 天: %v", stats["series"])
	}

	// 清空事件:admin 成功、bob 403;清空后 admin 列表为空
	resp = e.do(t, http.MethodDelete, "/api/v1/waf/events", nil, bobToken)
	expectEnvelope(t, resp, 403)
	resp = e.do(t, http.MethodDelete, "/api/v1/waf/events", nil, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodGet, "/api/v1/waf/events", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["total"] != float64(0) {
		t.Fatal("清空后应无事件")
	}
}

// TestSiteWafFieldViaUpdateAPI PUT /sites/:id 携带 waf:非法 mode 400;合法整体替换并回显。
func TestSiteWafFieldViaUpdateAPI(t *testing.T) {
	e := newEnv(t)
	siteID, _ := shareCreateStaticSite(t, e, e.token, "site-waf.example.com")

	// 非法 mode → 400
	resp := e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", siteID), map[string]any{
		"waf": map[string]any{"enabled": true, "mode": "off"},
	}, e.token)
	expectEnvelope(t, resp, 400)

	// 合法开启(blocking)→ 响应带 waf 字段
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", siteID), map[string]any{
		"waf": map[string]any{"enabled": true, "mode": "blocking"},
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	waf := out["data"].(map[string]any)["waf"].(map[string]any)
	if waf["enabled"] != true || waf["mode"] != "blocking" {
		t.Fatalf("waf 字段不符: %v", waf)
	}

	// 整体替换回 detection
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", siteID), map[string]any{
		"waf": map[string]any{"enabled": true, "mode": "detection"},
	}, e.token)
	out = expectEnvelope(t, resp, 200)
	waf = out["data"].(map[string]any)["waf"].(map[string]any)
	if waf["mode"] != "detection" {
		t.Fatalf("waf 替换不符: %v", waf)
	}
}
