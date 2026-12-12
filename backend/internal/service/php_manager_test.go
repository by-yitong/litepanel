package service

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"litepanel/internal/model"
)

// withTempUsrLocalBin 将 /usr/local/bin 重定向到临时目录(测试环境通常不可写),
// 返回临时目录路径;测试结束恢复。
func withTempUsrLocalBin(t *testing.T) string {
	t.Helper()
	orig := usrLocalBinDir
	dir := t.TempDir()
	usrLocalBinDir = dir
	t.Cleanup(func() { usrLocalBinDir = orig })
	return dir
}

// overwriteBin 覆盖运行环境主可执行内容(默认 withReadyRuntime 写的是 exit 0 脚本)。
func overwriteBin(t *testing.T, binPath, content string) {
	t.Helper()
	if err := os.WriteFile(binPath, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestSetDefaultNonPHPCommandLine node 设默认:/usr/local/bin/<name> 应出现指向
// BinPath 的符号链接,dataDir/bin 软链同步存在。
func TestSetDefaultNonPHPCommandLine(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	binDir := withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "node", "22.11.0", false)

	updated, err := rs.SetDefault(rt.ID)
	if err != nil {
		t.Fatalf("SetDefault 失败: %v", err)
	}
	if !updated.IsDefault {
		t.Fatal("SetDefault 后 isDefault 应为 true")
	}
	target := filepath.Join(binDir, "node")
	link, err := os.Readlink(target)
	if err != nil || link != rt.BinPath {
		t.Fatalf("/usr/local/bin/node 应为符号链接 → BinPath: link=%q err=%v", link, err)
	}
	info, err := os.Lstat(target)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("应为符号链接: %v", err)
	}
	if _, err := os.Readlink(rs.binLink("node")); err != nil {
		t.Fatalf("dataDir/bin/node 软链应同步存在: %v", err)
	}
}

// TestSetDefaultPHPWrapper php 设默认:/usr/local/bin/php 为 0755 sh 包装
// (标记行 + PHPRC=etc/php.ini + exec BinPath),etc/php.ini 缺失时创建引导内容。
func TestSetDefaultPHPWrapper(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	binDir := withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)

	if _, err := rs.SetDefault(rt.ID); err != nil {
		t.Fatalf("SetDefault 失败: %v", err)
	}
	wrapper, err := os.ReadFile(filepath.Join(binDir, "php"))
	if err != nil {
		t.Fatalf("/usr/local/bin/php 应存在: %v", err)
	}
	iniPath := filepath.Join(rt.InstallPath, "etc", "php.ini")
	want := "#!/bin/sh\n# litepanel-managed\nexport PHPRC=" +
		strconvQuote(iniPath) + "\nexec " + strconvQuote(rt.BinPath) + " \"$@\"\n"
	if string(wrapper) != want {
		t.Fatalf("包装脚本不符:\n--- got ---\n%q\n--- want ---\n%q", wrapper, want)
	}
	if info, err := os.Stat(filepath.Join(binDir, "php")); err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("包装脚本应为 0755: %v", err)
	}
	ini, err := os.ReadFile(iniPath)
	if err != nil || string(ini) != "; litepanel-managed php.ini\n" {
		t.Fatalf("etc/php.ini 应按引导内容创建: %q err=%v", ini, err)
	}
}

// TestSetDefaultPHPLegacyIni 7.4 legacy:包装脚本 PHPRC 指向 <InstallPath>/php.ini,
// 已有 ini 内容不动、不重建。
func TestSetDefaultPHPLegacyIni(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	binDir := withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "php", "7.4", true)
	legacyIni := filepath.Join(rt.InstallPath, "php.ini")
	if err := os.WriteFile(legacyIni, []byte("extension=pdo.so\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := rs.SetDefault(rt.ID); err != nil {
		t.Fatalf("SetDefault 失败: %v", err)
	}
	wrapper, err := os.ReadFile(filepath.Join(binDir, "php"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wrapper), `export PHPRC="`+legacyIni+`"`) {
		t.Fatalf("包装脚本应指向 legacy ini:\n%s", wrapper)
	}
	ini, err := os.ReadFile(legacyIni)
	if err != nil || string(ini) != "extension=pdo.so\n" {
		t.Fatalf("legacy ini 内容不应被改动: %q err=%v", ini, err)
	}
	// etc/php.ini 不应被创建
	if _, err := os.Stat(filepath.Join(rt.InstallPath, "etc", "php.ini")); !os.IsNotExist(err) {
		t.Fatalf("legacy 不应创建 etc/php.ini: %v", err)
	}
}

// TestSetDefaultConflict /usr/local/bin/<name> 已存在且非面板管理 → 400,
// 文件不被覆盖,库内默认标记不动;面板管理的旧条目则允许替换。
func TestSetDefaultConflict(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	binDir := withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", false)
	target := filepath.Join(binDir, "php")
	foreign := "#!/bin/sh\necho foreign\n"
	if err := os.WriteFile(target, []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := rs.SetDefault(rt.ID)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("应 400,实际: %v", err)
	}
	if !strings.Contains(he.Msg, "已存在且非面板管理") || !strings.Contains(he.Msg, target) {
		t.Fatalf("错误信息应含路径与提示: %q", he.Msg)
	}
	data, _ := os.ReadFile(target)
	if string(data) != foreign {
		t.Fatalf("外来文件不应被覆盖: %q", data)
	}
	latest, gerr := rs.Get(rt.ID)
	if gerr != nil || latest.IsDefault {
		t.Fatalf("冲突时库内默认标记不应变化: %+v err=%v", latest, gerr)
	}

	// 面板管理的旧条目(含标记行)→ 允许替换
	managed := "#!/bin/sh\n# litepanel-managed\nexport PHPRC=\"/old/php.ini\"\nexec \"/old/bin/php\" \"$@\"\n"
	if err := os.WriteFile(target, []byte(managed), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.SetDefault(rt.ID); err != nil {
		t.Fatalf("面板管理条目应可替换: %v", err)
	}
	data, _ = os.ReadFile(target)
	if strings.Contains(string(data), "/old") {
		t.Fatalf("旧包装应被替换:\n%s", data)
	}
	if latest, gerr = rs.Get(rt.ID); gerr != nil || !latest.IsDefault {
		t.Fatalf("替换后 isDefault 应为 true: %+v", latest)
	}
}

// TestUnlinkRemovesCommandLine Unlink:面板管理条目删除、外来文件保留、幂等。
func TestUnlinkRemovesCommandLine(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	binDir := withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)
	if _, err := rs.SetDefault(rt.ID); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(binDir, "php")
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("SetDefault 后 /usr/local/bin/php 应存在: %v", err)
	}

	if _, err := rs.Unlink(rt.ID); err != nil {
		t.Fatalf("Unlink 失败: %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("/usr/local/bin/php 应已删除: %v", err)
	}
	if _, err := os.Lstat(rs.binLink("php")); !os.IsNotExist(err) {
		t.Fatalf("dataDir/bin/php 软链应已删除: %v", err)
	}
	// 幂等
	if _, err := rs.Unlink(rt.ID); err != nil {
		t.Fatalf("再次 Unlink 应成功: %v", err)
	}

	// 外来文件:Unlink 不动
	foreign := filepath.Join(binDir, "php")
	if err := os.WriteFile(foreign, []byte("#!/bin/sh\necho x\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.Unlink(rt.ID); err != nil {
		t.Fatalf("Unlink 失败: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("非面板管理文件不应被删除: %v", err)
	}
}

// TestUninstallSwitchesCommandLine 卸载默认版本且无接替 → /usr/local/bin/<name> 同步删除。
func TestUninstallSwitchesCommandLine(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	binDir := withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)
	if _, err := rs.SetDefault(rt.ID); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(binDir, "php")
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}

	task, err := rs.Uninstall(nil, rt.ID)
	if err != nil {
		t.Fatalf("Uninstall 失败: %v", err)
	}
	info := waitTaskStatus(t, rs.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("卸载任务应成功: %s, err=%s", info.Status, info.Err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("卸载后 /usr/local/bin/php 应删除: %v", err)
	}
}

// TestValidatePHPIniSectionsUpdate sections 校验:合法值通过,各非法值 400 并带字段名。
func TestValidatePHPIniSectionsUpdate(t *testing.T) {
	strp := func(v string) *string { return &v }
	funcs := func(list ...string) *[]string { return &list }

	valid := []*PHPIniSectionsUpdate{
		{},
		{Upload: &phpIniUploadSection{UploadMaxFilesize: strp("128M"), PostMaxSize: strp("1G")}},
		{Upload: &phpIniUploadSection{UploadMaxFilesize: strp("512k")}},
		// 空串 = 删除该键回退内置默认,合法
		{Upload: &phpIniUploadSection{UploadMaxFilesize: strp(""), PostMaxSize: strp("")}},
		{Timeout: &phpIniTimeoutSection{MaxExecutionTime: strp("0"), MaxInputTime: strp("60"), DefaultSocketTimeout: strp("30")}},
		{Timeout: &phpIniTimeoutSection{MaxExecutionTime: strp(""), MaxInputTime: strp(""), DefaultSocketTimeout: strp("")}},
		{Performance: &phpIniPerformanceSection{MemoryLimit: strp("256M"), OpcacheEnable: strp("1"), OpcacheMemoryConsumption: strp("128"), OpcacheInternedStringsBuffer: strp("8"), OpcacheMaxAcceleratedFiles: strp("10000")}},
		{Performance: &phpIniPerformanceSection{MemoryLimit: strp(""), OpcacheEnable: strp(""), OpcacheMemoryConsumption: strp(""), OpcacheInternedStringsBuffer: strp(""), OpcacheMaxAcceleratedFiles: strp("")}},
		{Session: &phpIniSessionSection{SaveHandler: strp("files"), SavePath: strp("/tmp/sessions"), GcMaxLifetime: strp("1440")}},
		{Session: &phpIniSessionSection{SaveHandler: strp(""), SavePath: strp(""), GcMaxLifetime: strp("")}},
		{DisableFunctions: funcs("exec", "system", "proc_open")},
		{DisableFunctions: funcs()},
	}
	for i, upd := range valid {
		if err := validatePHPIniSectionsUpdate(upd); err != nil {
			t.Fatalf("valid[%d] 应通过: %v", i, err)
		}
	}

	invalid := []struct {
		field string
		upd   *PHPIniSectionsUpdate
	}{
		{"uploadMaxFilesize", &PHPIniSectionsUpdate{Upload: &phpIniUploadSection{UploadMaxFilesize: strp("12MB")}}},
		{"uploadMaxFilesize", &PHPIniSectionsUpdate{Upload: &phpIniUploadSection{UploadMaxFilesize: strp("-1M")}}},
		{"postMaxSize", &PHPIniSectionsUpdate{Upload: &phpIniUploadSection{PostMaxSize: strp("M128")}}},
		{"maxExecutionTime", &PHPIniSectionsUpdate{Timeout: &phpIniTimeoutSection{MaxExecutionTime: strp("-5")}}},
		{"maxInputTime", &PHPIniSectionsUpdate{Timeout: &phpIniTimeoutSection{MaxInputTime: strp("abc")}}},
		{"defaultSocketTimeout", &PHPIniSectionsUpdate{Timeout: &phpIniTimeoutSection{DefaultSocketTimeout: strp("3.5")}}},
		{"opcacheEnable", &PHPIniSectionsUpdate{Performance: &phpIniPerformanceSection{OpcacheEnable: strp("2")}}},
		{"opcacheMemoryConsumption", &PHPIniSectionsUpdate{Performance: &phpIniPerformanceSection{OpcacheMemoryConsumption: strp("-1")}}},
		{"opcacheInternedStringsBuffer", &PHPIniSectionsUpdate{Performance: &phpIniPerformanceSection{OpcacheInternedStringsBuffer: strp("8k")}}},
		{"opcacheMaxAcceleratedFiles", &PHPIniSectionsUpdate{Performance: &phpIniPerformanceSection{OpcacheMaxAcceleratedFiles: strp("x")}}},
		{"saveHandler", &PHPIniSectionsUpdate{Session: &phpIniSessionSection{SaveHandler: strp(strings.Repeat("a", 65))}}},
		{"saveHandler", &PHPIniSectionsUpdate{Session: &phpIniSessionSection{SaveHandler: strp("with space")}}},
		{"savePath", &PHPIniSectionsUpdate{Session: &phpIniSessionSection{SavePath: strp("/tmp/a\nb")}}},
		{"gcMaxLifetime", &PHPIniSectionsUpdate{Session: &phpIniSessionSection{GcMaxLifetime: strp("-1")}}},
		{"disableFunctions", &PHPIniSectionsUpdate{DisableFunctions: funcs("okFunc", "1bad")}},
		{"disableFunctions", &PHPIniSectionsUpdate{DisableFunctions: funcs("has space")}},
	}
	for _, tc := range invalid {
		err := validatePHPIniSectionsUpdate(tc.upd)
		var he *HTTPError
		if !errors.As(err, &he) || he.Code != 400 {
			t.Fatalf("%s 非法值应 400,实际: %v", tc.field, err)
		}
		if !strings.Contains(he.Msg, tc.field) {
			t.Fatalf("错误信息应带字段名 %s: %q", tc.field, he.Msg)
		}
	}
}

// TestUpdatePHPIniSectionsWrites 结构化更新:逐键 upsert、omitted 键不动、注释保留;
// 文件缺失时先创建。
func TestUpdatePHPIniSectionsWrites(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)
	iniPath := rs.phpIniPath(&rt)
	if err := os.MkdirAll(filepath.Dir(iniPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(iniPath, []byte("; head\nmemory_limit = 128M\n; memory_limit = 64M\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	strp := func(v string) *string { return &v }
	restarted, err := rs.UpdatePHPIniSections(&rt, &PHPIniSectionsUpdate{
		Upload:      &phpIniUploadSection{UploadMaxFilesize: strp("256M")},
		Timeout:     &phpIniTimeoutSection{MaxExecutionTime: strp("120")},
		Performance: &phpIniPerformanceSection{MemoryLimit: strp("512M")},
	})
	if err != nil {
		t.Fatalf("UpdatePHPIniSections 失败: %v", err)
	}
	if restarted {
		t.Fatal("php-fpm 未运行时 restarted 应为 false")
	}
	data, _ := os.ReadFile(iniPath)
	want := "; head\nmemory_limit = 512M\n; memory_limit = 64M\nupload_max_filesize = 256M\nmax_execution_time = 120\n"
	if string(data) != want {
		t.Fatalf("写入结果不符:\n--- got ---\n%q\n--- want ---\n%q", data, want)
	}

	// 文件缺失 → 先创建再写入
	if err := os.Remove(iniPath); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.UpdatePHPIniSections(&rt, &PHPIniSectionsUpdate{
		Session: &phpIniSessionSection{SaveHandler: strp("redis")},
	}); err != nil {
		t.Fatalf("文件缺失时应先创建: %v", err)
	}
	data, _ = os.ReadFile(iniPath)
	if !strings.Contains(string(data), "session.save_handler = redis") {
		t.Fatalf("缺失文件应创建并写入: %q", data)
	}
}

// TestRecoverShellCommands 启动对账:ready+default 的运行环境在 /usr/local/bin
// 重建命令(兼容存量部署);非默认/缺失二进制的不建。
func TestRecoverShellCommands(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	binDir := withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "go", "1.24.0", true)
	if err := os.MkdirAll(filepath.Dir(rt.BinPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rt.BinPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := withReadyRuntime(t, rs, "php", "8.4.8", false)

	rs.RecoverShellCommands()

	link, err := os.Readlink(filepath.Join(binDir, "go"))
	if err != nil {
		t.Fatalf("go 命令应被恢复: %v", err)
	}
	if link != rt.BinPath {
		t.Fatalf("go 链接指向不符: %q", link)
	}
	if _, err := os.Lstat(filepath.Join(binDir, "php")); !os.IsNotExist(err) {
		t.Fatal("非默认 php 不应创建命令")
	}
	_ = other
}

// TestRecoverInterruptedInstalls 启动对账:installing/uninstalling(面板重启打断、已无活任务)
// 统一改判 error 并写入提示,解除状态卡死;ready/error 记录不受影响。
func TestRecoverInterruptedInstalls(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	installing := model.Runtime{Name: "php", Version: "8.3.35", Status: model.RuntimeStatusInstalling}
	uninstalling := model.Runtime{Name: "node", Version: "22", Status: model.RuntimeStatusUninstalling}
	ready := model.Runtime{Name: "go", Version: "1.24.0", Status: model.RuntimeStatusReady}
	failed := model.Runtime{Name: "python", Version: "3.12", Status: model.RuntimeStatusError}
	for _, rt := range []*model.Runtime{&installing, &uninstalling, &ready, &failed} {
		if err := rs.DB.Create(rt).Error; err != nil {
			t.Fatal(err)
		}
	}

	rs.RecoverInterruptedInstalls()

	for _, tc := range []struct {
		name string
		id   uint
		want string
	}{
		{"installing", installing.ID, model.RuntimeStatusError},
		{"uninstalling", uninstalling.ID, model.RuntimeStatusError},
		{"ready", ready.ID, model.RuntimeStatusReady},
		{"error", failed.ID, model.RuntimeStatusError},
	} {
		var latest model.Runtime
		if err := rs.DB.First(&latest, tc.id).Error; err != nil {
			t.Fatal(err)
		}
		if latest.Status != tc.want {
			t.Fatalf("%s 记录状态应为 %s,实际 %s", tc.name, tc.want, latest.Status)
		}
	}
	var stuck model.Runtime
	if err := rs.DB.First(&stuck, installing.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stuck.Message == "" {
		t.Fatal("中断记录应写入 message 提示")
	}
}

// TestUpdatePHPIniSectionsClears 空串/空数组 = 删除该键,回退内置默认;
// 未提交的键不受影响;清除不存在的键为 no-op。
func TestUpdatePHPIniSectionsClears(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)
	iniPath := rs.phpIniPath(&rt)
	if err := os.MkdirAll(filepath.Dir(iniPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(iniPath, []byte("memory_limit = 512M\ndisable_functions = exec,system\nsession.save_handler = redis\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	strp := func(v string) *string { return &v }
	empty := []string{}
	if _, err := rs.UpdatePHPIniSections(&rt, &PHPIniSectionsUpdate{
		Performance:      &phpIniPerformanceSection{MemoryLimit: strp("")},
		DisableFunctions: &empty,
	}); err != nil {
		t.Fatalf("空值清除失败: %v", err)
	}
	data, _ := os.ReadFile(iniPath)
	if want := "session.save_handler = redis\n"; string(data) != want {
		t.Fatalf("清除结果不符:\n got %q\nwant %q", data, want)
	}

	if _, err := rs.UpdatePHPIniSections(&rt, &PHPIniSectionsUpdate{
		Performance: &phpIniPerformanceSection{MemoryLimit: strp("")},
		Session:     &phpIniSessionSection{SaveHandler: strp("")},
	}); err != nil {
		t.Fatalf("清除缺失键应 no-op: %v", err)
	}
	if _, err := rs.UpdatePHPIniSections(&rt, &PHPIniSectionsUpdate{
		Session: &phpIniSessionSection{SaveHandler: strp("files")},
	}); err != nil {
		t.Fatalf("重新设置失败: %v", err)
	}
	data, _ = os.ReadFile(iniPath)
	if want := "session.save_handler = files\n"; string(data) != want {
		t.Fatalf("重新设置结果不符:\n got %q\nwant %q", data, want)
	}
}

// TestPHPIniGet GET ini:缺失 → exists=false/raw 空/sections 全 null;有内容 → 按键解析。
func TestPHPIniGet(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)

	file, err := rs.PHPIni(&rt)
	if err != nil {
		t.Fatalf("PHPIni 失败: %v", err)
	}
	if file.Exists || file.Raw != "" {
		t.Fatalf("缺失文件应 exists=false/raw 空: %+v", file)
	}
	if file.Sections.Upload.UploadMaxFilesize != nil || file.Sections.Performance.MemoryLimit != nil ||
		file.Sections.Session.SaveHandler != nil {
		t.Fatal("缺失键应为 null")
	}
	if file.Sections.DisableFunctions == nil || len(file.Sections.DisableFunctions) != 0 {
		t.Fatal("disableFunctions 缺失应为 []")
	}
	// null 经 JSON 序列化保持
	raw, _ := json.Marshal(file)
	if !strings.Contains(string(raw), `"uploadMaxFilesize":null`) {
		t.Fatalf("JSON 应含 null 键: %s", raw)
	}

	iniPath := rs.phpIniPath(&rt)
	if err := os.MkdirAll(filepath.Dir(iniPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "; c\nmemory_limit = 256M ; keep\nopcache.enable = 1\ndisable_functions = exec, system\n"
	if err := os.WriteFile(iniPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err = rs.PHPIni(&rt)
	if err != nil {
		t.Fatal(err)
	}
	if !file.Exists || file.Raw != content {
		t.Fatalf("exists/raw 不符: %+v", file)
	}
	if file.Sections.Performance.MemoryLimit == nil || *file.Sections.Performance.MemoryLimit != "256M" {
		t.Fatalf("memory_limit 解析不符: %v", file.Sections.Performance.MemoryLimit)
	}
	if file.Sections.Performance.OpcacheEnable == nil || *file.Sections.Performance.OpcacheEnable != "1" {
		t.Fatalf("opcache.enable 解析不符: %v", file.Sections.Performance.OpcacheEnable)
	}
	if got := file.Sections.DisableFunctions; len(got) != 2 || got[0] != "exec" || got[1] != "system" {
		t.Fatalf("disable_functions 解析不符: %v", got)
	}
	if file.Sections.Upload.UploadMaxFilesize != nil {
		t.Fatal("未配置的键应为 null")
	}
}

// TestFilterPHPModules php -m 输出过滤:去空行与 [ 分节头,保序。
func TestFilterPHPModules(t *testing.T) {
	got := filterPHPModules("[Zend Modules]\nZend OPcache\n\n[PHP Modules]\ncore\nxdebug\n")
	want := []string{"Zend OPcache", "core", "xdebug"}
	if len(got) != len(want) {
		t.Fatalf("过滤结果不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("过滤结果不符: %v", got)
		}
	}
	if empty := filterPHPModules(""); empty == nil || len(empty) != 0 {
		t.Fatalf("空输入应为非 nil 空切片: %v", empty)
	}
}

// TestPHPModulesViaFakeBin 假 php 二进制:php -m 过滤与 PHPRC 注入(ini 存在时)。
func TestPHPModulesViaFakeBin(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)
	overwriteBin(t, rt.BinPath, "#!/bin/sh\necho \"PHPRC=$PHPRC\" >&2\ncat <<'EOF'\n[Zend Modules]\nZend OPcache\n\n[PHP Modules]\nCore\ncalendar\nEOF\n")

	modules, err := rs.PHPModules(t.Context(), &rt)
	if err != nil {
		t.Fatalf("PHPModules 失败: %v", err)
	}
	if len(modules) != 3 || modules[0] != "Zend OPcache" || modules[2] != "calendar" {
		t.Fatalf("模块列表不符: %v", modules)
	}

	// ini 存在 → PHPRC 注入(经错误路径验证:脚本对 -i 退出非零,stderr 回显 env)
	if _, err := rs.ensurePHPIni(&rt); err != nil {
		t.Fatal(err)
	}
	overwriteBin(t, rt.BinPath, "#!/bin/sh\nif [ \"$1\" = \"-i\" ]; then echo \"PHPRC=$PHPRC\" >&2; exit 3; fi\ncat <<'EOF'\nCore\nEOF\n")
	if _, err := rs.PHPInfoRaw(t.Context(), &rt); err == nil {
		t.Fatal("php -i 失败应返回错误")
	} else if !strings.Contains(err.Error(), "PHPRC=") {
		t.Fatalf("错误信息应带 stderr 上下文: %v", err)
	}
}

// TestPHPRuntimeValidation php 管理端点通用校验:404 / 非 php 400 / 非 ready 400。
func TestPHPRuntimeValidation(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	node := withReadyRuntime(t, rs, "node", "22.11.0", true)

	var he *HTTPError
	_, err := rs.PHPRuntime(9999)
	if !errors.As(err, &he) || he.Code != 404 {
		t.Fatalf("未知 id 应 404: %v", err)
	}
	_, err = rs.PHPRuntime(node.ID)
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("非 php 应 400: %v", err)
	}

	installing := model.Runtime{Name: "php", Version: "8.3.0", Status: model.RuntimeStatusInstalling}
	if err := rs.DB.Create(&installing).Error; err != nil {
		t.Fatal(err)
	}
	_, err = rs.PHPRuntime(installing.ID)
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("非 ready 应 400: %v", err)
	}
}

// withFakeFPMService 构造 RuntimeService + PHPFPMService(共享 DB),注入 ready php
// 运行环境与假 php-fpm 二进制(默认退出码 0)。
func withFakeFPMService(t *testing.T, script string) (*RuntimeService, *PHPFPMService, model.Runtime) {
	t.Helper()
	rs, cfg := newTestRuntimeService(t)
	fpm := newPHPFPMService(rs.DB, cfg)
	rs.PHPFPM = fpm
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)
	if err := os.MkdirAll(filepath.Join(rt.InstallPath, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rt.InstallPath, "bin", "php-fpm"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return rs, fpm, rt
}

// TestUpdateFPMConfigTestFail fpm-config 写入:--test 失败 → 400 附测试输出,正式路径不落盘。
func TestUpdateFPMConfigTestFail(t *testing.T) {
	_, fpm, _ := withFakeFPMService(t, "#!/bin/sh\necho 'fake test error: unknown key' >&2\nexit 78\n")

	restarted, err := fpm.UpdateFPMConfig("8.4", "[global]\nbad_key = 1\n")
	if restarted {
		t.Fatal("失败时 restarted 应为 false")
	}
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("测试失败应 400,实际: %v", err)
	}
	if !strings.Contains(he.Msg, "fake test error") {
		t.Fatalf("错误应附测试输出: %q", he.Msg)
	}
	if _, serr := os.Stat(fpm.ConfigPath("8.4")); !os.IsNotExist(serr) {
		t.Fatalf("测试失败时正式配置不应落盘: %v", serr)
	}
}

// TestUpdateFPMConfigSuccess fpm-config 写入:测试通过 → 落盘,未运行时 restarted=false。
func TestUpdateFPMConfigSuccess(t *testing.T) {
	_, fpm, _ := withFakeFPMService(t, "#!/bin/sh\nexit 0\n")
	raw := "[global]\ndaemonize = no\n\n[www]\nlisten = /tmp/x.sock\n"

	restarted, err := fpm.UpdateFPMConfig("8.4", raw)
	if err != nil {
		t.Fatalf("UpdateFPMConfig 失败: %v", err)
	}
	if restarted {
		t.Fatal("未运行时 restarted 应为 false")
	}
	data, rerr := os.ReadFile(fpm.ConfigPath("8.4"))
	if rerr != nil || string(data) != raw {
		t.Fatalf("配置应原样落盘: %q err=%v", data, rerr)
	}
}

// TestFPMConfigRawBootstraps GET fpm-config:配置缺失时按引导模板落盘(含 slowlog 行)。
func TestFPMConfigRawBootstraps(t *testing.T) {
	_, fpm, _ := withFakeFPMService(t, "#!/bin/sh\nexit 0\n")

	raw, err := fpm.FPMConfigRaw("8.4")
	if err != nil {
		t.Fatalf("FPMConfigRaw 失败: %v", err)
	}
	if !strings.Contains(raw, "slowlog = "+fpm.SlowLogPath("8.4")) ||
		!strings.Contains(raw, "request_slowlog_timeout = 3") {
		t.Fatalf("引导模板应含慢日志配置:\n%s", raw)
	}
	// 二次读取:已有配置不重建(内容保持用户修改)
	if err := os.WriteFile(fpm.ConfigPath("8.4"), []byte("user-edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err = fpm.FPMConfigRaw("8.4")
	if err != nil || raw != "user-edit\n" {
		t.Fatalf("已有配置不应被覆盖: %q err=%v", raw, err)
	}
}

// TestRestartFPMForRuntime ini 写入自动重启(v0.16 按 runtime minor 实例):
// 该 minor 实例运行中 → restarted=true;其他 minor 实例不受影响;未运行 → false。
func TestRestartFPMForRuntime(t *testing.T) {
	rs, fpm, rt := withFakeFPMService(t, "#!/bin/sh\nexit 0\n")
	strp := func(v string) *string { return &v }

	// 未运行 → false
	restarted, err := rs.UpdatePHPIniSections(&rt, &PHPIniSectionsUpdate{
		Session: &phpIniSessionSection{SaveHandler: strp("files")},
	})
	if err != nil || restarted {
		t.Fatalf("未运行时应 restarted=false: %v %v", restarted, err)
	}

	// 注入"运行中"进程句柄(真实子进程,独立进程组供 Stop 杀)
	inst := fpm.instance("8.4")
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Skipf("无法启动 sleep 子进程: %v", err)
	}
	proc := &phpFPMProc{cmd: cmd, done: make(chan struct{})}
	inst.mu.Lock()
	inst.proc = proc
	inst.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		close(proc.done)
		inst.mu.Lock()
		if inst.proc == proc {
			inst.proc = nil
		}
		inst.mu.Unlock()
	}()
	t.Cleanup(func() { _ = fpm.Stop("8.4") })

	restarted, err = rs.UpdatePHPIniSections(&rt, &PHPIniSectionsUpdate{
		Session: &phpIniSessionSection{SaveHandler: strp("redis")},
	})
	if err != nil {
		t.Fatalf("UpdatePHPIniSections 失败: %v", err)
	}
	if !restarted {
		t.Fatal("该 minor 实例运行中应 restarted=true")
	}
}

// TestUpdatePHPIniRaw php.ini 原文整文件写入:目录缺失先建、内容原样、restarted=false。
func TestUpdatePHPIniRaw(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t)
	rt := withReadyRuntime(t, rs, "php", "8.4.8", true)

	raw := "; raw edit\nmemory_limit = 1G\n"
	restarted, err := rs.UpdatePHPIniRaw(&rt, raw)
	if err != nil {
		t.Fatalf("UpdatePHPIniRaw 失败: %v", err)
	}
	if restarted {
		t.Fatal("未运行时 restarted 应为 false")
	}
	data, rerr := os.ReadFile(rs.phpIniPath(&rt))
	if rerr != nil || string(data) != raw {
		t.Fatalf("原文写入不符: %q err=%v", data, rerr)
	}
}

// strconvQuote 与 %q 一致的引号包装(测试断言用,避免引入 strconv 全量)。
func strconvQuote(v string) string {
	return "\"" + v + "\""
}
