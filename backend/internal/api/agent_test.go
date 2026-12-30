package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAgentAdminOnly 内置 server-agent:未认证 401、普通用户 403、
// 管理员可列工具/跑 exec/读写文件,调用落审计。
func TestAgentAdminOnly(t *testing.T) {
	e := newEnv(t)

	resp := e.do(t, http.MethodPost, "/api/v1/agent/tools/exec",
		map[string]any{"command": "echo hi"}, "")
	expectEnvelope(t, resp, 401)

	// 普通用户(注册需先开开关,改走管理员建用户)
	resp = e.do(t, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "agentuser1", "password": "passw0rd123", "role": "user",
	}, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "agentuser1", "password": "passw0rd123",
	}, "")
	out := expectEnvelope(t, resp, 200)
	userToken, _ := out["data"].(map[string]any)["token"].(string)
	if userToken == "" {
		t.Fatalf("普通用户登录应返回 token: %v", out["data"])
	}
	resp = e.do(t, http.MethodPost, "/api/v1/agent/tools/exec",
		map[string]any{"command": "echo hi"}, userToken)
	expectEnvelope(t, resp, 403)
	resp = e.do(t, http.MethodGet, "/api/v1/agent/tools", nil, userToken)
	expectEnvelope(t, resp, 403)

	// 管理员:工具清单含 exec/read_file
	resp = e.do(t, http.MethodGet, "/api/v1/agent/tools", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	tools, _ := out["data"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"exec", "read_file", "write_file", "edit_file", "list_dir", "grep", "job_start", "system_info", "process_list"} {
		if !names[want] {
			t.Fatalf("工具清单缺 %s: %v", want, names)
		}
	}

	// 管理员 exec + 写读文件
	resp = e.do(t, http.MethodPost, "/api/v1/agent/tools/exec",
		map[string]any{"command": "echo agent-ok"}, e.token)
	out = expectEnvelope(t, resp, 200)
	if !strings.Contains(out["data"].(map[string]any)["stdout"].(string), "agent-ok") {
		t.Fatalf("exec 输出不对: %v", out["data"])
	}
	tmp := filepath.Join(t.TempDir(), "a.txt")
	resp = e.do(t, http.MethodPost, "/api/v1/agent/tools/write_file",
		map[string]any{"path": tmp, "content": "hello-agent"}, e.token)
	expectEnvelope(t, resp, 200)
	if b, err := os.ReadFile(tmp); err != nil || string(b) != "hello-agent" {
		t.Fatalf("write_file 未落盘: %q %v", b, err)
	}
	resp = e.do(t, http.MethodPost, "/api/v1/agent/tools/read_file",
		map[string]any{"path": tmp}, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["content"] != "hello-agent" {
		t.Fatalf("read_file 内容不对: %v", out["data"])
	}

	// 未知工具 404
	resp = e.do(t, http.MethodPost, "/api/v1/agent/tools/nope", map[string]any{}, e.token)
	expectEnvelope(t, resp, 404)

	// 审计有 agent.exec 记录
	resp = e.do(t, http.MethodGet, "/api/v1/logs?action=agent.exec", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	items, _ := out["data"].(map[string]any)["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("审计应有 agent.exec: %v", out["data"])
	}
}
