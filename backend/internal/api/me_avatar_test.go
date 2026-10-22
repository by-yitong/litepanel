package api_test

// 自定义头像(契约:docs/api/me-avatar.md)。
// 覆盖:上传成功(落盘字节一致/DB 更新/审计 me.avatar/重复上传覆盖不产生垃圾文件)、
// mime 与 base64 与 256KB 校验、GET 读取(Content-Type/穿越与非法名 404/未登录 401)、
// PUT /me/profile 自定义路径合法与非法(三态并存:默认/预设/自定义路径)。

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"litepanel/internal/model"
)

// testPNGBase64 1x1 合法 PNG(硬编码,不依赖外部文件)。
const testPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestMeAvatarUpload(t *testing.T) {
	e := newEnv(t)
	bToken, bID := createUserViaAPI(t, e, "avatar-up")

	// 未登录 → 401
	resp := e.do(t, http.MethodPost, "/api/v1/me/avatar", map[string]string{"data": testPNGBase64, "mime": "image/png"}, "")
	expectEnvelope(t, resp, 401)

	// mime 不在三种白名单 → 400「不支持的头像格式」
	for _, mime := range []string{"image/gif", "image/svg+xml", "text/plain", ""} {
		resp = e.do(t, http.MethodPost, "/api/v1/me/avatar", map[string]any{"data": testPNGBase64, "mime": mime}, bToken)
		out := expectEnvelope(t, resp, 400)
		if out["message"] != "不支持的头像格式" {
			t.Fatalf("mime %q 文案不符: %v", mime, out["message"])
		}
	}

	// base64 非法 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/me/avatar", map[string]any{"data": "@@@not-base64@@@", "mime": "image/png"}, bToken)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "头像数据 base64 解码失败" {
		t.Fatalf("base64 非法文案不符: %v", out["message"])
	}

	// 解码后 >256KB → 400
	big := base64.StdEncoding.EncodeToString(make([]byte, 256*1024+1))
	resp = e.do(t, http.MethodPost, "/api/v1/me/avatar", map[string]any{"data": big, "mime": "image/png"}, bToken)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "头像文件需 ≤ 256KB" {
		t.Fatalf("超限文案不符: %v", out["message"])
	}

	// 恰好 256KB(边界)→ 200
	boundary := base64.StdEncoding.EncodeToString(make([]byte, 256*1024))
	resp = e.do(t, http.MethodPost, "/api/v1/me/avatar", map[string]any{"data": boundary, "mime": "image/jpeg"}, bToken)
	expectEnvelope(t, resp, 200)

	// 合法小 PNG → 200,响应 avatar 为固定路径;文件落盘且字节一致;DB 更新
	raw, err := base64.StdEncoding.DecodeString(testPNGBase64)
	if err != nil {
		t.Fatalf("测试用 base64 非法: %v", err)
	}
	resp = e.do(t, http.MethodPost, "/api/v1/me/avatar", map[string]any{"data": testPNGBase64, "mime": "image/png"}, bToken)
	out = expectEnvelope(t, resp, 200)
	wantPath := fmt.Sprintf("/api/v1/avatars/%d.png", bID)
	if got := out["data"].(map[string]any)["avatar"]; got != wantPath {
		t.Fatalf("响应 avatar 应为 %s: %v", wantPath, got)
	}
	full := filepath.Join(e.panel.Cfg.DataDir, "avatars", fmt.Sprintf("%d.png", bID))
	onDisk, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("头像文件未落盘: %v", err)
	}
	if string(onDisk) != string(raw) {
		t.Fatalf("落盘字节与上传不一致: got %d bytes want %d bytes", len(onDisk), len(raw))
	}
	var user model.User
	if err := e.panel.DB.First(&user, bID).Error; err != nil {
		t.Fatalf("查询用户失败: %v", err)
	}
	if user.Avatar != wantPath {
		t.Fatalf("users.avatar 应为 %s: %q", wantPath, user.Avatar)
	}

	// 重复上传覆盖,目录内不产生垃圾文件
	second := []byte("second-upload-bytes")
	resp = e.do(t, http.MethodPost, "/api/v1/me/avatar",
		map[string]any{"data": base64.StdEncoding.EncodeToString(second), "mime": "image/webp"}, bToken)
	expectEnvelope(t, resp, 200)
	entries, err := os.ReadDir(filepath.Dir(full))
	if err != nil {
		t.Fatalf("读取头像目录失败: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("目录应只有 1 个文件(覆盖写),实际 %d", len(entries))
	}

	// 登录态 GET 取回 → 200 image/png,字节为最近一次上传内容
	resp = e.do(t, http.MethodGet, wantPath, nil, bToken)
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("GET 头像应 200: %d, body: %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type 应为 image/png: %q", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != string(second) {
		t.Fatalf("GET 内容应为最近一次上传: got %q", body)
	}

	// 非法/穿越文件名 → 404(路由不匹配或 handler 拒绝,状态一致)
	for _, p := range []string{
		"/api/v1/avatars/abc.png", "/api/v1/avatars/x", "/api/v1/avatars/1.jpg",
		"/api/v1/avatars/..%2Fx.png", "/api/v1/avatars/.1.png", "/api/v1/avatars/1.png%2F..",
	} {
		resp = e.do(t, http.MethodGet, p, nil, bToken)
		if resp.StatusCode != 404 {
			resp.Body.Close()
			t.Fatalf("非法文件名 %s 应 404,实际 %d", p, resp.StatusCode)
		}
		resp.Body.Close()
	}

	// 形如合法但不存在 → 404
	resp = e.do(t, http.MethodGet, "/api/v1/avatars/999999.png", nil, bToken)
	expectEnvelope(t, resp, 404)

	// 未登录 GET → 401
	resp = e.do(t, http.MethodGet, wantPath, nil, "")
	expectEnvelope(t, resp, 401)

	// 审计 me.avatar:成功上传 3 次(jpeg 边界/png/webp),targetType=user,targetName=用户名
	resp = e.do(t, http.MethodGet, "/api/v1/logs?action=me.avatar", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	logs := out["data"].(map[string]any)
	if logs["total"] != float64(3) {
		t.Fatalf("me.avatar 审计应为 3 条: %v", logs)
	}
	item := logs["items"].([]any)[0].(map[string]any)
	if item["action"] != "me.avatar" || item["targetType"] != "user" || item["targetName"] != "avatar-up" || item["targetId"] == nil {
		t.Fatalf("审计条目不符: %v", item)
	}
}

func TestMeProfileCustomAvatar(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "avatar-pick")

	// 合法自定义路径 → 200,PUT 响应与 /auth/me 原样透出
	const custom = "/api/v1/avatars/7.png"
	resp := e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": custom}, bToken)
	out := expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != custom {
		t.Fatalf("PUT 响应 avatar 应为自定义路径: %v", got)
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != custom {
		t.Fatalf("authMe avatar 应透出自定义路径: %v", got)
	}

	// 非法值 → 400「未知的头像键: x」,文案与预设键错误一致
	for _, bad := range []string{"/etc/passwd", "/api/v1/avatars/abc.png", "/api/v1/avatars/7.jpg", "api/v1/avatars/7.png", "/api/v1/avatars/7.png/x", "/api/v1/avatars/7.png?"} {
		resp = e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": bad}, bToken)
		out = expectEnvelope(t, resp, 400)
		if out["message"] != "未知的头像键: "+bad {
			t.Fatalf("非法路径 %s 文案不符: %v", bad, out["message"])
		}
	}

	// 三态并存:预设键与空串清除在自定义路径之后仍可用
	resp = e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": "a05"}, bToken)
	out = expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != "a05" {
		t.Fatalf("预设键应仍可设置: %v", got)
	}
	resp = e.do(t, http.MethodPut, "/api/v1/me/profile", map[string]any{"avatar": ""}, bToken)
	out = expectEnvelope(t, resp, 200)
	if got := out["data"].(map[string]any)["avatar"]; got != "" {
		t.Fatalf("空串清除应仍可用: %v", got)
	}
}
