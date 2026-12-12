package api_test

import (
	"net/http"
	"testing"
	"time"

	"litepanel/internal/model"
)

// waitStoreSourceStatus 轮询应用源行直到 status 退出 syncing(或超时)。
func waitStoreSourceStatus(t *testing.T, e *env, id uint) model.StoreSource {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var row model.StoreSource
	for time.Now().Before(deadline) {
		if err := e.panel.DB.First(&row, id).Error; err == nil && row.Status != model.StoreSourceStatusSyncing {
			return row
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("应用源 %d 状态超时仍为 syncing", id)
	return row
}

func TestStoreSourcesAPI(t *testing.T) {
	e := newEnv(t)

	// 普通用户 → 403
	bToken, _ := createUserViaAPI(t, e, "bob")
	resp := e.do(t, http.MethodGet, "/api/v1/admin/store/sources", nil, bToken)
	expectEnvelope(t, resp, 403)

	// 空列表
	resp = e.do(t, http.MethodGet, "/api/v1/admin/store/sources", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	if items, ok := body["data"].([]any); !ok || len(items) != 0 {
		t.Fatalf("初始列表应为空数组: %v", body["data"])
	}

	// 校验:名称缺失 / 非 http(s) 地址 → 400
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/sources",
		map[string]any{"name": "", "gitUrl": "https://x.git"}, e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/sources",
		map[string]any{"name": "源", "gitUrl": "git@github.com:o/r.git"}, e.token)
	expectEnvelope(t, resp, 400)

	// 创建 → 201,branch 默认 main,全字段返回(地址用不可达端口,后续同步快速失败)
	badURL := "http://127.0.0.1:1/nonexistent.git"
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/sources",
		map[string]any{"name": "官方源", "gitUrl": badURL}, e.token)
	out := expectCreated(t, resp)
	src, _ := out["data"].(map[string]any)
	if src["branch"] != "main" || src["gitUrl"] != badURL {
		t.Fatalf("创建结果不符: %v", src)
	}
	for _, key := range []string{"id", "name", "gitUrl", "branch", "status", "message", "imported", "skipped", "lastSyncAt"} {
		if _, ok := src[key]; !ok {
			t.Fatalf("源响应缺少字段 %s: %v", key, src)
		}
	}
	sourceID, _ := src["id"].(float64)

	// 创建审计记录
	var audits int64
	e.panel.DB.Model(&model.AuditLog{}).Where("action = ?", "store.source.create").Count(&audits)
	if audits == 0 {
		t.Fatal("创建应用源应写审计日志")
	}

	// 删除不存在 → 404
	resp = e.do(t, http.MethodDelete, "/api/v1/admin/store/sources/999", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 同步不存在 → 404
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/sources/999/sync", nil, e.token)
	expectEnvelope(t, resp, 404)

	// 同步中(手工塞 running 任务)→ 409
	id := uint(sourceID)
	if err := e.panel.DB.Create(&model.Task{Type: model.TaskTypeStoreSync, Status: model.TaskStatusRunning,
		TargetType: "store", TargetID: &id}).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/sources/1/sync", nil, e.token)
	expectEnvelope(t, resp, 409)
	e.panel.DB.Where("type = ? AND status = ?", model.TaskTypeStoreSync, model.TaskStatusRunning).Delete(&model.Task{})

	// 同步 → 202 {taskId};git 不可达,任务失败但源状态落 error(带 message)
	resp = e.do(t, http.MethodPost, "/api/v1/admin/store/sources/1/sync", nil, e.token)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("同步应返回 202,实际 %d", resp.StatusCode)
	}
	var acceptedBody map[string]any
	decode(t, resp, &acceptedBody)
	if code, _ := acceptedBody["code"].(float64); code != 0 {
		t.Fatalf("202 envelope code 应为 0: %v", acceptedBody)
	}
	data, _ := acceptedBody["data"].(map[string]any)
	if taskID, _ := data["taskId"].(float64); taskID <= 0 {
		t.Fatalf("应返回 taskId: %v", data)
	}
	row := waitStoreSourceStatus(t, e, 1)
	if row.Status != model.StoreSourceStatusError || row.Message == "" {
		t.Fatalf("不可达仓库同步后源应为 error 且带 message: %+v", row)
	}

	// 删除 → 200;已导入目录条目保留不动(此处无导入,仅验证删源)
	resp = e.do(t, http.MethodDelete, "/api/v1/admin/store/sources/1", nil, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodGet, "/api/v1/admin/store/sources", nil, e.token)
	body = expectEnvelope(t, resp, 200)
	if items, _ := body["data"].([]any); len(items) != 0 {
		t.Fatalf("删除后列表应为空: %v", items)
	}
}

// TestStoreAdminSourceFieldIgnored 上一卡遗留断言:载荷中的 source 字段不生效——
// 创建恒为 manual,更新保留原值(builtin/manual 均不受影响)。
func TestStoreAdminSourceFieldIgnored(t *testing.T) {
	e := newEnv(t)

	// 创建时伪造 source=builtin → 落库恒为 manual
	body := adminAppBody("src-ignored")
	body["source"] = "builtin"
	resp := e.do(t, http.MethodPost, "/api/v1/admin/store/apps", body, e.token)
	out := expectCreated(t, resp)
	def, _ := out["data"].(map[string]any)
	if def["source"] != "manual" {
		t.Fatalf("创建时 source 应强制 manual: %v", def["source"])
	}

	// 更新时伪造 source=import → 保留 manual
	update := adminAppBody("")
	delete(update, "appKey")
	update["source"] = "import"
	resp = e.do(t, http.MethodPut, "/api/v1/admin/store/apps/src-ignored", update, e.token)
	body2 := expectEnvelope(t, resp, 200)
	def, _ = body2["data"].(map[string]any)
	if def["source"] != "manual" {
		t.Fatalf("更新 manual 条目应保留 manual: %v", def["source"])
	}

	// 更新 builtin(gitea)时伪造 source=manual → 保留 builtin
	resp = e.do(t, http.MethodPut, "/api/v1/admin/store/apps/gitea", update, e.token)
	body3 := expectEnvelope(t, resp, 200)
	def, _ = body3["data"].(map[string]any)
	if def["source"] != "builtin" {
		t.Fatalf("更新 builtin 条目应保留 builtin: %v", def["source"])
	}

	// 库表层面锁行为(绕过 API 不可能携带 source,直接断言 service 载荷无该字段)
	var row model.StoreApp
	if err := e.panel.DB.Where("app_key = ?", "src-ignored").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Source != model.StoreSourceManual {
		t.Fatalf("库表 source 应为 manual: %s", row.Source)
	}
}
