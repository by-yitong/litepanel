package utils

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// buildTarGzFixture 构造带唯一顶层目录的 tar.gz 测试包。
func buildTarGzFixture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	writeEntry := func(name string, mode int64, content string) {
		hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry("topdir/", 0o755, "")
	writeEntry("topdir/a.txt", 0o644, "hello")
	writeEntry("topdir/sub/", 0o755, "")
	writeEntry("topdir/sub/b.txt", 0o644, "world")

	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestExtractTarGzStrip1(t *testing.T) {
	dest := t.TempDir()
	if err := ExtractTarGzStrip1(buildTarGzFixture(t), dest); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		filepath.Join(dest, "a.txt"):        "hello",
		filepath.Join(dest, "sub", "b.txt"): "world",
	} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", name, err)
		}
		if string(data) != want {
			t.Fatalf("%s 内容不符: %q", name, data)
		}
	}
	// 顶层目录不应存在
	if _, err := os.Stat(filepath.Join(dest, "topdir")); !os.IsNotExist(err) {
		t.Fatal("顶层目录应被去掉")
	}
}

func TestExtractTarGzInvalid(t *testing.T) {
	if err := ExtractTarGzStrip1(bytes.NewReader([]byte("not a tar.gz")), t.TempDir()); err == nil {
		t.Fatal("非法数据应报错")
	}
}

func TestTailLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.log")
	content := ""
	for i := 1; i <= 100; i++ {
		content += strconv.Itoa(i) + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	lines, err := TailLines(path, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"98", "99", "100"}
	if len(lines) != 3 || lines[0] != "98" || lines[2] != "100" {
		t.Fatalf("tail 结果不符: %v (want %v)", lines, want)
	}
	// 不存在的文件
	lines, err = TailLines(filepath.Join(dir, "none.log"), 10)
	if err != nil || len(lines) != 0 {
		t.Fatalf("不存在文件应返回空: %v %v", lines, err)
	}
}

func TestReadFrom(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "y.log")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, off, err := ReadFrom(path, 0)
	if err != nil || string(data) != "abc" || off != 3 {
		t.Fatalf("ReadFrom 结果不符: %q %d %v", data, off, err)
	}
	// 无新增
	data, off, err = ReadFrom(path, 3)
	if err != nil || data != nil || off != 3 {
		t.Fatalf("无新增时结果不符: %v %d %v", data, off, err)
	}
}
