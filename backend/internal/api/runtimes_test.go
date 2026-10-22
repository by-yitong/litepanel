package api_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"litepanel/internal/model"
)

// TestRuntimeUnlinkEndpoint POST /runtimes/:id/unlink:软链删除、is_default 清空、404、403、审计。
func TestRuntimeUnlinkEndpoint(t *testing.T) {
	e := newEnv(t)

	// 注入 ready php 运行环境与默认软链
	rt := model.Runtime{
		Name: "php", Version: "7.4", Status: model.RuntimeStatusReady,
		InstallPath: "/tmp/php74", BinPath: "/tmp/php74/bin/php", IsDefault: true,
	}
	if err := e.panel.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(e.panel.Cfg.DataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(binDir, "php")
	if err := os.Symlink(rt.BinPath, link); err != nil {
		t.Fatal(err)
	}

	// 普通用户 → 403
	userToken, _ := createUserViaAPI(t, e, "alice")
	resp := e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/runtimes/%d/unlink", rt.ID), nil, userToken)
	expectEnvelope(t, resp, 403)

	// 未知 id → 404
	resp = e.do(t, http.MethodPost, "/api/v1/runtimes/9999/unlink", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 正常 unlink → 200 返回 runtime,isDefault=false
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/runtimes/%d/unlink", rt.ID), nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	if data["isDefault"] != false {
		t.Fatalf("isDefault 应为 false: %v", data["isDefault"])
	}

	// 软链已删除,库内 is_default 已清空
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("dataDir/bin/php 软链应已删除: %v", err)
	}
	var latest model.Runtime
	if err := e.panel.DB.First(&latest, rt.ID).Error; err != nil {
		t.Fatal(err)
	}
	if latest.IsDefault {
		t.Fatal("库内 is_default 应已清空")
	}

	// 审计记录 runtime.unlink
	var logs []model.AuditLog
	e.panel.DB.Where("action = ?", "runtime.unlink").Find(&logs)
	if len(logs) != 1 {
		t.Fatalf("应记录 1 条 runtime.unlink 审计,实际 %d", len(logs))
	}
}

// TestRuntimeReinstallEndpoint POST /runtimes/:id/reinstall:error 状态一键重跑安装任务。
// 安装分支用未知 name 让 URL 解析秒失败(不触真实网络),据此轮询断言任务确实执行且失败落回 error。
func TestRuntimeReinstallEndpoint(t *testing.T) {
	e := newEnv(t)

	rt := model.Runtime{
		Name: "cobol", Version: "1.0", Status: model.RuntimeStatusError,
		Message: "下载失败: 连接超时",
	}
	if err := e.panel.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	ready := model.Runtime{
		Name: "node", Version: "22", Status: model.RuntimeStatusReady,
		InstallPath: "/tmp/node22", BinPath: "/tmp/node22/bin/node",
	}
	if err := e.panel.DB.Create(&ready).Error; err != nil {
		t.Fatal(err)
	}

	// 普通用户 → 403
	userToken, _ := createUserViaAPI(t, e, "alice")
	resp := e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/runtimes/%d/reinstall", rt.ID), nil, userToken)
	expectEnvelope(t, resp, 403)

	// 未知 id → 404
	resp = e.do(t, http.MethodPost, "/api/v1/runtimes/9999/reinstall", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 非 error 状态 → 400
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/runtimes/%d/reinstall", ready.ID), nil, e.token)
	expectEnvelope(t, resp, 400)

	// error 状态 → 200:status 置回 installing 并返回 taskId
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/runtimes/%d/reinstall", rt.ID), nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	taskID, _ := data["taskId"].(float64)
	if taskID <= 0 {
		t.Fatalf("应返回有效 taskId: %v", data["taskId"])
	}
	rtMap, _ := data["runtime"].(map[string]any)
	if rtMap["status"] != model.RuntimeStatusInstalling {
		t.Fatalf("status 应为 installing: %v", rtMap["status"])
	}

	// 异步任务执行(未知 name → URL 解析失败):轮询至状态回 error,证明任务确实跑过
	deadline := time.Now().Add(10 * time.Second)
	for {
		var latest model.Runtime
		if err := e.panel.DB.First(&latest, rt.ID).Error; err != nil {
			t.Fatal(err)
		}
		if latest.Status == model.RuntimeStatusError {
			if latest.Message == "" {
				t.Fatal("重装失败后 message 应写回错误信息")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("10s 内安装任务未收敛到 error,当前: %s", latest.Status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	var task model.Task
	if err := e.panel.DB.First(&task, int(taskID)).Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != model.TaskStatusFailed || task.Type != model.TaskTypeRuntimeInstall {
		t.Fatalf("任务应为失败的 runtime_install,实际: %s %s", task.Type, task.Status)
	}

	// 审计记录 runtime.reinstall(仅成功的 200 调用入审计)
	var logs []model.AuditLog
	e.panel.DB.Where("action = ?", "runtime.reinstall").Find(&logs)
	if len(logs) != 1 {
		t.Fatalf("应记录 1 条 runtime.reinstall 审计,实际 %d", len(logs))
	}
}
