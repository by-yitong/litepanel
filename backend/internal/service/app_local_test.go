package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litepanel/internal/model"
)

// newTestLocalManager 构造测试用本地进程管理器(独立临时数据目录)。
func newTestLocalManager(t *testing.T) *LocalManager {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	return newLocalManager(db, dir)
}

// waitAppStatus 轮询应用状态至期望值(进程退出由 monitor 异步落库,上限 5s)。
func waitAppStatus(t *testing.T, lm *LocalManager, appID uint, want string) model.App {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var app model.App
		if err := lm.db.First(&app, appID).Error; err != nil {
			t.Fatalf("查询应用失败: %v", err)
		}
		if app.Status == want {
			return app
		}
		if time.Now().After(deadline) {
			t.Fatalf("应用 %d 等待状态 %s 超时(当前 %s)", appID, want, app.Status)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestLocalStartVenvMissing LocalManager.Start:VenvPath 非空但 <venv>/bin 不是目录 → 400。
func TestLocalStartVenvMissing(t *testing.T) {
	lm := newTestLocalManager(t)
	workdir := t.TempDir()
	app := model.App{
		Name: "venv-missing", Mode: model.AppModeLocal, Command: "sleep 1",
		Workdir: workdir, Status: model.AppStatusStopped,
		VenvPath: filepath.Join(workdir, ".venv"), // bin 目录不存在
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	err := lm.Start(&app)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("应返回 400,实际: %v", err)
	}
	if he.Msg != fmt.Sprintf("虚拟环境不存在,请先创建: %s", app.VenvPath) {
		t.Fatalf("错误信息不符: %s", he.Msg)
	}
}

// TestLocalStartVenvPATHOrder Start 成功路径:PATH 前置顺序为 <venv>/bin → <runtime bin> → $PATH。
func TestLocalStartVenvPATHOrder(t *testing.T) {
	lm := newTestLocalManager(t)
	dataDir := lm.dataDir
	workdir := t.TempDir()

	// venv bin 目录真实存在
	venvBin := filepath.Join(workdir, ".venv", "bin")
	if err := os.MkdirAll(venvBin, 0o755); err != nil {
		t.Fatal(err)
	}
	// 假 ready python 运行环境
	rtBinDir := filepath.Join(dataDir, "runtimes", "python", "3.13.0", "bin")
	if err := os.MkdirAll(rtBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rt := model.Runtime{
		Name: "python", Version: "3.13.0", Status: model.RuntimeStatusReady,
		InstallPath: filepath.Dir(rtBinDir), BinPath: filepath.Join(rtBinDir, "python3"),
	}
	if err := lm.db.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}

	app := model.App{
		Name: "path-order", Mode: model.AppModeLocal, Command: "echo $PATH",
		Workdir: workdir, Status: model.AppStatusStopped,
		VenvPath:  filepath.Join(workdir, ".venv"),
		RuntimeID: &rt.ID,
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}

	if err := lm.Start(&app); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	waitAppStatus(t, lm, app.ID, model.AppStatusStopped)

	data, err := os.ReadFile(lm.AppLogPath(&app))
	if err != nil {
		t.Fatalf("读取应用日志失败: %v", err)
	}
	got := strings.TrimSpace(string(data))
	sep := string(os.PathListSeparator)
	wantPrefix := venvBin + sep + rtBinDir + sep
	if !strings.HasPrefix(got, wantPrefix) {
		t.Fatalf("PATH 前置顺序不符:\n got %s\nwant prefix %s", got, wantPrefix)
	}
}
