package api_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// seedSourcePHPRuntime 手插 flavor=source 的 ready php runtime + 假二进制
// (php:-m 输出 Core + 扩展目录内 .so 名;php-config:--extension-dir 输出 extDir)。
// 返回 runtime 记录与假扩展目录路径。
func seedSourcePHPRuntime(t *testing.T, e *env, version string) (model.Runtime, string) {
	t.Helper()
	installPath := filepath.Join(e.panel.Cfg.DataDir, "runtimes", "php", version)
	binDir := filepath.Join(installPath, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	extDir := t.TempDir()
	php := "#!/bin/sh\n" +
		`if [ "$1" = "-m" ]; then` + "\n" +
		"  printf 'Core\\n'\n" +
		`  for f in "` + extDir + `"/*.so; do` + "\n" +
		`    [ -e "$f" ] || continue` + "\n" +
		`    basename "$f" .so` + "\n" +
		"  done\n" +
		"fi\n"
	if err := os.WriteFile(filepath.Join(binDir, "php"), []byte(php), 0o755); err != nil {
		t.Fatal(err)
	}
	phpConfig := "#!/bin/sh\n" +
		`if [ "$1" = "--extension-dir" ]; then printf '%s\n' "` + extDir + `"; fi` + "\n"
	if err := os.WriteFile(filepath.Join(binDir, "php-config"), []byte(phpConfig), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := model.Runtime{
		Name: "php", Version: version, Status: model.RuntimeStatusReady,
		InstallPath: installPath, BinPath: filepath.Join(binDir, "php"),
		Flavor: model.RuntimeFlavorSource, IsDefault: true,
	}
	if err := e.panel.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	return rt, extDir
}

// TestRuntimePHPExtEndpoints 扩展端点:权限门控(403)、404、列表(installed 实测/
// 自定义追加/busy)、static flavor 全 false、安装校验 400、卸载未安装 400。
func TestRuntimePHPExtEndpoints(t *testing.T) {
	e := newEnv(t)
	rt, extDir := seedSourcePHPRuntime(t, e, "8.4.26")

	// ini:注册表扩展 opcache + 自定义扩展 mycustom
	iniPath := filepath.Join(rt.InstallPath, "etc", "php.ini")
	if err := os.MkdirAll(filepath.Dir(iniPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(iniPath, []byte("zend_extension = opcache.so\nextension = mycustom.so\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// redis.so 落扩展目录 → installed 实测 true(假 php -m 输出扩展目录内 .so 名)
	if err := os.WriteFile(filepath.Join(extDir, "redis.so"), []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 普通用户 → 403
	userToken, _ := createUserViaAPI(t, e, "alice")
	resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/runtimes/%d/php/extensions", rt.ID), nil, userToken)
	expectEnvelope(t, resp, 403)

	// 未知 id → 404
	resp = e.do(t, http.MethodGet, "/api/v1/runtimes/9999/php/extensions", nil, e.token)
	expectEnvelope(t, resp, 404)

	// GET 列表:flavor=source、注册表 + 自定义追加
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/runtimes/%d/php/extensions", rt.ID), nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	if data["flavor"] != "source" || data["busy"] != false {
		t.Fatalf("flavor/busy 不符: %v", data)
	}
	byName := map[string]map[string]any{}
	for _, item := range data["extensions"].([]any) {
		m := item.(map[string]any)
		byName[m["name"].(string)] = m
	}
	if len(byName) < 8 {
		t.Fatalf("注册表条目缺失: %d", len(byName))
	}
	if v := byName["redis"]; v == nil || v["supported"] != true || v["installed"] != true {
		t.Fatalf("redis 条目不符(installed 应实测 true): %v", v)
	}
	if v := byName["apcu"]; v == nil || v["installed"] != false {
		t.Fatalf("apcu 未安装 installed 应 false: %v", v)
	}
	if v := byName["mycustom"]; v == nil || v["installed"] != true || v["type"] != "自定义(pecl)" {
		t.Fatalf("自定义扩展应追加: %v", v)
	}
	if v := byName["opcache"]; v == nil || v["supported"] != true {
		t.Fatalf("opcache 条目不符: %v", v)
	}

	// busy:插入 running 的扩展任务
	running := model.Task{Type: model.TaskTypePhpExtInstall, Name: "busy", Status: model.TaskStatusRunning, TargetType: "runtime", TargetID: &rt.ID}
	if err := e.panel.DB.Create(&running).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/runtimes/%d/php/extensions", rt.ID), nil, e.token)
	body = expectEnvelope(t, resp, 200)
	if body["data"].(map[string]any)["busy"] != true {
		t.Fatal("存在进行中扩展任务时应 busy=true")
	}
	e.panel.DB.Model(&model.Task{}).Where("id = ?", running.ID).Update("status", model.TaskStatusSuccess)

	// POST 安装:static flavor → 400
	staticRT := model.Runtime{Name: "php", Version: "8.2.34", Status: model.RuntimeStatusReady,
		InstallPath: "/tmp/lp-static-php", BinPath: "/tmp/lp-static-php/bin/php"}
	if err := e.panel.DB.Create(&staticRT).Error; err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/runtimes/%d/php/extensions", staticRT.ID), map[string]string{"name": "redis"}, e.token)
	body = expectEnvelope(t, resp, 400)
	if msg, _ := body["message"].(string); !strings.Contains(msg, "静态编译 PHP 不支持在线安装扩展") {
		t.Fatalf("static flavor 应 400: %v", body)
	}

	// POST 安装:注册表外 → 400
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/runtimes/%d/php/extensions", rt.ID), map[string]string{"name": "mcrypt"}, e.token)
	expectEnvelope(t, resp, 400)

	// POST pecl:非法包名 → 400
	resp = e.do(t, http.MethodPost, fmt.Sprintf("/api/v1/runtimes/%d/php/extensions/pecl", rt.ID), map[string]string{"package": "Bad-Pkg"}, e.token)
	body = expectEnvelope(t, resp, 400)
	if msg, _ := body["message"].(string); !strings.Contains(msg, "非法的 pecl 包名") {
		t.Fatalf("非法包名应 400: %v", body)
	}

	// DELETE 卸载:未安装 → 400(先移除 redis.so,假 php -m 不再输出 redis)
	if err := os.Remove(filepath.Join(extDir, "redis.so")); err != nil {
		t.Fatal(err)
	}
	resp = e.do(t, http.MethodDelete, fmt.Sprintf("/api/v1/runtimes/%d/php/extensions/redis", rt.ID), nil, e.token)
	body = expectEnvelope(t, resp, 400)
	if msg, _ := body["message"].(string); !strings.Contains(msg, "未安装该扩展") {
		t.Fatalf("未安装扩展应 400: %v", body)
	}

	// DELETE 卸载:未知 id → 404
	resp = e.do(t, http.MethodDelete, "/api/v1/runtimes/9999/php/extensions/redis", nil, e.token)
	expectEnvelope(t, resp, 404)
}

// TestRuntimePHPExtStaticFlavorList static runtime:installed 全 false、flavor=static。
func TestRuntimePHPExtStaticFlavorList(t *testing.T) {
	e := newEnv(t)
	installPath := filepath.Join(e.panel.Cfg.DataDir, "runtimes", "php", "8.2.34")
	binDir := filepath.Join(installPath, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "php"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := model.Runtime{Name: "php", Version: "8.2.34", Status: model.RuntimeStatusReady,
		InstallPath: installPath, BinPath: filepath.Join(binDir, "php")}
	if err := e.panel.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}

	resp := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/runtimes/%d/php/extensions", rt.ID), nil, e.token)
	body := expectEnvelope(t, resp, 200)
	data := body["data"].(map[string]any)
	if data["flavor"] != "static" {
		t.Fatalf("flavor 应归一为 static: %v", data["flavor"])
	}
	for _, item := range data["extensions"].([]any) {
		if item.(map[string]any)["installed"] != false {
			t.Fatalf("static flavor installed 应全 false: %v", item)
		}
	}
}

// TestRemoteVersionsFlavorEndpoint GET /runtimes/remote 的 flavor 参数:
// php+source 返回源码编译版本表(新 → 旧);非 php+source 400;缺省不触网(假 node 源)。
func TestRemoteVersionsFlavorEndpoint(t *testing.T) {
	e := newEnv(t)

	// php + source → 版本表
	resp := e.do(t, http.MethodGet, "/api/v1/runtimes/remote?name=php&flavor=source", nil, e.token)
	body := expectEnvelope(t, resp, 200)
	items := body["data"].([]any)
	want := []string{"8.5.11", "8.4.26", "8.3.35", "8.2.34"}
	if len(items) != len(want) {
		t.Fatalf("source 版本表条数不符: %d", len(items))
	}
	for i, item := range items {
		if got := item.(map[string]any)["version"]; got != want[i] {
			t.Fatalf("source 版本表不符(应新 → 旧): %v", items)
		}
	}

	// 非 php + source → 400
	resp = e.do(t, http.MethodGet, "/api/v1/runtimes/remote?name=node&flavor=source", nil, e.token)
	expectEnvelope(t, resp, 400)

	// 403 普通用户
	userToken, _ := createUserViaAPI(t, e, "bob")
	resp = e.do(t, http.MethodGet, "/api/v1/runtimes/remote?name=php&flavor=source", nil, userToken)
	expectEnvelope(t, resp, 403)
}
