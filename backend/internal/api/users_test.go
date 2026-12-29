package api_test

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// ---------- v0.5 多用户 ----------

// createUserViaAPI 经 admin 创建普通用户并返回其 token 与 id。
func createUserViaAPI(t *testing.T, e *env, username string) (string, int) {
	t.Helper()
	resp := e.do(t, http.MethodPost, "/api/v1/users", map[string]string{
		"username": username, "password": "passw0rd123", "role": "user",
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	id := int(data["id"].(float64))

	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": username, "password": "passw0rd123",
	}, "")
	out = expectEnvelope(t, resp, 200)
	token, _ := out["data"].(map[string]any)["token"].(string)
	if token == "" {
		t.Fatalf("用户 %s 登录失败", username)
	}
	return token, id
}

// TestMultiUserIsolation 普通用户 B 看不到 A(admin)的 apps/sites/tasks,按 id 访问 → 404。
func TestMultiUserIsolation(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "bob")

	// A(admin)建应用与站点
	aApp := createLocalApp(t, e, "admin-app", "sleep 30", t.TempDir())
	aAppID := int(aApp["id"].(float64))
	aSite := createSiteBody(t, e, map[string]any{
		"domains": []string{"admin.example.com"}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "auto",
	})
	aSiteID := int(aSite["id"].(float64))
	// A 名下的任务(直接经 TaskManager 造一条归属 admin 的记录)
	adminViewer := &service.Viewer{ID: 1, Username: "admin", Role: "admin", IsAdmin: true}
	aTask, err := e.panel.Tasks.CreateFor(adminViewer, "dependency", "admin 的任务", "runtime", nil)
	if err != nil {
		t.Fatalf("造 admin 任务失败: %v", err)
	}

	// B 建自己的应用与站点
	bDo := func(method, path string, body any) map[string]any {
		resp := e.do(t, method, path, body, bToken)
		return expectEnvelope(t, resp, 200)
	}
	bApp := bDo(http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "bob-app", "mode": "local", "command": "sleep 30", "workdir": t.TempDir(),
	})["data"].(map[string]any)["app"].(map[string]any)
	bAppID := int(bApp["id"].(float64))
	if v, ok := bApp["ownerId"].(float64); !ok || int(v) != 2 {
		t.Fatalf("B 的应用 ownerId 应为 2: %v", bApp["ownerId"])
	}
	if bApp["ownerUsername"] != "bob" {
		t.Fatalf("B 的应用 ownerUsername 应为 bob: %v", bApp["ownerUsername"])
	}
	bSite := bDo(http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"bob.example.com"}, "type": "proxy", "upstream": "127.0.0.1:2", "httpsMode": "auto",
	})["data"].(map[string]any)["site"].(map[string]any)
	if v, ok := bSite["ownerUsername"].(string); !ok || v != "bob" {
		t.Fatalf("B 的站点 ownerUsername 应为 bob: %v", bSite["ownerUsername"])
	}

	// B 的列表只含自己的资源
	resp := e.do(t, http.MethodGet, "/api/v1/apps", nil, bToken)
	out := expectEnvelope(t, resp, 200)
	if items := out["data"].([]any); len(items) != 1 || int(items[0].(map[string]any)["id"].(float64)) != bAppID {
		t.Fatalf("B 应用列表应只有 1 项(自己的): %v", out["data"])
	}
	resp = e.do(t, http.MethodGet, "/api/v1/sites", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	if items := out["data"].([]any); len(items) != 1 {
		t.Fatalf("B 站点列表应只有 1 项: %v", out["data"])
	}

	// B 按 id 访问 A 的资源 → 404(不泄露存在性)
	for _, path := range []string{
		fmt.Sprintf("/api/v1/apps/%d", aAppID),
		fmt.Sprintf("/api/v1/apps/%d/logs", aAppID),
		fmt.Sprintf("/api/v1/sites/%d", aSiteID),
		fmt.Sprintf("/api/v1/tasks/%d", aTask.ID),
		fmt.Sprintf("/api/v1/tasks/%d/logs", aTask.ID),
	} {
		resp = e.do(t, http.MethodGet, path, nil, bToken)
		if resp.StatusCode != 404 {
			t.Fatalf("B 访问 %s 应 404,实际 %d", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
	// B 操作 A 的应用/站点 → 404
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/apps/%d/operations", aAppID), map[string]string{"operation": "stop"}, bToken)
	expectEnvelope(t, resp, 404)
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/sites/%d/operations", aSiteID), map[string]string{"operation": "disable"}, bToken)
	expectEnvelope(t, resp, 404)
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/sites/%d", aSiteID), nil, bToken)
	expectEnvelope(t, resp, 404)
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/tasks/%d/cancel", aTask.ID), nil, bToken)
	expectEnvelope(t, resp, 404)

	// B 的任务列表不含 A 的任务
	resp = e.do(t, http.MethodGet, "/api/v1/tasks", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	for _, raw := range out["data"].(map[string]any)["items"].([]any) {
		if int(raw.(map[string]any)["id"].(float64)) == int(aTask.ID) {
			t.Fatal("B 的任务列表不应包含 admin 的任务")
		}
	}

	// admin 仍可见全部
	resp = e.do(t, http.MethodGet, "/api/v1/apps", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if items := out["data"].([]any); len(items) != 2 {
		t.Fatalf("admin 应用列表应含全部 2 项: %v", out["data"])
	}
}

// TestAppNamePerUserUnique 应用名每用户内唯一:跨用户同名可共存,同用户同名 400。
func TestAppNamePerUserUnique(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "carol")

	workdir := t.TempDir()
	createLocalApp(t, e, "shared-name", "sleep 5", workdir) // admin 建同名

	resp := e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "shared-name", "mode": "local", "command": "sleep 5", "workdir": workdir,
	}, bToken)
	out := expectEnvelope(t, resp, 200)
	if app := out["data"].(map[string]any)["app"].(map[string]any); app["ownerUsername"] != "carol" {
		t.Fatalf("归属不符: %v", app)
	}

	// 同用户同名 → 400 固定文案
	resp = e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "shared-name", "mode": "local", "command": "sleep 5", "workdir": workdir,
	}, bToken)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "应用名称已存在: shared-name" {
		t.Fatalf("重名文案不符: %v", out["message"])
	}
}

// TestSiteDomainGlobalUnique 域名跨用户仍全局唯一。
func TestSiteDomainGlobalUnique(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "dave")

	createSiteBody(t, e, map[string]any{
		"domains": []string{"shared.example.com"}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "auto",
	})
	resp := e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"shared.example.com"}, "type": "proxy", "upstream": "127.0.0.1:2", "httpsMode": "auto",
	}, bToken)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "域名已被站点 1 使用: shared.example.com" {
		t.Fatalf("跨用户域名冲突文案不符: %v", out["message"])
	}
}

// TestAdminOnlyGating 普通用户调 admin-only 接口 → 403 需要管理员权限;
// v0.6:文件/计划任务/终端/容器/库操作/防火墙状态对普通用户开放(隔离在各自测试覆盖)。
func TestAdminOnlyGating(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "erin")

	adminOnly := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/system/info"},
		{http.MethodGet, "/api/v1/settings"},
		{http.MethodGet, "/api/v1/runtimes/remote?name=node"},
		{http.MethodPost, "/api/v1/runtimes"},
		{http.MethodPost, "/api/v1/websites/install"},
		{http.MethodPost, "/api/v1/websites/operations"},
		{http.MethodGet, "/api/v1/websites/logs"},
		{http.MethodGet, "/api/v1/websites/config"},
		{http.MethodPost, "/api/v1/websites/php-fpm/operations"},
		{http.MethodGet, "/api/v1/websites/php-fpm/logs"},
		{http.MethodGet, "/api/v1/users"},
		{http.MethodPost, "/api/v1/users"},
		{http.MethodPost, "/api/v1/db/servers"},
		{http.MethodPost, "/api/v1/db/servers/1/test"},
		{http.MethodPost, "/api/v1/db/servers/1/query"},
		{http.MethodPost, "/api/v1/firewall/enable"},
		{http.MethodPost, "/api/v1/firewall/rules"},
	}
	for _, tc := range adminOnly {
		resp := e.do(t, tc.method, tc.path, map[string]string{"operation": "start"}, bToken)
		out := expectEnvelope(t, resp, 403)
		if out["message"] != "需要管理员权限" {
			t.Fatalf("%s %s 应 403 需要管理员权限,实际: %v", tc.method, tc.path, out["message"])
		}
	}

	// 所有人可用:runtimes 列表 / websites 状态 / php-fpm 状态 / dashboard/mine / store;
	// v0.6 开放:文件列表(路径会被 jail 翻译)/ 计划任务 / 库服务器列表 / 容器 / 防火墙状态;
	// v0.7 开放:共享授权视角(/shares/mine)与用户选项(/users/options);
	// v0.7.3 开放:系统指标(/dashboard/overview,只读)
	for _, path := range []string{"/api/v1/runtimes", "/api/v1/websites/status", "/api/v1/websites/php-fpm/status", "/api/v1/dashboard/mine", "/api/v1/dashboard/overview", "/api/v1/store/apps", "/api/v1/files/list?path=/", "/api/v1/crons", "/api/v1/db/servers", "/api/v1/containers", "/api/v1/firewall/status", "/api/v1/users/options", "/api/v1/shares/mine"} {
		resp := e.do(t, http.MethodGet, path, nil, bToken)
		expectEnvelope(t, resp, 200)
	}

	// v0.7:POST /shares 对普通用户开放(空 body → 400 参数校验,而非 403/404)
	resp := e.do(t, http.MethodPost, "/api/v1/shares", map[string]string{}, bToken)
	out := expectEnvelope(t, resp, 400)
	if out["message"] != "资源类型不合法" {
		t.Fatalf("空 body 共享应 400 资源类型不合法,实际: %v", out["message"])
	}
}

// TestDisabledUserTokenInvalid 禁用用户:旧令牌立即 401,登录 401 账号已被禁用;启用后恢复。
func TestDisabledUserTokenInvalid(t *testing.T) {
	e := newEnv(t)
	cToken, cID := createUserViaAPI(t, e, "frank")

	resp := e.do(t, http.MethodGet, "/api/v1/apps", nil, cToken)
	expectEnvelope(t, resp, 200)

	// admin 禁用
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", cID), map[string]string{"status": "disabled"}, e.token)
	expectEnvelope(t, resp, 200)

	resp = e.do(t, http.MethodGet, "/api/v1/apps", nil, cToken)
	out := expectEnvelope(t, resp, 401)
	if out["message"] != "账号已被禁用" {
		t.Fatalf("禁用后旧令牌应 401 账号已被禁用,实际: %v", out["message"])
	}
	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "frank", "password": "passw0rd123"}, "")
	out = expectEnvelope(t, resp, 401)
	if out["message"] != "账号已被禁用" {
		t.Fatalf("禁用后登录应 401 账号已被禁用,实际: %v", out["message"])
	}

	// 重新启用后可登录
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", cID), map[string]string{"status": "enabled"}, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "frank", "password": "passw0rd123"}, "")
	expectEnvelope(t, resp, 200)
}

// TestUsersCRUDAndAuthMe 用户管理 CRUD + /auth/me 角色返回。
func TestUsersCRUDAndAuthMe(t *testing.T) {
	e := newEnv(t)

	// me:admin
	resp := e.do(t, http.MethodGet, "/api/v1/auth/me", nil, e.token)
	out := expectEnvelope(t, resp, 200)
	me := out["data"].(map[string]any)
	if me["role"] != "admin" || me["id"] != float64(1) || me["username"] != "admin" {
		t.Fatalf("auth/me 应返回 {id,username,role}: %v", me)
	}

	// 创建:重名 400 / 弱密码 400 / 非法角色 400
	resp = e.do(t, http.MethodPost, "/api/v1/users", map[string]string{"username": "gina", "password": "short", "role": "user"}, e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodPost, "/api/v1/users", map[string]string{"username": "admin", "password": "passw0rd123", "role": "user"}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "用户名已存在: admin" {
		t.Fatalf("重名文案不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodPost, "/api/v1/users", map[string]string{"username": "gina", "password": "passw0rd123", "role": "root"}, e.token)
	expectEnvelope(t, resp, 400)

	// 创建成功:列表含计数
	resp = e.do(t, http.MethodPost, "/api/v1/users", map[string]string{"username": "gina", "password": "passw0rd123", "role": "user"}, e.token)
	out = expectEnvelope(t, resp, 200)
	created := out["data"].(map[string]any)
	ginaID := int(created["id"].(float64))
	if created["role"] != "user" || created["status"] != "enabled" {
		t.Fatalf("创建返回不符: %v", created)
	}

	workdir := t.TempDir()
	ginaApp := e.do(t, http.MethodPost, "/api/v1/apps", map[string]any{
		"name": "gina-app", "mode": "local", "command": "sleep 30", "workdir": workdir,
	}, func() string {
		resp := e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "gina", "password": "passw0rd123"}, "")
		out := expectEnvelope(t, resp, 200)
		return out["data"].(map[string]any)["token"].(string)
	}())
	expectEnvelope(t, ginaApp, 200)

	resp = e.do(t, http.MethodGet, "/api/v1/users", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	items := out["data"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["username"] != "admin" {
		t.Fatalf("用户列表应按 id 升序含 2 人: %v", items)
	}
	gina := items[1].(map[string]any)
	if gina["appCount"] != float64(1) || gina["siteCount"] != float64(0) {
		t.Fatalf("gina 计数不符: %v", gina)
	}

	// 重置密码 + 改角色
	resp = e.do(t, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", ginaID), map[string]string{"password": "newpass12345"}, e.token)
	expectEnvelope(t, resp, 200)
	resp = e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "gina", "password": "newpass12345"}, "")
	expectEnvelope(t, resp, 200)

	// 自保护:admin 禁用/降级自己 → 400
	resp = e.do(t, http.MethodPut, "/api/v1/users/1", map[string]string{"status": "disabled"}, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "不能禁用或降级当前登录的管理员" {
		t.Fatalf("自保护文案不符: %v", out["message"])
	}
	resp = e.do(t, http.MethodPut, "/api/v1/users/1", map[string]string{"role": "user"}, e.token)
	expectEnvelope(t, resp, 400)
	resp = e.do(t, http.MethodDelete, "/api/v1/users/1", nil, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "不能删除当前登录用户" {
		t.Fatalf("删除自己文案不符: %v", out["message"])
	}

	// 删除保护:gina 名下有应用 → 400
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/users/%d", ginaID), nil, e.token)
	out = expectEnvelope(t, resp, 400)
	if out["message"] != "该用户名下仍有 1 个应用、0 个站点,请先清理后再删除" {
		t.Fatalf("删除保护文案不符: %v", out["message"])
	}
}

// TestDashboardMine 个人概览计数。
func TestDashboardMine(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "hana")

	// B:2 应用(1 running)+ 1 站点
	bEnv := &env{ts: e.ts, token: bToken}
	app1 := createLocalApp(t, bEnv, "h1", "sleep 30", t.TempDir())
	app2 := createLocalApp(t, bEnv, "h2", "sleep 30", t.TempDir())
	operateApp(t, bEnv, int(app1["id"].(float64)), "start")
	createSiteBody(t, bEnv, map[string]any{
		"domains": []string{"hana.example.com"}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "auto",
	})
	// admin 自己也有应用,不计入 B
	createLocalApp(t, e, "admin-extra", "sleep 30", t.TempDir())

	resp := e.do(t, http.MethodGet, "/api/v1/dashboard/mine", nil, bToken)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	if data["username"] != "hana" {
		t.Fatalf("mine username 不符: %v", data)
	}
	counts := data["counts"].(map[string]any)
	if counts["apps"] != float64(2) {
		t.Fatalf("mine apps 应为 2: %v", counts)
	}
	if counts["appsRunning"] != float64(1) {
		t.Fatalf("mine appsRunning 应为 1: %v", counts)
	}
	if counts["sites"] != float64(1) {
		t.Fatalf("mine sites 应为 1: %v", counts)
	}
	operateApp(t, bEnv, int(app2["id"].(float64)), "stop")
}

// TestDashboardMineCounts v0.7.2 mine 新增计数:bob 的计划任务/库归属行/收到的站点共享;
// admin 视角 shared* 恒 0 且 crons/databases 走全量。无 Docker 守护进程,containers 恒 0。
func TestDashboardMineCounts(t *testing.T) {
	e := newEnv(t)
	aliceToken, _ := createUserViaAPI(t, e, "alice")
	bobToken, bobID := createUserViaAPI(t, e, "bob")

	// bob 建计划任务
	resp := e.do(t, http.MethodPost, "/api/v1/crons", map[string]any{
		"name": "每日备份", "spec": "30 3 * * *", "type": "shell", "command": "echo hi", "enabled": false,
	}, bobToken)
	expectEnvelope(t, resp, 200)

	// admin 建数据库服务器;bob 的库归属行直接落库(测试环境无真实 MySQL,建库接口需连库)
	resp = e.do(t, http.MethodPost, "/api/v1/db/servers", map[string]any{
		"name": "mysql-main", "kind": "remote", "host": "127.0.0.1", "port": 3306,
		"username": "root", "password": "root-pass",
	}, e.token)
	out := expectEnvelope(t, resp, 200)
	serverID := int(out["data"].(map[string]any)["server"].(map[string]any)["id"].(float64))
	if err := e.panel.DB.Create(&model.DbDatabase{
		ServerID: uint(serverID), Name: "bob_blog", UserID: uint(bobID),
	}).Error; err != nil {
		t.Fatalf("造 bob 库归属行失败: %v", err)
	}

	// alice 建站点共享给 bob
	siteID, _ := shareCreateStaticSite(t, e, aliceToken, "mine-share.example.com")
	shareGrant(t, e, aliceToken, map[string]any{
		"resourceType": "site", "resourceKey": strconv.Itoa(siteID),
		"targetType": "user", "targetUsername": "bob", "perms": []string{"view"},
	})

	// bob 视角:5 项新计数
	resp = e.do(t, http.MethodGet, "/api/v1/dashboard/mine", nil, bobToken)
	out = expectEnvelope(t, resp, 200)
	counts := out["data"].(map[string]any)["counts"].(map[string]any)
	for _, c := range []struct {
		key  string
		want float64
	}{
		{"crons", 1}, {"databases", 1}, {"containers", 0},
		{"sharedSites", 1}, {"sharedContainers", 0},
	} {
		if counts[c.key] != c.want {
			t.Fatalf("bob mine %s 应为 %v: %v", c.key, c.want, counts)
		}
	}

	// admin 视角:shared* 恒 0;crons/databases 为全量(bob 名下的也计入)
	resp = e.do(t, http.MethodGet, "/api/v1/dashboard/mine", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	adminCounts := out["data"].(map[string]any)["counts"].(map[string]any)
	if adminCounts["sharedSites"] != float64(0) || adminCounts["sharedContainers"] != float64(0) {
		t.Fatalf("admin shared* 应恒 0: %v", adminCounts)
	}
	if adminCounts["crons"] != float64(1) || adminCounts["databases"] != float64(1) {
		t.Fatalf("admin crons/databases 应为全量计数: %v", adminCounts)
	}
}

// TestLogsScopeAndAudit /logs 归属与过滤;应用/站点/用户操作后审计记录存在。
func TestLogsScopeAndAudit(t *testing.T) {
	e := newEnv(t)
	bToken, bID := createUserViaAPI(t, e, "ivan")

	// B 创建 + 启停站点(产生 site.create / site.disable 审计)
	bEnv := &env{ts: e.ts, token: bToken}
	site := createSiteBody(t, bEnv, map[string]any{
		"domains": []string{"ivan.example.com"}, "type": "proxy", "upstream": "127.0.0.1:1", "httpsMode": "auto",
	})
	resp := e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/sites/%d/operations", int(site["id"].(float64))), map[string]string{"operation": "disable"}, bToken)
	expectEnvelope(t, resp, 200)
	// admin 也有操作(建用户)
	createUserViaAPI(t, e, "jack")

	// B 只见自己的记录(v0.13 起 B 的登录也产生 auth.login 审计,共 3 条)
	resp = e.do(t, http.MethodGet, "/api/v1/logs", nil, bToken)
	out := expectEnvelope(t, resp, 200)
	data := out["data"].(map[string]any)
	items := data["items"].([]any)
	if data["total"] != float64(3) {
		t.Fatalf("B 应只有 3 条审计记录,实际 %v: %v", data["total"], items)
	}
	actions := map[string]bool{}
	for _, raw := range items {
		entry := raw.(map[string]any)
		if entry["username"] != "ivan" || int(entry["userId"].(float64)) != bID {
			t.Fatalf("B 的日志里出现了他人记录: %v", entry)
		}
		actions[entry["action"].(string)] = true
	}
	if !actions["site.create"] || !actions["site.disable"] {
		t.Fatalf("审计应含 site.create/site.disable: %v", actions)
	}

	// B 传 userId 过滤也只作用于自己(仍只有自己的记录)
	resp = e.do(t, http.MethodGet, "/api/v1/logs?userId=1", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["total"] != float64(0) {
		t.Fatalf("B 按 userId=1 过滤应为空: %v", out["data"])
	}

	// admin 全量可见 + 可按用户与 action 筛
	resp = e.do(t, http.MethodGet, "/api/v1/logs", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	// v0.13:user.create x2 + site.create + site.disable + auth.login x2(ivan/jack 各登录一次)
	if got := out["data"].(map[string]any)["total"]; got != float64(6) {
		t.Fatalf("admin 应见全部审计记录,实际 %v", got)
	}
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/logs?userId=%d&action=site.create", bID), nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("admin 按 userId+action 过滤应命中 1 条: %v", out["data"])
	}

	// 应用操作审计:admin 建应用 → app.create 存在
	createLocalApp(t, e, "audited-app", "sleep 5", t.TempDir())
	resp = e.do(t, http.MethodGet, "/api/v1/logs?action=app.create", nil, e.token)
	out = expectEnvelope(t, resp, 200)
	if out["data"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("应用创建后应存在 app.create 审计: %v", out["data"])
	}
}

// TestSitesOptionsPerUser wwwrootBase:任何用户(含 admin)都返回 ~/www
// (<HomeBase>/<username>/www),homeDir 为真实家目录;static 缺省 root 落在 ~/www 下。
func TestSitesOptionsPerUser(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "kate")

	resp := e.do(t, http.MethodGet, "/api/v1/sites/options", nil, e.token)
	out := expectEnvelope(t, resp, 200)
	adminBase := out["data"].(map[string]any)["wwwrootBase"].(string)
	adminHome, _ := out["data"].(map[string]any)["homeDir"].(string)
	if filepath.Base(adminHome) != "admin" || adminBase != filepath.Join(adminHome, "www") {
		t.Fatalf("admin homeDir/wwwrootBase 不符: home=%s base=%s", adminHome, adminBase)
	}

	resp = e.do(t, http.MethodGet, "/api/v1/sites/options", nil, bToken)
	out = expectEnvelope(t, resp, 200)
	bBase := out["data"].(map[string]any)["wwwrootBase"].(string)
	if want := filepath.Join(filepath.Dir(adminHome), "kate", "www"); bBase != want {
		t.Fatalf("普通用户 wwwrootBase 应为 %s,实际 %s", want, bBase)
	}

	// B 的 static 站点缺省 root = ~/www/<主域名>
	resp = e.do(t, http.MethodPost, "/api/v1/sites", map[string]any{
		"domains": []string{"kate.example.com"}, "type": "static", "httpsMode": "http",
	}, bToken)
	out = expectEnvelope(t, resp, 200)
	site := out["data"].(map[string]any)["site"].(map[string]any)
	if site["root"] != bBase+"/kate.example.com" {
		t.Fatalf("B 的缺省 root 不符: %v", site["root"])
	}
}
