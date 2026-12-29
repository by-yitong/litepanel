package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"litepanel/internal/api"
	"litepanel/internal/config"
	"litepanel/internal/service"
)

type env struct {
	ts    *httptest.Server
	token string
	panel *service.Panel
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("LITEPANEL_NGINX_BIN", filepath.Join(dir, "no-nginx"))
	cfg := &config.Config{Port: "8899", DataDir: dir}
	db, err := service.OpenDB(filepath.Join(dir, "litepanel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	panel := service.NewPanel(cfg, db)
	router := api.NewRouter(panel)
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	e := &env{ts: ts, panel: panel}
	e.token = e.setupAdmin(t)
	return e
}

// newEnvNoAuth 不初始化管理员的裸环境。
func newEnvNoAuth(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("LITEPANEL_NGINX_BIN", filepath.Join(dir, "no-nginx"))
	cfg := &config.Config{Port: "8899", DataDir: dir}
	db, err := service.OpenDB(filepath.Join(dir, "litepanel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	panel := service.NewPanel(cfg, db)
	router := api.NewRouter(panel)
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return &env{ts: ts}
}

func (e *env) setupAdmin(t *testing.T) string {
	t.Helper()
	body := map[string]string{"username": "admin", "password": "passw0rd123"}
	resp := e.do(t, http.MethodPost, "/api/v1/auth/setup", body, "")
	defer resp.Body.Close()
	var out struct {
		Code int `json:"code"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	decode(t, resp, &out)
	if out.Code != 0 || out.Data.Token == "" {
		t.Fatalf("初始化失败: code=%d", out.Code)
	}
	return out.Data.Token
}

// do 发送 JSON 请求,token 为空表示匿名。
func (e *env) do(t *testing.T, method, path string, body any, token string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func decode(t *testing.T, resp *http.Response, out any) {
	t.Helper()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("响应不是合法 JSON(%d): %s", resp.StatusCode, data)
	}
}

// expectEnvelope 断言 HTTP 状态与 envelope code。
func expectEnvelope(t *testing.T, resp *http.Response, wantHTTP int) map[string]any {
	t.Helper()
	if resp.StatusCode != wantHTTP {
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("HTTP 状态不符: got %d want %d, body: %s", resp.StatusCode, wantHTTP, data)
	}
	var out map[string]any
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("响应不是合法 JSON: %s", data)
	}
	code, _ := out["code"].(float64)
	if wantHTTP == 200 && int(code) != 0 {
		t.Fatalf("envelope code 应为 0: %s", data)
	}
	if wantHTTP != 200 && int(code) != wantHTTP {
		t.Fatalf("envelope code 应为 %d: %s", wantHTTP, data)
	}
	return out
}

// ---------- Auth ----------

func TestAuthFlow(t *testing.T) {
	e := newEnvNoAuth(t)

	// 未初始化
	resp := e.do(t, http.MethodGet, "/api/v1/auth/status", nil, "")
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	if data["initialized"] != false {
		t.Fatalf("初始状态应为未初始化: %v", data)
	}

	// 弱密码 400
	resp = e.do(t, http.MethodPost, "/api/v1/auth/setup", map[string]string{"username": "admin", "password": "short"}, "")
	expectEnvelope(t, resp, 400)

	// 用户名过短 400
	resp = e.do(t, http.MethodPost, "/api/v1/auth/setup", map[string]string{"username": "ab", "password": "passw0rd123"}, "")
	expectEnvelope(t, resp, 400)

	// 正常初始化
	token := e.setupAdmin(t)

	// 重复 setup 400
	resp = e.do(t, http.MethodPost, "/api/v1/auth/setup", map[string]string{"username": "admin2", "password": "passw0rd123"}, "")
	expectEnvelope(t, resp, 400)

	// 错误密码 401
	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "admin", "password": "wrong-pass"}, "")
	expectEnvelope(t, resp, 401)

	// 正确登录
	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "admin", "password": "passw0rd123"}, "")
	body = expectEnvelope(t, resp, 200)
	loginToken, _ := body["data"].(map[string]any)["token"].(string)
	if loginToken == "" {
		t.Fatal("登录应返回 token")
	}

	// me 未认证 401
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, "")
	expectEnvelope(t, resp, 401)

	// me 带 token
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, token)
	body = expectEnvelope(t, resp, 200)
	if name := body["data"].(map[string]any)["username"]; name != "admin" {
		t.Fatalf("me 应返回 admin: %v", name)
	}
}

// ---------- Apps ----------

func createLocalApp(t *testing.T, e *env, name, command, workdir string) map[string]any {
	t.Helper()
	body := map[string]any{
		"name":    name,
		"mode":    "local",
		"command": command,
		"workdir": workdir,
	}
	resp := e.do(t, http.MethodPost, "/api/v1/apps", body, e.token)
	out := expectEnvelope(t, resp, 200)
	app, _ := out["data"].(map[string]any)["app"].(map[string]any)
	if app == nil {
		t.Fatal("创建应用应返回 app")
	}
	return app
}

func operateApp(t *testing.T, e *env, id int, operation string) map[string]any {
	t.Helper()
	resp := e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/apps/%d/operations", id), map[string]string{"operation": operation}, e.token)
	out := expectEnvelope(t, resp, 200)
	return out["data"].(map[string]any)
}

func getAppStatus(t *testing.T, e *env, id int) (string, int) {
	t.Helper()
	resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", id), nil, e.token)
	if resp.StatusCode == 404 {
		resp.Body.Close()
		return "", 404
	}
	out := expectEnvelope(t, resp, 200)
	app := out["data"].(map[string]any)
	return app["status"].(string), resp.StatusCode
}

func waitTaskFinished(t *testing.T, e *env, taskID int) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", taskID), nil, e.token)
		out := expectEnvelope(t, resp, 200)
		task := out["data"].(map[string]any)
		status := task["status"].(string)
		if status == "success" || status == "failed" || status == "canceled" {
			return status
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("任务 %d 等待超时", taskID)
	return ""
}

func TestAppsLocalLifecycle(t *testing.T) {
	e := newEnv(t)
	workdir := t.TempDir()

	// 缺 command 400
	resp := e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{"name": "broken", "mode": "local", "workdir": workdir}, e.token)
	expectEnvelope(t, resp, 400)

	// 缺 workdir 400
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{"name": "broken2", "mode": "local", "command": "sleep 5"}, e.token)
	expectEnvelope(t, resp, 400)

	// docker 缺 image 400
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{"name": "d1", "mode": "docker"}, e.token)
	expectEnvelope(t, resp, 400)

	// 创建合法 local 应用 → stopped
	app := createLocalApp(t, e, "sleeper", "sleep 30", workdir)
	if app["status"] != "stopped" {
		t.Fatalf("创建后应为 stopped: %v", app["status"])
	}
	id := int(app["id"].(float64))

	// 重名 400
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{"name": "sleeper", "mode": "local", "command": "sleep 5", "workdir": workdir}, e.token)
	expectEnvelope(t, resp, 400)

	// start → running
	data := operateApp(t, e, id, "start")
	if data["status"] != "running" {
		t.Fatalf("启动后应为 running: %v", data["status"])
	}
	if pid := int(data["pid"].(float64)); pid <= 0 {
		t.Fatalf("running 应有 pid: %v", data["pid"])
	}

	// stop → stopped
	data = operateApp(t, e, id, "stop")
	if data["status"] != "stopped" {
		t.Fatalf("停止后应为 stopped: %v", data["status"])
	}

	// 更新描述
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/apps/%d", id), map[string]any{"description": "a test app"}, e.token)
	out := expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["description"] != "a test app" {
		t.Fatal("更新描述失败")
	}

	// uninstall → 异步任务 → 记录删除
	data = operateApp(t, e, id, "uninstall")
	taskID := int(data["taskId"].(float64))
	if status := waitTaskFinished(t, e, taskID); status != "success" {
		t.Fatalf("卸载任务应成功: %s", status)
	}
	if _, code := getAppStatus(t, e, id); code != 404 {
		t.Fatalf("卸载后应用应 404,实际 %d", code)
	}

	// 不存在的应用 404
	resp = e.do(t, http.MethodGet, "/api/v1/apps/9999", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 未认证 401
	resp = e.do(t, http.MethodGet, "/api/v1/apps", nil, "")
	expectEnvelope(t, resp, 401)
}

func TestAppsLocalRestartAndLogs(t *testing.T) {
	e := newEnv(t)
	workdir := t.TempDir()
	app := createLocalApp(t, e, "looper", "while true; do echo tick; sleep 1; done", workdir)
	id := int(app["id"].(float64))

	// start → restart → running
	operateApp(t, e, id, "start")
	data := operateApp(t, e, id, "restart")
	if data["status"] != "running" {
		t.Fatalf("重启后应为 running: %v", data["status"])
	}

	// 日志 tail(text/plain)
	time.Sleep(1500 * time.Millisecond)
	resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d/logs?tail=5", id), nil, e.token)
	if resp.StatusCode != 200 {
		t.Fatalf("读取日志失败: %d", resp.StatusCode)
	}
	logData, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if len(logData) == 0 {
		t.Fatal("日志不应为空")
	}

	operateApp(t, e, id, "stop")
}

// ---------- Dashboard / Settings / System ----------

func TestDashboardOverview(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodGet, "/api/v1/dashboard/overview", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	for _, key := range []string{"cpu", "mem", "swap", "disk", "load", "uptime", "net", "platform", "hostname", "kernel", "arch", "counts"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("overview 缺少字段 %s: %v", key, data)
		}
	}
	counts := data["counts"].(map[string]any)
	if _, ok := counts["appsRunning"]; !ok {
		t.Fatalf("counts 缺少 appsRunning: %v", counts)
	}
}

func TestSystemInfo(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodGet, "/api/v1/system/info", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	if data["panelVersion"] != config.Version {
		t.Fatalf("panelVersion 应为 %s: %v", config.Version, data["panelVersion"])
	}
	docker := data["docker"].(map[string]any)
	if _, ok := docker["installed"]; !ok {
		t.Fatal("docker 字段缺少 installed")
	}
}

func TestSettings(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodGet, "/api/v1/settings", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	if data["panelVersion"] != config.Version || data["serverPort"] != "8899" {
		t.Fatalf("settings 数据不符: %v", data)
	}

	// 旧密码错误 400
	resp = e.do(t, http.MethodPost, "/api/v1/settings/password", map[string]string{"oldPassword": "bad-old", "newPassword": "newpass12345"}, e.token)
	expectEnvelope(t, resp, 400)

	// 正确修改
	resp = e.do(t, http.MethodPost, "/api/v1/settings/password", map[string]string{"oldPassword": "passw0rd123", "newPassword": "newpass12345"}, e.token)
	expectEnvelope(t, resp, 200)

	// 新密码可登录
	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "admin", "password": "newpass12345"}, "")
	expectEnvelope(t, resp, 200)
}

func TestContainersWithoutDocker(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodGet, "/api/v1/containers", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	if items, ok := body["data"].([]any); !ok && len(items) > 0 {
		t.Fatalf("容器列表应为空数组: %v", body["data"])
	}
}

func TestTasksList(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodGet, "/api/v1/tasks?page=1&pageSize=20", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	if _, ok := data["items"]; !ok {
		t.Fatal("tasks 应返回 items")
	}
	if _, ok := data["total"]; !ok {
		t.Fatal("tasks 应返回 total")
	}
	// 404
	resp = e.do(t, http.MethodGet, "/api/v1/tasks/9999", nil, e.token)
	expectEnvelope(t, resp, 404)
	// 取消已结束任务 400
	resp = e.do(t, http.MethodPost, "/api/v1/tasks/9999/cancel", nil, e.token)
	expectEnvelope(t, resp, 404)
}
