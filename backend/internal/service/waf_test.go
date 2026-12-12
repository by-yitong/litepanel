package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// newTestWafService 构造测试用 WAF 服务(独立临时数据目录,与 WebsiteService 互指)。
func newTestWafService(t *testing.T) (*WafService, *WebsiteService) {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	cfg := &config.Config{Port: "8899", DataDir: dir}
	ws := newWebsiteService(db, cfg, newTaskManager(db, dir), newDockerService(), newPHPFPMService(db, cfg))
	svc := newWafService(db, cfg, ws)
	ws.Waf = svc
	return svc, ws
}

// withFakeWafCaddy 落盘假 Caddy 二进制:list-modules 输出 http.handlers.waf(插件可用),
// 其余子命令(validate/reload/version 等)一律 exit 0。
func withFakeWafCaddy(t *testing.T, ws *WebsiteService) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ws.binaryPath), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \"$1\" in\n  list-modules) echo \"http.handlers.waf\";; \nesac\nexit 0\n"
	if err := os.WriteFile(ws.binaryPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// readFixtureLines 读取 testdata 审计日志样例(JSON 行数组)。
func readFixtureLines(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("读取样例失败: %v", err)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	return lines
}

// TestWafParseBlockedFixture 拦截样例:action=blocked、category=sqli、规则 ID 含 942100/949110、
// 噪音 920350 被剔除、CreatedAt 取 unix_timestamp 毫秒。
func TestWafParseBlockedFixture(t *testing.T) {
	lines := readFixtureLines(t, "fixture-blocked.jsonl")
	if len(lines) != 1 {
		t.Fatalf("拦截样例应 1 行: %d", len(lines))
	}
	ev, ok := parseWafAuditLine(7, lines[0])
	if !ok {
		t.Fatal("拦截样例应解析成功")
	}
	if ev.Action != WafEventActionBlocked {
		t.Fatalf("action 应 blocked: %s", ev.Action)
	}
	if ev.Category != "sqli" {
		t.Fatalf("category 应 sqli: %s", ev.Category)
	}
	if ev.TxID != "ZIwkmYBtAyFBVrCa" || ev.ClientIP != "127.0.0.1" || ev.Method != "GET" {
		t.Fatalf("基础字段不符: %+v", ev)
	}
	if !intIn(942100, ev.RuleIDs) || !intIn(949110, ev.RuleIDs) {
		t.Fatalf("规则 ID 应含 942100/949110: %v", ev.RuleIDs)
	}
	if intIn(920350, ev.RuleIDs) {
		t.Fatalf("噪音规则 920350 不应入库: %v", ev.RuleIDs)
	}
	if !strings.Contains(ev.Detail, "SQL Injection Attack Detected via libinjection") {
		t.Fatalf("Detail 应含首条非噪音 msg: %s", ev.Detail)
	}
	if !strings.Contains(ev.Detail, "Matched Data") {
		t.Fatalf("Detail 应含 data 摘要: %s", ev.Detail)
	}
	if got := ev.CreatedAt.UnixMilli(); got != 1792755436341 {
		t.Fatalf("CreatedAt 应为 unix_timestamp 毫秒: %d", got)
	}
}

// TestWafParseDetectedFixture 检测放行样例:action=detected,category=sqli。
func TestWafParseDetectedFixture(t *testing.T) {
	lines := readFixtureLines(t, "fixture-detected.jsonl")
	ev, ok := parseWafAuditLine(7, lines[0])
	if !ok {
		t.Fatal("检测样例应解析成功")
	}
	if ev.Action != WafEventActionDetected {
		t.Fatalf("action 应 detected: %s", ev.Action)
	}
	if ev.Category != "sqli" {
		t.Fatalf("category 应 sqli: %s", ev.Category)
	}
}

// TestWafParseNoiseFiltered 仅含噪音规则(920350)的事件整条跳过;坏 JSON 行跳过;
// 多 attack tag 按优先级取最高;未知 tag 归 other 且原始 tag 保留在 Detail。
func TestWafParseNoiseFiltered(t *testing.T) {
	noiseOnly := `{"transaction":{"unix_timestamp":1792755436341995231,"id":"NOISE0001","client_ip":"127.0.0.1","request":{"method":"GET","uri":"/"},"is_interrupted":true},"messages":[{"error_message":"[client \"127.0.0.1\"] Coraza: Warning. Host header is a numeric IP address [id \"920350\"] [tag \"attack-protocol\"]"}]}`
	if _, ok := parseWafAuditLine(1, noiseOnly); ok {
		t.Fatal("仅噪音规则的事件应被过滤")
	}
	if _, ok := parseWafAuditLine(1, "{not json"); ok {
		t.Fatal("坏 JSON 行应跳过")
	}

	multi := `{"transaction":{"unix_timestamp":1792755436341995231,"id":"MULTI0001","client_ip":"1.2.3.4","request":{"method":"POST","uri":"/x"},"is_interrupted":false},"messages":[{"error_message":"[id \"953100\"] [msg \"XSS\"] [tag \"attack-xss\"]"},{"error_message":"[id \"942100\"] [msg \"SQLi\"] [tag \"attack-sqli\"]"}]}`
	ev, ok := parseWafAuditLine(1, multi)
	if !ok {
		t.Fatal("多 tag 事件应解析成功")
	}
	if ev.Category != "sqli" {
		t.Fatalf("sqli 优先级应高于 xss: %s", ev.Category)
	}

	unknown := `{"transaction":{"unix_timestamp":1792755436341995231,"id":"UNK00001","client_ip":"1.2.3.4","request":{"method":"GET","uri":"/y"},"is_interrupted":false},"messages":[{"error_message":"[id \"111111\"] [msg \"Weird rule\"] [tag \"attack-session-fixation\"]"}]}`
	ev, ok = parseWafAuditLine(1, unknown)
	if !ok {
		t.Fatal("未知 tag 事件应解析成功")
	}
	if ev.Category != wafCategoryOther {
		t.Fatalf("未知 tag 应归 other: %s", ev.Category)
	}
	if !strings.Contains(ev.Detail, "session-fixation") {
		t.Fatalf("原始 tag 应保留在 Detail: %s", ev.Detail)
	}
}

func intIn(v int, list []int) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// TestWafCollectorDedupAndIncrement 采集器:首次全量入库 → 二次读取不重复(TxID 唯一索引)
// → 追加新行增量入库;坏 JSON 行跳过;SiteName 取站点主域名快照。
func TestWafCollectorDedupAndIncrement(t *testing.T) {
	svc, _ := newTestWafService(t)
	site := model.Site{Domains: []string{"waf.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy, Upstream: "127.0.0.1:8080", Enabled: true}
	if err := svc.DB.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(svc.auditDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := svc.AuditLogPath(site.ID)
	if err := os.WriteFile(logPath, []byte(readFixtureLines(t, "fixture-blocked.jsonl")[0]+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc.collectOnce()
	var count int64
	svc.DB.Model(&model.WafEvent{}).Count(&count)
	if count != 1 {
		t.Fatalf("首次采集应入库 1 条: %d", count)
	}
	var first model.WafEvent
	svc.DB.First(&first)
	if first.SiteName != "waf.example.com" || first.SiteID != site.ID {
		t.Fatalf("事件应带站点快照: %+v", first)
	}

	// 同文件二次读取:offset 生效 + TxID 唯一索引兜底,不重复
	svc.collectOnce()
	svc.DB.Model(&model.WafEvent{}).Count(&count)
	if count != 1 {
		t.Fatalf("二次采集不应重复入库: %d", count)
	}

	// 追加坏行 + 新事件(detected 样例):坏行跳过,新行入库
	af, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := af.WriteString("{broken json}\n" + readFixtureLines(t, "fixture-detected.jsonl")[0] + "\n"); err != nil {
		t.Fatal(err)
	}
	af.Close()
	svc.collectOnce()
	svc.DB.Model(&model.WafEvent{}).Count(&count)
	if count != 2 {
		t.Fatalf("追加采集后应 2 条: %d", count)
	}
	var detected model.WafEvent
	if err := svc.DB.Where("action = ?", WafEventActionDetected).First(&detected).Error; err != nil {
		t.Fatalf("应存在 detected 事件: %v", err)
	}
}

// TestWafUpdateConfigValidation defaultMode 校验:非法值 400,合法值落库。
func TestWafUpdateConfigValidation(t *testing.T) {
	svc, _ := newTestWafService(t)
	if _, err := svc.UpdateConfig(true, "auto"); err == nil {
		t.Fatal("非法 defaultMode 应 400")
	} else if he, ok := err.(*HTTPError); !ok || he.Code != 400 {
		t.Fatalf("应 400: %v", err)
	}
	cfg, err := svc.UpdateConfig(true, model.WafModeBlocking)
	if err != nil {
		t.Fatalf("合法更新失败: %v", err)
	}
	if !cfg.Enabled || cfg.DefaultMode != model.WafModeBlocking {
		t.Fatalf("配置未生效: %+v", cfg)
	}
	// 默认行 ensure:首次 Config 创建 detection 默认
	svc2, _ := newTestWafService(t)
	def, err := svc2.Config()
	if err != nil || def.Enabled || def.DefaultMode != model.WafModeDetection || def.ID != 1 {
		t.Fatalf("默认配置不符: %+v err=%v", def, err)
	}
}

// TestWafGenContextMatrix 生效判定矩阵:全局开 × 站点开 × 插件可用/不可用。
func TestWafGenContextMatrix(t *testing.T) {
	svc, ws := newTestWafService(t)
	withFakeWafCaddy(t, ws)
	wafSite := model.Site{
		Domains: []string{"m.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:9000", Enabled: true, Waf: &model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking},
	}
	if err := svc.DB.Create(&wafSite).Error; err != nil {
		t.Fatal(err)
	}
	sites := []model.Site{wafSite}
	enable := func(on bool) {
		if _, err := svc.UpdateConfig(on, model.WafModeDetection); err != nil {
			t.Fatalf("更新全局配置失败: %v", err)
		}
	}

	// 全局关 → nil
	enable(false)
	if ctx := svc.GenContextFor(sites); ctx != nil {
		t.Fatal("全局关时应降级为 nil")
	}
	// 全局开 + 插件可用 → 注入
	enable(true)
	ctx := svc.GenContextFor(sites)
	if ctx == nil {
		t.Fatal("全局开且插件可用时应注入")
	}
	if ctx.AuditDir != svc.auditDir {
		t.Fatalf("AuditDir 不符: %s", ctx.AuditDir)
	}
	// 插件不可用(list-modules 无 http.handlers.waf)→ 降级 nil
	svc.listModFn = func(bin string) (string, error) { return "http.handlers.reverse_proxy\n", nil }
	if ctx := svc.GenContextFor(sites); ctx != nil {
		t.Fatal("插件不可用时应降级为 nil")
	}
	// 无 WAF 站点 → nil
	svc.listModFn = nil
	noWaf := wafSite
	noWaf.Waf = nil
	if ctx := svc.GenContextFor([]model.Site{noWaf}); ctx != nil {
		t.Fatal("无 WAF 站点时应为 nil")
	}
}

// TestWafUpdateConfigAppliesCaddyfile 端到端:改 WafConfig 后走 applyConfig 管线,
// 落盘的 Caddyfile 含 order 行、站点 conf 含 coraza_waf 块(SecRuleEngine/SecAuditLog 按站点模式)。
// 以假 Caddy 二进制模拟插件可用与 validate/reload 通过,即验收标准 3 的可重复验证脚本。
func TestWafUpdateConfigAppliesCaddyfile(t *testing.T) {
	svc, ws := newTestWafService(t)
	withFakeWafCaddy(t, ws) // IsInstalled=true → validate/reload 走假二进制
	site := model.Site{
		UserID: 1, Domains: []string{"e2e.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:7000", HTTPSMode: model.SiteHTTPSModeAuto, Enabled: true,
		Waf: &model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking},
	}
	if err := svc.DB.Create(&site).Error; err != nil {
		t.Fatal(err)
	}

	// 全局关闭时先应用一次:无任何 coraza_waf 内容
	if _, err := svc.UpdateConfig(false, model.WafModeDetection); err != nil {
		t.Fatal(err)
	}
	mainB, _ := os.ReadFile(ws.configPath)
	siteB, _ := os.ReadFile(ws.siteConfPath(site.ID))
	if strings.Contains(string(mainB), "coraza_waf") || strings.Contains(string(siteB), "coraza_waf") {
		t.Fatal("全局关闭时不应注入 coraza_waf")
	}

	// 打开全局:主文件含 order 行,站点 conf 含 coraza_waf 块
	if _, err := svc.UpdateConfig(true, model.WafModeDetection); err != nil {
		t.Fatalf("启用 WAF 失败: %v", err)
	}
	mainB, _ = os.ReadFile(ws.configPath)
	if !strings.Contains(string(mainB), "order coraza_waf first") {
		t.Fatalf("主文件应含 order coraza_waf first:\n%s", mainB)
	}
	siteB, _ = os.ReadFile(ws.siteConfPath(site.ID))
	for _, want := range []string{
		"coraza_waf {",
		"load_owasp_crs",
		"SecRuleEngine On",
		"SecAuditLog " + svc.AuditLogPath(site.ID),
		"SecAuditLogFormat JSON",
	} {
		if !strings.Contains(string(siteB), want) {
			t.Fatalf("站点 conf 应含 %q:\n%s", want, siteB)
		}
	}
	if strings.Contains(string(siteB), "SecRuleEngine DetectionOnly") {
		t.Fatalf("blocking 站点应为 SecRuleEngine On:\n%s", siteB)
	}
}

// TestWafListEventsPermission 非 admin 仅见自己有权限站点(归属)的事件,admin 全量;
// stats 同口径(topSites 限自己站点)。
func TestWafListEventsPermission(t *testing.T) {
	svc, _ := newTestWafService(t)
	adminSite := model.Site{UserID: 1, Domains: []string{"a.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy, Upstream: "127.0.0.1:1", Enabled: true}
	bobSite := model.Site{UserID: 2, Domains: []string{"b.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy, Upstream: "127.0.0.1:2", Enabled: true}
	if err := svc.DB.Create(&adminSite).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Create(&bobSite).Error; err != nil {
		t.Fatal(err)
	}
	for _, ev := range []*model.WafEvent{
		{TxID: "T-ADMIN-1", SiteID: adminSite.ID, SiteName: "a.example.com", ClientIP: "9.9.9.9", Category: "sqli", Action: WafEventActionBlocked},
		{TxID: "T-BOB-1", SiteID: bobSite.ID, SiteName: "b.example.com", ClientIP: "8.8.8.8", Category: "xss", Action: WafEventActionDetected},
	} {
		if err := svc.DB.Create(ev).Error; err != nil {
			t.Fatal(err)
		}
	}

	bob := &Viewer{ID: 2, Username: "bob", Role: "user"}
	items, total, err := svc.ListEvents(bob, WafEventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].SiteID != bobSite.ID {
		t.Fatalf("bob 应只见自己站点事件: total=%d items=%+v", total, items)
	}
	// bob 过滤他人 siteId → 空结果
	items, total, _ = svc.ListEvents(bob, WafEventFilter{SiteID: adminSite.ID})
	if total != 0 || len(items) != 0 {
		t.Fatalf("bob 过滤他人站点应为空: %+v", items)
	}
	// admin 全量
	items, total, _ = svc.ListEvents(testAdminViewer, WafEventFilter{})
	if total != 2 || len(items) != 2 {
		t.Fatalf("admin 应见全部: total=%d", total)
	}

	// stats:bob topSites 仅自己站点
	stats, err := svc.Stats(bob, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.TopSites) != 1 || stats.TopSites[0].SiteID != bobSite.ID || stats.TopSites[0].Name != "b.example.com" {
		t.Fatalf("bob stats topSites 不符: %+v", stats.TopSites)
	}
	if stats.Today.Events != 1 || stats.Today.Detected != 1 || stats.Today.Blocked != 0 {
		t.Fatalf("bob stats today 不符: %+v", stats.Today)
	}
	// admin stats 覆盖两站
	adminStats, err := svc.Stats(testAdminViewer, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(adminStats.TopSites) != 2 {
		t.Fatalf("admin stats topSites 应 2 项: %+v", adminStats.TopSites)
	}

	// bob 有两个可见站点时,按其一过滤只返回该站点事件(非 admin siteId 过滤回归)
	bobSite2 := model.Site{UserID: 2, Domains: []string{"b2.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy, Upstream: "127.0.0.1:3", Enabled: true}
	if err := svc.DB.Create(&bobSite2).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Create(&model.WafEvent{TxID: "T-BOB-2", SiteID: bobSite2.ID, SiteName: "b2.example.com", ClientIP: "7.7.7.7", Category: "sqli", Action: WafEventActionBlocked}).Error; err != nil {
		t.Fatal(err)
	}
	items, total, _ = svc.ListEvents(bob, WafEventFilter{SiteID: bobSite2.ID})
	if total != 1 || len(items) != 1 || items[0].SiteID != bobSite2.ID {
		t.Fatalf("bob 按自己站点过滤应只返回该站点事件: total=%d items=%+v", total, items)
	}
}

// TestWafSiteIDFromAuditPath 文件名解析:合法提取 SiteID,非法(前缀不符/非数字)拒绝。
func TestWafSiteIDFromAuditPath(t *testing.T) {
	if id, ok := wafSiteIDFromAuditPath("/data/caddy/waf/audit-site-42.log"); !ok || id != 42 {
		t.Fatalf("应解析 42: %d %v", id, ok)
	}
	if _, ok := wafSiteIDFromAuditPath("/data/caddy/waf/audit-site-x.log"); ok {
		t.Fatal("非数字 ID 应拒绝")
	}
	if _, ok := wafSiteIDFromAuditPath("/data/caddy/waf/other.log"); ok {
		t.Fatal("前缀不符应拒绝")
	}
}

// TestWafSweepExpired 过期清理:90 天前的事件被删除,新事件保留。
func TestWafSweepExpired(t *testing.T) {
	svc, _ := newTestWafService(t)
	old := &model.WafEvent{TxID: "T-OLD", CreatedAt: time.Now().Add(-91 * 24 * time.Hour)}
	fresh := &model.WafEvent{TxID: "T-NEW", CreatedAt: time.Now().Add(-24 * time.Hour)}
	if err := svc.DB.Create(old).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Create(fresh).Error; err != nil {
		t.Fatal(err)
	}
	svc.sweepExpired()
	var count int64
	svc.DB.Model(&model.WafEvent{}).Count(&count)
	if count != 1 {
		t.Fatalf("过期清理后应剩 1 条: %d", count)
	}
	var left model.WafEvent
	svc.DB.First(&left)
	if left.TxID != "T-NEW" {
		t.Fatalf("应保留新事件: %+v", left)
	}
}
