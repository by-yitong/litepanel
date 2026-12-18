package service

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFilesJailResolveTranslate 合法用户视角路径翻译与回译;root 不存在时自动创建。
func TestFilesJailResolveTranslate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "wwwroot", "alice")
	jail, err := NewFilesJail(root)
	if err != nil {
		t.Fatalf("创建 jail 失败: %v", err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		t.Fatalf("root 应自动创建: %v", err)
	}

	full, err := jail.Resolve("/sites/demo/index.html")
	if err != nil {
		t.Fatalf("合法路径不应报错: %v", err)
	}
	if full != filepath.Join(root, "sites", "demo", "index.html") {
		t.Fatalf("翻译结果不符: %s", full)
	}
	if back := jail.Restore(full); back != "/sites/demo/index.html" {
		t.Fatalf("回译结果不符: %s", back)
	}
	if back := jail.Restore(root); back != "/" {
		t.Fatalf("root 应回译为 /,实际: %s", back)
	}
}

// TestFilesJailRejectsEscape 相对路径 400;.. 穿越 403。
func TestFilesJailRejectsEscape(t *testing.T) {
	jail, err := NewFilesJail(filepath.Join(t.TempDir(), "root"))
	if err != nil {
		t.Fatalf("创建 jail 失败: %v", err)
	}
	if _, err := jail.Resolve("etc/passwd"); err == nil {
		t.Fatal("相对路径应 400")
	}
	if _, err := jail.Resolve("/../../etc/passwd"); err == nil {
		t.Fatal("穿越路径应 403")
	}
	if _, err := jail.Resolve("/a/../../../etc"); err == nil {
		t.Fatal("深层穿越路径应 403")
	}
}

// TestFilesJailRejectsSymlinkEscape 牢笼内符号链接指向外部 → 403;指向内部 → 放行。
func TestFilesJailRejectsSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	jail, err := NewFilesJail(root)
	if err != nil {
		t.Fatalf("创建 jail 失败: %v", err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := jail.Resolve("/escape"); err == nil {
		t.Fatal("符号链接逃逸应 403")
	}
	if err := os.Symlink(filepath.Join(root, "inner"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := jail.Resolve("/link/file.txt"); err != nil {
		t.Fatalf("指向内部的链接(目标尚不存在)不应报错: %v", err)
	}
}

// ---------- v0.7 挂载(/@shared)----------

// newMountedJail 构造带挂载的测试牢笼:own root + 一个共享目录挂载。
func newMountedJail(t *testing.T, writable bool) (*FilesJail, string, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "wwwroot", "bob")
	shared := filepath.Join(base, "wwwroot", "alice", "example.com")
	jail, err := NewFilesJail(root)
	if err != nil {
		t.Fatalf("创建 jail 失败: %v", err)
	}
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shared, "index.html"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	jail.Mount("/@shared/alice/example.com", shared, writable)
	return jail, root, shared
}

// TestFilesJailMountResolveRestore 挂载的 Resolve/Restore 往返;挂载根自身回译为前缀。
func TestFilesJailMountResolveRestore(t *testing.T) {
	jail, _, shared := newMountedJail(t, false)

	full, err := jail.Resolve("/@shared/alice/example.com/index.html")
	if err != nil {
		t.Fatalf("挂载内合法路径不应报错: %v", err)
	}
	if want := filepath.Join(shared, "index.html"); full != want {
		t.Fatalf("挂载翻译不符: got %s want %s", full, want)
	}
	if back := jail.Restore(full); back != "/@shared/alice/example.com/index.html" {
		t.Fatalf("挂载回译不符: %s", back)
	}
	// 挂载根自身
	full, err = jail.Resolve("/@shared/alice/example.com")
	if err != nil || full != shared {
		t.Fatalf("挂载根解析不符: %s %v", full, err)
	}
	if back := jail.Restore(shared); back != "/@shared/alice/example.com" {
		t.Fatalf("挂载根回译不符: %s", back)
	}
}

// TestFilesJailMountPrefixExactMatch 前缀整段匹配:/@shared/a/ex 不匹配 /@shared/a/example,
// 落回自身根目录解析。
func TestFilesJailMountPrefixExactMatch(t *testing.T) {
	jail, root, _ := newMountedJail(t, false)

	full, err := jail.Resolve("/@shared/alice/ex")
	if err != nil {
		t.Fatalf("未命中挂载不应报错: %v", err)
	}
	if want := filepath.Join(root, "@shared", "alice", "ex"); full != want {
		t.Fatalf("应按自身根目录解析: got %s want %s", full, want)
	}
}

// TestFilesJailMountWritable Writable 三态:自身根 true;只读挂载 false;可写挂载 true;
// 非绝对路径(未匹配)false。
func TestFilesJailMountWritable(t *testing.T) {
	roJail, _, _ := newMountedJail(t, false)
	if !roJail.Writable("/own/file.txt") {
		t.Fatal("自身根目录内应恒可写")
	}
	if roJail.Writable("/@shared/alice/example.com/sub") {
		t.Fatal("只读挂载内应不可写")
	}
	if roJail.Writable("/@shared/alice/example.com") {
		t.Fatal("只读挂载根应不可写")
	}
	if roJail.Writable("relative/path") {
		t.Fatal("非绝对路径应视为未匹配(false)")
	}

	rwJail, _, _ := newMountedJail(t, true)
	if !rwJail.Writable("/@shared/alice/example.com/sub") {
		t.Fatal("可写挂载内应可写")
	}
}

// TestFilesJailMountRejectsEscape 挂载内 ../ 穿越 → 403 路径超出可用范围(以前缀整段
// 匹配原始路径,穿越片断不得借挂载前缀逃出挂载 root)。
func TestFilesJailMountRejectsEscape(t *testing.T) {
	jail, _, shared := newMountedJail(t, true)

	for _, p := range []string{
		"/@shared/alice/example.com/../../../etc/passwd",
		"/@shared/alice/example.com/../../..",
	} {
		if _, err := jail.Resolve(p); err == nil {
			t.Fatalf("挂载内穿越应 403: %s", p)
		} else if he, ok := err.(*HTTPError); !ok || he.Code != 403 || he.Msg != "路径超出可用范围" {
			t.Fatalf("穿越错误不符(%s): %v", p, err)
		}
	}

	// 挂载内符号链接指向挂载外 → 403
	outside := filepath.Join(filepath.Dir(filepath.Dir(shared)), "secret")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(shared, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := jail.Resolve("/@shared/alice/example.com/escape"); err == nil {
		t.Fatal("挂载内符号链接逃逸应 403")
	}
}

// TestFilesJailHomeView 家目录视角:与终端一致 /home/<用户名>,共享在 ~/​@shared 下;
// 越界(/etc、/home/<他人>、/home)拒绝;旧视角兼容;虚拟目录列表。
func TestFilesJailHomeView(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "wwwroot", "bob")
	shared := filepath.Join(base, "wwwroot", "alice", "example.com")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	jail, err := NewFilesJailHome(root, "bob")
	if err != nil {
		t.Fatalf("创建 jail 失败: %v", err)
	}
	jail.Mount("/@shared/alice/example.com", shared, false)

	if jail.ViewRoot() != "/home/bob" {
		t.Fatalf("ViewRoot 不符: %s", jail.ViewRoot())
	}
	// 家目录与子路径解析/回译
	full, err := jail.Resolve("/home/bob")
	if err != nil || full != root {
		t.Fatalf("家目录解析不符: %s %v", full, err)
	}
	full, err = jail.Resolve("/home/bob/site/index.html")
	if err != nil || full != filepath.Join(root, "site", "index.html") {
		t.Fatalf("家目录子路径解析不符: %s %v", full, err)
	}
	if back := jail.Restore(root); back != "/home/bob" {
		t.Fatalf("家目录回译不符: %s", back)
	}
	if back := jail.Restore(filepath.Join(root, "site")); back != "/home/bob/site" {
		t.Fatalf("子目录回译不符: %s", back)
	}
	// 共享挂载在家目录下
	full, err = jail.Resolve("/home/bob/@shared/alice/example.com/index.html")
	if err != nil || full != filepath.Join(shared, "index.html") {
		t.Fatalf("共享路径解析不符: %s %v", full, err)
	}
	if back := jail.Restore(shared); back != "/home/bob/@shared/alice/example.com" {
		t.Fatalf("共享回译不符: %s", back)
	}
	if jail.Writable("/home/bob/@shared/alice/example.com/x") {
		t.Fatal("只读共享不应可写")
	}
	if jail.Writable("/home/bob/@shared") || jail.Writable("/home/bob/@shared/alice") {
		t.Fatal("虚拟层级不应可写")
	}
	if !jail.Writable("/home/bob/site") {
		t.Fatal("本人目录应可写")
	}
	// 虚拟目录列表
	names, ok := jail.VirtualList("/home/bob/@shared")
	if !ok || len(names) != 1 || names[0] != "alice" {
		t.Fatalf("@shared 虚拟列表不符: %v %v", names, ok)
	}
	names, ok = jail.VirtualList("/home/bob/@shared/alice")
	if !ok || len(names) != 1 || names[0] != "example.com" {
		t.Fatalf("@shared/alice 虚拟列表不符: %v %v", names, ok)
	}
	// 越界拒绝:系统目录、他人家目录、/home 本身、穿越
	for _, p := range []string{"/home/alice", "/home/alice/site", "/home", "/home/bob/../../etc", "/home/bob/@shared/alice/example.com/../../.."} {
		if _, err := jail.Resolve(p); err == nil {
			t.Fatalf("越界路径应拒绝: %s", p)
		}
		if jail.Writable(p) && p != "/home/bob/../../etc" {
			// 穿越路径 Writable 按前缀判断,Resolve 兜底拒绝;其余越界不可写
			t.Fatalf("越界路径不应可写: %s", p)
		}
	}
	// 旧视角兼容:/、/x 与 /@shared/... 均落在本人目录内,不触达系统文件
	if full, err = jail.Resolve("/"); err != nil || full != root {
		t.Fatalf("旧视角根应兼容: %s %v", full, err)
	}
	if full, err = jail.Resolve("/etc/passwd"); err != nil || full != filepath.Join(root, "etc", "passwd") {
		t.Fatalf("旧视角 /etc 应落在本人目录: %s %v", full, err)
	}
	if full, err = jail.Resolve("/@shared/alice/example.com"); err != nil || full != shared {
		t.Fatalf("旧视角共享应兼容: %s %v", full, err)
	}
}
