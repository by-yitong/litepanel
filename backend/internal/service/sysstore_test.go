package service

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"litepanel/internal/model"
)

// sysCallRecord 记录一次假执行的命令名、参数与附加环境变量。
type sysCallRecord struct {
	env  []string
	name string
	args []string
}

// sysFakeExec 构造假 sysExecFn:记录调用;outputs 先按 "name arg0" 再按 name 路由输出;
// failWhen 命中时返回失败(模拟命令非零退出),failText 非空时替代默认失败输出。
type sysFakeExec struct {
	mu       sync.Mutex
	calls    []sysCallRecord
	outputs  map[string]string
	failWhen func(name string, args []string) bool
	failText string
}

func (f *sysFakeExec) fn(ctx context.Context, env []string, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, sysCallRecord{env: append([]string(nil), env...), name: name, args: append([]string(nil), args...)})
	if f.failWhen != nil && f.failWhen(name, args) {
		out := f.failText
		if out == "" {
			out = "fake failure output\n"
		}
		return out, errors.New("exit status 100")
	}
	key := name
	if len(args) > 0 {
		key = name + " " + args[0]
	}
	if out, ok := f.outputs[key]; ok {
		return out, nil
	}
	if out, ok := f.outputs[name]; ok {
		return out, nil
	}
	return "", nil
}

func (f *sysFakeExec) snapshot() []sysCallRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sysCallRecord(nil), f.calls...)
}

// newTestSysStore 构造注入假实现的系统软件商店服务:pmBin 为探测命中的唯一二进制名
// (空串 = 无包管理器),euid 固定 0(需要非 root 场景由用例自行覆盖 geteuidFn)。
func newTestSysStore(t *testing.T, pmBin string, fake *sysFakeExec) *SysStoreService {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	catalog, err := sysLoadCatalog()
	if err != nil {
		t.Fatalf("解析系统软件目录失败: %v", err)
	}
	return &SysStoreService{
		DB:     db,
		Tasks:  newTaskManager(db, dir),
		execFn: fake.fn,
		lookPathFn: func(name string) (string, error) {
			if pmBin != "" && name == pmBin {
				return "/usr/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		},
		geteuidFn: func() int { return 0 },
		catalog:   catalog,
	}
}

// sysWaitTask 轮询等待异步任务结束并返回最终任务记录。
func sysWaitTask(t *testing.T, tm *TaskManager, id uint) *model.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		task, err := tm.Get(id)
		if err != nil {
			t.Fatalf("查询任务失败: %v", err)
		}
		if task.Status != model.TaskStatusPending && task.Status != model.TaskStatusQueued && task.Status != model.TaskStatusRunning {
			return task
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("等待任务结束超时")
	return nil
}

var sysTestViewer = &Viewer{ID: 1, Username: "admin", IsAdmin: true}

// TestSysCatalogEmbedded 目录解析:固定 5 个应用、id 唯一(loader 内校验)、关键字段抽查。
func TestSysCatalogEmbedded(t *testing.T) {
	cat, err := sysLoadCatalog()
	if err != nil {
		t.Fatalf("加载 syscatalog.json 失败: %v", err)
	}
	if len(cat.Apps) != 6 {
		t.Fatalf("系统软件目录应固定 6 个应用: %d", len(cat.Apps))
	}
	byID := map[string]*SysAppDef{}
	for i := range cat.Apps {
		def := &cat.Apps[i]
		if def.ID == "" || def.Name == "" || def.Category == "" || def.Description == "" {
			t.Errorf("%s: 基础字段不完整", def.ID)
		}
		byID[def.ID] = def
	}
	for _, id := range []string{"mysql", "mariadb", "postgresql", "redis", "memcached"} {
		if byID[id] == nil {
			t.Errorf("缺少应用 %s", id)
		}
	}
	if byID["mongodb"] != nil {
		t.Error("mongodb 不应在系统软件目录(dnf/apt 官方源均无)")
	}

	mysql := byID["mysql"]
	if mysql.Packages["dnf"] != "mysql-server" || mysql.Packages["apt"] != "mysql-server" {
		t.Errorf("mysql 包名不符: %+v", mysql.Packages)
	}
	if mysql.Service["dnf"] != "mysqld" || mysql.Service["apt"] != "mysql" {
		t.Errorf("mysql 服务名不符: %+v", mysql.Service)
	}
	if mysql.PasswordLabel != "root 密码" {
		t.Errorf("mysql passwordLabel 不符: %q", mysql.PasswordLabel)
	}
	if len(mysql.PostInstall["dnf"]) != 1 || !strings.Contains(mysql.PostInstall["dnf"][0], sysPasswordToken) {
		t.Errorf("mysql postInstall 应含密码占位符: %+v", mysql.PostInstall)
	}
	if mysql.AptFallback == nil || mysql.AptFallback.Package != "mariadb-server" || mysql.AptFallback.Service != "mariadb" {
		t.Errorf("mysql aptFallback 包名/服务名不符: %+v", mysql.AptFallback)
	} else if len(mysql.AptFallback.PostInstall) != 1 || !strings.HasPrefix(mysql.AptFallback.PostInstall[0], "mariadb ") {
		t.Errorf("mysql aptFallback postInstall 应为 mariadb 客户端命令: %+v", mysql.AptFallback.PostInstall)
	}
	if mariadbDef := byID["mariadb"]; mariadbDef.AptFallback != nil {
		t.Errorf("mariadb 不应定义 aptFallback: %+v", mariadbDef.AptFallback)
	}
	if !reflect.DeepEqual(mysql.DataDirs["dnf"], []string{"/var/lib/mysql"}) {
		t.Errorf("mysql dataDirs 不符: %+v", mysql.DataDirs)
	}

	pg := byID["postgresql"]
	if !reflect.DeepEqual(pg.PreStart["dnf"], []string{"postgresql-setup --initdb"}) || len(pg.PreStart["apt"]) != 0 {
		t.Errorf("postgresql preStart 不符: %+v", pg.PreStart)
	}
	if !reflect.DeepEqual(pg.DataDirs["dnf"], []string{"/var/lib/pgsql"}) || !reflect.DeepEqual(pg.DataDirs["apt"], []string{"/var/lib/postgresql"}) {
		t.Errorf("postgresql dataDirs 不符: %+v", pg.DataDirs)
	}

	mariadb := byID["mariadb"]
	if len(mariadb.PostInstall["dnf"]) != 1 || len(mariadb.PostInstall["apt"]) != 1 ||
		!strings.HasPrefix(mariadb.PostInstall["dnf"][0], "mariadb ") || !strings.HasPrefix(mariadb.PostInstall["apt"][0], "mysql ") {
		t.Errorf("mariadb postInstall 客户端应为 dnf=mariadb / apt=mysql: %+v", mariadb.PostInstall)
	}

	redis := byID["redis"]
	if redis.PasswordLabel != "" || !reflect.DeepEqual(redis.DataDirs["dnf"], []string{"/var/lib/redis"}) {
		t.Errorf("redis passwordLabel/dataDirs 不符: %+v", redis)
	}
	mc := byID["memcached"]
	if mc.PasswordLabel != "" || len(mc.DataDirs["dnf"]) != 0 || len(mc.DataDirs["apt"]) != 0 {
		t.Errorf("memcached 应无密码且无数据目录: %+v", mc)
	}
}

// TestSysDetectPM 包管理器探测映射:yum/microdnf 归 dnf 键,apt-get/apt 归 apt 键,无 → none。
func TestSysDetectPM(t *testing.T) {
	cases := []struct{ found, wantKey, wantBin string }{
		{"dnf", sysPmKeyDnf, "dnf"},
		{"yum", sysPmKeyDnf, "yum"},
		{"microdnf", sysPmKeyDnf, "microdnf"},
		{"apt-get", sysPmKeyApt, "apt-get"},
		{"apt", sysPmKeyApt, "apt"},
		{"", sysPmKeyNone, ""},
	}
	for _, c := range cases {
		svc := &SysStoreService{lookPathFn: func(name string) (string, error) {
			if c.found != "" && name == c.found {
				return "/usr/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		}}
		key, bin := svc.detectPM()
		if key != c.wantKey || bin != c.wantBin {
			t.Errorf("探测到 %q: got (%s,%s) want (%s,%s)", c.found, key, bin, c.wantKey, c.wantBin)
		}
	}
	if got := sysPMReportName("microdnf"); got != "dnf" {
		t.Errorf("microdnf 展示名应为 dnf: %s", got)
	}
	if got := sysPMReportName("apt-get"); got != "apt" {
		t.Errorf("apt-get 展示名应为 apt: %s", got)
	}
	if got := sysPMReportName("yum"); got != "yum" {
		t.Errorf("yum 展示名应为 yum: %s", got)
	}
}

// TestSysPrivileged 权限探测:euid=0 直接为真;否则 sudo -n true(结果缓存 30s)。
func TestSysPrivileged(t *testing.T) {
	ctx := context.Background()

	t.Run("euid 0 不执行 sudo", func(t *testing.T) {
		fake := &sysFakeExec{}
		svc := &SysStoreService{
			execFn:     fake.fn,
			lookPathFn: func(string) (string, error) { return "", exec.ErrNotFound },
			geteuidFn:  func() int { return 0 },
		}
		if !svc.privileged(ctx) {
			t.Fatal("euid=0 应判定有权限")
		}
		if calls := fake.snapshot(); len(calls) != 0 {
			t.Fatalf("euid=0 不应执行 sudo 检测: %+v", calls)
		}
	})

	t.Run("sudo -n true 成功且缓存", func(t *testing.T) {
		fake := &sysFakeExec{}
		svc := &SysStoreService{execFn: fake.fn, geteuidFn: func() int { return 1000 }}
		if !svc.privileged(ctx) {
			t.Fatal("sudo -n true 成功应判定有权限")
		}
		calls := fake.snapshot()
		if len(calls) != 1 || calls[0].name != "sudo" || !reflect.DeepEqual(calls[0].args, []string{"-n", "true"}) {
			t.Fatalf("应执行 sudo -n true: %+v", calls)
		}
		if !svc.privileged(ctx) {
			t.Fatal("缓存结果应为有权限")
		}
		if got := fake.snapshot(); len(got) != 1 {
			t.Fatalf("缓存期内不应重复探测: %+v", got)
		}
	})

	t.Run("sudo 失败", func(t *testing.T) {
		fake := &sysFakeExec{failWhen: func(name string, _ []string) bool { return name == "sudo" }}
		svc := &SysStoreService{execFn: fake.fn, geteuidFn: func() int { return 1000 }}
		if svc.privileged(ctx) {
			t.Fatal("sudo 失败应判定无权限")
		}
	})
}

// TestSysExecSudoPrefix 命令构造:euid!=0 前缀 sudo -n、apt 系附加 DEBIAN_FRONTEND、查询类不走 sudo。
func TestSysExecSudoPrefix(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{}
	svc := newTestSysStore(t, "dnf", fake)

	// root:无前缀;dnf 无附加 env
	if _, err := svc.exec(ctx, nil, time.Second, "dnf", "install", "-y", "mysql-server"); err != nil {
		t.Fatal(err)
	}
	// root:apt-get 仍附加 DEBIAN_FRONTEND
	if _, err := svc.exec(ctx, nil, time.Second, "apt-get", "update"); err != nil {
		t.Fatal(err)
	}
	// 非 root:dnf → sudo -n dnf ...
	svc.geteuidFn = func() int { return 1000 }
	if _, err := svc.exec(ctx, nil, time.Second, "dnf", "install", "-y", "mysql-server"); err != nil {
		t.Fatal(err)
	}
	// 非 root:apt-get → sudo -n apt-get ... 且保留附加 env
	if _, err := svc.exec(ctx, nil, time.Second, "apt-get", "install", "-y", "mysql-server"); err != nil {
		t.Fatal(err)
	}
	// 查询类命令不加重启前缀
	if _, err := svc.execQuery(ctx, "systemctl", "is-active", "mysqld"); err != nil {
		t.Fatal(err)
	}

	want := []sysCallRecord{
		{name: "dnf", args: []string{"install", "-y", "mysql-server"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "update"}},
		{name: "sudo", args: []string{"-n", "dnf", "install", "-y", "mysql-server"}},
		{name: "sudo", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-n", "apt-get", "-o", aptLockTimeoutArg, "install", "-y", "mysql-server"}},
		{name: "systemctl", args: []string{"is-active", "mysqld"}},
	}
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("命令构造不符:\n got %+v\nwant %+v", calls, want)
	}
}

// TestSysInstallAptFlow apt 安装成功流程:先 update → install → enable --now →
// postInstall 密码替换 → dpkg-query 版本查询,并回写 installed 记录。
func TestSysInstallAptFlow(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{outputs: map[string]string{"dpkg-query -W": "8.0.39-0ubuntu22.04.1\n"}}
	svc := newTestSysStore(t, "apt-get", fake)

	view, task, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql", Password: "Passw0rdA1"})
	if err != nil {
		t.Fatalf("Install 报错: %v", err)
	}
	if view.Installed == nil || view.Installed.Status != model.SysAppStatusInstalling {
		t.Fatalf("返回视图应为 installing 状态: %+v", view.Installed)
	}
	if finished := sysWaitTask(t, svc.Tasks, task.ID); finished.Status != model.TaskStatusSuccess {
		t.Fatalf("安装任务应成功: %+v", finished)
	}

	want := []sysCallRecord{
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "update"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "install", "-y", "-s", "mysql-server"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "install", "-y", "mysql-server"}},
		{name: "systemctl", args: []string{"enable", "--now", "mysql"}},
		{name: "/bin/bash", args: []string{"-c", "mysql --protocol=socket -uroot -e \"ALTER USER 'root'@'localhost' IDENTIFIED BY 'Passw0rdA1';\""}},
		{name: "dpkg-query", args: []string{"-W", "-f=${Version}", "mysql-server"}},
	}
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("apt 安装命令序列不符:\n got %+v\nwant %+v", calls, want)
	}

	var rec model.SysApp
	if err := svc.DB.Where("app_id = ?", "mysql").First(&rec).Error; err != nil {
		t.Fatalf("查询安装记录失败: %v", err)
	}
	if rec.Status != model.SysAppStatusInstalled || rec.Version != "8.0.39-0ubuntu22.04.1" || rec.Password != "Passw0rdA1" {
		t.Fatalf("安装记录不符: %+v", rec)
	}
	// 主包模拟可装 → 不回退:实际包名/服务名留空(沿用目录默认)
	if rec.Package != "" || rec.Service != "" {
		t.Fatalf("未回退时 package/service 应为空: %+v", rec)
	}
}

// TestSysInstallAptFallback apt 回退:主包模拟失败 + 备用包模拟成功 → 实际安装 mariadb-server、
// 服务 mariadb、postInstall 换用备用(mariadb 客户端)命令,实际包名/服务名落库。
func TestSysInstallAptFallback(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{
		outputs: map[string]string{"dpkg-query -W": "1:10.11.8-1\n"},
		failWhen: func(name string, args []string) bool {
			// 仅主包 mysql-server 的模拟探测失败(Debian 源不收录场景)
			return name == "apt-get" && len(args) >= 6 && args[2] == "install" && args[3] == "-y" && args[4] == "-s" && args[5] == "mysql-server"
		},
	}
	svc := newTestSysStore(t, "apt-get", fake)

	_, task, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql", Password: "Passw0rdA1"})
	if err != nil {
		t.Fatalf("Install 报错: %v", err)
	}
	if finished := sysWaitTask(t, svc.Tasks, task.ID); finished.Status != model.TaskStatusSuccess {
		t.Fatalf("回退安装任务应成功: %+v", finished)
	}

	want := []sysCallRecord{
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "update"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "install", "-y", "-s", "mysql-server"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "install", "-y", "-s", "mariadb-server"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "install", "-y", "mariadb-server"}},
		{name: "systemctl", args: []string{"enable", "--now", "mariadb"}},
		{name: "/bin/bash", args: []string{"-c", "mariadb --protocol=socket -uroot -e \"ALTER USER 'root'@'localhost' IDENTIFIED BY 'Passw0rdA1';\""}},
		{name: "dpkg-query", args: []string{"-W", "-f=${Version}", "mariadb-server"}},
	}
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("apt 回退命令序列不符:\n got %+v\nwant %+v", calls, want)
	}

	var rec model.SysApp
	if err := svc.DB.Where("app_id = ?", "mysql").First(&rec).Error; err != nil {
		t.Fatalf("查询安装记录失败: %v", err)
	}
	if rec.Status != model.SysAppStatusInstalled {
		t.Fatalf("回退安装应成功: %+v", rec)
	}
	if rec.Package != "mariadb-server" || rec.Service != "mariadb" {
		t.Fatalf("实际包名/服务名应落库: %+v", rec)
	}

	// 视图与卸载/服务管理按落库实际值走
	view, err := svc.Get(ctx, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if view.Service != "mariadb" || view.Installed == nil || view.Installed.Package != "mariadb-server" {
		t.Fatalf("视图应透出实际服务名与包名: %+v", view)
	}
}

// TestSysInstallAptFallbackExhausted apt 主包与备用包模拟均失败 → 不回退,仍装主包,
// 真实安装保留原始错误,且命中 no installation candidate 时追加排查提示。
func TestSysInstallAptFallbackExhausted(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{
		failText: "Package mysql-server is not available, but is referred to by another package.\nE: Package 'mysql-server' has no installation candidate\n",
		failWhen: func(name string, args []string) bool {
			return name == "apt-get" && len(args) > 2 && args[2] == "install"
		},
	}
	svc := newTestSysStore(t, "apt-get", fake)

	_, task, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql", Password: "Passw0rdA1"})
	if err != nil {
		t.Fatalf("Install 报错: %v", err)
	}
	if finished := sysWaitTask(t, svc.Tasks, task.ID); finished.Status != model.TaskStatusFailed {
		t.Fatalf("两者均不可装时应失败: %+v", finished)
	}

	want := []sysCallRecord{
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "update"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "install", "-y", "-s", "mysql-server"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "install", "-y", "-s", "mariadb-server"}},
		{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "install", "-y", "mysql-server"}},
	}
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("均不可装时应维持主包真实安装:\n got %+v\nwant %+v", calls, want)
	}

	var rec model.SysApp
	if err := svc.DB.Where("app_id = ?", "mysql").First(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if rec.Status != model.SysAppStatusError || rec.Package != "" || rec.Service != "" {
		t.Fatalf("失败回写 error 且不落库回退值: %+v", rec)
	}
	if !strings.Contains(rec.Message, "安装软件包 mysql-server 失败") ||
		!strings.Contains(rec.Message, "no installation candidate") ||
		!strings.Contains(rec.Message, "提示:Debian 系官方源可能不收录该软件") ||
		strings.Contains(rec.Message, "mariadb") {
		t.Fatalf("错误信息应保留原始输出并追加排查提示: %s", rec.Message)
	}
}

// TestSysInstallDnfPostgresFlow dnf 安装 postgresql:随机密码生成、preStart 容错继续、
// runuser 改密命令、rpm 版本查询。
func TestSysInstallDnfPostgresFlow(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{
		outputs: map[string]string{"rpm -q": "16.4"},
		// preStart(postgresql-setup --initdb)失败 → 仅告警继续(兼容已初始化库)
		failWhen: func(name string, args []string) bool {
			return name == "/bin/bash" && len(args) >= 2 && strings.HasPrefix(args[1], "postgresql-setup")
		},
	}
	svc := newTestSysStore(t, "dnf", fake)

	_, task, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "postgresql"})
	if err != nil {
		t.Fatalf("Install 报错: %v", err)
	}
	if finished := sysWaitTask(t, svc.Tasks, task.ID); finished.Status != model.TaskStatusSuccess {
		t.Fatalf("preStart 失败应仅告警,任务仍成功: %+v", finished)
	}

	var rec model.SysApp
	if err := svc.DB.Where("app_id = ?", "postgresql").First(&rec).Error; err != nil {
		t.Fatalf("查询安装记录失败: %v", err)
	}
	if len(rec.Password) != storePasswordLength {
		t.Fatalf("未提供密码时应生成 %d 位随机密码: %q", storePasswordLength, rec.Password)
	}

	want := []sysCallRecord{
		{name: "dnf", args: []string{"install", "-y", "postgresql-server"}},
		{name: "/bin/bash", args: []string{"-c", "postgresql-setup --initdb"}},
		{name: "systemctl", args: []string{"enable", "--now", "postgresql"}},
		{name: "/bin/bash", args: []string{"-c", "runuser -u postgres -- psql -c \"ALTER USER postgres PASSWORD '" + rec.Password + "';\""}},
		{name: "rpm", args: []string{"-q", "--qf", "%{VERSION}", "postgresql-server"}},
	}
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("dnf 安装命令序列不符:\n got %+v\nwant %+v", calls, want)
	}
	if rec.Status != model.SysAppStatusInstalled || rec.Version != "16.4" {
		t.Fatalf("安装记录不符: %+v", rec)
	}
}

// TestSysInstallFailureWritesError 安装失败回写 error 状态;error 状态允许重装(不 409)。
func TestSysInstallFailureWritesError(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{failWhen: func(name string, args []string) bool {
		return name == "dnf" && len(args) > 0 && args[0] == "install"
	}}
	svc := newTestSysStore(t, "dnf", fake)

	_, task, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql"})
	if err != nil {
		t.Fatalf("Install 报错: %v", err)
	}
	if finished := sysWaitTask(t, svc.Tasks, task.ID); finished.Status != model.TaskStatusFailed {
		t.Fatalf("安装失败任务应为 failed: %+v", finished)
	}
	var rec model.SysApp
	if err := svc.DB.Where("app_id = ?", "mysql").First(&rec).Error; err != nil {
		t.Fatalf("查询安装记录失败: %v", err)
	}
	if rec.Status != model.SysAppStatusError || !strings.Contains(rec.Message, "安装软件包") {
		t.Fatalf("失败应回写 error 状态与原因: %+v", rec)
	}

	// error 状态不 409,重装复用记录成功
	fake.failWhen = nil
	fake.outputs = map[string]string{"rpm -q": "8.0.39"}
	_, task2, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql", Password: "RetryPass001"})
	if err != nil {
		t.Fatalf("error 状态重装不应 409: %v", err)
	}
	if finished := sysWaitTask(t, svc.Tasks, task2.ID); finished.Status != model.TaskStatusSuccess {
		t.Fatalf("重装任务应成功: %+v", finished)
	}
	var rec2 model.SysApp
	if err := svc.DB.Where("app_id = ?", "mysql").First(&rec2).Error; err != nil {
		t.Fatal(err)
	}
	if rec2.ID != rec.ID || rec2.Status != model.SysAppStatusInstalled || rec2.Password != "RetryPass001" {
		t.Fatalf("重装应复用记录并回写成功: %+v", rec2)
	}
}

// TestSysInstallValidation 安装同步校验:目录不存在 400、密码超长 400、重复安装 409、
// 无包管理器/无权限 500。
func TestSysInstallValidation(t *testing.T) {
	ctx := context.Background()
	svc := newTestSysStore(t, "dnf", &sysFakeExec{})

	if _, _, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "not-exist"}); storeErrCode(t, err) != 400 {
		t.Fatalf("目录不存在应 400: %v", err)
	}
	if _, _, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql", Password: strings.Repeat("a", sysPasswordMaxLength+1)}); storeErrCode(t, err) != 400 {
		t.Fatalf("密码超长应 400: %v", err)
	}

	// installing / installed 均拒绝重装
	for _, status := range []string{model.SysAppStatusInstalling, model.SysAppStatusInstalled} {
		if err := svc.DB.Where("app_id = ?", "mysql").Delete(&model.SysApp{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := svc.DB.Create(&model.SysApp{AppID: "mysql", Name: "MySQL", Status: status}).Error; err != nil {
			t.Fatal(err)
		}
		_, _, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql"})
		if storeErrCode(t, err) != 409 {
			t.Fatalf("状态 %s 时重装应 409: %v", status, err)
		}
	}

	// 无包管理器 → 500
	svcNone := newTestSysStore(t, "", &sysFakeExec{})
	_, _, err := svcNone.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql"})
	if storeErrCode(t, err) != 500 || !strings.Contains(err.Error(), "未检测到受支持的包管理器") {
		t.Fatalf("无包管理器应 500 且提示明确: %v", err)
	}

	// 非 root 且 sudo 不可用 → 500
	svcNoSudo := newTestSysStore(t, "dnf", &sysFakeExec{failWhen: func(name string, _ []string) bool { return name == "sudo" }})
	svcNoSudo.geteuidFn = func() int { return 1000 }
	_, _, err = svcNoSudo.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql"})
	if storeErrCode(t, err) != 500 || !strings.Contains(err.Error(), "需要 root 权限或免密 sudo") {
		t.Fatalf("无权限应 500 且提示明确: %v", err)
	}
}

// TestSysUninstallFlow 卸载:disable --now → remove → purge(rm -rf)→ 删记录;
// purge=false 不删数据目录;未安装 404、目录不存在 400。
func TestSysUninstallFlow(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{}
	svc := newTestSysStore(t, "dnf", fake)

	if _, err := svc.Uninstall(ctx, sysTestViewer, "mysql", false); storeErrCode(t, err) != 404 {
		t.Fatalf("未安装应 404: %v", err)
	}
	if _, err := svc.Uninstall(ctx, sysTestViewer, "not-exist", false); storeErrCode(t, err) != 400 {
		t.Fatalf("目录不存在应 400: %v", err)
	}

	// purge=true:完整序列含 rm -rf 数据目录
	if err := svc.DB.Create(&model.SysApp{AppID: "redis", Name: "Redis", Status: model.SysAppStatusInstalled}).Error; err != nil {
		t.Fatal(err)
	}
	task, err := svc.Uninstall(ctx, sysTestViewer, "redis", true)
	if err != nil {
		t.Fatalf("Uninstall 报错: %v", err)
	}
	if finished := sysWaitTask(t, svc.Tasks, task.ID); finished.Status != model.TaskStatusSuccess {
		t.Fatalf("卸载任务应成功: %+v", finished)
	}
	want := []sysCallRecord{
		{name: "systemctl", args: []string{"disable", "--now", "redis"}},
		{name: "dnf", args: []string{"remove", "-y", "redis"}},
		{name: "rm", args: []string{"-rf", "--", "/var/lib/redis"}},
	}
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("卸载命令序列不符:\n got %+v\nwant %+v", calls, want)
	}
	var count int64
	svc.DB.Model(&model.SysApp{}).Where("app_id = ?", "redis").Count(&count)
	if count != 0 {
		t.Fatalf("卸载后应删除安装记录: %d", count)
	}

	// purge=false:不执行 rm
	fake2 := &sysFakeExec{}
	svc2 := newTestSysStore(t, "dnf", fake2)
	if err := svc2.DB.Create(&model.SysApp{AppID: "redis", Name: "Redis", Status: model.SysAppStatusInstalled}).Error; err != nil {
		t.Fatal(err)
	}
	task2, err := svc2.Uninstall(ctx, sysTestViewer, "redis", false)
	if err != nil {
		t.Fatal(err)
	}
	if finished := sysWaitTask(t, svc2.Tasks, task2.ID); finished.Status != model.TaskStatusSuccess {
		t.Fatalf("卸载任务应成功: %+v", finished)
	}
	for _, c := range fake2.snapshot() {
		if c.name == "rm" {
			t.Fatalf("purge=false 不应删除数据目录: %+v", c)
		}
	}
}

// TestSysActualValues 安装记录落库实际值(apt 回退)后:卸载 remove 实际包、
// 服务启停 systemctl 用实际 unit。
func TestSysActualValues(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{outputs: map[string]string{
		"systemctl is-active":  "active",
		"systemctl is-enabled": "enabled",
	}}
	svc := newTestSysStore(t, "apt-get", fake)
	if err := svc.DB.Create(&model.SysApp{
		AppID: "mysql", Name: "MySQL", Status: model.SysAppStatusInstalled,
		Package: "mariadb-server", Service: "mariadb",
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 服务启停按实际 unit(执行后回查 is-active/is-enabled)
	if _, err := svc.ServiceAction(ctx, "mysql", "restart"); err != nil {
		t.Fatalf("ServiceAction 报错: %v", err)
	}
	want := []sysCallRecord{
		{name: "systemctl", args: []string{"restart", "mariadb"}},
		{name: "systemctl", args: []string{"is-active", "mariadb"}},
		{name: "systemctl", args: []string{"is-enabled", "mariadb"}},
	}
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("服务启停应用实际服务名: %+v", calls)
	}

	// 卸载 remove 实际包、disable 实际服务
	task, err := svc.Uninstall(ctx, sysTestViewer, "mysql", false)
	if err != nil {
		t.Fatalf("Uninstall 报错: %v", err)
	}
	if finished := sysWaitTask(t, svc.Tasks, task.ID); finished.Status != model.TaskStatusSuccess {
		t.Fatalf("卸载任务应成功: %+v", finished)
	}
	want = append(want, sysCallRecord{name: "systemctl", args: []string{"disable", "--now", "mariadb"}})
	want = append(want, sysCallRecord{name: "apt-get", env: []string{"DEBIAN_FRONTEND=noninteractive"}, args: []string{"-o", aptLockTimeoutArg, "remove", "-y", "mariadb-server"}})
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("卸载命令序列不符:\n got %+v\nwant %+v", calls, want)
	}
}

// TestSysPurgeDirAllowed purge 路径白名单:仅 /var/lib/ 下的规范绝对路径;../ 与 /tmp 必须被拒。
func TestSysPurgeDirAllowed(t *testing.T) {
	for _, dir := range []string{"/var/lib/mysql", "/var/lib/pgsql", "/var/lib/postgresql", "/var/lib/redis"} {
		if !sysPurgeDirAllowed(dir) {
			t.Errorf("合法路径被拒: %s", dir)
		}
	}
	for _, dir := range []string{
		"/var/lib/../etc", // ../ 逃逸
		"/var/lib/mysql/", // 尾斜杠(Clean 后变化)
		"/var/lib//mysql", // 连续斜杠(Clean 后变化)
		"/tmp/evil",       // 非白名单前缀
		"/etc/passwd",     // 非白名单前缀
		"var/lib/mysql",   // 相对路径
		"/var/lib",        // 白名单根本身(不在 /var/lib/ 之下)
		"/var/libmysql",   // 前缀边界(无分隔符)
		"",                // 空路径
	} {
		if sysPurgeDirAllowed(dir) {
			t.Errorf("非法路径未被拒: %q", dir)
		}
	}
}

// TestSysServiceAction 服务启停:非法 action 400、未安装 404、成功执行并回查状态。
func TestSysServiceAction(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{outputs: map[string]string{
		"systemctl is-active":  "active",
		"systemctl is-enabled": "enabled",
	}}
	svc := newTestSysStore(t, "dnf", fake)

	if _, err := svc.ServiceAction(ctx, "mysql", "reload"); storeErrCode(t, err) != 400 {
		t.Fatalf("非法 action 应 400: %v", err)
	}
	if _, err := svc.ServiceAction(ctx, "mysql", "start"); storeErrCode(t, err) != 404 {
		t.Fatalf("未安装应 404: %v", err)
	}

	if err := svc.DB.Create(&model.SysApp{AppID: "mysql", Name: "MySQL", Status: model.SysAppStatusInstalled}).Error; err != nil {
		t.Fatal(err)
	}
	result, err := svc.ServiceAction(ctx, "mysql", "start")
	if err != nil {
		t.Fatalf("ServiceAction 报错: %v", err)
	}
	if !result.ServiceActive || !result.ServiceEnabled {
		t.Fatalf("应回查到 active/enabled: %+v", result)
	}
	want := []sysCallRecord{
		{name: "systemctl", args: []string{"start", "mysqld"}},
		{name: "systemctl", args: []string{"is-active", "mysqld"}},
		{name: "systemctl", args: []string{"is-enabled", "mysqld"}},
	}
	if calls := fake.snapshot(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("服务启停命令序列不符:\n got %+v\nwant %+v", calls, want)
	}

	// systemctl 执行失败 → 500
	failFake := &sysFakeExec{failWhen: func(name string, args []string) bool {
		return name == "systemctl" && len(args) > 0 && args[0] == "stop"
	}}
	svc2 := newTestSysStore(t, "dnf", failFake)
	if err := svc2.DB.Create(&model.SysApp{AppID: "mysql", Name: "MySQL", Status: model.SysAppStatusInstalled}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.ServiceAction(ctx, "mysql", "stop"); storeErrCode(t, err) != 500 {
		t.Fatalf("systemctl 失败应 500: %v", err)
	}
}

// TestSysViews 视图组装:未安装 installed=null;installing 不查服务状态;
// installed 回查 active/enabled;目录不存在 404。
func TestSysViews(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{outputs: map[string]string{
		"systemctl is-active":  "active",
		"systemctl is-enabled": "enabled",
	}}
	svc := newTestSysStore(t, "dnf", fake)

	views, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 6 {
		t.Fatalf("视图数量应等于目录数: %d", len(views))
	}
	var mysqlView *SysAppView
	for i, v := range views {
		if v.Installed != nil {
			t.Errorf("%s: 未安装时 installed 应为 null", v.ID)
		}
		if v.Service == "" && v.ID != "sqlite3" { // sqlite3 为 CLI 工具型软件,无后台服务
			t.Errorf("%s: 应解析出 systemd unit 名", v.ID)
		}
		if v.ID == "mysql" {
			mysqlView = views[i]
		}
	}
	if mysqlView == nil || mysqlView.Service != "mysqld" || len(mysqlView.Ports) != 1 || mysqlView.Ports[0].Port != 3306 {
		t.Fatalf("mysql 视图不符: %+v", mysqlView)
	}
	if mysqlView.PasswordLabel != "root 密码" || mysqlView.Category != "数据库" {
		t.Fatalf("mysql 展示字段不符: %+v", mysqlView)
	}
	for _, v := range views {
		if v.ID == "redis" && v.PasswordLabel != "" {
			t.Fatalf("redis 无密码概念: %+v", v)
		}
	}

	// installing 状态:installed 非 null,但不应查询 systemctl
	if err := svc.DB.Create(&model.SysApp{AppID: "mysql", Name: "MySQL", Status: model.SysAppStatusInstalling}).Error; err != nil {
		t.Fatal(err)
	}
	before := len(fake.snapshot())
	view, err := svc.Get(ctx, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if view.Installed == nil || view.Installed.Status != model.SysAppStatusInstalling || view.Installed.ServiceActive {
		t.Fatalf("installing 视图不符: %+v", view.Installed)
	}
	if got := len(fake.snapshot()); got != before {
		t.Fatalf("installing 状态不应查询服务状态: %d → %d", before, got)
	}

	// installed 状态:回查 active/enabled
	if err := svc.DB.Model(&model.SysApp{}).Where("app_id = ?", "mysql").
		Updates(map[string]any{"status": model.SysAppStatusInstalled, "version": "8.0.39", "password": "P"}).Error; err != nil {
		t.Fatal(err)
	}
	view, err = svc.Get(ctx, "mysql")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Installed.ServiceActive || !view.Installed.ServiceEnabled || view.Installed.Version != "8.0.39" || view.Installed.Password != "P" {
		t.Fatalf("installed 视图不符: %+v", view.Installed)
	}

	if _, err := svc.Get(ctx, "not-exist"); storeErrCode(t, err) != 404 {
		t.Fatalf("目录不存在应 404: %v", err)
	}
}

// TestSysCapability 能力探测:各 pm 展示名与 warning 文案。
func TestSysCapability(t *testing.T) {
	ctx := context.Background()

	c := newTestSysStore(t, "dnf", &sysFakeExec{}).Capability(ctx)
	if c.PM != "dnf" || !c.Privileged || c.Warning != "" {
		t.Fatalf("dnf + root 能力不符: %+v", c)
	}

	c = newTestSysStore(t, "yum", &sysFakeExec{}).Capability(ctx)
	if c.PM != "yum" {
		t.Fatalf("yum 展示名不符: %+v", c)
	}

	c = newTestSysStore(t, "", &sysFakeExec{}).Capability(ctx)
	if c.PM != "none" || c.Warning == "" || !strings.Contains(c.Warning, "未检测到受支持的包管理器") {
		t.Fatalf("无包管理器能力不符: %+v", c)
	}

	svcNoSudo := newTestSysStore(t, "dnf", &sysFakeExec{failWhen: func(name string, _ []string) bool { return name == "sudo" }})
	svcNoSudo.geteuidFn = func() int { return 1000 }
	c = svcNoSudo.Capability(ctx)
	if c.Privileged || !strings.Contains(c.Warning, "需要 root 权限或免密 sudo") {
		t.Fatalf("无权限能力不符: %+v", c)
	}
}
