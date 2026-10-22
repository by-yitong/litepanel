package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 远程版本源 URL(包级变量,测试可替换)。
var remoteVersionURLs = map[string]string{
	"node":   "https://nodejs.org/dist/index.json",
	"go":     "https://go.dev/dl/?mode=json&all=1",
	"java":   "https://api.adoptium.net/v3/info/available_releases",
	"python": "https://api.github.com/repos/astral-sh/python-build-standalone/releases/latest",
	"php":    "https://dl.static-php.dev/static-php-cli/common/?format=json",
}

const maxRemoteVersions = 50

// FetchRemoteVersions 拉取可安装版本列表(新 → 旧,≤50)。
func FetchRemoteVersions(ctx context.Context, client *http.Client, name string) ([]string, error) {
	url, ok := remoteVersionURLs[name]
	if !ok {
		return nil, Errf(400, "不支持的运行环境: %s", name)
	}
	body, err := httpGetAll(ctx, client, url)
	if err != nil {
		return nil, Errf(502, "获取 %s 版本列表失败: %v", name, err)
	}
	switch name {
	case "node":
		return parseNodeVersions(body)
	case "go":
		return parseGoVersions(body)
	case "java":
		return parseJavaVersions(body)
	case "python":
		return parsePythonVersions(body)
	case "php":
		return parsePHPVersions(body, runtime.GOARCH)
	}
	return nil, Errf(400, "不支持的运行环境: %s", name)
}

func httpGetAll(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "LitePanel/0.1.0") // GitHub API 必须带 User-Agent
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// parseNodeVersions nodejs.org/dist/index.json → ["22.11.0", ...](源本身新 → 旧)。
func parseNodeVersions(body []byte) ([]string, error) {
	var rows []struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("解析失败: %w", err)
	}
	versions := make([]string, 0, len(rows))
	for _, r := range rows {
		v := strings.TrimPrefix(r.Version, "v")
		if v == "" {
			continue
		}
		versions = append(versions, v)
		if len(versions) >= maxRemoteVersions {
			break
		}
	}
	return versions, nil
}

// parseGoVersions go.dev/dl JSON → 过滤 rc/beta,去 go 前缀。
func parseGoVersions(body []byte) ([]string, error) {
	var rows []struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("解析失败: %w", err)
	}
	versions := make([]string, 0, len(rows))
	for _, r := range rows {
		lower := strings.ToLower(r.Version)
		if strings.Contains(lower, "rc") || strings.Contains(lower, "beta") {
			continue
		}
		v := strings.TrimPrefix(r.Version, "go")
		if v == "" {
			continue
		}
		versions = append(versions, v)
		if len(versions) >= maxRemoteVersions {
			break
		}
	}
	return versions, nil
}

// parseJavaVersions adoptium available_releases → "jdk-<major>" 降序。
func parseJavaVersions(body []byte) ([]string, error) {
	var payload struct {
		AvailableReleases []int `json:"available_releases"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析失败: %w", err)
	}
	releases := make([]int, len(payload.AvailableReleases))
	copy(releases, payload.AvailableReleases)
	sort.Sort(sort.Reverse(sort.IntSlice(releases)))
	versions := make([]string, 0, len(releases))
	for _, major := range releases {
		versions = append(versions, fmt.Sprintf("jdk-%d", major))
		if len(versions) >= maxRemoteVersions {
			break
		}
	}
	return versions, nil
}

var pythonAssetRe = regexp.MustCompile(`^cpython-(\d+\.\d+\.\d+)\+[^+]+-x86_64-unknown-linux-gnu-install_only\.tar\.gz$`)
var pythonAssetReArm = regexp.MustCompile(`^cpython-(\d+\.\d+\.\d+)\+[^+]+-aarch64-unknown-linux-gnu-install_only\.tar\.gz$`)

// parsePythonVersions python-build-standalone latest release assets → x86_64 版本降序去重。
func parsePythonVersions(body []byte) ([]string, error) {
	return extractPythonVersions(body, pythonAssetRe)
}

func extractPythonVersions(body []byte, re *regexp.Regexp) ([]string, error) {
	var payload struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析失败: %w", err)
	}
	seen := map[string]bool{}
	versions := make([]string, 0)
	for _, a := range payload.Assets {
		m := re.FindStringSubmatch(a.Name)
		if m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		versions = append(versions, m[1])
	}
	sort.Slice(versions, func(i, j int) bool { return compareVersions(versions[i], versions[j]) > 0 })
	if len(versions) > maxRemoteVersions {
		versions = versions[:maxRemoteVersions]
	}
	return versions, nil
}

// phpAssetRe static-php.dev 分发资产名:fpm 包按 arch 区分(cli 包同理,版本解析只看 fpm)。
var phpAssetRe = regexp.MustCompile(`^php-(\d+\.\d+\.\d+)-fpm-linux-(x86_64|aarch64)\.tar\.gz$`)

// parsePHPVersions static-php.dev 分发列表 JSON → 按 arch 过滤的版本降序去重(≤50),
// 头部固定加入 legacy 版本 "7.4"(Ubuntu focal deb 提取安装,static-php.dev 无 7.x 分发;
// 去重不挤掉 8.x 条目,上限放宽为 maxRemoteVersions+1 仅此场景)。
func parsePHPVersions(body []byte, arch string) ([]string, error) {
	osArch := "x86_64"
	if arch == "arm64" {
		osArch = "aarch64"
	}
	var rows []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("解析失败: %w", err)
	}
	seen := map[string]bool{}
	versions := make([]string, 0)
	for _, r := range rows {
		m := phpAssetRe.FindStringSubmatch(r.Name)
		if m == nil || m[2] != osArch || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		versions = append(versions, m[1])
	}
	sort.Slice(versions, func(i, j int) bool { return compareVersions(versions[i], versions[j]) > 0 })
	if len(versions) > maxRemoteVersions {
		versions = versions[:maxRemoteVersions]
	}
	if seen[phpLegacyVersion] {
		return versions, nil
	}
	return append([]string{phpLegacyVersion}, versions...), nil
}

// PHPAssetOSArch 按 Go arch 归一化 static-php.dev 资产后缀(amd64→x86_64,arm64→aarch64)。
func PHPAssetOSArch(arch string) string {
	if arch == "arm64" {
		return "aarch64"
	}
	return "x86_64"
}

// PHPDownloadURL 构造 static-php.dev 安装包下载地址(kind 取 cli|fpm;包内为单个可执行文件)。
func PHPDownloadURL(version, arch, kind string) string {
	return fmt.Sprintf("https://dl.static-php.dev/static-php-cli/common/php-%s-%s-linux-%s.tar.gz", version, kind, PHPAssetOSArch(arch))
}

// PythonAssetURL 按 version + arch 解析 python-build-standalone 资产下载地址。
func PythonAssetURL(ctx context.Context, client *http.Client, version, arch string) (string, error) {
	re := pythonAssetRe
	if arch == "arm64" {
		re = pythonAssetReArm
	}
	body, err := httpGetAll(ctx, client, remoteVersionURLs["python"])
	if err != nil {
		return "", fmt.Errorf("获取 release 信息失败: %w", err)
	}
	var payload struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("解析 release 信息失败: %w", err)
	}
	prefix := "cpython-" + version + "+"
	for _, a := range payload.Assets {
		if strings.HasPrefix(a.Name, prefix) && re.MatchString(a.Name) {
			return a.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("未找到 python %s(%s) 的安装包", version, arch)
}

// DownloadURL 构造官方 tarball 下载地址(纯函数);python 需经 PythonAssetURL 解析。
func DownloadURL(name, version, arch string) (string, error) {
	switch name {
	case "node":
		osArch := "x64"
		if arch == "arm64" {
			osArch = "arm64"
		}
		return fmt.Sprintf("https://nodejs.org/dist/v%s/node-v%s-linux-%s.tar.gz", version, version, osArch), nil
	case "go":
		osArch := "amd64"
		if arch == "arm64" {
			osArch = "arm64"
		}
		return fmt.Sprintf("https://go.dev/dl/go%s.linux-%s.tar.gz", version, osArch), nil
	case "java":
		major := strings.TrimPrefix(version, "jdk-")
		if _, err := strconv.Atoi(major); err != nil {
			return "", fmt.Errorf("非法 Java 版本: %s", version)
		}
		osArch := "x64"
		if arch == "arm64" {
			osArch = "aarch64"
		}
		return fmt.Sprintf("https://api.adoptium.net/v3/binary/latest/%s/ga/linux/%s/jdk/hotspot/normal/eclipse", major, osArch), nil
	case "python":
		return "", fmt.Errorf("python 下载地址需从 release 资产解析")
	case "php":
		return "", fmt.Errorf("php 下载地址需经 installPHP 双包安装流程构造")
	default:
		return "", fmt.Errorf("不支持的运行环境: %s", name)
	}
}

// compareVersions 语义化版本比较:a > b → 1。
func compareVersions(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var av, bv int
		if i < len(as) {
			av, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			bv, _ = strconv.Atoi(bs[i])
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}
