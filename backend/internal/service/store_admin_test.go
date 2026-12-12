package service

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// newTestStoreServiceOn 同一 DB 上重复构造 StoreService(seed 幂等测试用)。
func newTestStoreServiceOn(t *testing.T, db *gorm.DB, dir string) *StoreService {
	t.Helper()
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

func TestStoreSeedIdempotent(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })

	newTestStoreServiceOn(t, db, dir)
	var first int64
	if err := db.Model(&model.StoreApp{}).Count(&first).Error; err != nil {
		t.Fatal(err)
	}
	if first < 19 {
		t.Fatalf("首次 seed 后目录条目不足 19 个: %d", first)
	}

	// 管理员改过内置条目后再次构造(再 seed):不覆盖、不新增
	if err := db.Model(&model.StoreApp{}).Where("app_key = ?", "gitea").Update("name", "Gitea-定制版").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.StoreApp{}).Where("app_key = ?", "gitea").Update("description", "管理员改写").Error; err != nil {
		t.Fatal(err)
	}
	newTestStoreServiceOn(t, db, dir)

	var second int64
	if err := db.Model(&model.StoreApp{}).Count(&second).Error; err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("重复 seed 不应新增条目: 首次 %d,再次 %d", first, second)
	}
	var gitea model.StoreApp
	if err := db.Preload("Versions").Where("app_key = ?", "gitea").First(&gitea).Error; err != nil {
		t.Fatal(err)
	}
	if gitea.Name != "Gitea-定制版" || gitea.Description != "管理员改写" {
		t.Fatalf("seed 不应覆盖已存在条目: %+v", gitea)
	}
	if gitea.Source != model.StoreSourceBuiltin {
		t.Fatalf("seed 条目 source 应为 builtin: %s", gitea.Source)
	}
	if len(gitea.Versions) == 0 {
		t.Fatal("seed 条目应带版本定义")
	}

	// 全量 builtin 均已入库且 AppKey 唯一(uniqueIndex 兜底,重复插入会失败而非静默重复)
	dup := model.StoreApp{AppKey: "gitea", Name: "dup", Source: model.StoreSourceBuiltin}
	if err := db.Create(&dup).Error; err == nil {
		t.Fatal("AppKey 唯一索引未生效")
	}
}

func adminTestPayload() StoreAppPayload {
	return StoreAppPayload{
		Name:        "Uptime Flare",
		Category:    "运维监控",
		Description: "监控",
		Logo:        "/api/v1/store/assets/uptime-flare.png",
		Readme:      "说明文本",
		Versions: []StoreAppVersionPayload{{
			Version: "1.0",
			Image:   "example/uptime-flare:1.0",
			Ports:   []model.PortMapping{{Host: 13002, Container: 3002, Protocol: ""}},
			Env:     []model.StoreEnvDef{{Name: "TOKEN", Label: "令牌", Required: true, Generate: true}},
			Volumes: []model.VolumeMapping{{Host: "{{dataDir}}/apps/data/uptime-flare", Container: "/data"}},
			Command: "",
		}},
	}
}

func TestStoreAdminCreate(t *testing.T) {
	svc := newTestStoreService(t)

	// 合法创建:Source=manual,空协议归一化为 tcp
	def, err := svc.AdminCreate("uptime-flare", adminTestPayload())
	if err != nil {
		t.Fatal(err)
	}
	if def.ID != "uptime-flare" || def.Source != model.StoreSourceManual || def.Logo == "" || def.Readme == "" {
		t.Fatalf("创建结果不符合预期: %+v", def)
	}
	ver, ok := def.Versions["1.0"]
	if !ok || ver.Image != "example/uptime-flare:1.0" {
		t.Fatalf("创建结果缺少版本模板: %+v", def.Versions)
	}
	if len(ver.Ports) != 1 || ver.Ports[0].Protocol != "tcp" {
		t.Fatalf("空协议应归一化为 tcp: %+v", ver.Ports)
	}
	if len(ver.Env) != 1 || !ver.Env[0].Generate {
		t.Fatalf("env 定义应原样保存: %+v", ver.Env)
	}

	// appKey 重复 → 409
	_, err = svc.AdminCreate("uptime-flare", adminTestPayload())
	if err == nil || storeErrCode(t, err) != 409 {
		t.Fatalf("重复 appKey 应返回 409,实际: %v", err)
	}
	// 与内置条目重复 → 409
	_, err = svc.AdminCreate("gitea", adminTestPayload())
	if err == nil || storeErrCode(t, err) != 409 {
		t.Fatalf("与内置 appKey 重复应返回 409,实际: %v", err)
	}

	// appKey 格式校验 → 400
	for _, bad := range []string{"", "Bad_Key", "UPPER", "带中文", "app key", "a/b"} {
		if _, err = svc.AdminCreate(bad, adminTestPayload()); err == nil || storeErrCode(t, err) != 400 {
			t.Fatalf("非法 appKey %q 应返回 400,实际: %v", bad, err)
		}
	}

	// 载荷校验 → 400
	cases := []struct {
		name   string
		mutate func(p *StoreAppPayload)
	}{
		{"名称为空", func(p *StoreAppPayload) { p.Name = "  " }},
		{"无版本", func(p *StoreAppPayload) { p.Versions = nil }},
		{"版本号为空", func(p *StoreAppPayload) { p.Versions[0].Version = " " }},
		{"镜像为空", func(p *StoreAppPayload) { p.Versions[0].Image = "" }},
		{"端口越界", func(p *StoreAppPayload) {
			p.Versions[0].Ports = []model.PortMapping{{Host: 70000, Container: 80, Protocol: "tcp"}}
		}},
		{"非法协议", func(p *StoreAppPayload) {
			p.Versions[0].Ports = []model.PortMapping{{Host: 80, Container: 80, Protocol: "sctp"}}
		}},
		{"空 env 名", func(p *StoreAppPayload) { p.Versions[0].Env = []model.StoreEnvDef{{Name: "", Label: "x"}} }},
	}
	for _, tc := range cases {
		p := adminTestPayload()
		tc.mutate(&p)
		if _, err = svc.AdminCreate("another-app", p); err == nil || storeErrCode(t, err) != 400 {
			t.Fatalf("%s 应返回 400,实际: %v", tc.name, err)
		}
	}
}

func TestStoreAdminUpdate(t *testing.T) {
	svc := newTestStoreService(t)

	// 不存在 → 404
	if _, err := svc.AdminUpdate("not-exist", adminTestPayload()); err == nil || storeErrCode(t, err) != 404 {
		t.Fatalf("更新不存在的应用应返回 404,实际: %v", err)
	}

	// 编辑 builtin:整体替换 versions,Source 保留 builtin
	p := StoreAppPayload{
		Name:        "Gitea",
		Category:    "开发工具",
		Description: "改写后的描述",
		Versions: []StoreAppVersionPayload{{
			Version: "2.0",
			Image:   "gitea/gitea:2",
			Ports:   []model.PortMapping{{Host: 13080, Container: 3000, Protocol: "tcp"}},
			Env:     nil,
			Volumes: []model.VolumeMapping{{Host: "{{dataDir}}/apps/data/gitea", Container: "/data"}},
			Command: "",
		}},
	}
	def, err := svc.AdminUpdate("gitea", p)
	if err != nil {
		t.Fatal(err)
	}
	if def.Description != "改写后的描述" || def.Source != model.StoreSourceBuiltin {
		t.Fatalf("更新结果不符合预期: %+v", def)
	}
	if len(def.Versions) != 1 {
		t.Fatalf("versions 应整体替换(只剩 1 个): %+v", def.Versions)
	}
	if _, ok := def.Versions["1"]; ok {
		t.Fatal("旧版本 1 应被删除")
	}
	if _, ok := def.Versions["2.0"]; !ok {
		t.Fatal("新版本 2.0 应存在")
	}
	// 旧版本子表行确实删除
	var row model.StoreApp
	if err := svc.DB.Preload("Versions").Where("app_key = ?", "gitea").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if len(row.Versions) != 1 || row.Versions[0].Version != "2.0" {
		t.Fatalf("子表应只剩新版本: %+v", row.Versions)
	}

	// manual 条目编辑后 Source 同样保留
	if _, err := svc.AdminCreate("uptime-flare", adminTestPayload()); err != nil {
		t.Fatal(err)
	}
	p2 := adminTestPayload()
	p2.Name = "Uptime Flare 2"
	def, err = svc.AdminUpdate("uptime-flare", p2)
	if err != nil {
		t.Fatal(err)
	}
	if def.Source != model.StoreSourceManual || def.Name != "Uptime Flare 2" {
		t.Fatalf("manual 条目编辑后 Source 应保留: %+v", def)
	}
}

func TestStoreAdminDelete(t *testing.T) {
	svc := newTestStoreService(t)

	// 不存在 → 404
	if err := svc.AdminDelete("not-exist"); err == nil || storeErrCode(t, err) != 404 {
		t.Fatalf("删除不存在的应用应返回 404,实际: %v", err)
	}

	// 存在已安装实例 → 409
	if _, err := svc.AdminCreate("uptime-flare", adminTestPayload()); err != nil {
		t.Fatal(err)
	}
	installed := model.App{Name: "uf-1", Mode: model.AppModeDocker, Status: model.AppStatusStopped, StoreKey: "uptime-flare@1.0"}
	if err := svc.DB.Create(&installed).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.AdminDelete("uptime-flare"); err == nil || storeErrCode(t, err) != 409 {
		t.Fatalf("存在已安装实例应返回 409,实际: %v", err)
	}

	// 清掉实例后可删;条目与版本子表一并删除,用户侧 Get → 404
	if err := svc.DB.Where("id = ?", installed.ID).Delete(&model.App{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.AdminDelete("uptime-flare"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get("uptime-flare"); err == nil || storeErrCode(t, err) != 404 {
		t.Fatalf("删除后 Get 应返回 404,实际: %v", err)
	}
	var versions int64
	svc.DB.Model(&model.StoreAppVersion{}).Count(&versions)
	if versions == 0 {
		t.Fatal("版本子表不应被清空(其余条目仍在)")
	}

	// 内置条目删除后再 seed 会重新插入(缺失才插入)
	if err := svc.AdminDelete("gitea"); err != nil {
		t.Fatal(err)
	}
	var row model.StoreApp
	if err := svc.DB.Where("app_key = ?", "gitea").First(&row).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("内置条目删除后不应存在: %v", err)
	}
}

// TestStoreSeedBackfillMetadata 存量部署的 builtin 行新元数据列(logo/website/github/
// document/minConfig)为空 → 构造 StoreService(seed)时逐列回填种子值;
// 管理员填过的列绝不覆盖;manual 行不回填;重复 seed 幂等。
func TestStoreSeedBackfillMetadata(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })

	// 预插三个行:旧版部署的 builtin gitea(新列全空,website 置 NULL 模拟 AutoMigrate 加列)、
	// 管理员填过 logo 的 builtin minio、manual 条目
	legacy := model.StoreApp{AppKey: "gitea", Name: "Gitea", Category: "开发工具",
		Description: "轻量自托管 Git 服务", Source: model.StoreSourceBuiltin}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE store_apps SET website = NULL WHERE app_key = 'gitea'`).Error; err != nil {
		t.Fatal(err)
	}
	customized := model.StoreApp{AppKey: "minio", Name: "MinIO", Category: "开发工具",
		Description: "对象存储", Logo: "https://admin.example.com/minio.png", Source: model.StoreSourceBuiltin}
	if err := db.Create(&customized).Error; err != nil {
		t.Fatal(err)
	}
	manual := model.StoreApp{AppKey: "my-app", Name: "MyApp", Category: "效率", Source: model.StoreSourceManual}
	if err := db.Create(&manual).Error; err != nil {
		t.Fatal(err)
	}

	newTestStoreServiceOn(t, db, dir) // seed(插入缺失 + builtin 空列回填)

	cat, err := storeLoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	seedGitea := storeCatalogByID(t, cat, "gitea")
	var gitea model.StoreApp
	if err := db.Where("app_key = ?", "gitea").First(&gitea).Error; err != nil {
		t.Fatal(err)
	}
	if gitea.Logo != seedGitea.Logo || gitea.Website != seedGitea.Website || gitea.Github != seedGitea.Github ||
		gitea.Document != seedGitea.Document || gitea.MinConfig != seedGitea.MinConfig {
		t.Fatalf("builtin 空列应回填种子值: %+v", gitea)
	}

	// 管理员填过的 logo 不被覆盖,其余空列照常回填
	seedMinio := storeCatalogByID(t, cat, "minio")
	var minio model.StoreApp
	if err := db.Where("app_key = ?", "minio").First(&minio).Error; err != nil {
		t.Fatal(err)
	}
	if minio.Logo != "https://admin.example.com/minio.png" {
		t.Fatalf("管理员填过的 logo 不应被覆盖: %q", minio.Logo)
	}
	if minio.Website != seedMinio.Website || minio.Github != seedMinio.Github ||
		minio.Document != seedMinio.Document || minio.MinConfig != seedMinio.MinConfig {
		t.Fatalf("minio 其余空列应回填: %+v", minio)
	}

	// manual 行不回填
	var ma model.StoreApp
	if err := db.Where("app_key = ?", "my-app").First(&ma).Error; err != nil {
		t.Fatal(err)
	}
	if ma.Logo != "" || ma.Website != "" || ma.Github != "" || ma.Document != "" || ma.MinConfig != "" {
		t.Fatalf("manual 行不应被 seed 回填: %+v", ma)
	}

	// 再次 seed:全部列已非空,无更新(幂等)
	newTestStoreServiceOn(t, db, dir)
	if err := db.Where("app_key = ?", "minio").First(&minio).Error; err != nil {
		t.Fatal(err)
	}
	if minio.Logo != "https://admin.example.com/minio.png" {
		t.Fatalf("重复 seed 仍不应覆盖管理员值: %q", minio.Logo)
	}
}

// TestStoreAdminMetaFields admin CRUD 新元数据字段往返 + 校验(非 http(s) URL 400、
// minConfig 超长 400);builtin 条目更新同样接受新字段。
func TestStoreAdminMetaFields(t *testing.T) {
	svc := newTestStoreService(t)

	p := adminTestPayload()
	p.Website = "https://example.com/uptime-flare"
	p.Github = "https://github.com/example/uptime-flare"
	p.Document = "https://docs.example.com"
	p.MinConfig = "1 核 / 512MB 内存"
	def, err := svc.AdminCreate("meta-app", p)
	if err != nil {
		t.Fatal(err)
	}
	if def.Website != p.Website || def.Github != p.Github || def.Document != p.Document || def.MinConfig != p.MinConfig {
		t.Fatalf("创建往返不符: %+v", def)
	}
	// 用户侧详情同样返回(含空字符串字段)
	got, err := svc.Get("meta-app")
	if err != nil {
		t.Fatal(err)
	}
	if got.Website != p.Website || got.MinConfig != p.MinConfig {
		t.Fatalf("用户侧详情应带新字段: %+v", got)
	}

	// 更新:改写 + 清空(空字符串也接受)
	p.MinConfig = "2 核 / 2GB 内存"
	p.Website = ""
	def, err = svc.AdminUpdate("meta-app", p)
	if err != nil {
		t.Fatal(err)
	}
	if def.Website != "" || def.MinConfig != "2 核 / 2GB 内存" {
		t.Fatalf("更新往返不符: %+v", def)
	}

	// 非法 URL / 超长 minConfig → 400
	cases := []struct {
		name   string
		mutate func(p *StoreAppPayload)
	}{
		{"website 非 http(s)", func(p *StoreAppPayload) { p.Website = "ftp://example.com" }},
		{"github 非 http(s)", func(p *StoreAppPayload) { p.Github = "git@github.com:x/y.git" }},
		{"document 非 http(s)", func(p *StoreAppPayload) { p.Document = "docs.example.com" }},
		{"minConfig 超长", func(p *StoreAppPayload) { p.MinConfig = strings.Repeat("配", 192) }},
	}
	for _, tc := range cases {
		bad := adminTestPayload()
		tc.mutate(&bad)
		if _, err = svc.AdminCreate("meta-bad", bad); err == nil || storeErrCode(t, err) != 400 {
			t.Fatalf("%s 应返回 400,实际: %v", tc.name, err)
		}
		if _, err = svc.AdminUpdate("meta-app", bad); err == nil || storeErrCode(t, err) != 400 {
			t.Fatalf("%s 更新同样应返回 400,实际: %v", tc.name, err)
		}
	}
	// 边界:恰好 191 字符的 minConfig 放行
	ok := adminTestPayload()
	ok.MinConfig = strings.Repeat("配", 191)
	if _, err = svc.AdminCreate("meta-ok", ok); err != nil {
		t.Fatalf("191 字符 minConfig 应放行: %v", err)
	}

	// builtin 条目(gitea)更新同样接受新字段并覆盖
	builtin := adminTestPayload()
	builtin.Website = "https://gitea.example.org"
	def, err = svc.AdminUpdate("gitea", builtin)
	if err != nil {
		t.Fatal(err)
	}
	if def.Website != "https://gitea.example.org" || def.Source != model.StoreSourceBuiltin {
		t.Fatalf("builtin 更新应接受新字段且 Source 保留: %+v", def)
	}
}
