package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// runMCP 把多行 JSON-RPC 输入喂给 MCP 服务,返回逐行解析的响应。
func runMCP(t *testing.T, url string, lines ...string) []map[string]any {
	t.Helper()
	client := NewClient(ConnConfig{URL: url, Token: "test-token"}, "mcp")
	var out, errOut strings.Builder
	code := ServeMCP(client, nil, strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, &errOut)
	if code != 0 {
		t.Fatalf("ServeMCP exit=%d err=%s", code, errOut.String())
	}
	var resps []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var resp map[string]any
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("响应不是 JSON: %s", line)
		}
		resps = append(resps, resp)
	}
	return resps
}

func resultOf(t *testing.T, resp map[string]any) map[string]any {
	t.Helper()
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺 result: %+v", resp)
	}
	return result
}

func TestMCPInitializeNegotiation(t *testing.T) {
	_, url := newMock(t)
	resps := runMCP(t, url,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
	)
	if len(resps) != 2 {
		t.Fatalf("通知不应有响应,共 %d 条: %+v", len(resps), resps)
	}
	init := resultOf(t, resps[0])
	if init["protocolVersion"] != "2024-11-05" {
		t.Fatalf("应协商回客户端版本: %+v", init)
	}
	if init["serverInfo"].(map[string]any)["name"] != "litepanel" {
		t.Fatalf("serverInfo 不对: %+v", init)
	}
	// 未知版本回服务端最新支持版本。
	resps = runMCP(t, url,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)
	if got := resultOf(t, resps[0])["protocolVersion"]; got != supportedProtocolVersions[0] {
		t.Fatalf("未知版本应回 %s,实际 %v", supportedProtocolVersions[0], got)
	}
}

func TestMCPToolsList(t *testing.T) {
	_, url := newMock(t)
	resps := runMCP(t, url, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	tools, _ := resultOf(t, resps[0])["tools"].([]any)
	want := []string{"site_list", "site_get", "site_create", "site_update", "site_delete",
		"site_operate", "app_list", "app_get", "app_create", "app_operate", "app_logs",
		"docker_status", "docker_containers", "cron_list", "apply", "deploy"}
	got := map[string]bool{}
	for _, tool := range tools {
		tm := tool.(map[string]any)
		got[tm["name"].(string)] = true
		schema, ok := tm["inputSchema"].(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Fatalf("工具 %s inputSchema 不对: %+v", tm["name"], tm)
		}
		if tm["description"] == "" {
			t.Fatalf("工具 %s 缺 description", tm["name"])
		}
	}
	for _, name := range want {
		if !got[name] {
			t.Fatalf("缺工具 %s(共 %d 个)", name, len(tools))
		}
	}
}

func TestMCPToolsCall(t *testing.T) {
	m, url := newMock(t)
	resps := runMCP(t, url,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"site_list","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"site_operate","arguments":{"id":5,"operation":"stop"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"app_logs","arguments":{"id":2,"tail":10}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"deploy","arguments":{"name":"api","source":"git","url":"https://github.com/u/r.git","env":{"A":"1"}}}}`,
	)
	for i, resp := range resps {
		result := resultOf(t, resp)
		if result["isError"] != false {
			t.Fatalf("第 %d 条应成功: %+v", i, result)
		}
	}
	content := resultOf(t, resps[0])["content"].([]any)
	if !strings.Contains(content[0].(map[string]any)["text"].(string), "example.com") {
		t.Fatalf("site_list 文本不对: %+v", content)
	}
	// 请求头来源 mcp;site_operate stop 映射 disable。
	if m.requests[0].Source != "mcp" || m.requests[0].Auth != "Bearer test-token" {
		t.Fatalf("请求头不对: %+v", m.requests[0])
	}
	if m.requests[1].Body["operation"] != "disable" {
		t.Fatalf("stop 应映射 disable: %+v", m.requests[1].Body)
	}
	logsText := resultOf(t, resps[2])["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(logsText, "line1") {
		t.Fatalf("app_logs 不对: %s", logsText)
	}
	if m.requests[3].Path != "/api/v1/deploy" || m.requests[3].Body["name"] != "api" {
		t.Fatalf("deploy 请求不对: %+v", m.requests[3])
	}
}

func TestMCPToolErrorIsErrorWithHint(t *testing.T) {
	m, url := newMock(t)
	m.failPaths["/api/v1/sites"] = true
	resps := runMCP(t, url,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"site_create","arguments":{"site":{"domains":["x.com"],"type":"static","httpsMode":"http"}}}}`)
	result := resultOf(t, resps[0])
	if result["isError"] != true {
		t.Fatalf("应 isError: %+v", result)
	}
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	var payload map[string]any
	if json.Unmarshal([]byte(text), &payload) != nil ||
		payload["code"] != float64(400) || payload["hint"] == "" || payload["message"] == "" {
		t.Fatalf("错误文本应含 code/message/hint: %s", text)
	}
}

func TestMCPProtocolErrors(t *testing.T) {
	_, url := newMock(t)
	resps := runMCP(t, url,
		`not json`,
		`{"jsonrpc":"2.0","id":1,"method":"no/such"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"nope","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"site_get","arguments":{}}}`,
	)
	codes := []float64{-32700, -32601, -32602, -32602}
	if len(resps) != len(codes) {
		t.Fatalf("响应数不对: %+v", resps)
	}
	for i, want := range codes {
		errObj, ok := resps[i]["error"].(map[string]any)
		if !ok || errObj["code"] != want {
			t.Fatalf("第 %d 条错误码应 %v: %+v", i, want, resps[i])
		}
	}
}

func TestMCPApplyTool(t *testing.T) {
	m, url := newMock(t)
	runMCP(t, url,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"apply","arguments":{"manifest":{"sites":[]},"dryRun":true,"prune":false}}}`)
	req := m.requests[0]
	if req.Path != "/api/v1/apply" || req.Body["dryRun"] != true || req.Body["prune"] != false {
		t.Fatalf("apply 请求不对: %+v", req)
	}
	if _, ok := req.Body["manifest"].(map[string]any); !ok {
		t.Fatalf("manifest 应透传对象: %+v", req.Body)
	}
}
