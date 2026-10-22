package api_test

// v0.16 系统摘要(契约:docs/api/system-summary.md)。
// 覆盖:未登录 401;普通用户(非 admin)登录后 200 且字段齐全
// (panelVersion 恒为 config.Version;hostname 在测试环境可能为空,仅断言 key 存在)。

import (
	"net/http"
	"testing"

	"litepanel/internal/config"
)

func TestSystemSummary(t *testing.T) {
	e := newEnv(t)

	// 未登录 → 401
	resp := e.do(t, http.MethodGet, "/api/v1/system/summary", nil, "")
	expectEnvelope(t, resp, 401)

	// 普通用户(非 admin)→ 200 且字段齐全
	bToken, _ := createUserViaAPI(t, e, "summary-user")
	resp = e.do(t, http.MethodGet, "/api/v1/system/summary", nil, bToken)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	for _, key := range []string{"hostname", "os", "platform", "platformVersion", "kernel", "arch", "ip", "bootTime", "uptime"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("summary 缺少字段 %s: %v", key, data)
		}
	}
	if data["panelVersion"] != config.Version {
		t.Fatalf("panelVersion 应为 %s: %v", config.Version, data["panelVersion"])
	}
	if data["arch"] == "" {
		t.Fatalf("arch 应为 runtime.GOARCH 非空: %v", data)
	}

	// admin 同样 200
	resp = e.do(t, http.MethodGet, "/api/v1/system/summary", nil, e.token)
	expectEnvelope(t, resp, 200)
}
