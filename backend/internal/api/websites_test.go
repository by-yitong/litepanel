package api_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/api"
	"litepanel/internal/config"
	"litepanel/internal/model"
	"litepanel/internal/service"
)

// ---------- Websites(Caddy)----------

func TestWebsitesStatusOperateConfig(t *testing.T) {
	e := newEnv(t)

	// status:未安装(data.caddy 包裹)
	resp := e.do(t, http.MethodGet, "/api/v1/websites/status", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)["caddy"].(map[string]any)
	if data["installed"] != false || data["running"] != false {
		t.Fatalf("未安装状态不符: %v", data)
	}
	if data["httpPort"] != float64(80) || data["httpsPort"] != float64(443) {
		t.Fatalf("默认端口应为 80/443: %v", data)
	}
	if data["binaryPath"] == "" || data["configPath"] == "" {
		t.Fatalf("应返回 binaryPath/configPath: %v", data)
	}

	// 未安装时 start → 400
	resp = e.do(t, http.MethodPost, "/api/v1/websites/operations", map[string]string{"operation": "start"}, e.token)
	expectEnvelope(t, resp, 400)
	// 非法操作 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/websites/operations", map[string]string{"operation": "explode"}, e.token)
	expectEnvelope(t, resp, 400)

	// config:无站点无文件 → 空内容
	resp = e.do(t, http.MethodGet, "/api/v1/websites/config", nil, e.token)
	body = expectEnvelope(t, resp, 200)
	if content := body["data"].(map[string]any)["content"].(string); content != "" {
		t.Fatalf("无站点时 content 应为空: %q", content)
	}

	// logs(text/plain,文件不存在返回空)
	resp = e.do(t, http.MethodGet, "/api/v1/websites/logs?tail=10", nil, e.token)
	if resp.StatusCode != 200 {
		t.Fatalf("读取 caddy 日志失败: %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 创建站点后 config 内容包含站点
	createSiteBody(t, e, map[string]any{
		"domains":   []string{"example.com"},
		"type":      "proxy",
		"upstream":  "127.0.0.1:8080",
		"httpsMode": "auto",
	})
	resp = e.do(t, http.MethodGet, "/api/v1/websites/config", nil, e.token)
	body = expectEnvelope(t, resp, 200)
	content := body["data"].(map[string]any)["content"].(string)
	if content == "" {
		t.Fatal("有站点时 content 不应为空")
	}

	// dns-check 缺参数 → 400
	resp = e.do(t, http.MethodGet, "/api/v1/sites/dns-check", nil, e.token)
	expectEnvelope(t, resp, 400)
}

// TestWebsitesInstallVariantValidation install 的 variant 白名单校验:
// 非法值 → 400(不创建任务,不发网络请求);字段缺省走 standard(不在此测,见 service 层)。
func TestWebsitesInstallVariantValidation(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodPost, "/api/v1/websites/install", map[string]string{"variant": "bogus"}, e.token)
	out := expectEnvelope(t, resp, 400)
	if msg, _ := out["message"].(string); !strings.Contains(msg, "bogus") {
		t.Fatalf("错误信息应含非法 variant: %q", msg)
	}
	// 未创建任务
	var count int64
	e.panel.DB.Model(&model.Task{}).Count(&count)
	if count != 0 {
		t.Fatalf("非法 variant 不应创建任务,实际 %d 个", count)
	}
}

// ---------- Sites ----------

func createSiteBody(t *testing.T, e *env, body map[string]any) map[string]any {
	t.Helper()
	resp := e.do(t, http.MethodPost, "/api/v1/sites", body, e.token)
	out := expectEnvelope(t, resp, 200)
	site, _ := out["data"].(map[string]any)["site"].(map[string]any)
	if site == nil {
		t.Fatal("创建站点应返回 site")
	}
	return site
}

func TestSitesCRUDAndValidation(t *testing.T) {
	e := newEnv(t)
	post := func(body map[string]any) map[string]any {
		resp := e.do(t, http.MethodPost, "/api/v1/sites", body, e.token)
		data := expectEnvelope(t, resp, 200)["data"].(map[string]any)
		site, _ := data["site"].(map[string]any)
		if site == nil {
			t.Fatal("创建站点应返回 site")
		}
		return site
	}

	// 400:空 domains
	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:非法域名(字符集)
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"bad_name.example.com"}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:非法域名(缺标签)
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"example"}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:缺 type(binding required)
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"a.example.com"}, "upstream": "127.0.0.1:1", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:proxy 双缺
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"a.example.com"}, "type": "proxy", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:proxy 双给
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"b.example.com"}, "type": "proxy", "upstreamAppId": 1, "upstream": "x:1", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:upstreamAppId 指向不存在的应用
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"c.example.com"}, "type": "proxy", "upstreamAppId": 9999, "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:php 未安装运行环境
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"d.example.com"}, "type": "php", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:非法 type
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"e.example.com"}, "type": "redirect", "upstream": "x:1", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:非法 httpsMode
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"f.example.com"}, "type": "static", "root": "/tmp", "httpsMode": "tls",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:manual 缺证书路径
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"g.example.com"}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "manual",
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 400:manual 证书文件不存在
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"h.example.com"}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "manual",
		"certPath": "/no/such/cert.pem", "keyPath": "/no/such/key.pem",
	}, e.token)
	expectEnvelope(t, resp, 400)

	// 合法创建(proxy + upstream 字符串,enabled 默认 true;mode 由 type 推导)
	site := post(map[string]any{
		"domains":   []string{"example.com", "www.example.com"},
		"type":      "proxy",
		"upstream":  "127.0.0.1:8080",
		"httpsMode": "auto",
	})
	if site["enabled"] != true || site["mode"] != "proxy" || site["httpsMode"] != "auto" {
		t.Fatalf("站点字段不符: %v", site)
	}
	if domains, ok := site["domains"].([]any); !ok || len(domains) != 2 {
		t.Fatalf("domains 不符: %v", site["domains"])
	}
	id := int(site["id"].(float64))

	// 400:域名与其他站点重复
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"other.example.com", "example.com"}, "type": "proxy", "upstream": "127.0.0.1:2", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)

	// 列表
	resp = e.do(t, http.MethodGet, "/api/v1/sites", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	if items, ok := body["data"].([]any); !ok || len(items) != 1 {
		t.Fatalf("站点列表应只有 1 项: %v", body["data"])
	}

	// 详情 / 404
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d", id), nil, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodGet, "/api/v1/sites/9999", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 更新 upstream
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"upstream": "127.0.0.1:9090"}, e.token)
	body = expectEnvelope(t, resp, 200)
	if body["data"].(map[string]any)["upstream"] != "127.0.0.1:9090" {
		t.Fatalf("更新 upstream 失败: %v", body["data"])
	}
	// 更新 400:type 不可变
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"type": "static"}, e.token)
	expectEnvelope(t, resp, 400)
	// 更新 400:与其他站点域名重复(先建第二个站点)
	post(map[string]any{
		"domains": []string{"two.example.com"}, "type": "proxy", "upstream": "127.0.0.1:3", "httpsMode": "auto",
	})
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"domains": []string{"two.example.com"}}, e.token)
	expectEnvelope(t, resp, 400)

	// enable / disable
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/sites/%d/operations", id), map[string]string{"operation": "disable"}, e.token)
	body = expectEnvelope(t, resp, 200)
	if body["data"].(map[string]any)["enabled"] != false {
		t.Fatalf("disable 后应为 false: %v", body["data"])
	}
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/sites/%d/operations", id), map[string]string{"operation": "enable"}, e.token)
	body = expectEnvelope(t, resp, 200)
	if body["data"].(map[string]any)["enabled"] != true {
		t.Fatalf("enable 后应为 true: %v", body["data"])
	}
	// 非法操作 400
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/sites/%d/operations", id), map[string]string{"operation": "reload"}, e.token)
	expectEnvelope(t, resp, 400)

	// 删除 → ok:true,再查 404
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", id), nil, e.token)
	body = expectEnvelope(t, resp, 200)
	if body["data"].(map[string]any)["ok"] != true {
		t.Fatalf("删除应返回 ok:true: %v", body["data"])
	}
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d", id), nil, e.token)
	expectEnvelope(t, resp, 404)
}

// TestSiteManualHTTPSAndNullableUpstream manual 证书校验 + upstreamAppId 显式置 null 清空。
func TestSiteManualHTTPSAndNullableUpstream(t *testing.T) {
	e := newEnv(t)

	// manual + 真实存在的证书文件 → 200
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	key := filepath.Join(dir, "key.pem")
	os.WriteFile(cert, []byte("cert"), 0o644)
	os.WriteFile(key, []byte("key"), 0o600)
	site := createSiteBody(t, e, map[string]any{
		"domains":   []string{"secure.example.com"},
		"type":      "proxy",
		"upstream":  "127.0.0.1:9000",
		"httpsMode": "manual",
		"certPath":  cert,
		"keyPath":   key,
	})
	if site["certPath"] != cert || site["keyPath"] != key {
		t.Fatalf("证书路径不符: %v", site)
	}

	// 建一个 local 应用供 upstreamAppId 引用
	workdir := t.TempDir()
	resp := e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "upstream-app", "mode": "local", "command": "sleep 30", "workdir": workdir,
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	appID := int(out["data"].(map[string]any)["app"].(map[string]any)["id"].(float64))

	// proxy + upstreamAppId(local 应用,非 docker → 生成时回退 upstream,但校验通过)
	site = createSiteBody(t, e, map[string]any{
		"domains":       []string{"app.example.com"},
		"type":          "proxy",
		"upstreamAppId": appID,
		"httpsMode":     "auto",
	})
	id := int(site["id"].(float64))
	if v, ok := site["upstreamAppId"].(float64); !ok || int(v) != appID {
		t.Fatalf("upstreamAppId 不符: %v", site["upstreamAppId"])
	}

	// PUT 显式传 null 清空 upstreamAppId,同时给 upstream → 校验通过
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{
		"upstreamAppId": nil,
		"upstream":      "127.0.0.1:7070",
	}, e.token)
	out = expectEnvelope(t, resp, 200)
	updated := out["data"].(map[string]any)
	if updated["upstreamAppId"] != nil {
		t.Fatalf("显式 null 应清空 upstreamAppId: %v", updated["upstreamAppId"])
	}
	if updated["upstream"] != "127.0.0.1:7070" {
		t.Fatalf("upstream 不符: %v", updated["upstream"])
	}

	// 未提供 upstreamAppId 字段的 PUT 不应清空
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"enabled": false}, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["upstream"] != "127.0.0.1:7070" {
		t.Fatalf("upstream 不应被改动: %v", out["data"])
	}
}

// TestSitesRequiresAuth 站点接口需认证。
func TestSitesRequiresAuth(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodGet, "/api/v1/sites", nil, "")
	expectEnvelope(t, resp, 401)
	resp = e.do(t, http.MethodGet, "/api/v1/websites/status", nil, "")
	expectEnvelope(t, resp, 401)
}

// TestWebsitesLogsFollow websites/logs follow=0 返回 text/plain。
func TestWebsitesLogsText(t *testing.T) {
	e := newEnv(t)
	resp := e.do(t, http.MethodGet, "/api/v1/websites/logs?tail=5&follow=0", nil, e.token)
	if resp.StatusCode != 200 {
		t.Fatalf("HTTP %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type 应为 text/plain: %s", ct)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if len(data) != 0 {
		t.Fatalf("无日志文件时应返回空: %q", data)
	}
}

// ---------- PHP-FPM ----------

// TestPHPFPMEndpoints php-fpm 状态/操作/日志端点(v0.16 多实例契约:
// status data 为数组;operate/logs 必填 version)。
func TestPHPFPMEndpoints(t *testing.T) {
	e := newEnv(t)

	// status:无运行环境,data 为空数组(非 null)
	resp := e.do(t, http.MethodGet, "/api/v1/websites/php-fpm/status", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	if items, ok := body["data"].([]any); !ok || len(items) != 0 {
		t.Fatalf("未安装时 data 应为空数组: %v", body["data"])
	}

	// operate 缺 version → 400(binding required)
	resp = e.do(t, http.MethodPost, "/api/v1/websites/php-fpm/operations", map[string]string{"operation": "start"}, e.token)
	expectEnvelope(t, resp, 400)
	// operate version 非法格式 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/websites/php-fpm/operations", map[string]string{"operation": "start", "version": "../etc"}, e.token)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "PHP 版本不合法: ../etc" {
		t.Fatalf("非法 version 错误信息不符: %v", out["message"])
	}
	// 未装版本 start → 400 固定文案
	resp = e.do(t, http.MethodPost, "/api/v1/websites/php-fpm/operations", map[string]string{"operation": "start", "version": "8.2"}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "PHP 8.2 未安装或未就绪" {
		t.Fatalf("未装启动错误信息不符: %v", out["message"])
	}
	// 非法操作 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/websites/php-fpm/operations", map[string]string{"operation": "explode", "version": "8.2"}, e.token)
	expectEnvelope(t, resp, 400)
	// stop 未运行 → 幂等 ok:true
	resp = e.do(t, http.MethodPost, "/api/v1/websites/php-fpm/operations", map[string]string{"operation": "stop", "version": "8.2"}, e.token)
	body = expectEnvelope(t, resp, 200)
	if body["data"].(map[string]any)["ok"] != true {
		t.Fatalf("stop 应返回 ok:true: %v", body["data"])
	}

	// logs 缺 version → 400;非法格式 → 400
	resp = e.do(t, http.MethodGet, "/api/v1/websites/php-fpm/logs?tail=5&follow=0", nil, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "必须指定 version" {
		t.Fatalf("缺 version 错误信息不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/websites/php-fpm/logs?version=8", nil, e.token)
	expectEnvelope(t, resp, 400)
	// 带合法 version:text/plain,无日志文件返回空
	resp = e.do(t, http.MethodGet, "/api/v1/websites/php-fpm/logs?tail=5&follow=0&version=8.2", nil, e.token)
	if resp.StatusCode != 200 {
		t.Fatalf("HTTP %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type 应为 text/plain: %s", ct)
	}
	logData, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if len(logData) != 0 {
		t.Fatalf("无日志文件时应返回空: %q", logData)
	}

	// 未认证 → 401
	resp = e.do(t, http.MethodGet, "/api/v1/websites/php-fpm/status", nil, "")
	expectEnvelope(t, resp, 401)
}

// TestPHPFPMStatusArrayWithRuntimes 注入两个 ready php 运行环境后:
// status 数组按 minor 升序,元素含 version/listenAddr/configPath(binaryPath 指向解析出的二进制)。
func TestPHPFPMStatusArrayWithRuntimes(t *testing.T) {
	e := newEnv(t)
	mk := func(version string, isDefault bool) {
		t.Helper()
		installPath := filepath.Join(e.panel.Cfg.DataDir, "runtimes", "php", version)
		binDir := filepath.Join(installPath, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(binDir, "php-fpm"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := e.panel.DB.Create(&model.Runtime{
			Name: "php", Version: version, Status: model.RuntimeStatusReady,
			InstallPath: installPath, BinPath: filepath.Join(binDir, "php"), IsDefault: isDefault,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	mk("8.4.8", true)
	mk("8.2.29", false)

	resp := e.do(t, http.MethodGet, "/api/v1/websites/php-fpm/status", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	items, _ := body["data"].([]any)
	if len(items) != 2 {
		t.Fatalf("应返回 2 个实例状态: %v", body["data"])
	}
	first, _ := items[0].(map[string]any)
	second, _ := items[1].(map[string]any)
	if first["version"] != "8.2" || second["version"] != "8.4" {
		t.Fatalf("minor 升序不符: %v %v", first, second)
	}
	if first["installed"] != true || first["running"] != false {
		t.Fatalf("已装未运行状态不符: %v", first)
	}
	if v, _ := first["listenAddr"].(string); !strings.HasPrefix(v, "unix/") || !strings.HasSuffix(v, filepath.Join("php-fpm", "8.2", "fpm.sock")) {
		t.Fatalf("listenAddr 应为 8.2 实例 socket: %v", first["listenAddr"])
	}
	if v, _ := first["configPath"].(string); !strings.HasSuffix(v, filepath.Join("php-fpm", "8.2", "php-fpm.conf")) {
		t.Fatalf("configPath 应为 8.2 实例 conf: %v", first["configPath"])
	}
	// 同 minor 双版本:is_default 优先(8.4 的 binaryPath 应指向 8.4.8)
	if v, _ := second["binaryPath"].(string); !strings.Contains(v, filepath.Join("8.4.8", "bin", "php-fpm")) {
		t.Fatalf("binaryPath 应指向默认版本二进制: %v", second["binaryPath"])
	}
}

// TestSitePHPVersionAPI 站点 phpVersion 契约:创建回填/显式指定、非法 400、
// PUT 修改、非 php 站点携带 400。
func TestSitePHPVersionAPI(t *testing.T) {
	e := newEnv(t)
	mk := func(version string, isDefault bool) {
		t.Helper()
		installPath := filepath.Join(e.panel.Cfg.DataDir, "runtimes", "php", version)
		binDir := filepath.Join(installPath, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(binDir, "php-fpm"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := e.panel.DB.Create(&model.Runtime{
			Name: "php", Version: version, Status: model.RuntimeStatusReady,
			InstallPath: installPath, BinPath: filepath.Join(binDir, "php"), IsDefault: isDefault,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	mk("8.4.8", true)
	mk("8.2.29", false)

	// 创建:显式 8.2 → 落库
	site := createSiteBody(t, e, map[string]any{
		"domains": []string{"v1.example.com"}, "type": "php",
		"httpsMode": "http", "phpVersion": "8.2",
	})
	if site["phpVersion"] != "8.2" {
		t.Fatalf("显式版本应落库: %v", site["phpVersion"])
	}
	// 创建:缺省 → 回填默认 minor
	site = createSiteBody(t, e, map[string]any{
		"domains": []string{"v2.example.com"}, "type": "php", "httpsMode": "http",
	})
	if site["phpVersion"] != "8.4" {
		t.Fatalf("缺省应回填默认 minor: %v", site["phpVersion"])
	}
	id := int(site["id"].(float64))
	// 创建:非法版本 → 400 固定文案
	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"v3.example.com"}, "type": "php", "httpsMode": "http", "phpVersion": "9.9",
	}, e.token)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "PHP 版本未安装: 9.9" {
		t.Fatalf("非法版本错误信息不符: %v", out["message"])
	}
	// 创建:非 php 类型携带 phpVersion → 400
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"v4.example.com"}, "type": "static", "httpsMode": "http", "phpVersion": "8.2",
	}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "仅 PHP 站点支持版本" {
		t.Fatalf("非 php 携带版本错误信息不符: %v", out["message"])
	}

	// PUT:切换版本
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"phpVersion": "8.2"}, e.token)
	body := expectEnvelope(t, resp, 200)
	if body["data"].(map[string]any)["phpVersion"] != "8.2" {
		t.Fatalf("PUT 切换版本未生效: %v", body["data"])
	}
	// PUT:非法版本 → 400;未传不修改
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"phpVersion": "9.9"}, e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"remark": "keep"}, e.token)
	body = expectEnvelope(t, resp, 200)
	if body["data"].(map[string]any)["phpVersion"] != "8.2" {
		t.Fatalf("未传 phpVersion 不应被修改: %v", body["data"])
	}

	// PUT:非 php 站点携带 → 400
	static := createSiteBody(t, e, map[string]any{
		"domains": []string{"v5.example.com"}, "type": "static", "httpsMode": "http",
	})
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", int(static["id"].(float64))), map[string]any{"phpVersion": "8.2"}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "仅 PHP 站点支持版本" {
		t.Fatalf("非 php PUT 版本错误信息不符: %v", out["message"])
	}

	// 等待异步拉起 goroutine 收尾(避免泄漏与 TempDir 清理竞态)
	e.panel.Websites.WaitPHPFPMEnsure()
	e.panel.PHPFPM.StopAll()
}

// TestSitesTypeAndRemark type/remark 契约:创建落库与响应、PUT type 不可变、php 拒绝、static 自动 root。
func TestSitesTypeAndRemark(t *testing.T) {
	e := newEnv(t)

	// POST 带 type/remark 落库:mode 由 type 推导,非 static 清空 root
	site := createSiteBody(t, e, map[string]any{
		"domains":   []string{"typed.example.com"},
		"type":      "node",
		"remark":    "Node 前端应用",
		"upstream":  "127.0.0.1:3000",
		"httpsMode": "auto",
		"root":      "/tmp/ignored",
	})
	id := int(site["id"].(float64))
	if site["type"] != "node" || site["mode"] != "proxy" || site["remark"] != "Node 前端应用" {
		t.Fatalf("type/mode/remark 不符: %v", site)
	}
	if site["root"] != "" {
		t.Fatalf("非 static 站点 root 应被清空: %v", site["root"])
	}

	// 列表与详情包含 type/remark
	resp := e.do(t, http.MethodGet, "/api/v1/sites", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	items, _ := body["data"].([]any)
	if len(items) != 1 {
		t.Fatalf("站点列表应只有 1 项: %v", body["data"])
	}
	item, _ := items[0].(map[string]any)
	if item["type"] != "node" || item["remark"] != "Node 前端应用" {
		t.Fatalf("列表项缺 type/remark: %v", item)
	}
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d", id), nil, e.token)
	body = expectEnvelope(t, resp, 200)
	if detail, _ := body["data"].(map[string]any); detail["type"] != "node" {
		t.Fatalf("详情缺 type: %v", detail)
	}

	// PUT 改 type → 400 站点类型不可修改
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"type": "go"}, e.token)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "站点类型不可修改" {
		t.Fatalf("错误信息不符: %v", out["message"])
	}
	// PUT 同 type(不修改)+ 改 remark → 200
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"type": "node", "remark": "改备注"}, e.token)
	body = expectEnvelope(t, resp, 200)
	if data := body["data"].(map[string]any); data["remark"] != "改备注" || data["type"] != "node" {
		t.Fatalf("更新 type/remark 不符: %v", data)
	}

	// POST php(未安装运行环境)→ 400 固定文案
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"php.example.com"}, "type": "php", "httpsMode": "auto",
	}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "PHP 运行环境未安装，请先在「运行环境」页安装 PHP" {
		t.Fatalf("php 错误信息不符: %v", out["message"])
	}

	// POST 非法 type → 400
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"ruby.example.com"}, "type": "ruby", "upstream": "127.0.0.1:1", "httpsMode": "auto",
	}, e.token)
	expectEnvelope(t, resp, 400)

	// POST remark 超长 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"long.example.com"}, "type": "proxy", "upstream": "127.0.0.1:1",
		"httpsMode": "auto", "remark": strings.Repeat("a", 256),
	}, e.token)
	expectEnvelope(t, resp, 400)

	// static 无 root → 自动取 <wwwrootBase>/<主域名> 并写占位 index.html
	resp = e.do(t, http.MethodGet, "/api/v1/sites/options", nil, e.token)
	body = expectEnvelope(t, resp, 200)
	base, _ := body["data"].(map[string]any)["wwwrootBase"].(string)
	if base == "" {
		t.Fatal("wwwrootBase 不应为空")
	}
	site = createSiteBody(t, e, map[string]any{
		"domains":   []string{"auto.example.com"},
		"type":      "static",
		"httpsMode": "http",
	})
	wantRoot := filepath.Join(base, "auto.example.com")
	if site["root"] != wantRoot || site["mode"] != "static" {
		t.Fatalf("static 自动 root 不符: %v", site)
	}
	if data, err := os.ReadFile(filepath.Join(wantRoot, "index.html")); err != nil {
		t.Fatalf("占位 index.html 应存在: %v", err)
	} else if !strings.Contains(string(data), "auto.example.com") {
		t.Fatalf("index.html 应包含域名:\n%s", data)
	}
}

// TestSitesOptionsWWWRoot GET /sites/options 返回 wwwrootBase;LITEPANEL_WWWROOT 覆盖生效。
func TestSitesOptionsWWWRoot(t *testing.T) {
	dir := t.TempDir()
	custom := filepath.Join(dir, "custom-www")
	t.Setenv("LITEPANEL_DATA_DIR", dir)
	t.Setenv("LITEPANEL_WWWROOT", custom)

	cfg := config.Load()
	if cfg.WWWRoot != custom {
		t.Fatalf("LITEPANEL_WWWROOT 覆盖未生效: %s", cfg.WWWRoot)
	}
	db, err := service.OpenDB(filepath.Join(dir, "litepanel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	panel := service.NewPanel(cfg, db)
	ts := httptest.NewServer(api.NewRouter(panel))
	t.Cleanup(ts.Close)
	e := &env{ts: ts}
	e.token = e.setupAdmin(t)

	// 未认证 → 401
	resp := e.do(t, http.MethodGet, "/api/v1/sites/options", nil, "")
	expectEnvelope(t, resp, 401)

	resp = e.do(t, http.MethodGet, "/api/v1/sites/options", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	if got, _ := body["data"].(map[string]any)["wwwrootBase"].(string); got != filepath.Join(custom, "admin") {
		t.Fatalf("wwwrootBase 应为 %s,实际 %s", filepath.Join(custom, "admin"), got)
	}

	// static 自动 root 落在覆盖后的 wwwrootBase 下
	site := createSiteBody(t, e, map[string]any{
		"domains":   []string{"opts.example.com"},
		"type":      "static",
		"httpsMode": "http",
	})
	if want := filepath.Join(custom, "admin", "opts.example.com"); site["root"] != want {
		t.Fatalf("自动 root 应为 %s,实际 %v", want, site["root"])
	}
}

// ---------- v0.8 站点配置面板 ----------

// TestSiteConfigPanelAPI 配置面板契约:PUT /sites/:id 新字段生效与校验 400、
// GET/PUT /sites/:id/config(rawMode 翻转与 reset)、GET /sites/rewrite-templates、审计 site.config。
func TestSiteConfigPanelAPI(t *testing.T) {
	e := newEnv(t)
	site := createSiteBody(t, e, map[string]any{
		"domains": []string{"panel.example.com"}, "type": "static", "httpsMode": "http",
	})
	id := int(site["id"].(float64))

	// 新建站点响应:数组型新字段恒非 null,hotlink/accessCtl 未设置为 null
	if v, ok := site["indexDocs"].([]any); !ok || len(v) != 0 {
		t.Fatalf("indexDocs 应为 []: %v", site["indexDocs"])
	}
	if v, ok := site["redirects"].([]any); !ok || len(v) != 0 {
		t.Fatalf("redirects 应为 []: %v", site["redirects"])
	}
	if v, ok := site["proxyRules"].([]any); !ok || len(v) != 0 {
		t.Fatalf("proxyRules 应为 []: %v", site["proxyRules"])
	}
	if site["hotlink"] != nil || site["accessCtl"] != nil {
		t.Fatalf("未设置时 hotlink/accessCtl 应为 null: %v %v", site["hotlink"], site["accessCtl"])
	}

	// PUT 新字段(仅提交本页字段的语义)
	resp := e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{
		"runDir": "public", "openBasedir": true,
		"indexDocs":   []string{"index.php", "index.html"},
		"rewriteName": "wordpress",
		"redirects": []map[string]any{
			{"id": 1, "type": "host", "from": "www.panel.example.com", "to": "https://panel.example.com", "code": 301, "enabled": true},
			{"id": 2, "type": "path", "from": "/old", "to": "/new", "code": 302, "enabled": true},
		},
		"proxyRules": []map[string]any{{"id": 1, "path": "/api/*", "target": "127.0.0.1:3000", "enabled": true}},
		"hotlink":    map[string]any{"enabled": true, "allowEmpty": false, "domains": []string{"panel.example.com"}, "exts": []string{"jpg", "png"}},
		"accessCtl":  map[string]any{"mode": "deny", "ips": []string{"10.0.0.0/8"}},
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	up := out["data"].(map[string]any)
	if up["runDir"] != "public" || up["openBasedir"] != true || up["rewriteName"] != "wordpress" {
		t.Fatalf("新字段未生效: %v", up)
	}
	hl := up["hotlink"].(map[string]any)
	if hl["enabled"] != true || hl["allowEmpty"] != false {
		t.Fatalf("hotlink 不符: %v", hl)
	}
	acl := up["accessCtl"].(map[string]any)
	if acl["mode"] != "deny" {
		t.Fatalf("accessCtl 不符: %v", acl)
	}

	// 未传字段不修改:仅 PUT remark,runDir 保持
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"remark": "keep"}, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["runDir"] != "public" {
		t.Fatalf("未传字段不应被修改: %v", out["data"])
	}

	// 校验失败 → 400 中文消息
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"runDir": "../etc"}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "运行目录不能包含 .." {
		t.Fatalf("runDir 校验消息不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"rewriteName": "nope"}, e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{
		"redirects": []map[string]any{{"type": "host", "from": "x.example.com", "to": "ftp://x", "code": 301, "enabled": true}},
	}, e.token)
	expectEnvelope(t, resp, 400)
	// 未认证 → 401
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d", id), map[string]any{"runDir": "pub"}, "")
	expectEnvelope(t, resp, 401)

	// GET config:文件已在创建/更新时落盘
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d/config", id), nil, e.token)
	out = expectEnvelope(t, resp, 200)
	conf := out["data"].(map[string]any)
	if conf["rawMode"] != false {
		t.Fatalf("rawMode 初始应为 false: %v", conf)
	}
	path, _ := conf["path"].(string)
	if !strings.HasSuffix(path, fmt.Sprintf("site-%d.conf", id)) {
		t.Fatalf("path 应指向站点 conf: %v", path)
	}
	content, _ := conf["content"].(string)
	if !strings.Contains(content, "root *") || !strings.Contains(content, "handle /api/* {") {
		t.Fatalf("config 内容应反映面板配置:\n%s", content)
	}

	// PUT config {content}:手改落盘 + rawMode=true
	handEdited := "# hand-edited\nhttp://panel.example.com {\n\trespond \"hi\" 200\n}\n"
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d/config", id), map[string]any{"content": handEdited}, e.token)
	out = expectEnvelope(t, resp, 200)
	saved := out["data"].(map[string]any)
	if saved["ok"] != true || saved["rawMode"] != true || saved["content"] != handEdited {
		t.Fatalf("config 手改返回不符: %v", saved)
	}
	// GET 确认 rawMode=true
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d/config", id), nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["rawMode"] != true {
		t.Fatalf("手改后 rawMode 应为 true: %v", out["data"])
	}

	// PUT config {reset:true}:重生成 + rawMode=false
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d/config", id), map[string]any{"reset": true}, e.token)
	out = expectEnvelope(t, resp, 200)
	saved = out["data"].(map[string]any)
	if saved["rawMode"] != false {
		t.Fatalf("reset 后 rawMode 应为 false: %v", saved)
	}
	if c, _ := saved["content"].(string); strings.Contains(c, "hand-edited") {
		t.Fatalf("reset 应重生成面板配置:\n%s", c)
	}
	// PUT config:content 与 reset 同时提供 → 400;都缺 → 400
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d/config", id), map[string]any{"content": "x", "reset": true}, e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/sites/%d/config", id), map[string]any{}, e.token)
	expectEnvelope(t, resp, 400)
	// 不存在的站点 → 404
	resp = e.do(t, http.MethodGet, "/api/v1/sites/9999/config", nil, e.token)
	expectEnvelope(t, resp, 404)
	resp = e.do(t, http.MethodPut, "/api/v1/sites/9999/config", map[string]any{"reset": true}, e.token)
	expectEnvelope(t, resp, 404)

	// 审计 site.config(detail=manual/reset)
	resp = e.do(t, http.MethodGet, "/api/v1/logs?action=site.config", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	items, _ := out["data"].(map[string]any)["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("应有 2 条 site.config 审计(manual+reset): %d", len(items))
	}
	details := map[string]bool{}
	for _, it := range items {
		details[it.(map[string]any)["detail"].(string)] = true
	}
	if !details["manual"] || !details["reset"] {
		t.Fatalf("审计 detail 应含 manual/reset: %v", details)
	}

	// rewrite-templates:认证即可,6 项,key 顺序与冻结内容
	resp = e.do(t, http.MethodGet, "/api/v1/sites/rewrite-templates", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	tpls, _ := out["data"].(map[string]any)["items"].([]any)
	if len(tpls) != 6 {
		t.Fatalf("模板应为 6 项: %d", len(tpls))
	}
	wantKeys := []string{"generic", "wordpress", "thinkphp", "laravel", "typecho", "discuz_x3"}
	for i, it := range tpls {
		tpl := it.(map[string]any)
		if tpl["key"] != wantKeys[i] {
			t.Fatalf("模板顺序不符: %d %v", i, tpl["key"])
		}
		if tpl["name"] == "" || tpl["description"] == "" || tpl["content"] == "" {
			t.Fatalf("模板字段缺失: %v", tpl)
		}
	}
	// 未认证 → 401
	resp = e.do(t, http.MethodGet, "/api/v1/sites/rewrite-templates", nil, "")
	expectEnvelope(t, resp, 401)
}
