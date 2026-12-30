package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// newTestSourceService 构造共享同一 DB 的目录服务与应用源服务(builtin seed 就绪)。
func newTestSourceService(t *testing.T) (*StoreSourceService, *StoreService, *TaskManager) {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	cfg := &config.Config{DataDir: filepath.Join(dir, "data")}
	tm := newTaskManager(db, dir)
	apps := &AppService{
		DB:     db,
		Cfg:    cfg,
		Tasks:  tm,
		Docker: newDockerService(),
		Local:  newLocalManager(db, cfg.DataDir),
	}
	return NewStoreSourceService(db, tm, cfg), NewStoreService(db, apps, cfg), tm
}

func TestStoreSourceAdminCreate(t *testing.T) {
	svc, _, _ := newTestSourceService(t)

	// 默认分支 main
	src, err := svc.AdminCreate("官方源", "https://github.com/1Panel-dev/appstore.git", "")
	if err != nil {
		t.Fatal(err)
	}
	if src.Branch != "main" || src.Status != "" || src.Message != "" || src.Name != "官方源" {
		t.Fatalf("创建结果不符(未同步过 status/message 应为空): %+v", src)
	}
	if src.Imported != 0 || src.Skipped != 0 || src.LastSyncAt != nil {
		t.Fatalf("新建源不应有同步统计: %+v", src)
	}

	// 校验失败 → 400
	cases := []struct {
		name, appName, gitURL, branch string
	}{
		{"名称为空", "", "https://x.git", ""},
		{"名称空白", "  ", "https://x.git", ""},
		{"非 http(s) 地址", "名", "git@github.com:1Panel-dev/appstore.git", ""},
		{"ftp 地址", "名", "ftp://x.git", ""},
		{"地址为空", "名", "", ""},
		{"非法分支", "名", "https://x.git", "--upload-pack=evil"},
		{"非法分支2", "名", "https://x.git", "main;rm -rf /"},
	}
	for _, tc := range cases {
		if _, err := svc.AdminCreate(tc.appName, tc.gitURL, tc.branch); err == nil || storeErrCode(t, err) != 400 {
			t.Fatalf("%s 应返回 400,实际: %v", tc.name, err)
		}
	}

	// 列表与删除
	rows, err := svc.AdminList()
	if err != nil || len(rows) != 1 {
		t.Fatalf("列表应 1 条: %v %v", rows, err)
	}
	if err := svc.AdminDelete(999); err == nil || storeErrCode(t, err) != 404 {
		t.Fatalf("删除不存在源应 404,实际: %v", err)
	}
	if err := svc.AdminDelete(rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if rows, _ := svc.AdminList(); len(rows) != 0 {
		t.Fatalf("删除后列表应为空: %v", rows)
	}
}

// TestStoreSourceApplyImport 导入落库:新建/替换/builtin 冲突跳过/过期清理(有无实例两态)。
func TestStoreSourceApplyImport(t *testing.T) {
	svc, store, _ := newTestSourceService(t)
	log := &TaskLogger{}

	repo := storeImportFixture(t)
	apps, skips := StoreImportRepo(repo)
	if len(apps) != 3 {
		t.Fatalf("fixture 应产出 3 个可导入应用: %d", len(apps))
	}

	// 伪装一个 builtin 冲突:导入 wordpress 前把 gitea 改名不成,直接构造冲突 appKey
	apps = append(apps, StoreImportApp{App: model.StoreApp{AppKey: "gitea", Name: "Gitea 导入", Source: model.StoreSourceImport}})

	imported, allSkips, err := svc.applyImport(apps, skips, log)
	if err != nil {
		t.Fatal(err)
	}
	if imported != 3 {
		t.Fatalf("应导入 3 个(gitea 冲突跳过),实际 %d", imported)
	}
	found := false
	for _, s := range allSkips {
		if s.AppKey == "gitea" {
			found = true
			if !strings.Contains(s.Reason, "builtin") {
				t.Fatalf("冲突原因应提到 builtin: %+v", s)
			}
		}
	}
	if !found {
		t.Fatalf("gitea 冲突应记录跳过: %+v", allSkips)
	}

	// 落库断言:wordpress 含版本与 logo 资产文件
	def, err := store.Get("wordpress")
	if err != nil {
		t.Fatal(err)
	}
	if def.Source != model.StoreSourceImport || len(def.Versions) != 1 {
		t.Fatalf("导入条目不符: %+v", def)
	}
	if _, err := os.Stat(filepath.Join(svc.Cfg.DataDir, "store", "assets", "wordpress.png")); err != nil {
		t.Fatalf("logo 应复制到资产目录: %v", err)
	}

	// 再次导入(整体替换):wordpress 去掉版本 → 版本子表应被清空重插为 0 行
	for i := range apps {
		if apps[i].App.AppKey == "wordpress" {
			apps[i].App.Versions = nil
		}
	}
	imported, _, err = svc.applyImport(apps[:3], nil, log)
	if err != nil || imported != 3 {
		t.Fatalf("二次导入失败: %v", imported)
	}
	def, _ = store.Get("wordpress")
	if len(def.Versions) != 0 {
		t.Fatalf("整体替换后版本应清空: %+v", def.Versions)
	}
	var verRows int64
	svc.DB.Model(&model.StoreAppVersion{}).Where("store_app_id IN (?)",
		svc.DB.Model(&model.StoreApp{}).Select("id").Where("app_key = ?", "wordpress")).Count(&verRows)
	if verRows != 0 {
		t.Fatalf("wordpress 旧版本行应删除: %d", verRows)
	}

	// 过期清理:塞一个不在本次结果中的 import 条目(带/不带已安装实例)
	ghost := model.StoreApp{AppKey: "ghost-app", Name: "Ghost", Source: model.StoreSourceImport}
	if err := svc.DB.Create(&ghost).Error; err != nil {
		t.Fatal(err)
	}
	keep := model.StoreApp{AppKey: "keep-app", Name: "Keep", Source: model.StoreSourceImport}
	if err := svc.DB.Create(&keep).Error; err != nil {
		t.Fatal(err)
	}
	installed := model.App{Name: "keep-1", Mode: model.AppModeDocker, Status: model.AppStatusStopped, StoreKey: "keep-app@1.0"}
	if err := svc.DB.Create(&installed).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.applyImport(apps[:3], nil, log); err != nil {
		t.Fatal(err)
	}
	var ghostRow, keepRow model.StoreApp
	if err := svc.DB.Where("app_key = ?", "ghost-app").First(&ghostRow).Error; err == nil {
		t.Fatal("无实例的过期 import 条目应被清理")
	}
	if err := svc.DB.Where("app_key = ?", "keep-app").First(&keepRow).Error; err != nil {
		t.Fatal("有实例的过期 import 条目应保留")
	}
	// builtin 条目不受清理影响
	var giteaCount int64
	svc.DB.Model(&model.StoreApp{}).Where("app_key = ? AND source = ?", "gitea", model.StoreSourceBuiltin).Count(&giteaCount)
	if giteaCount != 1 {
		t.Fatalf("builtin gitea 应保留: %d", giteaCount)
	}
}

// TestStoreSourceConflictBackfill builtin/manual 冲突时空列回填:现有 logo/github/document
// 为空 → 用仓库值回填(logo 照常复制资产文件);website 管理员已填 → 保留原值;
// Source 与 versions 不变;仍计为跳过(不入 imported),回填行为记任务日志。
func TestStoreSourceConflictBackfill(t *testing.T) {
	svc, store, _ := newTestSourceService(t)

	// seed 后 builtin gitea 元数据齐全,模拟旧部署:logo/github/document 清空,website 管理员改过
	if err := svc.DB.Model(&model.StoreApp{}).Where("app_key = ?", "gitea").Updates(map[string]any{
		"logo": "", "website": "https://admin.example.com/gitea", "github": "", "document": "",
	}).Error; err != nil {
		t.Fatal(err)
	}
	var verBefore int64
	if err := svc.DB.Model(&model.StoreAppVersion{}).Where("store_app_id IN (?)",
		svc.DB.Model(&model.StoreApp{}).Select("id").Where("app_key = ?", "gitea")).Count(&verBefore).Error; err != nil {
		t.Fatal(err)
	}

	logoSrc := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(logoSrc, []byte("1PANEL-PNG"), 0o644); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(t.TempDir(), "task.log")
	lf, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	log := &TaskLogger{f: lf}

	apps := []StoreImportApp{{App: model.StoreApp{
		AppKey: "gitea", Name: "Gitea 1Panel", Source: model.StoreSourceImport,
		Logo:     "/api/v1/store/assets/gitea.png",
		Website:  "https://gitea.io",
		Github:   "https://github.com/go-gitea/gitea",
		Document: "https://docs.gitea.com",
	}, LogoSrc: logoSrc}}
	imported, skips, err := svc.applyImport(apps, nil, log)
	lf.Close()
	if err != nil {
		t.Fatal(err)
	}
	if imported != 0 {
		t.Fatalf("冲突条目应计为跳过不入 imported: %d", imported)
	}
	if len(skips) != 1 || skips[0].AppKey != "gitea" || !strings.Contains(skips[0].Reason, "builtin") {
		t.Fatalf("冲突应记录跳过: %+v", skips)
	}

	def, err := store.Get("gitea")
	if err != nil {
		t.Fatal(err)
	}
	if def.Source != model.StoreSourceBuiltin {
		t.Fatalf("回填不应改变 Source: %+v", def)
	}
	if def.Logo != "/api/v1/store/assets/gitea.png" {
		t.Fatalf("空 logo 应回填为资产地址: %q", def.Logo)
	}
	if raw, err := os.ReadFile(filepath.Join(svc.Cfg.DataDir, "store", "assets", "gitea.png")); err != nil || string(raw) != "1PANEL-PNG" {
		t.Fatalf("回填 logo 应复制资产文件: %v", err)
	}
	if def.Website != "https://admin.example.com/gitea" {
		t.Fatalf("管理员已填的 website 不应被覆盖: %q", def.Website)
	}
	if def.Github != "https://github.com/go-gitea/gitea" || def.Document != "https://docs.gitea.com" {
		t.Fatalf("空 github/document 应回填: %+v", def)
	}
	if len(def.Versions) == 0 || int64(len(def.Versions)) != verBefore {
		t.Fatalf("回填不应改动 versions: %+v", def.Versions)
	}

	logText, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logText), "回填内置应用 gitea") {
		t.Fatalf("任务日志应记录回填行为: %s", logText)
	}
}

// TestStoreSourceSyncConflict 已有同源 running 任务 → 409。
func TestStoreSourceSyncConflict(t *testing.T) {
	svc, _, _ := newTestSourceService(t)
	src, err := svc.AdminCreate("源", "https://example.com/repo.git", "")
	if err != nil {
		t.Fatal(err)
	}
	running := model.Task{Type: model.TaskTypeStoreSync, Status: model.TaskStatusRunning,
		TargetType: "store", TargetID: &src.ID}
	if err := svc.DB.Create(&running).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminSync(nil, src.ID); err == nil || storeErrCode(t, err) != 409 {
		t.Fatalf("同步中的源应返回 409,实际: %v", err)
	}
	// 已结束的同源任务不阻塞
	finished := model.Task{Type: model.TaskTypeStoreSync, Status: model.TaskStatusSuccess,
		TargetType: "store", TargetID: &src.ID}
	if err := svc.DB.Create(&finished).Error; err != nil {
		t.Fatal(err)
	}
	svc.DB.Delete(&model.Task{}, running.ID)
	task, err := svc.AdminSync(nil, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitTaskStatus(t, svc.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	// 不存在的源 → 404
	if _, err := svc.AdminSync(nil, 999); err == nil || storeErrCode(t, err) != 404 {
		t.Fatalf("同步不存在源应 404,实际: %v", err)
	}
}

// TestStoreSourceRecoverInterrupted 启动恢复:status=syncing 的源回正为 error,
// ok/error 状态的源不受影响;重复执行幂等。
func TestStoreSourceRecoverInterrupted(t *testing.T) {
	svc, _, _ := newTestSourceService(t)
	interrupted, err := svc.AdminCreate("中断源", "https://example.com/a.git", "")
	if err != nil {
		t.Fatal(err)
	}
	done, err := svc.AdminCreate("正常源", "https://example.com/b.git", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&model.StoreSource{}).Where("id = ?", interrupted.ID).
		Update("status", model.StoreSourceStatusSyncing).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&model.StoreSource{}).Where("id = ?", done.ID).
		Update("status", model.StoreSourceStatusOK).Error; err != nil {
		t.Fatal(err)
	}

	svc.RecoverInterrupted()

	var rowInt, rowOK model.StoreSource
	if err := svc.DB.First(&rowInt, interrupted.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.First(&rowOK, done.ID).Error; err != nil {
		t.Fatal(err)
	}
	if rowInt.Status != model.StoreSourceStatusError || rowInt.Message == "" {
		t.Fatalf("中断源应回正为 error 且带 message: %+v", rowInt)
	}
	if rowOK.Status != model.StoreSourceStatusOK {
		t.Fatalf("ok 状态的源不应被改动: %+v", rowOK)
	}
}

// TestStoreSourceSyncGitFailure git 失败(不可达地址或 git 未安装)→ 源 status=error,
// message 携带输出;任务 failed。无条件执行(两种环境都必然失败)。
func TestStoreSourceSyncGitFailure(t *testing.T) {
	svc, _, _ := newTestSourceService(t)
	src, err := svc.AdminCreate("坏源", "http://127.0.0.1:1/nonexistent.git", "")
	if err != nil {
		t.Fatal(err)
	}
	task, err := svc.AdminSync(nil, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitTaskStatus(t, svc.Tasks, task.ID, model.TaskStatusFailed)

	var row model.StoreSource
	if err := svc.DB.First(&row, src.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.StoreSourceStatusError || row.Message == "" {
		t.Fatalf("源应为 error 且带 message: %+v", row)
	}
	if row.LastSyncAt == nil {
		t.Fatal("失败也应回写 lastSyncAt")
	}
}

// TestStoreSourceSyncLocalRepo 完整同步链路(本地 git 仓库,两次同步覆盖 clone 与
// fetch+reset 路径);机器无 git 时跳过。
func TestStoreSourceSyncLocalRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("本机无 git,跳过 git 同步链路测试")
	}
	svc, store, _ := newTestSourceService(t)

	// 本地裸仓库:apps/demo 单服务应用
	work := t.TempDir()
	demo := filepath.Join(work, "seed", "apps", "demo", "1.0")
	if err := os.MkdirAll(demo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "seed", "apps", "demo", "data.yml"),
		[]byte("name: Demo\ntype: tool\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(demo, "docker-compose.yml"),
		[]byte("services:\n  demo:\n    image: demo:1\n    ports:\n      - 18000:8000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-C", work}, args...)
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v 失败: %v: %s", args, err, out)
		}
	}
	git("init", "-b", "main", "seed")
	git("-C", filepath.Join(work, "seed"), "add", ".")
	git("-C", filepath.Join(work, "seed"), "commit", "-m", "init")
	git("clone", "--bare", filepath.Join(work, "seed"), filepath.Join(work, "origin.git"))

	// 本地 file:// 地址不经 AdminCreate(API 契约仅允许 http(s)),直接落库测同步链路
	src := &model.StoreSource{Name: "本地源", GitURL: "file://" + filepath.Join(work, "origin.git"), Branch: "main"}
	if err := svc.DB.Create(src).Error; err != nil {
		t.Fatal(err)
	}
	task, err := svc.AdminSync(nil, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitTaskStatus(t, svc.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)

	var row model.StoreSource
	if err := svc.DB.First(&row, src.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.StoreSourceStatusOK || row.Imported != 1 || row.Skipped != 0 || row.LastSyncAt == nil {
		t.Fatalf("同步结果不符: %+v", row)
	}
	def, err := store.Get("demo")
	if err != nil {
		t.Fatal(err)
	}
	if def.Source != model.StoreSourceImport || def.Versions["1.0"].Image != "demo:1" {
		t.Fatalf("导入条目不符: %+v", def)
	}

	// 二次同步:仓库已存在,走 fetch + reset 路径(幂等)
	task2, err := svc.AdminSync(nil, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitTaskStatus(t, svc.Tasks, task2.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if err := svc.DB.First(&row, src.ID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != model.StoreSourceStatusOK || row.Imported != 1 {
		t.Fatalf("二次同步结果不符: %+v", row)
	}
	// 删除源:已导入条目保留
	if err := svc.AdminDelete(src.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get("demo"); err != nil {
		t.Fatalf("删除源后已导入条目应保留: %v", err)
	}
}

// TestStoreGitCandidates GitHub 源生成镜像候选链(镜像在前直连最后),非 GitHub 只直连。
func TestStoreGitCandidates(t *testing.T) {
	got := storeGitCandidates("https://github.com/1Panel-dev/appstore.git")
	if len(got) != len(githubMirrorPrefixes)+1 {
		t.Fatalf("候选数不符: %v", got)
	}
	if got[0] != "https://gh-proxy.com/https://github.com/1Panel-dev/appstore.git" {
		t.Fatalf("首选应为 gh-proxy 镜像: %s", got[0])
	}
	if got[len(got)-1] != "https://github.com/1Panel-dev/appstore.git" {
		t.Fatalf("最后应为直连: %s", got[len(got)-1])
	}
	for _, u := range []string{
		"https://gitee.com/foo/bar.git",
		"https://gh-proxy.com/https://github.com/1Panel-dev/appstore.git",
		"not a url",
	} {
		if c := storeGitCandidates(u); len(c) != 1 || c[0] != u {
			t.Fatalf("%s 应只直连: %v", u, c)
		}
	}
	// 可读错误:连接超时不只甩 exit status
	buf := &syncOutputBuffer{}
	buf.Write([]byte("fatal: unable to access 'https://github.com/x.git/': Failed to connect to github.com port 443 after 130631 ms: Couldn't connect to server"))
	msg := storeGitReadableError("克隆", 5, buf).Error()
	for _, want := range []string{"连接仓库超时", "已自动尝试 5 个地址", "重试同步"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("错误信息应含 %q: %s", want, msg)
		}
	}
}
