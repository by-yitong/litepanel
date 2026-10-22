package api_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// ---------- Apps(venv,v0.11)----------

// TestAppsCreateWithVenv local 应用 useVenv=true:须指定 ready python 运行环境,
// 成功后发起 project_init 任务(响应 {app, taskId}),装依赖但不自动启动(保持 stopped)。
func TestAppsCreateWithVenv(t *testing.T) {
	e := newEnv(t)
	workDir := t.TempDir()

	// 400:useVenv 无 runtimeId
	resp := e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "venv-nort", "mode": "local", "command": "sleep 1", "workdir": workDir, "useVenv": true,
	}, e.token)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "使用虚拟环境必须指定 Python 运行环境" {
		t.Fatalf("错误信息不符: %v", out["message"])
	}

	// 400:runtimeId 指向非 python 环境
	rtNode := createFakeRuntime(t, e, "node", "20.18.0")
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "venv-node-rt", "mode": "local", "command": "sleep 1", "workdir": workDir,
		"runtimeId": rtNode["id"], "useVenv": true,
	}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "仅 Python 运行环境支持虚拟环境" {
		t.Fatalf("错误信息不符: %v", out["message"])
	}

	// 200:useVenv + python runtime → {app, taskId},venvPath 按约定回填
	rtPy := createFakeRuntime(t, e, "python", "3.12.8")
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "venv-app", "mode": "local", "command": "sleep 1", "workdir": workDir,
		"runtimeId": rtPy["id"], "useVenv": true,
	}, e.token)
	out = expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	app := data["app"].(map[string]any)
	if app == nil {
		t.Fatal("创建应用应返回 app")
	}
	taskID, ok := data["taskId"].(float64)
	if !ok {
		t.Fatalf("useVenv 创建应返回 taskId: %v", data)
	}
	if app["venvPath"] != filepath.Join(workDir, ".venv") {
		t.Fatalf("venvPath 不符: %v", app["venvPath"])
	}
	appID := int(app["id"].(float64))

	// 任务成功(无 requirements.txt → 跳过装依赖),不自动启动 → 保持 stopped
	if status := waitTaskFinished(t, e, int(taskID)); status != "success" {
		t.Fatalf("project_init 任务应成功: %s", status)
	}
	if _, err := os.Stat(filepath.Join(workDir, ".venv", "bin")); err != nil {
		t.Fatalf("venv/bin 应已创建: %v", err)
	}
	if status, _ := getAppStatus(t, e, appID); status != "stopped" {
		t.Fatalf("venv 创建不应自动启动应用: %s", status)
	}
}

// TestAppVenvEndpoint POST /apps/:id/venv:404/400 分支与成功路径(venvPath 兜底回填 + 任务发起)。
func TestAppVenvEndpoint(t *testing.T) {
	e := newEnv(t)
	rtNode := createFakeRuntime(t, e, "node", "20.18.0")
	rtPy := createFakeRuntime(t, e, "python", "3.12.8")

	// 404:应用不存在
	resp := e.do(t, http.MethodPost, "/api/v1/apps/9999/venv", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 400:runtimeId 为空
	app := createLocalApp(t, e, "venv-no-rt", "sleep 1", t.TempDir())
	id := int(app["id"].(float64))
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/apps/%d/venv", id), nil, e.token)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "使用虚拟环境必须指定 Python 运行环境" {
		t.Fatalf("错误信息不符: %v", out["message"])
	}

	// 400:runtimeId 非 python
	app2 := createLocalAppWithRuntime(t, e, "venv-node-rt", "sleep 1", t.TempDir(), rtNode["id"].(uint))
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/apps/%d/venv", int(app2["id"].(float64))), nil, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "仅 Python 运行环境支持虚拟环境" {
		t.Fatalf("错误信息不符: %v", out["message"])
	}

	// 400:应用运行中
	workDir := t.TempDir()
	app3 := createLocalAppWithRuntime(t, e, "venv-running", "sleep 30", workDir, rtPy["id"].(uint))
	id3 := int(app3["id"].(float64))
	operateApp(t, e, id3, "start")
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/apps/%d/venv", id3), nil, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "应用运行中,无法创建虚拟环境" {
		t.Fatalf("错误信息不符: %v", out["message"])
	}
	operateApp(t, e, id3, "stop")

	// 200:stopped + python runtime → taskId;venvPath 兜底回填,任务成功建出 venv
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/apps/%d/venv", id3), nil, e.token)
	out = expectEnvelope(t, resp, 200)
	taskID, ok := out["data"].(map[string]any)["taskId"].(float64)
	if !ok {
		t.Fatalf("应返回 taskId: %v", out["data"])
	}
	if status := waitTaskFinished(t, e, int(taskID)); status != "success" {
		t.Fatalf("venv 任务应成功: %s", status)
	}
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", id3), nil, e.token)
	app = expectEnvelope(t, resp, 200)["data"].(map[string]any)
	if app["venvPath"] != filepath.Join(workDir, ".venv") {
		t.Fatalf("venvPath 未回填: %v", app["venvPath"])
	}
	if _, err := os.Stat(filepath.Join(workDir, ".venv", "bin")); err != nil {
		t.Fatalf("venv/bin 应已创建: %v", err)
	}
	// 清理:卸载应用(避免遗留 sleep 进程)
	operateApp(t, e, id3, "uninstall")
}

// createLocalAppWithRuntime 创建带 runtimeId 的 local 应用(测试辅助)。
func createLocalAppWithRuntime(t *testing.T, e *env, name, command, workdir string, runtimeID uint) map[string]any {
	t.Helper()
	body := map[string]any{
		"name":      name,
		"mode":      "local",
		"command":   command,
		"workdir":   workdir,
		"runtimeId": runtimeID,
	}
	resp := e.do(t, http.MethodPost, "/api/v1/apps", body, e.token)
	out := expectEnvelope(t, resp, 200)
	app, _ := out["data"].(map[string]any)["app"].(map[string]any)
	if app == nil {
		t.Fatal("创建应用应返回 app")
	}
	return app
}
