package service

import (
	"fmt"
	"path/filepath"
	"strings"

	"litepanel/internal/model"
)

// Nginx 默认端口。
const (
	nginxDefaultHTTPPort  = 80
	nginxDefaultHTTPSPort = 443
)

// disabledSiteConf 停用站点的占位内容(include 通配仍会加载该文件,注释不产生任何指令)。
const disabledSiteConf = "# 站点已停用\n"

// NginxPaths 面板托管的 Nginx 布局路径(<DataDir>/nginx 下)。
type NginxPaths struct {
	Dir           string // <DataDir>/nginx
	SitesDir      string // <DataDir>/nginx/sites
	ConfigPath    string // <DataDir>/nginx/nginx.conf
	LogPath       string // <DataDir>/nginx/nginx.log(error_log)
	PidPath       string // <DataDir>/nginx/nginx.pid
	MimeTypesPath string // 系统 mime.types 路径(空=内嵌最小 types 表)
	AcmeWebroot   string // ACME HTTP-01 挑战文件根目录
}

// WafGenContext WAF 注入上下文(Nginx 配置生成用;nil=不注入)。
// 由 WafService 按生效判定(全局开 && nginx 已安装 && 存在 enabled+Waf.Enabled 站点)构造。
// Nginx 版 WAF 为内置规则(攻击特征匹配 + limit_req 限流),非 Coraza/OWASP CRS。
type WafGenContext struct{}

// SiteActive 单站点 WAF 是否生效(上下文激活 && 站点已开)。
func (w *WafGenContext) SiteActive(site *model.Site) bool {
	return w != nil && site.Waf != nil && site.Waf.Enabled
}

// SiteGenContext 单站点配置生成上下文。
type SiteGenContext struct {
	HTTPPort     int
	HTTPSPort    int
	SiteLogDir   string // 站点访问/错误日志目录(空=不写站点日志指令)
	Waf          *WafGenContext
	AutoCertPath string // auto 模式已签发证书 fullchain 路径(空=尚未签发,先走 HTTP)
	AutoKeyPath  string
	AcmeWebroot  string // auto 模式 ACME 挑战目录(空=不输出挑战 location)
}

func (c *SiteGenContext) httpPort() int {
	if c == nil || c.HTTPPort <= 0 {
		return nginxDefaultHTTPPort
	}
	return c.HTTPPort
}

func (c *SiteGenContext) httpsPort() int {
	if c == nil || c.HTTPSPort <= 0 {
		return nginxDefaultHTTPSPort
	}
	return c.HTTPSPort
}

// siteHTTPPort 站点生效 HTTP 端口:站点自定义 ListenPort 优先,0 时用全局端口。
func (c *SiteGenContext) siteHTTPPort(site *model.Site) int {
	if site != nil && site.ListenPort > 0 {
		return site.ListenPort
	}
	return c.httpPort()
}

// siteHTTPSPort 站点生效 HTTPS 端口:站点自定义 HttpsPort 优先,0 时用全局端口。
func (c *SiteGenContext) siteHTTPSPort(site *model.Site) int {
	if site != nil && site.HttpsPort > 0 {
		return site.HttpsPort
	}
	return c.httpsPort()
}

// GenerateMainNginxConf 生成主 nginx.conf(纯函数):
// 面板以子进程方式托管 nginx(daemon off),配置/日志/pid/临时目录全部收在 <DataDir>/nginx,
// 不触碰系统 /etc/nginx。站点配置经 include sites/*.conf 聚合。
func GenerateMainNginxConf(paths NginxPaths, httpPort, httpsPort int) string {
	if httpPort <= 0 {
		httpPort = nginxDefaultHTTPPort
	}
	if httpsPort <= 0 {
		httpsPort = nginxDefaultHTTPSPort
	}
	var b strings.Builder
	b.WriteString("# LitePanel 托管的 Nginx 主配置(自动生成,请勿手改;站点配置在 sites/ 下)\n")
	b.WriteString("worker_processes auto;\n")
	fmt.Fprintf(&b, "pid %s;\n", nginxQuote(paths.PidPath))
	fmt.Fprintf(&b, "error_log %s warn;\n", nginxQuote(paths.LogPath))
	b.WriteString("\nevents {\n    worker_connections 1024;\n}\n\nhttp {\n")
	if paths.MimeTypesPath != "" {
		fmt.Fprintf(&b, "    include %s;\n", nginxQuote(paths.MimeTypesPath))
	} else {
		b.WriteString(nginxMimeTypesFallback)
	}
	b.WriteString(`    default_type application/octet-stream;
    sendfile on;
    tcp_nopush on;
    keepalive_timeout 65;
    server_tokens off;
    client_max_body_size 0;
    gzip on;
    gzip_types text/plain text/css application/json application/javascript text/xml application/xml image/svg+xml;
    access_log off;
    log_format litepanel_json escape=json '{"time":"$time_iso8601","remote_addr":"$remote_addr","method":"$request_method","uri":"$request_uri","status":$status,"body_bytes_sent":$body_bytes_sent,"request_time":$request_time,"http_referer":"$http_referer","http_user_agent":"$http_user_agent","host":"$host","request_id":"$request_id"}';
    log_format litepanel_waf escape=json '{"time":"$time_iso8601","remote_addr":"$remote_addr","method":"$request_method","uri":"$request_uri","status":$status,"body_bytes_sent":$body_bytes_sent,"request_time":$request_time,"http_referer":"$http_referer","http_user_agent":"$http_user_agent","host":"$host","request_id":"$request_id","waf_rule":"$waf_rule","waf_category":"$waf_category","waf_detail":"$waf_detail"}';
    map $http_upgrade $connection_upgrade {
        default upgrade;
        '' close;
    }
    limit_req_zone $binary_remote_addr zone=litepanel_waf:10m rate=10r/s;
    limit_req_status 429;
`)
	tmpBase := filepath.Join(paths.Dir, "tmp")
	fmt.Fprintf(&b, "    client_body_temp_path %s;\n", nginxQuote(filepath.Join(tmpBase, "client_body")))
	fmt.Fprintf(&b, "    proxy_temp_path %s;\n", nginxQuote(filepath.Join(tmpBase, "proxy")))
	fmt.Fprintf(&b, "    fastcgi_temp_path %s;\n", nginxQuote(filepath.Join(tmpBase, "fastcgi")))
	fmt.Fprintf(&b, "    uwsgi_temp_path %s;\n", nginxQuote(filepath.Join(tmpBase, "uwsgi")))
	fmt.Fprintf(&b, "    scgi_temp_path %s;\n", nginxQuote(filepath.Join(tmpBase, "scgi")))
	fmt.Fprintf(&b, `
    server {
        listen %d default_server;
        server_name _;
        # 定义 WAF 日志变量(无 WAF 站点时 log_format 引用也合法;WAF 站点内 set 覆盖)
        set $waf_rule "";
        set $waf_category "";
        set $waf_detail "";
        return 404;
    }
    server {
        listen %d ssl default_server;
        server_name _;
        ssl_reject_handshake on;
    }
`, httpPort, httpsPort)
	fmt.Fprintf(&b, "    include %s;\n}\n", nginxQuote(filepath.Join(paths.SitesDir, "*.conf")))
	return b.String()
}

const nginxMimeTypesFallback = `    types {
        text/html html htm;
        text/css css;
        text/javascript js mjs;
        application/json json;
        image/png png;
        image/jpeg jpg jpeg;
        image/gif gif;
        image/svg+xml svg;
        image/x-icon ico;
        image/webp webp;
        font/woff woff;
        font/woff2 woff2;
        application/pdf pdf;
        text/plain txt;
        application/xml xml;
        application/wasm wasm;
    }
`

// GenerateSiteConf 生成单个站点的 .conf 内容(纯函数)。
// upstream 字段应已由调用方解析(指向 docker 应用时替换为 127.0.0.1:<host 端口>)。
// 域名条目监听站点自定义端口(ListenPort/HttpsPort,0=全局 80/443);
// 地址条目(如 :8080)自带端口,不受自定义端口影响。主配置默认 server 不在此处。
func GenerateSiteConf(site *model.Site, phpFPMAddr string, ctx *SiteGenContext) string {
	if !site.Enabled {
		return disabledSiteConf
	}
	if ctx == nil {
		ctx = &SiteGenContext{}
	}
	var domainEntries, addrEntries []string
	for _, d := range site.Domains {
		if isSiteAddrEntry(d) {
			addrEntries = append(addrEntries, d)
		} else {
			domainEntries = append(domainEntries, d)
		}
	}
	var blocks []string
	if len(domainEntries) > 0 {
		certPath, keyPath := siteHTTPSCert(site, ctx)
		if certPath != "" {
			blocks = append(blocks, nginxServerBlock(site, phpFPMAddr, ctx, serverListen{
				port: ctx.siteHTTPSPort(site), ssl: true, names: domainEntries, certPath: certPath, keyPath: keyPath,
			}))
			blocks = append(blocks, nginxRedirectToHTTPSBlock(site, ctx, domainEntries))
		} else {
			blocks = append(blocks, nginxServerBlock(site, phpFPMAddr, ctx, serverListen{
				port: ctx.siteHTTPPort(site), names: domainEntries,
			}))
		}
	}
	for _, addr := range addrEntries {
		blocks = append(blocks, nginxServerBlock(site, phpFPMAddr, ctx, serverListen{addr: addr}))
	}
	for _, r := range site.Redirects {
		if r.Enabled && r.Type == siteRedirectHost && r.From != "" && r.To != "" {
			blocks = append(blocks, nginxHostRedirectBlock(site, ctx, r))
		}
	}
	return strings.Join(blocks, "\n") + "\n"
}

// siteHTTPSCert 站点当前可用的 HTTPS 证书(manual 用用户路径;auto 用已签发路径)。
func siteHTTPSCert(site *model.Site, ctx *SiteGenContext) (string, string) {
	switch site.HTTPSMode {
	case model.SiteHTTPSModeManual:
		if site.CertPath != "" && site.KeyPath != "" {
			return site.CertPath, site.KeyPath
		}
	case model.SiteHTTPSModeAuto:
		if ctx.AutoCertPath != "" && ctx.AutoKeyPath != "" {
			return ctx.AutoCertPath, ctx.AutoKeyPath
		}
	}
	return "", ""
}

type serverListen struct {
	addr     string
	port     int
	ssl      bool
	names    []string
	certPath string
	keyPath  string
}

func (l serverListen) listenLine() string {
	target := l.addr
	if target == "" {
		target = fmt.Sprintf("%d", l.port)
	}
	if l.ssl {
		return "listen " + target + " ssl;"
	}
	return "listen " + target + ";"
}

// nginxServerBlock 生成单个 server 块(站点主体)。
func nginxServerBlock(site *model.Site, phpFPMAddr string, ctx *SiteGenContext, listen serverListen) string {
	var lines []string
	lines = append(lines, listen.listenLine())
	if len(listen.names) > 0 {
		lines = append(lines, "server_name "+strings.Join(listen.names, " ")+";")
	} else {
		lines = append(lines, "server_name _;")
	}
	if listen.ssl {
		lines = append(lines,
			"ssl_certificate "+nginxQuote(listen.certPath)+";",
			"ssl_certificate_key "+nginxQuote(listen.keyPath)+";",
			"ssl_protocols TLSv1.2 TLSv1.3;",
			"ssl_prefer_server_ciphers off;",
			"ssl_session_cache shared:SSL:10m;",
			"ssl_session_timeout 1d;",
		)
	}
	if ctx.SiteLogDir != "" {
		format := "litepanel_json"
		if ctx.Waf.SiteActive(site) {
			format = "litepanel_waf"
		}
		lines = append(lines,
			fmt.Sprintf("access_log %s %s;", nginxQuote(filepath.Join(ctx.SiteLogDir, fmt.Sprintf("site-%d.log", site.ID))), format),
			fmt.Sprintf("error_log %s warn;", nginxQuote(filepath.Join(ctx.SiteLogDir, fmt.Sprintf("site-%d-error.log", site.ID)))),
		)
	}
	if site.HTTPSMode == model.SiteHTTPSModeAuto && ctx.AcmeWebroot != "" && !listen.ssl {
		lines = append(lines, "location ^~ /.well-known/acme-challenge/ {",
			"    root "+nginxQuote(ctx.AcmeWebroot)+";",
			"    try_files $uri =404;",
			"}")
	}
	if ctx.Waf.SiteActive(site) {
		lines = append(lines, wafFragment(site)...)
	}
	lines = append(lines, aclFragment(site.AccessCtl)...)
	if site.RewriteName == model.RewriteCustom && strings.TrimSpace(site.RewriteCustom) != "" {
		lines = append(lines, strings.Split(strings.Trim(site.RewriteCustom, "\n"), "\n")...)
	}
	if site.RewriteName == "discuz_x3" {
		lines = append(lines, discuzRewriteLines...)
	}
	if site.Mode == model.SiteModeStatic {
		lines = append(lines, "root "+nginxQuote(siteRunRoot(site))+";")
		indexDocs := site.IndexDocs
		if len(indexDocs) == 0 {
			if site.Type == model.SiteTypePHP {
				indexDocs = []string{"index.php", "index.html"}
			} else {
				indexDocs = []string{"index.html"}
			}
		}
		lines = append(lines, "index "+strings.Join(indexDocs, " ")+";")
	}
	for _, r := range site.Redirects {
		if r.Enabled && r.Type == siteRedirectPath && r.From != "" && r.To != "" {
			prefix := strings.TrimSuffix(strings.TrimSuffix(r.From, "*"), "/")
			lines = append(lines,
				"location ^~ "+prefix+" {",
				fmt.Sprintf("    return %d %s;", r.Code, nginxQuote(r.To)),
				"}")
		}
	}
	for _, r := range site.ProxyRules {
		if r.Enabled && r.Path != "" && r.Target != "" {
			lines = append(lines, proxyLocationLines(r.Path, r.Target)...)
		}
	}
	lines = append(lines, hotlinkFragment(site.Hotlink)...)
	if site.Mode == model.SiteModeStatic {
		if site.Type == model.SiteTypePHP {
			lines = append(lines, phpLocationLines(site, phpFPMAddr, ctx.SiteLogDir)...)
		}
		lines = append(lines,
			"location / {",
			"    try_files $uri $uri/ "+rewriteFallback(site)+";",
			"}")
	} else {
		lines = append(lines, proxyLocationLines("/", site.Upstream)...)
	}
	return "server {\n    " + strings.Join(lines, "\n    ") + "\n}"
}

// nginxRedirectToHTTPSBlock HTTP→HTTPS 跳转块(auto 模式保留 ACME 挑战路径)。
// 监听站点生效 HTTP 端口,跳转目标带站点生效 HTTPS 端口(443 时省略)。
func nginxRedirectToHTTPSBlock(site *model.Site, ctx *SiteGenContext, names []string) string {
	var lines []string
	lines = append(lines, fmt.Sprintf("listen %d;", ctx.siteHTTPPort(site)))
	lines = append(lines, "server_name "+strings.Join(names, " ")+";")
	if site.HTTPSMode == model.SiteHTTPSModeAuto && ctx.AcmeWebroot != "" {
		lines = append(lines, "location ^~ /.well-known/acme-challenge/ {",
			"    root "+nginxQuote(ctx.AcmeWebroot)+";",
			"    try_files $uri =404;",
			"}")
	}
	target := "https://$host"
	if ctx.siteHTTPSPort(site) != nginxDefaultHTTPSPort {
		target += fmt.Sprintf(":%d", ctx.siteHTTPSPort(site))
	}
	lines = append(lines, "location / {",
		"    return 301 "+target+"$request_uri;",
		"}")
	return "server {\n    " + strings.Join(lines, "\n    ") + "\n}"
}

// nginxHostRedirectBlock host 型重定向 server 块(目标自动拼 $request_uri)。
// 域名型来源监听所属站点的生效 HTTP 端口;地址型来源自带端口。
func nginxHostRedirectBlock(site *model.Site, ctx *SiteGenContext, r model.SiteRedirect) string {
	var lines []string
	if isSiteAddrEntry(r.From) {
		lines = append(lines, "listen "+r.From+";", "server_name _;")
	} else {
		lines = append(lines, fmt.Sprintf("listen %d;", ctx.siteHTTPPort(site)), "server_name "+r.From+";")
	}
	lines = append(lines, "location / {",
		fmt.Sprintf("    return %d %s$request_uri;", r.Code, strings.TrimSuffix(r.To, "/")),
		"}")
	return "server {\n    " + strings.Join(lines, "\n    ") + "\n}"
}

// 重定向类型
const (
	siteRedirectHost = "host"
	siteRedirectPath = "path"
)

// siteRunRoot 站点运行根目录:root 或 root/runDir(runDir 已校验)。
func siteRunRoot(site *model.Site) string {
	if site.RunDir == "" {
		return site.Root
	}
	return filepath.Join(site.Root, site.RunDir)
}

// rewriteFallback 伪静态模板对应的 try_files 回退目标。
func rewriteFallback(site *model.Site) string {
	switch site.RewriteName {
	case "generic", "wordpress", "laravel", "typecho", "discuz_x3":
		return "/index.php?$query_string"
	case "thinkphp":
		return "/index.php?s=$uri&$query_string"
	default:
		return "=404"
	}
}

var discuzRewriteLines = []string{
	`rewrite ^/forum-(\w+)-([0-9]+)\.html$ /forum.php?mod=forumdisplay&fid=$1&page=$2 last;`,
	`rewrite ^/thread-([0-9]+)-([0-9]+)-([0-9]+)\.html$ /forum.php?mod=viewthread&tid=$1&extra=page%3D$3&page=$2 last;`,
	`rewrite ^/space-(username|uid)-(.+)\.html$ /home.php?mod=space&$1=$2 last;`,
	`rewrite ^/archiver/(fid|tid)-([0-9]+)\.html$ /archiver/index.php?action=$1&value=$2 last;`,
}

// aclFragment 访问限制:allow 白名单 / deny 黑名单(Nginx allow/deny 指令)。
func aclFragment(acl *model.SiteAccessCtl) []string {
	if acl == nil || acl.Mode == "off" || len(acl.IPs) == 0 {
		return nil
	}
	var lines []string
	switch acl.Mode {
	case "allow":
		for _, ip := range acl.IPs {
			lines = append(lines, "allow "+ip+";")
		}
		lines = append(lines, "deny all;")
	case "deny":
		for _, ip := range acl.IPs {
			lines = append(lines, "deny "+ip+";")
		}
		lines = append(lines, "allow all;")
	}
	return lines
}

// hotlinkFragment 防盗链:valid_referers 校验 Referer 域名。
func hotlinkFragment(h *model.SiteHotlink) []string {
	if h == nil || !h.Enabled || len(h.Domains) == 0 || len(h.Exts) == 0 {
		return nil
	}
	exts := strings.Join(h.Exts, "|")
	referers := strings.Join(h.Domains, " ")
	none := ""
	if h.AllowEmpty {
		none = "none "
	}
	return []string{
		`location ~* \.(` + exts + `)$ {`,
		"    valid_referers " + none + "blocked " + referers + ";",
		"    if ($invalid_referer) { return 403; }",
		"    try_files $uri =404;",
		"}",
	}
}

// proxyLocationLines 反向代理 location(含 websocket 与转发头)。
func proxyLocationLines(path, target string) []string {
	loc := "location / {"
	if path != "/" {
		prefix := strings.TrimSuffix(path, "*")
		loc = "location ^~ " + prefix + " {"
	}
	return []string{
		loc,
		"    proxy_pass " + nginxProxyTarget(target) + ";",
		"    proxy_http_version 1.1;",
		"    proxy_set_header Host $host;",
		"    proxy_set_header X-Real-IP $remote_addr;",
		"    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;",
		"    proxy_set_header X-Forwarded-Proto $scheme;",
		"    proxy_set_header Upgrade $http_upgrade;",
		"    proxy_set_header Connection $connection_upgrade;",
		"    proxy_read_timeout 300s;",
		"    proxy_send_timeout 300s;",
		"}",
	}
}

// nginxProxyTarget 归一化反代目标:无 scheme 补 http://;带路径时拼 $request_uri 保留原始 URI。
func nginxProxyTarget(target string) string {
	t := strings.TrimSpace(target)
	if !strings.Contains(t, "://") {
		t = "http://" + t
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(t, "http://"), "https://")
	if i := strings.Index(rest, "/"); i >= 0 && strings.Trim(rest[i:], "/") != "" {
		return strings.TrimSuffix(t, "/") + "$request_uri"
	}
	return strings.TrimSuffix(t, "/")
}

// phpLocationLines PHP-FPM location(fastcgi,含每站错误日志与 open_basedir)。
func phpLocationLines(site *model.Site, phpFPMAddr, siteLogDir string) []string {
	pass := phpFPMAddr
	if strings.HasPrefix(pass, "unix/") {
		pass = "unix:" + strings.TrimPrefix(pass, "unix/")
	}
	lines := []string{
		`location ~ \.php(/|$) {`,
		"    fastcgi_pass " + pass + ";",
		"    fastcgi_index index.php;",
		`    fastcgi_split_path_info ^(.+\.php)(/.*)$;`,
		"    fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;",
		"    fastcgi_param PATH_INFO $fastcgi_path_info;",
		"    fastcgi_param QUERY_STRING $query_string;",
		"    fastcgi_param REQUEST_METHOD $request_method;",
		"    fastcgi_param CONTENT_TYPE $content_type;",
		"    fastcgi_param CONTENT_LENGTH $content_length;",
		"    fastcgi_param SCRIPT_NAME $fastcgi_script_name;",
		"    fastcgi_param REQUEST_URI $request_uri;",
		"    fastcgi_param DOCUMENT_URI $document_uri;",
		"    fastcgi_param DOCUMENT_ROOT $document_root;",
		"    fastcgi_param SERVER_PROTOCOL $server_protocol;",
		"    fastcgi_param REQUEST_SCHEME $scheme;",
		"    fastcgi_param HTTPS $https if_not_empty;",
		"    fastcgi_param GATEWAY_INTERFACE CGI/1.1;",
		"    fastcgi_param SERVER_SOFTWARE nginx;",
		"    fastcgi_param REMOTE_ADDR $remote_addr;",
		"    fastcgi_param REMOTE_PORT $remote_port;",
		"    fastcgi_param SERVER_ADDR $server_addr;",
		"    fastcgi_param SERVER_PORT $server_port;",
		"    fastcgi_param SERVER_NAME $server_name;",
		"    fastcgi_param REDIRECT_STATUS 200;",
	}
	if siteLogDir != "" {
		phpLog := filepath.Join(siteLogDir, fmt.Sprintf("site-%d-php.log", site.ID))
		lines = append(lines, "    fastcgi_param PHP_VALUE "+nginxQuote("error_log="+phpLog+"\nlog_errors=1\ndisplay_errors=0")+";")
	}
	if site.OpenBasedir {
		lines = append(lines, "    fastcgi_param PHP_ADMIN_VALUE "+nginxQuote("open_basedir="+siteRunRoot(site)+":/tmp:"+siteLogDir)+";")
	}
	lines = append(lines, "}")
	return lines
}

// wafFragment Nginx 内置 WAF 规则:攻击特征匹配(命中写 $waf_* 变量供访问日志采集入库)
// + limit_req 限流。blocking 模式命中直接 403;detection 模式仅记录放行。
// 规则按优先级低→高排列,后命中的覆盖先命中的(sqli 最高)。
func wafFragment(site *model.Site) []string {
	mode := model.WafModeDetection
	if site.Waf != nil && site.Waf.Mode != "" {
		mode = site.Waf.Mode
	}
	lines := []string{
		"limit_req zone=litepanel_waf burst=20 nodelay;",
		`set $waf_rule "";`,
		`set $waf_category "";`,
		`set $waf_detail "";`,
	}
	type rule struct {
		id, category, detail, cond string
	}
	rules := []rule{
		{"1006", "protocol", "异常请求方法", `$request_method !~ ^(GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)$`},
		{"1005", "scanner", "扫描器 User-Agent", `$http_user_agent ~* "(sqlmap|nikto|nmap|masscan|zgrab|dirbuster|gobuster|hydra)"`},
		{"1004", "lfi", "路径穿越/敏感文件", `$request_uri ~* "(\.\./|\.\.%2f|%2e%2e/|/etc/passwd|/etc/shadow|boot\.ini)"`},
		{"1003", "rce", "命令注入特征", `$request_uri ~* "(;|\||&&|\x60|\$\()\s*(cat|ls|id|whoami|wget|curl|bash|sh|nc)\b"`},
		{"1002", "xss", "XSS 特征", `$request_uri ~* "(<script|%3cscript|javascript:|onerror\s*=|onload\s*=|alert\s*\()"`},
		{"1001", "sqli", "SQL 注入特征", `$request_uri ~* "(union(\s|%20|\+)+select|select(\s|%20|\+).+from|insert(\s|%20|\+)+into|drop(\s|%20|\+)+table|(or|and)(\s|%20|\+)+(%27)?1(%27)?\s*(=|%3d)\s*(%27)?1|(%27|')(\s|%20|\+)*(or|and)(\s|%20|\+)*(%27|'))"`},
	}
	for _, r := range rules {
		lines = append(lines,
			"if ("+r.cond+") {",
			`    set $waf_rule "`+r.id+`";`,
			`    set $waf_category "`+r.category+`";`,
			`    set $waf_detail "`+r.detail+`";`,
			"}")
	}
	if mode == model.WafModeBlocking {
		lines = append(lines, `if ($waf_rule != "") { return 403; }`)
	}
	return lines
}

// nginxQuote 配置值引用:安全字符集原样输出,否则双引号包裹并转义。
// 调用方已校验拒绝换行/分号/花括号等注入字符(validate 阶段),此处为纵深防御。
func nginxQuote(s string) string {
	safe := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("_./:@%+=,-*", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", ``, "$", `\$`).Replace(s)
	return `"` + esc + `"`
}
