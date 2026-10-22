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

// ---------- Sites 项目类型 v0.12 字段(openPort / runUser / envFile / autoRestart)----------

// TestSitesProjectV012Validation v0.12 字段校验 400:openPort 仅项目类型、runUser 须存在且 ≤64、
// envFile 须绝对路径且 ≤512;失败不残留站点/应用。
func TestSitesProjectV012Validation(t *testing.T) {
	e := newEnv(t)

	post400 := func(body map[string]any, wantMsg string) {
		t.Helper()
		resp := e.do(t, http.MethodPost, "/api/v1/sites", body, e.token)
		out := expectEnvelope(t, resp, 400)
		if wantMsg != "" && out["message"] != wantMsg {
			t.Fatalf("错误信息不符: got %q want %q", out["message"], wantMsg)
		}
	}

	// 400:openPort 用于非项目类型
	post400(map[string]any{
		"domains": []string{"w1.example.com"}, "type": "static",
		"openPort": true, "httpsMode": "auto",
	}, "仅项目类型站点支持放行端口")

	base := func(domain string) map[string]any {
		return map[string]any{
			"domains": []string{domain}, "type": "node",
			"command": "sleep 1", "port": 9101, "workDir": t.TempDir(),
			"httpsMode": "auto",
		}
	}
	// 400:runUser 不存在
	body := base("w2.example.com")
	body["runUser"] = "no-such-user-v012"
	post400(body, "运行用户不存在: no-such-user-v012")
	// 400:runUser 超 64 字符
	body = base("w3.example.com")
	body["runUser"] = strings.Repeat("u", 65)
	post400(body, "运行用户不能超过 64 个字符")
	// 400:envFile 相对路径
	body = base("w4.example.com")
	body["envFile"] = "relative/app.env"
	post400(body, "环境文件必须为绝对路径")
	// 400:envFile 超 512 字符
	body = base("w5.example.com")
	body["envFile"] = "/" + strings.Repeat("a", 512)
	post400(body, "环境文件不能超过 512 个字符")

	// 以上失败均不残留站点或应用
	var siteCount, appCount int64
	e.panel.DB.Model(&model.Site{}).Count(&siteCount)
	e.panel.DB.Model(&model.App{}).Count(&appCount)
	if siteCount != 0 || appCount != 0 {
		t.Fatalf("校验失败不应留下站点/应用: sites=%d apps=%d", siteCount, appCount)
	}
}

// TestSitesProjectV012Passthrough v0.12 字段透传:runUser/envFile/autoRestart 落到关联应用,
// openPort=true 建站成功(防火墙放行 best-effort,测试环境无 root 失败仅记日志,不影响响应)。
func TestSitesProjectV012Passthrough(t *testing.T) {
	e := newEnv(t)
	rt := createFakeRuntime(t, e, "node", "22.11.0")
	workDir := t.TempDir()
	envFile := filepath.Join(workDir, "app.env")
	if err := os.WriteFile(envFile, []byte("PORT=9111\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains":     []string{"v012.example.com"},
		"type":        "node",
		"command":     "sleep 30",
		"port":        9111,
		"workDir":     workDir,
		"runtimeId":   rt["id"],
		"runUser":     "root", // 系统必有用户;root 要求在启动时校验,不影响建站与字段透传
		"envFile":     envFile,
		"autoRestart": true,
		"openPort":    true,
		"httpsMode":   "auto",
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	site := data["site"].(map[string]any)
	appID := int(data["appId"].(float64))
	if site["upstream"] != "127.0.0.1:9111" {
		t.Fatalf("upstream 不符: %v", site["upstream"])
	}

	// 关联应用:三字段透传
	r := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", appID), nil, e.token)
	app := expectEnvelope(t, r, 200)["data"].(map[string]any)
	if app["runUser"] != "root" {
		t.Fatalf("runUser 未透传: %v", app["runUser"])
	}
	if app["envFile"] != envFile {
		t.Fatalf("envFile 未透传: %v", app["envFile"])
	}
	if app["autoRestart"] != true {
		t.Fatalf("autoRestart 未透传: %v", app["autoRestart"])
	}

	// 清理:删站级联卸载(回收端口规则为 best-effort,测试环境失败仅记日志)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", int(site["id"].(float64))), nil, e.token)
	expectEnvelope(t, resp, 200)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, code := getAppStatus(t, e, appID); code == 404 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("v012 站点删除后关联应用 %d 未被卸载", appID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ---------- Apps v0.12 字段(runUser / envFile / autoRestart)----------

// TestAppsV012Fields local 应用三字段的创建/更新透传与校验;docker 模式不读取。
func TestAppsV012Fields(t *testing.T) {
	e := newEnv(t)
	workdir := t.TempDir()
	envFile := filepath.Join(workdir, "app.env")
	if err := os.WriteFile(envFile, []byte("K=V\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 400:创建时 runUser 不存在 / envFile 相对路径
	resp := e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "bad-ru", "mode": "local", "command": "sleep 5", "workdir": workdir,
		"runUser": "no-such-user-v012",
	}, e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "bad-ef", "mode": "local", "command": "sleep 5", "workdir": workdir,
		"envFile": "relative.env",
	}, e.token)
	expectEnvelope(t, resp, 400)

	// 创建:三字段透传
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "v012-app", "mode": "local", "command": "sleep 30", "workdir": workdir,
		"runUser": "root", "envFile": envFile, "autoRestart": true,
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	app := out["data"].(map[string]any)["app"].(map[string]any)
	if app["runUser"] != "root" || app["envFile"] != envFile || app["autoRestart"] != true {
		t.Fatalf("创建三字段透传不符: %v", app)
	}
	id := int(app["id"].(float64))

	// 更新:autoRestart 关闭、runUser 清空(nil 字段不动 → envFile 保持)
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/apps/%d", id), map[string]any{
		"autoRestart": false, "runUser": "",
	}, e.token)
	app = expectEnvelope(t, resp, 200)["data"].(map[string]any)
	if app["autoRestart"] != false || app["runUser"] != "" || app["envFile"] != envFile {
		t.Fatalf("更新三字段不符: %v", app)
	}

	// 更新 400:runUser 不存在
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/apps/%d", id), map[string]any{
		"runUser": "no-such-user-v012",
	}, e.token)
	expectEnvelope(t, resp, 400)

	// docker 模式不读取三字段:携带不存在的 runUser,校验不触发(docker 先因缺镜像 400)
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "docker-v012", "mode": "docker", "runUser": "no-such-user-v012",
	}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "Docker 应用必须指定镜像" {
		t.Fatalf("docker 模式应先校验镜像而非 runUser: %v", out["message"])
	}

	// 清理
	data := operateApp(t, e, id, "uninstall")
	if status := waitTaskFinished(t, e, int(data["taskId"].(float64))); status != "success" {
		t.Fatalf("卸载任务应成功: %s", status)
	}
}
