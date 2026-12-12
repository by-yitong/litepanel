package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"litepanel/internal/model"
)

// ---------- v0.17 目录动态化与管理 ----------

func adminAppBody(appKey string) map[string]any {
	return map[string]any{
		"appKey":      appKey,
		"name":        "Uptime Flare",
		"category":    "运维监控",
		"description": "监控",
		"logo":        "/api/v1/store/assets/uptime-flare.png",
		"readme":      "说明文本",
		"versions": []map[string]any{{
			"version": "1.0",
			"image":   "example/uptime-flare:1.0",
			"ports":   []map[string]any{{"host": 13002, "container": 3002, "protocol": "tcp"}},
			"env":     []map[string]any{{"name": "TOKEN", "label": "令牌", "required": true, "generate": true}},
			"volumes": []map[string]any{{"host": "{{dataDir}}/apps/data/uptime-flare", "container": "/data"}},
			"command": "",
		}},
	}
}

// expectCreated 断言 HTTP 201 且 envelope code=0。
func expectCreated(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("HTTP 状态不符: got %d want 201, body: %s", resp.StatusCode, data)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("响应不是合法 JSON: %s", data)
	}
	if code, _ := out["code"].(float64); code != 0 {
		t.Fatalf("envelope code 应为 0: %s", data)
	}
	return out
}

func TestStoreUserListFields(t *testing.T) {
	e := newEnv(t)

	// 列表:19 个 builtin,每个条目含 logo/readme/source 新字段
	resp := e.do(t, http.MethodGet, "/api/v1/store/apps", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	items, ok := body["data"].([]any)
	if !ok {
		t.Fatalf("data 应为数组: %v", body["data"])
	}
	if len(items) < 19 {
		t.Fatalf("目录列表应至少 19 个 builtin 条目: %d", len(items))
	}
	builtin := 0
	for _, it := range items {
		item, _ := it.(map[string]any)
		for _, key := range []string{"id", "name", "category", "description", "versions", "installed", "logo", "readme", "source", "website", "github", "document", "minConfig"} {
			if _, ok := item[key]; !ok {
				t.Fatalf("列表条目缺少字段 %s: %v", key, item)
			}
		}
		if item["source"] == "builtin" {
			builtin++
			// 19 个内置应用的真实元数据均非空
			for _, key := range []string{"logo", "website", "github", "document", "minConfig"} {
				if v, _ := item[key].(string); v == "" {
					t.Fatalf("builtin 条目 %v 的 %s 不应为空", item["id"], key)
				}
			}
		}
	}
	if builtin < 19 {
		t.Fatalf("builtin 条目不足 19 个: %d", builtin)
	}

	// 详情:versions 仍为 map 形态,且含新字段
	resp = e.do(t, http.MethodGet, "/api/v1/store/apps/gitea", nil, e.token)
	body = expectEnvelope(t, resp, 200)
	def, _ := body["data"].(map[string]any)
	for _, key := range []string{"id", "name", "category", "description", "versions", "logo", "readme", "source", "website", "github", "document", "minConfig"} {
		if _, ok := def[key]; !ok {
			t.Fatalf("详情缺少字段 %s: %v", key, def)
		}
	}
	if v, _ := def["website"].(string); v == "" {
		t.Fatalf("gitea 详情 website 不应为空: %v", def)
	}
	if _, ok := def["versions"].(map[string]any); !ok {
		t.Fatalf("详情 versions 应为对象: %v", def["versions"])
	}
}

func TestStoreAdminCRUDAPI(t *testing.T) {
	e := newEnv(t)

	// 普通用户 → 403
	bToken, _ := createUserViaAPI(t, e, "bob")
	resp := e.do(t, http.MethodGet, "/api/v1/admin/store/apps", nil, bToken)
	expectEnvelope(t, resp, 403)

	// admin 全量列表:含 versions 明细,字段同用户侧详情
	resp = e.do(t, http.MethodGet, "/api/v1/admin/store/apps", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	items, _ := body["data"].([]any)
	if len(items) < 19 {
		t.Fatalf("admin 列表应至少 19 个条目: %d", len(items))
	}
	first, _ := items[0].(map[string]any)
	if _, ok := first["versions"].(map[string]any); !ok {
		t.Fatalf("admin 列表条目 versions 应为对象: %v", first)
	}

	// 创建 → 201
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/apps", adminAppBody("uptime-flare"), e.token)
	out := expectCreated(t, resp)
	def, _ := out["data"].(map[string]any)
	if def["source"] != "manual" || def["id"] != "uptime-flare" {
		t.Fatalf("创建结果不符合预期: %v", def)
	}

	// appKey 重复 → 409
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/apps", adminAppBody("uptime-flare"), e.token)
	expectEnvelope(t, resp, 409)

	// appKey 格式非法 → 400
	for _, bad := range []string{"Bad_Key", "UPPER", "带中文"} {
		resp = e.do(t, http.MethodPost, "/api/v1/admin/store/apps", adminAppBody(bad), e.token)
		expectEnvelope(t, resp, 400)
	}
	// 镜像缺失 → 400
	bad := adminAppBody("no-image")
	bad["versions"] = []map[string]any{{"version": "1.0", "image": ""}}
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/apps", bad, e.token)
	expectEnvelope(t, resp, 400)
	// 端口越界 → 400
	bad = adminAppBody("bad-port")
	bad["versions"] = []map[string]any{{"version": "1.0", "image": "x:1", "ports": []map[string]any{{"host": 70000, "container": 80}}}}
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/apps", bad, e.token)
	expectEnvelope(t, resp, 400)

	// 更新不存在 → 404
	resp = e.do(t, http.MethodPut, "/api/v1/admin/store/apps/not-exist", adminAppBody(""), e.token)
	expectEnvelope(t, resp, 404)

	// 更新 builtin:gitea 换版本,Source 保留 builtin
	update := adminAppBody("")
	delete(update, "appKey")
	update["name"] = "Gitea"
	update["versions"] = []map[string]any{{
		"version": "2.0", "image": "gitea/gitea:2",
		"ports": []map[string]any{{"host": 13080, "container": 3000, "protocol": "tcp"}},
	}}
	resp = e.do(t, http.MethodPut, "/api/v1/admin/store/apps/gitea", update, e.token)
	body = expectEnvelope(t, resp, 200)
	def, _ = body["data"].(map[string]any)
	if def["source"] != "builtin" {
		t.Fatalf("builtin 编辑后 Source 应保留: %v", def)
	}
	versions, _ := def["versions"].(map[string]any)
	if len(versions) != 1 || versions["2.0"] == nil {
		t.Fatalf("versions 应整体替换为 2.0: %v", versions)
	}

	// 删除:存在已安装实例 → 409
	if err := e.panel.DB.Create(&model.App{Name: "uf-1", Mode: model.AppModeDocker, Status: model.AppStatusStopped, StoreKey: "uptime-flare@1.0"}).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodDelete, "/api/v1/admin/store/apps/uptime-flare", nil, e.token)
	expectEnvelope(t, resp, 409)

	// 删除不存在 → 404
	resp = e.do(t, http.MethodDelete, "/api/v1/admin/store/apps/not-exist", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 清掉实例后删除成功,用户侧不再可见
	e.panel.DB.Where("store_key = ?", "uptime-flare@1.0").Delete(&model.App{})
	resp = e.do(t, http.MethodDelete, "/api/v1/admin/store/apps/uptime-flare", nil, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodGet, "/api/v1/store/apps/uptime-flare", nil, e.token)
	expectEnvelope(t, resp, 404)
}

func TestStoreAssetsAPI(t *testing.T) {
	e := newEnv(t)

	// 目录不存在 → 404
	resp := e.do(t, http.MethodGet, "/api/v1/store/assets/gitea.png", nil, "")
	expectEnvelope(t, resp, 404)

	// 放入文件后公开可取(无需登录,<img> 直接引用)
	dir := filepath.Join(e.panel.Cfg.DataDir, "store", "assets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("fake png bytes")
	if err := os.WriteFile(filepath.Join(dir, "gitea.png"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodGet, "/api/v1/store/assets/gitea.png", nil, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("资源应可公开读取,实际 %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type 应为 image/png: %s", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != string(content) {
		t.Fatalf("资源内容不符: %q", body)
	}

	// 后缀白名单:.txt 与可执行后缀 → 404
	for _, name := range []string{"notes.txt", "evil.sh", "noext"} {
		resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/store/assets/%s", name), nil, "")
		expectEnvelope(t, resp, 404)
	}

	// 穿越形:编码 %2F 解码后含路径分隔符 → 404
	resp = e.do(t, http.MethodGet, "/api/v1/store/assets/%2e%2e%2fgitea.png", nil, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("穿越形文件名应 404,实际 %d", resp.StatusCode)
	}
	resp.Body.Close()
}
