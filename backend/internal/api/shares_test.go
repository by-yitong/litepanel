package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- v0.7 资源共享 ----------

// shareSite 经 token 创建静态站点,返回站点响应与根目录名(挂载目录名)。
func shareCreateStaticSite(t *testing.T, e *env, token string, domain string) (int, string) {
	t.Helper()
	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{domain}, "type": "static", "httpsMode": "http",
	}, token)
	out := expectEnvelope(t, resp, 200)
	site, _ := out["data"].(map[string]any)["site"].(map[string]any)
	if site == nil {
		t.Fatal("创建站点应返回 site")
	}
	return int(site["id"].(float64)), site["root"].(string)
}

// shareGrant POST /shares 便捷封装。
func shareGrant(t *testing.T, e *env, token string, body map[string]any) (int, map[string]any) {
	t.Helper()
	resp := e.do(t, http.MethodPost, "/api/v1/shares", body, token)
	out := expectEnvelope(t, resp, 200)
	return int(out["data"].(map[string]any)["id"].(float64)), out["data"].(map[string]any)
}

// findSiteByID 从 GET /sites 响应里按 id 找站点。
func findSiteByID(t *testing.T, e *env, token string, id int) map[string]any {
	t.Helper()
	resp := e.do(t, http.MethodGet, "/api/v1/sites", nil, token)
	out := expectEnvelope(t, resp, 200)
	for _, raw := range out["data"].([]any) {
		item := raw.(map[string]any)
		if int(item["id"].(float64)) == id {
			return item
		}
	}
	return nil
}

// TestShareSiteGrantLifecycle alice 共享静态站点给 bob:授权 → bob 列表可见 shared/sharedPerms
// → alice 管理列表 → upsert 改权限 → 撤销后 bob 不再见。
func TestShareSiteGrantLifecycle(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, _ := createUserViaAPI(t, e, "bob")

	siteID, _ := shareCreateStaticSite(t, e, aliceToken, "alice.example.com")

	// bob 此前看不到 alice 的站点
	if item := findSiteByID(t, e, bobToken, siteID); item != nil {
		t.Fatal("共享前 bob 不应看到 alice 的站点")
	}

	// 授权 view+manage
	grantID, _ := shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": strconv.Itoa(siteID),
		"targetType": "user", "targetUsername": "bob",
		"perms": []string{"view", "manage"},
	})
	if grantID == 0 {
		t.Fatal("应返回授权 id")
	}

	// bob 列表可见,shared=true 且 sharedPerms 含 manage/view
	item := findSiteByID(t, e, bobToken, siteID)
	if item == nil {
		t.Fatal("共享后 bob 应看到 alice 的站点")
	}
	if item["shared"] != true || item["ownerUsername"] != "alice" {
		t.Fatalf("shared/ownerUsername 不符: %v", item)
	}
	perms, _ := item["sharedPerms"].([]any)
	if len(perms) != 2 || perms[0] != "view" || perms[1] != "manage" {
		t.Fatalf("sharedPerms 不符: %v", perms)
	}

	// bob 自己建的站点 sharedPerms 为 [](非 null)
	bobSite := createSiteBody(t, &env{ts: e.ts, token: bobToken}, map[string]any{
		"domains": []string{"bob.example.com"}, "type": "static", "httpsMode": "http",
	})
	if got, ok := bobSite["sharedPerms"].([]any); !ok || len(got) != 0 {
		t.Fatalf("归属行 sharedPerms 应为 [](非 null): %v", bobSite["sharedPerms"])
	}

	// bob 详情可见
	resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d", siteID), nil, bobToken)
	out := expectEnvelope(t, resp, 200)
	if detail := out["data"].(map[string]any); detail["shared"] != true {
		t.Fatalf("详情 shared 不符: %v", detail)
	}

	// alice 管理视角列表
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/shares?resourceType=site&resourceKey=%d", siteID), nil, aliceToken)
	out = expectEnvelope(t, resp, 200)
	grants := out["data"].([]any)
	if len(grants) != 1 {
		t.Fatalf("授权列表应只有 1 条: %v", grants)
	}
	g := grants[0].(map[string]any)
	if g["targetType"] != "user" || g["targetUsername"] != "bob" || g["perms"] != "view,manage" {
		t.Fatalf("授权字段不符: %v", g)
	}

	// upsert:同键再 POST 改为仅 view → perms 更新(id 不变)
	newID, _ := shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": strconv.Itoa(siteID),
		"targetType": "user", "targetUsername": "bob",
		"perms": []string{"view"},
	})
	if newID != grantID {
		t.Fatalf("upsert 应复用授权 id: got %d want %d", newID, grantID)
	}
	item = findSiteByID(t, e, bobToken, siteID)
	if perms := item["sharedPerms"].([]any); len(perms) != 1 || perms[0] != "view" {
		t.Fatalf("upsert 后 sharedPerms 应仅 view: %v", perms)
	}

	// 撤销 → bob 不再见(404)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/shares/%d", grantID), nil, aliceToken)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["ok"] != true {
		t.Fatal("撤销应返回 ok:true")
	}
	if item := findSiteByID(t, e, bobToken, siteID); item != nil {
		t.Fatal("撤销后 bob 不应再看到")
	}
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/sites/%d", siteID), nil, bobToken)
	expectEnvelope(t, resp, 404)
}

// TestShareToAll 共享给所有人:bob 与 carol 都可见,sharedPerms 一致。
func TestShareToAll(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, _ := createUserViaAPI(t, e, "bob")
	carolToken, _ := createUserViaAPI(t, e, "carol")

	siteID, _ := shareCreateStaticSite(t, e, aliceToken, "all.example.com")
	shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": strconv.Itoa(siteID),
		"targetType": "all", "perms": []string{"view"},
	})

	for _, token := range []string{bobToken, carolToken} {
		item := findSiteByID(t, e, token, siteID)
		if item == nil || item["shared"] != true {
			t.Fatalf("all 共享后应可见且 shared=true: %v", item)
		}
	}

	// alice 管理列表显示 targetType=all
	resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/shares?resourceType=site&resourceKey=%d", siteID), nil, aliceToken)
	out := expectEnvelope(t, resp, 200)
	if g := out["data"].([]any)[0].(map[string]any); g["targetType"] != "all" {
		t.Fatalf("targetType 应为 all: %v", g)
	}
}

// TestShareValidation 授权端点参数校验矩阵。
func TestShareValidation(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, _ := createUserViaAPI(t, e, "bob")

	siteID, _ := shareCreateStaticSite(t, e, aliceToken, "valid.example.com")
	key := strconv.Itoa(siteID)
	base := map[string]any{
		"resourceType": "site", "resourceKey": key,
		"targetType": "user", "targetUsername": "bob",
		"perms": []string{"view"},
	}
	post := func(mutate func(map[string]any)) map[string]any {
		body := map[string]any{}
		for k, v := range base {
			body[k] = v
		}
		mutate(body)
		resp := e.do(t, http.MethodPost, "/api/v1/shares", body, aliceToken)
		return expectEnvelope(t, resp, 400)
	}

	// 非法 perms / 空 perms / 非法 targetType / 未知用户 / 共享给自己 / 未知资源类型
	if out := post(func(b map[string]any) { b["perms"] = []string{"view", "root"} }); out["message"] != "权限值不合法: root" {
		t.Fatalf("非法权限文案不符: %v", out["message"])
	}
	if out := post(func(b map[string]any) { b["perms"] = []string{} }); out["message"] != "perms 不能为空" {
		t.Fatalf("空 perms 文案不符: %v", out["message"])
	}
	if out := post(func(b map[string]any) { b["targetType"] = "team" }); out["message"] != "targetType 不合法" {
		t.Fatalf("targetType 文案不符: %v", out["message"])
	}
	if out := post(func(b map[string]any) { b["targetUsername"] = "ghost" }); out["message"] != "用户不存在" {
		t.Fatalf("未知用户文案不符: %v", out["message"])
	}
	if out := post(func(b map[string]any) { b["targetUsername"] = "" }); out["message"] != "必须指定目标用户" {
		t.Fatalf("缺目标用户文案不符: %v", out["message"])
	}
	if out := post(func(b map[string]any) { b["targetUsername"] = "alice" }); out["message"] != "不能共享给自己" {
		t.Fatalf("共享给自己文案不符: %v", out["message"])
	}
	if out := post(func(b map[string]any) { b["resourceType"] = "vm" }); out["message"] != "资源类型不合法" {
		t.Fatalf("资源类型文案不符: %v", out["message"])
	}

	// 资源参数校验:非数字 siteKey → 400;未知站点 → 404;GET 缺参数 → 400
	resp := e.do(t, http.MethodPost, "/api/v1/shares", map[string]any{
		"resourceType": "site", "resourceKey": "abc", "targetType": "all", "perms": []string{"view"},
	}, aliceToken)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPost, "/api/v1/shares", map[string]any{
		"resourceType": "site", "resourceKey": "9999", "targetType": "all", "perms": []string{"view"},
	}, aliceToken)
	out := expectEnvelope(t, resp, 404)
	if out["message"] != "资源不存在或无权访问" {
		t.Fatalf("未知站点文案不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/shares", nil, aliceToken)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "资源类型不合法" {
		t.Fatalf("GET 缺参数文案不符: %v", out["message"])
	}

	// bob(非归属人)对 alice 的站点授权 → 404
	resp = e.do(t, http.MethodPost, "/api/v1/shares", map[string]any{
		"resourceType": "site", "resourceKey": key, "targetType": "all", "perms": []string{"view"},
	}, bobToken)
	out = expectEnvelope(t, resp, 404)
	if out["message"] != "资源不存在或无权访问" {
		t.Fatalf("非归属人文案不符: %v", out["message"])
	}
	// bob 撤销 alice 建的授权 → 404
	resp = e.do(t, http.MethodDelete, "/api/v1/shares/9999", nil, bobToken)
	expectEnvelope(t, resp, 404)

	// admin 可管理他人资源授权 + 撤销他人授权
	grantID, _ := shareGrant(t, e, e.token, map[string]any{
		"resourceType": "site", "resourceKey": key, "targetType": "user", "targetUsername": "bob",
		"perms": []string{"view"},
	})
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/shares/%d", grantID), nil, e.token)
	expectEnvelope(t, resp, 200)
}

// TestShareSitePermissionMatrix 站点操作权限矩阵:view 只读;manage 可改配置;
// delete 可删;未共享用户 404;删除站点级联清理授权。
func TestShareSitePermissionMatrix(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, _ := createUserViaAPI(t, e, "bob")
	carolToken, _ := createUserViaAPI(t, e, "carol")

	siteID, _ := shareCreateStaticSite(t, e, aliceToken, "matrix.example.com")
	key := strconv.Itoa(siteID)
	grant := func(perms ...string) {
		t.Helper()
		shareGrant(t, e, aliceToken, map[string]any{
			"resourceType": "site", "resourceKey": key,
			"targetType": "user", "targetUsername": "bob", "perms": perms,
		})
	}

	// --- 仅 view ---
	grant("view")
	sitePath := fmt.Sprintf("/api/v1/sites/%d", siteID)
	resp := e.do(t, http.MethodGet, sitePath, nil, bobToken)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodPut, sitePath, map[string]any{"remark": "改备注"}, bobToken)
	out := expectEnvelope(t, resp, 403)
	if out["message"] != "无权修改该站点" {
		t.Fatalf("view 改站点文案不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodPost, sitePath+"/operations", map[string]string{"operation": "disable"}, bobToken)
	out = expectEnvelope(t, resp, 403)
	if out["message"] != "无权修改该站点" {
		t.Fatalf("view 启停文案不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodDelete, sitePath, nil, bobToken)
	out = expectEnvelope(t, resp, 403)
	if out["message"] != "无权删除该站点" {
		t.Fatalf("view 删站点文案不符: %v", out["message"])
	}
	// 未共享用户 carol → 404(不泄露存在性)
	resp = e.do(t, http.MethodGet, sitePath, nil, carolToken)
	expectEnvelope(t, resp, 404)

	// --- 升级 manage:PUT 可改域名备注,启停可用,删除仍 403 ---
	grant("view", "manage")
	resp = e.do(t, http.MethodPut, sitePath, map[string]any{"remark": "bob 改的备注"}, bobToken)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["remark"] != "bob 改的备注" {
		t.Fatalf("manage 应可改备注: %v", out["data"])
	}
	resp = e.do(t, http.MethodPost, sitePath+"/operations", map[string]string{"operation": "disable"}, bobToken)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodDelete, sitePath, nil, bobToken)
	expectEnvelope(t, resp, 403)

	// --- 升级 delete:bob 删除成功,授权级联清理 ---
	grant("view", "manage", "delete")
	resp = e.do(t, http.MethodDelete, sitePath, nil, bobToken)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["ok"] != true {
		t.Fatal("delete 权限应可删除站点")
	}
	var count int64
	e.panel.DB.Model(&model.ShareGrant{}).Where("resource_type = ? AND resource_key = ?", "site", key).Count(&count)
	if count != 0 {
		t.Fatalf("站点删除后授权应级联清理,剩余 %d 条", count)
	}
}

// TestShareFilesMount 文件管理器挂载:bob 经 /home/bob/@shared/<owner>/<目录名> 查看 alice 的静态站
// 目录;只读 403;升级 manage 后可写;穿越 403;/shares/mine 返回挂载信息。
func TestShareFilesMount(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, _ := createUserViaAPI(t, e, "bob")

	siteID, root := shareCreateStaticSite(t, e, aliceToken, "mount.example.com")
	key := strconv.Itoa(siteID)
	mount := "/home/bob/@shared/alice/" + root[strings.LastIndex(root, "/")+1:]
	shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": key,
		"targetType": "user", "targetUsername": "bob", "perms": []string{"view"},
	})

	// 列目录:占位 index.html 可见,响应路径回译为挂载前缀
	resp := e.do(t, http.MethodGet, "/api/v1/files/list?path="+url.QueryEscape(mount), nil, bobToken)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	if data["path"] != mount {
		t.Fatalf("列表 path 应回译为挂载前缀: %v", data["path"])
	}
	found := false
	for _, raw := range data["entries"].([]any) {
		if raw.(map[string]any)["name"] == "index.html" {
			found = true
		}
	}
	if !found {
		t.Fatalf("挂载目录应含占位 index.html: %v", data["entries"])
	}

	// 只读:写内容 / mkdir / 上传目录 → 403 该目录为只读共享
	resp = e.do(t, http.MethodPut, "/api/v1/files/content", map[string]any{
		"path": mount + "/new.txt", "content": "x",
	}, bobToken)
	out = expectEnvelope(t, resp, 403)
	if out["message"] != "该目录为只读共享" {
		t.Fatalf("只读写内容文案不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodPost, "/api/v1/files/mkdir", map[string]any{"path": mount + "/sub"}, bobToken)
	out = expectEnvelope(t, resp, 403)
	if out["message"] != "该目录为只读共享" {
		t.Fatalf("只读 mkdir 文案不符: %v", out["message"])
	}

	// 穿越出挂载 → 403 路径超出可用范围
	resp = e.do(t, http.MethodGet, "/api/v1/files/list?path="+url.QueryEscape(mount+"/../../.."), nil, bobToken)
	out = expectEnvelope(t, resp, 403)
	if out["message"] != "路径超出可用范围" {
		t.Fatalf("挂载穿越文案不符: %v", out["message"])
	}

	// /shares/mine:view 阶段 mountPrefix/writable=false
	resp = e.do(t, http.MethodGet, "/api/v1/shares/mine", nil, bobToken)
	out = expectEnvelope(t, resp, 200)
	items := out["data"].([]any)
	if len(items) != 1 {
		t.Fatalf("bob 应有 1 条授权: %v", items)
	}
	mine := items[0].(map[string]any)
	if mine["resourceName"] != "mount.example.com" || mine["ownerUsername"] != "alice" {
		t.Fatalf("mine 资源名/归属不符: %v", mine)
	}
	if mine["mountPrefix"] != mount || mine["writable"] != false {
		t.Fatalf("mine 挂载信息不符: %v", mine)
	}

	// alice 升级 manage → bob mkdir 成功,writable=true
	shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": key,
		"targetType": "user", "targetUsername": "bob", "perms": []string{"view", "manage"},
	})
	resp = e.do(t, http.MethodPost, "/api/v1/files/mkdir", map[string]any{"path": mount + "/sub"}, bobToken)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodGet, "/api/v1/shares/mine", nil, bobToken)
	out = expectEnvelope(t, resp, 200)
	if mine := out["data"].([]any)[0].(map[string]any); mine["writable"] != true {
		t.Fatalf("升级 manage 后 writable 应为 true: %v", mine)
	}

	// bob 自己的牢笼不受挂载影响:自身根目录内照常可写
	resp = e.do(t, http.MethodPost, "/api/v1/files/mkdir", map[string]any{"path": "/own-dir"}, bobToken)
	expectEnvelope(t, resp, 200)
}

// TestUserOptions GET /users/options:普通用户 200,含 username/role,不含禁用用户。
func TestUserOptions(t *testing.T) {
	e := newEnv(t)
	bobToken, bobID := createUserViaAPI(t, e, "bob")

	resp := e.do(t, http.MethodGet, "/api/v1/users/options", nil, bobToken)
	out := expectEnvelope(t, resp, 200)
	users := out["data"].(map[string]any)["users"].([]any)
	if len(users) != 2 {
		t.Fatalf("应有 admin+bob 两项: %v", users)
	}
	first := users[0].(map[string]any)
	if first["username"] != "admin" || first["role"] != "admin" {
		t.Fatalf("首项应为 admin: %v", first)
	}
	second := users[1].(map[string]any)
	if second["username"] != "bob" || second["role"] != "user" {
		t.Fatalf("第二项应为 bob: %v", second)
	}

	// 禁用用户不出现在选项中
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", bobID), map[string]string{"status": "disabled"}, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodGet, "/api/v1/users/options", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if users := out["data"].(map[string]any)["users"].([]any); len(users) != 1 {
		t.Fatalf("禁用后应只剩 admin: %v", users)
	}
}
