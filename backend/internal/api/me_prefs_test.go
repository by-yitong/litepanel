package api_test

import (
	"net/http"
	"testing"

	"litepanel/internal/model"
)

// TestMePreferences GET/PUT /me/preferences:默认空数组、保存返回、authMe 增量 navPrefs。
func TestMePreferences(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "nav-user")

	// 默认(NULL):两个空数组
	resp := e.do(t, http.MethodGet, "/api/v1/me/preferences", nil, bToken)
	out := expectEnvelope(t, resp, 200)
	prefs := out["data"].(map[string]any)
	if arr, ok := prefs["order"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("默认 order 应为空数组: %v", prefs["order"])
	}
	if arr, ok := prefs["hidden"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("默认 hidden 应为空数组: %v", prefs["hidden"])
	}

	// authMe:navPrefs 为 null
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	me := out["data"].(map[string]any)
	if v, ok := me["navPrefs"]; !ok || v != nil {
		t.Fatalf("未设置时 authMe navPrefs 应为 null: %v", me["navPrefs"])
	}

	// PUT:缺省字段视为空数组 + 保存
	resp = e.do(t, http.MethodPut, "/api/v1/me/preferences", map[string]any{"order": model.NavMenuIDs}, bToken)
	out = expectEnvelope(t, resp, 200)
	prefs = out["data"].(map[string]any)
	if arr, ok := prefs["order"].([]any); !ok || len(arr) != len(model.NavMenuIDs) {
		t.Fatalf("保存后 order 应为全量 %d 项: %v", len(model.NavMenuIDs), prefs["order"])
	}
	if arr, ok := prefs["hidden"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("缺省 hidden 应视为空数组: %v", prefs["hidden"])
	}

	// GET 返回保存值
	resp = e.do(t, http.MethodGet, "/api/v1/me/preferences", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	prefs = out["data"].(map[string]any)
	if arr, ok := prefs["order"].([]any); !ok || len(arr) != len(model.NavMenuIDs) || arr[0] != "/" {
		t.Fatalf("GET 应返回保存的 order: %v", prefs)
	}

	// authMe:navPrefs 有值
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	nav := out["data"].(map[string]any)["navPrefs"].(map[string]any)
	if len(nav["order"].([]any)) != len(model.NavMenuIDs) {
		t.Fatalf("authMe navPrefs.order 不符: %v", nav)
	}

	// 自定义顺序 + 隐藏项(不含固定项)
	resp = e.do(t, http.MethodPut, "/api/v1/me/preferences", map[string]any{
		"order": []string{"/docker", "/", "/sites"}, "hidden": []string{"/store", "/logs"},
	}, bToken)
	out = expectEnvelope(t, resp, 200)
	prefs = out["data"].(map[string]any)
	order := prefs["order"].([]any)
	if order[0] != "/docker" || order[1] != "/" || order[2] != "/sites" {
		t.Fatalf("order 应保序: %v", order)
	}
	if len(prefs["hidden"].([]any)) != 2 {
		t.Fatalf("hidden 应为 2 项: %v", prefs["hidden"])
	}

	// 400:白名单之外
	resp = e.do(t, http.MethodPut, "/api/v1/me/preferences", map[string]any{"order": []string{"/hack"}}, bToken)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPut, "/api/v1/me/preferences", map[string]any{"hidden": []string{"/store", "/xxx"}}, bToken)
	expectEnvelope(t, resp, 400)

	// 400:hidden 含 "/" 或 "/settings"
	for _, fixed := range []string{"/", "/settings"} {
		resp = e.do(t, http.MethodPut, "/api/v1/me/preferences", map[string]any{"hidden": []string{fixed}}, bToken)
		out = expectEnvelope(t, resp, 400)
		if out["message"] != "该项固定显示,不可隐藏" {
			t.Fatalf("固定项文案不符: %v", out["message"])
		}
	}

	// 审计:me.preferences
	resp = e.do(t, http.MethodGet, "/api/v1/logs?action=me.preferences", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["total"] != float64(2) { // 上面成功的 PUT 共 2 次
		t.Fatalf("me.preferences 审计应为 2 条: %v", out["data"])
	}

	// 未认证 → 401
	resp = e.do(t, http.MethodGet, "/api/v1/me/preferences", nil, "")
	expectEnvelope(t, resp, 401)
}

// TestDockerRoutesAdminOnly Docker 扩展全部 admin-only:普通用户 403;未装 Docker 时列表为空集合。
func TestDockerRoutesAdminOnly(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "nav-guest")

	// 普通用户 → 403 需要管理员权限
	adminOnly := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/docker/images"},
		{http.MethodDelete, "/api/v1/docker/images/nginx"},
		{http.MethodPost, "/api/v1/docker/images/pull"},
		{http.MethodGet, "/api/v1/docker/networks"},
		{http.MethodPost, "/api/v1/docker/networks"},
		{http.MethodDelete, "/api/v1/docker/networks/web"},
		{http.MethodGet, "/api/v1/docker/volumes"},
		{http.MethodPost, "/api/v1/docker/volumes"},
		{http.MethodDelete, "/api/v1/docker/volumes/data"},
		{http.MethodGet, "/api/v1/docker/compose/projects"},
		{http.MethodGet, "/api/v1/docker/compose/blog"},
		{http.MethodPost, "/api/v1/docker/compose"},
		{http.MethodPut, "/api/v1/docker/compose/blog"},
		{http.MethodPost, "/api/v1/docker/compose/blog/operations"},
		{http.MethodDelete, "/api/v1/docker/compose/blog"},
		{http.MethodGet, "/api/v1/docker/registries"},
		{http.MethodPost, "/api/v1/docker/registries"},
		{http.MethodDelete, "/api/v1/docker/registries/1"},
		{http.MethodGet, "/api/v1/docker/info"},
	}
	for _, tc := range adminOnly {
		resp := e.do(t, tc.method, tc.path, map[string]string{}, bToken)
		out := expectEnvelope(t, resp, 403)
		if out["message"] != "需要管理员权限" {
			t.Fatalf("%s %s 应 403: %v", tc.method, tc.path, out["message"])
		}
	}

	// 未装 Docker:列表空集合 / info 仅 installed=false
	checks := []struct {
		path string
		key  string
	}{
		{"/api/v1/docker/images", "images"},
		{"/api/v1/docker/networks", ""},
		{"/api/v1/docker/volumes", ""},
		{"/api/v1/docker/compose/projects", "projects"},
		{"/api/v1/docker/registries", ""},
	}
	// 先探测宿主机是否装有 Docker:装有时镜像/默认网络天然非空,写接口也不会 400「未安装 Docker」,
	// 此时只校验结构;未装 Docker 才维持原空集合/400 断言(测试环境无关化)
	resp := e.do(t, http.MethodGet, "/api/v1/docker/info", nil, e.token)
	out := expectEnvelope(t, resp, 200)
	info := out["data"].(map[string]any)
	dockerInstalled := info["installed"] == true

	for _, tc := range checks {
		resp := e.do(t, http.MethodGet, tc.path, nil, e.token)
		out := expectEnvelope(t, resp, 200)
		data := out["data"]
		if tc.key != "" {
			arr, ok := data.(map[string]any)[tc.key].([]any)
			if !ok {
				t.Fatalf("%s 应为含 %s 数组的对象: %v", tc.path, tc.key, data)
			}
			if !dockerInstalled && len(arr) != 0 {
				t.Fatalf("%s 应为空集合: %v", tc.path, data)
			}
			continue
		}
		arr, ok := data.([]any)
		if !ok {
			t.Fatalf("%s 应为数组: %v", tc.path, data)
		}
		if !dockerInstalled && len(arr) != 0 {
			t.Fatalf("%s 应为空数组: %v", tc.path, data)
		}
	}

	if !dockerInstalled {
		if info["installed"] != false || info["mirrors"] == nil {
			t.Fatalf("未装 Docker 的 info 不符: %v", info)
		}
		// 未装 Docker:写接口 400 未安装 Docker
		resp = e.do(t, http.MethodPost, "/api/v1/docker/networks", map[string]string{"name": "web"}, e.token)
		out = expectEnvelope(t, resp, 400)
		if out["message"] != "未安装 Docker" {
			t.Fatalf("写接口应 400 未安装 Docker: %v", out["message"])
		}
	}
}
