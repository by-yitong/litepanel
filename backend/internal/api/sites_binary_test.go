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
	"litepanel/internal/service"
)

// ---------- Sites(binary,v0.10.1)----------

// binaryBody 构造 type=binary 的建站请求体,mut 为 nil 时原样返回。
func binaryBody(mut func(map[string]any)) map[string]any {
	body := map[string]any{
		"domains":   []string{"bin.example.com"},
		"type":      "binary",
		"command":   "./server --port 8021",
		"port":      8021,
		"workDir":   "/srv/bin",
		"httpsMode": "auto",
	}
	if mut != nil {
		mut(body)
	}
	return body
}

// waitForAppGoneByName 轮询等待同名应用记录消失(联动卸载/回滚为异步任务,上限 5s)。
func waitForAppGoneByName(t *testing.T, e *env, name string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int64
		e.panel.DB.Model(&model.App{}).Where("name = ?", name).Count(&count)
		if count == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("应用 %s 等待卸载超时", name)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSitesBinaryCreateAndValidation binary 站点创建编排:v0.10.1 专有字段校验 400、
// 成功创建联动建出 local 应用并回填 upstreamAppId/upstream、应用重名 400 原样返回且未建站点、
// workDir 缺省由应用层 400(现有 local 校验,原样透传)。
func TestSitesBinaryCreateAndValidation(t *testing.T) {
	e := newEnv(t)

	// 400:缺 command
	resp := e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) { delete(b, "command") }), e.token)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "二进制站点需要启动命令" {
		t.Fatalf("缺 command 错误信息不符: %v", out["message"])
	}
	// 400:command 空白
	resp = e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) { b["command"] = "   " }), e.token)
	expectEnvelope(t, resp, 400)
	// 400:command 超长(501 字符)
	resp = e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) { b["command"] = strings.Repeat("x", 501) }), e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "启动命令不能超过 500 个字符" {
		t.Fatalf("超长 command 错误信息不符: %v", out["message"])
	}
	// 400:缺 port
	resp = e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) { delete(b, "port") }), e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "监听端口需在 1-65535" {
		t.Fatalf("缺 port 错误信息不符: %v", out["message"])
	}
	// 400:port 越界(0 与 65536)
	resp = e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) { b["port"] = 0 }), e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) { b["port"] = 65536 }), e.token)
	expectEnvelope(t, resp, 400)

	// 以上失败均不应留下站点或应用
	var siteCount, appCount int64
	e.panel.DB.Model(&model.Site{}).Count(&siteCount)
	e.panel.DB.Model(&model.App{}).Count(&appCount)
	if siteCount != 0 || appCount != 0 {
		t.Fatalf("校验失败不应留下站点/应用: sites=%d apps=%d", siteCount, appCount)
	}

	// 200:成功创建 → app 建出(mode=local,名=主域名,autoStart)、upstreamAppId/upstream 回填
	resp = e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(nil), e.token)
	out = expectEnvelope(t, resp, 200)
	site, _ := out["data"].(map[string]any)["site"].(map[string]any)
	if site == nil {
		t.Fatal("创建 binary 站点应返回 site")
	}
	if site["type"] != "binary" || site["mode"] != "proxy" || site["root"] != "" {
		t.Fatalf("binary 站点 type/mode/root 不符: %v", site)
	}
	if site["upstream"] != "127.0.0.1:8021" {
		t.Fatalf("upstream 应为 127.0.0.1:8021: %v", site["upstream"])
	}
	appID, _ := site["upstreamAppId"].(float64)
	if appID <= 0 {
		t.Fatalf("upstreamAppId 应回填应用 id: %v", site["upstreamAppId"])
	}
	siteID := int(site["id"].(float64))

	// 关联应用已建出:mode=local、名=主域名、command/workdir/autostart 一致
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", int(appID)), nil, e.token)
	out = expectEnvelope(t, resp, 200)
	app := out["data"].(map[string]any)
	if app["mode"] != "local" || app["name"] != "bin.example.com" ||
		app["command"] != "./server --port 8021" || app["workdir"] != "/srv/bin" || app["autostart"] != true {
		t.Fatalf("binary 关联应用不符: %v", app)
	}

	// 200:workDir 缺省 → 兜底 ~/apps/<主域名归一化> 且目录自动创建
	resp = e.do(t, http.MethodPost, "/api/v1/sites",
		binaryBody(func(b map[string]any) { delete(b, "workDir"); b["domains"] = []string{"bin2.example.com"} }), e.token)
	out = expectEnvelope(t, resp, 200)
	site2, _ := out["data"].(map[string]any)["site"].(map[string]any)
	if site2 == nil {
		t.Fatal("缺省 workDir 的 binary 站点应创建成功")
	}
	app2ID := int(site2["upstreamAppId"].(float64))
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", app2ID), nil, e.token)
	out = expectEnvelope(t, resp, 200)
	wantDir := filepath.Join(e.panel.Cfg.HomeBase, "admin", "apps", "bin2.example.com")
	if app := out["data"].(map[string]any); app["workdir"] != wantDir {
		t.Fatalf("缺省 workDir 应兜底 %s: %v", wantDir, app["workdir"])
	} else if info, err := os.Stat(wantDir); err != nil || !info.IsDir() {
		t.Fatalf("兜底工作目录应已创建: %v", err)
	}
	// 清理第二站点,避免影响后续重名/计数断言
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", int(site2["id"].(float64))), nil, e.token)
	expectEnvelope(t, resp, 200)
	waitForAppGoneByName(t, e, "bin2.example.com")

	// 站点列表/详情正常带回 binary 站点(与 docker 站点同口径:仅 upstreamAppId,应用状态由 /apps 关联)
	resp = e.do(t, http.MethodGet, "/api/v1/sites", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	items, _ := body["data"].([]any)
	if len(items) != 1 {
		t.Fatalf("站点列表应只有 binary 站点 1 项: %v", body["data"])
	}
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d", siteID), nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if detail := out["data"].(map[string]any); detail["type"] != "binary" {
		t.Fatalf("详情 type 不符: %v", detail["type"])
	}

	// app 重名 → 400 原样返回,且尚未建站点(重名校验按归属人隔离,需以同一 viewer 准备)
	if _, _, err := e.panel.Apps.CreateFor(&service.Viewer{ID: 1, Username: "admin", IsAdmin: true}, service.AppSpec{
		Mode: model.AppModeLocal, Name: "dupe.example.com", Command: "sleep 1", Workdir: t.TempDir(),
	}); err != nil {
		t.Fatalf("准备重名应用失败: %v", err)
	}
	resp = e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) {
		b["domains"] = []string{"dupe.example.com"}
	}), e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "应用名称已存在: dupe.example.com" {
		t.Fatalf("重名错误信息不符: %v", out["message"])
	}
	e.panel.DB.Model(&model.Site{}).Where("id <> ?", siteID).Count(&siteCount)
	if siteCount != 0 {
		t.Fatalf("应用重名失败时不应建站点: %d", siteCount)
	}
}

// TestSitesBinaryDeleteUnlinksApp binary 站点删除 → 关联 local 应用被联动卸载(异步,轮询至消失)。
func TestSitesBinaryDeleteUnlinksApp(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) {
		b["domains"] = []string{"del.example.com"}
		b["command"] = "sleep 30"
		b["port"] = 8022
		b["workDir"] = t.TempDir()
	}), e.token)
	out := expectEnvelope(t, resp, 200)
	site := out["data"].(map[string]any)["site"].(map[string]any)
	siteID := int(site["id"].(float64))
	appID := int(site["upstreamAppId"].(float64))

	// 删除站点 → 200
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", siteID), nil, e.token)
	expectEnvelope(t, resp, 200)

	// 关联应用被联动卸载(轮询至 404)
	deadline := time.Now().Add(5 * time.Second)
	for {
		r := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", appID), nil, e.token)
		if r.StatusCode == http.StatusNotFound {
			r.Body.Close()
			break
		}
		r.Body.Close()
		if time.Now().After(deadline) {
			t.Fatalf("binary 站点删除后关联应用 %d 未被卸载", appID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestSitesProxyDeleteKeepsApp proxy 站点(含 upstreamAppId)删除 → 不联动卸载应用(仅 binary 联动)。
func TestSitesProxyDeleteKeepsApp(t *testing.T) {
	e := newEnv(t)
	app := createLocalApp(t, e, "proxy-app", "sleep 30", t.TempDir())
	appID := int(app["id"].(float64))

	site := createSiteBody(t, e, map[string]any{
		"domains":       []string{"keep.example.com"},
		"type":          "proxy",
		"upstreamAppId": appID,
		"httpsMode":     "auto",
	})
	siteID := int(site["id"].(float64))

	resp := e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", siteID), nil, e.token)
	expectEnvelope(t, resp, 200)

	// proxy 站点删除后应用仍在
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/apps/%d", appID), nil, e.token)
	expectEnvelope(t, resp, 200)
}

// TestSitesBinaryRollbackAppOnCreateFailure 建站失败回滚:应用已建、CreateSite 失败(域名被占)
// → 400 返回原错误,刚建的应用被回滚卸载。
func TestSitesBinaryRollbackAppOnCreateFailure(t *testing.T) {
	e := newEnv(t)
	// 先占域名 roll.example.com(proxy 站点)
	createSiteBody(t, e, map[string]any{
		"domains": []string{"roll.example.com"}, "type": "proxy", "upstream": "127.0.0.1:7000", "httpsMode": "auto",
	})

	resp := e.do(t, http.MethodPost, "/api/v1/sites", binaryBody(func(b map[string]any) {
		b["domains"] = []string{"roll.example.com"}
		b["command"] = "sleep 30"
		b["port"] = 8023
		b["workDir"] = t.TempDir()
	}), e.token)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "域名已被站点 1 使用: roll.example.com" {
		t.Fatalf("错误信息不符: %v", out["message"])
	}

	// 回滚:同主域名的应用被卸载(异步,轮询)
	waitForAppGoneByName(t, e, "roll.example.com")
}
