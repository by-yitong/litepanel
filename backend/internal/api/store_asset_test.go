package api

import (
	"path/filepath"
	"testing"
)

// storeAssetResolve 纯函数测试:后缀白名单与穿越防护(对应 GET /store/assets/:file)。
func TestStoreAssetResolve(t *testing.T) {
	const dataDir = "/opt/litepanel"
	cases := []struct {
		name  string
		file  string
		ok    bool
		path  string
		ctype string
	}{
		{"合法 png", "gitea.png", true, filepath.Join(dataDir, "store", "assets", "gitea.png"), "image/png"},
		{"合法 svg", "logo.svg", true, filepath.Join(dataDir, "store", "assets", "logo.svg"), "image/svg+xml"},
		{"合法 jpg", "a.jpg", true, filepath.Join(dataDir, "store", "assets", "a.jpg"), "image/jpeg"},
		{"合法 webp", "a.webp", true, filepath.Join(dataDir, "store", "assets", "a.webp"), "image/webp"},
		{"后缀大写", "GITEA.PNG", true, filepath.Join(dataDir, "store", "assets", "GITEA.PNG"), "image/png"},
		{"空文件名", "", false, "", ""},
		{"不允许后缀", "notes.txt", false, "", ""},
		{"无后缀", "noext", false, "", ""},
		{"双后缀伪装", "shell.php.png", true, filepath.Join(dataDir, "store", "assets", "shell.php.png"), "image/png"},
		{"上级穿越", "../gitea.png", false, "", ""},
		{"当前目录", "./gitea.png", false, "", ""},
		{"仅点号", "..", false, "", ""},
		{"仅当层", ".", false, "", ""},
		{"嵌套路径", "sub/gitea.png", false, "", ""},
		{"回溯后归位", "a/../gitea.png", false, "", ""},
		{"反斜杠", "..\\gitea.png", false, "", ""},
		{"windows 盘符", "C:gitea.png", true, filepath.Join(dataDir, "store", "assets", "C:gitea.png"), "image/png"},
	}
	for _, tc := range cases {
		path, ctype, ok := storeAssetResolve(dataDir, tc.file)
		if ok != tc.ok {
			t.Errorf("%s: ok 期望 %v,实际 %v(%q)", tc.name, tc.ok, ok, path)
			continue
		}
		if ok && (path != tc.path || ctype != tc.ctype) {
			t.Errorf("%s: 解析结果不符: path=%q ctype=%q", tc.name, path, ctype)
		}
	}
}
