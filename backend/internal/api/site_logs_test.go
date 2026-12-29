package api_test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// getText GET text/plain 接口,返回状态码与正文。
func getText(t *testing.T, e *env, path, token string) (int, string) {
	t.Helper()
	resp := e.do(t, http.MethodGet, path, nil, token)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data)
}

func writeLogFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSiteLogsKind 站点日志 kind=access/error 分流、非法 kind 400、空错误日志 200 空文本、tail 生效。
func TestSiteLogsKind(t *testing.T) {
	e := newEnv(t)
	site := createSiteBody(t, e, map[string]any{
		"domains": []string{"logs.example.com"}, "type": "proxy",
		"upstream": "127.0.0.1:8080", "httpsMode": "http",
	})
	id := uint(site["id"].(float64))
	writeLogFile(t, e.panel.Websites.SiteLogPath(id), "access-line-1\naccess-line-2\n")
	writeLogFile(t, e.panel.Websites.SiteErrorLogPath(id), "2026/12/30 [error] upstream timed out\n2026/12/30 [warn] conflicting server name\n")

	// 缺省与 kind=access 读访问日志
	for _, path := range []string{
		fmt.Sprintf("/api/v1/sites/%d/logs", id),
		fmt.Sprintf("/api/v1/sites/%d/logs?kind=access", id),
	} {
		code, body := getText(t, e, path, e.token)
		if code != 200 || !strings.Contains(body, "access-line-1") || strings.Contains(body, "upstream timed out") {
			t.Fatalf("%s 应返回访问日志: %d %q", path, code, body)
		}
	}
	// kind=error 读错误日志
	code, body := getText(t, e, fmt.Sprintf("/api/v1/sites/%d/logs?kind=error", id), e.token)
	if code != 200 || !strings.Contains(body, "upstream timed out") || strings.Contains(body, "access-line") {
		t.Fatalf("kind=error 应返回错误日志: %d %q", code, body)
	}
	// tail=1 只返回最后一行
	code, body = getText(t, e, fmt.Sprintf("/api/v1/sites/%d/logs?kind=error&tail=1", id), e.token)
	if code != 200 || strings.TrimSpace(body) != "2026/12/30 [warn] conflicting server name" {
		t.Fatalf("tail=1 应只返回最后一行: %d %q", code, body)
	}
	// 非法 kind(含路径穿越企图)→ 400
	for _, kind := range []string{"php", "../nginx", "..%2f..%2fetc%2fpasswd", "error.log"} {
		resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d/logs?kind=%s", id, kind), nil, e.token)
		expectEnvelope(t, resp, 400)
	}

	// 空错误日志(文件不存在):200 + 空文本,不报错
	empty := createSiteBody(t, e, map[string]any{
		"domains": []string{"empty.example.com"}, "type": "proxy",
		"upstream": "127.0.0.1:8081", "httpsMode": "http",
	})
	emptyID := uint(empty["id"].(float64))
	code, body = getText(t, e, fmt.Sprintf("/api/v1/sites/%d/logs?kind=error", emptyID), e.token)
	if code != 200 || strings.TrimSpace(body) != "" {
		t.Fatalf("空错误日志应 200 空文本: %d %q", code, body)
	}
}

// TestSiteLogsPermission 普通用户只能看自己站点日志;全局错误日志 admin-only,kind 校验。
func TestSiteLogsPermission(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "logbob")

	adminSite := createSiteBody(t, e, map[string]any{
		"domains": []string{"admin-logs.example.com"}, "type": "proxy",
		"upstream": "127.0.0.1:8080", "httpsMode": "http",
	})
	adminSiteID := uint(adminSite["id"].(float64))
	writeLogFile(t, e.panel.Websites.SiteErrorLogPath(adminSiteID), "secret error line\n")

	// bob 看 admin 站点错误/访问日志 → 404(不泄露存在性)
	for _, kind := range []string{"access", "error"} {
		code, body := getText(t, e, fmt.Sprintf("/api/v1/sites/%d/logs?kind=%s", adminSiteID, kind), bToken)
		if code != 404 || strings.Contains(body, "secret error line") {
			t.Fatalf("bob 看他人站点 kind=%s 日志应 404: %d %q", kind, code, body)
		}
	}
	// 未登录 → 401
	code, _ := getText(t, e, fmt.Sprintf("/api/v1/sites/%d/logs?kind=error", adminSiteID), "")
	if code != 401 {
		t.Fatalf("未登录看站点日志应 401,实际 %d", code)
	}

	// bob 自己的站点:kind=error 可读
	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"bob-logs.example.com"}, "type": "proxy",
		"upstream": "127.0.0.1:8082", "httpsMode": "http",
	}, bToken)
	out := expectEnvelope(t, resp, 200)
	bobSiteID := uint(out["data"].(map[string]any)["site"].(map[string]any)["id"].(float64))
	writeLogFile(t, e.panel.Websites.SiteErrorLogPath(bobSiteID), "bob error line\n")
	code, body := getText(t, e, fmt.Sprintf("/api/v1/sites/%d/logs?kind=error", bobSiteID), bToken)
	if code != 200 || !strings.Contains(body, "bob error line") {
		t.Fatalf("bob 看自己站点错误日志应 200: %d %q", code, body)
	}

	// 全局错误日志:admin 可读(kind 缺省/error),kind=access → 400;普通用户 → 403
	writeLogFile(t, e.panel.Websites.LogPath(), "global nginx error\n")
	for _, path := range []string{"/api/v1/websites/logs", "/api/v1/websites/logs?kind=error"} {
		code, body = getText(t, e, path, e.token)
		if code != 200 || !strings.Contains(body, "global nginx error") {
			t.Fatalf("admin %s 应返回全局错误日志: %d %q", path, code, body)
		}
	}
	resp = e.do(t, http.MethodGet, "/api/v1/websites/logs?kind=access", nil, e.token)
	expectEnvelope(t, resp, 400)
	code, body = getText(t, e, "/api/v1/websites/logs?kind=error", bToken)
	if code != 403 || strings.Contains(body, "global nginx error") {
		t.Fatalf("普通用户看全局错误日志应 403: %d %q", code, body)
	}
}
