package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// withSourceURL 临时替换远程版本源 URL。
func withSourceURL(t *testing.T, name, url string) {
	t.Helper()
	old := remoteVersionURLs[name]
	remoteVersionURLs[name] = url
	t.Cleanup(func() { remoteVersionURLs[name] = old })
}

func serveFixture(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestParseNodeVersions(t *testing.T) {
	srv := serveFixture(t, `[{"version":"v22.11.0"},{"version":"v20.18.1"},{"version":"v18.20.4"}]`)
	withSourceURL(t, "node", srv.URL)
	got, err := FetchRemoteVersions(context.Background(), srv.Client(), "node")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"22.11.0", "20.18.1", "18.20.4"}
	if len(got) != len(want) {
		t.Fatalf("结果不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("结果不符: %v", got)
		}
	}
}

func TestParseGoVersions(t *testing.T) {
	srv := serveFixture(t, `[{"version":"go1.26.0"},{"version":"go1.25.4"},{"version":"go1.24rc2"},{"version":"go1.23beta1"},{"version":"go1.22.5"}]`)
	withSourceURL(t, "go", srv.URL)
	got, err := FetchRemoteVersions(context.Background(), srv.Client(), "go")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"1.26.0", "1.25.4", "1.22.5"}
	if len(got) != len(want) {
		t.Fatalf("结果不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("结果不符: %v", got)
		}
	}
}

func TestParseJavaVersions(t *testing.T) {
	srv := serveFixture(t, `{"available_releases":[8,11,17,21,22],"most_recent_feature_release":22}`)
	withSourceURL(t, "java", srv.URL)
	got, err := FetchRemoteVersions(context.Background(), srv.Client(), "java")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"jdk-22", "jdk-21", "jdk-17", "jdk-11", "jdk-8"}
	if len(got) != len(want) {
		t.Fatalf("结果不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("结果不符: %v", got)
		}
	}
}

func TestParsePythonVersions(t *testing.T) {
	srv := serveFixture(t, `{"assets":[
		{"name":"cpython-3.12.2+20241016-x86_64-unknown-linux-gnu-install_only.tar.gz","browser_download_url":"https://example.com/a.tar.gz"},
		{"name":"cpython-3.12.2+20241016-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz","browser_download_url":"https://example.com/b.tar.gz"},
		{"name":"cpython-3.12.2+20241016-aarch64-unknown-linux-gnu-install_only.tar.gz","browser_download_url":"https://example.com/c.tar.gz"},
		{"name":"cpython-3.11.9+20240415-x86_64-unknown-linux-gnu-install_only.tar.gz","browser_download_url":"https://example.com/d.tar.gz"},
		{"name":"cpython-3.10.14+20240415-x86_64-unknown-linux-gnu-install_only.tar.gz","browser_download_url":"https://example.com/e.tar.gz"},
		{"name":"somelogfile.txt","browser_download_url":"https://example.com/f"}
	]}`)
	withSourceURL(t, "python", srv.URL)
	got, err := FetchRemoteVersions(context.Background(), srv.Client(), "python")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"3.12.2", "3.11.9", "3.10.14"}
	if len(got) != len(want) {
		t.Fatalf("结果不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("结果不符: %v", got)
		}
	}
}

// TestParsePHPVersions static-php.dev 分发列表:x86_64 样本解析、arm64 过滤、降序去重与上限。
func TestParsePHPVersions(t *testing.T) {
	// 样本取自真实分发列表结构(含目录、README、cli/macos/micro 包与重复版本)
	fixture := `[
		{"is_dir":true,"name":"license/"},
		{"name":"README.txt"},
		{"name":"build-extensions.json"},
		{"name":"php-8.4.8-cli-linux-x86_64.tar.gz"},
		{"name":"php-8.4.8-fpm-linux-x86_64.tar.gz"},
		{"name":"php-8.4.8-fpm-linux-aarch64.tar.gz"},
		{"name":"php-8.4.8-fpm-macos-x86_64.tar.gz"},
		{"name":"php-8.4.8-micro-linux-x86_64.tar.gz"},
		{"name":"php-8.3.21-fpm-linux-x86_64.tar.gz"},
		{"name":"php-8.3.21-fpm-linux-aarch64.tar.gz"},
		{"name":"php-8.2.30-fpm-linux-x86_64.tar.gz"}
	]`
	srv := serveFixture(t, fixture)
	withSourceURL(t, "php", srv.URL)

	// FetchRemoteVersions 按本机 arch 过滤(测试机 amd64 → x86_64),头部固定加入 legacy "7.4"
	got, err := FetchRemoteVersions(context.Background(), srv.Client(), "php")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{phpLegacyVersion, "8.4.8", "8.3.21", "8.2.30"}
	if len(got) != len(want) {
		t.Fatalf("x86_64 结果不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("x86_64 结果不符: %v", got)
		}
	}

	// arm64 → legacy 7.4 头部 + 仅保留 aarch64 资产版本
	got, err = parsePHPVersions([]byte(fixture), "arm64")
	if err != nil {
		t.Fatal(err)
	}
	wantArm := []string{phpLegacyVersion, "8.4.8", "8.3.21"}
	if len(got) != len(wantArm) || got[0] != wantArm[0] || got[1] != wantArm[1] {
		t.Fatalf("arm64 过滤结果不符: %v", got)
	}

	// 降序去重 + ≤50 上限(同一版本 cli/fpm 双资产只计一次);legacy 7.4 不挤掉 8.x 条目,
	// 上限放宽为 maxRemoteVersions+1
	var sb strings.Builder
	sb.WriteString("[")
	for i := 0; i < 60; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(fmt.Sprintf(`{"name":"php-8.0.%d-fpm-linux-x86_64.tar.gz"}`, i))
		sb.WriteString(fmt.Sprintf(`,{"name":"php-8.0.%d-cli-linux-x86_64.tar.gz"}`, i))
	}
	sb.WriteString("]")
	got, err = parsePHPVersions([]byte(sb.String()), "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != maxRemoteVersions+1 {
		t.Fatalf("应截断到 %d 个(legacy 7.4 + %d 条 8.x),实际 %d", maxRemoteVersions+1, maxRemoteVersions, len(got))
	}
	if got[0] != phpLegacyVersion || got[1] != "8.0.59" || got[2] != "8.0.58" {
		t.Fatalf("应为 legacy 头部 + 降序排列: %v", got[:3])
	}
}

func TestPHPDownloadURL(t *testing.T) {
	cases := []struct{ version, arch, kind, want string }{
		{"8.4.8", "amd64", "cli", "https://dl.static-php.dev/static-php-cli/common/php-8.4.8-cli-linux-x86_64.tar.gz"},
		{"8.4.8", "amd64", "fpm", "https://dl.static-php.dev/static-php-cli/common/php-8.4.8-fpm-linux-x86_64.tar.gz"},
		{"8.4.8", "arm64", "fpm", "https://dl.static-php.dev/static-php-cli/common/php-8.4.8-fpm-linux-aarch64.tar.gz"},
	}
	for _, tc := range cases {
		if got := PHPDownloadURL(tc.version, tc.arch, tc.kind); got != tc.want {
			t.Fatalf("PHPDownloadURL(%s,%s,%s):\n got %s\nwant %s", tc.version, tc.arch, tc.kind, got, tc.want)
		}
	}
}

func TestFetchRemoteVersionsUnsupported(t *testing.T) {
	if _, err := FetchRemoteVersions(context.Background(), nil, "ruby"); err == nil {
		t.Fatal("不支持的环境应报错")
	}
}

func TestPythonAssetURL(t *testing.T) {
	srv := serveFixture(t, `{"assets":[
		{"name":"cpython-3.12.2+20241016-x86_64-unknown-linux-gnu-install_only.tar.gz","browser_download_url":"https://example.com/x64.tar.gz"},
		{"name":"cpython-3.12.2+20241016-aarch64-unknown-linux-gnu-install_only.tar.gz","browser_download_url":"https://example.com/arm.tar.gz"}
	]}`)
	withSourceURL(t, "python", srv.URL)
	ctx := context.Background()
	url, err := PythonAssetURL(ctx, srv.Client(), "3.12.2", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://example.com/x64.tar.gz" {
		t.Fatalf("x86_64 资产地址不符: %s", url)
	}
	url, err = PythonAssetURL(ctx, srv.Client(), "3.12.2", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://example.com/arm.tar.gz" {
		t.Fatalf("aarch64 资产地址不符: %s", url)
	}
	if _, err := PythonAssetURL(ctx, srv.Client(), "3.9.0", "amd64"); err == nil {
		t.Fatal("不存在的版本应报错")
	}
}

func TestDownloadURL(t *testing.T) {
	cases := []struct {
		name, version, arch, want string
	}{
		{"node", "22.11.0", "amd64", "https://nodejs.org/dist/v22.11.0/node-v22.11.0-linux-x64.tar.gz"},
		{"node", "20.18.1", "arm64", "https://nodejs.org/dist/v20.18.1/node-v20.18.1-linux-arm64.tar.gz"},
		{"go", "1.26.0", "amd64", "https://go.dev/dl/go1.26.0.linux-amd64.tar.gz"},
		{"go", "1.26.0", "arm64", "https://go.dev/dl/go1.26.0.linux-arm64.tar.gz"},
		{"java", "jdk-21", "amd64", "https://api.adoptium.net/v3/binary/latest/21/ga/linux/x64/jdk/hotspot/normal/eclipse"},
		{"java", "jdk-17", "arm64", "https://api.adoptium.net/v3/binary/latest/17/ga/linux/aarch64/jdk/hotspot/normal/eclipse"},
	}
	for _, tc := range cases {
		got, err := DownloadURL(tc.name, tc.version, tc.arch)
		if err != nil {
			t.Fatalf("%s %s %s: %v", tc.name, tc.version, tc.arch, err)
		}
		if got != tc.want {
			t.Fatalf("%s %s %s:\n got %s\nwant %s", tc.name, tc.version, tc.arch, got, tc.want)
		}
	}
	if _, err := DownloadURL("python", "3.12.2", "amd64"); err == nil || !strings.Contains(err.Error(), "release") {
		t.Fatalf("python 应提示走 release 解析: %v", err)
	}
	if _, err := DownloadURL("ruby", "1.0", "amd64"); err == nil {
		t.Fatal("不支持的环境应报错")
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"3.12.2", "3.11.9", 1},
		{"3.9.0", "3.10.0", -1},
		{"22.11.0", "22.11.0", 0},
		{"1.2", "1.2.0", 0},
	}
	for _, tc := range cases {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Fatalf("compareVersions(%s,%s)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
