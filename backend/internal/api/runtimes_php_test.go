package api_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// TestRuntimePHPEndpoints PHP 管理端点:权限门控、404/400 通用校验、
// GET ini 缺失文件形状、PUT sections 校验与落盘。
func TestRuntimePHPEndpoints(t *testing.T) {
	e := newEnv(t)

	installPath := filepath.Join(e.panel.Cfg.DataDir, "runtimes", "php", "8.4.8")
	rt := model.Runtime{
		Name: "php", Version: "8.4.8", Status: model.RuntimeStatusReady,
		InstallPath: installPath, BinPath: filepath.Join(installPath, "bin", "php"), IsDefault: true,
	}
	if err := e.panel.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	node := model.Runtime{
		Name: "node", Version: "22.11.0", Status: model.RuntimeStatusReady,
		InstallPath: "/tmp/litepanel-node-test", BinPath: "/tmp/litepanel-node-test/bin/node",
	}
	if err := e.panel.DB.Create(&node).Error; err != nil {
		t.Fatal(err)
	}

	// 普通用户 → 403
	userToken, _ := createUserViaAPI(t, e, "alice")
	resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/runtimes/%d/php/modules", rt.ID), nil, userToken)
	expectEnvelope(t, resp, 403)

	// 未知 id → 404
	resp = e.do(t, http.MethodGet, "/api/v1/runtimes/9999/php/ini", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 非 php 运行环境 → 400
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/runtimes/%d/php/info", node.ID), nil, e.token)
	expectEnvelope(t, resp, 400)

	// GET ini:文件缺失 → exists=false、raw 空、disableFunctions=[]
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/runtimes/%d/php/ini", rt.ID), nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	if data["exists"] != false || data["raw"] != "" {
		t.Fatalf("缺失文件形状不符: %v", data)
	}
	sections := data["sections"].(map[string]any)
	for _, key := range []string{"upload", "timeout", "performance", "session", "disableFunctions"} {
		if _, ok := sections[key]; !ok {
			t.Fatalf("sections 缺少子对象 %s: %v", key, sections)
		}
	}
	if df := sections["disableFunctions"].([]any); len(df) != 0 {
		t.Fatalf("disableFunctions 应为 []: %v", df)
	}

	// PUT ini/sections:非法值 → 400 带字段名,不落盘
	iniPath := filepath.Join(installPath, "etc", "php.ini")
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/runtimes/%d/php/ini/sections", rt.ID),
		map[string]any{"upload": map[string]any{"uploadMaxFilesize": "12MB"}}, e.token)
	body = expectEnvelope(t, resp, 400)
	if msg, _ := body["message"].(string); !strings.Contains(msg, "uploadMaxFilesize") {
		t.Fatalf("400 应带字段名: %v", body)
	}
	if _, err := os.Stat(iniPath); !os.IsNotExist(err) {
		t.Fatalf("校验失败不应创建 ini: %v", err)
	}

	// PUT ini/sections:合法 → 200,ini 落盘
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/runtimes/%d/php/ini/sections", rt.ID),
		map[string]any{"upload": map[string]any{"uploadMaxFilesize": "128M"}}, e.token)
	body = expectEnvelope(t, resp, 200)
	data = body["data"].(map[string]any)
	if data["restarted"] != false || data["iniPath"] != iniPath {
		t.Fatalf("PUT 响应不符: %v", data)
	}
	content, err := os.ReadFile(iniPath)
	if err != nil || !strings.Contains(string(content), "upload_max_filesize = 128M") {
		t.Fatalf("ini 应落盘: %q err=%v", content, err)
	}

	// GET fpm-config:缺失时按引导模板落盘(v0.16:path 为该 runtime minor 实例的 conf)
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/runtimes/%d/php/fpm-config", rt.ID), nil, e.token)
	body = expectEnvelope(t, resp, 200)
	data = body["data"].(map[string]any)
	raw, _ := data["raw"].(string)
	if !strings.Contains(raw, "slowlog =") || !strings.Contains(raw, "request_slowlog_timeout = 3") {
		t.Fatalf("fpm-config 引导模板应含慢日志配置: %q", raw)
	}
	if path, _ := data["path"].(string); !strings.HasSuffix(path, filepath.Join("php-fpm", "8.4", "php-fpm.conf")) {
		t.Fatalf("fpm-config path 应为 8.4 实例 conf: %v", data["path"])
	}
}
