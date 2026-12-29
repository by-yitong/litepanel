package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// doH 带自定义头的请求,返回状态码与解析后的 JSON(map)。
func (e *env) doH(t *testing.T, method, path string, body any, token string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(data, &out)
	return resp.StatusCode, out
}

func dataMap(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	d, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("data 不是对象: %v", out)
	}
	return d
}

// createToken 经 JWT 创建 token 并返回明文。
func (e *env) createToken(t *testing.T, name, scope string, requireApproval bool) string {
	t.Helper()
	status, out := e.doH(t, http.MethodPost, "/api/v1/api-tokens",
		map[string]any{"name": name, "scope": scope, "requireApproval": requireApproval}, e.token, nil)
	if status != http.StatusCreated {
		t.Fatalf("创建 token 失败: %d %v", status, out)
	}
	plain, _ := dataMap(t, out)["token"].(string)
	if !strings.HasPrefix(plain, "lp_") || len(plain) != 51 {
		t.Fatalf("明文 token 格式不对: %q", plain)
	}
	return plain
}

func cronBody(name string) map[string]any {
	return map[string]any{"name": name, "spec": "0 3 * * *", "type": "shell", "command": "echo hi", "enabled": false}
}

func (e *env) cronNames(t *testing.T) []string {
	t.Helper()
	_, out := e.doH(t, http.MethodGet, "/api/v1/crons", nil, e.token, nil)
	names := []string{}
	if items, ok := out["data"].([]any); ok {
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				names = append(names, m["name"].(string))
			}
		}
	}
	return names
}

func TestApiTokenReadOnlyGate(t *testing.T) {
	e := newEnv(t)
	plain := e.createToken(t, "ro", "read", false)

	// 列表只给 prefix,不回明文。
	_, out := e.doH(t, http.MethodGet, "/api/v1/api-tokens", nil, e.token, nil)
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), plain) {
		t.Fatal("列表不应包含明文 token")
	}
	if !strings.Contains(string(raw), plain[:8]) {
		t.Fatal("列表应包含 prefix")
	}

	// 只读 token 可读。
	status, _ := e.doH(t, http.MethodGet, "/api/v1/auth/me", nil, plain, nil)
	if status != http.StatusOK {
		t.Fatalf("只读 token GET 应 200: %d", status)
	}
	// 只读 token 写 → 403 + hint。
	status, out = e.doH(t, http.MethodPost, "/api/v1/crons", cronBody("ro-cron"), plain, nil)
	if status != http.StatusForbidden {
		t.Fatalf("只读 token 写应 403: %d %v", status, out)
	}
	if hint, _ := out["hint"].(string); hint == "" {
		t.Fatalf("403 应带 hint: %v", out)
	}
	// POST /apply dryRun=true 预演放行(路由未实现时 404,但不是 403/202)。
	status, _ = e.doH(t, http.MethodPost, "/api/v1/apply", map[string]any{"dryRun": true}, plain, nil)
	if status == http.StatusForbidden || status == http.StatusAccepted {
		t.Fatalf("apply dryRun 应放行只读 token: %d", status)
	}
	// dryRun=false 仍拦截。
	status, _ = e.doH(t, http.MethodPost, "/api/v1/apply", map[string]any{"dryRun": false}, plain, nil)
	if status != http.StatusForbidden {
		t.Fatalf("apply 非 dryRun 只读应 403: %d", status)
	}
	// 未认证 → 401 + hint。
	status, out = e.doH(t, http.MethodGet, "/api/v1/sites", nil, "", nil)
	if status != http.StatusUnauthorized || out["hint"] == "" || out["hint"] == nil {
		t.Fatalf("未认证应 401 带 hint: %d %v", status, out)
	}
	// 吊销后失效。
	_, list := e.doH(t, http.MethodGet, "/api/v1/api-tokens", nil, e.token, nil)
	items := dataMap(t, list)["items"].([]any)
	id := items[0].(map[string]any)["id"].(float64)
	status, _ = e.doH(t, http.MethodDelete, "/api/v1/api-tokens/"+itoa(id), nil, e.token, nil)
	if status != http.StatusOK {
		t.Fatalf("吊销应 200: %d", status)
	}
	status, _ = e.doH(t, http.MethodGet, "/api/v1/auth/me", nil, plain, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("吊销后应 401: %d", status)
	}
}

func itoa(f float64) string {
	return strconv.FormatInt(int64(f), 10)
}

func TestApprovalQueueApproveReplay(t *testing.T) {
	e := newEnv(t)
	plain := e.createToken(t, "agent", "write", true)
	mcp := map[string]string{"X-LitePanel-Source": "mcp"}

	// 写请求被拦截进审批队列,不执行。
	status, out := e.doH(t, http.MethodPost, "/api/v1/crons", cronBody("approved-cron"), plain, mcp)
	if status != http.StatusAccepted {
		t.Fatalf("需审批写请求应 202: %d %v", status, out)
	}
	d := dataMap(t, out)
	approvalID, _ := d["approvalId"].(float64)
	if approvalID == 0 || d["status"] != "pending" {
		t.Fatalf("202 响应不对: %v", d)
	}
	for _, n := range e.cronNames(t) {
		if n == "approved-cron" {
			t.Fatal("审批前不应已创建 cron")
		}
	}
	// token 自己不能批准。
	status, _ = e.doH(t, http.MethodPost, "/api/v1/approvals/"+itoa(approvalID)+"/approve", nil, plain, mcp)
	if status != http.StatusForbidden {
		t.Fatalf("token 自批应 403: %d", status)
	}
	// 伪造重放头(无进程内密钥)不放行。
	status, _ = e.doH(t, http.MethodPost, "/api/v1/crons", cronBody("forged"), "",
		map[string]string{"X-LitePanel-Approved": itoa(approvalID), "X-LitePanel-Internal": "guess"})
	if status != http.StatusUnauthorized {
		t.Fatalf("伪造重放应 401: %d", status)
	}
	// JWT 查看审批列表。
	_, out = e.doH(t, http.MethodGet, "/api/v1/approvals?status=pending", nil, e.token, nil)
	items := dataMap(t, out)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("待批应 1 条: %v", out)
	}
	rec := items[0].(map[string]any)
	if rec["source"] != "mcp" || rec["tokenName"] != "agent" || rec["method"] != "POST" {
		t.Fatalf("审批记录字段不对: %v", rec)
	}
	// 批准 → 重放执行。
	status, out = e.doH(t, http.MethodPost, "/api/v1/approvals/"+itoa(approvalID)+"/approve", nil, e.token, nil)
	if status != http.StatusOK {
		t.Fatalf("批准应 200: %d %v", status, out)
	}
	d = dataMap(t, out)
	if d["status"] != "executed" || d["resultStatus"].(float64) != 200 {
		t.Fatalf("批准后应 executed/200: %v", d)
	}
	found := false
	for _, n := range e.cronNames(t) {
		if n == "approved-cron" {
			found = true
		}
	}
	if !found {
		t.Fatal("批准重放后 cron 应已创建")
	}
	// 重复批准 → 409。
	status, _ = e.doH(t, http.MethodPost, "/api/v1/approvals/"+itoa(approvalID)+"/approve", nil, e.token, nil)
	if status != http.StatusConflict {
		t.Fatalf("重复批准应 409: %d", status)
	}

	// 审计来源:cron.create 来自 mcp/agent,approval.approve 来自 web。
	_, out = e.doH(t, http.MethodGet, "/api/v1/logs?pageSize=100", nil, e.token, nil)
	logs := dataMap(t, out)["items"].([]any)
	seen := map[string]map[string]any{}
	for _, it := range logs {
		m := it.(map[string]any)
		seen[m["action"].(string)] = m
	}
	if cc := seen["cron.create"]; cc == nil || cc["source"] != "mcp" || cc["tokenName"] != "agent" {
		t.Fatalf("cron.create 审计来源不对: %v", cc)
	}
	if aa := seen["approval.approve"]; aa == nil || aa["source"] != "web" {
		t.Fatalf("approval.approve 审计来源不对: %v", aa)
	}
	if ar := seen["approval.request"]; ar == nil || ar["source"] != "mcp" || ar["tokenName"] != "agent" {
		t.Fatalf("approval.request 审计来源不对: %v", ar)
	}
}

func TestApprovalReject(t *testing.T) {
	e := newEnv(t)
	plain := e.createToken(t, "agent2", "write", true)
	status, out := e.doH(t, http.MethodPost, "/api/v1/crons", cronBody("rejected-cron"), plain,
		map[string]string{"X-LitePanel-Source": "cli"})
	if status != http.StatusAccepted {
		t.Fatalf("应 202: %d %v", status, out)
	}
	id := dataMap(t, out)["approvalId"].(float64)
	status, out = e.doH(t, http.MethodPost, "/api/v1/approvals/"+itoa(id)+"/reject", nil, e.token, nil)
	if status != http.StatusOK || dataMap(t, out)["status"] != "rejected" {
		t.Fatalf("拒绝应 200/rejected: %d %v", status, out)
	}
	for _, n := range e.cronNames(t) {
		if n == "rejected-cron" {
			t.Fatal("拒绝后不应创建 cron")
		}
	}
}

func TestOpenAPIReadableByToken(t *testing.T) {
	e := newEnv(t)
	plain := e.createToken(t, "ro2", "read", false)
	status, out := e.doH(t, http.MethodGet, "/api/v1/openapi.json", nil, plain, nil)
	if status != http.StatusOK {
		t.Fatalf("openapi 应 200: %d", status)
	}
	if v, _ := out["openapi"].(string); !strings.HasPrefix(v, "3.") {
		t.Fatalf("应为 OpenAPI 3: %v", out["openapi"])
	}
	paths, _ := out["paths"].(map[string]any)
	for _, p := range []string{"/sites", "/apps", "/containers", "/crons", "/tasks", "/api-tokens", "/approvals", "/apply", "/deploy"} {
		if _, ok := paths[p]; !ok {
			t.Fatalf("openapi 缺路径 %s", p)
		}
	}
	comp, _ := out["components"].(map[string]any)
	schemes, _ := comp["securitySchemes"].(map[string]any)
	if _, ok := schemes["bearerAuth"]; !ok {
		t.Fatal("openapi 应含 bearerAuth 鉴权说明")
	}
}
