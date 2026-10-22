package api_test

// v0.13 会话化认证 + 扫码协议(契约:docs/api/auth.md)。
// 覆盖:会话签发→认证→吊销 401、登出、LastSeenAt 节流、app-ticket 一次性、
// qr-login 全状态机(消费后 expired、非 waiting 确认 400)、改密吊销其他会话、
// admin 列表/吊销权限(普通用户 403)、删除用户清理会话。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"litepanel/internal/model"
)

// sessionCreds 签发类响应中的凭据(token + sessionId)。
type sessionCreds struct {
	Token     string
	SessionID string
}

// loginCreds 登录并返回凭据。
func loginCreds(t *testing.T, e *env, username, password string) sessionCreds {
	t.Helper()
	resp := e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": username, "password": password}, "")
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	return sessionCreds{Token: data["token"].(string), SessionID: data["sessionId"].(string)}
}

// listSessions GET /auth/sessions(admin 列表同构,多 username 字段)。
func listSessions(t *testing.T, e *env, token, path string) []sessionEntry {
	t.Helper()
	resp := e.do(t, http.MethodGet, path, nil, token)
	out := expectEnvelope(t, resp, 200)
	raw, err := json.Marshal(out["data"])
	if err != nil {
		t.Fatal(err)
	}
	var items []sessionEntry
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatalf("会话列表解析失败: %v", err)
	}
	return items
}

// sessionEntry 会话列表条目(username 仅 admin 列表非空)。
type sessionEntry struct {
	ID         string `json:"id"`
	DeviceType string `json:"deviceType"`
	DeviceName string `json:"deviceName"`
	Username   string `json:"username"`
	Current    bool   `json:"current"`
}

// currentOf 取 current=true 的条目(应恰有一个)。
func currentOf(t *testing.T, items []sessionEntry) sessionEntry {
	t.Helper()
	var found *sessionEntry
	for i := range items {
		if items[i].Current {
			if found != nil {
				t.Fatalf("current 会话应恰有一个: %+v", items)
			}
			found = &items[i]
		}
	}
	if found == nil {
		t.Fatalf("列表缺少 current 标记: %+v", items)
	}
	return *found
}

// TestSessionIssueAuthAndRevoke 会话签发 → 认证通过 → 吊销后 401 固定文案;审计含 auth.login。
func TestSessionIssueAuthAndRevoke(t *testing.T) {
	e := newEnv(t)
	creds := loginCreds(t, e, "admin", "passw0rd123")
	if l := len(creds.SessionID); l != 64 {
		t.Fatalf("sessionId 应为 64 字符 hex,实际 %d", l)
	}

	// 认证通过
	resp := e.do(t, http.MethodGet, "/api/v1/auth/me", nil, creds.Token)
	expectEnvelope(t, resp, 200)

	// 设备列表:setup 会话 + 本次登录会话,恰好一个 current(web/网页端)
	items := listSessions(t, e, creds.Token, "/api/v1/auth/sessions")
	if len(items) != 2 {
		t.Fatalf("应有 2 个会话(setup + login),实际 %d: %+v", len(items), items)
	}
	cur := currentOf(t, items)
	if cur.ID != creds.SessionID || cur.DeviceType != "web" || cur.DeviceName != "网页端" || cur.Username != "" {
		t.Fatalf("current 会话不符: %+v", cur)
	}

	// 审计 auth.login 已落库(失败不阻断,此处应存在)
	resp = e.do(t, http.MethodGet, "/api/v1/logs?action=auth.login", nil, e.token)
	out := expectEnvelope(t, resp, 200)
	if total := out["data"].(map[string]any)["total"]; total.(float64) < 1 {
		t.Fatalf("应存在 auth.login 审计: %v", out["data"])
	}

	// 吊销当前会话(合法)→ 原令牌 401 固定文案;setup 会话不受影响
	resp = e.do(t, http.MethodDelete, "/api/v1/auth/sessions/"+creds.SessionID, nil, creds.Token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["ok"] != true {
		t.Fatalf("吊销应返回 ok:true: %v", out["data"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, creds.Token)
	out = expectEnvelope(t, resp, 401)
	if out["message"] != "登录已失效,请重新登录" {
		t.Fatalf("吊销后应 401「登录已失效,请重新登录」,实际: %v", out["message"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, e.token)
	expectEnvelope(t, resp, 200)

	// 吊销不存在/已吊销会话 → 404
	resp = e.do(t, http.MethodDelete, "/api/v1/auth/sessions/deadbeef", nil, e.token)
	expectEnvelope(t, resp, 404)
}

// TestLogoutRevokesSession 登出吊销当前会话,其他会话保留。
func TestLogoutRevokesSession(t *testing.T) {
	e := newEnv(t)
	creds := loginCreds(t, e, "admin", "passw0rd123")

	resp := e.do(t, http.MethodPost, "/api/v1/auth/logout", nil, creds.Token)
	out := expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["ok"] != true {
		t.Fatalf("登出应返回 ok:true: %v", out["data"])
	}

	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, creds.Token)
	out = expectEnvelope(t, resp, 401)
	if out["message"] != "登录已失效,请重新登录" {
		t.Fatalf("登出后原令牌应 401: %v", out["message"])
	}
	// setup 会话仍在
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, e.token)
	expectEnvelope(t, resp, 200)
	if items := listSessions(t, e, e.token, "/api/v1/auth/sessions"); len(items) != 1 {
		t.Fatalf("登出后应只剩 setup 会话: %+v", items)
	}
}

// TestLastSeenAtThrottle LastSeenAt 节流:>60s 才更新,窗口内重复请求不写库。
func TestLastSeenAtThrottle(t *testing.T) {
	e := newEnv(t)
	creds := loginCreds(t, e, "admin", "passw0rd123")

	// 把 LastSeenAt 拨回 2 分钟前,一次请求应触发更新
	if err := e.panel.DB.Model(&model.AuthSession{}).
		Where("id = ?", creds.SessionID).
		Update("last_seen_at", time.Now().Add(-2*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	resp := e.do(t, http.MethodGet, "/api/v1/auth/me", nil, creds.Token)
	expectEnvelope(t, resp, 200)
	var first model.AuthSession
	if err := e.panel.DB.Where("id = ?", creds.SessionID).First(&first).Error; err != nil {
		t.Fatal(err)
	}
	if time.Since(first.LastSeenAt) > time.Minute {
		t.Fatalf("超过节流窗口后应已更新 LastSeenAt: %v", first.LastSeenAt)
	}

	// 节流窗口内再次请求:LastSeenAt 保持不变(未写库)
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, creds.Token)
	expectEnvelope(t, resp, 200)
	var second model.AuthSession
	if err := e.panel.DB.Where("id = ?", creds.SessionID).First(&second).Error; err != nil {
		t.Fatal(err)
	}
	if !first.LastSeenAt.Equal(second.LastSeenAt) {
		t.Fatalf("节流窗口内 LastSeenAt 不应更新: %v → %v", first.LastSeenAt, second.LastSeenAt)
	}
}

// TestAppTicketBindOneTime app-ticket 签发 → app-bind 建会话;ticket 一次性,重放/伪造 400。
// TestAppTicketBindTwoPhase 两段式绑定全流程(API 层):ticket → app-bind 挂起(无令牌,
// ticket 即消费)→ pending 列表 → 批准 → 轮询 approved(载荷立即消费)→ 会话可用。
func TestAppTicketBindTwoPhase(t *testing.T) {
	e := newEnv(t)

	resp := e.do(t, http.MethodPost, "/api/v1/auth/app-ticket", nil, e.token)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	ticket, _ := data["ticket"].(string)
	if l := len(ticket); l != 32 {
		t.Fatalf("ticket 应为 32 hex 字符,实际 %d", l)
	}
	expiresAt, err := time.Parse(time.RFC3339, data["expiresAt"].(string))
	if err != nil {
		t.Fatalf("expiresAt 应为 RFC3339: %v", err)
	}
	if d := time.Until(expiresAt); d <= 0 || d > 6*time.Minute {
		t.Fatalf("expiresAt 应在 5 分钟左右: %v", d)
	}

	// App 扫码发起绑定(公开):挂起,不返回令牌
	resp = e.do(t, http.MethodPost, "/api/v1/auth/app-bind", map[string]string{"ticket": ticket, "deviceName": "Pixel 8"}, "")
	out = expectEnvelope(t, resp, 200)
	bind := out["data"].(map[string]any)
	bindID, _ := bind["bindId"].(string)
	if l := len(bindID); l != 32 {
		t.Fatalf("bindId 应为 32 hex 字符,实际 %d", l)
	}
	if bind["status"] != "pending" {
		t.Fatalf("app-bind 应返回 pending,实际: %v", bind)
	}
	if _, has := bind["token"]; has {
		t.Fatalf("两段式 app-bind 挂起阶段不应返回 token: %v", bind)
	}

	// ticket 一次性:重放 → 400 固定文案;伪造 ticket 同
	resp = e.do(t, http.MethodPost, "/api/v1/auth/app-bind", map[string]string{"ticket": ticket, "deviceName": "Pixel 8"}, "")
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "二维码已失效,请重新生成" {
		t.Fatalf("重放 ticket 应 400 固定文案,实际: %v", out["message"])
	}
	resp = e.do(t, http.MethodPost, "/api/v1/auth/app-bind", map[string]string{"ticket": strings.Repeat("ab", 16)}, "")
	expectEnvelope(t, resp, 400)

	// 网页端 pending 列表(需认证,本人 ticket)
	resp = e.do(t, http.MethodGet, "/api/v1/auth/app-bind/pending?ticket="+ticket, nil, e.token)
	out = expectEnvelope(t, resp, 200)
	reqs := out["data"].(map[string]any)["requests"].([]any)
	if len(reqs) != 1 {
		t.Fatalf("pending 应恰有 1 条请求: %v", reqs)
	}
	req := reqs[0].(map[string]any)
	if req["bindId"] != bindID || req["deviceName"] != "Pixel 8" {
		t.Fatalf("pending 条目不符: %v", req)
	}

	// 非 ticket 属主决策 → 404(不泄露存在性)
	otherToken, _ := createUserViaAPI(t, e, "bind-guest")
	resp = e.do(t, http.MethodPost, "/api/v1/auth/app-bind/"+bindID+"/decision", map[string]bool{"approve": true}, otherToken)
	expectEnvelope(t, resp, 404)

	// 属主批准 → ok
	resp = e.do(t, http.MethodPost, "/api/v1/auth/app-bind/"+bindID+"/decision", map[string]bool{"approve": true}, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["ok"] != true {
		t.Fatalf("decision 响应不符: %v", out)
	}

	// App 轮询:approved 附载荷;消费一次后 expired
	resp = e.do(t, http.MethodGet, "/api/v1/auth/app-bind/"+bindID, nil, "")
	out = expectEnvelope(t, resp, 200)
	done := out["data"].(map[string]any)
	if done["status"] != "approved" {
		t.Fatalf("批准后应 approved,实际: %v", done)
	}
	bindToken := done["token"].(string)
	if done["username"] != "admin" || done["role"] != "admin" || done["sessionId"].(string) == "" {
		t.Fatalf("approved 载荷不符: %v", done)
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/app-bind/"+bindID, nil, "")
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["status"] != "expired" {
		t.Fatalf("载荷消费后应 expired,实际: %v", out)
	}

	// 会话可用,且设备列表出现 app 会话
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bindToken)
	expectEnvelope(t, resp, 200)
	cur := currentOf(t, listSessions(t, e, bindToken, "/api/v1/auth/sessions"))
	if cur.DeviceType != "app" || cur.DeviceName != "Pixel 8" {
		t.Fatalf("app 会话设备不符: %+v", cur)
	}
}

// TestQRLoginFlow qr-login 全状态机:waiting → confirm → confirmed(载荷+立即消费)→ expired;
// 未知 qrId expired;非 waiting 确认 400;扫码所得 web 会话可用。
func TestQRLoginFlow(t *testing.T) {
	e := newEnv(t)

	// 创建(公开,记住 deviceName)
	resp := e.do(t, http.MethodPost, "/api/v1/auth/qr-login", map[string]string{"deviceName": "Chrome 浏览器"}, "")
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	qrID := data["qrId"].(string)
	if l := len(qrID); l != 32 {
		t.Fatalf("qrId 应为 32 hex 字符,实际 %d", l)
	}

	// 未知 qrId → 200 expired
	resp = e.do(t, http.MethodGet, "/api/v1/auth/qr-login/unknown123", nil, "")
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["status"] != "expired" {
		t.Fatalf("未知 qrId 应 expired: %v", out["data"])
	}

	// waiting
	resp = e.do(t, http.MethodGet, "/api/v1/auth/qr-login/"+qrID, nil, "")
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["status"] != "waiting" {
		t.Fatalf("初始应 waiting: %v", out["data"])
	}

	// App 扫码确认(需认证,普通用户即可)
	bobToken, _ := createUserViaAPI(t, e, "bob")
	resp = e.do(t, http.MethodPost, "/api/v1/auth/qr-login/"+qrID+"/confirm", nil, bobToken)
	out = expectEnvelope(t, resp, 200)
	confirmData := out["data"].(map[string]any)
	if confirmData["ok"] != true || confirmData["deviceName"] != "Chrome 浏览器" {
		t.Fatalf("确认响应不符: %v", confirmData)
	}

	// 已非 waiting,再次确认 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/auth/qr-login/"+qrID+"/confirm", nil, bobToken)
	expectEnvelope(t, resp, 400)

	// 轮询:confirmed 附载荷并立即消费
	resp = e.do(t, http.MethodGet, "/api/v1/auth/qr-login/"+qrID, nil, "")
	out = expectEnvelope(t, resp, 200)
	payload := out["data"].(map[string]any)
	if payload["status"] != "confirmed" || payload["token"].(string) == "" ||
		payload["username"] != "bob" || payload["role"] != "user" || payload["sessionId"].(string) == "" {
		t.Fatalf("confirmed 载荷不符: %v", payload)
	}
	qrToken := payload["token"].(string)

	// 消费后轮询一律 expired
	resp = e.do(t, http.MethodGet, "/api/v1/auth/qr-login/"+qrID, nil, "")
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["status"] != "expired" {
		t.Fatalf("消费后应 expired: %v", out["data"])
	}

	// 扫码所得 web 会话可用,出现在设备列表(deviceName 用创建时存的)
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, qrToken)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["username"] != "bob" {
		t.Fatalf("扫码会话应为 bob: %v", out["data"])
	}
	cur := currentOf(t, listSessions(t, e, qrToken, "/api/v1/auth/sessions"))
	if cur.DeviceType != "web" || cur.DeviceName != "Chrome 浏览器" {
		t.Fatalf("扫码会话设备不符: %+v", cur)
	}
}

// TestPasswordChangeKeepsCurrentRevokesOthers 改密后:其他会话失效、当前会话保留、新密码可登录。
func TestPasswordChangeKeepsCurrentRevokesOthers(t *testing.T) {
	e := newEnv(t)
	tokenA := e.token // setup 会话(当前)
	credsB := loginCreds(t, e, "admin", "passw0rd123")

	resp := e.do(t, http.MethodPost, "/api/v1/settings/password",
		map[string]string{"oldPassword": "passw0rd123", "newPassword": "newpass12345"}, tokenA)
	expectEnvelope(t, resp, 200)

	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, credsB.Token)
	out := expectEnvelope(t, resp, 401)
	if out["message"] != "登录已失效,请重新登录" {
		t.Fatalf("改密后其他会话应 401 固定文案,实际: %v", out["message"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, tokenA)
	expectEnvelope(t, resp, 200) // 当前会话保留
	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "admin", "password": "newpass12345"}, "")
	expectEnvelope(t, resp, 200)
}

// TestAdminSessionsPermissionAndRevocation admin 会话管理:普通用户 403;重置密码吊销全部;
// 列表带 username 与 userId 过滤;admin 可吊销任意会话;非本人吊销 404。
func TestAdminSessionsPermissionAndRevocation(t *testing.T) {
	e := newEnv(t)
	bobToken, bobID := createUserViaAPI(t, e, "bob")
	bobB := loginCreds(t, e, "bob", "passw0rd123")

	// 普通用户访问 admin 会话端点 → 403
	resp := e.do(t, http.MethodGet, "/api/v1/auth/admin/sessions", nil, bobToken)
	out := expectEnvelope(t, resp, 403)
	if out["message"] != "需要管理员权限" {
		t.Fatalf("普通用户列表应 403: %v", out["message"])
	}
	resp = e.do(t, http.MethodDelete, "/api/v1/auth/admin/sessions/deadbeef", nil, bobToken)
	expectEnvelope(t, resp, 403)

	// admin 重置 bob 密码 → bob 全部会话吊销
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", bobID), map[string]string{"password": "reset-pass-123"}, e.token)
	expectEnvelope(t, resp, 200)
	for _, tok := range []string{bobToken, bobB.Token} {
		resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, tok)
		out = expectEnvelope(t, resp, 401)
		if out["message"] != "登录已失效,请重新登录" {
			t.Fatalf("重置密码后旧会话应 401,实际: %v", out["message"])
		}
	}
	bobC := loginCreds(t, e, "bob", "reset-pass-123")

	// 非本人吊销 → 404(不泄露存在性):bob 吊销 admin 的会话
	adminCreds := loginCreds(t, e, "admin", "passw0rd123")
	resp = e.do(t, http.MethodDelete, "/api/v1/auth/sessions/"+adminCreds.SessionID, nil, bobC.Token)
	out = expectEnvelope(t, resp, 404)
	if out["message"] != "会话不存在" {
		t.Fatalf("非本人吊销应 404,实际: %v", out["message"])
	}

	// admin 列表:userId 过滤 + username 字段
	items := listSessions(t, e, e.token, fmt.Sprintf("/api/v1/auth/admin/sessions?userId=%d", bobID))
	if len(items) != 1 || items[0].ID != bobC.SessionID || items[0].Username != "bob" || items[0].Current {
		t.Fatalf("userId 过滤列表不符: %+v", items)
	}
	all := listSessions(t, e, e.token, "/api/v1/auth/admin/sessions")
	if len(all) != 3 { // admin(setup) + adminCreds + bobC
		t.Fatalf("admin 全量列表应含 3 条,实际 %d: %+v", len(all), all)
	}
	for _, it := range all {
		if it.Username == "" {
			t.Fatalf("admin 列表应带 username: %+v", all)
		}
	}

	// admin 吊销 bob 会话 → bobC 401
	resp = e.do(t, http.MethodDelete, "/api/v1/auth/admin/sessions/"+bobC.SessionID, nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["ok"] != true {
		t.Fatalf("admin 吊销应 ok:true: %v", out["data"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bobC.Token)
	expectEnvelope(t, resp, 401)
}

// TestUserDeleteRemovesSessions 删除用户连带删除其全部会话行,旧令牌立即失效。
func TestUserDeleteRemovesSessions(t *testing.T) {
	e := newEnv(t)
	carlToken, carlID := createUserViaAPI(t, e, "carl")

	resp := e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/users/%d", carlID), nil, e.token)
	expectEnvelope(t, resp, 200)

	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, carlToken)
	expectEnvelope(t, resp, 401)
	var count int64
	e.panel.DB.Model(&model.AuthSession{}).Where("user_id = ?", carlID).Count(&count)
	if count != 0 {
		t.Fatalf("删除用户后其会话行应被清理,实际剩 %d", count)
	}
}
