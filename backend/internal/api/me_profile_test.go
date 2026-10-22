package api_test

// v0.14 个人头像(契约:docs/api/me-profile.md)。
// 覆盖:未登录 401、合法键 200(data 四字段)+ /auth/me 持久化、
// 非法键 400 且库中 avatar 不变、空串 = 清除、缺 avatar 字段 400、审计 me.profile。
//
// 「未传字段」选定语义:PUT /me/profile 缺 avatar 键(或显式 null)→ 400「缺少 avatar 字段」;
// 显式传 "" 是合法的清除操作。

import (
	"net/http"
	"testing"

	"litepanel/internal/model"
)

// userAvatarByUsername 直查用户表 avatar 字段,用于持久化断言。
func userAvatarByUsername(t *testing.T, e *env, username string) string {
	t.Helper()
	var user model.User
	if err := e.panel.DB.Where("username = ?", username).First(&user).Error; err != nil {
		t.Fatalf("查询用户 %s 失败: %v", username, err)
	}
	return user.Avatar
}

func TestMeProfile(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "avatar-user")

	// 未登录 → 401
	resp := e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": "a01"}, "")
	expectEnvelope(t, resp, 401)

	// 未设置时 /auth/me avatar 为空串
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bToken)
	out := expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != "" {
		t.Fatalf("未设置时 authMe avatar 应为空串: %v", got)
	}

	// 合法键 a03 → 200,data 恰为 id/username/role/avatar 四字段(不含 navPrefs)
	resp = e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": "a03"}, bToken)
	out = expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	if data["username"] != "avatar-user" || data["role"] != "user" || data["avatar"] != "a03" {
		t.Fatalf("PUT 响应 data 不符: %v", data)
	}
	if _, ok := data["id"].(float64); !ok {
		t.Fatalf("PUT 响应 data 应含数值 id: %v", data)
	}
	if len(data) != 4 {
		t.Fatalf("PUT 响应 data 应恰为 4 字段(不含 navPrefs): %v", data)
	}

	// 持久化:/auth/me 返回该键;白名单边界键 a12 也可设置
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != "a03" {
		t.Fatalf("authMe avatar 应为 a03: %v", out["data"])
	}
	resp = e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": "a12"}, bToken)
	out = expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != "a12" {
		t.Fatalf("白名单上界 a12 应可设置: %v", out["data"])
	}

	// 非法键 → 400,且用户表 avatar 保持 a12 不变
	for _, bad := range []string{"a99", "a13", "b01", "A03", "a3"} {
		resp = e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": bad}, bToken)
		out = expectEnvelope(t, resp, 400)
		if out["message"] != "未知的头像键: "+bad {
			t.Fatalf("非法键 %s 文案不符: %v", bad, out["message"])
		}
	}
	if got := userAvatarByUsername(t, e, "avatar-user"); got != "a12" {
		t.Fatalf("非法键不应改动库中 avatar,实际: %q", got)
	}

	// 空串 = 清除(合法)→ 200 且 avatar 清空,/auth/me 返回 ""
	resp = e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": ""}, bToken)
	out = expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != "" {
		t.Fatalf("空串清除后 PUT 响应 avatar 应为空串: %v", got)
	}
	if got := userAvatarByUsername(t, e, "avatar-user"); got != "" {
		t.Fatalf("空串清除后库中 avatar 应为空串: %q", got)
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != "" {
		t.Fatalf("空串清除后 authMe avatar 应为空串: %v", got)
	}

	// 缺 avatar 字段(及显式 null)→ 400「缺少 avatar 字段」(选定语义)
	for _, body := range []map[string]any{{}, {"other": "x"}, {"avatar": nil}} {
		resp = e.do(t, http.MethodPut, "/api/v1/me/profile", body, bToken)
		out = expectEnvelope(t, resp, 400)
		if out["message"] != "缺少 avatar 字段" {
			t.Fatalf("缺字段应 400「缺少 avatar 字段」,实际: %v", out["message"])
		}
	}
	if got := userAvatarByUsername(t, e, "avatar-user"); got != "" {
		t.Fatalf("缺字段请求不应改动库中 avatar: %q", got)
	}

	// 审计 me.profile:成功的 PUT 共 3 次(a03、a12、空串),targetType=user 且 targetName=用户名
	resp = e.do(t, http.MethodGet, "/api/v1/logs?action=me.profile", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	logs := out["data"].(map[string]any)
	if logs["total"] != float64(3) {
		t.Fatalf("me.profile 审计应为 3 条: %v", logs)
	}
	item := logs["items"].([]any)[0].(map[string]any)
	if item["action"] != "me.profile" || item["targetType"] != "user" || item["targetName"] != "avatar-user" || item["targetId"] == nil {
		t.Fatalf("审计条目不符: %v", item)
	}
}
