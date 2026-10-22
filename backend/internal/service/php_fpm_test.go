package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// newTestPHPFPMService 独立临时目录构造 PHPFPMService(不真正启动进程)。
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

// TestPHPFPMWriteConfig 最小 php-fpm.conf 内容黄金测试。
// user/group 取测试进程的当前用户(php-fpm 8.x 必须显式定义,缺省会初始化失败)。
func TestPHPFPMWriteConfig(t *testing.T) {
	svc := newTestPHPFPMService(t)
	wantUser, wantGroup := phpFPMUserGroup()
	if err := svc.writeConfig(); err != nil {
		t.Fatalf("writeConfig 失败: %v", err)
	}
	data, err := os.ReadFile(svc.configPath)
	if err != nil {
		t.Fatalf("配置应已落盘: %v", err)
	}
	want := "[global]\n" +
		"pid = " + filepath.Join(svc.dir, "php-fpm.pid") + "\n" +
		"error_log = " + svc.logPath + "\n" +
		"daemonize = no\n" +
		"slowlog = " + svc.SlowLogPath() + "\n" +
		"request_slowlog_timeout = 3\n" +
		"\n" +
		"[www]\n" +
		"user = " + wantUser + "\n" +
		"group = " + wantGroup + "\n" +
		"listen = 127.0.0.1:9000\n" +
		"pm = dynamic\n" +
		"pm.max_children = 8\n" +
		"pm.start_servers = 2\n" +
		"pm.min_spare_servers = 1\n" +
		"pm.max_spare_servers = 4\n"
	if string(data) != want {
		t.Fatalf("配置内容不符:\n--- got ---\n%s\n--- want ---\n%s", data, want)
	}
}

// TestPHPFPMStatusNotInstalled 未安装时的 Status 形状(JSON 字段平铺)。
func TestPHPFPMStatusNotInstalled(t *testing.T) {
	svc := newTestPHPFPMService(t)
	raw, err := json.Marshal(svc.Status())
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"installed", "version", "running", "listenAddr", "binaryPath", "configPath"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("Status 缺少字段 %s: %v", key, data)
		}
	}
	if data["installed"] != false || data["running"] != false || data["version"] != "" || data["binaryPath"] != "" {
		t.Fatalf("未安装状态不符: %v", data)
	}
	if data["listenAddr"] != "127.0.0.1:9000" {
		t.Fatalf("默认监听地址不符: %v", data)
	}
	if data["configPath"] != svc.configPath {
		t.Fatalf("configPath 不符: %v", data)
	}
}

// TestPHPFPMListenAddrEnv LITEPANEL_PHP_FPM_ADDR 覆盖默认监听地址。
func TestPHPFPMListenAddrEnv(t *testing.T) {
	t.Setenv("LITEPANEL_PHP_FPM_ADDR", "127.0.0.1:9100")
	svc := newTestPHPFPMService(t)
	if svc.ListenAddr() != "127.0.0.1:9100" {
		t.Fatalf("环境变量覆盖未生效: %s", svc.ListenAddr())
	}
	if err := svc.writeConfig(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(svc.configPath)
	if !strings.Contains(string(data), "listen = 127.0.0.1:9100") {
		t.Fatalf("配置应使用覆盖后的监听地址:\n%s", data)
	}
}

// TestPHPFPMBinPathSelection BinPath 选择:优先 is_default,其次 id 最小;仅统计 ready 记录。
func TestPHPFPMBinPathSelection(t *testing.T) {
	svc := newTestPHPFPMService(t)
	mk := func(version string, isDefault bool, status string) *model.Runtime {
		dir := t.TempDir()
		bin := filepath.Join(dir, "bin", "php-fpm")
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		rt := &model.Runtime{
			Name: "php", Version: version, Status: status,
			InstallPath: dir, BinPath: filepath.Join(dir, "bin", "php"), IsDefault: isDefault,
		}
		if err := svc.DB.Create(rt).Error; err != nil {
			t.Fatal(err)
		}
		return rt
	}

	// 无记录 → 空串、未装
	if got := svc.BinPath(); got != "" {
		t.Fatalf("无 ready 记录时 BinPath 应为空: %s", got)
	}
	if svc.IsInstalled() {
		t.Fatal("无 ready 记录时不应视为已安装")
	}

	// 后建但 is_default=true → 优先
	first := mk("8.3.21", false, model.RuntimeStatusReady)
	def := mk("8.4.8", true, model.RuntimeStatusReady)
	want := filepath.Join(def.InstallPath, "bin", "php-fpm")
	if got := svc.BinPath(); got != want {
		t.Fatalf("默认版本优先不符:\n got %s\nwant %s", got, want)
	}
	if !svc.IsInstalled() {
		t.Fatal("存在 ready php 运行环境且文件落盘时应视为已安装")
	}

	// 默认版本转为 error → 回落 id 最小的 ready 版本
	if err := svc.DB.Model(&model.Runtime{}).Where("id = ?", def.ID).Update("status", model.RuntimeStatusError).Error; err != nil {
		t.Fatal(err)
	}
	want = filepath.Join(first.InstallPath, "bin", "php-fpm")
	if got := svc.BinPath(); got != want {
		t.Fatalf("默认版本失效后应回落 id 最小:\n got %s\nwant %s", got, want)
	}
}

// TestPHPFPMStartNotInstalled 未安装时 Start → 400 固定文案(不真正启动进程)。
func TestPHPFPMStartNotInstalled(t *testing.T) {
	svc := newTestPHPFPMService(t)
	err := svc.Start()
	assertSiteErr(t, 400, "PHP 运行环境未安装", err)
	if svc.IsRunning() {
		t.Fatal("未安装时不应进入运行态")
	}
	// Stop 幂等
	if err := svc.Stop(); err != nil {
		t.Fatalf("未运行时 Stop 应幂等: %v", err)
	}
}
