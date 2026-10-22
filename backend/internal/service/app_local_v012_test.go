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

// ---------- parseEnvFile(v0.12)----------

// overrideAutoRestartDelay 缩短守护拉起延迟(测试结束恢复),配合包级 var 的可覆盖设计。
func overrideAutoRestartDelay(t *testing.T, d time.Duration) {
	t.Helper()
	old := autoRestartDelay
	autoRestartDelay = d
	t.Cleanup(func() { autoRestartDelay = old })
}

// TestParseEnvFileOK 注释/空行跳过、键值两侧空白去除、成对单/双引号剥离、空值保留。
func TestParseEnvFileOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.env")
	content := "# 注释行\n\nFOO=bar\n  SPACED = spaced  \nQUOTED=\"double quoted\"\nSINGLE='single quoted'\nEMPTY=\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := parseEnvFile(path)
	if err != nil {
		t.Fatalf("parseEnvFile 失败: %v", err)
	}
	want := []string{
		"FOO=bar",
		"SPACED=spaced",
		"QUOTED=double quoted",
		"SINGLE=single quoted",
		"EMPTY=",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("解析结果不符:\n got %v\nwant %v", got, want)
	}
}

// TestParseEnvFileMissing 文件不存在 → 400「环境文件不存在: <path>」。
func TestParseEnvFileMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nope.env")
	_, err := parseEnvFile(path)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("应返回 400,实际: %v", err)
	}
	if he.Msg != fmt.Sprintf("环境文件不存在: %s", path) {
		t.Fatalf("错误信息不符: %s", he.Msg)
	}
}

// TestParseEnvFileBadLine 无 "=" 的行 → 400「环境文件格式错误: <行内容>」。
func TestParseEnvFileBadLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.env")
	if err := os.WriteFile(path, []byte("GOOD=1\nNOT_AN_ENV_LINE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := parseEnvFile(path)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("应返回 400,实际: %v", err)
	}
	if he.Msg != "环境文件格式错误: NOT_AN_ENV_LINE" {
		t.Fatalf("错误信息不符: %s", he.Msg)
	}
}

// ---------- Start 层:envFile 注入与优先级 ----------

// TestLocalStartEnvFilePriority env 优先级:系统 < PATH 前置 < envFile < app.Env。
// 用假脚本把变量值写进 app.log:FROM_FILE 仅在 envFile、SHARED 同名被 app.Env 覆盖、
// QUOTED 验证引号剥离。
func TestLocalStartEnvFilePriority(t *testing.T) {
	lm := newTestLocalManager(t)
	workdir := t.TempDir()
	envFile := filepath.Join(workdir, "app.env")
	content := "# comment\nFROM_FILE=file_only\nSHARED=from_file\nQUOTED=\"quoted value\"\n"
	if err := os.WriteFile(envFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	app := model.App{
		Name: "envfile-priority", Mode: model.AppModeLocal,
		Command: "echo $FROM_FILE; echo $SHARED; echo $QUOTED",
		Workdir: workdir, Status: model.AppStatusStopped,
		EnvFile: envFile,
		Env:     []model.EnvVar{{Name: "SHARED", Value: "from_app"}},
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
	lines := strings.FieldsFunc(string(data), func(r rune) bool { return r == '\n' })
	if len(lines) != 3 {
		t.Fatalf("日志应为 3 行,实际: %q", string(data))
	}
	if lines[0] != "file_only" {
		t.Fatalf("envFile 变量未注入: %q", lines[0])
	}
	if lines[1] != "from_app" {
		t.Fatalf("app.Env 应回盖 envFile 同名变量: %q", lines[1])
	}
	if lines[2] != "quoted value" {
		t.Fatalf("引号应剥离: %q", lines[2])
	}
}

// ---------- Start 层:runUser ----------

// TestLocalStartRunUserMissing 运行用户不存在 → 400「运行用户不存在: <name>」。
func TestLocalStartRunUserMissing(t *testing.T) {
	lm := newTestLocalManager(t)
	app := model.App{
		Name: "ru-missing", Mode: model.AppModeLocal, Command: "sleep 1",
		Workdir: t.TempDir(), Status: model.AppStatusStopped,
		RunUser: "no-such-user-v012",
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	err := lm.Start(&app)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("应返回 400,实际: %v", err)
	}
	if he.Msg != "运行用户不存在: no-such-user-v012" {
		t.Fatalf("错误信息不符: %s", he.Msg)
	}
}

// TestLocalStartRunUserRequiresRoot 用户存在但面板非 root → 400「设置运行用户需要面板以 root 运行」。
func TestLocalStartRunUserRequiresRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("面板以 root 运行,无法模拟非 root 场景")
	}
	lm := newTestLocalManager(t)
	app := model.App{
		Name: "ru-nonroot", Mode: model.AppModeLocal, Command: "sleep 1",
		Workdir: t.TempDir(), Status: model.AppStatusStopped,
		RunUser: "root", // 系统必有用户,Lookup 必成功,命中的是非 root 分支
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	err := lm.Start(&app)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("应返回 400,实际: %v", err)
	}
	if he.Msg != "设置运行用户需要面板以 root 运行" {
		t.Fatalf("错误信息不符: %s", he.Msg)
	}
}

// ---------- 守护模式(v0.12)----------

// TestLocalAutoRestartFastFailGivesUp exit 1 + AutoRestart:观察到自动拉起(运行次数 > 1),
// 连续快速失败达 5 次后置 error「守护拉起连续失败,已停止自动拉起」并停止拉起。
func TestLocalAutoRestartFastFailGivesUp(t *testing.T) {
	overrideAutoRestartDelay(t, 10*time.Millisecond)
	lm := newTestLocalManager(t)
	app := model.App{
		Name: "daemon-fastfail", Mode: model.AppModeLocal,
		Command: "echo tick; exit 1",
		Workdir: t.TempDir(), Status: model.AppStatusStopped,
		AutoRestart: true,
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	if err := lm.Start(&app); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	// 等待守护放弃:status=error 且 message 为守护拉起连续失败
	deadline := time.Now().Add(5 * time.Second)
	var final model.App
	for {
		if err := lm.db.First(&final, app.ID).Error; err != nil {
			t.Fatalf("查询应用失败: %v", err)
		}
		if final.Status == model.AppStatusError && final.Message == "守护拉起连续失败,已停止自动拉起" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("守护未按预期停止: status=%s message=%q", final.Status, final.Message)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 达到阈值后不再拉起:观察期内运行次数恒为 5(首启 + 4 次拉起)
	time.Sleep(300 * time.Millisecond)
	data, err := os.ReadFile(lm.AppLogPath(&final))
	if err != nil {
		t.Fatalf("读取应用日志失败: %v", err)
	}
	if got := strings.Count(string(data), "tick"); got != autoRestartFastFailMax {
		t.Fatalf("进程运行次数不符: got %d want %d", got, autoRestartFastFailMax)
	}
	if lm.IsRunning(app.ID) {
		t.Fatal("放弃拉起后不应仍在运行")
	}
}

// TestLocalAutoRestartStopDoesNotRevive 人为停止(Stop 置 stopping)不触发守护拉起。
func TestLocalAutoRestartStopDoesNotRevive(t *testing.T) {
	overrideAutoRestartDelay(t, 10*time.Millisecond)
	lm := newTestLocalManager(t)
	app := model.App{
		Name: "daemon-stop", Mode: model.AppModeLocal,
		Command: "echo up; sleep 30",
		Workdir: t.TempDir(), Status: model.AppStatusStopped,
		AutoRestart: true,
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	if err := lm.Start(&app); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	waitAppStatus(t, lm, app.ID, model.AppStatusRunning)
	if err := lm.Stop(&app); err != nil {
		t.Fatalf("Stop 失败: %v", err)
	}
	time.Sleep(300 * time.Millisecond) // 远大于缩短后的拉起延迟,足以暴露误拉起
	if lm.IsRunning(app.ID) {
		t.Fatal("人为停止后不应被守护拉起")
	}
	var latest model.App
	if err := lm.db.First(&latest, app.ID).Error; err != nil {
		t.Fatal(err)
	}
	if latest.Status != model.AppStatusStopped {
		t.Fatalf("人为停止后应保持 stopped: %s", latest.Status)
	}
}

// TestLocalAutoRestartCleanExitNoRestart 干净退出(exit 0 → status=stopped)不拉起:
// 以 DB 为准,仅 status 为 running/error 时才守护拉起。
func TestLocalAutoRestartCleanExitNoRestart(t *testing.T) {
	overrideAutoRestartDelay(t, 10*time.Millisecond)
	lm := newTestLocalManager(t)
	app := model.App{
		Name: "daemon-clean", Mode: model.AppModeLocal,
		Command: "echo done; exit 0",
		Workdir: t.TempDir(), Status: model.AppStatusStopped,
		AutoRestart: true,
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	if err := lm.Start(&app); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	waitAppStatus(t, lm, app.ID, model.AppStatusStopped)
	time.Sleep(300 * time.Millisecond)
	if lm.IsRunning(app.ID) {
		t.Fatal("干净退出不应被守护拉起")
	}
	data, err := os.ReadFile(lm.AppLogPath(&app))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "done"); got != 1 {
		t.Fatalf("进程仅应运行一次: got %d", got)
	}
}

// ---------- 守护模式补充分支(v0.12 复验)----------

// overrideMinRuntime 缩短「快速失败」存活阈值(测试结束恢复)。
func overrideMinRuntime(t *testing.T, d time.Duration) {
	t.Helper()
	old := autoRestartMinRuntime
	autoRestartMinRuntime = d
	t.Cleanup(func() { autoRestartMinRuntime = old })
}

// TestLocalAutoRestartStopInWatchdogWindow 崩溃后守护延迟窗口内显式 Stop:
// Stop 必须落库 stopped,monitor 醒来后不得再拉起(P1 回归:窗口内 Stop 原为空操作)。
func TestLocalAutoRestartStopInWatchdogWindow(t *testing.T) {
	overrideAutoRestartDelay(t, 800*time.Millisecond)
	lm := newTestLocalManager(t)
	app := model.App{
		Name: "daemon-window-stop", Mode: model.AppModeLocal,
		Command: "echo tick; exit 1",
		Workdir: t.TempDir(), Status: model.AppStatusStopped,
		AutoRestart: true,
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	if err := lm.Start(&app); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	// 等 monitor 落库 error(已进入守护延迟睡眠)
	crashed := waitAppStatus(t, lm, app.ID, model.AppStatusError)
	// 窗口内显式停止
	if err := lm.Stop(&crashed); err != nil {
		t.Fatalf("Stop 失败: %v", err)
	}
	// 跨过延迟点:不得复活
	time.Sleep(1200 * time.Millisecond)
	if lm.IsRunning(app.ID) {
		t.Fatal("窗口内显式停止后不得被守护拉起")
	}
	var latest model.App
	if err := lm.db.First(&latest, app.ID).Error; err != nil {
		t.Fatal(err)
	}
	if latest.Status != model.AppStatusStopped {
		t.Fatalf("窗口内停止后应保持 stopped: %s", latest.Status)
	}
}

// TestLocalAutoRestartCounterResetAfterStableRun 进程存活达标(≥ autoRestartMinRuntime)
// 后退出:连续快速失败计数复位,守护持续拉起、不会误触发放弃阈值。
func TestLocalAutoRestartCounterResetAfterStableRun(t *testing.T) {
	overrideAutoRestartDelay(t, 10*time.Millisecond)
	overrideMinRuntime(t, 10*time.Millisecond)
	lm := newTestLocalManager(t)
	app := model.App{
		Name: "daemon-reset", Mode: model.AppModeLocal,
		// 每次存活 ~50ms ≥ 10ms 阈值 → 每次退出都应复位计数
		Command: "sleep 0.05; exit 1",
		Workdir: t.TempDir(), Status: model.AppStatusStopped,
		AutoRestart: true,
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	if err := lm.Start(&app); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	// 跑满 5 个周期以上:计数每次复位,永不达放弃阈值
	time.Sleep(600 * time.Millisecond)
	lm.mu.Lock()
	fails := lm.fastFails[app.ID]
	lm.mu.Unlock()
	if fails >= autoRestartFastFailMax {
		t.Fatalf("存活达标的退出应复位计数: fastFails=%d", fails)
	}
	var latest model.App
	if err := lm.db.First(&latest, app.ID).Error; err != nil {
		t.Fatal(err)
	}
	if latest.Status == model.AppStatusError && latest.Message == "守护拉起连续失败,已停止自动拉起" {
		t.Fatal("存活达标的周期不应触发放弃拉起")
	}
	// 收尾:停止守护循环,避免遗留进程
	latest.AutoRestart = false
	lm.db.Save(&latest)
	_ = lm.Stop(&latest)
}

// TestLocalAutoRestartStopClearsFastFailCount 连续快速失败若干次后人为停止:计数应清空,
// 之后再次启动重新计数(不会累积到放弃阈值)。
func TestLocalAutoRestartStopClearsFastFailCount(t *testing.T) {
	overrideAutoRestartDelay(t, 10*time.Millisecond)
	lm := newTestLocalManager(t)
	app := model.App{
		Name: "daemon-stop-clear", Mode: model.AppModeLocal,
		Command: "echo tick; exit 1",
		Workdir: t.TempDir(), Status: model.AppStatusStopped,
		AutoRestart: true,
	}
	if err := lm.db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	if err := lm.Start(&app); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	// 等计数累积到 ≥2
	deadline := time.Now().Add(5 * time.Second)
	for {
		lm.mu.Lock()
		fails := lm.fastFails[app.ID]
		lm.mu.Unlock()
		if fails >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("快速失败计数未累积: %d", fails)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// 人为停止:计数清空且不再拉起
	var latest model.App
	if err := lm.db.First(&latest, app.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := lm.Stop(&latest); err != nil {
		t.Fatalf("Stop 失败: %v", err)
	}
	lm.mu.Lock()
	_, exists := lm.fastFails[app.ID]
	lm.mu.Unlock()
	if exists {
		t.Fatal("人为停止后应清空快速失败计数")
	}
}
