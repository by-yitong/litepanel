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
	t.Setenv("LITEPANEL_NGINX_BIN", filepath.Join(dir, "no-nginx"))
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

// withFakeWafNginx 注入假 nginx(WAF 可用前提)。
func withFakeWafNginx(t *testing.T, ws *WebsiteService) {
	t.Helper()
	withFakeNginxBinary(t, ws, true)
}

const wafBlockedLine = `{"time":"2026-12-29T21:00:00+08:00","remote_addr":"127.0.0.1","method":"GET","uri":"/?q=1 union select password","status":403,"request_id":"req-blocked-1","waf_rule":"1001","waf_category":"sqli","waf_detail":"SQL 注入特征"}`
const wafDetectedLine = `{"time":"2026-12-29T21:01:00+08:00","remote_addr":"1.2.3.4","method":"GET","uri":"/?q=<script>","status":200,"request_id":"req-detected-1","waf_rule":"1002","waf_category":"xss","waf_detail":"XSS 特征"}`

// TestWafParseBlockedLine 拦截行:action=blocked、category=sqli、规则 1001。
func TestWafParseBlockedLine(t *testing.T) {
	ev, ok := parseWafAuditLine(7, wafBlockedLine)
	if !ok {
		t.Fatal("拦截行应解析成功")
	}
	if ev.Action != WafEventActionBlocked || ev.Category != "sqli" {
		t.Fatalf("action/category 不符: %+v", ev)
	}
	if ev.TxID != "req-blocked-1" || ev.ClientIP != "127.0.0.1" || ev.Method != "GET" {
		t.Fatalf("基础字段不符: %+v", ev)
	}
	if !intIn(1001, ev.RuleIDs) {
		t.Fatalf("规则 ID 应含 1001: %v", ev.RuleIDs)
	}
	if ev.CreatedAt.Year() != 2026 {
		t.Fatalf("CreatedAt 应取日志时间: %v", ev.CreatedAt)
	}
}

// TestWafParseDetectedLine 检测放行行:action=detected,category=xss。
func TestWafParseDetectedLine(t *testing.T) {
	ev, ok := parseWafAuditLine(7, wafDetectedLine)
	if !ok || ev.Action != WafEventActionDetected || ev.Category != "xss" {
		t.Fatalf("检测行不符: %+v ok=%v", ev, ok)
	}
}

// TestWafParseSkipsNonWaf 无 waf_rule 的普通访问行与坏 JSON 跳过;未知类别归 other。
func TestWafParseSkipsNonWaf(t *testing.T) {
	if _, ok := parseWafAuditLine(1, `{"time":"2026-12-29T21:00:00+08:00","remote_addr":"127.0.0.1","method":"GET","uri":"/","status":200,"request_id":"r1","waf_rule":"","waf_category":"","waf_detail":""}`); ok {
		t.Fatal("无命中行应跳过")
	}
	if _, ok := parseWafAuditLine(1, "{not json"); ok {
		t.Fatal("坏 JSON 行应跳过")
	}
	ev, ok := parseWafAuditLine(1, `{"time":"2026-12-29T21:00:00+08:00","remote_addr":"1.2.3.4","method":"GET","uri":"/y","status":200,"request_id":"r2","waf_rule":"1099","waf_category":"weird","waf_detail":"x"}`)
	if !ok || ev.Category != wafCategoryOther {
		t.Fatalf("未知类别应归 other: %+v", ev)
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
	if err := os.MkdirAll(svc.siteLogDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(svc.siteLogDir, "site-1.log")
	if err := os.WriteFile(logPath, []byte(wafBlockedLine+"\n"), 0o644); err != nil {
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
	if _, err := af.WriteString("{broken json}\n" + wafDetectedLine + "\n"); err != nil {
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

// TestWafGenContextMatrix 生效判定矩阵:全局开 × 站点开 × nginx 可用/不可用。
func TestWafGenContextMatrix(t *testing.T) {
	svc, ws := newTestWafService(t)
	withFakeWafNginx(t, ws)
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
	// 全局开 + nginx 可用 → 注入
	enable(true)
	if ctx := svc.GenContextFor(sites); ctx == nil {
		t.Fatal("全局开且 nginx 可用时应注入")
	}
	// nginx 不可用 → 降级 nil
	t.Setenv("LITEPANEL_NGINX_BIN", filepath.Join(t.TempDir(), "no-nginx"))
	if ctx := svc.GenContextFor(sites); ctx != nil {
		t.Fatal("nginx 不可用时应降级为 nil")
	}
	withFakeWafNginx(t, ws)
	// 无 WAF 站点 → nil
	noWaf := wafSite
	noWaf.Waf = nil
	if ctx := svc.GenContextFor([]model.Site{noWaf}); ctx != nil {
		t.Fatal("无 WAF 站点时应为 nil")
	}
}

// TestWafUpdateConfigAppliesNginxConf 端到端:改 WafConfig 后走 applyConfig 管线,
// 站点 conf 含内置 WAF 规则(limit_req/$waf_rule/blocking 403)。
func TestWafUpdateConfigAppliesNginxConf(t *testing.T) {
	svc, ws := newTestWafService(t)
	withFakeWafNginx(t, ws)
	site := model.Site{
		UserID: 1, Domains: []string{"e2e.example.com"}, Type: model.SiteTypeProxy, Mode: model.SiteModeProxy,
		Upstream: "127.0.0.1:7000", HTTPSMode: model.SiteHTTPSModeHTTP, Enabled: true,
		Waf: &model.SiteWaf{Enabled: true, Mode: model.WafModeBlocking},
	}
	if err := svc.DB.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateConfig(false, model.WafModeDetection); err != nil {
		t.Fatal(err)
	}
	siteB, _ := os.ReadFile(ws.siteConfPath(site.ID))
	if strings.Contains(string(siteB), "limit_req") {
		t.Fatal("全局关闭时不应注入 WAF 规则")
	}
	if _, err := svc.UpdateConfig(true, model.WafModeDetection); err != nil {
		t.Fatalf("启用 WAF 失败: %v", err)
	}
	siteB, _ = os.ReadFile(ws.siteConfPath(site.ID))
	for _, want := range []string{"limit_req zone=litepanel_waf", "set $waf_rule", `if ($waf_rule != "") { return 403; }`, "litepanel_waf;"} {
		if !strings.Contains(string(siteB), want) {
			t.Fatalf("站点 conf 应含 %q:\n%s", want, siteB)
		}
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
	if id, ok := wafSiteIDFromLogPath("/data/logs/sites/site-42.log"); !ok || id != 42 {
		t.Fatalf("应解析 42: %d %v", id, ok)
	}
	if _, ok := wafSiteIDFromLogPath("/data/logs/sites/site-x.log"); ok {
		t.Fatal("非数字 ID 应拒绝")
	}
	if _, ok := wafSiteIDFromLogPath("/data/logs/sites/site-42-error.log"); ok {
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
