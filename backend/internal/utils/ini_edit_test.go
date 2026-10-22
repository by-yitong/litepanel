package utils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTempIni 落盘临时 ini 文件,返回路径。
func writeTempIni(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "php.ini")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestIniUpsertReplace 已有键:替换值,注释/空行/其他行原样保留。
func TestIniUpsertReplace(t *testing.T) {
	original := "; head comment\nmemory_limit = 128M\nupload_max_filesize = 2M ; inline\n\n; tail\n"
	path := writeTempIni(t, original)
	if err := IniUpsert(path, "memory_limit", "512M"); err != nil {
		t.Fatalf("IniUpsert 失败: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "; head comment\nmemory_limit = 512M\nupload_max_filesize = 2M ; inline\n\n; tail\n"
	if string(data) != want {
		t.Fatalf("内容不符:\n--- got ---\n%q\n--- want ---\n%q", data, want)
	}
}

// TestIniUpsertAppend 键不存在:文件尾追加,原有内容(含缺尾换行场景)不动。
func TestIniUpsertAppend(t *testing.T) {
	// 带结尾换行
	path := writeTempIni(t, "; c\nmemory_limit = 128M\n")
	if err := IniUpsert(path, "max_execution_time", "30"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	want := "; c\nmemory_limit = 128M\nmax_execution_time = 30\n"
	if string(data) != want {
		t.Fatalf("带尾换行追加不符:\n--- got ---\n%q\n--- want ---\n%q", data, want)
	}

	// 不带结尾换行(先补再追加)
	path = writeTempIni(t, "memory_limit = 128M")
	if err := IniUpsert(path, "max_execution_time", "60"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	want = "memory_limit = 128M\nmax_execution_time = 60\n"
	if string(data) != want {
		t.Fatalf("缺尾换行追加不符:\n--- got ---\n%q\n--- want ---\n%q", data, want)
	}

	// 空文件
	path = writeTempIni(t, "")
	if err := IniUpsert(path, "memory_limit", "256M"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if string(data) != "memory_limit = 256M\n" {
		t.Fatalf("空文件追加不符: %q", data)
	}
}

// TestIniUpsertDedup 同名激活键多于一处:保留第一处并替换值,其余删除;
// 注释掉的同名行不算激活键,原样保留。
func TestIniUpsertDedup(t *testing.T) {
	original := "memory_limit = 128M\n; memory_limit = 64M\nfoo = 1\nmemory_limit=256M\n  memory_limit =  512M  \n"
	path := writeTempIni(t, original)
	if err := IniUpsert(path, "memory_limit", "1024M"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	want := "memory_limit = 1024M\n; memory_limit = 64M\nfoo = 1\n"
	if string(data) != want {
		t.Fatalf("去重不符:\n--- got ---\n%q\n--- want ---\n%q", data, want)
	}
}

// TestIniUpsertMissingFile 文件不存在时返回错误(创建由调用方负责)。
func TestIniUpsertMissingFile(t *testing.T) {
	if err := IniUpsert(filepath.Join(t.TempDir(), "nope.ini"), "a", "b"); err == nil {
		t.Fatal("文件缺失应报错")
	}
}

// TestIniRemove 删除激活键行,保留注释;键不存在为 no-op;文件缺失报错。
func TestIniRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "php.ini")
	content := "; head\nmemory_limit = 128M\n; memory_limit = 64M\ndisable_functions = foo,bar\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := IniRemove(path, "disable_functions"); err != nil {
		t.Fatalf("IniRemove 失败: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "; head\nmemory_limit = 128M\n; memory_limit = 64M\n"; string(data) != want {
		t.Fatalf("删除结果不符:\n got %q\nwant %q", data, want)
	}
	if err := IniRemove(path, "not_present"); err != nil {
		t.Fatalf("键不存在应为 no-op: %v", err)
	}
	if err := IniRemove(filepath.Join(t.TempDir(), "nope.ini"), "a"); err == nil {
		t.Fatal("文件缺失应报错")
	}
}

// TestIniRemoveMatching 仅删「激活 key 行且值包含子串」的行:其他 extension 行与
// 注释行保留;键不匹配或无匹配为 no-op;文件缺失报错。
func TestIniRemoveMatching(t *testing.T) {
	path := filepath.Join(t.TempDir(), "php.ini")
	content := "; head\n" +
		"extension = pdo.so\n" +
		"extension = redis.so\n" +
		"zend_extension = xdebug.so\n" +
		"; extension = redis-commented.so\n" +
		"memory_limit = 128M\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	// 删对:仅删激活的 redis.so 行(extension 键),其余保留
	if err := IniRemoveMatching(path, "extension", "redis.so"); err != nil {
		t.Fatalf("IniRemoveMatching 失败: %v", err)
	}
	data, _ := os.ReadFile(path)
	want := "; head\nextension = pdo.so\nzend_extension = xdebug.so\n; extension = redis-commented.so\nmemory_limit = 128M\n"
	if string(data) != want {
		t.Fatalf("删除结果不符:\n--- got ---\n%q\n--- want ---\n%q", data, want)
	}

	// zend_extension 键同样命中
	if err := IniRemoveMatching(path, "zend_extension", "xdebug.so"); err != nil {
		t.Fatalf("IniRemoveMatching 失败: %v", err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "xdebug.so") {
		t.Fatalf("zend_extension 行应已删除: %q", data)
	}

	// 无匹配行 → no-op;键不存在 → no-op
	if err := IniRemoveMatching(path, "extension", "redis.so"); err != nil {
		t.Fatalf("无匹配应为 no-op: %v", err)
	}
	if err := IniRemoveMatching(path, "not_present", "x.so"); err != nil {
		t.Fatalf("键不存在应为 no-op: %v", err)
	}

	if err := IniRemoveMatching(filepath.Join(t.TempDir(), "nope.ini"), "extension", "a.so"); err == nil {
		t.Fatal("文件缺失应报错")
	}
}

// TestParseIniValues 解析:同名键取最后一处;行内注释与成对引号剥离;
// 注释行/分节头/非赋值行忽略;注释中的分号(save_path 多路径)不误切。
func TestParseIniValues(t *testing.T) {
	raw := `[PHP]
; memory_limit = 1M
memory_limit = 128M ; inline comment
upload_max_filesize = "2G"
session.save_path = "1;/tmp/sessions"
opcache.enable=1
disable_functions = exec, system , proc_open
`
	values := ParseIniValues(raw)
	want := map[string]string{
		"memory_limit":        "128M",
		"upload_max_filesize": "2G",
		"session.save_path":   "1;/tmp/sessions",
		"opcache.enable":      "1",
		"disable_functions":   "exec, system , proc_open",
	}
	for k, v := range want {
		if values[k] != v {
			t.Fatalf("key %s = %q, want %q", k, values[k], v)
		}
	}
	if _, ok := values["notexist"]; ok {
		t.Fatal("不存在的键不应出现")
	}
}
