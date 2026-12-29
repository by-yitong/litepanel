package api_test

import (
	"fmt"
	"net/http"
	"testing"
)

// TestSiteCustomPortsAPI 创建/更新站点 listenPort/httpsPort 透传与校验:
// 响应回显字段,同域名同端口 400,更新传 0 恢复默认。
func TestSiteCustomPortsAPI(t *testing.T) {
	e := newEnv(t)

	site := createSiteBody(t, e, map[string]any{
		"domains":    []string{"cdn.example.com"},
		"type":       "proxy",
		"upstream":   "127.0.0.1:3000",
		"httpsMode":  "http",
		"listenPort": 8080,
		"httpsPort":  8443,
	})
	if site["listenPort"] != float64(8080) || site["httpsPort"] != float64(8443) {
		t.Fatalf("创建响应应回显自定义端口: %v", site)
	}
	id := int(site["id"].(float64))

	// 同域名同端口再建 → 400;同域名不同端口 → 200
	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"cdn.example.com"}, "type": "proxy",
		"upstream": "127.0.0.1:3000", "httpsMode": "http", "listenPort": 8080,
	}, e.token)
	expectEnvelope(t, resp, 400)
	createSiteBody(t, e, map[string]any{
		"domains": []string{"cdn.example.com"}, "type": "proxy",
		"upstream": "127.0.0.1:3000", "httpsMode": "http", "listenPort": 9090,
	})

	// 越界端口 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"bad.example.com"}, "type": "proxy",
		"upstream": "127.0.0.1:3000", "httpsMode": "http", "listenPort": 65536,
	}, e.token)
	expectEnvelope(t, resp, 400)

	// 更新端口;传 0 恢复默认
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{
		"listenPort": 10080,
	}, e.token)
	updated := expectEnvelope(t, resp, 200)["data"].(map[string]any)
	if updated["listenPort"] != float64(10080) || updated["httpsPort"] != float64(8443) {
		t.Fatalf("更新后端口不符: %v", updated)
	}
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{
		"listenPort": 0, "httpsPort": 0,
	}, e.token)
	updated = expectEnvelope(t, resp, 200)["data"].(map[string]any)
	if updated["listenPort"] != float64(0) || updated["httpsPort"] != float64(0) {
		t.Fatalf("传 0 应恢复默认端口: %v", updated)
	}
}
