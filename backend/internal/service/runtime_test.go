package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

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
