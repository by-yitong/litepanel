package service

import (
	"strings"
	"testing"

	"litepanel/internal/model"
)

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Fatalf("应含 %q:\n%s", want, got)
		}
	}
}

func mustNotContain(t *testing.T, got string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(got, u) {
			t.Fatalf("不应含 %q:\n%s", u, got)
		}
	}
}

// TestGenerateMainNginxConf 主配置:pid/error_log/include sites/默认站点/limit_req_zone。
func TestGenerateMainNginxConf(t *testing.T) {
	paths := NginxPaths{
		Dir: "/data/nginx", SitesDir: "/data/nginx/sites",
		ConfigPath: "/data/nginx/nginx.conf", LogPath: "/data/nginx/nginx.log",
		PidPath: "/data/nginx/nginx.pid", MimeTypesPath: "/etc/nginx/mime.types",
		AcmeWebroot: "/data/nginx/acme-webroot",
	}
	got := GenerateMainNginxConf(paths, 80, 443)
	mustContain(t, got,
		"worker_processes auto;",
		"pid /data/nginx/nginx.pid;",
		"error_log /data/nginx/nginx.log warn;",
		"include /etc/nginx/mime.types;",
		"limit_req_zone $binary_remote_addr zone=litepanel_waf:10m rate=10r/s;",
		"listen 80 default_server;",
		"listen 443 ssl default_server;",
		"ssl_reject_handshake on;",
		"include /data/nginx/sites/*.conf;",
	)
	// 无 mime.types 时内嵌最小表;自定义端口
	paths.MimeTypesPath = ""
	got = GenerateMainNginxConf(paths, 8080, 8443)
	mustContain(t, got, "types {", "listen 8080 default_server;", "listen 8443 ssl default_server;")
}

// TestGenerateSiteConfStatic 静态站点:root/index/try_files/日志。
func TestGenerateSiteConfStatic(t *testing.T) {
	site := &model.Site{
		ID: 1, Domains: []string{"example.com", "www.example.com"},
		Type: model.SiteTypeStatic, Mode: model.SiteModeStatic,
		Root: "/data/wwwroot/admin/example.com", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
	}
	got := GenerateSiteConf(site, "", &SiteGenContext{SiteLogDir: "/data/logs/sites"})
	mustContain(t, got,
		"listen 80;",
		"server_name example.com www.example.com;",
		"root /data/wwwroot/admin/example.com;",
		"index index.html;",
		"try_files $uri $uri/ =404;",
		"access_log /data/logs/sites/site-1.log litepanel_json;",
		"error_log /data/logs/sites/site-1-error.log warn;",
	)
	mustNotContain(t, got, "ssl_certificate", "proxy_pass")
}

// TestGenerateSiteConfDisabled 停用占位。
func TestGenerateSiteConfDisabled(t *testing.T) {
	site := &model.Site{Domains: []string{"example.com"}, Enabled: false}
	if got := GenerateSiteConf(site, "", nil); got != "# 站点已停用\n" {
		t.Fatalf("停用占位不符: %q", got)
	}
}

// TestGenerateSiteConfProxy 反代:proxy_pass/websocket 头;upstream 无 scheme 补 http。
func TestGenerateSiteConfProxy(t *testing.T) {
	site := &model.Site{
		ID: 2, Domains: []string{"api.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:8080", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
	}
	got := GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got,
		"location / {",
		"proxy_pass http://127.0.0.1:8080;",
		"proxy_set_header Upgrade $http_upgrade;",
		"proxy_set_header Connection $connection_upgrade;",
		"proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;",
	)
	// 带路径 upstream 保留原始 URI
	site.Upstream = "https://backend.example.com/base"
	got = GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got, "proxy_pass https://backend.example.com/base$request_uri;")
}

// TestGenerateSiteConfAddrEntry 地址条目独立 server 块。
func TestGenerateSiteConfAddrEntry(t *testing.T) {
	site := &model.Site{
		ID: 3, Domains: []string{":8080", "192.168.1.10:9090"}, Type: model.SiteTypeStatic, Mode: model.SiteModeStatic,
		Root: "/srv/site", HTTPSMode: model.SiteHTTPSModeAuto, Enabled: true,
	}
	got := GenerateSiteConf(site, "", &SiteGenContext{AcmeWebroot: "/data/nginx/acme-webroot"})
	mustContain(t, got, "listen :8080;", "listen 192.168.1.10:9090;", "server_name _;")
	mustNotContain(t, got, "ssl_certificate")
}

// TestGenerateSiteConfManualHTTPS manual 证书:HTTPS 块 + HTTP 跳转块。
func TestGenerateSiteConfManualHTTPS(t *testing.T) {
	site := &model.Site{
		ID: 4, Domains: []string{"secure.example.com"}, Type: model.SiteTypeStatic, Mode: model.SiteModeStatic,
		Root: "/srv/secure", HTTPSMode: model.SiteHTTPSModeManual,
		CertPath: "/etc/ssl/site.crt", KeyPath: "/etc/ssl/site.key", Enabled: true,
	}
	got := GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got,
		"listen 443 ssl;",
		"ssl_certificate /etc/ssl/site.crt;",
		"ssl_certificate_key /etc/ssl/site.key;",
		"ssl_protocols TLSv1.2 TLSv1.3;",
		"listen 80;",
		"return 301 https://$host$request_uri;",
	)
}

// TestGenerateSiteConfAutoHTTPS auto 未签发走 HTTP+ACME 挑战;已签发走 HTTPS。
func TestGenerateSiteConfAutoHTTPS(t *testing.T) {
	site := &model.Site{
		ID: 5, Domains: []string{"auto.example.com"}, Type: model.SiteTypeStatic, Mode: model.SiteModeStatic,
		Root: "/srv/auto", HTTPSMode: model.SiteHTTPSModeAuto, Enabled: true,
	}
	ctx := &SiteGenContext{AcmeWebroot: "/data/nginx/acme-webroot"}
	got := GenerateSiteConf(site, "", ctx)
	mustContain(t, got, "listen 80;", "location ^~ /.well-known/acme-challenge/ {", "root /data/nginx/acme-webroot;")
	mustNotContain(t, got, "ssl_certificate")

	ctx.AutoCertPath = "/etc/letsencrypt/live/auto.example.com/fullchain.pem"
	ctx.AutoKeyPath = "/etc/letsencrypt/live/auto.example.com/privkey.pem"
	got = GenerateSiteConf(site, "", ctx)
	mustContain(t, got, "listen 443 ssl;", "ssl_certificate /etc/letsencrypt/live/auto.example.com/fullchain.pem;",
		"return 301 https://$host$request_uri;", "location ^~ /.well-known/acme-challenge/ {")
}

// TestGenerateSiteConfPHP PHP 站点 fastcgi unix socket + PHP_VALUE + open_basedir。
func TestGenerateSiteConfPHP(t *testing.T) {
	site := &model.Site{
		ID: 6, Domains: []string{"php.example.com"}, Type: model.SiteTypePHP, Mode: model.SiteModeStatic,
		Root: "/srv/php", RunDir: "public", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
		OpenBasedir: true, RewriteName: "wordpress",
	}
	got := GenerateSiteConf(site, "unix//data/php-fpm/8.4/fpm.sock", &SiteGenContext{SiteLogDir: "/data/logs/sites"})
	mustContain(t, got,
		"root /srv/php/public;",
		"index index.php index.html;",
		`location ~ \.php(/|$) {`,
		"fastcgi_pass unix:/data/php-fpm/8.4/fpm.sock;",
		"fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;",
		"try_files $uri $uri/ /index.php?$query_string;",
		"PHP_ADMIN_VALUE",
		"open_basedir=/srv/php/public:/tmp:/data/logs/sites",
	)
	// thinkphp 回退
	site.RewriteName = "thinkphp"
	got = GenerateSiteConf(site, "127.0.0.1:9000", &SiteGenContext{})
	mustContain(t, got, "fastcgi_pass 127.0.0.1:9000;", "try_files $uri $uri/ /index.php?s=$uri&$query_string;")
	// discuz 正则重写
	site.RewriteName = "discuz_x3"
	got = GenerateSiteConf(site, "127.0.0.1:9000", &SiteGenContext{})
	mustContain(t, got, `rewrite ^/forum-(\w+)-([0-9]+)\.html$`)
}

// TestGenerateSiteConfRules 重定向/路径反代/防盗链/访问限制/自定义伪静态。
func TestGenerateSiteConfRules(t *testing.T) {
	site := &model.Site{
		ID: 7, Domains: []string{"rules.example.com"}, Type: model.SiteTypeStatic, Mode: model.SiteModeStatic,
		Root: "/srv/rules", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
		Redirects: []model.SiteRedirect{
			{Enabled: true, Type: "path", From: "/old", To: "https://new.example.com/", Code: 301},
			{Enabled: true, Type: "host", From: "old.example.com", To: "https://rules.example.com", Code: 302},
			{Enabled: false, Type: "path", From: "/off", To: "/x", Code: 301},
		},
		ProxyRules: []model.SiteProxyRule{
			{Enabled: true, Path: "/api/", Target: "127.0.0.1:9000"},
			{Enabled: false, Path: "/off/", Target: "127.0.0.1:9001"},
		},
		Hotlink:   &model.SiteHotlink{Enabled: true, Domains: []string{"rules.example.com"}, Exts: []string{"jpg", "png"}},
		AccessCtl: &model.SiteAccessCtl{Mode: "deny", IPs: []string{"1.2.3.4", "10.0.0.0/8"}},
	}
	got := GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got,
		"location ^~ /old {",
		"return 301 https://new.example.com/;",
		"server_name old.example.com;",
		"return 302 https://rules.example.com$request_uri;",
		"location ^~ /api/ {",
		"proxy_pass http://127.0.0.1:9000;",
		`location ~* \.(jpg|png)$ {`,
		"valid_referers blocked rules.example.com;",
		"deny 1.2.3.4;",
		"deny 10.0.0.0/8;",
		"allow all;",
	)
	mustNotContain(t, got, "/off")

	// 白名单
	site.AccessCtl = &model.SiteAccessCtl{Mode: "allow", IPs: []string{"1.2.3.4"}}
	got = GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got, "allow 1.2.3.4;", "deny all;")

	// 自定义伪静态原样注入
	site.RewriteName = model.RewriteCustom
	site.RewriteCustom = "location /custom { return 200 'ok'; }"
	got = GenerateSiteConf(site, "", &SiteGenContext{})
	mustContain(t, got, "location /custom { return 200 'ok'; }")
}
