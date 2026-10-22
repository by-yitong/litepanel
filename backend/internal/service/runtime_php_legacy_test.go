package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ulikunitz/xz"

	"litepanel/internal/model"
)

// buildArMember 写入一个 ar 成员(60 字节头 + 体,体按 2 字节对齐)。
func buildArMember(out *bytes.Buffer, name string, body []byte) {
	header := make([]byte, 60)
	copy(header, fmt.Sprintf("%-16s%-12s%-6s%-6s%-8s%-10d`\n", name, "0", "0", "0", "644", len(body)))
	out.Write(header)
	out.Write(body)
	if len(body)%2 == 1 {
		out.WriteByte('\n') // 对齐填充
	}
}

// buildDataTarXz 生成 data.tar.(xz|gz) 成员体(成员列表按给定 tar 头写出)。
func buildDataTarXz(t *testing.T, members []tar.Header, contents map[string]string, compress string) []byte {
	t.Helper()
	var payload bytes.Buffer
	switch compress {
	case "gz":
		gz := gzip.NewWriter(&payload)
		writeTarMembers(t, gz, members, contents)
		gz.Close()
	default:
		xw, err := xz.NewWriter(&payload)
		if err != nil {
			t.Fatal(err)
		}
		writeTarMembers(t, xw, members, contents)
		xw.Close()
	}
	return payload.Bytes()
}

func writeTarMembers(t *testing.T, w io.WriteCloser, members []tar.Header, contents map[string]string) {
	t.Helper()
	tw := tar.NewWriter(w)
	for _, hdr := range members {
		body := contents[hdr.Name]
		hdr.Size = int64(len(body))
		if err := tw.WriteHeader(&hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
}

// buildDeb 构造最小 deb 字节流:debian-binary + control.tar.xz(应被跳过)+ data.tar.<compress>。
func buildDeb(t *testing.T, members []tar.Header, contents map[string]string, compress string) []byte {
	t.Helper()
	var out bytes.Buffer
	out.WriteString("!<arch>\n")
	buildArMember(&out, "debian-binary", []byte("2.0\n"))
	buildArMember(&out, "control.tar.xz/", buildDataTarXz(t, []tar.Header{
		{Name: "./control", Typeflag: tar.TypeReg, Mode: 0o644},
	}, map[string]string{"./control": "Package: fake\n"}, "xz"))
	buildArMember(&out, "data.tar."+compress+"/", buildDataTarXz(t, members, contents, compress))
	return out.Bytes()
}

// TestArMember ar 归档成员解析:magic 校验、成员定位、奇数体对齐填充、缺失报错。
func TestArMember(t *testing.T) {
	var out bytes.Buffer
	out.WriteString("!<arch>\n")
	buildArMember(&out, "debian-binary", []byte("2.0\n")) // 奇数体 → 验证对齐
	buildArMember(&out, "control.tar.xz/", []byte("CONTROL"))
	buildArMember(&out, "data.tar.xz/", []byte("DATA-XZ"))
	data := out.Bytes()

	for _, tc := range []struct{ name, want string }{
		{"data.tar", "DATA-XZ"},
		{"data.tar.xz", "DATA-XZ"},
		{"debian-binary", "2.0\n"},
	} {
		got, err := arMember(data, tc.name)
		if err != nil {
			t.Fatalf("arMember(%s) 失败: %v", tc.name, err)
		}
		if string(got) != tc.want {
			t.Fatalf("arMember(%s): got %q want %q", tc.name, got, tc.want)
		}
	}
	if _, err := arMember(data, "data.tar.gz"); err == nil {
		t.Fatal("缺失成员应报错")
	}
	if _, err := arMember([]byte("garbage"), "data.tar"); err == nil {
		t.Fatal("非法 magic 应报错")
	}
}

// TestExtractDeb xz 与 gz 两种 data.tar 解包:目录/文件/符号链接展开、control 跳过、路径不逃逸。
func TestExtractDeb(t *testing.T) {
	members := []tar.Header{
		{Name: "usr/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "usr/bin/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "usr/bin/php7.4", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "usr/bin/php", Typeflag: tar.TypeSymlink, Mode: 0o777, Linkname: "php7.4"},
	}
	contents := map[string]string{"usr/bin/php7.4": "#!/bin/sh\necho hi\n"}

	for _, compress := range []string{"xz", "gz"} {
		dest := t.TempDir()
		deb := buildDeb(t, members, contents, compress)
		debPath := filepath.Join(t.TempDir(), "pkg.deb")
		if err := os.WriteFile(debPath, deb, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := ExtractDeb(debPath, dest); err != nil {
			t.Fatalf("ExtractDeb(%s) 失败: %v", compress, err)
		}
		body, err := os.ReadFile(filepath.Join(dest, "usr", "bin", "php7.4"))
		if err != nil || string(body) != contents["usr/bin/php7.4"] {
			t.Fatalf("xz 成员应按原路径展开(%s): %q err=%v", compress, body, err)
		}
		link, err := os.Readlink(filepath.Join(dest, "usr", "bin", "php"))
		if err != nil || link != "php7.4" {
			t.Fatalf("符号链接应展开(%s): %q err=%v", compress, link, err)
		}
		if _, err := os.Stat(filepath.Join(dest, "control")); !os.IsNotExist(err) {
			t.Fatalf("control 成员不应解到 dest(%s)", compress)
		}
	}
}

// TestExtractDebPathTraversal 恶意成员名含 .. 时不逃逸出 dest。
func TestExtractDebPathTraversal(t *testing.T) {
	members := []tar.Header{
		{Name: "../escape.txt", Typeflag: tar.TypeReg, Mode: 0o644},
	}
	contents := map[string]string{"../escape.txt": "bad"}
	dest := t.TempDir()
	deb := buildDeb(t, members, contents, "xz")
	debPath := filepath.Join(t.TempDir(), "evil.deb")
	if err := os.WriteFile(debPath, deb, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ExtractDeb(debPath, dest); err != nil {
		t.Fatalf("ExtractDeb 失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "escape.txt")); !os.IsNotExist(err) {
		t.Fatal("成员不应逃逸到 dest 之外")
	}
	// 被清洗进 dest 根(Clean("/"+name) 消解 ..)
	if _, err := os.Stat(filepath.Join(dest, "escape.txt")); err != nil {
		t.Fatalf("清洗后的成员应落在 dest 内: %v", err)
	}
}

// TestPHPLegacyDebURLs 双 arch 的 deb 下载地址映射。
func TestPHPLegacyDebURLs(t *testing.T) {
	amd64 := phpLegacyDebURLs("amd64")
	if len(amd64) != 9 {
		t.Fatalf("应为 9 个 deb,实际 %d", len(amd64))
	}
	wantAMD := []string{
		"http://archive.ubuntu.com/ubuntu/pool/main/p/php7.4/php7.4-cli_7.4.3-4ubuntu2.29_amd64.deb",
		"http://archive.ubuntu.com/ubuntu/pool/universe/p/php7.4/php7.4-fpm_7.4.3-4ubuntu2.29_amd64.deb",
		"http://archive.ubuntu.com/ubuntu/pool/main/p/php7.4/php7.4-common_7.4.3-4ubuntu2.29_amd64.deb",
		"http://archive.ubuntu.com/ubuntu/pool/main/p/php7.4/php7.4-mysql_7.4.3-4ubuntu1_amd64.deb",
		"http://archive.ubuntu.com/ubuntu/pool/universe/p/php7.4/php7.4-mbstring_7.4.3-4ubuntu2.29_amd64.deb",
		"http://archive.ubuntu.com/ubuntu/pool/main/o/openssl/libssl1.1_1.1.1f-1ubuntu2.24_amd64.deb",
		"http://archive.ubuntu.com/ubuntu/pool/main/libs/libsodium/libsodium23_1.0.18-1_amd64.deb",
		"http://archive.ubuntu.com/ubuntu/pool/main/a/apparmor/libapparmor1_2.13.3-7ubuntu5_amd64.deb",
		"http://archive.ubuntu.com/ubuntu/pool/main/m/mysql-8.0/libmysqlclient21_8.0.19-0ubuntu5_amd64.deb",
	}
	for i := range amd64 {
		if amd64[i] != wantAMD[i] {
			t.Fatalf("amd64[%d]:\n got %s\nwant %s", i, amd64[i], wantAMD[i])
		}
	}

	arm64 := phpLegacyDebURLs("arm64")
	if len(arm64) != 9 {
		t.Fatalf("arm64 应为 9 个 deb,实际 %d", len(arm64))
	}
	if arm64[0] != "http://ports.ubuntu.com/ubuntu/pool/main/p/php7.4/php7.4-cli_7.4.3-4ubuntu2.29_arm64.deb" {
		t.Fatalf("arm64[0] 不符: %s", arm64[0])
	}
	if arm64[5] != "http://ports.ubuntu.com/ubuntu/pool/main/o/openssl/libssl1.1_1.1.1f-1ubuntu2.24_arm64.deb" {
		t.Fatalf("arm64[5] 不符: %s", arm64[5])
	}
	if arm64[6] != "http://ports.ubuntu.com/ubuntu/pool/main/libs/libsodium/libsodium23_1.0.18-1_arm64.deb" {
		t.Fatalf("arm64[6](无 arch 差异的包名也应带 arm64 后缀)不符: %s", arm64[6])
	}
}

// TestPHPLegacyINIAndWrapper php.ini 扩展顺序与包装脚本内容(LD_LIBRARY_PATH/PHPRC/双 arch libdir)。
func TestPHPLegacyINIAndWrapper(t *testing.T) {
	dest := "/opt/litepanel/runtimes/php/7.4"
	ini := phpLegacyINI(dest)
	wantINI := "extension_dir=\"/opt/litepanel/runtimes/php/7.4/rootfs/usr/lib/php/20190902\"\n" +
		"extension=mysqlnd.so\n" +
		"extension=pdo.so\n" +
		"extension=pdo_mysql.so\n" +
		"extension=mysqli.so\n" +
		"extension=mbstring.so\n"
	if ini != wantINI {
		t.Fatalf("php.ini 不符:\n--- got ---\n%s\n--- want ---\n%s", ini, wantINI)
	}

	// pdo_mysql 必须在 pdo 之后(顺序校验)
	if strings.Index(ini, "extension=pdo_mysql.so") < strings.Index(ini, "extension=pdo.so") {
		t.Fatal("pdo_mysql 必须在 pdo 之后加载")
	}

	wrapper := phpLegacyWrapper(dest, "amd64", "usr/bin/php7.4")
	wantWrapper := "#!/bin/sh\n" +
		"export LD_LIBRARY_PATH=\"/opt/litepanel/runtimes/php/7.4/rootfs/usr/lib/x86_64-linux-gnu\"\n" +
		"export PHPRC=\"/opt/litepanel/runtimes/php/7.4/php.ini\"\n" +
		"exec \"/opt/litepanel/runtimes/php/7.4/rootfs/usr/bin/php7.4\" \"$@\"\n"
	if wrapper != wantWrapper {
		t.Fatalf("php 包装脚本不符:\n--- got ---\n%s\n--- want ---\n%s", wrapper, wantWrapper)
	}

	// arm64 libdir 后缀切换
	arm := phpLegacyWrapper(dest, "arm64", "usr/sbin/php-fpm7.4")
	if !strings.Contains(arm, "/rootfs/usr/lib/aarch64-linux-gnu\"") ||
		!strings.Contains(arm, "exec \"/opt/litepanel/runtimes/php/7.4/rootfs/usr/sbin/php-fpm7.4\" \"$@\"") {
		t.Fatalf("arm64 php-fpm 包装脚本不符:\n%s", arm)
	}
}

// withFakeLegacyDebServer 下发 9 个同一假 deb(内含可执行 php7.4 脚本),返回下载地址列表。
func withFakeLegacyDebServer(t *testing.T, phpOutput string) []string {
	t.Helper()
	members := []tar.Header{
		{Name: "usr/bin/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "usr/sbin/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "usr/bin/php7.4", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "usr/sbin/php-fpm7.4", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "usr/lib/php/20190902/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "usr/lib/php/20190902/mysqlnd.so", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "usr/lib/x86_64-linux-gnu/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "usr/lib/x86_64-linux-gnu/libssl.so.1.1", Typeflag: tar.TypeReg, Mode: 0o644},
	}
	contents := map[string]string{
		"usr/bin/php7.4":                         "#!/bin/sh\necho '" + phpOutput + "'\n",
		"usr/sbin/php-fpm7.4":                    "#!/bin/sh\necho 'PHP 7.4.33 (fpm-FPM)'\n",
		"usr/lib/php/20190902/mysqlnd.so":        "fake-so",
		"usr/lib/x86_64-linux-gnu/libssl.so.1.1": "fake-so",
	}
	deb := buildDeb(t, members, contents, "xz")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.debian.binary-package")
		_, _ = w.Write(deb)
	}))
	t.Cleanup(ts.Close)
	urls := make([]string, 9)
	for i := range urls {
		urls[i] = ts.URL + "/deb" + fmt.Sprint(i)
	}
	return urls
}

// withLegacyDebURLs 注入 deb 地址列表(替换包级变量)。
func withLegacyDebURLs(t *testing.T, urls []string) {
	t.Helper()
	orig := phpLegacyDebURLs
	phpLegacyDebURLs = func(arch string) []string { return urls }
	t.Cleanup(func() { phpLegacyDebURLs = orig })
}

// TestInstallPHPLegacyTask 完整安装任务(假 deb 服务器):逐包下载解包 → php.ini/包装脚本生成
// → php -v 校验输出含 PHP 7.4 → ready + 首版本默认 + symlink。
func TestInstallPHPLegacyTask(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withTempUsrLocalBin(t) // /usr/local/bin 重定向到临时目录(测试环境不可写)
	withLegacyDebURLs(t, withFakeLegacyDebServer(t, "PHP 7.4.33 (cli)"))

	rt, task, err := rs.Create(nil, "php", "7.4", "")
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	info := waitTaskStatus(t, rs.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("安装任务应成功: %s, err=%s", info.Status, info.Err)
	}

	dest := rs.installPath("php", "7.4")
	// rootfs 展开
	body, err := os.ReadFile(filepath.Join(dest, "rootfs", "usr", "bin", "php7.4"))
	if err != nil || !strings.HasPrefix(string(body), "#!/bin/sh") {
		t.Fatalf("rootfs/usr/bin/php7.4 应已展开: %v", err)
	}
	// php.ini 与包装脚本内容(引用最终安装路径)
	ini, err := os.ReadFile(filepath.Join(dest, "php.ini"))
	if err != nil || string(ini) != phpLegacyINI(dest) {
		t.Fatalf("php.ini 内容不符: %q err=%v", ini, err)
	}
	for _, w := range []struct{ name, target string }{{"php", "usr/bin/php7.4"}, {"php-fpm", "usr/sbin/php-fpm7.4"}} {
		script, err := os.ReadFile(filepath.Join(dest, "bin", w.name))
		if err != nil || string(script) != phpLegacyWrapper(dest, runtime.GOARCH, w.target) {
			t.Fatalf("%s 包装脚本不符: %q err=%v", w.name, script, err)
		}
		if info, err := os.Stat(filepath.Join(dest, "bin", w.name)); err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("%s 应为 0755: %v", w.name, err)
		}
	}
	// 记录与默认 symlink
	latest, err := rs.Get(rt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Status != model.RuntimeStatusReady || !latest.IsDefault || latest.BinPath != filepath.Join(dest, "bin", "php") {
		t.Fatalf("安装后记录不符: %+v", latest)
	}
	if link, err := os.Readlink(rs.binLink("php")); err != nil || link != latest.BinPath {
		t.Fatalf("默认 symlink 不符: %v", err)
	}
	// 任务日志含版本校验输出
	logData, err := os.ReadFile(rs.Tasks.LogPath(task.ID))
	if err != nil || !strings.Contains(string(logData), "PHP 7.4.33") {
		t.Fatalf("任务日志应含 php -v 输出: %v", err)
	}
}

// TestInstallPHPLegacyBadVersion php -v 输出不含 PHP 7.4 → 任务失败,记录 error。
func TestInstallPHPLegacyBadVersion(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	withLegacyDebURLs(t, withFakeLegacyDebServer(t, "PHP 8.0.30 (cli)"))

	rt, task, err := rs.Create(nil, "php", "7.4", "")
	if err != nil {
		t.Fatalf("创建安装任务失败: %v", err)
	}
	info := waitTaskStatus(t, rs.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusFailed {
		t.Fatalf("版本校验失败的任务应为 failed: %s", info.Status)
	}
	if !strings.Contains(info.Err, "PHP 7.4") {
		t.Fatalf("错误信息应提及 PHP 7.4: %q", info.Err)
	}
	latest, err := rs.Get(rt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Status != model.RuntimeStatusError || latest.Message == "" {
		t.Fatalf("失败应回写 error + message: %+v", latest)
	}
}
