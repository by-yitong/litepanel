package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// mockPanel 记录请求并按路由返回 envelope。
type mockPanel struct {
	mu       sync.Mutex
	requests []recordedRequest
	// failPaths 这些路径返回错误 envelope(带 hint)。
	failPaths map[string]bool
}

type recordedRequest struct {
	Method string
	Path   string
	Auth   string
	Source string
	Body   map[string]any
}

func (m *mockPanel) handler(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	rec := recordedRequest{
		Method: r.Method, Path: r.URL.Path,
		Auth: r.Header.Get("Authorization"), Source: r.Header.Get("X-LitePanel-Source"),
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &rec.Body)
	}
	m.mu.Lock()
	m.requests = append(m.requests, rec)
	m.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if m.failPaths[r.URL.Path] {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":400,"message":"域名已被占用","hint":"换一个域名或先删除旧站点","data":null}`))
		return
	}
	switch {
	case r.URL.Path == "/api/v1/sites" && r.Method == http.MethodGet:
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"id":1,"domains":["example.com"],"type":"static","httpsMode":"http","enabled":true,"remark":""}]}`))
	case r.URL.Path == "/api/v1/apps/2/logs":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("line1\nline2\n"))
	case r.URL.Path == "/api/v1/deploy":
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"taskId":42}}`))
	default:
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"ok":true}}`))
	}
}

func newMock(t *testing.T) (*mockPanel, string) {
	t.Helper()
	m := &mockPanel{failPaths: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(m.handler))
	t.Cleanup(srv.Close)
	return m, srv.URL
}

// runCLI 以隔离的 HOME/环境跑 CLI(避免读到真实配置文件)。
func runCLI(t *testing.T, url string, args ...string) (int, string, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("LITEPANEL_URL", url)
	t.Setenv("LITEPANEL_TOKEN", "test-token")
	var out, errOut strings.Builder
	code := runWithStdin(args, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestSiteListTableAndHeaders(t *testing.T) {
	m, url := newMock(t)
	code, out, _ := runCLI(t, url, "site", "list")
	if code != 0 {
		t.Fatalf("exit=%d out=%s", code, out)
	}
	if !strings.Contains(out, "example.com") || !strings.Contains(out, "DOMAINS") {
		t.Fatalf("表格输出缺失: %s", out)
	}
	req := m.requests[0]
	if req.Path != "/api/v1/sites" || req.Auth != "Bearer test-token" || req.Source != "cli" {
		t.Fatalf("请求头/路径不对: %+v", req)
	}
}

func TestGlobalJSONAnywhere(t *testing.T) {
	_, url := newMock(t)
	code, out, _ := runCLI(t, url, "site", "list", "--json")
	if code != 0 || !strings.Contains(out, `"domains"`) {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

func TestSiteCreateFlags(t *testing.T) {
	m, url := newMock(t)
	code, _, errOut := runCLI(t, url, "site", "create",
		"--domain", "a.example.com", "--domain", "b.example.com",
		"--type", "node", "--command", "node server.js", "--work-dir", "/srv/app",
		"--port", "3000", "--env", "NODE_ENV=production")
	if code != 0 {
		t.Fatalf("exit=%d err=%s", code, errOut)
	}
	body := m.requests[0].Body
	if body["type"] != "node" || body["httpsMode"] != "http" || body["port"] != float64(3000) {
		t.Fatalf("请求体不对: %+v", body)
	}
	domains, _ := body["domains"].([]any)
	if len(domains) != 2 || domains[0] != "a.example.com" {
		t.Fatalf("domains 不对: %+v", body["domains"])
	}
	env, _ := body["env"].([]any)
	if len(env) != 1 || env[0].(map[string]any)["name"] != "NODE_ENV" {
		t.Fatalf("env 不对: %+v", body["env"])
	}
}

func TestSiteStartMapsToEnable(t *testing.T) {
	m, url := newMock(t)
	code, _, _ := runCLI(t, url, "site", "stop", "5")
	if code != 0 {
		t.Fatalf("exit=%d", code)
	}
	req := m.requests[0]
	if req.Path != "/api/v1/sites/5/operations" || req.Body["operation"] != "disable" {
		t.Fatalf("stop 应映射 disable: %+v", req)
	}
}

func TestAppCreatePortAndVolume(t *testing.T) {
	m, url := newMock(t)
	code, _, errOut := runCLI(t, url, "app", "create", "--name", "api", "--mode", "docker",
		"--image", "nginx:latest", "--port", "8080:80", "--port", "5353:53/udp",
		"--volume", "/srv/data:/data")
	if code != 0 {
		t.Fatalf("exit=%d err=%s", code, errOut)
	}
	ports, _ := m.requests[0].Body["ports"].([]any)
	if len(ports) != 2 || ports[1].(map[string]any)["protocol"] != "udp" {
		t.Fatalf("ports 不对: %+v", m.requests[0].Body["ports"])
	}
}

func TestAppLogsTextAndJSON(t *testing.T) {
	_, url := newMock(t)
	code, out, _ := runCLI(t, url, "app", "logs", "2", "--tail", "50")
	if code != 0 || !strings.Contains(out, "line1") {
		t.Fatalf("code=%d out=%s", code, out)
	}
	code, out, _ = runCLI(t, url, "--json", "app", "logs", "2")
	if code != 0 || !strings.Contains(out, `"logs"`) {
		t.Fatalf("json logs: code=%d out=%s", code, out)
	}
}

func TestAPIErrorHintAndExitCode(t *testing.T) {
	m, url := newMock(t)
	m.failPaths["/api/v1/sites"] = true
	code, _, errOut := runCLI(t, url, "site", "create", "--domain", "x.com", "--type", "static")
	if code != 1 || !strings.Contains(errOut, "域名已被占用") || !strings.Contains(errOut, "换一个域名") {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	code, _, errOut = runCLI(t, url, "--json", "site", "create", "--domain", "x.com", "--type", "static")
	if code != 1 || !strings.Contains(errOut, `"hint"`) || !strings.Contains(errOut, `"code":400`) {
		t.Fatalf("json 错误: code=%d err=%s", code, errOut)
	}
}

func TestUsageErrors(t *testing.T) {
	_, url := newMock(t)
	for _, args := range [][]string{
		{"site", "create", "--type", "static"},       // 缺 domain
		{"site", "delete", "abc"},                    // id 非法
		{"nosuchcmd"},                                // 未知命令
		{"deploy", "--name", "x", "--source", "git"}, // git 缺 url
		{"apply"}, // 缺 -f
	} {
		if code, _, _ := runCLI(t, url, args...); code != 2 {
			t.Fatalf("%v 应退出 2,实际 %d", args, code)
		}
	}
}

func TestApplyYAML(t *testing.T) {
	m, url := newMock(t)
	manifest := filepath.Join(t.TempDir(), "manifest.yaml")
	content := "sites:\n  - domains: [example.com]\n    type: static\n    httpsMode: http\n"
	if err := os.WriteFile(manifest, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runCLI(t, url, "apply", "-f", manifest, "--dry-run", "--prune")
	if code != 0 {
		t.Fatalf("exit=%d err=%s", code, errOut)
	}
	req := m.requests[0]
	if req.Path != "/api/v1/apply" || req.Body["dryRun"] != true || req.Body["prune"] != true {
		t.Fatalf("apply 请求不对: %+v", req)
	}
	man, _ := req.Body["manifest"].(map[string]any)
	sites, _ := man["sites"].([]any)
	if len(sites) != 1 || sites[0].(map[string]any)["type"] != "static" {
		t.Fatalf("manifest 解析不对: %+v", man)
	}
}

func TestDeployPayload(t *testing.T) {
	m, url := newMock(t)
	code, out, errOut := runCLI(t, url, "deploy", "--name", "my-api", "--source", "git",
		"--url", "https://github.com/user/repo.git", "--runtime", "go",
		"--domain", "api.example.com", "--port", "8080", "--env", "A=1", "--env", "B=2")
	if code != 0 {
		t.Fatalf("exit=%d err=%s", code, errOut)
	}
	if !strings.Contains(out, "42") {
		t.Fatalf("应输出 taskId: %s", out)
	}
	body := m.requests[0].Body
	env, _ := body["env"].(map[string]any)
	source, _ := body["source"].(map[string]any)
	if source["kind"] != "git" || source["url"] != "https://github.com/user/repo.git" ||
		body["port"] != float64(8080) || env["A"] != "1" || env["B"] != "2" {
		t.Fatalf("deploy 请求体不对: %+v", body)
	}
}

func TestConfigPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	cfgDir := filepath.Join(home, ".config", "litepanel")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"),
		[]byte(`{"url":"http://file:1","token":"file-token"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LITEPANEL_URL", "")
	t.Setenv("LITEPANEL_TOKEN", "")
	cfg, err := LoadConnConfig("", "")
	if err != nil || cfg.URL != "http://file:1" || cfg.Token != "file-token" {
		t.Fatalf("配置文件未生效: %+v err=%v", cfg, err)
	}
	t.Setenv("LITEPANEL_URL", "http://env:2")
	cfg, _ = LoadConnConfig("", "")
	if cfg.URL != "http://env:2" || cfg.Token != "file-token" {
		t.Fatalf("环境变量应覆盖文件: %+v", cfg)
	}
	cfg, _ = LoadConnConfig("http://flag:3/", "flag-token")
	if cfg.URL != "http://flag:3" || cfg.Token != "flag-token" {
		t.Fatalf("旗标应最高优先: %+v", cfg)
	}
}

func TestHelp(t *testing.T) {
	_, url := newMock(t)
	code, out, _ := runCLI(t, url, "help")
	if code != 0 || !strings.Contains(out, "site list") || !strings.Contains(out, "mcp") {
		t.Fatalf("help: code=%d out=%s", code, out)
	}
}
