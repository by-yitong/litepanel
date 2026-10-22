package service

// 安全回归测试(reviewer P0/P1 修复):
// 1. tar/zip 解压跳过符号链接条目,杜绝 Linkname 指向 dest 外的穿越;
// 2. 解压目标被预置符号链接占用时拒绝覆盖;
// 3. Delete 拒绝对顶层系统目录的递归删除。

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// filesWriteTarGz 构造内存 tar.gz(支持符号链接条目)。
func filesWriteTarGz(t *testing.T, entries []tar.Header, bodies map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, hdr := range entries {
		body := bodies[hdr.Name]
		hdr.Size = int64(len(body))
		if err := tw.WriteHeader(&hdr); err != nil {
			t.Fatalf("写 tar 头失败: %v", err)
		}
		if body != "" {
			if _, err := tw.Write([]byte(body)); err != nil {
				t.Fatalf("写 tar 体失败: %v", err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("关闭 tar 失败: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("关闭 gzip 失败: %v", err)
	}
	path := filepath.Join(t.TempDir(), "test.tar.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("写临时文件失败: %v", err)
	}
	return path
}

func TestFilesExtractTarSkipsSymlinkEntries(t *testing.T) {
	s := NewFilesService()
	dest := t.TempDir()
	src := filesWriteTarGz(t, []tar.Header{
		{Name: "evil", Typeflag: tar.TypeSymlink, Linkname: "/tmp/files-pwn-target"},
		{Name: "evil/pwned.txt", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "normal.txt", Typeflag: tar.TypeReg, Mode: 0o644},
	}, map[string]string{"evil/pwned.txt": "pwn", "normal.txt": "ok"})

	if err := s.Extract(src, dest); err != nil {
		t.Fatalf("解压失败: %v", err)
	}
	// 符号链接条目被跳过:evil 只能是后续条目 MkdirAll 出来的普通目录,而非链接;
	// 穿越目标不被创建即证明没有经链接写出 dest 外
	if info, err := os.Lstat(filepath.Join(dest, "evil")); err == nil && info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("符号链接条目应被跳过,但 %s/evil 是符号链接", dest)
	}
	if _, err := os.Stat("/tmp/files-pwn-target"); !os.IsNotExist(err) {
		t.Fatalf("穿越目标不应被创建")
	}
	data, err := os.ReadFile(filepath.Join(dest, "normal.txt"))
	if err != nil || string(data) != "ok" {
		t.Fatalf("常规条目应正常解压: %v %q", err, data)
	}
}

func TestFilesExtractRejectsSymlinkOccupiedTarget(t *testing.T) {
	s := NewFilesService()
	dest := t.TempDir()
	// 预置符号链接劫持解压目标
	if err := os.Symlink("/tmp/files-occupied-target", filepath.Join(dest, "trap.txt")); err != nil {
		t.Fatalf("预置符号链接失败: %v", err)
	}
	src := filesWriteTarGz(t, []tar.Header{
		{Name: "trap.txt", Typeflag: tar.TypeReg, Mode: 0o644},
	}, map[string]string{"trap.txt": "data"})

	if err := s.Extract(src, dest); err == nil {
		t.Fatalf("目标被符号链接占用时应拒绝解压")
	}
	if _, err := os.Stat("/tmp/files-occupied-target"); !os.IsNotExist(err) {
		t.Fatalf("不应经预置链接写出 dest 外文件")
	}
}

func TestFilesDeleteCriticalRootRejected(t *testing.T) {
	s := NewFilesService()
	for _, root := range []string{"/", "/etc", "/usr", "/var", "/home"} {
		if err := s.Delete([]string{root}); err == nil {
			t.Fatalf("删除顶层系统目录 %s 应被拒绝", root)
		}
	}
	// 子路径不受限
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	if err := s.Delete([]string{sub}); err != nil {
		t.Fatalf("删除普通子目录不应被拒: %v", err)
	}
}
