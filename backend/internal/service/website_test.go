package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// testAdminViewer 测试用管理员视图(旁路归属过滤;历史 user_id=0 数据仅 admin 可见)。
var testAdminViewer = &Viewer{ID: 1, Username: "admin", Role: "admin", IsAdmin: true}

// newTestWebsiteService 构造测试用网站服务(独立临时数据目录,注入未装 php-fpm 的 PHPFPMService)。
func newTestWebsiteService(t *testing.T) *WebsiteService {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	cfg := &config.Config{Port: "8899", DataDir: dir}
	return newWebsiteService(db, cfg, newTaskManager(db, dir), newDockerService(), newPHPFPMService(db, cfg))
}

// withFakePHPRuntime 注入 ready 状态的默认 php 运行环境(8.4.8)与假 php-fpm 二进制(立即退出)。
func withFakePHPRuntime(t *testing.T, ws *WebsiteService) model.Runtime {
	t.Helper()
	return withFakePHPRuntimeVersion(t, ws, "8.4.8", true, "#!/bin/sh\nexit 0\n")
}

// withFakePHPRuntimeVersion 注入指定 version/isDefault 的 ready php 运行环境记录,
// 并落盘假 php-fpm 二进制(script 指定行为:exit 0 立即退出 / exec sleep 常驻)。
func withFakePHPRuntimeVersion(t *testing.T, ws *WebsiteService, version string, isDefault bool, script string) model.Runtime {
	t.Helper()
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "php-fpm"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := model.Runtime{
		Name: "php", Version: version, Status: model.RuntimeStatusReady,
		InstallPath: dir, BinPath: filepath.Join(binDir, "php"), IsDefault: isDefault,
	}
	if err := ws.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	return rt
}

// withFakeCaddyDownload 注入下载地址并下发一个 tar.gz 假包(成员 caddy = body 脚本)。
func withFakeCaddyDownload(t *testing.T, body string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "caddy", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte(body))
	_ = tw.Close()
	_ = gz.Close()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(buf.Bytes())
	}))
	t.Cleanup(ts.Close)
	orig := caddyResolveURLFunc
	caddyResolveURLFunc = func(ctx context.Context, client *http.Client, arch string) (string, error) {
		return ts.URL, nil
	}
	t.Cleanup(func() { caddyResolveURLFunc = orig })
}

// TestMatchDNS dns-check 纯函数交集判定(不依赖网络)。
func TestMatchDNS(t *testing.T) {
	pub := func(ip string) *string { return &ip }
	boolPtr := func(v bool) *bool { return &v }

	cases := []struct {
		name     string
		resolved []string
		local    []string
		public   *string
		want     *bool
	}{
		{"resolved 命中本机 IP", []string{"1.2.3.4", "5.5.5.5"}, []string{"10.0.0.2", "1.2.3.4"}, pub("8.8.8.8"), boolPtr(true)},
		{"resolved 命中公网 IP", []string{"9.9.9.9"}, []string{"10.0.0.2"}, pub("9.9.9.9"), boolPtr(true)},
		{"无交集且公网已知", []string{"9.9.9.9"}, []string{"10.0.0.2"}, pub("8.8.8.8"), boolPtr(false)},
		{"无交集且公网未知 → null", []string{"9.9.9.9"}, []string{"10.0.0.2"}, nil, nil},
		{"resolved 为空且公网未知 → null", []string{}, []string{"10.0.0.2"}, nil, nil},
		{"resolved 为空且公网已知 → false", []string{}, []string{"10.0.0.2"}, pub("8.8.8.8"), boolPtr(false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MatchDNS(tc.resolved, tc.local, tc.public)
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("应为 null,实际 %v", *got)
			case tc.want != nil && got == nil:
				t.Fatalf("应为 %v,实际 null", *tc.want)
			case tc.want != nil && *got != *tc.want:
				t.Fatalf("应为 %v,实际 %v", *tc.want, *got)
			}
		})
	}
}

// TestCaddyInstallTask httptest 下发假 caddy(shell 脚本,version 输出 v2.9.0),
// 验证落盘 + chmod 0755 + version 校验日志。
func TestCaddyInstallTask(t *testing.T) {
	ws := newTestWebsiteService(t)
	withFakeCaddyDownload(t, "#!/bin/sh\necho v2.9.0\n")

	task, err := ws.Install(nil, CaddyVariantStandard)
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	info := waitTaskStatus(t, ws.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("安装任务应成功: %s, err=%s", info.Status, info.Err)
	}

	// 二进制落盘且 0755
	fileInfo, err := os.Stat(ws.binaryPath)
	if err != nil {
		t.Fatalf("Caddy 二进制应已落盘: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o755 {
		t.Fatalf("权限应为 0755,实际 %o", perm)
	}

	// 任务日志含 version 校验输出
	logData, err := os.ReadFile(ws.Tasks.LogPath(task.ID))
	if err != nil {
		t.Fatalf("读取任务日志失败: %v", err)
	}
	if !strings.Contains(string(logData), "v2.9.0") {
		t.Fatalf("任务日志应包含 version 输出 v2.9.0:\n%s", logData)
	}

	// 重复安装 → 400
	if _, err := ws.Install(nil, CaddyVariantStandard); err == nil {
		t.Fatal("已安装时再次安装应返回错误")
	} else {
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应返回 400,实际: %v", err)
		}
	}
}

// TestCaddyInstallTaskBadBinary version 校验失败 → 任务 failed。
func TestCaddyInstallTaskBadBinary(t *testing.T) {
	ws := newTestWebsiteService(t)
	withFakeCaddyDownload(t, "#!/bin/sh\nexit 3\n")

	task, err := ws.Install(nil, CaddyVariantStandard)
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	info := waitTaskStatus(t, ws.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusFailed {
		t.Fatalf("version 校验失败的任务应为 failed: %s", info.Status)
	}
	if !strings.Contains(info.Err, "版本校验失败") {
		t.Fatalf("错误信息应含版本校验失败: %q", info.Err)
	}
}

// ---------- Caddy 安装变体(standard / waf)----------

// fakeWafCaddyOKScript 假 WAF Caddy:list-modules 输出含 http.handlers.waf(插件在内),version 输出版本。
const fakeWafCaddyOKScript = "#!/bin/sh\ncase \"$1\" in\n  version) echo \"v2.11.7 h1:fake\";;\n  list-modules) echo \"http.handlers.waf\";;\nesac\nexit 0\n"

// fakeWafCaddyBadScript 产物异常假包:list-modules 输出不含 http.handlers.waf。
const fakeWafCaddyBadScript = "#!/bin/sh\ncase \"$1\" in\n  version) echo \"v2.11.7 h1:fake\";;\n  list-modules) echo \"http.handlers.reverse_proxy\";;\nesac\nexit 0\n"

// withFakeWafCaddyDownload 注入 WAF 下载地址并经 httptest 下发裸二进制假包(body 为可执行脚本)。
func withFakeWafCaddyDownload(t *testing.T, body string) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	orig := caddyWafResolveURLFunc
	caddyWafResolveURLFunc = func(ctx context.Context, client *http.Client, arch string) (string, error) {
		return ts.URL, nil
	}
	t.Cleanup(func() { caddyWafResolveURLFunc = orig })
}

// caddyVariantSettingValue 读 Setting caddy_variant 当前值(不存在返回 "")。
func caddyVariantSettingValue(t *testing.T, ws *WebsiteService) string {
	t.Helper()
	var setting model.Setting
	if err := ws.DB.Where("key = ?", caddyVariantSetting).First(&setting).Error; err != nil {
		return ""
	}
	return setting.Value
}

// TestCaddyInstallInvalidVariant 非法 variant → 400,且不创建任务。
func TestCaddyInstallInvalidVariant(t *testing.T) {
	ws := newTestWebsiteService(t)
	if _, err := ws.Install(nil, "bogus"); err == nil {
		t.Fatal("非法 variant 应返回错误")
	} else {
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("应返回 400,实际: %v", err)
		}
	}
	var count int64
	ws.DB.Model(&model.Task{}).Count(&count)
	if count != 0 {
		t.Fatalf("非法 variant 不应创建任务,实际 %d 个", count)
	}
}

// TestCaddyInstallStandardVariant standard(缺省)安装:行为与历史一致,成功后记录
// Setting caddy_variant=standard,Status 输出 variant,日志注明「官方原版」。
func TestCaddyInstallStandardVariant(t *testing.T) {
	ws := newTestWebsiteService(t)
	withFakeCaddyDownload(t, "#!/bin/sh\necho v2.9.0\n")

	task, err := ws.Install(nil, CaddyVariantStandard)
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	if info := waitTaskStatus(t, ws.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed); info.Status != model.TaskStatusSuccess {
		t.Fatalf("standard 安装任务应成功: %s, err=%s", info.Status, info.Err)
	}
	if v := caddyVariantSettingValue(t, ws); v != CaddyVariantStandard {
		t.Fatalf("caddy_variant 应为 standard,实际 %q", v)
	}
	if st := ws.Status(); !st.Installed || st.Variant != CaddyVariantStandard {
		t.Fatalf("Status 应 installed=true variant=standard,实际 %+v", st)
	}
	logData, err := os.ReadFile(ws.Tasks.LogPath(task.ID))
	if err != nil {
		t.Fatalf("读取任务日志失败: %v", err)
	}
	if !strings.Contains(string(logData), "官方原版") {
		t.Fatalf("任务日志应注明官方原版:\n%s", logData)
	}
}

// TestCaddyInstallWafVariant waf 安装(裸二进制):落位 0755、Setting caddy_variant=waf、
// Status 输出 variant、日志注明 WAF 增强版、目录无残留临时文件。
func TestCaddyInstallWafVariant(t *testing.T) {
	ws := newTestWebsiteService(t)
	withFakeWafCaddyDownload(t, fakeWafCaddyOKScript)

	task, err := ws.Install(nil, CaddyVariantWaf)
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	if info := waitTaskStatus(t, ws.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed); info.Status != model.TaskStatusSuccess {
		t.Fatalf("waf 安装任务应成功: %s, err=%s", info.Status, info.Err)
	}

	fileInfo, err := os.Stat(ws.binaryPath)
	if err != nil {
		t.Fatalf("Caddy 二进制应已落盘: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o755 {
		t.Fatalf("权限应为 0755,实际 %o", perm)
	}
	// 落位的即裸二进制本身(非 tar.gz 解包),内容与下载脚本一致
	data, err := os.ReadFile(ws.binaryPath)
	if err != nil || !strings.Contains(string(data), "http.handlers.waf") {
		t.Fatalf("落位二进制应为下载的 WAF 脚本本体: %v", err)
	}
	if v := caddyVariantSettingValue(t, ws); v != CaddyVariantWaf {
		t.Fatalf("caddy_variant 应为 waf,实际 %q", v)
	}
	if st := ws.Status(); !st.Installed || st.Variant != CaddyVariantWaf {
		t.Fatalf("Status 应 installed=true variant=waf,实际 %+v", st)
	}
	logData, err := os.ReadFile(ws.Tasks.LogPath(task.ID))
	if err != nil {
		t.Fatalf("读取任务日志失败: %v", err)
	}
	if !strings.Contains(string(logData), "WAF 增强版") {
		t.Fatalf("任务日志应注明 WAF 增强版:\n%s", logData)
	}
	// 目录内不应残留下载临时文件
	entries, _ := os.ReadDir(ws.caddyDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".caddy-download-") {
			t.Fatalf("不应残留下载临时文件: %s", e.Name())
		}
	}
}

// TestCaddyInstallWafBadArtifact 产物异常(list-modules 无 http.handlers.waf):
// 任务失败、未落位、未写 Setting。
func TestCaddyInstallWafBadArtifact(t *testing.T) {
	ws := newTestWebsiteService(t)
	withFakeWafCaddyDownload(t, fakeWafCaddyBadScript)

	task, err := ws.Install(nil, CaddyVariantWaf)
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	info := waitTaskStatus(t, ws.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusFailed {
		t.Fatalf("产物异常的任务应为 failed: %s", info.Status)
	}
	if !strings.Contains(info.Err, "产物校验失败") {
		t.Fatalf("错误信息应提示产物校验失败: %q", info.Err)
	}
	if _, statErr := os.Stat(ws.binaryPath); !os.IsNotExist(statErr) {
		t.Fatal("产物异常时不应落位二进制")
	}
	if v := caddyVariantSettingValue(t, ws); v != "" {
		t.Fatalf("产物异常时不应写 caddy_variant,实际 %q", v)
	}
}

// TestCaddyInstallWafBadArtifactKeepsExistingBinary 产物异常不覆盖已有二进制:
// 直接跑任务体(绕过 Install 的已安装检查),失败后存量哨兵文件原样保留、Setting 不写。
func TestCaddyInstallWafBadArtifactKeepsExistingBinary(t *testing.T) {
	ws := newTestWebsiteService(t)
	withFakeWafCaddyDownload(t, fakeWafCaddyBadScript)
	if err := os.MkdirAll(ws.caddyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.binaryPath, []byte("#!/bin/sh\necho legacy\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	task, err := ws.Tasks.CreateFor(nil, model.TaskTypeComponentInstall, "安装 Caddy", "component", nil)
	if err != nil {
		t.Fatal(err)
	}
	ws.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return ws.install(ctx, log, task.ID, CaddyVariantWaf)
	})
	info := waitTaskStatus(t, ws.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusFailed {
		t.Fatalf("产物异常任务应为 failed: %s", info.Status)
	}
	data, err := os.ReadFile(ws.binaryPath)
	if err != nil || string(data) != "#!/bin/sh\necho legacy\n" {
		t.Fatalf("存量二进制不应被覆盖: %v %q", err, data)
	}
	if v := caddyVariantSettingValue(t, ws); v != "" {
		t.Fatalf("产物异常时不应写 caddy_variant,实际 %q", v)
	}
}

// TestCaddyInstallWafURLEnvOverride env LITEPANEL_CADDY_WAF_URL 覆盖整串 URL:
// 未注入解析函数时默认实现读取 env;env 缺省时回冻结 dist 地址。
func TestCaddyInstallWafURLEnvOverride(t *testing.T) {
	ws := newTestWebsiteService(t)
	orig := caddyWafResolveURLFunc
	t.Cleanup(func() { caddyWafResolveURLFunc = orig })

	// env 缺省 → 冻结 dist 地址
	t.Setenv("LITEPANEL_CADDY_WAF_URL", "")
	u, err := caddyWafResolveURLFunc(context.Background(), nil, "amd64")
	if err != nil || u != caddyWafDistURL {
		t.Fatalf("env 缺省应回冻结地址,实际 %q err=%v", u, err)
	}

	// env 覆盖 → 整串替换,安装走该地址并成功
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(fakeWafCaddyOKScript))
	}))
	defer ts.Close()
	t.Setenv("LITEPANEL_CADDY_WAF_URL", ts.URL)
	u, err = caddyWafResolveURLFunc(context.Background(), nil, "amd64")
	if err != nil || u != ts.URL {
		t.Fatalf("env 应覆盖下载地址,实际 %q err=%v", u, err)
	}
	task, err := ws.Install(nil, CaddyVariantWaf)
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	if info := waitTaskStatus(t, ws.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed); info.Status != model.TaskStatusSuccess {
		t.Fatalf("env 覆盖地址的安装任务应成功: %s, err=%s", info.Status, info.Err)
	}
	if v := caddyVariantSettingValue(t, ws); v != CaddyVariantWaf {
		t.Fatalf("caddy_variant 应为 waf,实际 %q", v)
	}
}

// TestResolveUpstream docker 应用解析为 127.0.0.1:<第一个 host 端口>,其余用 upstream 原样。
func TestResolveUpstream(t *testing.T) {
	ws := newTestWebsiteService(t)
	dockerApp := &model.App{Name: "web", Mode: model.AppModeDocker, Ports: []model.PortMapping{{Host: 8080, Container: 80}}}
	if err := ws.DB.Create(dockerApp).Error; err != nil {
		t.Fatal(err)
	}
	localApp := &model.App{Name: "api", Mode: model.AppModeLocal}
	if err := ws.DB.Create(localApp).Error; err != nil {
		t.Fatal(err)
	}

	appID := dockerApp.ID
	site := &model.Site{Mode: model.SiteModeProxy, HTTPSMode: model.SiteHTTPSModeAuto, Upstream: "fallback:9000", UpstreamAppID: &appID}
	if got := ws.resolveUpstream(site); got != "127.0.0.1:8080" {
		t.Fatalf("docker 应用应解析为 127.0.0.1:8080,实际 %s", got)
	}

	localID := localApp.ID
	site.UpstreamAppID = &localID
	if got := ws.resolveUpstream(site); got != "fallback:9000" {
		t.Fatalf("非 docker 应用应用 upstream 原样,实际 %s", got)
	}

	missing := uint(9999)
	site.UpstreamAppID = &missing
	if got := ws.resolveUpstream(site); got != "fallback:9000" {
		t.Fatalf("应用不存在应用 upstream 原样,实际 %s", got)
	}

	site.UpstreamAppID = nil
	if got := ws.resolveUpstream(site); got != "fallback:9000" {
		t.Fatalf("无 appId 应用 upstream 原样,实际 %s", got)
	}
}

// TestWriteCaddyfileAtomic v2 布局落盘:主文件只剩 import 行,站点块落在 sites/site-<ID>.conf;
// 写入后目录内不残留临时文件。
func TestWriteCaddyfileAtomic(t *testing.T) {
	ws := newTestWebsiteService(t)
	site := &model.Site{
		Domains:   []string{"example.com"},
		Type:      model.SiteTypeProxy,
		Upstream:  "127.0.0.1:8080",
		HTTPSMode: model.SiteHTTPSModeAuto,
		Enabled:   true,
	}
	if _, err := ws.CreateSite(nil, site); err != nil {
		t.Fatalf("创建站点失败: %v", err)
	}
	data, err := os.ReadFile(ws.configPath)
	if err != nil {
		t.Fatalf("Caddyfile 应已落盘: %v", err)
	}
	if want := "import sites/*.conf\n"; string(data) != want {
		t.Fatalf("主 Caddyfile 内容不符:\n--- got ---\n%s\n--- want ---\n%s", data, want)
	}
	confData, err := os.ReadFile(ws.siteConfPath(site.ID))
	if err != nil {
		t.Fatalf("站点 conf 应已落盘: %v", err)
	}
	want := "example.com {\n" +
		"\tencode gzip\n" +
		"\tlog {\n" +
		"\t\toutput file " + filepath.Join(ws.siteLogDir, "site-1.log") + " {\n" +
		"\t\t\troll_size 10mb\n" +
		"\t\t\troll_keep 3\n" +
		"\t\t}\n" +
		"\t\tformat json\n" +
		"\t}\n" +
		"\treverse_proxy 127.0.0.1:8080\n" +
		"}\n"
	if string(confData) != want {
		t.Fatalf("站点 conf 内容不符:\n%s", confData)
	}
	// 目录内不应残留临时文件
	entries, _ := os.ReadDir(ws.caddyDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".Caddyfile-") || strings.HasPrefix(e.Name(), ".site-") {
			t.Fatalf("残留临时文件: %s", e.Name())
		}
	}
}

// assertSiteErr 断言 service 错误为指定 HTTPError(wantMsg 为空仅校验 code)。
func assertSiteErr(t *testing.T, wantCode int, wantMsg string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("应返回错误: %s", wantMsg)
	}
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != wantCode {
		t.Fatalf("应为 HTTP %d,实际: %v", wantCode, err)
	}
	if wantMsg != "" && he.Msg != wantMsg {
		t.Fatalf("错误信息应为 %q,实际 %q", wantMsg, he.Msg)
	}
}

// TestCreateSiteTypeValidation 类型枚举 / php 未装拒绝 / 备注长度校验。
func TestCreateSiteTypeValidation(t *testing.T) {
	ws := newTestWebsiteService(t)
	base := func(typ, remark string) *model.Site {
		return &model.Site{
			Domains:   []string{"t.example.com"},
			Type:      typ,
			Remark:    remark,
			Upstream:  "127.0.0.1:1",
			HTTPSMode: model.SiteHTTPSModeAuto,
		}
	}
	assertSiteErr(t, 400, "必须指定站点类型", func() error { _, err := ws.CreateSite(nil, base("", "")); return err }())
	assertSiteErr(t, 400, "不支持的站点类型: ruby", func() error { _, err := ws.CreateSite(nil, base("ruby", "")); return err }())
	assertSiteErr(t, 400, "PHP 运行环境未安装，请先在「运行环境」页安装 PHP", func() error { _, err := ws.CreateSite(nil, base("php", "")); return err }())
	assertSiteErr(t, 400, "备注不能超过 255 个字符", func() error { _, err := ws.CreateSite(nil, base("proxy", strings.Repeat("a", 256))); return err }())
	if _, err := ws.CreateSite(nil, base("proxy", strings.Repeat("a", 255))); err != nil {
		t.Fatalf("255 字备注应通过: %v", err)
	}
}

// TestCreateSiteTypeModeMapping Type→Mode 推导:static → static,其余 6 种 → proxy,非 static 清空 root。
func TestCreateSiteTypeModeMapping(t *testing.T) {
	ws := newTestWebsiteService(t)
	for i, typ := range []string{model.SiteTypeNode, model.SiteTypeGo, model.SiteTypePython, model.SiteTypeJava, model.SiteTypeDocker, model.SiteTypeProxy} {
		site, err := ws.CreateSite(nil, &model.Site{
			Domains:   []string{fmt.Sprintf("m%d.example.com", i)},
			Type:      typ,
			Root:      "/tmp/should-be-cleared",
			Upstream:  "127.0.0.1:9000",
			HTTPSMode: model.SiteHTTPSModeAuto,
		})
		if err != nil {
			t.Fatalf("type=%s 创建失败: %v", typ, err)
		}
		if site.Mode != model.SiteModeProxy {
			t.Fatalf("type=%s 应推导 mode=proxy,实际 %s", typ, site.Mode)
		}
		if site.Root != "" {
			t.Fatalf("type=%s 应清空 root,实际 %q", typ, site.Root)
		}
	}
	site, err := ws.CreateSite(nil, &model.Site{
		Domains:   []string{"m-static.example.com"},
		Type:      model.SiteTypeStatic,
		Upstream:  "127.0.0.1:9000",
		HTTPSMode: model.SiteHTTPSModeHTTP,
	})
	if err != nil {
		t.Fatalf("static 创建失败: %v", err)
	}
	if site.Mode != model.SiteModeStatic {
		t.Fatalf("static 应推导 mode=static,实际 %s", site.Mode)
	}
}

// TestCreateSiteStaticRoot static 自动 root + 目录创建 + 占位 index.html(已存在目录不覆盖)。
func TestCreateSiteStaticRoot(t *testing.T) {
	ws := newTestWebsiteService(t)

	// root 为空 → 自动取 <wwwroot>/<主域名>,目录新建 → 写占位 index.html
	site, err := ws.CreateSite(nil, &model.Site{
		Domains:   []string{"auto.example.com"},
		Type:      model.SiteTypeStatic,
		HTTPSMode: model.SiteHTTPSModeHTTP,
	})
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	wantRoot := filepath.Join(ws.WWWRootBase(nil), "auto.example.com")
	if site.Root != wantRoot {
		t.Fatalf("自动 root 应为 %s,实际 %s", wantRoot, site.Root)
	}
	index, err := os.ReadFile(filepath.Join(wantRoot, "index.html"))
	if err != nil {
		t.Fatalf("占位 index.html 应存在: %v", err)
	}
	if !strings.Contains(string(index), "auto.example.com") {
		t.Fatalf("index.html 应包含域名:\n%s", index)
	}

	// 显式 root 指向已存在且已有 index.html 的目录 → 不覆盖
	kept := t.TempDir()
	keepPath := filepath.Join(kept, "index.html")
	if err := os.WriteFile(keepPath, []byte("KEEP ME"), 0o644); err != nil {
		t.Fatal(err)
	}
	site, err = ws.CreateSite(nil, &model.Site{
		Domains:   []string{"keep.example.com"},
		Type:      model.SiteTypeStatic,
		Root:      kept,
		HTTPSMode: model.SiteHTTPSModeHTTP,
	})
	if err != nil {
		t.Fatalf("显式 root 创建失败: %v", err)
	}
	data, _ := os.ReadFile(keepPath)
	if string(data) != "KEEP ME" {
		t.Fatalf("已存在的 index.html 不应被覆盖: %q", data)
	}

	// 显式 root 指向已存在的空目录 → 不写占位 index.html
	empty := t.TempDir()
	if _, err = ws.CreateSite(nil, &model.Site{
		Domains:   []string{"empty.example.com"},
		Type:      model.SiteTypeStatic,
		Root:      empty,
		HTTPSMode: model.SiteHTTPSModeHTTP,
	}); err != nil {
		t.Fatalf("空目录 root 创建失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(empty, "index.html")); !os.IsNotExist(err) {
		t.Fatalf("已存在目录不应写入占位 index.html: %v", err)
	}

	// 显式 root 指向不存在的目录 → 创建目录并写占位
	fresh := filepath.Join(t.TempDir(), "nested", "site")
	site, err = ws.CreateSite(nil, &model.Site{
		Domains:   []string{"fresh.example.com"},
		Type:      model.SiteTypeStatic,
		Root:      fresh,
		HTTPSMode: model.SiteHTTPSModeHTTP,
	})
	if err != nil {
		t.Fatalf("不存在的 root 创建失败: %v", err)
	}
	if site.Root != fresh {
		t.Fatalf("显式 root 不应被改写: %s", site.Root)
	}
	if info, err := os.Stat(fresh); err != nil || !info.IsDir() {
		t.Fatalf("目录应已创建: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fresh, "index.html")); err != nil {
		t.Fatalf("新建目录应有占位 index.html: %v", err)
	}
}

// TestUpdateSiteTypeImmutableAndFields type 不可变;remark/root 可改;非 static 更新时 root 被清空。
func TestUpdateSiteTypeImmutableAndFields(t *testing.T) {
	ws := newTestWebsiteService(t)
	site, err := ws.CreateSite(nil, &model.Site{
		Domains:   []string{"u.example.com"},
		Type:      model.SiteTypeProxy,
		Upstream:  "127.0.0.1:4000",
		HTTPSMode: model.SiteHTTPSModeAuto,
	})
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}

	// type 不同 → 400
	other := model.SiteTypeStatic
	assertSiteErr(t, 400, "站点类型不可修改", func() error { _, err := ws.UpdateSite(site, SiteUpdate{Type: &other}); return err }())

	// type 相同 → no-op 通过
	same := model.SiteTypeProxy
	if _, err := ws.UpdateSite(site, SiteUpdate{Type: &same}); err != nil {
		t.Fatalf("同 type 更新应通过: %v", err)
	}

	// remark 可改
	remark := "生产站点"
	updated, err := ws.UpdateSite(site, SiteUpdate{Remark: &remark})
	if err != nil {
		t.Fatalf("更新 remark 失败: %v", err)
	}
	if updated.Remark != remark {
		t.Fatalf("remark 不符: %q", updated.Remark)
	}

	// 非 static 更新传 root → 被清空
	root := "/tmp/ignored"
	updated, err = ws.UpdateSite(site, SiteUpdate{Root: &root})
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if updated.Root != "" {
		t.Fatalf("非 static 的 root 应被清空: %q", updated.Root)
	}

	// static 站点:root 可改;root 清空后自动回填 <wwwroot>/<主域名>(不建目录)
	static, err := ws.CreateSite(nil, &model.Site{
		Domains:   []string{"us.example.com"},
		Type:      model.SiteTypeStatic,
		HTTPSMode: model.SiteHTTPSModeHTTP,
	})
	if err != nil {
		t.Fatalf("static 创建失败: %v", err)
	}
	moved := filepath.Join(t.TempDir(), "moved")
	updated, err = ws.UpdateSite(static, SiteUpdate{Root: &moved})
	if err != nil {
		t.Fatalf("static 更新 root 失败: %v", err)
	}
	if updated.Root != moved {
		t.Fatalf("static root 应可修改: %q", updated.Root)
	}
	empty := ""
	updated, err = ws.UpdateSite(static, SiteUpdate{Root: &empty})
	if err != nil {
		t.Fatalf("static 清空 root 失败: %v", err)
	}
	if want := filepath.Join(ws.WWWRootBase(nil), "us.example.com"); updated.Root != want {
		t.Fatalf("清空后应自动回填 %s,实际 %s", want, updated.Root)
	}
}

// TestOpenDBBackfillSiteType 旧数据回填:空 type 按 mode 推导,幂等。
func TestOpenDBBackfillSiteType(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	db, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	// 模拟 v0.2 旧数据:直接落库,无 type
	if err := db.Create(&model.Site{Domains: []string{"old-proxy.example.com"}, Mode: model.SiteModeProxy, Upstream: "127.0.0.1:1", HTTPSMode: model.SiteHTTPSModeAuto}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Site{Domains: []string{"old-static.example.com"}, Mode: model.SiteModeStatic, Root: "/tmp/old", HTTPSMode: model.SiteHTTPSModeHTTP}).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.Close()

	// 重新打开 → 回填
	db2, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("重开数据库失败: %v", err)
	}
	var sites []model.Site
	if err := db2.Order("id ASC").Find(&sites).Error; err != nil {
		t.Fatal(err)
	}
	if len(sites) != 2 || sites[0].Type != model.SiteTypeProxy || sites[1].Type != model.SiteTypeStatic {
		t.Fatalf("回填结果不符: %+v", sites)
	}
	// 幂等:再次重开,已有 type 不被改写
	sqlDB2, _ := db2.DB()
	sqlDB2.Close()
	db3, err := OpenDB(dbPath)
	if err != nil {
		t.Fatalf("三开数据库失败: %v", err)
	}
	if err := db3.Order("id ASC").Find(&sites).Error; err != nil {
		t.Fatal(err)
	}
	if len(sites) != 2 || sites[0].Type != model.SiteTypeProxy || sites[1].Type != model.SiteTypeStatic {
		t.Fatalf("回填应幂等: %+v", sites)
	}
	sqlDB3, _ := db3.DB()
	sqlDB3.Close()
}

// TestCreateSitePHP php 站点:未装 400;已装(fake 二进制)创建成功、mode=static、root 自动、占位 index.php(PHP 代码)、Caddyfile 含 php_fastcgi。
func TestCreateSitePHP(t *testing.T) {
	ws := newTestWebsiteService(t)
	phpSite := func(domain string) *model.Site {
		return &model.Site{
			Domains:   []string{domain},
			Type:      model.SiteTypePHP,
			HTTPSMode: model.SiteHTTPSModeHTTP,
			Enabled:   true,
		}
	}

	// 未安装 → 400 新文案
	assertSiteErr(t, 400, "PHP 运行环境未安装，请先在「运行环境」页安装 PHP", func() error { _, err := ws.CreateSite(nil, phpSite("no.example.com")); return err }())

	// 注入 fake php 运行环境后创建成功
	withFakePHPRuntime(t, ws)
	site, err := ws.CreateSite(nil, phpSite("php.example.com"))
	if err != nil {
		t.Fatalf("php 站点创建失败: %v", err)
	}
	if site.Mode != model.SiteModeStatic {
		t.Fatalf("php 应推导 mode=static,实际 %s", site.Mode)
	}
	wantRoot := filepath.Join(ws.WWWRootBase(nil), "php.example.com")
	if site.Root != wantRoot {
		t.Fatalf("自动 root 应为 %s,实际 %s", wantRoot, site.Root)
	}
	// php 站点占位首页是 index.php 且为 PHP 代码;不应再生成 index.html
	phpIndex, err := os.ReadFile(filepath.Join(wantRoot, "index.php"))
	if err != nil {
		t.Fatalf("占位 index.php 应存在: %v", err)
	}
	if !strings.Contains(string(phpIndex), "<?php") || !strings.Contains(string(phpIndex), "php.example.com") {
		t.Fatalf("index.php 应为含域名的 PHP 代码:\n%s", phpIndex)
	}
	if _, err := os.Stat(filepath.Join(wantRoot, "index.html")); !os.IsNotExist(err) {
		t.Fatalf("php 站点不应生成 index.html")
	}

	// v2 布局:php_fastcgi 输出在站点 conf(<DataDir>/caddy/sites/site-<ID>.conf),主 Caddyfile 只剩 import 行
	// v0.16:地址为按站点版本解析的 unix socket;phpVersion 缺省回填默认 minor(8.4)
	if site.PHPVersion != "8.4" {
		t.Fatalf("php 站点应回填默认 minor 8.4: %+v", site)
	}
	wantAddr := ws.PHPFPM.AddrFor(site)
	if !strings.Contains(wantAddr, "unix/") || !strings.HasSuffix(wantAddr, filepath.Join("php-fpm", "8.4", "fpm.sock")) {
		t.Fatalf("站点地址应解析为 8.4 实例 socket: %s", wantAddr)
	}
	siteConf, err := os.ReadFile(ws.siteConfPath(site.ID))
	if err != nil {
		t.Fatalf("读取站点 conf 失败: %v", err)
	}
	if !strings.Contains(string(siteConf), "php_fastcgi "+wantAddr) {
		t.Fatalf("站点 conf 应含 php_fastcgi %s:\n%s", wantAddr, siteConf)
	}

	// php 站点 enable 后 php-fpm 应被拉起过(fake 二进制立即退出,这里只验证不报错、不阻断)
	if _, err := ws.OperateSite(testAdminViewer, site.ID, "enable"); err != nil {
		t.Fatalf("enable php 站点失败: %v", err)
	}
	ws.WaitPHPFPMEnsure() // 等待异步拉起收尾,避免 goroutine 泄漏与 TempDir 清理竞态
}

// TestSitePHPVersionSwitch phpVersion 校验与切换(v0.16):
// 非法版本 400;非 php 站点携带 → 400;切换后 conf 的 php_fastcgi 地址随之变化。
func TestSitePHPVersionSwitch(t *testing.T) {
	ws := newTestWebsiteService(t)
	t.Cleanup(ws.PHPFPM.StopAll)
	// 8.2 用常驻脚本:切换后异步拉起实例,轮询等待其运行,避免与测试清理竞态
	withFakePHPRuntimeVersion(t, ws, "8.2.29", false, "#!/bin/sh\nexec sleep 60\n")
	withFakePHPRuntimeVersion(t, ws, "8.4.8", true, "#!/bin/sh\nexit 0\n")

	site, err := ws.CreateSite(nil, &model.Site{
		Domains: []string{"switch.example.com"}, Type: model.SiteTypePHP,
		HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
	})
	if err != nil {
		t.Fatalf("php 站点创建失败: %v", err)
	}
	if site.PHPVersion != "8.4" {
		t.Fatalf("缺省应回填默认 minor: %+v", site)
	}
	conf, err := os.ReadFile(ws.siteConfPath(site.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conf), filepath.Join("php-fpm", "8.4", "fpm.sock")) {
		t.Fatalf("conf 应指向 8.4 socket:\n%s", conf)
	}

	// 非法版本 → 400 固定文案,不落库
	bad := "9.9"
	_, err = ws.UpdateSite(site, SiteUpdate{PHPVersion: &bad})
	assertSiteErr(t, 400, "PHP 版本未安装: 9.9", err)
	var stored model.Site
	if err := ws.DB.First(&stored, site.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.PHPVersion != "8.4" {
		t.Fatalf("校验失败不应落库: %+v", stored)
	}

	// 切换到 8.2 → conf 重生成,php_fastcgi 指向 8.2 socket
	v82 := "8.2"
	updated, err := ws.UpdateSite(site, SiteUpdate{PHPVersion: &v82})
	if err != nil {
		t.Fatalf("切换版本失败: %v", err)
	}
	if updated.PHPVersion != "8.2" {
		t.Fatalf("版本未生效: %+v", updated)
	}
	conf, err = os.ReadFile(ws.siteConfPath(site.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conf), filepath.Join("php-fpm", "8.2", "fpm.sock")) {
		t.Fatalf("切换后 conf 应指向 8.2 socket:\n%s", conf)
	}

	// 切换后异步拉起 8.2 实例(常驻脚本):等待 goroutine 收尾后应处于运行态
	ws.WaitPHPFPMEnsure()
	if !ws.PHPFPM.IsRunning("8.2") {
		t.Fatal("切换版本后 8.2 实例应被拉起")
	}

	// 非 php 站点携带 phpVersion → 400
	static, err := ws.CreateSite(nil, &model.Site{
		Domains: []string{"s.example.com"}, Type: model.SiteTypeStatic,
		HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true, PHPVersion: "8.2",
	})
	if static != nil || err == nil {
		t.Fatalf("非 php 站点携带 phpVersion 应 400: %+v %v", static, err)
	}
	assertSiteErr(t, 400, "仅 PHP 站点支持版本", err)
}

// TestCreateSiteAddrEntry 地址条目(:端口 / IPv4:端口)建站:合法性、去重、跨站占用、目录名派生。
func TestCreateSiteAddrEntry(t *testing.T) {
	ws := newTestWebsiteService(t)
	create := func(domains ...string) (*model.Site, error) {
		return ws.CreateSite(nil, &model.Site{
			Domains:   domains,
			Type:      model.SiteTypeProxy,
			Upstream:  "127.0.0.1:1",
			HTTPSMode: model.SiteHTTPSModeAuto,
		})
	}

	// 合法::8080 / 192.168.1.10:8080 / 0.0.0.0:9000 / 域名与地址混排
	for _, d := range []string{":8080", "192.168.1.10:8080", "0.0.0.0:9000", "127.0.0.1:1"} {
		if _, err := create(d); err != nil {
			t.Fatalf("地址条目 %s 应合法: %v", d, err)
		}
	}
	if _, err := create("a.example.com", ":9090"); err != nil {
		t.Fatalf("域名与地址混排应合法: %v", err)
	}

	// 非法:端口越界 / 端口非数字 / IPv4 段越界 / 前导零 / 首段 0 / 无端口纯 IP / 多冒号
	for _, d := range []string{":0", ":99999", ":abc", "256.1.1.1:80", "01.2.3.4:80", "0.1.2.3:80", "1.2.3:80", "1.2.3.4", "1.2.3.4:80:90", "2001:db8::1"} {
		assertSiteErr(t, 400, "域名不合法: "+d, func() error { _, err := create(d); return err }())
	}

	// 同站重复
	assertSiteErr(t, 400, "域名重复: :7070", func() error { _, err := create(":7070", ":7070"); return err }())

	// 跨站占用(首个 :8080 站点 id=1)
	assertSiteErr(t, 400, "域名已被站点 1 使用: :8080", func() error { _, err := create(":8080"); return err }())

	// static 站点目录名派生:: 替换为 '_'(:8080 → <wwwroot>/_8080)
	site, err := ws.CreateSite(nil, &model.Site{
		Domains:   []string{":6060"},
		Type:      model.SiteTypeStatic,
		HTTPSMode: model.SiteHTTPSModeHTTP,
	})
	if err != nil {
		t.Fatalf("地址条目 static 站点创建失败: %v", err)
	}
	if want := filepath.Join(ws.WWWRootBase(nil), "_6060"); site.Root != want {
		t.Fatalf("目录名应把 ':' 替换为 '_': got %s want %s", site.Root, want)
	}
	if _, err := os.Stat(filepath.Join(site.Root, "index.html")); err != nil {
		t.Fatal("占位 index.html 应存在")
	}
}

// TestUninstallPHPWithSites php 站点存在(含 disabled)时卸载 php 运行环境 → 400
// (v0.16:按 minor 引用保护);删除站点后可卸载。
func TestUninstallPHPWithSites(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	cfg := &config.Config{Port: "8899", DataDir: dir}
	tm := newTaskManager(db, dir)
	ws := newWebsiteService(db, cfg, tm, newDockerService(), newPHPFPMService(db, cfg))
	rs := newRuntimeService(db, cfg, tm)
	rt := withFakePHPRuntime(t, ws)

	site, err := ws.CreateSite(nil, &model.Site{
		Domains:   []string{"u.example.com"},
		Type:      model.SiteTypePHP,
		HTTPSMode: model.SiteHTTPSModeHTTP,
	})
	if err != nil {
		t.Fatalf("创建 php 站点失败: %v", err)
	}
	if site.PHPVersion != "8.4" {
		t.Fatalf("php 站点应回填默认 minor: %+v", site)
	}
	ws.WaitPHPFPMEnsure()

	// disabled 站点同样阻止卸载(不限 enabled;8.4.8 为该 minor 唯一 ready 来源)
	site.Enabled = false
	if err := db.Save(site).Error; err != nil {
		t.Fatal(err)
	}
	assertSiteErr(t, 400, "仍有站点使用 PHP 8.4,请先切换这些站点的版本", func() error { _, err := rs.Uninstall(nil, rt.ID); return err }())

	// 删除站点后卸载任务成功
	if err := ws.DeleteSite(testAdminViewer, site.ID); err != nil {
		t.Fatalf("删除站点失败: %v", err)
	}
	task, err := rs.Uninstall(nil, rt.ID)
	if err != nil {
		t.Fatalf("无 php 站点时卸载应被允许: %v", err)
	}
	info := waitTaskStatus(t, tm, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("卸载任务应成功: %s, err=%s", info.Status, info.Err)
	}
}

// TestShareMountWwwrootContainment 共享挂载安全边界(v0.7):仅 wwwroot 内的 static 根目录可挂载。
// 归属人或持 manage 的被共享者把 root 改到 wwwroot 之外后,挂载必须消失(防借共享浏览全盘)。
func TestShareMountWwwrootContainment(t *testing.T) {
	ws := newTestWebsiteService(t)
	ws.Shares = newShareService(ws.DB)

	alice := &Viewer{ID: 2, Username: "alice", Role: "user"}
	bob := &Viewer{ID: 3, Username: "bob", Role: "user"}
	for _, u := range []model.User{
		{ID: alice.ID, Username: alice.Username, Role: "user", Status: "enabled"},
		{ID: bob.ID, Username: bob.Username, Role: "user", Status: "enabled"},
	} {
		if err := ws.DB.Create(&u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}

	site := &model.Site{
		UserID:  alice.ID,
		Domains: []string{"inside.example.com"},
		Type:    model.SiteTypeStatic,
		Mode:    model.SiteModeStatic,
		Root:    filepath.Join(ws.wwwroot, "alice", "inside.example.com"),
		Enabled: true,
	}
	if err := ws.DB.Create(site).Error; err != nil {
		t.Fatalf("创建测试站点失败: %v", err)
	}
	if err := ws.Shares.Upsert(&model.ShareGrant{
		TargetType:   model.ShareTypeUser,
		TargetUserID: bob.ID,
		ResourceType: model.ShareResSite,
		ResourceKey:  siteShareKey(site.ID),
		OwnerUserID:  alice.ID,
		Perms:        "view,manage",
	}); err != nil {
		t.Fatalf("创建共享授权失败: %v", err)
	}

	// wwwroot 内 → 可挂载且前缀正确(含 manage → 可写)
	if _, ok := ws.ShareMountPrefixFor(site, "alice"); !ok {
		t.Fatal("wwwroot 内的 static 根目录应可挂载")
	}
	mounts := ws.SharedSiteMounts(bob)
	if len(mounts) != 1 || mounts[0].Prefix != "/@shared/alice/inside.example.com" || !mounts[0].Writable {
		t.Fatalf("挂载不符: %+v", mounts)
	}

	// root 改到 wwwroot 之外 → 不可挂载,挂载消失(落库后重新判定)
	site.Root = filepath.Join(t.TempDir(), "evil")
	if err := ws.DB.Save(site).Error; err != nil {
		t.Fatalf("保存站点失败: %v", err)
	}
	if _, ok := ws.ShareMountPrefixFor(site, "alice"); ok {
		t.Fatal("wwwroot 之外的根目录不应可挂载")
	}
	if got := ws.SharedSiteMounts(bob); len(got) != 0 {
		t.Fatalf("越界根目录不应产生挂载: %+v", got)
	}

	// 空根目录 / 归属用户名缺失 → 不挂载
	site.Root = ""
	if _, ok := ws.ShareMountPrefixFor(site, "alice"); ok {
		t.Fatal("空根目录不应可挂载")
	}
	if _, ok := ws.ShareMountPrefixFor(site, ""); ok {
		t.Fatal("归属用户名缺失不应可挂载")
	}
}

// TestRootView rootView 换算口径:admin → 服务端绝对路径;归属人 → /home/<用户名>/<目录名>;
// 被共享者 → /home/<用户名>/@shared/<owner>/<目录名>;代理站无 root 与牢笼外根目录 → 空。
func TestRootView(t *testing.T) {
	ws := newTestWebsiteService(t)
	ws.Shares = newShareService(ws.DB)

	alice := &Viewer{ID: 2, Username: "alice", Role: "user"}
	bob := &Viewer{ID: 3, Username: "bob", Role: "user"}
	for _, u := range []model.User{
		{ID: alice.ID, Username: alice.Username, Role: "user", Status: "enabled"},
		{ID: bob.ID, Username: bob.Username, Role: "user", Status: "enabled"},
	} {
		if err := ws.DB.Create(&u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}

	insideRoot := filepath.Join(ws.wwwroot, "alice", "inside.example.com")
	sites := []model.Site{
		{UserID: alice.ID, Domains: []string{"inside.example.com"}, Type: model.SiteTypeStatic, Mode: model.SiteModeStatic, Root: insideRoot, Enabled: true},
		{UserID: alice.ID, Domains: []string{"outside.example.com"}, Type: model.SiteTypeStatic, Mode: model.SiteModeStatic, Root: filepath.Join(t.TempDir(), "outside.example.com"), Enabled: true},
		{UserID: alice.ID, Domains: []string{"p.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy, Enabled: true},
	}
	for i := range sites {
		if err := ws.DB.Create(&sites[i]).Error; err != nil {
			t.Fatalf("创建测试站点失败: %v", err)
		}
	}
	for i := range sites { // 三个站点都共享给 bob,验证可挂载口径差异
		if err := ws.Shares.Upsert(&model.ShareGrant{
			TargetType:   model.ShareTypeUser,
			TargetUserID: bob.ID,
			ResourceType: model.ShareResSite,
			ResourceKey:  siteShareKey(sites[i].ID),
			OwnerUserID:  alice.ID,
			Perms:        "view",
		}); err != nil {
			t.Fatalf("创建共享授权失败: %v", err)
		}
	}
	inside, outside, proxy := &sites[0], &sites[1], &sites[2]

	// admin → 绝对路径;代理站(无 root)恒空
	if got := ws.rootViewOf(testAdminViewer, inside); got != insideRoot {
		t.Fatalf("admin rootView 应为绝对路径: got %q", got)
	}
	if got := ws.rootViewOf(testAdminViewer, proxy); got != "" {
		t.Fatalf("代理站 rootView 应为空: got %q", got)
	}

	// 归属人 → 家目录视角;牢笼外根目录 → 空(不可达)
	if got := ws.rootViewOf(alice, inside); got != "/home/alice/inside.example.com" {
		t.Fatalf("归属人 rootView 应为 /home/alice/inside.example.com: got %q", got)
	}
	if got := ws.rootViewOf(alice, outside); got != "" {
		t.Fatalf("牢笼外根目录 rootView 应为空: got %q", got)
	}

	// 被共享者 → 经 GetSite/ListSites 装饰(Shared=true)得到挂载前缀;
	// wwwroot 外的站点虽可见但不挂载 → 空
	bobView, err := ws.GetSite(bob, inside.ID)
	if err != nil {
		t.Fatalf("被共享者查看站点失败: %v", err)
	}
	if bobView.RootView != "/home/bob/@shared/alice/inside.example.com" {
		t.Fatalf("被共享者 rootView 应为 /home/bob/@shared/alice/inside.example.com: got %q", bobView.RootView)
	}
	bobOutside, err := ws.GetSite(bob, outside.ID)
	if err != nil {
		t.Fatalf("被共享者查看牢笼外站点失败: %v", err)
	}
	if bobOutside.RootView != "" {
		t.Fatalf("不可挂载站点的被共享者 rootView 应为空: got %q", bobOutside.RootView)
	}
	list, err := ws.ListSites(bob)
	if err != nil {
		t.Fatalf("被共享者站点列表失败: %v", err)
	}
	for _, row := range list {
		if row.ID == inside.ID && row.RootView != "/home/bob/@shared/alice/inside.example.com" {
			t.Fatalf("列表装饰的 rootView 不符: got %q", row.RootView)
		}
	}
}

// TestSiteLogArchives 归档 glob 必须命中 caddy 实际命名(<基础名>-<时间戳>[-size].log.gz),
// 且不误伤相邻站点(如 site-2)与当前日志文件本身。
func TestSiteLogArchives(t *testing.T) {
	dir := t.TempDir()
	touch := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	touch("site-1.log")
	touch("site-1-2026-10-18T09-10-55.547-size.log.gz")
	touch("site-2.log")

	got, err := siteLogArchives(filepath.Join(dir, "site-1.log"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || filepath.Base(got[0]) != "site-1-2026-10-18T09-10-55.547-size.log.gz" {
		t.Fatalf("归档匹配结果不符: %v", got)
	}
}
