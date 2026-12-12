package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// storeImportFixture 构造 1Panel 官方布局(apps/<appKey>/…)的仓库 fixture:
// 3 个可导入应用(website/runtime/server 各一,覆盖分类映射、端口 formField、密码字段、
// 命名卷/相对卷/绝对路径卷、map/list 两种 environment、长语法端口、变量端口无字段回退、
// logo 与 README)与 6 个按规则跳过的应用(多服务、service 依赖、嵌套 child 依赖、
// build 构建、应用级 data.yml 缺失、无版本目录)。
func storeImportFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	w := func(rel, content string) {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 应用 1:单服务 + 密码字段 + 端口 formField + 命名卷/相对卷/绝对卷 + map 形态 env + logo
	w("apps/wordpress/data.yml", `key: wordpress
name: WordPress
type: website
description:
  zh: 博客系统
  en: Blog engine
website: https://wordpress.org
github: https://github.com/WordPress/WordPress
document: https://wordpress.org/documentation/
`)
	w("apps/wordpress/README.md", "# WordPress 说明")
	w("apps/wordpress/logo.png", "PNGDATA")
	w("apps/wordpress/6.1/data.yml", `formFields:
  - type: number
    envKey: PANEL_APP_PORT_HTTP
    label:
      zh: 访问端口
    default: 8080
    required: true
  - type: password
    envKey: DB_PASSWORD
    label:
      zh: 数据库密码
    random: true
    required: true
`)
	w("apps/wordpress/6.1/docker-compose.yml", `services:
  wordpress:
    image: wordpress:6.1
    container_name: ${CONTAINER_NAME}
    restart: always
    networks:
      - 1panel-network
    depends_on:
      - wordpress-db
    ports:
      - ${PANEL_APP_PORT_HTTP}:80
    environment:
      WORDPRESS_DB_HOST: wordpress-db
      WORDPRESS_DB_PASSWORD: ${DB_PASSWORD}
      FOO: bar
    volumes:
      - wordpress_data:/var/www/html
      - ./extra:/opt/extra
      - /var/run/docker.sock:/var/run/docker.sock
networks:
  1panel-network:
    external: true
`)

	// 应用 2:list 形态 env + select 字段(无 default 取 values 首项)+ 长语法端口 +
	// 变量端口无 formField 回退容器端口 + ${VAR} 无字段留给用户填
	w("apps/kv/data.yml", "name: KV\ntype: runtime\n")
	w("apps/kv/1.0/data.yml", `formFields:
  - type: select
    envKey: KV_MODE
    values:
      - label: {zh: 标准, en: Standard}
        value: standard
      - label: {zh: 高级}
        value: advanced
    required: true
  - type: text
    envKey: KV_TOKEN
    default: abc
  - type: number
    envKey: KV_PORT
    default: 9090
    required: true
`)
	w("apps/kv/1.0/docker-compose.yml", `services:
  kv:
    image: kv:1.0
    command: ["--mode", "standard"]
    ports:
      - ${KV_PORT}:9000/udp
      - ${MISSING_PORT}:9002
      - target: 9001
        published: 19001
        protocol: tcp
    environment:
      - MODE=${KV_MODE}
      - TOKEN=${KV_TOKEN}
      - MISSING=${NO_SUCH_FIELD}
      - PLAIN=xyz
`)

	// 应用 3:未知 type → 效率;字符串形态 description
	w("apps/metype/data.yml", "name: Mystery\ntype: something-else\ndescription: 描述文本\n")
	w("apps/metype/0.1/docker-compose.yml", "services:\n  m:\n    image: m:0.1\n")

	// 跳过项们
	w("apps/multi-svc/data.yml", "name: MS\ntype: tool\n")
	w("apps/multi-svc/1/docker-compose.yml", `services:
  a: {image: a:1}
  b: {image: b:1}
`)
	w("apps/svc-dep/data.yml", "name: SD\ntype: tool\n")
	w("apps/svc-dep/1/data.yml", "formFields:\n  - type: service\n    envKey: DB_HOST\n")
	w("apps/svc-dep/1/docker-compose.yml", "services:\n  sd: {image: sd:1}\n")
	w("apps/child-dep/data.yml", "name: CD\ntype: tool\n")
	w("apps/child-dep/1/data.yml", `formFields:
  - type: select
    envKey: MODE
    child:
      - type: apps
`)
	w("apps/child-dep/1/docker-compose.yml", "services:\n  cd: {image: cd:1}\n")
	w("apps/build-app/data.yml", "name: BA\ntype: tool\n")
	w("apps/build-app/1/docker-compose.yml", "services:\n  ba:\n    build: .\n    image: ba:1\n")
	w("apps/no-meta/1/docker-compose.yml", "services:\n  nm: {image: nm:1}\n")
	w("apps/no-ver/data.yml", "name: NV\ntype: tool\n")
	return root
}

// TestStoreImportRepo 1Panel 布局仓库转换(纯函数,无条件执行)。
func TestStoreImportRepo(t *testing.T) {
	apps, skips := StoreImportRepo(storeImportFixture(t))

	if len(apps) != 3 {
		t.Fatalf("应导入 3 个应用,实际 %d: %+v", len(apps), apps)
	}
	wantSkips := map[string]string{
		"multi-svc": "服务数 2",
		"svc-dep":   "表单依赖外部已装应用",
		"child-dep": "表单依赖外部已装应用",
		"build-app": "包含 build 构建",
		"no-meta":   "应用级 data.yml 缺失",
		"no-ver":    "无版本目录",
	}
	if len(skips) != len(wantSkips) {
		t.Fatalf("应跳过 %d 个应用,实际 %d: %+v", len(wantSkips), len(skips), skips)
	}
	for _, s := range skips {
		reason, ok := wantSkips[s.AppKey]
		if !ok {
			t.Fatalf("意外的跳过项: %+v", s)
		}
		if !strings.Contains(s.Reason, reason) {
			t.Fatalf("跳过原因不符 %s: %q 应含 %q", s.AppKey, s.Reason, reason)
		}
	}

	byKey := map[string]*StoreImportApp{}
	for i := range apps {
		byKey[apps[i].App.AppKey] = &apps[i]
	}

	// 应用 1:wordpress
	wp, ok := byKey["wordpress"]
	if !ok {
		t.Fatal("缺少 wordpress")
	}
	a := wp.App
	if a.Name != "WordPress" || a.Category != "效率" || a.Source != model.StoreSourceImport {
		t.Fatalf("wordpress 应用级字段不符: %+v", a)
	}
	if a.Description != "博客系统" {
		t.Fatalf("description 应取 zh: %q", a.Description)
	}
	if a.Readme != "# WordPress 说明" {
		t.Fatalf("readme 不符: %q", a.Readme)
	}
	// 应用级 data.yml 的链接元数据提取(minConfig 1Panel 无此数据,留空)
	if a.Website != "https://wordpress.org" || a.Github != "https://github.com/WordPress/WordPress" ||
		a.Document != "https://wordpress.org/documentation/" || a.MinConfig != "" {
		t.Fatalf("链接元数据提取不符: website=%q github=%q document=%q minConfig=%q",
			a.Website, a.Github, a.Document, a.MinConfig)
	}
	if a.Logo != "/api/v1/store/assets/wordpress.png" || wp.LogoSrc == "" {
		t.Fatalf("logo 不符: %q src=%q", a.Logo, wp.LogoSrc)
	}
	if raw, err := os.ReadFile(wp.LogoSrc); err != nil || string(raw) != "PNGDATA" {
		t.Fatalf("logo 源文件不可读: %v", err)
	}
	if len(a.Versions) != 1 || a.Versions[0].Version != "6.1" {
		t.Fatalf("wordpress 版本不符: %+v", a.Versions)
	}
	v := a.Versions[0]
	if v.Image != "wordpress:6.1" || v.Command != "" {
		t.Fatalf("镜像/命令不符: %+v", v)
	}
	if len(v.Ports) != 1 || v.Ports[0] != (model.PortMapping{Host: 8080, Container: 80, Protocol: "tcp"}) {
		t.Fatalf("端口不符(formField default 8080): %+v", v.Ports)
	}
	// map 形态 environment 按键排序:FOO < WORDPRESS_DB_HOST < WORDPRESS_DB_PASSWORD
	if len(v.Env) != 3 {
		t.Fatalf("env 数量不符: %+v", v.Env)
	}
	if v.Env[0].Name != "FOO" || v.Env[0].Default != "bar" || v.Env[0].Label != "FOO" {
		t.Fatalf("字面量 env 不符: %+v", v.Env[0])
	}
	if v.Env[1].Name != "WORDPRESS_DB_HOST" || v.Env[1].Default != "wordpress-db" {
		t.Fatalf("字面量 env(host)不符: %+v", v.Env[1])
	}
	pwd := v.Env[2]
	if pwd.Name != "WORDPRESS_DB_PASSWORD" || !pwd.Required || !pwd.Generate || pwd.Default != "" {
		t.Fatalf("密码字段不符: %+v", pwd)
	}
	if len(v.Volumes) != 3 {
		t.Fatalf("卷数量不符: %+v", v.Volumes)
	}
	if v.Volumes[0].Host != "{{dataDir}}/apps/wordpress/wordpress_data" || v.Volumes[0].Container != "/var/www/html" {
		t.Fatalf("命名卷重写不符: %+v", v.Volumes[0])
	}
	if v.Volumes[1].Host != "{{dataDir}}/apps/wordpress/extra" || v.Volumes[1].Container != "/opt/extra" {
		t.Fatalf("相对卷重写不符: %+v", v.Volumes[1])
	}
	if v.Volumes[2].Host != "/var/run/docker.sock" {
		t.Fatalf("绝对路径卷应原样: %+v", v.Volumes[2])
	}

	// 应用 2:kv
	kv, ok := byKey["kv"]
	if !ok {
		t.Fatal("缺少 kv")
	}
	if kv.App.Category != "开发工具" {
		t.Fatalf("runtime 应映射开发工具: %+v", kv.App)
	}
	// data.yml 无 website/github/document(可能缺失)→ 三列留空
	if kv.App.Website != "" || kv.App.Github != "" || kv.App.Document != "" {
		t.Fatalf("缺失的链接字段应留空: %+v", kv.App)
	}
	kvv := kv.App.Versions[0]
	if kvv.Command != "--mode standard" {
		t.Fatalf("列表形态 command 应空格连接: %q", kvv.Command)
	}
	if len(kvv.Ports) != 3 {
		t.Fatalf("kv 端口数量不符: %+v", kvv.Ports)
	}
	if kvv.Ports[0] != (model.PortMapping{Host: 9090, Container: 9000, Protocol: "udp"}) {
		t.Fatalf("变量端口(formField 9090)不符: %+v", kvv.Ports[0])
	}
	if kvv.Ports[1].Host != 9002 || kvv.Ports[1].Container != 9002 {
		t.Fatalf("无 formField 变量端口应回退容器端口: %+v", kvv.Ports[1])
	}
	if kvv.Ports[2] != (model.PortMapping{Host: 19001, Container: 9001, Protocol: "tcp"}) {
		t.Fatalf("长语法端口不符: %+v", kvv.Ports[2])
	}
	// list 形态保持书写顺序
	if len(kvv.Env) != 4 {
		t.Fatalf("kv env 数量不符: %+v", kvv.Env)
	}
	if kvv.Env[0].Name != "MODE" || kvv.Env[0].Default != "standard" || !kvv.Env[0].Required {
		t.Fatalf("select 无 default 应取 values 首项: %+v", kvv.Env[0])
	}
	if kvv.Env[1].Name != "TOKEN" || kvv.Env[1].Default != "abc" || kvv.Env[1].Required {
		t.Fatalf("text 带 default 不符: %+v", kvv.Env[1])
	}
	if kvv.Env[2].Name != "MISSING" || kvv.Env[2].Default != "" || kvv.Env[2].Required || kvv.Env[2].Label != "MISSING" {
		t.Fatalf("无字段变量应留给用户填写: %+v", kvv.Env[2])
	}
	if kvv.Env[3].Default != "xyz" {
		t.Fatalf("字面量 list env 不符: %+v", kvv.Env[3])
	}

	// 应用 3:未知 type → 效率
	mt, ok := byKey["metype"]
	if !ok {
		t.Fatal("缺少 metype")
	}
	if mt.App.Category != "效率" || mt.App.Description != "描述文本" {
		t.Fatalf("未知 type 应归效率、字符串描述原样: %+v", mt.App)
	}
	if mt.LogoSrc != "" || mt.App.Logo != "" {
		t.Fatalf("无 logo 应用不应设置 Logo: %+v", mt.App)
	}
}

// TestStoreImportRepoRootLayout 根目录布局(无 apps/,根下直接是应用目录)。
func TestStoreImportRepoRootLayout(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "rootapp", "1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "rootapp", "data.yml"), []byte("name: RootApp\ntype: server\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "rootapp", "1.0", "docker-compose.yml"), []byte("services:\n  r:\n    image: root:1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	apps, skips := StoreImportRepo(root)
	if len(apps) != 1 || len(skips) != 0 {
		t.Fatalf("根目录布局应导入 1 个: apps=%d skips=%+v", len(apps), skips)
	}
	if apps[0].App.AppKey != "rootapp" || apps[0].App.Category != "运维监控" {
		t.Fatalf("根目录布局应用不符: %+v", apps[0].App)
	}
}

// TestStoreImportTruncation 超长 description(>200 字符)与 README(>16KB)截断。
func TestStoreImportTruncation(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "apps", "big")
	verDir := filepath.Join(appDir, "0.1")
	if err := os.MkdirAll(verDir, 0o755); err != nil {
		t.Fatal(err)
	}
	longDesc := strings.Repeat("描", 300)
	if err := os.WriteFile(filepath.Join(appDir, "data.yml"), []byte("name: Big\ntype: tool\ndescription: "+longDesc+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	longReadme := strings.Repeat("x", storeReadmeMax+100)
	if err := os.WriteFile(filepath.Join(appDir, "README.md"), []byte(longReadme), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(verDir, "docker-compose.yml"), []byte("services:\n  b:\n    image: big:1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	apps, _ := StoreImportRepo(root)
	if len(apps) != 1 {
		t.Fatalf("应导入 1 个: %d", len(apps))
	}
	if got := len([]rune(apps[0].App.Description)); got != storeDescriptionMax {
		t.Fatalf("description 应截断到 %d 字符,实际 %d", storeDescriptionMax, got)
	}
	if len(apps[0].App.Readme) != storeReadmeMax {
		t.Fatalf("readme 应截断到 %d 字节,实际 %d", storeReadmeMax, len(apps[0].App.Readme))
	}
}

// TestStoreSkipMessage 跳过汇总:最多列 20 项,超出追加「...等 N 个」。
func TestStoreSkipMessage(t *testing.T) {
	if got := storeSkipMessage(5, 0, nil); got != "导入 5 个应用" {
		t.Fatalf("无跳过 message 不符: %q", got)
	}
	skips := make([]StoreImportSkip, 25)
	for i := range skips {
		skips[i] = StoreImportSkip{AppKey: "app-" + string(rune('a'+i)), Reason: "原因"}
	}
	msg := storeSkipMessage(3, 25, skips)
	if !strings.Contains(msg, "导入 3 个应用,跳过 25 个") {
		t.Fatalf("汇总前缀不符: %q", msg)
	}
	if !strings.Contains(msg, "...等 25 个") {
		t.Fatalf("超出 20 项应有省略提示: %q", msg)
	}
	if strings.Count(msg, ":原因") != storeSkipListMax {
		t.Fatalf("应恰好列 %d 项,实际 %d", storeSkipListMax, strings.Count(msg, ":原因"))
	}
}
