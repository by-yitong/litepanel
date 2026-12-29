package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"litepanel/internal/service"
)

// TestApplyDeployEndpoints apply dryRun/执行与 deploy 受理/校验的 HTTP 契约。
func TestApplyDeployEndpoints(t *testing.T) {
	e := newEnv(t)
	home := e.panel.Websites.HomeDir(&service.Viewer{Username: "admin"})
	workdir := filepath.Join(home, "apps", "web")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"apps": []map[string]any{{
			"name": "web", "type": "local", "command": "./web", "workdir": workdir, "port": 8080,
		}},
		"sites": []map[string]any{{
			"domains": []string{"example.com"}, "type": "proxy",
			"upstream": "127.0.0.1:8080", "httpsMode": "http",
		}},
	}

	// 未认证 → 401
	resp := e.do(t, http.MethodPost, "/api/v1/apply", map[string]any{"manifest": manifest, "dryRun": true}, "")
	expectEnvelope(t, resp, http.StatusUnauthorized)

	// dryRun → 200,plan 两条 create,applied=false
	resp = e.do(t, http.MethodPost, "/api/v1/apply", map[string]any{"manifest": manifest, "dryRun": true}, e.token)
	out := expectEnvelope(t, resp, http.StatusOK)
	data := out["data"].(map[string]any)
	if data["applied"] != false || len(data["plan"].([]any)) != 2 || len(data["results"].([]any)) != 0 {
		t.Fatalf("dryRun 响应不符: %v", data)
	}

	// 执行 → applied=true,results 全 ok;再执行全 noop
	for i, wantAction := range []string{"create", "noop"} {
		resp = e.do(t, http.MethodPost, "/api/v1/apply", map[string]any{"manifest": manifest}, e.token)
		out = expectEnvelope(t, resp, http.StatusOK)
		data = out["data"].(map[string]any)
		if data["applied"] != true {
			t.Fatalf("第 %d 次 apply 应 applied=true: %v", i, data)
		}
		for _, item := range data["plan"].([]any) {
			if item.(map[string]any)["action"] != wantAction {
				t.Fatalf("第 %d 次 apply plan 应全 %s: %v", i, wantAction, data["plan"])
			}
		}
	}

	// deploy 参数校验失败 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/deploy", map[string]any{
		"name": "svc", "source": map[string]any{"kind": "git"},
		"runtime": "go", "domain": "svc.example.com", "port": 18081,
	}, e.token)
	expectEnvelope(t, resp, http.StatusBadRequest)

	// deploy 合法(static)→ 202 {taskId}
	webroot := filepath.Join(home, "webroot")
	if err := os.MkdirAll(webroot, 0o755); err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodPost, "/api/v1/deploy", map[string]any{
		"name": "web", "source": map[string]any{"kind": "dir", "path": "webroot"},
		"runtime": "static", "domain": "web.example.com",
	}, e.token)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("deploy 应返回 202,实际 %d", resp.StatusCode)
	}
	var deployOut struct {
		Code int `json:"code"`
		Data struct {
			TaskID uint `json:"taskId"`
		} `json:"data"`
	}
	decode(t, resp, &deployOut)
	if deployOut.Code != 0 || deployOut.Data.TaskID == 0 {
		t.Fatalf("deploy 应返回 taskId: %+v", deployOut)
	}
	// 等异步任务收尾,避免清理临时目录时仍在写文件
	deadline := time.Now().Add(15 * time.Second)
	for {
		task, err := e.panel.Tasks.Get(deployOut.Data.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status == "success" {
			break
		}
		if task.Status == "failed" || task.Status == "canceled" || time.Now().After(deadline) {
			t.Fatalf("deploy 任务未成功: %s %s", task.Status, task.Error)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
