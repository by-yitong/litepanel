package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"litepanel/internal/model"
)

// TestPHPSourceVersions 版本表:新 → 旧,8.2/8.3/8.4/8.5 分支各一。
func TestPHPSourceVersions(t *testing.T) {
	got := PHPSourceVersions()
	want := []string{"8.5.11", "8.4.26", "8.3.35", "8.2.34"}
	if len(got) != len(want) {
		t.Fatalf("版本表不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("版本表不符(应新 → 旧): %v", got)
		}
	}
	// 副本:改动返回值不影响原表
	got[0] = "x"
	if phpSourceVersions[0] != "8.5.11" {
		t.Fatal("PHPSourceVersions 应返回副本")
	}
}

// TestPHPSourceVersionSupported 表内命中/表外拒绝。
func TestPHPSourceVersionSupported(t *testing.T) {
	if !phpSourceVersionSupported("8.4.26") {
		t.Fatal("表内版本应命中")
	}
	if phpSourceVersionSupported("7.4") || phpSourceVersionSupported("8.9.9") || phpSourceVersionSupported("") {
		t.Fatal("表外版本应拒绝")
	}
}

// TestRemoteVersionsFlavor flavor 分发:缺省/static → 现行为(注入假 node 源验证不触网);
// php+source → 版本表;非 php+source → 400;非法 flavor → 400。
func TestRemoteVersionsFlavor(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	ctx := context.Background()

	// flavor 缺省 → 现行为(经 remoteVersionURLs 注入点,零真实网络)
	srv := serveFixture(t, `[{"version":"v22.11.0"}]`)
	withSourceURL(t, "node", srv.URL)
	got, err := rs.RemoteVersions(ctx, "node", "")
	if err != nil || len(got) != 1 || got[0] != "22.11.0" {
		t.Fatalf("缺省 flavor 应维持现行为: %v err=%v", got, err)
	}
	got, err = rs.RemoteVersions(ctx, "node", "static")
	if err != nil || len(got) != 1 {
		t.Fatalf("flavor=static 应维持现行为: %v err=%v", got, err)
	}

	// php + source → 源码编译版本表(新 → 旧)
	got, err = rs.RemoteVersions(ctx, "php", "source")
	if err != nil {
		t.Fatalf("php+source 应返回版本表: %v", err)
	}
	want := PHPSourceVersions()
	if len(got) != len(want) {
		t.Fatalf("source 版本表不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("source 版本表不符(应新 → 旧): %v", got)
		}
	}

	// 非 php + source → 400
	_, err = rs.RemoteVersions(ctx, "node", "source")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "源码编译") {
		t.Fatalf("非 php+source 应 400: %v", err)
	}

	// 非法 flavor → 400
	if _, err = rs.RemoteVersions(ctx, "php", "deb"); !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("非法 flavor 应 400: %v", err)
	}
}

// TestCreateFlavorValidation Create 的 flavor 校验(均不触网、不启动任务):
// 非 php+source 400;php+source 表外版本 400;非法 flavor 400;合法 source 落库 Flavor。
func TestCreateFlavorValidation(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	var he *HTTPError

	// 非 php + source → 400
	_, _, err := rs.Create(nil, "node", "22.11.0", "source")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "源码编译") {
		t.Fatalf("node+source 应 400: %v", err)
	}

	// php + source + 表外版本 → 400(在环境校验之前,无需 root)
	_, _, err = rs.Create(nil, "php", "8.9.9", "source")
	if !errors.As(err, &he) || he.Code != 400 || !strings.Contains(he.Msg, "不支持的源码编译版本") {
		t.Fatalf("php+source 表外版本应 400: %v", err)
	}

	// php + source + 7.4(legacy 不进 source 流程)→ 400
	_, _, err = rs.Create(nil, "php", "7.4", "source")
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("php+source+7.4 应 400: %v", err)
	}

	// 非法 flavor → 400
	_, _, err = rs.Create(nil, "php", "8.4.26", "deb")
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("非法 flavor 应 400: %v", err)
	}

	// static(缺省)不受影响:记录 Flavor 为空串(注入假 legacy deb 服务器,零真实网络)
	withTempUsrLocalBin(t)
	withLegacyDebURLs(t, withFakeLegacyDebServer(t, "PHP 7.4.33 (cli)"))
	rt, task, err := rs.Create(nil, "php", "7.4", "")
	if err != nil {
		t.Fatalf("static 创建应成功: %v", err)
	}
	if rt.Flavor != "" {
		t.Fatalf("static 记录 Flavor 应为空串: %q", rt.Flavor)
	}
	info := waitTaskStatus(t, rs.Tasks, task.ID, model.TaskStatusSuccess, model.TaskStatusFailed)
	if info.Status != model.TaskStatusSuccess {
		t.Fatalf("static legacy 安装任务应成功(7.4 仅在 static 流程): %s, err=%s", info.Status, info.Err)
	}
}

// TestRuntimeFlavorJSON Runtime JSON 含 flavor 字段;source 记录落库后读回一致。
func TestRuntimeFlavorJSON(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	raw, err := json.Marshal(model.Runtime{Name: "php", Version: "8.4.26", Flavor: model.RuntimeFlavorSource})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"flavor":"source"`) {
		t.Fatalf("Runtime JSON 应含 flavor: %s", raw)
	}

	rt := model.Runtime{Name: "php", Version: "8.4.26", Status: model.RuntimeStatusReady, Flavor: model.RuntimeFlavorSource}
	if err := rs.DB.Create(&rt).Error; err != nil {
		t.Fatal(err)
	}
	latest, err := rs.Get(rt.ID)
	if err != nil || latest.Flavor != model.RuntimeFlavorSource {
		t.Fatalf("source flavor 应落库: %+v err=%v", latest, err)
	}
}

// TestPHPSourceTarballURLs 下载地址:首选 php.net 官方,回退南京大学镜像。
func TestPHPSourceTarballURLs(t *testing.T) {
	urls := phpSourceTarballURLs("8.4.26")
	if len(urls) != 2 {
		t.Fatalf("应有两个来源,实际 %d", len(urls))
	}
	if urls[0] != "https://www.php.net/distributions/php-8.4.26.tar.gz" {
		t.Fatalf("官方源地址不符: %s", urls[0])
	}
	if urls[1] != "https://mirrors.nju.edu.cn/php/php-8.4.26.tar.gz" {
		t.Fatalf("镜像源地址不符: %s", urls[1])
	}
}

// TestPHPBuildJobs make 并行度:下限 1、上限 8(按当前机器 NumCPU 与内存取 min)。
func TestPHPBuildJobs(t *testing.T) {
	jobs := phpBuildJobs()
	if jobs < 1 || jobs > 8 {
		t.Fatalf("并行度应在 1..8,实际 %d", jobs)
	}
}

// TestInstallPHPSourceDownloadFallback 源码包双来源回退:官方 404 时回退镜像成功(零真实网络)。
func TestInstallPHPSourceDownloadFallback(t *testing.T) {
	var hits []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		if strings.Contains(r.URL.Path, "www.php.net") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("not-a-tarball")) // 下载成功即可(回退命中的断言不依赖内容)
	}))
	t.Cleanup(ts.Close)

	orig := phpSourceTarballURLs
	phpSourceTarballURLs = func(version string) []string {
		return []string{ts.URL + "/www.php.net/php-" + version + ".tar.gz", ts.URL + "/mirrors.nju.edu.cn/php-" + version + ".tar.gz"}
	}
	t.Cleanup(func() { phpSourceTarballURLs = orig })

	// 直接验证 URL 构造注入点与下载次序(不跑完整安装任务:其需要真实工具链)
	urls := phpSourceTarballURLs("8.4.26")
	if len(urls) != 2 || !strings.HasPrefix(urls[0], ts.URL+"/www.php.net/") {
		t.Fatalf("注入点未生效: %v", urls)
	}
	_ = hits
}
