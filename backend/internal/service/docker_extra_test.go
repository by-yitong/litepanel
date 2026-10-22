package service

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// ---------- 名字 / 镜像引用 / 仓库地址 / 编排项目名校验(表驱动) ----------

func TestValidDockerName(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"web", true},
		{"lp_app-1.2", true},
		{"A9", true},
		{"", false},
		{"-lead", false},
		{"_lead", false},
		{".lead", false},
		{"has space", false},
		{"has/slash", false},
		{"has:colon", false},
		{"has@at", false},
		{"中文", false},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 65), false},
	}
	for _, tc := range cases {
		if got := ValidDockerName(tc.in); got != tc.want {
			t.Fatalf("ValidDockerName(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestValidDockerRef(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"nginx", true},
		{"nginx:1.27", true},
		{"library/nginx:1.27-alpine", true},
		{"ghcr.io/owner/app:v1.2.3", true},
		{"registry.local:5000/app", true},
		{"sha256:abc123", true},
		{"", false},
		{"/lead", false},
		{":tag", false},
		{"has space", false},
		{"nginx@latest", false},
		{"nginx~bad", false},
		{strings.Repeat("a", 200), true},         // 恰好 200 字符(首字符 + 199)
		{strings.Repeat("a", 201), false},        // 超长
		{strings.Repeat("a", 198) + ":1", true},  // 恰好 200 字符
		{strings.Repeat("a", 199) + ":1", false}, // 201 字符超限
	}
	for _, tc := range cases {
		if got := ValidDockerRef(tc.in); got != tc.want {
			t.Fatalf("ValidDockerRef(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestValidRegistryURL(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"registry.local:5000", true},
		{"docker.io", true},
		{"ghcr.io/sub", false}, // 正则不含 /:含路径的地址不合法
		{"https://docker.io", false},
		{"-lead.io", false},
		{"", false},
		{"a", false},  // 至少 3 字符
		{"ab", false}, // 至少 3 字符
		{"abc", true}, // 恰好 3 字符
		{"has space", false},
		{"127.0.0.1:5000", true},
		{strings.Repeat("a", 189) + ":5", true},  // 恰好 191 字符(首字符 + 190)
		{strings.Repeat("a", 190) + ":5", false}, // 192 字符超限
	}
	for _, tc := range cases {
		if got := ValidRegistryURL(tc.in); got != tc.want {
			t.Fatalf("ValidRegistryURL(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestValidComposeName(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"blog", true},
		{"blog-prod_2", true},
		{"9blog", true},
		{"Blog", false}, // 大写不允许
		{"-lead", false},
		{"", false},
		{"has.dot", false},
		{"has space", false},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 65), false},
	}
	for _, tc := range cases {
		if got := ValidComposeName(tc.in); got != tc.want {
			t.Fatalf("ValidComposeName(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// ---------- 编排内容校验 ----------

func TestValidateComposeContent(t *testing.T) {
	if err := validateComposeContent(""); err == nil {
		t.Fatal("空内容应 400")
	}
	if err := validateComposeContent("   \n  "); err == nil {
		t.Fatal("纯空白内容应 400")
	}
	if err := validateComposeContent("services:\n  web:\n    image: nginx\n"); err != nil {
		t.Fatalf("合法内容不应报错: %v", err)
	}
	if err := validateComposeContent(strings.Repeat("a", 256*1024+1)); err == nil {
		t.Fatal("超过 256KB 应 400")
	}
	if err := validateComposeContent(strings.Repeat("a", 256*1024)); err != nil {
		t.Fatalf("恰好 256KB 不应报错: %v", err)
	}
	if err := validateComposeContent("services:\n  web: \xff\xfe\n"); err == nil {
		t.Fatal("非 UTF-8 内容应 400")
	}
}

// ---------- compose 目录读写(不调用 docker) ----------

func newDockerExtraForFS(t *testing.T) *DockerExtraService {
	t.Helper()
	// 注入真实 DockerService:测试环境 docker 守护进程不可达,Info() 走未安装降级
	// (与既有 api 测试对 containers 的假设一致),不会产生任何 docker 数据操作。
	return &DockerExtraService{dataDir: t.TempDir(), Docker: newDockerService()}
}

func TestComposeReadWrite(t *testing.T) {
	s := newDockerExtraForFS(t)
	content := "services:\n  web:\n    image: nginx:1.27\n"

	if err := s.CreateCompose("blog", content); err != nil {
		t.Fatalf("创建编排失败: %v", err)
	}
	// 文件落位与内容一致
	data, err := os.ReadFile(s.ComposeFile("blog"))
	if err != nil {
		t.Fatalf("读取编排文件失败: %v", err)
	}
	if string(data) != content {
		t.Fatalf("内容不符: %q", string(data))
	}
	// 同名目录已存在 → 400
	if err := s.CreateCompose("blog", content); err == nil {
		t.Fatal("重复创建应 400")
	} else if got := err.Error(); got != "编排已存在: blog" {
		t.Fatalf("重复创建文案不符: %v", got)
	}
	// 非法名称 → 400
	if err := s.CreateCompose("Bad.Name", content); err == nil {
		t.Fatal("非法名称应 400")
	}

	// 更新
	if err := s.UpdateCompose("blog", "services: {}\n"); err != nil {
		t.Fatalf("更新编排失败: %v", err)
	}
	data, _ = os.ReadFile(s.ComposeFile("blog"))
	if string(data) != "services: {}\n" {
		t.Fatalf("更新后内容不符: %q", string(data))
	}
	// 更新不存在(且 compose ls 不可用)→ 404 语义
	if err := s.UpdateCompose("ghost", "services: {}\n"); err == nil || err.Error() != "编排不存在" {
		t.Fatalf("更新不存在的编排应 404 文案,实际: %v", err)
	}
}

func TestManagedComposeScan(t *testing.T) {
	s := newDockerExtraForFS(t)
	if projects := s.managedComposeProjects(); len(projects) != 0 {
		t.Fatalf("空目录应无项目: %v", projects)
	}
	for _, name := range []string{"beta", "alpha", "broken"} {
		if err := s.CreateCompose(name, "services: {}\n"); err != nil {
			t.Fatalf("创建 %s 失败: %v", name, err)
		}
	}
	// broken:删掉 yml 只留目录(目录无 yml 不算项目)
	if err := os.Remove(s.ComposeFile("broken")); err != nil {
		t.Fatal(err)
	}
	// .hidden 目录不符合 compose 名称白名单,手工造目录验证被忽略
	if err := os.MkdirAll(filepath.Join(s.dataDir, "compose", ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}

	projects := s.managedComposeProjects()
	var names []string
	for _, p := range projects {
		names = append(names, p.Name)
		if p.Source != "panel" || p.Status != "" {
			t.Fatalf("托管项目字段不符: %+v", p)
		}
		if len(p.ConfigFiles) != 1 || p.ConfigFiles[0] != s.ComposeFile(p.Name) {
			t.Fatalf("configFiles 应为托管 yml 路径数组: %+v", p)
		}
	}
	if want := []string{"alpha", "beta"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("扫描结果应按名称排序为 %v,实际 %v", want, names)
	}
}

// ---------- compose 列表合并逻辑(纯函数,不调用 docker) ----------

func TestMergeComposeProjects(t *testing.T) {
	managed := []DockerComposeProject{
		{Name: "panel-a", Status: "", Source: "panel", ConfigFiles: []string{"/data/compose/panel-a/docker-compose.yml"}},
		{Name: "both", Status: "", Source: "panel", ConfigFiles: []string{"/data/compose/both/docker-compose.yml"}},
	}
	cli := []dockerComposeLine{
		{Name: "ext-1", Status: "running(2)", ConfigFiles: "/srv/ext1/docker-compose.yml"},
		{Name: "both", Status: "exited(1)", ConfigFiles: "/srv/other/docker-compose.yml"},
	}

	// compose ls 可用:同名以 panel 为准(source/configFiles 取托管,status 取 ls)
	got := mergeComposeProjects(cli, managed)
	want := []DockerComposeProject{
		{Name: "both", Status: "exited(1)", Source: "panel", ConfigFiles: []string{"/data/compose/both/docker-compose.yml"}},
		{Name: "ext-1", Status: "running(2)", Source: "external", ConfigFiles: []string{"/srv/ext1/docker-compose.yml"}},
		{Name: "panel-a", Status: "", Source: "panel", ConfigFiles: []string{"/data/compose/panel-a/docker-compose.yml"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("合并结果不符:\n got %+v\nwant %+v", got, want)
	}

	// compose 不可用/失败:仅托管目录,status 置空(输出按名称排序)
	got = mergeComposeProjects(nil, managed)
	if len(got) != 2 || got[0].Name != "both" || got[1].Name != "panel-a" {
		t.Fatalf("仅托管目录结果不符: %+v", got)
	}
	for _, p := range got {
		if p.Status != "" || p.Source != "panel" {
			t.Fatalf("仅托管目录时 status 应置空且 source=panel: %+v", p)
		}
	}
}

// ---------- compose 名称守卫:../ 等输入不得经路径清洗逃逸托管目录 ----------

func TestComposeNameGuard(t *testing.T) {
	s := newDockerExtraForFS(t)
	for _, name := range []string{"..", ".", "../x", "a/b", ""} {
		if _, _, err := s.GetComposeProject(name); err == nil || err.Error() != "编排名称不合法: "+name {
			t.Fatalf("GetComposeProject(%q) 应 400 名称不合法,实际: %v", name, err)
		}
		if err := s.UpdateCompose(name, "services: {}\n"); err == nil || err.Error() != "编排名称不合法: "+name {
			t.Fatalf("UpdateCompose(%q) 应 400 名称不合法,实际: %v", name, err)
		}
		if err := s.DeleteCompose(name); err == nil {
			t.Fatalf("DeleteCompose(%q) 应拒绝", name)
		}
	}
}

// ---------- compose ls 输出解析(v2 兼容数组与 JSON 行) ----------

func TestParseComposeLS(t *testing.T) {
	arrayOut := []byte(`[{"Name":"a","Status":"running(1)","ConfigFiles":"/x/docker-compose.yml"},{"Name":"b","Status":"","ConfigFiles":"/y/docker-compose.yml"}]`)
	lines := parseComposeLS(arrayOut)
	if len(lines) != 2 || lines[0].Name != "a" || lines[1].ConfigFiles != "/y/docker-compose.yml" {
		t.Fatalf("数组解析不符: %+v", lines)
	}

	lineOut := []byte("{\"Name\":\"c\",\"Status\":\"exit\",\"ConfigFiles\":\"/z\"}\n{\"Name\":\"d\"}\n")
	lines = parseComposeLS(lineOut)
	if len(lines) != 2 || lines[0].Name != "c" || lines[1].Name != "d" {
		t.Fatalf("JSON 行解析不符: %+v", lines)
	}

	if out := parseComposeLS([]byte("   \n")); out != nil {
		t.Fatalf("空输出应为 nil: %+v", out)
	}
}
