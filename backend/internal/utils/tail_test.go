package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTailFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.log")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTailLinesEdgeCases(t *testing.T) {
	// 不存在 / 空文件 → 空切片
	if lines, err := TailLines(filepath.Join(t.TempDir(), "nope.log"), 10); err != nil || len(lines) != 0 {
		t.Fatalf("不存在文件应空: %v %v", lines, err)
	}
	if lines, err := TailLines(writeTailFile(t, ""), 10); err != nil || len(lines) != 0 {
		t.Fatalf("空文件应空: %v %v", lines, err)
	}
	// 无结尾换行 / CRLF
	lines, err := TailLines(writeTailFile(t, "a\r\nb\r\nc"), 2)
	if err != nil || strings.Join(lines, ",") != "b,c" {
		t.Fatalf("CRLF tail 不符: %v %v", lines, err)
	}
	// n 大于总行数 → 全部
	lines, err = TailLines(writeTailFile(t, "a\nb\n"), 100)
	if err != nil || strings.Join(lines, ",") != "a,b" {
		t.Fatalf("全量 tail 不符: %v %v", lines, err)
	}
}

// TestTailLinesLargeFile 大文件只取尾部:跨多个 64K 块仍返回正确末尾行。
func TestTailLinesLargeFile(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 50000; i++ {
		fmt.Fprintf(&b, "line-%06d %s\n", i, strings.Repeat("x", 40))
	}
	lines, err := TailLines(writeTailFile(t, b.String()), 3)
	if err != nil || len(lines) != 3 {
		t.Fatalf("大文件 tail 应 3 行: %v %v", lines, err)
	}
	for i, want := range []string{"line-049997", "line-049998", "line-049999"} {
		if !strings.HasPrefix(lines[i], want) {
			t.Fatalf("第 %d 行应以 %s 开头: %q", i, want, lines[i])
		}
	}
}
