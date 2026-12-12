package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// newTestRuntimeService 构造测试用运行环境服务(独立临时数据目录)。
func newTestRuntimeService(t *testing.T) (*RuntimeService, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	cfg := &config.Config{Port: "8899", DataDir: dir}
	return newRuntimeService(db, cfg, newTaskManager(db, dir)), cfg
}

// withReadyRuntime 注入一条 ready 运行环境记录并落盘假主程序,返回记录。
func withReadyRuntime(t *testing.T, rs *RuntimeService, name, version string, isDefault bool) model.Runtime {
	t.Helper()
	dir := rs.installPath(name, version)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin", name)
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rt := model.Runtime{
		Name: name, Version: version, Status: model.RuntimeStatusReady,
		InstallPath: dir, BinPath: bin, IsDefault: isDefault,
	}
	if err := rs.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	return rt
}

// TestPHPUninstallVersionGuard php 卸载保护(v0.16 多实例):被卸载 minor 仍被站点
// phpVersion 引用且无其他 ready 来源 → 400;同 minor 另有来源 → 放行;无引用 → 放行。
func TestPHPUninstallVersionGuard(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	fpm := newPHPFPMService(rs.DB, rs.Cfg)
	rs.PHPFPM = fpm

	mkPHP := func(version string, isDefault bool) model.Runtime {
		t.Helper()
		return withReadyRuntime(t, rs, "php", version, isDefault)
	}
	mkSite := func(domain, phpVersion string) {
		t.Helper()
		if err := rs.DB.Create(&model.Site{
			Domains: []string{domain}, Type: model.SiteTypePHP, PHPVersion: phpVersion, Enabled: true,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 8.2 唯一来源 + 站点引用 → 400
	sole := mkPHP("8.2.29", false)
	mkPHP("8.4.8", true)
	mkSite("guard.example.com", "8.2")
	_, err := rs.Uninstall(nil, sole.ID)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 || he.Msg != "仍有站点使用 PHP 8.2,请先切换这些站点的版本" {
		t.Fatalf("唯一来源被引用应 400,实际: %v", err)
	}

	// 同 minor 补一个 ready 来源 → 放行(解析规则自然落到其余版本)
	mkPHP("8.2.21", false)
	task, err := rs.Uninstall(nil, sole.ID)
	if err != nil {
		t.Fatalf("同 minor 另有来源应放行: %v", err)
	}
	waitRuntimeUninstalled(t, rs, sole.ID, task.ID)

	// 无站点引用的版本 → 放行
	orphan := mkPHP("7.4", false)
	task, err = rs.Uninstall(nil, orphan.ID)
	if err != nil {
		t.Fatalf("无引用版本应放行: %v", err)
	}
	waitRuntimeUninstalled(t, rs, orphan.ID, task.ID)

	// 非 php 运行环境不受该保护约束(沿用通用校验)
	node := withReadyRuntime(t, rs, "node", "22.11.0", false)
	if _, err := rs.Uninstall(nil, node.ID); err != nil {
		t.Fatalf("非 php 卸载应放行: %v", err)
	}
}

// TestPHPUninstallKeepServing 放行卸载(同 minor 另有来源且仍有站点引用)后,
// 任务成功时用剩余来源拉回实例:站点不 502,二进制切到剩余版本。
func TestPHPUninstallKeepServing(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	fpm := newPHPFPMService(rs.DB, rs.Cfg)
	rs.PHPFPM = fpm
	t.Cleanup(fpm.StopAll)

	older := mkReadyPHP(t, fpm, "8.2.21", false, phpSleepScript)
	newest := mkReadyPHP(t, fpm, "8.2.29", true, phpSleepScript)
	if err := rs.DB.Create(&model.Site{
		Domains: []string{"keep.example.com"}, Type: model.SiteTypePHP, PHPVersion: "8.2", Enabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 实例随默认来源(8.2.29)运行中
	if err := fpm.EnsureRunning("8.2"); err != nil {
		t.Fatalf("拉起 8.2 失败: %v", err)
	}
	waitRunning(t, fpm, "8.2")
	before := fpm.StatusAll()
	foundBefore := false
	for _, st := range before {
		if st.Version == "8.2" && st.Running && st.BinaryPath == filepath.Join(newest.InstallPath, "bin", "php-fpm") {
			foundBefore = true
		}
	}
	if !foundBefore {
		t.Fatalf("卸载前实例应使用默认来源二进制: %+v", before)
	}

	task, err := rs.Uninstall(nil, newest.ID)
	if err != nil {
		t.Fatalf("同 minor 另有来源应放行: %v", err)
	}
	waitRuntimeUninstalled(t, rs, newest.ID, task.ID)
	waitRunning(t, fpm, "8.2")

	statuses := fpm.StatusAll()
	foundAfter := false
	for _, st := range statuses {
		if st.Version == "8.2" && st.Running && st.BinaryPath == filepath.Join(older.InstallPath, "bin", "php-fpm") {
			foundAfter = true
		}
	}
	if !foundAfter {
		t.Fatalf("卸载后实例应由剩余来源(8.2.21)接管运行: %+v", statuses)
	}
}

// waitRuntimeUninstalled 等待卸载任务完成并断言记录已删除。
func waitRuntimeUninstalled(t *testing.T, rs *RuntimeService, runtimeID, taskID uint) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var task model.Task
		if err := rs.DB.First(&task, taskID).Error; err == nil {
			if task.Status == model.TaskStatusSuccess {
				var count int64
				rs.DB.Model(&model.Runtime{}).Where("id = ?", runtimeID).Count(&count)
				if count != 0 {
					t.Fatalf("运行环境 %d 应已删除", runtimeID)
				}
				return
			}
			if task.Status == model.TaskStatusFailed || task.Status == model.TaskStatusCanceled {
				t.Fatalf("卸载任务未成功: %s %s", task.Status, task.Error)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("卸载任务 %d 等待超时", taskID)
}

// TestRuntimeUnlink unlink:软链删除(不存在视为成功)、is_default 全部清空、未知 id 404。
func TestRuntimeUnlink(t *testing.T) {
	rs, cfg := newTestRuntimeService(t)
	def := withReadyRuntime(t, rs, "php", "7.4", true)
	other := withReadyRuntime(t, rs, "php", "8.4.8", false)
	keep := withReadyRuntime(t, rs, "node", "22.11.0", true)

	// 预置 dataDir/bin 软链(php → 7.4,node → 22.11.0)
	link := rs.binLink("php")
	if err := rs.ensureDefaultSymlink("php", def.BinPath); err != nil {
		t.Fatal(err)
	}
	if err := rs.ensureDefaultSymlink("node", keep.BinPath); err != nil {
		t.Fatal(err)
	}

	updated, err := rs.Unlink(other.ID)
	if err != nil {
		t.Fatalf("unlink 失败: %v", err)
	}
	if updated.IsDefault {
		t.Fatal("unlink 后该版本 isDefault 应为 false")
	}

	// php 软链已删除,node 软链不受影响
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("php 软链应已删除: %v", err)
	}
	if nodeLink, err := os.Readlink(rs.binLink("node")); err != nil || nodeLink != keep.BinPath {
		t.Fatalf("node 软链不应受影响: %v", err)
	}

	// 该 name 全部版本 is_default=false
	var phps []model.Runtime
	rs.DB.Where("name = ?", "php").Find(&phps)
	if len(phps) != 2 {
		t.Fatalf("php 版本数不符: %+v", phps)
	}
	for _, rt := range phps {
		if rt.IsDefault {
			t.Fatalf("php %s isDefault 应已清空", rt.Version)
		}
	}

	// 软链不存在时再次 unlink → 仍成功(幂等)
	if _, err := rs.Unlink(def.ID); err != nil {
		t.Fatalf("软链不存在时 unlink 应成功: %v", err)
	}

	// 未知 id → 404
	_, err = rs.Unlink(9999)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("未知 id 应 404,实际: %v", err)
	}

	// dataDir 应为 cfg.DataDir(软链路径派生自它)
	if got := rs.binLink("php"); got != filepath.Join(cfg.DataDir, "bin", "php") {
		t.Fatalf("软链路径不符: %s", got)
	}
}
