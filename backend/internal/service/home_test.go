package service

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

func TestValidateUsername(t *testing.T) {
	for _, ok := range []string{"admin", "alice", "a_b-c1", "_svc", "user123"} {
		if err := ValidateUsername(ok); err != nil {
			t.Fatalf("%q 应合法: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ab", "Alice", "1alice", "-alice", "a b", "a/b", "a.b", strings.Repeat("a", 33),
		"root", "www-data", "nginx", "mysql", "docker", "nobody", "sshd"} {
		if err := ValidateUsername(bad); err == nil {
			t.Fatalf("%q 应被拒绝", bad)
		}
	}
}

func TestUserHomePaths(t *testing.T) {
	if got := UserHomeDir("/home", "alice"); got != "/home/alice" {
		t.Fatalf("home=%s", got)
	}
	if got := UserWWWDir("/home", "alice"); got != "/home/alice/www" {
		t.Fatalf("www=%s", got)
	}
}

func TestEnsureUserHomePerms(t *testing.T) {
	base := t.TempDir()
	u := &model.User{ID: 7, Username: "alice"}
	if err := EnsureUserHome(u, base); err != nil {
		t.Fatal(err)
	}
	for sub, want := range map[string]os.FileMode{"": 0o711, "www": 0o755, "apps": 0o700, "logs": 0o700} {
		info, err := os.Stat(filepath.Join(base, "alice", sub))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Fatalf("%s perm=%o want %o", sub, info.Mode().Perm(), want)
		}
	}
	// 幂等
	if err := EnsureUserHome(u, base); err != nil {
		t.Fatal(err)
	}
}

// stubSysUser 注入系统用户钩子,返回记录的命令列表。
func stubSysUser(t *testing.T, existing *user.User, group *user.Group) *[]string {
	t.Helper()
	cmds := &[]string{}
	oldEuid, oldLU, oldLG, oldLID, oldRun := sysGeteuid, sysLookupUser, sysLookupGroup, sysLookupID, sysRunCmd
	sysGeteuid = func() int { return 0 }
	sysLookupUser = func(name string) (*user.User, error) {
		if existing != nil && existing.Username == name {
			return existing, nil
		}
		return nil, errors.New("no such user")
	}
	sysLookupGroup = func(name string) (*user.Group, error) {
		if group != nil && group.Name == name {
			return group, nil
		}
		return nil, errors.New("no such group")
	}
	sysLookupID = func(uid string) (*user.User, error) { return nil, errors.New("no such uid") }
	sysRunCmd = func(name string, args ...string) error {
		*cmds = append(*cmds, name+" "+strings.Join(args, " "))
		return nil
	}
	t.Cleanup(func() {
		sysGeteuid, sysLookupUser, sysLookupGroup, sysLookupID, sysRunCmd = oldEuid, oldLU, oldLG, oldLID, oldRun
	})
	return cmds
}

func TestEnsureSystemUserCreate(t *testing.T) {
	cmds := stubSysUser(t, nil, nil)
	u := &model.User{ID: 3, Username: "alice"}
	if err := EnsureSystemUser(u, "/home"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(*cmds, "\n")
	if !strings.Contains(joined, "groupadd -g 100003 alice") {
		t.Fatalf("缺 groupadd: %s", joined)
	}
	if !strings.Contains(joined, "useradd -u 100003 -g 100003 -d /home/alice -s ") ||
		!strings.Contains(joined, "nologin") && !strings.Contains(joined, "/bin/false") {
		t.Fatalf("useradd 参数不符: %s", joined)
	}
	// 自定义基址不建系统用户
	*cmds = nil
	if err := EnsureSystemUser(u, "/data/home"); err != nil {
		t.Fatal(err)
	}
	if len(*cmds) != 0 {
		t.Fatalf("自定义基址不应动系统账号: %v", *cmds)
	}
}

func TestEnsureSystemUserConflict(t *testing.T) {
	stubSysUser(t, &user.User{Username: "alice", Uid: "1000", Gid: "1000", HomeDir: "/home/alice"}, nil)
	u := &model.User{ID: 3, Username: "alice"}
	if err := EnsureSystemUser(u, "/home"); err == nil {
		t.Fatal("uid 不符应报错不覆盖")
	}
	// 已存在且一致 → 幂等校正 shell
	cmds := stubSysUser(t, &user.User{Username: "alice", Uid: "100003", Gid: "100003", HomeDir: "/home/alice"}, nil)
	if err := EnsureSystemUser(u, "/home"); err != nil {
		t.Fatal(err)
	}
	if len(*cmds) == 0 || !strings.Contains((*cmds)[len(*cmds)-1], "usermod -s") {
		t.Fatalf("应校正 shell: %v", *cmds)
	}
}

func TestRemoveSystemUserGuard(t *testing.T) {
	cmds := stubSysUser(t, &user.User{Username: "alice", Uid: "1000", Gid: "1000"}, nil)
	u := &model.User{ID: 3, Username: "alice"}
	if err := RemoveSystemUser(u); err == nil {
		t.Fatal("uid 不符应拒绝删除系统用户")
	}
	if len(*cmds) != 0 {
		t.Fatalf("不应执行删除: %v", *cmds)
	}
}

func TestMigrateLegacyUserHome(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		DataDir:       dir,
		HomeBase:      filepath.Join(dir, "home"),
		LegacyWWWRoot: filepath.Join(dir, "wwwroot"),
	}
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })

	u := &model.User{Username: "alice", Password: "x", Role: model.RoleUser, Status: model.UserStatusEnabled}
	if err := db.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	legacyHome := filepath.Join(cfg.LegacyWWWRoot, "alice")
	siteRoot := filepath.Join(legacyHome, "example.com")
	if err := os.MkdirAll(siteRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siteRoot, "index.html"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyHome, "note.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	site := &model.Site{UserID: u.ID, Domains: []string{"example.com"}, Type: "static", Mode: "static", Root: siteRoot, HTTPSMode: "http", Enabled: true}
	if err := db.Create(site).Error; err != nil {
		t.Fatal(err)
	}
	app := &model.App{UserID: u.ID, Name: "a1", Mode: "local", Status: "stopped", Workdir: legacyHome,
		Volumes: []model.VolumeMapping{{Host: filepath.Join(legacyHome, "data"), Container: "/data"}}}
	if err := db.Create(app).Error; err != nil {
		t.Fatal(err)
	}
	cron := &model.CronJob{UserID: u.ID, Name: "c1", Spec: "* * * * *", Type: "shell",
		Command: "cd " + legacyHome + " && ./run.sh", Enabled: true}
	if err := db.Create(cron).Error; err != nil {
		t.Fatal(err)
	}

	if err := MigrateLegacyUserHome(db, cfg, u); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(cfg.HomeBase, "alice")
	if data, err := os.ReadFile(filepath.Join(home, "example.com", "index.html")); err != nil || string(data) != "hi" {
		t.Fatalf("站点文件未迁: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(home, "note.txt")); err != nil {
		t.Fatalf("家目录文件未迁: %v", err)
	}
	if _, err := os.Stat(legacyHome); !os.IsNotExist(err) {
		t.Fatal("旧目录应清理")
	}
	var gotSite model.Site
	db.First(&gotSite, site.ID)
	if gotSite.Root != filepath.Join(home, "example.com") {
		t.Fatalf("site root 未改写: %s", gotSite.Root)
	}
	var gotApp model.App
	db.First(&gotApp, app.ID)
	if gotApp.Workdir != home || gotApp.Volumes[0].Host != filepath.Join(home, "data") {
		t.Fatalf("app 路径未改写: %+v", gotApp)
	}
	var gotCron model.CronJob
	db.First(&gotCron, cron.ID)
	if !strings.Contains(gotCron.Command, home) || strings.Contains(gotCron.Command, legacyHome) {
		t.Fatalf("cron 命令未改写: %s", gotCron.Command)
	}
	// 幂等重跑
	if err := MigrateLegacyUserHome(db, cfg, u); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyInvalidUsernameNotLocked(t *testing.T) {
	base := t.TempDir()
	// 存量大写用户名:目录可建,系统用户跳过,不报错锁人
	u := &model.User{ID: 9, Username: "Alice"}
	if err := ProvisionUser(u, base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "Alice", "www")); err != nil {
		t.Fatal(err)
	}
	// 路径穿越段拒绝建目录
	bad := &model.User{ID: 10, Username: "../evil"}
	if err := EnsureUserHome(bad, base); err == nil {
		t.Fatal("穿越用户名应拒绝")
	}
}
