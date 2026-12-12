package service

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

func newTestStoreService(t *testing.T) *StoreService {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	cfg := &config.Config{DataDir: filepath.Join(dir, "data")}
	apps := &AppService{
		DB:     db,
		Cfg:    cfg,
		Tasks:  newTaskManager(db, dir),
		Docker: newDockerService(),
		Local:  newLocalManager(db, cfg.DataDir),
	}
	return NewStoreService(db, apps, cfg)
}

func storeCatalogByID(t *testing.T, cat *StoreCatalog, id string) *StoreAppDef {
	t.Helper()
	for i := range cat.Apps {
		if cat.Apps[i].ID == id {
			return &cat.Apps[i]
		}
	}
	t.Fatalf("目录中不存在应用: %s", id)
	return nil
}

func storeErrCode(t *testing.T, err error) int {
	t.Helper()
	var he *HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("期望 HTTPError,实际: %v", err)
	}
	return he.Code
}

// TestStoreCatalogMetadata 19 个内置应用的真实元数据(logo/website/github/document/minConfig)
// 均非空,website/github/document 为 http(s) 地址,minConfig ≤191 字符。
func TestStoreCatalogMetadata(t *testing.T) {
	cat, err := storeLoadCatalog()
	if err != nil {
		t.Fatalf("加载 catalog.json 失败: %v", err)
	}
	if len(cat.Apps) != 19 {
		t.Fatalf("内置目录应恰好 19 个应用: %d", len(cat.Apps))
	}
	for i := range cat.Apps {
		def := &cat.Apps[i]
		if def.Logo == "" || def.Website == "" || def.Github == "" || def.Document == "" || def.MinConfig == "" {
			t.Errorf("%s: 元数据不完整(logo=%q website=%q github=%q document=%q minConfig=%q)",
				def.ID, def.Logo, def.Website, def.Github, def.Document, def.MinConfig)
		}
		for name, link := range map[string]string{
			"website":  def.Website,
			"github":   def.Github,
			"document": def.Document,
		} {
			if link != "" && !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
				t.Errorf("%s: %s 非 http(s) 地址: %q", def.ID, name, link)
			}
		}
		if got := len([]rune(def.MinConfig)); got > 191 {
			t.Errorf("%s: minConfig 超 191 字符: %d", def.ID, got)
		}
	}
}

func TestStoreCatalogEmbedded(t *testing.T) {
	cat, err := storeLoadCatalog()
	if err != nil {
		t.Fatalf("加载 catalog.json 失败: %v", err)
	}
	if len(cat.Apps) < 19 {
		t.Fatalf("目录条目不足 19 个: %d", len(cat.Apps))
	}

	categories := map[string]bool{
		"数据库": true, "开发工具": true, "运维监控": true,
		"文件共享": true, "安全": true, "效率": true,
	}
	seen := map[string]bool{}
	for i := range cat.Apps {
		def := &cat.Apps[i]
		if def.ID == "" || def.Name == "" || def.Category == "" || def.Description == "" {
			t.Errorf("%s: 基础字段不完整", def.ID)
		}
		if seen[def.ID] {
			t.Errorf("目录 id 重复: %s", def.ID)
		}
		seen[def.ID] = true
		if !categories[def.Category] {
			t.Errorf("%s: 非法分类 %s", def.ID, def.Category)
		}
		if len(def.Versions) == 0 {
			t.Errorf("%s: 缺少版本", def.ID)
		}
		for v, ver := range def.Versions {
			if ver.Image == "" {
				t.Errorf("%s@%s: 缺少镜像", def.ID, v)
			}
			for _, e := range ver.Env {
				if e.Name == "" || e.Label == "" {
					t.Errorf("%s@%s: env 定义不完整 %#v", def.ID, v, e)
				}
			}
		}
	}

	// 抽查关键条目
	gitea := storeCatalogByID(t, cat, "gitea")
	g1, ok := gitea.Versions["1"]
	if !ok {
		t.Fatal("gitea 缺少 1 版本")
	}
	if g1.Image != "gitea/gitea:1" || len(g1.Ports) != 2 || g1.Ports[0].Host != 3080 {
		t.Errorf("gitea@1 模板不符合预期: %+v", g1)
	}

	minio := storeCatalogByID(t, cat, "minio").Versions["latest"]
	if !strings.Contains(minio.Command, "server /data") {
		t.Errorf("minio 缺少启动 command: %q", minio.Command)
	}
	if len(minio.Ports) != 2 {
		t.Errorf("minio 应有 9000+9001 两个端口: %+v", minio.Ports)
	}
	if len(minio.Env) != 2 || !minio.Env[1].Required || !minio.Env[1].Generate {
		t.Errorf("minio env 模板不符合预期: %+v", minio.Env)
	}

	// 数据库类应用已迁移至系统软件商店(syscatalog.json),Docker 目录不应再包含
	for _, id := range []string{"mysql", "mariadb", "postgresql", "redis", "memcached", "mongodb"} {
		for i := range cat.Apps {
			if cat.Apps[i].ID == id {
				t.Errorf("数据库应用 %s 应已迁移至系统软件商店", id)
			}
		}
	}

	portainer := storeCatalogByID(t, cat, "portainer-ce").Versions["2.21.4"]
	foundData := false
	for _, v := range portainer.Volumes {
		if v.Container == "/data" {
			foundData = true
		}
	}
	if !foundData {
		t.Errorf("portainer-ce 缺少 /data 卷: %+v", portainer.Volumes)
	}
}

func TestStoreAssembleEnv(t *testing.T) {
	cat, err := storeLoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	minioDef := storeCatalogByID(t, cat, "minio")
	ver := minioDef.Versions["latest"]

	// required + generate:未提供 → 服务端生成 16 位随机密码(用户名同请求提供)
	spec, err := storeAssembleInstall(minioDef, ver, "minio-1", map[string]string{"MINIO_ROOT_USER": "admin"}, nil, "/data/litepanel")
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Env) != 2 || spec.Env[1].Name != "MINIO_ROOT_PASSWORD" {
		t.Fatalf("env 组装结果不符合预期: %+v", spec.Env)
	}
	if len(spec.Env[1].Value) != storePasswordLength {
		t.Errorf("随机密码长度应为 %d,实际 %d", storePasswordLength, len(spec.Env[1].Value))
	}

	// payload 覆盖同名
	spec, err = storeAssembleInstall(minioDef, ver, "minio-2", map[string]string{"MINIO_ROOT_USER": "admin", "MINIO_ROOT_PASSWORD": "secret"}, nil, "/data/litepanel")
	if err != nil {
		t.Fatal(err)
	}
	if spec.Env[1].Value != "secret" {
		t.Errorf("payload env 未覆盖模板: %+v", spec.Env)
	}

	// required 无 generate:缺失 → 400 且提示变量名
	rabbit := storeCatalogByID(t, cat, "rabbitmq")
	_, err = storeAssembleInstall(rabbit, rabbit.Versions["3-management"], "mq-1", map[string]string{"RABBITMQ_DEFAULT_PASS": "p"}, nil, "/data/litepanel")
	if err == nil || storeErrCode(t, err) != 400 || !strings.Contains(err.Error(), "RABBITMQ_DEFAULT_USER") {
		t.Fatalf("缺少必填用户名应返回 400 并指明变量名,实际: %v", err)
	}

	// 模板外 env 拒绝
	gitea := storeCatalogByID(t, cat, "gitea")
	_, err = storeAssembleInstall(gitea, gitea.Versions["1"], "gitea-x", map[string]string{"EVIL": "1"}, nil, "/data/litepanel")
	if err == nil || storeErrCode(t, err) != 400 || !strings.Contains(err.Error(), "EVIL") {
		t.Fatalf("模板外 env 应返回 400,实际: %v", err)
	}

	// default 固定值:未提供时取 default
	pma := storeCatalogByID(t, cat, "phpmyadmin")
	spec, err = storeAssembleInstall(pma, pma.Versions["5"], "pma-1", nil, nil, "/data/litepanel")
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Env) != 1 || spec.Env[0].Name != "PMA_ARBITRARY" || spec.Env[0].Value != "1" {
		t.Errorf("PMA_ARBITRARY 应取 default=1: %+v", spec.Env)
	}

	// 名称为空 → 400
	if _, err = storeAssembleInstall(gitea, gitea.Versions["1"], "  ", nil, nil, "/data/litepanel"); err == nil || storeErrCode(t, err) != 400 {
		t.Fatalf("空名称应返回 400,实际: %v", err)
	}
}

func TestStoreAssemblePorts(t *testing.T) {
	cat, err := storeLoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	gitea := storeCatalogByID(t, cat, "gitea")
	ver := gitea.Versions["1"]

	// payload 为空 → 使用模板端口
	spec, err := storeAssembleInstall(gitea, ver, "gitea-1", nil, nil, "/data")
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Ports) != 2 || spec.Ports[0].Host != 3080 {
		t.Fatalf("空 payload 应使用模板端口: %+v", spec.Ports)
	}

	// payload 非空 → 整体替换
	spec, err = storeAssembleInstall(gitea, ver, "gitea-2", nil, []model.PortMapping{
		{Host: 13000, Container: 3000, Protocol: ""},
	}, "/data")
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Ports) != 1 || spec.Ports[0].Host != 13000 || spec.Ports[0].Protocol != "tcp" {
		t.Fatalf("payload 端口应整体替换且空协议归一化为 tcp: %+v", spec.Ports)
	}

	// 端口范围与协议校验
	bad := []model.PortMapping{
		{Host: 0, Container: 3000, Protocol: "tcp"},
		{Host: 70000, Container: 3000, Protocol: "tcp"},
		{Host: 3000, Container: 0, Protocol: "tcp"},
		{Host: 3000, Container: 3000, Protocol: "sctp"},
	}
	for _, p := range bad {
		if _, err = storeAssembleInstall(gitea, ver, "gitea-x", nil, []model.PortMapping{p}, "/data"); err == nil || storeErrCode(t, err) != 400 {
			t.Errorf("非法端口 %+v 应返回 400,实际: %v", p, err)
		}
	}
}

func TestStoreAssembleVolumes(t *testing.T) {
	cat, err := storeLoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	gitea := storeCatalogByID(t, cat, "gitea")
	dataDir := "/opt/litepanel"
	spec, err := storeAssembleInstall(gitea, gitea.Versions["1"], "gitea-1", nil, nil, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Volumes) != 1 {
		t.Fatalf("卷组装结果不符合预期: %+v", spec.Volumes)
	}
	want := dataDir + "/apps/data/gitea"
	if spec.Volumes[0].Host != want {
		t.Errorf("{{dataDir}} 未替换: 期望 %s,实际 %s", want, spec.Volumes[0].Host)
	}
	if strings.Contains(spec.Volumes[0].Host, storeDataDirToken) {
		t.Errorf("卷宿主路径仍含占位符: %+v", spec.Volumes)
	}
	if spec.Volumes[0].Container != "/data" {
		t.Errorf("容器路径不应被改写: %+v", spec.Volumes[0])
	}

	// 固定系统路径(docker.sock)不做占位符替换
	dozzle := storeCatalogByID(t, cat, "dozzle")
	spec, err = storeAssembleInstall(dozzle, dozzle.Versions["latest"], "dozzle-1", nil, nil, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Volumes[0].Host != "/var/run/docker.sock" {
		t.Errorf("固定宿主路径不应被改写: %+v", spec.Volumes[0])
	}

	// 组装出的 spec 关键字段
	if spec.Mode != model.AppModeDocker || !spec.AutoStart || spec.Image != "amir20/dozzle:latest" {
		t.Errorf("spec 基础字段不符合预期: mode=%s autoStart=%v image=%s", spec.Mode, spec.AutoStart, spec.Image)
	}
	if spec.Description != dozzle.Description {
		t.Errorf("description 应取目录描述: %q", spec.Description)
	}
}

func TestStoreGet(t *testing.T) {
	svc := newTestStoreService(t)
	def, err := svc.Get("gitea")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := def.Versions["1"]; !ok {
		t.Error("gitea 详情应包含 1 版本模板")
	}
	if _, err = svc.Get("not-exist"); err == nil || storeErrCode(t, err) != 404 {
		t.Fatalf("不存在的应用应返回 404,实际: %v", err)
	}
}

func TestStoreListInstalled(t *testing.T) {
	svc := newTestStoreService(t)

	seed := []model.App{
		{Name: "git-1", Mode: model.AppModeDocker, Status: model.AppStatusRunning, StoreKey: "gitea@1"},
		{Name: "git-2", Mode: model.AppModeDocker, Status: model.AppStatusStopped, StoreKey: "gitea@1"},
		{Name: "store-1", Mode: model.AppModeDocker, Status: model.AppStatusRunning, StoreKey: "minio@latest"},
		{Name: "manual-app", Mode: model.AppModeDocker, Status: model.AppStatusStopped, StoreKey: ""},
		{Name: "legacy", Mode: model.AppModeDocker, Status: model.AppStatusStopped, StoreKey: "orphan@1"},
	}
	for i := range seed {
		if err := svc.DB.Create(&seed[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	summaries, err := svc.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) < 19 {
		t.Fatalf("目录列表条目不足: %d", len(summaries))
	}
	byID := map[string]StoreAppSummary{}
	for _, s := range summaries {
		byID[s.ID] = s
		if s.Installed == nil {
			t.Errorf("%s: installed 应为空数组而非 null", s.ID)
		}
		if len(s.Versions) == 0 {
			t.Errorf("%s: versions 为空", s.ID)
		}
	}
	if got := byID["gitea"].Installed; len(got) != 2 {
		t.Errorf("gitea 应有 2 个已安装实例,实际: %+v", got)
	}
	if got := byID["minio"].Installed; len(got) != 1 || got[0].Version != "latest" || got[0].Name != "store-1" || got[0].AppID != seed[2].ID {
		t.Errorf("minio 已安装实例不符合预期: %+v", got)
	}
	if got := byID["nextcloud"].Installed; len(got) != 0 {
		t.Errorf("nextcloud 不应有已安装实例: %+v", got)
	}
}

func TestStoreInstallValidation(t *testing.T) {
	svc := newTestStoreService(t)

	// 目录中不存在 → 404
	_, _, err := svc.Install(StoreInstallInput{AppID: "not-exist", Version: "1", Name: "x"})
	if err == nil || storeErrCode(t, err) != 404 {
		t.Fatalf("未知 appId 应返回 404,实际: %v", err)
	}

	// 版本不存在 → 400
	_, _, err = svc.Install(StoreInstallInput{AppID: "gitea", Version: "0.9", Name: "x"})
	if err == nil || storeErrCode(t, err) != 400 {
		t.Fatalf("未知版本应返回 400,实际: %v", err)
	}

	// 缺少必填(无 generate)→ 400
	_, _, err = svc.Install(StoreInstallInput{AppID: "rabbitmq", Version: "3-management", Name: "x"})
	if err == nil || storeErrCode(t, err) != 400 {
		t.Fatalf("缺少必填 env 应返回 400,实际: %v", err)
	}

	// 模板外 env → 400
	_, _, err = svc.Install(StoreInstallInput{AppID: "gitea", Version: "1", Name: "x", Env: map[string]string{"EXTRA": "1"}})
	if err == nil || storeErrCode(t, err) != 400 {
		t.Fatalf("模板外 env 应返回 400,实际: %v", err)
	}

	// 非法端口 → 400
	_, _, err = svc.Install(StoreInstallInput{
		AppID: "gitea", Version: "1", Name: "x",
		Ports: []model.PortMapping{{Host: 99999, Container: 3000, Protocol: "tcp"}},
	})
	if err == nil || storeErrCode(t, err) != 400 {
		t.Fatalf("非法端口应返回 400,实际: %v", err)
	}

	// 合法输入:无 Docker 环境下应通过全部校验并到达 Create(返回 未安装 Docker)
	if svc.Apps.Docker.Info().Installed {
		t.Skip("本机存在 Docker,跳过无 Docker 分支断言")
	}
	_, _, err = svc.Install(StoreInstallInput{AppID: "gitea", Version: "1", Name: "gitea-test"})
	if err == nil || !errors.Is(err, ErrDockerNotInstalled) {
		t.Fatalf("合法输入应通过校验并到达 Create(无 Docker 时返回 ErrDockerNotInstalled),实际: %v", err)
	}
	// 校验失败不应产生应用记录
	var count int64
	svc.DB.Model(&model.App{}).Count(&count)
	if count != 0 {
		t.Errorf("校验失败不应创建应用记录,实际 %d 条", count)
	}
}

func TestStoreRandomPassword(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 32; i++ {
		password, err := storeRandomPassword(storePasswordLength)
		if err != nil {
			t.Fatal(err)
		}
		if len(password) != storePasswordLength {
			t.Fatalf("密码长度应为 %d: %q", storePasswordLength, password)
		}
		for _, ch := range password {
			if !strings.ContainsRune(storePasswordCharset, ch) {
				t.Fatalf("密码含非法字符: %q", password)
			}
		}
		seen[password] = true
	}
	if len(seen) < 30 {
		t.Errorf("随机性不足: 32 次生成仅 %d 个不同值", len(seen))
	}
}
