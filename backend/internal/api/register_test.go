package api_test

import (
	"net/http"
	"testing"
)

// TestRegisterSwitch 注册开关:默认关闭时 status 不开放且接口拒绝;
// 管理员开启后可注册普通用户并自动登录;关闭后再次拒绝;普通用户无权改开关。
func TestRegisterSwitch(t *testing.T) {
	e := newEnv(t)

	// 默认关闭
	resp := e.do(t, http.MethodGet, "/api/v1/auth/status", nil, "")
	out := expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["allowRegister"] != false {
		t.Fatalf("默认应关闭注册: %v", out["data"])
	}
	resp = e.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "reguser1", "password": "passw0rd123",
	}, "")
	expectEnvelope(t, resp, 403)

	// 管理员开启
	resp = e.do(t, http.MethodPut, "/api/v1/settings/register", map[string]any{"allowRegister": true}, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["allowRegister"] != true {
		t.Fatalf("开启注册失败: %v", out["data"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/status", nil, "")
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["allowRegister"] != true {
		t.Fatalf("status 应显示开放注册: %v", out["data"])
	}
	// settings 持久化可见
	resp = e.do(t, http.MethodGet, "/api/v1/settings", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["allowRegister"] != true {
		t.Fatalf("settings 应含 allowRegister=true: %v", out["data"])
	}

	// 注册成功自动登录,角色为普通用户
	resp = e.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "reguser1", "password": "passw0rd123",
	}, "")
	out = expectEnvelope(t, resp, 200)
	token, _ := out["data"].(map[string]any)["token"].(string)
	if token == "" {
		t.Fatalf("注册应返回 token 自动登录: %v", out["data"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["role"] != "user" {
		t.Fatalf("注册用户应为普通用户: %v", out["data"])
	}

	// 重名/保留名/弱密码拒绝(与管理员建用户同规则)
	resp = e.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "reguser1", "password": "passw0rd123",
	}, "")
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "root", "password": "passw0rd123",
	}, "")
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "reguser2", "password": "short",
	}, "")
	expectEnvelope(t, resp, 400)

	// 普通用户无权改开关
	resp = e.do(t, http.MethodPut, "/api/v1/settings/register", map[string]any{"allowRegister": false}, token)
	expectEnvelope(t, resp, 403)

	// 管理员关闭后接口再次拒绝
	resp = e.do(t, http.MethodPut, "/api/v1/settings/register", map[string]any{"allowRegister": false}, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "reguser3", "password": "passw0rd123",
	}, "")
	expectEnvelope(t, resp, 403)
}
