package api_test

// 按用户外观偏好(契约:docs/api/me-appearance.md)。
// 覆盖:GET 默认值、PUT 部分合并与各字段校验、authMe 增量 appearance(null→对象)、
// 背景图上传(mime/魔数/8MB 校验、落盘、bgImage 回写)、GET 读取(穿越 404)、DELETE 清除。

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

// testJPEGBytes 最小 JPEG 魔数头 + 填充(DetectContentType 只看前 512 字节魔数)。
func testJPEGBytes(size int) []byte {
	b := make([]byte, size)
	copy(b, []byte{0xFF, 0xD8, 0xFF, 0xE0})
	return b
}

func TestMeAppearance(t *testing.T) {
	e := newEnv(t)
	bToken, bID := createUserViaAPI(t, e, "appearance-user")

	// 未登录 → 401
	resp := e.do(t, http.MethodGet, "/api/v1/me/appearance", nil, "")
	expectEnvelope(t, resp, 401)

	// 默认(NULL):GET 返回全默认对象;authMe appearance 为 null(前端迁移信号)
	resp = e.do(t, http.MethodGet, "/api/v1/me/appearance", nil, bToken)
	out := expectEnvelope(t, resp, 200)
	app := out["data"].(map[string]any)
	if app["mode"] != "dark" || app["accent"] != "#2563eb" || app["bgImage"] != "" ||
		app["cardOpacity"] != float64(100) || app["blur"] != float64(0) {
		t.Fatalf("默认外观不符: %v", app)
	}
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	if v, ok := out["data"].(map[string]any)["appearance"]; !ok || v != nil {
		t.Fatalf("未设置时 authMe appearance 应为 null: %v", v)
	}

	// 校验失败逐项 400
	invalid := []map[string]any{
		{"mode": "sepia"},
		{"accent": "blue"},
		{"accent": "#12345"},
		{"accent": "#1234567"},
		{"bgImage": "javascript:alert(1)"},
		{"bgImage": "/etc/passwd"},
		{"bgImage": "https://example.com/a b.jpg"},
		{"cardOpacity": 39},
		{"cardOpacity": 101},
		{"blur": -1},
		{"blur": 25},
	}
	for _, body := range invalid {
		resp = e.do(t, http.MethodPut, "/api/v1/me/appearance", body, bToken)
		expectEnvelope(t, resp, 400)
	}

	// PUT 部分字段:合并到默认,其余不动;accent 大写转小写
	resp = e.do(t, http.MethodPut, "/api/v1/me/appearance",
		map[string]any{"mode": "system", "accent": "#E11D48", "cardOpacity": 72, "blur": 16}, bToken)
	out = expectEnvelope(t, resp, 200)
	app = out["data"].(map[string]any)
	if app["mode"] != "system" || app["accent"] != "#e11d48" ||
		app["cardOpacity"] != float64(72) || app["blur"] != float64(16) || app["bgImage"] != "" {
		t.Fatalf("PUT 合并结果不符: %v", app)
	}

	// 再 PUT 单字段不覆盖其他字段;外链背景合法
	resp = e.do(t, http.MethodPut, "/api/v1/me/appearance",
		map[string]any{"bgImage": "https://example.com/bg.jpg"}, bToken)
	out = expectEnvelope(t, resp, 200)
	app = out["data"].(map[string]any)
	if app["bgImage"] != "https://example.com/bg.jpg" || app["mode"] != "system" {
		t.Fatalf("PUT 单字段应保留其余: %v", app)
	}

	// authMe:appearance 为规范化对象;DB 落库一致
	resp = e.do(t, http.MethodGet, "/api/v1/auth/me", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	meApp := out["data"].(map[string]any)["appearance"].(map[string]any)
	if meApp["accent"] != "#e11d48" || meApp["cardOpacity"] != float64(72) {
		t.Fatalf("authMe appearance 不符: %v", meApp)
	}
	var user model.User
	if err := e.panel.DB.First(&user, bID).Error; err != nil {
		t.Fatalf("查询用户失败: %v", err)
	}
	if user.Appearance == nil || user.Appearance.Mode != "system" || user.Appearance.Blur != 16 {
		t.Fatalf("users.appearance 落库不符: %+v", user.Appearance)
	}

	// bgImage 显式空串清除外链
	resp = e.do(t, http.MethodPut, "/api/v1/me/appearance", map[string]any{"bgImage": ""}, bToken)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["bgImage"] != "" {
		t.Fatalf("bgImage 空串应清除: %v", out["data"])
	}
}

func TestMeBackground(t *testing.T) {
	e := newEnv(t)
	bToken, bID := createUserViaAPI(t, e, "background-user")
	wantPath := fmt.Sprintf("/api/v1/backgrounds/%d.jpg", bID)

	// mime 不在白名单 → 400
	resp := e.do(t, http.MethodPost, "/api/v1/me/background",
		map[string]any{"data": testPNGBase64, "mime": "image/gif"}, bToken)
	expectEnvelope(t, resp, 400)

	// 魔数与声明 mime 不一致(PNG 字节声明 jpeg)→ 400
	resp = e.do(t, http.MethodPost, "/api/v1/me/background",
		map[string]any{"data": testPNGBase64, "mime": "image/jpeg"}, bToken)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "背景图内容与声明格式不一致" {
		t.Fatalf("魔数不一致文案不符: %v", out["message"])
	}

	// 解码后 >8MB → 400
	big := base64.StdEncoding.EncodeToString(testJPEGBytes(8<<20 + 1))
	resp = e.do(t, http.MethodPost, "/api/v1/me/background",
		map[string]any{"data": big, "mime": "image/jpeg"}, bToken)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "背景图文件需 ≤ 8MB" {
		t.Fatalf("超限文案不符: %v", out["message"])
	}

	// 合法 JPEG → 200,bgImage 回写固定路径,文件落盘字节一致
	raw := testJPEGBytes(4096)
	resp = e.do(t, http.MethodPost, "/api/v1/me/background",
		map[string]any{"data": base64.StdEncoding.EncodeToString(raw), "mime": "image/jpeg"}, bToken)
	out = expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	if data["bgImage"] != wantPath {
		t.Fatalf("响应 bgImage 应为 %s: %v", wantPath, data["bgImage"])
	}
	if data["appearance"].(map[string]any)["bgImage"] != wantPath {
		t.Fatalf("响应 appearance.bgImage 不符: %v", data["appearance"])
	}
	full := filepath.Join(e.panel.Cfg.DataDir, "backgrounds", fmt.Sprintf("%d.jpg", bID))
	onDisk, err := os.ReadFile(full)
	if err != nil || string(onDisk) != string(raw) {
		t.Fatalf("背景图落盘不符: err=%v len=%d", err, len(onDisk))
	}

	// GET 读取:200 + image/jpeg + 字节一致;非法名/穿越/未登录
	resp = e.do(t, http.MethodGet, wantPath, nil, bToken)
	if resp.StatusCode != 200 {
		t.Fatalf("GET 背景图应 200: %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("GET 背景图 Content-Type 不符: %s", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != string(raw) {
		t.Fatalf("GET 背景图字节不符: %d", len(body))
	}
	// 非法/穿越文件名 → 404(路由不匹配或 handler 拒绝,状态一致)
	for _, p := range []string{"/api/v1/backgrounds/..%2f1.jpg", "/api/v1/backgrounds/abc.jpg"} {
		resp = e.do(t, http.MethodGet, p, nil, bToken)
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Fatalf("非法文件名 %s 应 404,实际 %d", p, resp.StatusCode)
		}
	}
	// 形如合法但不存在 → 404 envelope
	resp = e.do(t, http.MethodGet, "/api/v1/backgrounds/99999.jpg", nil, bToken)
	expectEnvelope(t, resp, 404)
	resp = e.do(t, http.MethodGet, wantPath, nil, "")
	expectEnvelope(t, resp, 401)

	// DELETE 清除:bgImage 置空 + 文件删除 + GET 404
	resp = e.do(t, http.MethodDelete, "/api/v1/me/background", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["bgImage"] != "" {
		t.Fatalf("清除后 bgImage 应为空: %v", out["data"])
	}
	if _, err := os.Stat(full); !os.IsNotExist(err) {
		t.Fatalf("清除后背景图文件应删除: %v", err)
	}
	resp = e.do(t, http.MethodGet, wantPath, nil, bToken)
	expectEnvelope(t, resp, 404)
}
