package service

// 文件管理器服务测试:全部基于 t.TempDir() 的真实文件系统操作。

import (
	"archive/zip"
	"bytes"
	"errors"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// filesMustErrCode 断言错误为 HTTPError 且状态码匹配。
func filesMustErrCode(t *testing.T, err error, want int) {
	t.Helper()
	var he *HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("期望 HTTP %d,得到非 HTTPError: %v", want, err)
	}
	if he.Code != want {
		t.Fatalf("期望 HTTP %d,得到 %d(%s)", want, he.Code, he.Msg)
	}
}

// filesWriteTestFile 写测试文件并显式 chmod(规避 umask 影响)。
func filesWriteTestFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatalf("写入 %s 失败: %v", path, err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatalf("chmod %s 失败: %v", path, err)
	}
}

// filesTestBoundary 从 Content-Type 提取 boundary(multipart.NewReader 收 boundary 字符串,不是 Content-Type)。
func filesTestBoundary(t *testing.T, contentType string) string {
	t.Helper()
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatalf("解析 Content-Type 失败: %v", err)
	}
	return params["boundary"]
}

func TestFilesPathGuards(t *testing.T) {
	svc := NewFilesService()

	// 相对路径一律 400(读与写都拦)
	if _, err := svc.List("relative/path", true); err == nil {
		t.Fatal("相对路径 List 应报错")
	} else {
		filesMustErrCode(t, err, http.StatusBadRequest)
	}
	if err := svc.Mkdir("relative"); err == nil {
		t.Fatal("相对路径 Mkdir 应报错")
	} else {
		filesMustErrCode(t, err, http.StatusBadRequest)
	}

	// 写操作禁区:/proc /sys /dev(含子路径)
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"mkdir-proc", func() error { return svc.Mkdir("/proc/x") }},
		{"create-sys", func() error { return svc.Create("/sys/a") }},
		{"delete-dev", func() error { return svc.Delete([]string{"/dev/null"}) }},
		{"chmod-proc", func() error { return svc.Chmod([]string{"/proc/self"}, "0644") }},
		{"compress-sys", func() error { return svc.Compress([]string{"/sys"}, "/tmp/x.tar.gz") }},
		{"extract-dev-dst", func() error { return svc.Extract("/tmp/a.zip", "/dev/dir") }},
		{"upload-proc", func() error { return svc.Upload("/proc", nil) }},
		{"save-content", func() error { return svc.SaveContent("/dev/null/x", "x") }},
	} {
		if err := tc.call(); err == nil {
			t.Fatalf("%s: 应报错", tc.name)
		} else {
			filesMustErrCode(t, err, http.StatusBadRequest)
		}
	}

	// 前缀字符串相同但不分段的不误伤:/procfoo 是普通目录名
	if clean, err := filesCheckWritable("/procfoo/bar"); err != nil || clean != "/procfoo/bar" {
		t.Fatalf("/procfoo 不应被禁区误伤: %q %v", clean, err)
	}
	// 相对路径直接被拒绝
	if _, err := filesCheckWritable("etc/passwd"); err == nil {
		t.Fatal("相对路径应被拒绝")
	}
}

func TestFilesListSortAndHidden(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	for _, d := range []string{"zdir", "adir"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	filesWriteTestFile(t, filepath.Join(root, "b.txt"), "b", 0o644)
	filesWriteTestFile(t, filepath.Join(root, "a.txt"), "a", 0o644)
	filesWriteTestFile(t, filepath.Join(root, ".hidden"), "h", 0o644)

	res, err := svc.List(root, false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range res.Entries {
		names = append(names, e.Name)
	}
	want := []string{"adir", "zdir", "a.txt", "b.txt"} // 目录优先、同类按名排序、隐藏排除
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("排序结果 %v,期望 %v", names, want)
	}
	for _, e := range res.Entries {
		if e.ModTime == "" || e.Mode == "" {
			t.Fatalf("条目缺 mode/modTime: %+v", e)
		}
		if e.IsDir != (e.Name == "adir" || e.Name == "zdir") {
			t.Fatalf("isDir 不符: %+v", e)
		}
		if e.IsDir && e.Size != 0 {
			t.Fatalf("目录 size 应为 0: %+v", e)
		}
	}

	// all=1 含隐藏(.hidden 是文件,排在文件组内最前)
	res, err = svc.List(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 5 || res.Entries[0].Name != "adir" || res.Entries[2].Name != ".hidden" {
		t.Fatalf("all=1 排序不符: %v", res.Entries)
	}

	// 非目录 / 不存在
	filesMustErrCode(t, func() error {
		_, err := svc.List(filepath.Join(root, "a.txt"), false)
		return err
	}(), http.StatusBadRequest)
	filesMustErrCode(t, func() error {
		_, err := svc.List("/no/such/dir", false)
		return err
	}(), http.StatusNotFound)
}

func TestFilesReadContent(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	text := filepath.Join(root, "a.txt")
	filesWriteTestFile(t, text, "hello 世界", 0o644)
	res, err := svc.ReadContent(text)
	if err != nil {
		t.Fatal(err)
	}
	if res.Content != "hello 世界" || res.Binary || res.Size != int64(len("hello 世界")) || res.Path != text {
		t.Fatalf("读取结果不符: %+v", res)
	}

	// 无效 UTF-8 → 二进制 400
	bin := filepath.Join(root, "bin")
	filesWriteTestFile(t, bin, "\xff\xfe\x01", 0o644)
	filesMustErrCode(t, func() error {
		_, err := svc.ReadContent(bin)
		return err
	}(), http.StatusBadRequest)

	// NUL 字节 → 二进制 400
	nul := filepath.Join(root, "nul")
	filesWriteTestFile(t, nul, "a\x00b", 0o644)
	filesMustErrCode(t, func() error {
		_, err := svc.ReadContent(nul)
		return err
	}(), http.StatusBadRequest)

	// 超过 2MB → 400
	big := filepath.Join(root, "big.txt")
	if err := os.WriteFile(big, bytes.Repeat([]byte("a"), filesMaxTextSize+1), 0o644); err != nil {
		t.Fatal(err)
	}
	filesMustErrCode(t, func() error {
		_, err := svc.ReadContent(big)
		return err
	}(), http.StatusBadRequest)

	// 不存在 → 404;目录 → 400
	filesMustErrCode(t, func() error {
		_, err := svc.ReadContent(filepath.Join(root, "nope"))
		return err
	}(), http.StatusNotFound)
	filesMustErrCode(t, func() error {
		_, err := svc.ReadContent(root)
		return err
	}(), http.StatusBadRequest)
}

func TestFilesSaveContentPreserveMode(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	// 已存在:保留 0600
	p := filepath.Join(root, "keep.txt")
	filesWriteTestFile(t, p, "old", 0o600)
	if err := svc.SaveContent(p, "new"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("应保留原权限 0600,得到 %v", info.Mode().Perm())
	}
	got, _ := os.ReadFile(p)
	if string(got) != "new" {
		t.Fatalf("内容应更新: %q", got)
	}

	// 新文件:0644
	p2 := filepath.Join(root, "fresh.txt")
	if err := svc.SaveContent(p2, "abc"); err != nil {
		t.Fatal(err)
	}
	info, _ = os.Stat(p2)
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("新文件应为 0644,得到 %v", info.Mode().Perm())
	}

	// 父目录不存在 → 400;目标是目录 → 400
	filesMustErrCode(t, svc.SaveContent(filepath.Join(root, "no", "f"), "x"), http.StatusBadRequest)
	filesMustErrCode(t, svc.SaveContent(root, "x"), http.StatusBadRequest)
}

func TestFilesMkdirCreateRenameConflicts(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	if err := svc.Mkdir(filepath.Join(root, "d1")); err != nil {
		t.Fatal(err)
	}
	filesMustErrCode(t, svc.Mkdir(filepath.Join(root, "d1")), http.StatusBadRequest) // 已存在
	if err := svc.Create(filepath.Join(root, "f1")); err != nil {
		t.Fatal(err)
	}
	filesMustErrCode(t, svc.Create(filepath.Join(root, "f1")), http.StatusBadRequest) // 已存在
	info, _ := os.Stat(filepath.Join(root, "f1"))
	if info.Mode().Perm() != 0o644 || info.Size() != 0 {
		t.Fatalf("新文件应为空 0644: %v", info.Mode())
	}

	filesWriteTestFile(t, filepath.Join(root, "f2"), "x", 0o644)
	filesMustErrCode(t, svc.Rename(filepath.Join(root, "f1"), filepath.Join(root, "f2")), http.StatusBadRequest) // 目标已存在
	filesMustErrCode(t, svc.Rename(filepath.Join(root, "nope"), filepath.Join(root, "f3")), http.StatusNotFound)
	if err := svc.Rename(filepath.Join(root, "f1"), filepath.Join(root, "f3")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "f1")); !os.IsNotExist(err) {
		t.Fatal("原路径应消失")
	}
	if _, err := os.Stat(filepath.Join(root, "f3")); err != nil {
		t.Fatal(err)
	}

	filesMustErrCode(t, svc.Create(filepath.Join(root, "no", "f")), http.StatusBadRequest) // 父目录不存在
}

func TestFilesChmodModeParse(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()
	p := filepath.Join(root, "a.txt")
	filesWriteTestFile(t, p, "x", 0o644)

	if err := svc.Chmod([]string{p}, "0755"); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(p)
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("chmod 未生效: %v", info.Mode().Perm())
	}

	for _, bad := range []string{"abc", "999", "0o644", ""} {
		filesMustErrCode(t, svc.Chmod([]string{p}, bad), http.StatusBadRequest)
	}

	// 不存在的路径跳过,不报错
	if err := svc.Chmod([]string{filepath.Join(root, "nope")}, "0600"); err != nil {
		t.Fatalf("不存在路径应跳过: %v", err)
	}
}

func TestFilesCopyPreservePerm(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	srcDir := filepath.Join(root, "src")
	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	filesWriteTestFile(t, filepath.Join(srcDir, "run.sh"), "#!/bin/sh\n", 0o755)
	filesWriteTestFile(t, filepath.Join(srcDir, "sub", "data.txt"), "data", 0o640)

	dstDir := filepath.Join(root, "dst")
	if err := svc.Copy(srcDir, dstDir); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(dstDir, "run.sh"))
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("复制应保留权限 0755,得到 %v", info.Mode().Perm())
	}
	got, _ := os.ReadFile(filepath.Join(dstDir, "sub", "data.txt"))
	if string(got) != "data" {
		t.Fatalf("递归复制内容不符: %q", got)
	}
	info, _ = os.Stat(filepath.Join(dstDir, "sub", "data.txt"))
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("嵌套文件权限应 0640,得到 %v", info.Mode().Perm())
	}

	// 目标已存在 → 400;源不存在 → 404
	filesMustErrCode(t, svc.Copy(srcDir, dstDir), http.StatusBadRequest)
	filesMustErrCode(t, svc.Copy(filepath.Join(root, "nope"), filepath.Join(root, "x")), http.StatusNotFound)
}

func TestFilesMoveAndEXDEVFallback(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	// 同设备:直接 rename
	p := filepath.Join(root, "a.txt")
	filesWriteTestFile(t, p, "v", 0o644)
	if err := svc.Move(p, filepath.Join(root, "b.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("移动后原路径应消失")
	}

	// 跨设备:注入 EXDEV 失败,回退复制+删除
	src := filepath.Join(root, "c.txt")
	filesWriteTestFile(t, src, "cross", 0o640)
	old := filesRenameFunc
	filesRenameFunc = func(oldpath, newpath string) error {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EXDEV}
	}
	defer func() { filesRenameFunc = old }()

	dst := filepath.Join(root, "d.txt")
	if err := svc.Move(src, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("跨设备移动后原路径应删除")
	}
	got, _ := os.ReadFile(dst)
	if string(got) != "cross" {
		t.Fatalf("跨设备移动内容不符: %q", got)
	}
	info, _ := os.Stat(dst)
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("跨设备移动应保留权限: %v", info.Mode().Perm())
	}
}

func TestFilesDeleteSkipsMissing(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	keepDir := filepath.Join(root, "tree")
	if err := os.MkdirAll(filepath.Join(keepDir, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	filesWriteTestFile(t, filepath.Join(keepDir, "inner", "f"), "x", 0o644)
	victim := filepath.Join(root, "v.txt")
	filesWriteTestFile(t, victim, "v", 0o644)

	if err := svc.Delete([]string{keepDir, victim, filepath.Join(root, "missing")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keepDir); !os.IsNotExist(err) {
		t.Fatal("目录应被递归删除")
	}
	if _, err := os.Stat(victim); !os.IsNotExist(err) {
		t.Fatal("文件应被删除")
	}
}

func TestFilesTarRoundTrip(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	srcDir := filepath.Join(root, "pack")
	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	filesWriteTestFile(t, filepath.Join(srcDir, "hello.txt"), "hello tar", 0o644)
	filesWriteTestFile(t, filepath.Join(srcDir, "sub", "app.sh"), "#!/bin/sh\n", 0o755)

	dest := filepath.Join(root, "pack.tar.gz")
	if err := svc.Compress([]string{srcDir}, dest); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(dest)
	if info.Size() == 0 {
		t.Fatal("压缩包不应为空")
	}

	out := filepath.Join(root, "out")
	if err := svc.Extract(dest, out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, "pack", "hello.txt"))
	if err != nil || string(got) != "hello tar" {
		t.Fatalf("tar 往返内容不符: %q %v", got, err)
	}
	info, _ = os.Stat(filepath.Join(out, "pack", "sub", "app.sh"))
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("tar 往返应保留权限 0755,得到 %v", info.Mode().Perm())
	}

	// 多路径打包:各 path 以 basename 为根
	dest2 := filepath.Join(root, "multi.tgz")
	if err := svc.Compress([]string{filepath.Join(srcDir, "hello.txt"), filepath.Join(srcDir, "sub")}, dest2); err != nil {
		t.Fatal(err)
	}
	out2 := filepath.Join(root, "out2")
	if err := svc.Extract(dest2, out2); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"hello.txt", "sub/app.sh"} {
		if _, err := os.Stat(filepath.Join(out2, p)); err != nil {
			t.Fatalf("多路径打包缺 %s: %v", p, err)
		}
	}

	// dest 后缀不合法 → 400;paths 空 → 400;dest 在待压缩路径内 → 400
	filesMustErrCode(t, svc.Compress([]string{srcDir}, filepath.Join(root, "x.zip")), http.StatusBadRequest)
	filesMustErrCode(t, svc.Compress(nil, filepath.Join(root, "x.tar.gz")), http.StatusBadRequest)
	filesMustErrCode(t, svc.Compress([]string{srcDir}, filepath.Join(srcDir, "in.tar.gz")), http.StatusBadRequest)
}

func TestFilesZipTraversalRejected(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	// 构造含 ../evil.txt 的恶意 zip
	zpath := filepath.Join(root, "evil.zip")
	f, err := os.Create(zpath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range map[string]string{"ok.txt": "fine", "../evil.txt": "pwned", "sub/../../escape.txt": "pwned"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	dest := filepath.Join(root, "dest")
	err = svc.Extract(zpath, dest)
	if err == nil {
		t.Fatal("含路径穿越的 zip 应报错")
	}
	filesMustErrCode(t, err, http.StatusBadRequest)

	for _, escaped := range []string{
		filepath.Join(root, "evil.txt"),
		filepath.Join(root, "escape.txt"),
	} {
		if _, err := os.Stat(escaped); !os.IsNotExist(err) {
			t.Fatalf("穿越文件不应落盘: %s", escaped)
		}
	}

	// 合法 zip 正常解压
	good := filepath.Join(root, "good.zip")
	gf, _ := os.Create(good)
	gzw := zip.NewWriter(gf)
	w, _ := gzw.Create("a/b.txt")
	w.Write([]byte("zip ok"))
	gzw.Close()
	gf.Close()
	if err := svc.Extract(good, filepath.Join(root, "good-out")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "good-out", "a", "b.txt"))
	if err != nil || string(got) != "zip ok" {
		t.Fatalf("zip 解压不符: %q %v", got, err)
	}

	// 不支持的格式 → 400;不存在 → 404
	rar := filepath.Join(root, "x.rar")
	filesWriteTestFile(t, rar, "x", 0o644)
	filesMustErrCode(t, svc.Extract(rar, filepath.Join(root, "o")), http.StatusBadRequest)
	filesMustErrCode(t, svc.Extract(filepath.Join(root, "nope.zip"), filepath.Join(root, "o")), http.StatusNotFound)
}

func TestFilesSearchBounded(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()

	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	filesWriteTestFile(t, filepath.Join(root, "needle-a.txt"), "x", 0o644)
	filesWriteTestFile(t, filepath.Join(root, "sub", "NEEDLE-b.txt"), "y", 0o644)
	filesWriteTestFile(t, filepath.Join(root, "sub", "other.txt"), "z", 0o644)

	// 默认 limit,大小写不敏感
	res, err := svc.Search(root, "needle", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("期望 2 条,得到 %v", res)
	}
	if res[0].IsDir || res[0].Size != 1 || res[0].Path != filepath.Join(root, "needle-a.txt") {
		t.Fatalf("条目字段不符: %+v", res[0])
	}

	// limit 截断
	res, err = svc.Search(root, "needle", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 {
		t.Fatalf("limit=1 应只返回 1 条,得到 %v", res)
	}

	// 空 q / 不存在根
	res, _ = svc.Search(root, " ", 200)
	if len(res) != 0 {
		t.Fatalf("空 q 应返回空: %v", res)
	}
	filesMustErrCode(t, func() error {
		_, err := svc.Search("/no/such/root", "x", 200)
		return err
	}(), http.StatusNotFound)
}

func TestFilesUploadOverwrite(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()
	dir := filepath.Join(root, "up")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 构造 multipart form:file + files[]
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("dir", dir); err != nil {
		t.Fatal(err)
	}
	for _, part := range [][3]string{
		{"file", "a.txt", "v1"},
		{"files[]", "b.txt", "v2"},
		{"files[]", "c.txt", "v3"},
	} {
		w, err := mw.CreateFormFile(part[0], part[1])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(part[2])); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(bytes.NewReader(buf.Bytes()), filesTestBoundary(t, mw.FormDataContentType()))
	form, err := mr.ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	var headers []*multipart.FileHeader
	headers = append(headers, form.File["file"]...)
	headers = append(headers, form.File["files[]"]...)

	if err := svc.Upload(dir, headers); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a.txt": "v1", "b.txt": "v2", "c.txt": "v3"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s 内容不符: %q %v", name, got, err)
		}
	}
	info, _ := os.Stat(filepath.Join(dir, "a.txt"))
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("上传文件应为 0644: %v", info.Mode().Perm())
	}

	// 同名覆盖
	var buf2 bytes.Buffer
	mw2 := multipart.NewWriter(&buf2)
	w2, _ := mw2.CreateFormFile("file", "a.txt")
	w2.Write([]byte("overwritten"))
	mw2.Close()
	mr2 := multipart.NewReader(bytes.NewReader(buf2.Bytes()), filesTestBoundary(t, mw2.FormDataContentType()))
	form2, _ := mr2.ReadForm(1 << 20)
	if err := svc.Upload(dir, form2.File["file"]); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(got) != "overwritten" {
		t.Fatalf("同名应覆盖: %q", got)
	}

	// 目标目录不存在 → 400
	filesMustErrCode(t, svc.Upload(filepath.Join(root, "no"), form2.File["file"]), http.StatusBadRequest)
}

func TestFilesDownload(t *testing.T) {
	svc := NewFilesService()
	root := t.TempDir()
	p := filepath.Join(root, "dl.txt")
	filesWriteTestFile(t, p, "x", 0o644)

	clean, err := svc.Download(p)
	if err != nil || clean != p {
		t.Fatalf("下载校验失败: %q %v", clean, err)
	}
	filesMustErrCode(t, func() error {
		_, err := svc.Download(root)
		return err
	}(), http.StatusBadRequest)
	filesMustErrCode(t, func() error {
		_, err := svc.Download(filepath.Join(root, "nope"))
		return err
	}(), http.StatusNotFound)
}
