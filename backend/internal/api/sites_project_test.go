package api_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litepanel/internal/model"
)

// ---------- Sites(项目类型 node/go/python/java,v0.11)----------

// createFakeRuntime 注入一条 ready 运行环境记录并落盘假主程序;python 的假 python3 实现
// 「python3 -m venv <dir>」:创建 <dir>/bin 并放入可执行的假 pip3(exit 0),供依赖安装步骤使用。
func createFakeRuntime(t *testing.T, e *env, name, version string) map[string]any {
	t.Helper()
	installPath := filepath.Join(e.panel.Cfg.DataDir, "runtimes", name, version)
	if err := os.MkdirAll(filepath.Join(installPath, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(installPath, "bin", name)
	if name == "python" {
		binPath = filepath.Join(installPath, "bin", "python3")
		script := "#!/bin/sh\n" +
			"if [ \"$1\" = \"-m\" ] && [ \"$2\" = \"venv\" ] && [ \"$3\" != \"\" ]; then\n" +
			"  mkdir -p \"$3/bin\"\n" +
			"  printf '#!/bin/sh\\nexit 0\\n' > \"$3/bin/pip3\"\n" +
			"  chmod +x \"$3/bin/pip3\"\n" +
			"fi\nexit 0\n"
		if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(binPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := model.Runtime{
		Name: name, Version: version, Status: model.RuntimeStatusReady,
		InstallPath: installPath, BinPath: binPath,
	}
	if err := e.panel.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	return map[string]any{"id": rt.ID, "name": rt.Name, "installPath": installPath, "binPath": binPath}
}

// waitForAppRunning 轮询应用状态至 running(自动启动在 project_init 任务末尾,上限 5s)。
func waitForAppRunning(t *testing.T, e *env, appID int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, code := getAppStatus(t, e, appID)
		if code == 200 && status == "running" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("应用 %d 等待 running 超时(当前 %s/%d)", appID, status, code)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSitesProjectNodeCreateOrchestration node 站点编排:建应用 + upstream 回填 + 响应 appId/taskId、
// env/runtimeId 透传、project_init 任务成功(无 package.json 跳过装依赖)后自动启动。
func TestSitesProjectNodeCreateOrchestration(t *testing.T) {
	e := newEnv(t)
	rt := createFakeRuntime(t, e, "node", "22.11.0")
	workDir := t.TempDir() // 无 package.json → 依赖安装跳过(记日志,不算失败)

	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains":     []string{"node.example.com"},
		"type":        "node",
		"command":     "sleep 30",
		"port":        8181,
		"workDir":     workDir,
		"runtimeId":   rt["id"],
		"env":         []map[string]any{{"name": "NODE_ENV", "value": "production"}},
		"installDeps": true,
		"httpsMode":   "auto",
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	site := data["site"].(map[string]any)
	if site == nil {
		t.Fatal("创建 node 站点应返回 site")
	}
	appID, _ := data["appId"].(float64)
	taskID, hasTask := data["taskId"].(float64)
	if appID <= 0 || !hasTask {
		t.Fatalf("项目类型响应应带 appId/taskId: %v", data)
	}
	if site["upstream"] != "127.0.0.1:8181" || int(site["upstreamAppId"].(float64)) != int(appID) {
		t.Fatalf("upstream/upstreamAppId 回填不符: %v %v", site["upstream"], site["upstreamAppId"])
	}

	// 关联应用:归属创建者、env/runtimeId 透传、autoStart
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", int(appID)), nil, e.token)
	app := expectEnvelope(t, resp, 200)["data"].(map[string]any)
	if app["mode"] != "local" || app["name"] != "node.example.com" ||
		app["command"] != "sleep 30" || app["workdir"] != workDir ||
		app["ownerUsername"] != "admin" || app["autostart"] != true {
		t.Fatalf("node 关联应用不符: %v", app)
	}
	if v, _ := app["runtimeId"].(float64); int(v) != int(rt["id"].(uint)) {
		t.Fatalf("runtimeId 未透传: %v", app["runtimeId"])
	}
	envArr, _ := app["env"].([]any)
	if len(envArr) != 1 {
		t.Fatalf("env 未透传: %v", app["env"])
	} else if ev := envArr[0].(map[string]any); ev["name"] != "NODE_ENV" || ev["value"] != "production" {
		t.Fatalf("env 内容不符: %v", ev)
	}

	// project_init 任务成功(清单缺失跳过),任务末尾自动启动 → running
	if status := waitTaskFinished(t, e, int(taskID)); status != "success" {
		t.Fatalf("project_init 任务应成功: %s", status)
	}
	waitForAppRunning(t, e, int(appID))

	// 清理:删站级联卸载(避免遗留 sleep 进程)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", int(site["id"].(float64))), nil, e.token)
	expectEnvelope(t, resp, 200)
	waitForAppGoneByName(t, e, "node.example.com")
}

// TestSitesProjectPythonVenvFlow python 站点 + useVenv:project_init 任务创建 venv、
// requirements.txt 装进 venv(假 pip3),venvPath 回填应用,任务末尾自动启动。
func TestSitesProjectPythonVenvFlow(t *testing.T) {
	e := newEnv(t)
	rt := createFakeRuntime(t, e, "python", "3.13.1")
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "requirements.txt"), []byte("flask\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains":     []string{"py.example.com"},
		"type":        "python",
		"command":     "sleep 30",
		"port":        8182,
		"workDir":     workDir,
		"runtimeId":   rt["id"],
		"useVenv":     true,
		"installDeps": true,
		"httpsMode":   "auto",
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	site := data["site"].(map[string]any)
	appID := int(data["appId"].(float64))
	taskID := int(data["taskId"].(float64))

	// venvPath 按约定 <workDir>/.venv 回填
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", appID), nil, e.token)
	app := expectEnvelope(t, resp, 200)["data"].(map[string]any)
	if app["venvPath"] != filepath.Join(workDir, ".venv") {
		t.Fatalf("venvPath 不符: %v", app["venvPath"])
	}

	if status := waitTaskFinished(t, e, taskID); status != "success" {
		t.Fatalf("venv 初始化任务应成功: %s", status)
	}
	// venv 已创建且假 pip3 就位(依赖经 venv bin 安装)
	if _, err := os.Stat(filepath.Join(workDir, ".venv", "bin", "pip3")); err != nil {
		t.Fatalf("venv/bin/pip3 应存在: %v", err)
	}
	waitForAppRunning(t, e, appID)

	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", int(site["id"].(float64))), nil, e.token)
	expectEnvelope(t, resp, 200)
	waitForAppGoneByName(t, e, "py.example.com")
}

// TestSitesProjectDeleteUnlinksApp go 站点(无 venv/依赖)删除 → 关联应用联动卸载;
// 无异步任务时响应带 appId 不带 taskId。
func TestSitesProjectDeleteUnlinksApp(t *testing.T) {
	e := newEnv(t)
	rt := createFakeRuntime(t, e, "go", "1.23.4")
	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains":   []string{"go.example.com"},
		"type":      "go",
		"command":   "sleep 30",
		"port":      8183,
		"workDir":   t.TempDir(),
		"runtimeId": rt["id"],
		"httpsMode": "auto",
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	if _, ok := data["appId"].(float64); !ok {
		t.Fatalf("应返回 appId: %v", data)
	}
	if data["taskId"] != nil {
		t.Fatalf("无 venv/依赖时不应有 taskId: %v", data["taskId"])
	}
	siteID := int(data["site"].(map[string]any)["id"].(float64))
	appID := int(data["site"].(map[string]any)["upstreamAppId"].(float64))

	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", siteID), nil, e.token)
	expectEnvelope(t, resp, 200)
	deadline := time.Now().Add(5 * time.Second)
	for {
		r := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", appID), nil, e.token)
		if r.StatusCode == http.StatusNotFound {
			r.Body.Close()
			break
		}
		r.Body.Close()
		if time.Now().After(deadline) {
			t.Fatalf("go 站点删除后关联应用 %d 未被卸载", appID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSitesProjectValidation 项目类型专有校验 400:workDir 必填/超长、useVenv 仅 python、
// runtime 名匹配、useVenv 须带 runtimeId、env ≤50、runtimeId 须存在;失败不残留站点/应用。
func TestSitesProjectValidation(t *testing.T) {
	e := newEnv(t)
	rtNode := createFakeRuntime(t, e, "node", "22.11.0")
	rtPy := createFakeRuntime(t, e, "python", "3.13.1")

	post400 := func(body map[string]any, wantMsg string) {
		t.Helper()
		resp := e.do(t, http.MethodPost, "/api/v1/sites", body, e.token)
		out := expectEnvelope(t, resp, 400)
		if wantMsg != "" && out["message"] != wantMsg {
			t.Fatalf("错误信息不符: got %q want %q", out["message"], wantMsg)
		}
	}

	// 400:workDir 缺失(携带 command/port 触发项目编排)
	post400(map[string]any{
		"domains": []string{"v1.example.com"}, "type": "node",
		"command": "sleep 1", "port": 9001, "httpsMode": "auto",
	}, "项目站点需要工作目录")
	// 400:workDir 全空白
	post400(map[string]any{
		"domains": []string{"v2.example.com"}, "type": "node",
		"command": "sleep 1", "port": 9001, "workDir": "   ", "httpsMode": "auto",
	}, "项目站点需要工作目录")
	// 400:workDir 相对路径
	post400(map[string]any{
		"domains": []string{"v8.example.com"}, "type": "node",
		"command": "sleep 1", "port": 9001, "workDir": "relative/path", "httpsMode": "auto",
	}, "工作目录必须为绝对路径")
	// 400:workDir 为根目录
	post400(map[string]any{
		"domains": []string{"v9.example.com"}, "type": "node",
		"command": "sleep 1", "port": 9001, "workDir": "/", "httpsMode": "auto",
	}, "工作目录不能为根目录")
	// 400:workDir 超长(绝对路径 257 字符)
	post400(map[string]any{
		"domains": []string{"v3.example.com"}, "type": "node",
		"command": "sleep 1", "port": 9001, "workDir": "/" + strings.Repeat("a", 256), "httpsMode": "auto",
	}, "工作目录不能超过 256 个字符")
	// 400:useVenv 用于非 python 站点
	post400(map[string]any{
		"domains": []string{"v4.example.com"}, "type": "node",
		"command": "sleep 1", "port": 9001, "workDir": t.TempDir(),
		"runtimeId": rtNode["id"], "useVenv": true, "httpsMode": "auto",
	}, "仅 Python 站点支持虚拟环境")
	// 400:runtime 名与站点类型不匹配(go 站点配 python 环境)
	post400(map[string]any{
		"domains": []string{"v5.example.com"}, "type": "go",
		"command": "./app", "port": 9002, "workDir": t.TempDir(),
		"runtimeId": rtPy["id"], "httpsMode": "auto",
	}, "运行环境不匹配: go 站点需要 go 运行环境")
	// 400:useVenv 未指定 runtimeId
	post400(map[string]any{
		"domains": []string{"v6.example.com"}, "type": "python",
		"command": "sleep 1", "port": 9003, "workDir": t.TempDir(),
		"useVenv": true, "httpsMode": "auto",
	}, "使用虚拟环境必须指定 Python 运行环境")
	// 400:runtimeId 不存在
	post400(map[string]any{
		"domains": []string{"v7.example.com"}, "type": "node",
		"command": "sleep 1", "port": 9001, "workDir": t.TempDir(),
		"runtimeId": 9999, "httpsMode": "auto",
	}, "运行环境不存在")
	// 400:env 超 50 项
	env := make([]map[string]any, 51)
	for i := range env {
		env[i] = map[string]any{"name": fmt.Sprintf("K%d", i), "value": "v"}
	}
	post400(map[string]any{
		"domains": []string{"v8.example.com"}, "type": "node",
		"command": "sleep 1", "port": 9001, "workDir": t.TempDir(), "env": env, "httpsMode": "auto",
	}, "环境变量不能超过 50 项")

	// 以上失败均不残留站点或应用
	var siteCount, appCount int64
	e.panel.DB.Model(&model.Site{}).Count(&siteCount)
	e.panel.DB.Model(&model.App{}).Count(&appCount)
	if siteCount != 0 || appCount != 0 {
		t.Fatalf("校验失败不应留下站点/应用: sites=%d apps=%d", siteCount, appCount)
	}
}

// TestSitesProjectDefaultRuntimeFallback node 站点未传 runtimeId + installDeps:
// 自动解析该类型默认 ready 运行环境回填应用(启动 PATH 与依赖清单推断不落空)。
func TestSitesProjectDefaultRuntimeFallback(t *testing.T) {
	e := newEnv(t)
	rt := createFakeRuntime(t, e, "node", "22.11.0")
	if err := e.panel.DB.Model(&model.Runtime{}).Where("id = ?", rt["id"]).Update("is_default", true).Error; err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "package.json"), []byte(`{"name":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains":     []string{"def.example.com"},
		"type":        "node",
		"command":     "sleep 30",
		"port":        8185,
		"workDir":     workDir,
		"installDeps": true,
		"httpsMode":   "auto",
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	site := data["site"].(map[string]any)
	appID := int(data["appId"].(float64))
	taskID := int(data["taskId"].(float64))

	// 应用自动关联默认 node 运行环境
	r := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", appID), nil, e.token)
	app := expectEnvelope(t, r, 200)["data"].(map[string]any)
	if v, _ := app["runtimeId"].(float64); int(v) != int(rt["id"].(uint)) {
		t.Fatalf("应自动解析默认运行环境: %v", app["runtimeId"])
	}

	if status := waitTaskFinished(t, e, taskID); status != "success" {
		t.Fatalf("project_init 任务应成功: %s", status)
	}
	waitForAppRunning(t, e, appID)

	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", int(site["id"].(float64))), nil, e.token)
	expectEnvelope(t, resp, 200)
	waitForAppGoneByName(t, e, "def.example.com")
}
