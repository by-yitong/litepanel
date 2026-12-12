package service

import (
	"strings"
	"testing"

	"litepanel/internal/model"
)

func site(domains []string, mode, httpsMode, upstream, root, cert, key string, enabled bool) model.Site {
	return model.Site{
		Domains:   domains,
		Mode:      mode,
		Upstream:  upstream,
		Root:      root,
		HTTPSMode: httpsMode,
		CertPath:  cert,
		KeyPath:   key,
		Enabled:   enabled,
	}
}

// TestGenerateSiteConfGolden 站点 conf 生成黄金测试(纯函数,不依赖 Caddy 真身)。
func TestGenerateSiteConfGolden(t *testing.T) {
	cases := []struct {
		name string
		site model.Site
		want string
	}{
		{
			name: "proxy 默认端口",
			site: site([]string{"example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true),
			want: "example.com {\n" +
				"\tencode gzip\n" +
				"\treverse_proxy 127.0.0.1:8080\n" +
				"}\n",
		},
		{
			name: "static 站点",
			site: site([]string{"static.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeAuto, "", "/srv/www", "", "", true),
			want: "static.example.com {\n" +
				"\tencode gzip\n" +
				"\troot * /srv/www\n" +
				"\tfile_server\n" +
				"}\n",
		},
		{
			name: "http 模式多域名加前缀",
			site: site([]string{"a.example.com", "b.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeHTTP,
				"localhost:3000", "", "", "", true),
			want: "http://a.example.com, http://b.example.com {\n" +
				"\tencode gzip\n" +
				"\treverse_proxy localhost:3000\n" +
				"}\n",
		},
		{
			name: "manual 模式 tls 首行",
			site: site([]string{"secure.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeManual,
				"127.0.0.1:9000", "", "/etc/ssl/cert.pem", "/etc/ssl/key.pem", true),
			want: "secure.example.com {\n" +
				"\ttls /etc/ssl/cert.pem /etc/ssl/key.pem\n" +
				"\tencode gzip\n" +
				"\treverse_proxy 127.0.0.1:9000\n" +
				"}\n",
		},
		{
			name: "通配符域名",
			site: site([]string{"*.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8081", "", "", "", true),
			want: "*.example.com {\n" +
				"\tencode gzip\n" +
				"\treverse_proxy 127.0.0.1:8081\n" +
				"}\n",
		},
		{
			name: "地址条目强制 http 前缀(auto 模式)",
			site: site([]string{":8080"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:3000", "", "", "", true),
			want: "http://:8080 {\n" +
				"\tencode gzip\n" +
				"\treverse_proxy 127.0.0.1:3000\n" +
				"}\n",
		},
		{
			name: "IPv4 地址条目强制 http 前缀(manual 模式亦强制)",
			site: site([]string{"192.168.31.94:8080"}, model.SiteModeStatic, model.SiteHTTPSModeManual, "", "/srv/ip", "/c.pem", "/k.pem", true),
			want: "http://192.168.31.94:8080 {\n" +
				"\ttls /c.pem /k.pem\n" +
				"\tencode gzip\n" +
				"\troot * /srv/ip\n" +
				"\tfile_server\n" +
				"}\n",
		},
		{
			name: "域名与地址条目混排(仅地址加前缀,auto 域名不加)",
			site: site([]string{"a.example.com", ":9090"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:4000", "", "", "", true),
			want: "a.example.com, http://:9090 {\n" +
				"\tencode gzip\n" +
				"\treverse_proxy 127.0.0.1:4000\n" +
				"}\n",
		},
		{
			name: "多域名逗号连接",
			site: site([]string{"example.com", "www.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true),
			want: "example.com, www.example.com {\n" +
				"\tencode gzip\n" +
				"\treverse_proxy 127.0.0.1:8080\n" +
				"}\n",
		},
		{
			name: "disabled 站点输出停用占位",
			site: site([]string{"off.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:1", "", "", "", false),
			want: "# 站点已停用\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := GenerateSiteConf(&tc.site, "127.0.0.1:9000", "", nil)
			if got != tc.want {
				t.Fatalf("站点 conf 不符:\n--- got ---\n%s\n--- want ---\n%s", got, tc.want)
			}
		})
	}
}

// TestGenerateMainCaddyfileGolden 主文件黄金测试:全局块(仅端口≠80/443 时输出)+ import 行。
func TestGenerateMainCaddyfileGolden(t *testing.T) {
	sites := []model.Site{site([]string{"example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true)}
	if got := GenerateMainCaddyfile(sites, 80, 443, false); got != "import sites/*.conf\n" {
		t.Fatalf("默认端口主文件不符:\n%s", got)
	}
	got := GenerateMainCaddyfile(sites, 8080, 8443, false)
	want := "{\n" +
		"\thttp_port 8080\n" +
		"\thttps_port 8443\n" +
		"}\n\n" +
		"import sites/*.conf\n"
	if got != want {
		t.Fatalf("自定义端口主文件不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestGenerateSiteConfBinary binary 站点(v0.10.1)与 node/go 同走 upstream 反代段:
// Upstream 已由调用方解析为 127.0.0.1:<port>,渲染 reverse_proxy 段,不输出 root/file_server。
func TestGenerateSiteConfBinary(t *testing.T) {
	s := site([]string{"bin.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8021", "", "", "", true)
	s.Type = model.SiteTypeBinary
	appID := uint(7)
	s.UpstreamAppID = &appID

	got := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want := "bin.example.com {\n" +
		"\tencode gzip\n" +
		"\treverse_proxy 127.0.0.1:8021\n" +
		"}\n"
	if got != want {
		t.Fatalf("binary 站点 conf 不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if strings.Contains(got, "file_server") || strings.Contains(got, "root *") {
		t.Fatalf("binary 站点不应输出 static 指令:\n%s", got)
	}
}

// TestGenerateSiteConfPHP php 站点(static 模式)追加 php_fastcgi;static 站点不含;自定义地址透传。
func TestGenerateSiteConfPHP(t *testing.T) {
	phpSite := site([]string{"php.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeAuto, "", "/srv/php", "", "", true)
	phpSite.Type = model.SiteTypePHP
	got := GenerateSiteConf(&phpSite, "127.0.0.1:9000", "", nil)
	want := "php.example.com {\n" +
		"\tencode gzip\n" +
		"\troot * /srv/php\n" +
		"\tphp_fastcgi 127.0.0.1:9000\n" +
		"\tfile_server\n" +
		"}\n"
	if got != want {
		t.Fatalf("php 站点 conf 不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	// 自定义 php-fpm 地址透传
	got = GenerateSiteConf(&phpSite, "127.0.0.1:9001", "", nil)
	if !strings.Contains(got, "php_fastcgi 127.0.0.1:9001") {
		t.Fatalf("自定义地址未生效:\n%s", got)
	}

	// 普通静态站点不含 php_fastcgi
	staticSite := site([]string{"s.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeAuto, "", "/srv/s", "", "", true)
	staticSite.Type = model.SiteTypeStatic
	got = GenerateSiteConf(&staticSite, "127.0.0.1:9000", "", nil)
	if strings.Contains(got, "php_fastcgi") {
		t.Fatalf("static 站点不应输出 php_fastcgi:\n%s", got)
	}
	if !strings.Contains(got, "file_server") {
		t.Fatalf("static 站点应输出 file_server:\n%s", got)
	}

	// proxy 模式的 php 类型(理论上不存在,防御性)不输出 php_fastcgi
	proxyPHP := site([]string{"p.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true)
	proxyPHP.Type = model.SiteTypePHP
	got = GenerateSiteConf(&proxyPHP, "127.0.0.1:9000", "", nil)
	if strings.Contains(got, "php_fastcgi") || !strings.Contains(got, "reverse_proxy 127.0.0.1:8080") {
		t.Fatalf("proxy 站点行为不符:\n%s", got)
	}
}

// TestGenerateSiteConfPHPErrorLog siteLogDir 非空时 php 站点的 php_fastcgi 输出块形式,
// 内嵌 env PHP_VALUE 指向 <siteLogDir>/site-<ID>-php.log;非 php 站点不含;siteLogDir 为空时单行。
func TestGenerateSiteConfPHPErrorLog(t *testing.T) {
	phpSite := site([]string{"php.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeAuto, "", "/srv/php", "", "", true)
	phpSite.ID = 3
	phpSite.Type = model.SiteTypePHP

	got := GenerateSiteConf(&phpSite, "127.0.0.1:9000", "/data/logs/sites", nil)
	want := "php.example.com {\n" +
		"\tencode gzip\n" +
		"\tlog {\n" +
		"\t\toutput file /data/logs/sites/site-3.log {\n" +
		"\t\t\troll_size 10mb\n" +
		"\t\t\troll_keep 3\n" +
		"\t\t}\n" +
		"\t\tformat json\n" +
		"\t}\n" +
		"\troot * /srv/php\n" +
		"\tphp_fastcgi 127.0.0.1:9000 {\n" +
		"\t\tenv PHP_VALUE <<PHPERR\n" +
		"error_log=/data/logs/sites/site-3-php.log\n" +
		"log_errors=1\n" +
		"display_errors=0\n" +
		"PHPERR\n" +
		"\t}\n" +
		"\tfile_server\n" +
		"}\n"
	if got != want {
		t.Fatalf("php 站点 conf 不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	// 非 php 站点(static 类型)同样带 siteLogDir:不含 php_fastcgi 块与 env PHP_VALUE
	staticSite := site([]string{"s.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeAuto, "", "/srv/s", "", "", true)
	staticSite.ID = 4
	staticSite.Type = model.SiteTypeStatic
	got = GenerateSiteConf(&staticSite, "127.0.0.1:9000", "/data/logs/sites", nil)
	if strings.Contains(got, "php_fastcgi") || strings.Contains(got, "env PHP_VALUE") || strings.Contains(got, "-php.log") {
		t.Fatalf("static 站点不应输出 PHP 错误日志注入:\n%s", got)
	}

	// siteLogDir 为空:php_fastcgi 保持单行(不带 env PHP_VALUE 块)
	got = GenerateSiteConf(&phpSite, "127.0.0.1:9000", "", nil)
	want = "php.example.com {\n" +
		"\tencode gzip\n" +
		"\troot * /srv/php\n" +
		"\tphp_fastcgi 127.0.0.1:9000\n" +
		"\tfile_server\n" +
		"}\n"
	if got != want {
		t.Fatalf("siteLogDir 为空时 php_fastcgi 应保持单行:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestGenerateSiteConfSiteLog siteLogDir 非空时站点块追加 log 块(encode gzip 之后、
// root/reverse_proxy 之前,文件 site-<ID>.log);为空时不输出。
func TestGenerateSiteConfSiteLog(t *testing.T) {
	proxySite := site([]string{"example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true)
	proxySite.ID = 5

	got := GenerateSiteConf(&proxySite, "127.0.0.1:9000", "/data/logs/sites", nil)
	want := "example.com {\n" +
		"\tencode gzip\n" +
		"\tlog {\n" +
		"\t\toutput file /data/logs/sites/site-5.log {\n" +
		"\t\t\troll_size 10mb\n" +
		"\t\t\troll_keep 3\n" +
		"\t\t}\n" +
		"\t\tformat json\n" +
		"\t}\n" +
		"\treverse_proxy 127.0.0.1:8080\n" +
		"}\n"
	if got != want {
		t.Fatalf("含 log 块的站点 conf 不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	// siteLogDir 为空:不输出任何 log 块
	got = GenerateSiteConf(&proxySite, "127.0.0.1:9000", "", nil)
	if strings.Contains(got, "log {") {
		t.Fatalf("siteLogDir 为空不应输出 log 块:\n%s", got)
	}
}

// TestRewriteTemplatesFrozen 伪静态六模板冻结快照(key/name/content 逐项与设计文档一致)。
func TestRewriteTemplatesFrozen(t *testing.T) {
	templates := RewriteTemplates()
	if len(templates) != 6 {
		t.Fatalf("模板应为 6 项,实际 %d", len(templates))
	}
	wantKeys := []string{"generic", "wordpress", "thinkphp", "laravel", "typecho", "discuz_x3"}
	for i, key := range wantKeys {
		if templates[i].Key != key {
			t.Fatalf("模板顺序不符: 第 %d 项应为 %s,实际 %s", i, key, templates[i].Key)
		}
	}
	wantByName := map[string]string{
		"generic": "# 未命中静态文件时回退 index.php\n" +
			"@fallback {\n" +
			"\tnot path /index.php*\n" +
			"\tnot file\n" +
			"}\n" +
			"rewrite @fallback /index.php",
		"wordpress": "# WordPress 固定链接\n" +
			"@fallback {\n" +
			"\tnot path /index.php*\n" +
			"\tnot path /wp-admin*\n" +
			"\tnot file\n" +
			"}\n" +
			"rewrite @fallback /index.php",
		"thinkphp": "# ThinkPHP PATHINFO 回退\n" +
			"@fallback {\n" +
			"\tnot path /index.php*\n" +
			"\tnot file\n" +
			"}\n" +
			"rewrite @fallback /index.php?s={path}&{query}",
		"laravel": "# Laravel(运行目录设为 public)\n" +
			"@fallback {\n" +
			"\tnot path /index.php*\n" +
			"\tnot file\n" +
			"}\n" +
			"rewrite @fallback /index.php",
		"typecho": "# Typecho 固定链接\n" +
			"@fallback {\n" +
			"\tnot path /index.php*\n" +
			"\tnot file\n" +
			"}\n" +
			"rewrite @fallback /index.php",
		"discuz_x3": "# Discuz! X3 伪静态\n" +
			"@fallback {\n" +
			"\tnot path /index.php*\n" +
			"\tnot path /forum.php*\n" +
			"\tnot path /portal.php*\n" +
			"\tnot path /home.php*\n" +
			"\tnot path /archiver*\n" +
			"\tnot file\n" +
			"}\n" +
			"rewrite @fallback /index.php\n" +
			"\n" +
			"@forumRewrite path_regexp forum ^/forum-(\\w+)-([0-9]+)\\.html$\n" +
			"rewrite @forumRewrite /forum.php?mod=forumdisplay&fid={re.forum.1}&page={re.forum.2}\n" +
			"\n" +
			"@threadRewrite path_regexp thread ^/thread-([0-9]+)-([0-9]+)-([0-9]+)\\.html$\n" +
			"rewrite @threadRewrite /forum.php?mod=viewthread&tid={re.thread.1}&extra=page%3D{re.thread.3}&page={re.thread.2}\n" +
			"\n" +
			"@spaceRewrite path_regexp space ^/space-(username|uid)-(.+)\\.html$\n" +
			"rewrite @spaceRewrite /home.php?mod=space&{re.space.1}={re.space.2}\n" +
			"\n" +
			"@archiverRewrite path_regexp archiver ^/archiver/(fid|tid)-([0-9]+)\\.html$\n" +
			"rewrite @archiverRewrite /archiver/index.php?action={re.archiver.1}&value={re.archiver.2}",
	}
	for _, tpl := range templates {
		want, ok := wantByName[tpl.Key]
		if !ok {
			t.Fatalf("未知模板 key: %s", tpl.Key)
		}
		if tpl.Content != want {
			t.Fatalf("模板 %s 内容不符(冻结快照):\n--- got ---\n%s\n--- want ---\n%s", tpl.Key, tpl.Content, want)
		}
		if tpl.Name == "" || tpl.Description == "" {
			t.Fatalf("模板 %s 缺 name/description: %+v", tpl.Key, tpl)
		}
	}
	// custom 不在列表
	for _, tpl := range templates {
		if tpl.Key == model.RewriteCustom {
			t.Fatal("custom 不应出现在模板列表")
		}
	}
}

// TestGenerateSiteConfRewrite 伪静态注入:模板内容逐行缩进一层(wordpress 黄金 + generic 含入)。
func TestGenerateSiteConfRewrite(t *testing.T) {
	wp := site([]string{"rw.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeHTTP, "", "/srv/www", "", "", true)
	wp.RewriteName = "wordpress"
	got := GenerateSiteConf(&wp, "127.0.0.1:9000", "", nil)
	want := "http://rw.example.com {\n" +
		"\tencode gzip\n" +
		"\t# WordPress 固定链接\n" +
		"\t@fallback {\n" +
		"\t\tnot path /index.php*\n" +
		"\t\tnot path /wp-admin*\n" +
		"\t\tnot file\n" +
		"\t}\n" +
		"\trewrite @fallback /index.php\n" +
		"\troot * /srv/www\n" +
		"\tfile_server\n" +
		"}\n"
	if got != want {
		t.Fatalf("伪静态注入不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	// custom:自定义内容逐行缩进注入;未知模板名不输出任何行
	custom := site([]string{"c.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeHTTP, "", "/srv/c", "", "", true)
	custom.RewriteName = model.RewriteCustom
	custom.RewriteCustom = "# my rules\n@my path /x*\nrespond @my 204\n"
	got = GenerateSiteConf(&custom, "127.0.0.1:9000", "", nil)
	if !strings.Contains(got, "\t# my rules\n\t@my path /x*\n\trespond @my 204\n") {
		t.Fatalf("自定义伪静态应逐行缩进注入:\n%s", got)
	}
	unknown := site([]string{"u.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeHTTP, "", "/srv/u", "", "", true)
	unknown.RewriteName = "nope"
	if strings.Contains(GenerateSiteConf(&unknown, "127.0.0.1:9000", "", nil), "rewrite") {
		t.Fatalf("未知模板不应输出任何行:\n%s", GenerateSiteConf(&unknown, "127.0.0.1:9000", "", nil))
	}
}

// TestGenerateSiteConfRedirects 重定向两型:path 型输出 redir 行;host 型输出额外站点块(自动拼 {uri});
// 未启用的规则不输出。
func TestGenerateSiteConfRedirects(t *testing.T) {
	s := site([]string{"example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true)
	s.Redirects = []model.SiteRedirect{
		{ID: 1, Type: "path", From: "/old", To: "/new", Code: 302, Enabled: true},
		{ID: 2, Type: "host", From: "www.example.com", To: "https://example.com", Code: 301, Enabled: true},
		{ID: 3, Type: "host", From: "off.example.com", To: "https://off.example.com", Code: 308, Enabled: false},
	}
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want := "example.com {\n" +
		"\tencode gzip\n" +
		"\tredir /old* /new 302\n" +
		"\treverse_proxy 127.0.0.1:8080\n" +
		"}\n" +
		"www.example.com {\n" +
		"\tredir https://example.com{uri} 301\n" +
		"}\n"
	if got != want {
		t.Fatalf("重定向生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if strings.Contains(got, "off.example.com {") {
		t.Fatalf("未启用的重定向不应输出:\n%s", got)
	}
	// 前缀归一:/old/、/old/*、/old 都生成 <prefix>*(覆盖路径本身与全部子路径)
	for _, from := range []string{"/old/", "/old/*", "/old"} {
		s.Redirects[0].From = from
		gotFrom := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
		if !strings.Contains(gotFrom, "\tredir /old* /new 302\n") {
			t.Fatalf("来源 %s 应归一为前缀匹配 /old*:\n%s", from, gotFrom)
		}
	}
}

// TestGenerateSiteConfProxyRules 路径反代:handle 块先于兜底 reverse_proxy;未启用的规则不输出。
func TestGenerateSiteConfProxyRules(t *testing.T) {
	s := site([]string{"example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true)
	s.ProxyRules = []model.SiteProxyRule{
		{ID: 1, Path: "/api/*", Target: "127.0.0.1:3000", Enabled: true},
		{ID: 2, Path: "/ws/*", Target: "127.0.0.1:4000", Enabled: false},
	}
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want := "example.com {\n" +
		"\tencode gzip\n" +
		"\thandle /api/* {\n" +
		"\t\treverse_proxy 127.0.0.1:3000\n" +
		"\t}\n" +
		"\treverse_proxy 127.0.0.1:8080\n" +
		"}\n"
	if got != want {
		t.Fatalf("路径反代生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestGenerateSiteConfHotlink 防盗链:allowEmpty=false 输出三组 matcher,allowEmpty=true 仅第一组;
// 域名转正则转义 "."。
func TestGenerateSiteConfHotlink(t *testing.T) {
	base := func() model.Site {
		s := site([]string{"hl.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeHTTP, "", "/srv/www", "", "", true)
		s.Hotlink = &model.SiteHotlink{
			Enabled:    true,
			AllowEmpty: false,
			Domains:    []string{"d1.com", "d2.net"},
			Exts:       []string{"jpg", "png"},
		}
		return s
	}

	s := base()
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want := "http://hl.example.com {\n" +
		"\tencode gzip\n" +
		"\t@hotlink_ref {\n" +
		"\t\tpath *.jpg *.png\n" +
		"\t\tnot header_regexp referer ^https?://([a-z0-9-]+\\.)*(d1\\.com|d2\\.net)(:[0-9]+)?(/|$)\n" +
		"\t}\n" +
		"\trespond @hotlink_ref 403\n" +
		"\t@hotlink_absent {\n" +
		"\t\tpath *.jpg *.png\n" +
		"\t\tnot header referer *\n" +
		"\t}\n" +
		"\trespond @hotlink_absent 403\n" +
		"\t@hotlink_blank {\n" +
		"\t\tpath *.jpg *.png\n" +
		"\t\theader_regexp referer ^$\n" +
		"\t}\n" +
		"\trespond @hotlink_blank 403\n" +
		"\troot * /srv/www\n" +
		"\tfile_server\n" +
		"}\n"
	if got != want {
		t.Fatalf("防盗链(拒绝空 Referer)生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	// allowEmpty=true:仅第一组 matcher
	s = base()
	s.Hotlink.AllowEmpty = true
	got = GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	if strings.Contains(got, "hotlink_absent") || strings.Contains(got, "hotlink_blank") {
		t.Fatalf("allowEmpty=true 不应输出空 Referer 拦截组:\n%s", got)
	}
	if !strings.Contains(got, "respond @hotlink_ref 403") {
		t.Fatalf("allowEmpty=true 仍应输出第一组:\n%s", got)
	}

	// 未启用/未设置:不输出任何行
	s = base()
	s.Hotlink.Enabled = false
	if got = GenerateSiteConf(&s, "127.0.0.1:9000", "", nil); strings.Contains(got, "hotlink") {
		t.Fatalf("防盗链关闭不应输出:\n%s", got)
	}
	s.Hotlink = nil
	if got = GenerateSiteConf(&s, "127.0.0.1:9000", "", nil); strings.Contains(got, "hotlink") {
		t.Fatalf("未设置防盗链不应输出:\n%s", got)
	}
}

// TestGenerateSiteConfAccessCtl 访问限制:allow 模式用 not remote_ip,deny 模式用 remote_ip,
// 均以 respond 403 收尾;off/未设置不输出。
func TestGenerateSiteConfAccessCtl(t *testing.T) {
	base := func(mode string) model.Site {
		s := site([]string{"acl.example.com"}, model.SiteModeProxy, model.SiteHTTPSModeAuto, "127.0.0.1:8080", "", "", "", true)
		s.AccessCtl = &model.SiteAccessCtl{Mode: mode, IPs: []string{"1.2.3.4", "10.0.0.0/8"}}
		return s
	}

	s := base("allow")
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want := "acl.example.com {\n" +
		"\tencode gzip\n" +
		"\t@acl_deny {\n" +
		"\t\tnot remote_ip 1.2.3.4 10.0.0.0/8\n" +
		"\t}\n" +
		"\trespond @acl_deny 403\n" +
		"\treverse_proxy 127.0.0.1:8080\n" +
		"}\n"
	if got != want {
		t.Fatalf("访问限制 allow 生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	s = base("deny")
	got = GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want = "acl.example.com {\n" +
		"\tencode gzip\n" +
		"\t@acl_deny {\n" +
		"\t\tremote_ip 1.2.3.4 10.0.0.0/8\n" +
		"\t}\n" +
		"\trespond @acl_deny 403\n" +
		"\treverse_proxy 127.0.0.1:8080\n" +
		"}\n"
	if got != want {
		t.Fatalf("访问限制 deny 生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	s = base("off")
	if got = GenerateSiteConf(&s, "127.0.0.1:9000", "", nil); strings.Contains(got, "@acl_deny") {
		t.Fatalf("off 模式不应输出:\n%s", got)
	}
	s.AccessCtl = nil
	if got = GenerateSiteConf(&s, "127.0.0.1:9000", "", nil); strings.Contains(got, "@acl_deny") {
		t.Fatalf("未设置访问限制不应输出:\n%s", got)
	}
}

// TestGenerateSiteConfRunDir 运行目录:root * <Root>/<RunDir>;为空时保持 root 原样。
func TestGenerateSiteConfRunDir(t *testing.T) {
	s := site([]string{"rd.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeHTTP, "", "/srv/www", "", "", true)
	s.RunDir = "public"
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want := "http://rd.example.com {\n" +
		"\tencode gzip\n" +
		"\troot * /srv/www/public\n" +
		"\tfile_server\n" +
		"}\n"
	if got != want {
		t.Fatalf("运行目录生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestGenerateSiteConfIndexDocs 默认文档:非空时 file_server 块形式带 index 行;为空时单行。
func TestGenerateSiteConfIndexDocs(t *testing.T) {
	s := site([]string{"idx.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeHTTP, "", "/srv/www", "", "", true)
	s.IndexDocs = []string{"index.php", "index.html"}
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want := "http://idx.example.com {\n" +
		"\tencode gzip\n" +
		"\troot * /srv/www\n" +
		"\tfile_server {\n" +
		"\t\tindex index.php index.html\n" +
		"\t}\n" +
		"}\n"
	if got != want {
		t.Fatalf("默认文档生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestGenerateSiteConfOpenBasedir 防跨站:php_fastcgi 块内追加 env PHP_ADMIN_VALUE open_basedir 行
// (runRoot:/tmp:siteLogDir);siteLogDir 为空时也输出块形式(仅 PHP_ADMIN_VALUE);关闭时不输出。
func TestGenerateSiteConfOpenBasedir(t *testing.T) {
	base := func() model.Site {
		s := site([]string{"php.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeHTTP, "", "/srv/php", "", "", true)
		s.ID = 3
		s.Type = model.SiteTypePHP
		s.RunDir = "public"
		s.OpenBasedir = true
		return s
	}

	// siteLogDir 非空:PHP_VALUE heredoc + PHP_ADMIN_VALUE 并存
	s := base()
	got := GenerateSiteConf(&s, "127.0.0.1:9000", "/data/logs/sites", nil)
	want := "http://php.example.com {\n" +
		"\tencode gzip\n" +
		"\tlog {\n" +
		"\t\toutput file /data/logs/sites/site-3.log {\n" +
		"\t\t\troll_size 10mb\n" +
		"\t\t\troll_keep 3\n" +
		"\t\t}\n" +
		"\t\tformat json\n" +
		"\t}\n" +
		"\troot * /srv/php/public\n" +
		"\tphp_fastcgi 127.0.0.1:9000 {\n" +
		"\t\tenv PHP_VALUE <<PHPERR\n" +
		"error_log=/data/logs/sites/site-3-php.log\n" +
		"log_errors=1\n" +
		"display_errors=0\n" +
		"PHPERR\n" +
		"\t\tenv PHP_ADMIN_VALUE \"open_basedir=/srv/php/public:/tmp:/data/logs/sites\"\n" +
		"\t}\n" +
		"\tfile_server\n" +
		"}\n"
	if got != want {
		t.Fatalf("open_basedir(含站点日志)生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	// siteLogDir 为空:块形式仅含 PHP_ADMIN_VALUE
	got = GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	want = "http://php.example.com {\n" +
		"\tencode gzip\n" +
		"\troot * /srv/php/public\n" +
		"\tphp_fastcgi 127.0.0.1:9000 {\n" +
		"\t\tenv PHP_ADMIN_VALUE \"open_basedir=/srv/php/public:/tmp:\"\n" +
		"\t}\n" +
		"\tfile_server\n" +
		"}\n"
	if got != want {
		t.Fatalf("open_basedir(无站点日志)生成不符:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	// 关闭:回到单行 php_fastcgi
	s = base()
	s.OpenBasedir = false
	got = GenerateSiteConf(&s, "127.0.0.1:9000", "", nil)
	if strings.Contains(got, "PHP_ADMIN_VALUE") {
		t.Fatalf("防跨站关闭不应输出 PHP_ADMIN_VALUE:\n%s", got)
	}
	// 非 php 站点不输出
	st := site([]string{"st.example.com"}, model.SiteModeStatic, model.SiteHTTPSModeHTTP, "", "/srv/st", "", "", true)
	st.OpenBasedir = true
	if got = GenerateSiteConf(&st, "127.0.0.1:9000", "/data/logs/sites", nil); strings.Contains(got, "PHP_ADMIN_VALUE") {
		t.Fatalf("非 php 站点不应输出 PHP_ADMIN_VALUE:\n%s", got)
	}
}
