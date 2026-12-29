package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// newTestApplyService 构造 apply/deploy 测试环境(独立临时目录,无 nginx)。
func newTestApplyService(t *testing.T) (*ApplyService, *Viewer, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("LITEPANEL_NGINX_BIN", filepath.Join(dir, "no-nginx"))
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	cfg := &config.Config{Port: "8899", DataDir: dir, HomeBase: filepath.Join(dir, "home")}
	tm := newTaskManager(db, dir)
	tm.homeBase = cfg.HomeBase
	docker := newDockerService()
	local := newLocalManager(db, dir)
	local.homeBase = cfg.HomeBase
	apps := newAppService(db, cfg, tm, docker, local)
	websites := newWebsiteService(db, cfg, tm, docker, newPHPFPMService(db, cfg))
	websites.Apps = apps
	svc := NewApplyService(apps, websites, tm, newRuntimeService(db, cfg, tm), newAuditService(db))
	viewer := &Viewer{ID: 1, Username: "admin", Role: "admin", IsAdmin: true}
	home := websites.HomeDir(viewer)
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return svc, viewer, home
}

func planActions(resp *ApplyResponse) []string {
	out := []string{}
	for _, p := range resp.Plan {
		out = append(out, p.Action+"/"+p.Kind+"/"+p.Name)
	}
	return out
}

func baseManifest(workdir string) Manifest {
	return Manifest{
		Apps: []ManifestApp{{
			Name: "web", Type: "local", Command: "./web", Workdir: workdir,
			Port: 8080, Env: map[string]string{"MODE": "prod"},
		}},
		Sites: []ManifestSite{{
			Domains: []string{"example.com"}, Type: "proxy",
			Upstream: "127.0.0.1:8080", HTTPSMode: "http", Remark: strPtr("主站"),
		}},
	}
}

// TestApplyDryRunAndIdempotent dryRun 只出 plan 不执行;apply 后同清单再 apply 全 noop;
// 字段变更产生 update plan 且 dryRun 不落库。
func TestApplyDryRunAndIdempotent(t *testing.T) {
	svc, viewer, home := newTestApplyService(t)
	workdir := filepath.Join(home, "apps", "web")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := baseManifest(workdir)

	resp, err := svc.Apply(viewer, ApplyRequest{Manifest: manifest, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Applied || len(resp.Results) != 0 {
		t.Fatalf("dryRun 不应执行: %+v", resp)
	}
	if got := strings.Join(planActions(resp), ","); got != "create/app/web,create/site/example.com" {
		t.Fatalf("dryRun plan 不符: %s", got)
	}
	if apps, _ := svc.ownApps(viewer); len(apps) != 0 {
		t.Fatalf("dryRun 后不应有应用,实际 %d", len(apps))
	}

	resp, err = svc.Apply(viewer, ApplyRequest{Manifest: manifest})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Applied || len(resp.Results) != 2 || !resp.Results[0].OK || !resp.Results[1].OK {
		t.Fatalf("apply 结果不符: %+v", resp)
	}
	apps, _ := svc.ownApps(viewer)
	if len(apps) != 1 || envListToMap(apps[0].Env)["PORT"] != "8080" || envListToMap(apps[0].Env)["MODE"] != "prod" {
		t.Fatalf("应用 env 不符(port 应注入 PORT): %+v", apps)
	}

	// 幂等:同清单再 apply 全 noop
	resp, err = svc.Apply(viewer, ApplyRequest{Manifest: manifest})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(planActions(resp), ","); got != "noop/app/web,noop/site/example.com" {
		t.Fatalf("幂等 plan 应全 noop: %s (%+v)", got, resp.Plan)
	}

	// 变更 env + remark:dryRun 出 update 且不落库,apply 后再 noop
	changed := baseManifest(workdir)
	changed.Apps[0].Env = map[string]string{"MODE": "dev", "EXTRA": "1"}
	changed.Sites[0].Remark = strPtr("新备注")
	resp, err = svc.Apply(viewer, ApplyRequest{Manifest: changed, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(planActions(resp), ","); got != "update/app/web,update/site/example.com" {
		t.Fatalf("变更 plan 不符: %s", got)
	}
	joined := strings.Join(resp.Plan[0].Changes, ";")
	if !strings.Contains(joined, "env.MODE") || !strings.Contains(joined, "env.EXTRA") {
		t.Fatalf("app changes 应含 env 差异: %s", joined)
	}
	if strings.Contains(joined, "prod") || strings.Contains(joined, "dev") {
		t.Fatalf("env 值不应回显进 plan: %s", joined)
	}
	apps, _ = svc.ownApps(viewer)
	if envListToMap(apps[0].Env)["MODE"] != "prod" {
		t.Fatalf("dryRun 不应落库")
	}
	if _, err := svc.Apply(viewer, ApplyRequest{Manifest: changed}); err != nil {
		t.Fatal(err)
	}
	resp, err = svc.Apply(viewer, ApplyRequest{Manifest: changed})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(planActions(resp), ","); got != "noop/app/web,noop/site/example.com" {
		t.Fatalf("更新后应 noop: %s", got)
	}
	// 审计已记录 apply
	var audits []model.AuditLog
	svc.Apps.DB.Where("action = ?", "apply").Find(&audits)
	if len(audits) == 0 {
		t.Fatalf("apply 后应有审计记录")
	}
}

// TestApplyPruneProtection prune=false 不动清单外资源;prune=true 只删本人资源,
// 他人资源与商店应用受保护。
func TestApplyPruneProtection(t *testing.T) {
	svc, viewer, home := newTestApplyService(t)
	workdir := filepath.Join(home, "apps", "web")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := baseManifest(workdir)
	if _, err := svc.Apply(viewer, ApplyRequest{Manifest: manifest}); err != nil {
		t.Fatal(err)
	}
	// 清单外本人资源 + 商店应用 + 他人资源(直插 DB 模拟存量)
	db := svc.Apps.DB
	extra := model.App{Name: "extra", UserID: 1, Mode: model.AppModeLocal, Status: model.AppStatusStopped, Command: "./x", Workdir: workdir}
	store := model.App{Name: "mysql", UserID: 1, Mode: model.AppModeDocker, Status: model.AppStatusStopped, Image: "mysql:8", StoreKey: "mysql@8.0"}
	otherApp := model.App{Name: "other", UserID: 2, Mode: model.AppModeLocal, Status: model.AppStatusStopped, Command: "./y", Workdir: workdir}
	extraSite := model.Site{UserID: 1, Domains: []string{"extra.example.com"}, Type: "proxy", Mode: "proxy", Upstream: "127.0.0.1:9000", HTTPSMode: "http", Enabled: true}
	otherSite := model.Site{UserID: 2, Domains: []string{"other.example.com"}, Type: "proxy", Mode: "proxy", Upstream: "127.0.0.1:9001", HTTPSMode: "http", Enabled: true}
	for _, row := range []any{&extra, &store, &otherApp, &extraSite, &otherSite} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	// prune=false:无 delete,清单外资源保留
	resp, err := svc.Apply(viewer, ApplyRequest{Manifest: manifest})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range resp.Plan {
		if p.Action == "delete" {
			t.Fatalf("prune=false 不应有 delete: %+v", resp.Plan)
		}
	}

	// prune=true dryRun:delete 本人 extra 站点/应用,商店应用 noop 跳过,他人资源不在 plan
	resp, err = svc.Apply(viewer, ApplyRequest{Manifest: manifest, DryRun: true, Prune: true})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(planActions(resp), ",")
	for _, want := range []string{"delete/site/extra.example.com", "delete/app/extra", "noop/app/mysql"} {
		if !strings.Contains(got, want) {
			t.Fatalf("prune plan 缺 %s: %s", want, got)
		}
	}
	if strings.Contains(got, "other") {
		t.Fatalf("prune plan 不应含他人资源: %s", got)
	}

	// prune=true 执行:站点删除,应用异步卸载最终消失,商店/他人保留
	resp, err = svc.Apply(viewer, ApplyRequest{Manifest: manifest, Prune: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range resp.Results {
		if !r.OK {
			t.Fatalf("prune 结果应全 ok: %+v", resp.Results)
		}
	}
	var siteCount int64
	db.Model(&model.Site{}).Where("id = ?", extraSite.ID).Count(&siteCount)
	if siteCount != 0 {
		t.Fatalf("extra 站点应已删除")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int64
		db.Model(&model.App{}).Where("id = ?", extra.ID).Count(&n)
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("extra 应用卸载超时未删除")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, keep := range []struct {
		model any
		id    uint
		name  string
	}{
		{&model.App{}, store.ID, "商店应用"}, {&model.App{}, otherApp.ID, "他人应用"},
		{&model.Site{}, otherSite.ID, "他人站点"},
	} {
		var n int64
		db.Model(keep.model).Where("id = ?", keep.id).Count(&n)
		if n != 1 {
			t.Fatalf("%s 应保留", keep.name)
		}
	}
}

// TestApplyProjectSite 项目站点 apply 建关联应用并反代;再 apply noop;
// prune 时关联应用受保护(即使未写进 manifest.apps)。
func TestApplyProjectSite(t *testing.T) {
	svc, viewer, home := newTestApplyService(t)
	workdir := filepath.Join(home, "apps", "gosvc")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Sites: []ManifestSite{{
		Domains: []string{"go.example.com"}, Type: "go", Command: "./gosvc",
		Workdir: workdir, Port: 18080, HTTPSMode: "http",
	}}}
	resp, err := svc.Apply(viewer, ApplyRequest{Manifest: manifest})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Results) != 1 || !resp.Results[0].OK {
		t.Fatalf("项目站点创建失败: %+v", resp)
	}
	sites, _ := svc.ownSites(viewer)
	apps, _ := svc.ownApps(viewer)
	if len(sites) != 1 || sites[0].Upstream != "127.0.0.1:18080" || sites[0].UpstreamAppID == nil {
		t.Fatalf("站点 upstream/关联不符: %+v", sites)
	}
	if len(apps) != 1 || apps[0].Name != "go.example.com" || apps[0].Command != "./gosvc" {
		t.Fatalf("关联应用不符: %+v", apps)
	}
	resp, err = svc.Apply(viewer, ApplyRequest{Manifest: manifest, Prune: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(planActions(resp), ","); got != "noop/site/go.example.com" {
		t.Fatalf("项目站点再 apply 应 noop 且关联应用不被 prune: %s", got)
	}
	// 改 command → 站点 update 含关联应用差异
	manifest.Sites[0].Command = "./gosvc -v2"
	resp, err = svc.Apply(viewer, ApplyRequest{Manifest: manifest, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Plan[0].Action != "update" || !strings.Contains(strings.Join(resp.Plan[0].Changes, ";"), "关联应用 command") {
		t.Fatalf("关联应用 command 差异未报告: %+v", resp.Plan)
	}
}

// TestApplyValidation 清单结构与硬冲突校验整单 400。
func TestApplyValidation(t *testing.T) {
	svc, viewer, home := newTestApplyService(t)
	workdir := filepath.Join(home, "apps", "web")
	if err := os.MkdirAll(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(viewer, ApplyRequest{Manifest: baseManifest(workdir)}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		manifest Manifest
		wantSub  string
	}{
		{"应用重名", Manifest{Apps: []ManifestApp{{Name: "a", Type: "local", Command: "x", Workdir: workdir}, {Name: "a", Type: "local", Command: "y", Workdir: workdir}}}, "重名"},
		{"不支持的 app type", Manifest{Apps: []ManifestApp{{Name: "a", Type: "podman"}}}, "不支持的 type"},
		{"local 缺 command", Manifest{Apps: []ManifestApp{{Name: "newapp", Type: "local", Workdir: workdir}}}, "必须指定 command"},
		{"docker 缺 image", Manifest{Apps: []ManifestApp{{Name: "newapp", Type: "docker"}}}, "必须指定 image"},
		{"app type 不可变", Manifest{Apps: []ManifestApp{{Name: "web", Type: "docker", Image: "nginx"}}}, "类型为 local"},
		{"不支持的 site type", Manifest{Sites: []ManifestSite{{Domains: []string{"a.com"}, Type: "docker"}}}, "不支持的 type"},
		{"site type 不可变", Manifest{Sites: []ManifestSite{{Domains: []string{"example.com"}, Type: "static"}}}, "类型为 proxy"},
		{"manual 创建缺证书", Manifest{Sites: []ManifestSite{{Domains: []string{"m.com"}, Type: "proxy", Upstream: "127.0.0.1:80", HTTPSMode: "manual"}}}, "manual"},
		{"binary 缺 command", Manifest{Sites: []ManifestSite{{Domains: []string{"b.com"}, Type: "binary", Port: 9000}}}, "binary"},
		{"proxy 缺 upstream", Manifest{Sites: []ManifestSite{{Domains: []string{"p.com"}, Type: "proxy"}}}, "upstream"},
		{"env 键不合法", Manifest{Apps: []ManifestApp{{Name: "e", Type: "local", Command: "x", Workdir: workdir, Env: map[string]string{"1BAD": "v"}}}}, "env 键名"},
		{"port 越界", Manifest{Apps: []ManifestApp{{Name: "e", Type: "local", Command: "x", Workdir: workdir, Port: 70000}}}, "port"},
	}
	for _, tc := range cases {
		_, err := svc.Apply(viewer, ApplyRequest{Manifest: tc.manifest, DryRun: true})
		if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("%s: 期望含 %q 的错误,实际 %v", tc.name, tc.wantSub, err)
		}
	}
}

// TestDeployValidation deploy 参数校验同步 400,不建任务。
func TestDeployValidation(t *testing.T) {
	svc, viewer, home := newTestApplyService(t)
	srcDir := filepath.Join(home, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binFile := filepath.Join(home, "mybin")
	if err := os.WriteFile(binFile, []byte("#!/bin/sh\nsleep 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	valid := DeployRequest{
		Name: "svc", Source: DeploySource{Kind: "dir", Path: "src"},
		Runtime: "binary", Domain: "svc.example.com", Port: 18081, Command: "sleep 30",
	}
	if _, err := svc.validateDeploy(viewer, valid); err != nil {
		t.Fatalf("合法参数应通过校验: %v", err)
	}
	mutate := func(fn func(*DeployRequest)) DeployRequest {
		req := valid
		fn(&req)
		return req
	}
	cases := []struct {
		name    string
		req     DeployRequest
		wantSub string
	}{
		{"name 不合法", mutate(func(r *DeployRequest) { r.Name = "../evil" }), "name"},
		{"runtime 不支持", mutate(func(r *DeployRequest) { r.Runtime = "rust" }), "runtime"},
		{"domain 不合法", mutate(func(r *DeployRequest) { r.Domain = "not a domain" }), "domain"},
		{"manual 不支持", mutate(func(r *DeployRequest) { r.HTTPSMode = "manual" }), "manual"},
		{"缺 port", mutate(func(r *DeployRequest) { r.Port = 0 }), "port"},
		{"git 缺 url", mutate(func(r *DeployRequest) { r.Source = DeploySource{Kind: "git"} }), "url"},
		{"git url 注入", mutate(func(r *DeployRequest) { r.Source = DeploySource{Kind: "git", URL: "ext::sh -c id"} }), "url"},
		{"git ref 注入", mutate(func(r *DeployRequest) {
			r.Source = DeploySource{Kind: "git", URL: "https://example.com/a.git", Ref: "--upload-pack=touch"}
		}), "ref"},
		{"dir 路径穿越", mutate(func(r *DeployRequest) { r.Source.Path = "../../etc" }), "家目录"},
		{"dir 不存在", mutate(func(r *DeployRequest) { r.Source.Path = "no-such-dir" }), "目录不存在"},
		{"binary 不可执行", mutate(func(r *DeployRequest) { r.Source = DeploySource{Kind: "binary", Path: "mybin"} }), "不可执行"},
		{"binary 来源 runtime 不符", mutate(func(r *DeployRequest) {
			r.Source = DeploySource{Kind: "binary", Path: "mybin"}
			r.Runtime = "go"
		}), "runtime=binary"},
		{"workdir 穿越", mutate(func(r *DeployRequest) { r.Workdir = "/etc" }), "家目录"},
		{"env 键不合法", mutate(func(r *DeployRequest) { r.Env = map[string]string{"A B": "v"} }), "env"},
	}
	for _, tc := range cases {
		if _, err := svc.Deploy(viewer, tc.req); err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("%s: 期望含 %q 的错误,实际 %v", tc.name, tc.wantSub, err)
		}
	}
	var taskCount int64
	svc.Apps.DB.Model(&model.Task{}).Count(&taskCount)
	if taskCount != 0 {
		t.Fatalf("校验失败不应建任务,实际 %d", taskCount)
	}
}

// waitTask 等任务终态,失败时带日志报错。
func waitTask(t *testing.T, svc *ApplyService, taskID uint) *model.Task {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		task, err := svc.Tasks.Get(taskID)
		if err != nil {
			t.Fatal(err)
		}
		switch task.Status {
		case model.TaskStatusSuccess:
			return task
		case model.TaskStatusFailed, model.TaskStatusCanceled:
			logBytes, _ := os.ReadFile(svc.Tasks.LogPath(taskID))
			t.Fatalf("任务 %d %s: %s\n日志:\n%s", taskID, task.Status, task.Error, logBytes)
		}
		if time.Now().After(deadline) {
			t.Fatalf("任务 %d 超时未完成,状态 %s", taskID, task.Status)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestDeployDirBinaryAndStatic dir 来源 binary 运行时端到端 + static 站点 + 审计。
func TestDeployDirBinaryAndStatic(t *testing.T) {
	svc, viewer, home := newTestApplyService(t)
	srcDir := filepath.Join(home, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	task, err := svc.Deploy(viewer, DeployRequest{
		Name: "svc", Source: DeploySource{Kind: "dir", Path: "src"},
		Runtime: "binary", Domain: "svc.example.com", Port: 18081,
		Command: "sleep 30", Env: map[string]string{"MODE": "prod"},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, svc, task.ID)
	apps, _ := svc.ownApps(viewer)
	sites, _ := svc.ownSites(viewer)
	if len(apps) != 1 || apps[0].Name != "svc" || apps[0].Status != model.AppStatusRunning {
		t.Fatalf("部署后应用不符: %+v", apps)
	}
	if envListToMap(apps[0].Env)["PORT"] != "18081" {
		t.Fatalf("PORT 应注入: %+v", apps[0].Env)
	}
	if len(sites) != 1 || sites[0].Upstream != "127.0.0.1:18081" || sites[0].UpstreamAppID == nil || *sites[0].UpstreamAppID != apps[0].ID {
		t.Fatalf("部署后站点不符: %+v", sites)
	}
	defer func() { _, _, _ = svc.Apps.Operate(viewer, &apps[0], "stop") }()
	var audits []model.AuditLog
	svc.Apps.DB.Where("action = ?", "deploy").Find(&audits)
	if len(audits) != 1 || audits[0].TargetName != "svc" {
		t.Fatalf("deploy 审计不符: %+v", audits)
	}

	// static:不建应用,根目录为来源目录
	staticDir := filepath.Join(home, "webroot")
	if err := os.MkdirAll(staticDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	task, err = svc.Deploy(viewer, DeployRequest{
		Name: "web", Source: DeploySource{Kind: "dir", Path: "webroot"},
		Runtime: "static", Domain: "web.example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, svc, task.ID)
	sites, _ = svc.ownSites(viewer)
	found := false
	for _, s := range sites {
		if len(s.Domains) > 0 && s.Domains[0] == "web.example.com" {
			found = true
			if s.Type != "static" || s.Root != staticDir {
				t.Fatalf("static 站点不符: %+v", s)
			}
		}
	}
	if !found {
		t.Fatalf("static 站点未创建: %+v", sites)
	}
}

// TestDeployGitCloneAndPull git 来源克隆到 ~/apps/<name>,再次部署走 pull 并重启应用。
func TestDeployGitCloneAndPull(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("无 git")
	}
	svc, viewer, home := newTestApplyService(t)
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v 失败: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "run.sh"), []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-qm", "init")

	req := DeployRequest{
		Name: "gitsvc", Source: DeploySource{Kind: "git", URL: repo},
		Runtime: "binary", Domain: "git.example.com", Port: 18082, Command: "./run.sh",
	}
	task, err := svc.Deploy(viewer, req)
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, svc, task.ID)
	cloneDest := filepath.Join(home, "apps", "gitsvc")
	if _, err := os.Stat(filepath.Join(cloneDest, "run.sh")); err != nil {
		t.Fatalf("应克隆到 ~/apps/gitsvc: %v", err)
	}
	apps, _ := svc.ownApps(viewer)
	if len(apps) != 1 || apps[0].Workdir != cloneDest || apps[0].Status != model.AppStatusRunning {
		t.Fatalf("git 部署应用不符: %+v", apps)
	}
	defer func() { _, _, _ = svc.Apps.Operate(viewer, &apps[0], "stop") }()

	// 再次部署:已存在仓库走 fetch+pull,应用重启,站点更新
	task, err = svc.Deploy(viewer, req)
	if err != nil {
		t.Fatal(err)
	}
	waitTask(t, svc, task.ID)
	logBytes, _ := os.ReadFile(svc.Tasks.LogPath(task.ID))
	if !strings.Contains(string(logBytes), "拉取更新") {
		t.Fatalf("二次部署应走拉取更新,日志:\n%s", logBytes)
	}
}
