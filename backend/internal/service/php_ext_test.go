package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// ---------- 测试脚手架 ----------

// withSourcePHPRuntime 构造 flavor=source 的假 ready php runtime:
// 假 php(-m 输出 Core + 扩展目录内全部 .so 名,模拟真实加载行为)、
// 假 php-config(--extension-dir 输出 extDir)、假 phpize(no-op)。
func withSourcePHPRuntime(t *testing.T, rs *RuntimeService, version, extDir string) model.Runtime {
	t.Helper()
	dir := rs.installPath("php", version)
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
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
	if err := os.WriteFile(filepath.Join(binDir, "phpize"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := model.Runtime{
		Name: "php", Version: version, Status: model.RuntimeStatusReady,
		InstallPath: dir, BinPath: filepath.Join(binDir, "php"),
		Flavor: model.RuntimeFlavorSource, IsDefault: true,
	}
	if err := rs.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	return rt
}

// withNoopSysDeps 注入系统依赖安装 no-op,并记录调用到的依赖清单。
func withNoopSysDeps(t *testing.T) *[]phpExtSysDeps {
	t.Helper()
	orig := phpExtInstallSysDeps
	recorded := &[]phpExtSysDeps{}
	phpExtInstallSysDeps = func(s *RuntimeService, ctx context.Context, taskID uint, log *TaskLogger, deps phpExtSysDeps) error {
		*recorded = append(*recorded, deps)
		return nil
	}
	t.Cleanup(func() { phpExtInstallSysDeps = orig })
	return recorded
}

// withFakeBuildEnv 注入包管理器与特权探测(安装/卸载同步校验用,避免测试依赖真实环境)。
func withFakeBuildEnv(t *testing.T) {
	t.Helper()
	origPM, origPriv := phpBuildPM, phpBuildPrivileged
	phpBuildPM = func() (string, string) { return phpPMKeyDnf, "dnf" }
	phpBuildPrivileged = func(ctx context.Context) bool { return true }
	t.Cleanup(func() { phpBuildPM = origPM; phpBuildPrivileged = origPriv })
}

// buildPeclTarball 构造假 pecl 源码包(tgz,顶层目录 <pkg>-<ver>/):configure(sh 脚本,
// 执行时写 .configured 标记)与 Makefile(all/install 目标用 $(shell php-config --extension-dir)
// 定位扩展目录,install 拷贝假 .so)。
func buildPeclTarball(t *testing.T, pkg, ver string) []byte {
	t.Helper()
	top := pkg + "-" + ver
	configure := "#!/bin/sh\necho configured > .configured\n"
	makefile := "all:\n" +
		"\tcp " + pkg + ".so " + pkg + ".built\n" +
		"install:\n" +
		"\tcp " + pkg + ".so \"$(shell php-config --extension-dir)/" + pkg + ".so\"\n"

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	writeEntry := func(name string, typeflag byte, mode int64, body string) {
		hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(body)), Typeflag: typeflag}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry(top+"/", tar.TypeDir, 0o755, "") // 顶层目录条目(ExtractTarGzStrip1 跳过)
	writeEntry(top+"/configure", tar.TypeReg, 0o755, configure)
	writeEntry(top+"/Makefile", tar.TypeReg, 0o644, makefile)
	writeEntry(top+"/"+pkg+".so", tar.TypeReg, 0o644, "fake-so:"+pkg)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withFakePeclServer 假 pecl 服务器:任意路径返回 <pkg>-<ver> 的假源码包;注入下载 URL。
func withFakePeclServer(t *testing.T, pkg, ver string) {
	t.Helper()
	body := buildPeclTarball(t, pkg, ver)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(body)
	}))
	t.Cleanup(ts.Close)
	orig := phpPeclTarballURL
	phpPeclTarballURL = func(p, v string) string { return ts.URL + "/get/" + p + "-" + v + ".tgz" }
	t.Cleanup(func() { phpPeclTarballURL = orig })
}

// withPeclLatest 假 pecl latest.txt 服务器,注入查询 URL;code 非 200 时返回该状态码。
func withPeclLatest(t *testing.T, ver string, code int) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(ver))
	}))
	t.Cleanup(ts.Close)
	orig := phpPeclLatestURL
	phpPeclLatestURL = func(pkg string) string { return ts.URL + "/rest/r/" + pkg + "/latest.txt" }
	t.Cleanup(func() { phpPeclLatestURL = orig })
}

// seedIni 落盘初始 php.ini。
func seedIni(t *testing.T, rs *RuntimeService, rt *model.Runtime, content string) string {
	t.Helper()
	iniPath := rs.phpIniPath(rt)
	if err := os.MkdirAll(filepath.Dir(iniPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(iniPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return iniPath
}

// ---------- 注册表扩展安装全流程 ----------

// TestPHPExtInstallPeclTask 完整安装流程(假 runtime + 假 pecl 服务器 + 依赖 no-op):
// 任务 success、ini 出现 extension=redis.so、php -m 校验经过(make install 的 so 落扩展目录后
// 假 php -m 才会输出 redis)、so 落扩展目录、其他 ini 行保留。
func TestPHPExtInstallPeclTask(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	withFakeBuildEnv(t)
	extDir := t.TempDir()
	rt := withSourcePHPRuntime(t, rs, "8.4.26", extDir)
	deps := withNoopSysDeps(t)
	withFakePeclServer(t, "redis", "6.3.0")

	iniPath := seedIni(t, rs, &rt, "memory_limit = 128M\nextension = pdo.so\n")

	_, task, err := rs.InstallPHPExtension(nil, rt.ID, "redis")
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	info := waitTaskStatus(t, rs.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("安装任务应成功: %s, err=%s", info.Status, info.Err)
	}
	if task.Type != model.TaskTypePhpExtInstall {
		t.Fatalf("任务类型应为 php_ext_install: %s", task.Type)
	}
	if task.Name != "安装扩展 redis PHP 8.4.26" {
		t.Fatalf("任务名不符: %s", task.Name)
	}

	// ini 出现 extension=redis.so,其他行保留
	data, _ := os.ReadFile(iniPath)
	text := string(data)
	if !strings.Contains(text, "extension = redis.so") {
		t.Fatalf("ini 应含 extension = redis.so: %q", text)
	}
	if !strings.Contains(text, "memory_limit = 128M") || !strings.Contains(text, "extension = pdo.so") {
		t.Fatalf("ini 原有行应保留: %q", text)
	}

	// so 落扩展目录(假 Makefile 拷贝目标 = php-config --extension-dir)
	if _, err := os.Stat(filepath.Join(extDir, "redis.so")); err != nil {
		t.Fatalf("redis.so 应落扩展目录: %v", err)
	}
	// configure 标记(假 configure 执行过)
	if _, err := os.Stat(filepath.Join(rs.Cfg.DataDir, "source", "php", "ext", "redis-6.3.0", ".configured")); err != nil {
		t.Fatalf("configure 应已执行: %v", err)
	}
	// php -m 校验经过:再跑一次确认假 php 现在输出 redis
	set, err := rs.phpExtInstalledSet(context.Background(), &rt)
	if err != nil || !phpExtModuleLoaded(set, "redis") {
		t.Fatalf("php -m 应含 redis: %v err=%v", set, err)
	}
	// redis 无系统依赖:no-op 注入未被调用
	if len(*deps) != 0 {
		t.Fatalf("redis 无系统依赖,不应触发安装: %v", *deps)
	}

	// 已安装 → 400
	_, _, err = rs.InstallPHPExtension(nil, rt.ID, "redis")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "已安装") {
		t.Fatalf("重复安装应 400: %v", err)
	}
}

// TestPHPExtInstallSysDepsAndUnsupported 带系统依赖的扩展走依赖注入;版本表外的 PHP 主版本 → 任务失败。
func TestPHPExtInstallSysDepsAndUnsupported(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	withFakeBuildEnv(t)
	extDir := t.TempDir()

	// memcached:apt/dnf 依赖清单传给注入点
	rt := withSourcePHPRuntime(t, rs, "8.3.35", extDir)
	withFakePeclServer(t, "memcached", "3.4.0")
	deps := withNoopSysDeps(t)
	_, task, err := rs.InstallPHPExtension(nil, rt.ID, "memcached")
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	info := waitTaskStatus(t, rs.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("memcached 安装任务应成功: %s, err=%s", info.Status, info.Err)
	}
	if len(*deps) != 1 || len((*deps)[0].Apt) == 0 || (*deps)[0].Apt[0] != "libmemcached-dev" || (*deps)[0].Dnf[0] != "libmemcached-devel" {
		t.Fatalf("系统依赖清单应传给注入点: %v", *deps)
	}

	// 主版本不在 ExtVersions 表(假造 9.0)→ 任务失败,信息含「不支持的 PHP 版本」
	rt9 := withSourcePHPRuntime(t, rs, "9.0.1", extDir)
	_, task2, err := rs.InstallPHPExtension(nil, rt9.ID, "redis")
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	info2 := waitTaskStatus(t, rs.Tasks, task2.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info2.Status != model.TaskStatusFailed || !strings.Contains(info2.Err, "不支持的 PHP 版本") {
		t.Fatalf("表外主版本任务应失败: %s, err=%s", info2.Status, info2.Err)
	}
}

// TestPHPExtInstallValidations 同步校验:非 source flavor 400;未注册表 400;非 ready 400。
func TestPHPExtInstallValidations(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	withFakeBuildEnv(t)
	extDir := t.TempDir()
	rt := withSourcePHPRuntime(t, rs, "8.4.26", extDir)

	// 静态 flavor(手插一条)→ 400
	staticRT := model.Runtime{Name: "php", Version: "8.2.34", Status: model.RuntimeStatusReady,
		InstallPath: filepath.Join(rs.installPath("php", "8.2.34")), BinPath: filepath.Join(rs.installPath("php", "8.2.34"), "bin", "php")}
	if err := rs.DB.Create(&staticRT).Error; err != nil {
		t.Fatal(err)
	}
	var he *HTTPError
	_, _, err := rs.InstallPHPExtension(nil, staticRT.ID, "redis")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "静态编译 PHP 不支持在线安装扩展") {
		t.Fatalf("static flavor 应 400: %v", err)
	}

	// 注册表外 → 400
	_, _, err = rs.InstallPHPExtension(nil, rt.ID, "mcrypt")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "不支持的扩展") {
		t.Fatalf("注册表外扩展应 400: %v", err)
	}

	// 未知 id → 404
	_, _, err = rs.InstallPHPExtension(nil, 9999, "redis")
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("未知 id 应 404: %v", err)
	}
}

// TestPHPExtTaskBusy 进行中扩展任务阻塞新的安装/卸载(400「有扩展任务进行中」)。
func TestPHPExtTaskBusy(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	withFakeBuildEnv(t)
	extDir := t.TempDir()
	rt := withSourcePHPRuntime(t, rs, "8.4.26", extDir)

	running := model.Task{Type: model.TaskTypePhpExtInstall, Name: "busy", Status: model.TaskStatusRunning, TargetType: "runtime", TargetID: &rt.ID}
	if err := rs.DB.Create(&running).Error; err != nil {
		t.Fatal(err)
	}
	var he *HTTPError
	_, _, err := rs.InstallPHPExtension(nil, rt.ID, "apcu")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "有扩展任务进行中") {
		t.Fatalf("进行中任务应阻塞安装: %v", err)
	}
	// 卸载同样被阻塞(需先满足已安装判定)
	soPath := filepath.Join(extDir, "redis.so")
	if err := os.WriteFile(soPath, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err = rs.UninstallPHPExtension(nil, rt.ID, "redis")
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("进行中任务应阻塞卸载: %v", err)
	}

	// 任务结束 → 不再 busy
	rs.DB.Model(&model.Task{}).Where("id = ?", running.ID).Update("status", model.TaskStatusSuccess)
	if rs.phpExtTaskBusy(rt.ID) {
		t.Fatal("任务结束后不应 busy")
	}
}

// ---------- 自定义 pecl ----------

// TestPHPExtPeclLatest 自定义 pecl:latest.txt 解析;非 200 → 400「pecl 上不存在该包」。
func TestPHPExtPeclLatest(t *testing.T) {
	withPeclLatest(t, "7.4.9\n", 200)
	ver, err := phpPeclLatestVersion(nil, "mypkg")
	if err != nil || ver != "7.4.9" {
		t.Fatalf("latest.txt 解析不符: %q err=%v", ver, err)
	}

	withPeclLatest(t, "not found", 404)
	_, err = phpPeclLatestVersion(nil, "nopkg")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "pecl 上不存在该包") {
		t.Fatalf("404 包应 400: %v", err)
	}
}

// TestPHPExtPeclCustomInstall 自定义 pecl 全流程:version 空 → latest.txt 取版 →
// 动态条目安装成功;非法包名 400。
func TestPHPExtPeclCustomInstall(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	withFakeBuildEnv(t)
	extDir := t.TempDir()
	rt := withSourcePHPRuntime(t, rs, "8.5.11", extDir)
	withFakePeclServer(t, "mypkg", "1.2.3")
	withPeclLatest(t, "1.2.3", 200)
	withNoopSysDeps(t)

	// 非法包名 → 400
	var he *HTTPError
	_, _, err := rs.InstallPHPExtensionPecl(nil, rt.ID, "Bad-Pkg", "")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "非法的 pecl 包名") {
		t.Fatalf("非法包名应 400: %v", err)
	}
	_, _, err = rs.InstallPHPExtensionPecl(nil, rt.ID, strings.Repeat("a", 65), "")
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("超长包名应 400: %v", err)
	}

	// version 空 → latest.txt 解析 1.2.3 → 全流程成功
	_, task, err := rs.InstallPHPExtensionPecl(nil, rt.ID, "mypkg", "")
	if err != nil {
		t.Fatalf("创建自定义 pecl 任务失败: %v", err)
	}
	info := waitTaskStatus(t, rs.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("自定义 pecl 任务应成功: %s, err=%s", info.Status, info.Err)
	}
	iniPath := rs.phpIniPath(&rt)
	data, _ := os.ReadFile(iniPath)
	if !strings.Contains(string(data), "extension = mypkg.so") {
		t.Fatalf("ini 应含 extension = mypkg.so: %q", data)
	}
	if _, err := os.Stat(filepath.Join(extDir, "mypkg.so")); err != nil {
		t.Fatalf("mypkg.so 应落扩展目录: %v", err)
	}

	// 指定 version 的自定义 pecl
	withFakePeclServer(t, "other", "2.0.0")
	_, task2, err := rs.InstallPHPExtensionPecl(nil, rt.ID, "other", "2.0.0")
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	info2 := waitTaskStatus(t, rs.Tasks, task2.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info2.Status != model.TaskStatusSuccess {
		t.Fatalf("指定版本任务应成功: %s, err=%s", info2.Status, info2.Err)
	}
}

// ---------- 卸载 ----------

// TestPHPExtUninstallTask 卸载流程:ini 行被删(extension 与 zend_extension 两键)、
// so 被删、其他 extension 行保留。
func TestPHPExtUninstallTask(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	extDir := t.TempDir()
	rt := withSourcePHPRuntime(t, rs, "8.4.26", extDir)
	iniPath := seedIni(t, rs, &rt,
		"extension = pdo.so\nextension = redis.so\nzend_extension = xdebug.so\nmemory_limit = 128M\n")
	if err := os.WriteFile(filepath.Join(extDir, "redis.so"), []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, task, err := rs.UninstallPHPExtension(nil, rt.ID, "redis")
	if err != nil {
		t.Fatalf("创建卸载任务失败: %v", err)
	}
	if task.Type != model.TaskTypePhpExtUninstall || task.Name != "卸载扩展 redis PHP 8.4.26" {
		t.Fatalf("任务类型/名不符: %s %s", task.Type, task.Name)
	}
	info := waitTaskStatus(t, rs.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("卸载任务应成功: %s, err=%s", info.Status, info.Err)
	}

	data, _ := os.ReadFile(iniPath)
	text := string(data)
	if strings.Contains(text, "redis.so") {
		t.Fatalf("redis.so 行应已删除: %q", text)
	}
	if !strings.Contains(text, "extension = pdo.so") || !strings.Contains(text, "zend_extension = xdebug.so") || !strings.Contains(text, "memory_limit = 128M") {
		t.Fatalf("其他行应保留: %q", text)
	}
	if _, err := os.Stat(filepath.Join(extDir, "redis.so")); !os.IsNotExist(err) {
		t.Fatalf("redis.so 应已删除: %v", err)
	}

	// 未安装 → 400
	_, _, err = rs.UninstallPHPExtension(nil, rt.ID, "apcu")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "未安装该扩展") {
		t.Fatalf("未安装扩展卸载应 400: %v", err)
	}
}

// ---------- 列表 ----------

// TestPHPExtensionsList 列表:installed 实测(假 php -m)、自定义扩展追加、
// static flavor 全 false、ioncube/opcache supported。
func TestPHPExtensionsList(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	extDir := t.TempDir()
	rt := withSourcePHPRuntime(t, rs, "8.4.26", extDir)
	seedIni(t, rs, &rt, "zend_extension = opcache.so\nextension = redis.so\nextension = mycustom.so\n")
	// redis.so 落扩展目录 → 假 php -m 输出含 redis(installed 实测)
	if err := os.WriteFile(filepath.Join(extDir, "redis.so"), []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	list, err := rs.PHPExtensions(context.Background(), rt.ID)
	if err != nil {
		t.Fatalf("PHPExtensions 失败: %v", err)
	}
	if list.Flavor != "source" || list.Busy {
		t.Fatalf("flavor/busy 不符: %+v", list)
	}
	byName := map[string]PHPExtView{}
	for _, v := range list.Extensions {
		byName[v.Name] = v
	}
	// redis:so 已在扩展目录(假 php -m 输出)→ installed 实测 true
	if v := byName["redis"]; !v.Installed || !v.Supported || v.Type != "缓存器" {
		t.Fatalf("redis 条目不符: %+v", v)
	}
	// apcu:未装 → installed false;8.4 在表 → supported true
	if v := byName["apcu"]; v.Installed || !v.Supported {
		t.Fatalf("apcu 条目不符: %+v", v)
	}
	// opcache(config):supported true
	if v := byName["opcache"]; !v.Supported {
		t.Fatalf("opcache 应 supported: %+v", v)
	}
	// ioncube(copy):supported true
	if v := byName["ioncube"]; !v.Supported {
		t.Fatalf("ioncube 应 supported: %+v", v)
	}
	// 自定义扩展追加
	if v := byName["mycustom"]; !v.Installed || v.Type != "自定义(pecl)" || v.Supported != true {
		t.Fatalf("自定义扩展应追加: %+v", v)
	}
	// 注册表内的 opcache/redis 不应重复追加
	count := 0
	for _, v := range list.Extensions {
		if v.Name == "redis" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("注册表条目不应重复: %d", count)
	}

	// static flavor:installed 全 false、flavor 归一为 static
	staticRT := model.Runtime{Name: "php", Version: "8.2.34", Status: model.RuntimeStatusReady,
		InstallPath: rs.installPath("php", "8.2.34"), BinPath: filepath.Join(rs.installPath("php", "8.2.34"), "bin", "php")}
	if err := rs.DB.Create(&staticRT).Error; err != nil {
		t.Fatal(err)
	}
	list2, err := rs.PHPExtensions(context.Background(), staticRT.ID)
	if err != nil {
		t.Fatalf("static 列表失败: %v", err)
	}
	if list2.Flavor != "static" {
		t.Fatalf("static flavor 应归一: %q", list2.Flavor)
	}
	for _, v := range list2.Extensions {
		if v.Installed {
			t.Fatalf("static flavor installed 应全 false: %+v", v)
		}
	}
}

// TestPHPExtIniLoaders ini 加载行解析:激活行提取、注释/空行忽略、引号与行内注释剥离。
func TestPHPExtIniLoaders(t *testing.T) {
	raw := "; head\n" +
		"extension = pdo.so\n" +
		"extension=redis.so ; inline\n" +
		"zend_extension = \"xdebug.so\"\n" +
		"; extension = commented.so\n" +
		"memory_limit = 128M\n" +
		"[PHP]\n"
	got := phpExtIniLoaders(raw)
	want := []string{"pdo.so", "redis.so", "xdebug.so"}
	if len(got) != len(want) {
		t.Fatalf("解析不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("解析不符: %v", got)
		}
	}
}
