package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// newTestPHPFPMService 独立临时目录构造 PHPFPMService(不真正安装运行环境)。
func newTestPHPFPMService(t *testing.T) *PHPFPMService {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	return newPHPFPMService(db, &config.Config{Port: "8899", DataDir: dir})
}

// phpSleepScript 假 php-fpm 二进制:常驻(sleep),模拟真实进程供启停判定。
const phpSleepScript = "#!/bin/sh\nexec sleep 60\n"

// mkReadyPHP 注入 ready php 运行环境记录并落盘假 php-fpm 二进制。
func mkReadyPHP(t *testing.T, svc *PHPFPMService, version string, isDefault bool, script string) model.Runtime {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin", "php-fpm")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := model.Runtime{
		Name: "php", Version: version, Status: model.RuntimeStatusReady,
		InstallPath: dir, BinPath: filepath.Join(dir, "bin", "php"), IsDefault: isDefault,
	}
	if err := svc.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	return rt
}

// waitRunning 轮询等待实例进入运行态(子进程启动有微小延迟)。
func waitRunning(t *testing.T, svc *PHPFPMService, minor string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if svc.IsRunning(minor) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("实例 %s 应在运行", minor)
}

// TestMajorMinor major.minor 解析:取前两段;单段原样。
func TestMajorMinor(t *testing.T) {
	cases := map[string]string{
		"8.2.29": "8.2", "8.4": "8.4", "7.4": "7.4",
		"10.1.3": "10.1", "8": "8", "": "",
	}
	for in, want := range cases {
		if got := MajorMinor(in); got != want {
			t.Fatalf("MajorMinor(%q) = %q, want %q", in, got, want)
		}
	}
	if !ValidMinor("8.2") || !ValidMinor("7.4") {
		t.Fatal("8.2/7.4 应为合法 minor")
	}
	for _, bad := range []string{"8", "8.2.3", "x.y", "../etc", "", "8.x"} {
		if ValidMinor(bad) {
			t.Fatalf("%q 不应为合法 minor", bad)
		}
	}
}

// TestPHPFPMWriteConfig 实例引导 conf 黄金测试:listen 为实例目录内 unix socket,各路径指向实例目录。
func TestPHPFPMWriteConfig(t *testing.T) {
	svc := newTestPHPFPMService(t)
	inst := svc.instance("8.2")
	wantUser, wantGroup := phpFPMUserGroup()
	if err := inst.writeConfig(); err != nil {
		t.Fatalf("writeConfig 失败: %v", err)
	}
	data, err := os.ReadFile(inst.configPath)
	if err != nil {
		t.Fatalf("配置应已落盘: %v", err)
	}
	want := "[global]\n" +
		"pid = " + filepath.Join(inst.dir, "php-fpm.pid") + "\n" +
		"error_log = " + inst.logPath + "\n" +
		"daemonize = no\n" +
		"\n" +
		"[www]\n" +
		"user = " + wantUser + "\n" +
		"group = " + wantGroup + "\n" +
		"listen = " + inst.socketPath + "\n" +
		"slowlog = " + inst.slowLogPath + "\n" +
		"request_slowlog_timeout = 3\n" +
		"pm = dynamic\n" +
		"pm.max_children = 8\n" +
		"pm.start_servers = 2\n" +
		"pm.min_spare_servers = 1\n" +
		"pm.max_spare_servers = 4\n"
	if string(data) != want {
		t.Fatalf("配置内容不符:\n--- got ---\n%s\n--- want ---\n%s", data, want)
	}
	if inst.dir != filepath.Join(svc.dir, "8.2") {
		t.Fatalf("实例目录不符: %s", inst.dir)
	}
}

// TestAddrFor 站点 FastCGI 地址解析:无运行环境 → 旧默认占位;空版本 → 默认 minor;
// 显式版本 → 对应实例 socket;非 php 站点 → 占位。
func TestAddrFor(t *testing.T) {
	svc := newTestPHPFPMService(t)
	phpSite := func(version string) *model.Site {
		return &model.Site{Type: model.SiteTypePHP, PHPVersion: version}
	}

	// 无 ready 运行环境:一律占位地址
	if got := svc.AddrFor(phpSite("")); got != "127.0.0.1:9000" {
		t.Fatalf("无运行环境时应返回占位地址: %s", got)
	}

	mkReadyPHP(t, svc, "8.4.8", true, phpSleepScript)
	if got := svc.AddrFor(phpSite("")); got != "unix/"+filepath.Join(svc.dir, "8.4", "fpm.sock") {
		t.Fatalf("空版本应解析默认 minor socket: %s", got)
	}
	if got := svc.AddrFor(phpSite("8.4")); got != "unix/"+filepath.Join(svc.dir, "8.4", "fpm.sock") {
		t.Fatalf("显式版本应解析对应实例 socket: %s", got)
	}
	static := &model.Site{Type: model.SiteTypeStatic}
	if got := svc.AddrFor(static); got != "127.0.0.1:9000" {
		t.Fatalf("非 php 站点应返回占位地址: %s", got)
	}
}

// TestRuntimeForMinor minor → 二进制来源解析:is_default 优先,其余取 version 字典序最大;
// 仅统计 ready 记录;无匹配 → nil。
func TestRuntimeForMinor(t *testing.T) {
	svc := newTestPHPFPMService(t)
	if rt := svc.runtimeForMinor("8.2"); rt != nil {
		t.Fatalf("无记录时应为 nil: %+v", rt)
	}

	older := mkReadyPHP(t, svc, "8.2.10", false, phpSleepScript)
	newest := mkReadyPHP(t, svc, "8.2.29", false, phpSleepScript)
	def := mkReadyPHP(t, svc, "8.2.21", true, phpSleepScript)

	// is_default 优先
	if got := svc.runtimeForMinor("8.2"); got == nil || got.ID != def.ID {
		t.Fatalf("默认版本应优先: %+v", got)
	}
	// 默认转 error → 回落字典序最大(8.2.29)
	if err := svc.DB.Model(&model.Runtime{}).Where("id = ?", def.ID).Update("status", model.RuntimeStatusError).Error; err != nil {
		t.Fatal(err)
	}
	if got := svc.runtimeForMinor("8.2"); got == nil || got.ID != newest.ID {
		t.Fatalf("默认失效后应取字典序最大: %+v(older=%d newest=%d)", got, older.ID, newest.ID)
	}
	// 不同 minor 互不影响
	mkReadyPHP(t, svc, "8.4.8", false, phpSleepScript)
	if got := svc.runtimeForMinor("8.4"); got == nil || got.Version != "8.4.8" {
		t.Fatalf("8.4 解析不符: %+v", got)
	}
	if rt := svc.runtimeForMinor("7.4"); rt != nil {
		t.Fatalf("未安装的 minor 应为 nil: %+v", rt)
	}
}

// TestEnsureRunningNotInstalled 未安装 minor → 400 固定文案;Stop 幂等。
func TestEnsureRunningNotInstalled(t *testing.T) {
	svc := newTestPHPFPMService(t)
	err := svc.EnsureRunning("8.2")
	assertSiteErr(t, 400, "PHP 8.2 未安装或未就绪", err)
	if svc.IsRunning("8.2") {
		t.Fatal("未安装时不应进入运行态")
	}
	if err := svc.Stop("8.2"); err != nil {
		t.Fatalf("未运行时 Stop 应幂等: %v", err)
	}
}

// TestMultiInstanceLifecycle 多实例并发启停互不影响:8.2/8.4 独立拉起,
// 停止其一不影响另一实例;restart 后仍在运行。
func TestMultiInstanceLifecycle(t *testing.T) {
	svc := newTestPHPFPMService(t)
	t.Cleanup(svc.StopAll)
	mkReadyPHP(t, svc, "8.2.29", false, phpSleepScript)
	mkReadyPHP(t, svc, "8.4.8", true, phpSleepScript)

	if err := svc.EnsureRunning("8.2"); err != nil {
		t.Fatalf("拉起 8.2 失败: %v", err)
	}
	if err := svc.EnsureRunning("8.4"); err != nil {
		t.Fatalf("拉起 8.4 失败: %v", err)
	}
	waitRunning(t, svc, "8.2")
	waitRunning(t, svc, "8.4")

	// 幂等:重复 EnsureRunning 不报错
	if err := svc.EnsureRunning("8.2"); err != nil {
		t.Fatalf("重复拉起应幂等: %v", err)
	}

	// 停 8.2 → 8.4 仍在运行
	if err := svc.Stop("8.2"); err != nil {
		t.Fatalf("停止 8.2 失败: %v", err)
	}
	if svc.IsRunning("8.2") {
		t.Fatal("8.2 应已停止")
	}
	waitRunning(t, svc, "8.4")

	// restart 8.2 → 恢复运行,8.4 不受影响
	if err := svc.Operate("8.2", "restart"); err != nil {
		t.Fatalf("重启 8.2 失败: %v", err)
	}
	waitRunning(t, svc, "8.2")
	waitRunning(t, svc, "8.4")

	svc.StopAll()
	if svc.IsRunning("8.2") || svc.IsRunning("8.4") {
		t.Fatal("StopAll 后不应有实例在运行")
	}
}

// TestStatusAllArray Status 返回数组:按 minor 升序列出全部已装版本,
// listenAddr/configPath 指向实例目录;无运行环境时空数组。
func TestStatusAllArray(t *testing.T) {
	svc := newTestPHPFPMService(t)

	// 空库 → 空数组(非 null)
	raw, err := json.Marshal(svc.StatusAll())
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "[]" {
		t.Fatalf("无运行环境时应为空数组: %s", raw)
	}

	mkReadyPHP(t, svc, "8.4.8", true, phpSleepScript)
	mkReadyPHP(t, svc, "8.2.29", false, phpSleepScript)
	items := svc.StatusAll()
	if len(items) != 2 {
		t.Fatalf("应列出 2 个 minor: %+v", items)
	}
	if items[0].Version != "8.2" || items[1].Version != "8.4" {
		t.Fatalf("minor 升序不符: %+v", items)
	}
	for _, st := range items {
		if !st.Installed || st.Running {
			t.Fatalf("已装未运行状态不符: %+v", st)
		}
		if st.ListenAddr != "unix/"+filepath.Join(svc.dir, st.Version, "fpm.sock") {
			t.Fatalf("listenAddr 不符: %+v", st)
		}
		if st.ConfigPath != filepath.Join(svc.dir, st.Version, "php-fpm.conf") {
			t.Fatalf("configPath 不符: %+v", st)
		}
		if st.BinaryPath == "" || !strings.Contains(st.BinaryPath, "php-fpm") {
			t.Fatalf("binaryPath 不符: %+v", st)
		}
	}
	// JSON 字段形状
	raw, _ = json.Marshal(items[0])
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"installed", "version", "running", "listenAddr", "binaryPath", "configPath"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("Status 元素缺少字段 %s: %v", key, data)
		}
	}
}

// TestRecoverMulti 启动恢复:enabled php 站点 distinct phpVersion(空按默认 minor 归并)
// 逐个拉起;disabled 站点不拉起;未装版本失败仅记日志不 panic。
func TestRecoverMulti(t *testing.T) {
	svc := newTestPHPFPMService(t)
	t.Cleanup(svc.StopAll)
	mkReadyPHP(t, svc, "8.4.8", true, phpSleepScript)
	mkReadyPHP(t, svc, "8.2.29", false, phpSleepScript)

	mk := func(version string, enabled bool) {
		t.Helper()
		if err := svc.DB.Create(&model.Site{
			Domains: []string{version + "-" + map[bool]string{true: "on", false: "off"}[enabled] + ".example.com"},
			Type:    model.SiteTypePHP, PHPVersion: version, Enabled: enabled,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	mk("8.2", true)
	mk("8.4", true)
	mk("", true)        // 空 → 默认 minor 8.4(与上一条归并)
	mk("7.4", false)    // disabled 不拉起
	mk("9.9", true)     // 未安装:失败仅记日志

	svc.Recover()
	waitRunning(t, svc, "8.2")
	waitRunning(t, svc, "8.4")
	if svc.IsRunning("7.4") || svc.IsRunning("9.9") {
		t.Fatal("disabled/未安装的版本不应被拉起")
	}
}

// TestBackfillSiteVersions 一次性回填:存量空 phpVersion 站点 → 默认 minor;
// 无 ready 运行环境时本次跳过(不写标记,下次启动重试);
// 执行后 Setting 标记,二次执行不再改库。
func TestBackfillSiteVersions(t *testing.T) {
	svc := newTestPHPFPMService(t)
	mk := func(domain string) {
		t.Helper()
		if err := svc.DB.Create(&model.Site{
			Domains: []string{domain}, Type: model.SiteTypePHP, Enabled: true,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	mk("one.example.com")
	mk("two.example.com")

	// 无 ready 运行环境:跳过回填,不写标记
	svc.BackfillSiteVersions()
	var sites []model.Site
	svc.DB.Where("type = ?", model.SiteTypePHP).Find(&sites)
	if len(sites) != 2 || sites[0].PHPVersion != "" || sites[1].PHPVersion != "" {
		t.Fatalf("无运行环境时不应回填: %+v", sites)
	}
	var setting model.Setting
	if err := svc.DB.First(&setting, "key = ?", phpfpmMultiSetting).Error; err == nil {
		t.Fatal("无运行环境时不应写入迁移标记")
	}

	// 有默认运行环境:回填默认 minor,写标记
	mkReadyPHP(t, svc, "8.4.8", true, phpSleepScript)
	svc.BackfillSiteVersions()
	for i := range sites {
		var site model.Site
		if err := svc.DB.First(&site, sites[i].ID).Error; err != nil {
			t.Fatal(err)
		}
		if site.PHPVersion != "8.4" {
			t.Fatalf("站点 %d 应回填默认 minor 8.4: %+v", sites[i].ID, site)
		}
	}
	if err := svc.DB.First(&setting, "key = ?", phpfpmMultiSetting).Error; err != nil {
		t.Fatalf("迁移标记应已写入: %v", err)
	}

	// 二次执行不再改库(手工改回空串保持不变)
	if err := svc.DB.Model(&model.Site{}).Where("id = ?", sites[1].ID).Update("php_version", "").Error; err != nil {
		t.Fatal(err)
	}
	svc.BackfillSiteVersions()
	var two model.Site
	if err := svc.DB.First(&two, sites[1].ID).Error; err != nil {
		t.Fatal(err)
	}
	if two.PHPVersion != "" {
		t.Fatalf("标记存在时不应再次回填: %+v", two)
	}
}
