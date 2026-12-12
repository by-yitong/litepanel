// WAF 模块(P1):全局/站点级配置、Caddy 插件探测、Coraza 审计日志事件采集与查询统计。
// 底层为定制 Caddy 内嵌的 coraza-caddy 插件(指令 coraza_waf,模块 ID http.handlers.waf),
// 站点流量经 Caddy 子进程过滤,攻击事件由后台采集器从审计日志解析入库。
package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// wafCaddyModuleID 定制 Caddy 内嵌的 Coraza 插件模块 ID(list-modules 探测目标)。
const wafCaddyModuleID = "http.handlers.waf"

// wafCategeryPriority 类别优先级:命中多个 attack-* tag 时取最高(小值优先)。
var wafCategoryPriority = map[string]int{
	"sqli":     1,
	"xss":      2,
	"rce":      3,
	"lfi":      4,
	"rfi":      5,
	"scanner":  6,
	"protocol": 7,
}

// wafCategoryOther 未命中 attack tag 或不在优先级表内的类别。
const wafCategoryOther = "other"

// WafEventAction 事件动作。
const (
	WafEventActionBlocked  = "blocked"  // 拦截(is_interrupted=true)
	WafEventActionDetected = "detected" // 检测放行
)

// wafNoiseRuleIDs 噪音规则黑名单:920350(Host header 为数字 IP,面板场景常见误报)。
// 事件必须至少含一条非黑名单 message,否则整条跳过不入库。
var wafNoiseRuleIDs = map[int]bool{920350: true}

// 审计日志 message 字段提取正则(error_message 内的 Coraza 键值对)。
var (
	wafRuleIDRe = regexp.MustCompile(`\[id "(\d+)"\]`)
	wafTagRe    = regexp.MustCompile(`\[tag "([^"]*)"\]`)
	wafMsgRe    = regexp.MustCompile(`\[msg "([^"]*)"\]`)
	wafDataRe   = regexp.MustCompile(`\[data "([^"]*)"\]`)
)

// 采集器常量。
const (
	wafCollectInterval = 2 * time.Second // 采集 tick
	wafEventRetention  = 90 * 24 * time.Hour
	wafSweepInterval   = time.Hour
)

// WafStatus GET /waf/status 载荷。
type WafStatus struct {
	Available     bool   `json:"available"`     // 定制 Caddy 是否内嵌 coraza_waf 插件
	CaddyRunning  bool   `json:"caddyRunning"`  // Caddy 进程是否运行
	ActiveSites   int    `json:"activeSites"`   // WAF 生效站点数(全局开 && 插件可用 && 站点开)
	GlobalEnabled bool   `json:"globalEnabled"` // 全局 WAF 开关
	DefaultMode   string `json:"defaultMode"`   // 全局默认模式 detection | blocking
}

// WafEventFilter GET /waf/events 筛选参数。
type WafEventFilter struct {
	SiteID   uint
	Category string
	Action   string
	IP       string
	Page     int
	PageSize int
}

// WafStats GET /waf/stats 载荷(统计范围近 N 天,TOP 均 limit 5)。
type WafStats struct {
	Today         WafStatsToday       `json:"today"`
	Series        []WafStatsDayCount  `json:"series"`
	TopCategories []WafStatsNameCount `json:"topCategories"`
	TopIps        []WafStatsIPCount   `json:"topIps"`
	TopSites      []WafStatsSiteCount `json:"topSites"`
}

// WafStatsToday 今日计数。
type WafStatsToday struct {
	Events   int `json:"events"`
	Blocked  int `json:"blocked"`
	Detected int `json:"detected"`
}

// WafStatsDayCount 按日计数(series 项)。
type WafStatsDayCount struct {
	Date    string `json:"date"` // 本地时区日期 YYYY-MM-DD
	Events  int    `json:"events"`
	Blocked int    `json:"blocked"`
}

// WafStatsNameCount 类别 TOP 项。
type WafStatsNameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// WafStatsIPCount 来源 IP TOP 项。
type WafStatsIPCount struct {
	IP    string `json:"ip"`
	Count int    `json:"count"`
}

// WafStatsSiteCount 站点 TOP 项。
type WafStatsSiteCount struct {
	SiteID uint   `json:"siteId"`
	Name   string `json:"name"`
	Count  int    `json:"count"`
}

// WafService WAF 模块:配置读写、插件探测、审计日志采集器、事件查询与统计。
type WafService struct {
	DB               *gorm.DB
	Cfg              *config.Config
	Websites         *WebsiteService // 配置更新后走 applyConfig 管线热加载;nil 时跳过联动
	auditDir         string
	binaryFn         func() string                    // Caddy 二进制路径(测试可注入)
	listModFn        func(bin string) (string, error) // list-modules 执行(测试可注入;nil → wafExecListModules)
	mu               sync.Mutex
	offsets          map[string]int64 // 审计日志文件 → 已消费字节 offset(内存态,重启从头读,靠 TxID 唯一索引去重)
	stopCh           chan struct{}
	lastSweep        time.Time
	collectorStarted bool // StartCollector 幂等标记
}

// wafExecListModules 生产实现:执行 <caddy> list-modules(10s 超时,合并输出)。
func wafExecListModules(bin string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "list-modules").CombinedOutput()
	return string(out), err
}

// newWafService 构造 WAF 服务。
func newWafService(db *gorm.DB, cfg *config.Config, websites *WebsiteService) *WafService {
	binPath := ""
	if websites != nil {
		binPath = websites.binaryPath
	}
	return &WafService{
		DB:       db,
		Cfg:      cfg,
		Websites: websites,
		auditDir: filepath.Join(cfg.DataDir, "caddy", "waf"),
		binaryFn: func() string {
			if binPath != "" {
				return binPath
			}
			return filepath.Join(cfg.DataDir, "caddy", "caddy")
		},
		offsets: map[string]int64{},
		stopCh:  make(chan struct{}),
	}
}

// AuditDir 审计日志目录(<DataDir>/caddy/waf)。
func (s *WafService) AuditDir() string { return s.auditDir }

// AuditLogPath 站点审计日志文件路径 <auditDir>/audit-site-<ID>.log。
func (s *WafService) AuditLogPath(siteID uint) string {
	return filepath.Join(s.auditDir, fmt.Sprintf("audit-site-%d.log", siteID))
}

// Available 定制 Caddy 是否内嵌 coraza_waf 插件:执行 <caddy> list-modules,
// 输出包含 http.handlers.waf 即 true;caddy 未安装/命令失败 → false(不缓存,实时探测)。
func (s *WafService) Available() bool {
	bin := s.binaryFn()
	if info, err := os.Stat(bin); err != nil || info.IsDir() {
		return false
	}
	listFn := s.listModFn
	if listFn == nil {
		listFn = wafExecListModules
	}
	out, err := listFn(bin)
	if err != nil {
		return false
	}
	return strings.Contains(out, wafCaddyModuleID)
}

// EnsureConfig 确保全局 WAF 配置单行存在(启动时调用,幂等;失败仅记日志)。
func (s *WafService) EnsureConfig() {
	_ = os.MkdirAll(s.auditDir, 0o755)
	if _, err := s.Config(); err != nil {
		log.Printf("[litepanel] 初始化 WAF 配置失败: %v", err)
	}
}

// Config 读取全局 WAF 配置(单行表 ID=1;不存在时创建默认行)。
func (s *WafService) Config() (model.WafConfig, error) {
	var cfg model.WafConfig
	err := s.DB.First(&cfg, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		cfg = model.WafConfig{ID: 1, Enabled: false, DefaultMode: model.WafModeDetection}
		if err := s.DB.Create(&cfg).Error; err != nil {
			return model.WafConfig{}, Errf(500, "创建 WAF 配置失败: %v", err)
		}
		return cfg, nil
	}
	if err != nil {
		return model.WafConfig{}, Errf(500, "查询 WAF 配置失败: %v", err)
	}
	if cfg.DefaultMode == "" { // 容错:历史/异常行回填默认
		cfg.DefaultMode = model.WafModeDetection
	}
	return cfg, nil
}

// UpdateConfig 更新全局配置(defaultMode ∈ detection/blocking),保存后走 applyConfig 管线热加载。
func (s *WafService) UpdateConfig(enabled bool, defaultMode string) (*model.WafConfig, error) {
	if defaultMode != model.WafModeDetection && defaultMode != model.WafModeBlocking {
		return nil, Errf(400, "defaultMode 仅支持 detection/blocking")
	}
	cfg, err := s.Config()
	if err != nil {
		return nil, err
	}
	cfg.Enabled = enabled
	cfg.DefaultMode = defaultMode
	if err := s.DB.Save(&cfg).Error; err != nil {
		return nil, Errf(500, "保存 WAF 配置失败: %v", err)
	}
	if s.Websites != nil {
		if err := s.Websites.applyConfig(); err != nil {
			return &cfg, err
		}
	}
	return &cfg, nil
}

// GenContextFor 计算站点配置生成用 WAF 上下文(nil=不注入):
// 全局开 && 存在 enabled+Waf.Enabled 站点 && 插件可用(降级);同时确保审计目录存在。
func (s *WafService) GenContextFor(sites []model.Site) *WafGenContext {
	cfg, err := s.Config()
	if err != nil || !cfg.Enabled {
		return nil
	}
	active := false
	for i := range sites {
		if sites[i].Enabled && sites[i].Waf != nil && sites[i].Waf.Enabled {
			active = true
			break
		}
	}
	if !active || !s.Available() {
		return nil
	}
	if err := os.MkdirAll(s.auditDir, 0o755); err != nil {
		log.Printf("[litepanel] 创建 WAF 审计目录失败 %s: %v", s.auditDir, err)
		return nil
	}
	return &WafGenContext{AuditDir: s.auditDir}
}

// Status WAF 当前状态(/waf/status;Available 实时探测)。
func (s *WafService) Status() (*WafStatus, error) {
	cfg, err := s.Config()
	if err != nil {
		return nil, err
	}
	available := s.Available()
	activeSites := 0
	if cfg.Enabled && available {
		var sites []model.Site
		if err := s.DB.Find(&sites).Error; err == nil {
			for i := range sites {
				if sites[i].Enabled && sites[i].Waf != nil && sites[i].Waf.Enabled {
					activeSites++
				}
			}
		}
	}
	return &WafStatus{
		Available:     available,
		CaddyRunning:  s.Websites != nil && s.Websites.IsRunning(),
		ActiveSites:   activeSites,
		GlobalEnabled: cfg.Enabled,
		DefaultMode:   cfg.DefaultMode,
	}, nil
}

// ---------- 事件采集器 ----------

// StartCollector 启动后台采集循环(Panel 启动时调用,幂等)。
// 不以 Caddy 已安装为前提:运行期才 Install Caddy 的面板,采集循环空转
// (glob 空目录开销可忽略)即可在安装后自然开始消费,无需再拉起。
func (s *WafService) StartCollector() {
	s.mu.Lock()
	if s.collectorStarted {
		s.mu.Unlock()
		return
	}
	s.collectorStarted = true
	s.mu.Unlock()
	go s.collectLoop()
}

// StopCollector 停止采集循环(幂等)。
func (s *WafService) StopCollector() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

// collectLoop 每 2s 扫描审计日志目录;每小时顺手清理 90 天前事件。
func (s *WafService) collectLoop() {
	s.sweepExpired() // 启动即清一次
	ticker := time.NewTicker(wafCollectInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.collectOnce()
			if time.Since(s.lastSweep) >= wafSweepInterval {
				s.sweepExpired()
			}
		}
	}
}

// collectOnce 扫描 <auditDir>/audit-site-*.log,按内存 offset 增量消费新行。
func (s *WafService) collectOnce() {
	matches, err := filepath.Glob(filepath.Join(s.auditDir, "audit-site-*.log"))
	if err != nil {
		return
	}
	for _, path := range matches {
		siteID, ok := wafSiteIDFromAuditPath(path)
		if !ok {
			continue
		}
		s.collectFile(path, siteID)
	}
}

// wafSiteIDFromAuditPath 从 audit-site-<ID>.log 文件名解析 SiteID。
func wafSiteIDFromAuditPath(path string) (uint, bool) {
	base := strings.TrimSuffix(filepath.Base(path), ".log")
	if !strings.HasPrefix(base, "audit-site-") {
		return 0, false
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(base, "audit-site-"), 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

// collectFile 增量读取单个审计日志文件:从内存 offset 起读完整行(末尾无换行的半行留待下次),
// 逐行解析入库;文件变短(轮转/清空)时从头重读(重复事件靠 TxID 唯一索引去重)。
func (s *WafService) collectFile(path string, siteID uint) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	s.mu.Lock()
	offset := s.offsets[path]
	s.mu.Unlock()
	if fi, err := f.Stat(); err == nil && fi.Size() < offset {
		offset = 0 // 截断/轮转
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return
	}
	reader := bufio.NewReader(f)
	newOffset := offset
	for {
		line, err := reader.ReadString('\n')
		if err == nil {
			newOffset += int64(len(line))
			s.handleAuditLine(siteID, line)
			continue
		}
		if err == io.EOF {
			break // 末尾半行(无换行)不消费,待写完再读
		}
		return // 读错误:保持 offset,下次重试
	}
	s.mu.Lock()
	s.offsets[path] = newOffset
	s.mu.Unlock()
}

// handleAuditLine 解析单条审计日志(JSON 行)并入库;坏行跳过并计数日志。
func (s *WafService) handleAuditLine(siteID uint, line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	ev, ok := parseWafAuditLine(siteID, line)
	if !ok {
		return
	}
	// SiteName:站点主域名快照(站点已删除仍入库,名称留空)
	var site model.Site
	if err := s.DB.First(&site, siteID).Error; err == nil && len(site.Domains) > 0 {
		ev.SiteName = site.Domains[0]
	}
	// TxID 唯一约束去重:冲突静默跳过(重启后从头重读场景)
	if err := s.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(ev).Error; err != nil {
		log.Printf("[litepanel] WAF 事件入库失败(tx=%s): %v", ev.TxID, err)
	}
}

// corazaAuditLine Coraza 审计日志 JSON 行结构(真实样例见 testdata/fixture-*.jsonl)。
type corazaAuditLine struct {
	Transaction struct {
		Timestamp     string `json:"timestamp"`
		UnixTimestamp int64  `json:"unix_timestamp"` // 纳秒
		ID            string `json:"id"`
		ClientIP      string `json:"client_ip"`
		Request       struct {
			Method string `json:"method"`
			URI    string `json:"uri"`
		} `json:"request"`
		Response struct {
			Status int `json:"status"`
		} `json:"response"`
		IsInterrupted bool `json:"is_interrupted"`
	} `json:"transaction"`
	Messages []struct {
		ErrorMessage string `json:"error_message"`
	} `json:"messages"`
}

// parseWafAuditLine 解析单条审计日志为 WafEvent;纯噪音(仅黑名单规则)或坏 JSON → ok=false。
func parseWafAuditLine(siteID uint, line string) (*model.WafEvent, bool) {
	var entry corazaAuditLine
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		return nil, false
	}
	tx := entry.Transaction
	if tx.ID == "" {
		return nil, false
	}
	// 逐 message 提取规则 ID / attack tag / msg / data,过滤噪音规则
	var ruleIDs []int
	tagSet := map[string]bool{}
	firstDetail := ""
	for i := range entry.Messages {
		msg := entry.Messages[i].ErrorMessage
		m := wafRuleIDRe.FindStringSubmatch(msg)
		if m == nil {
			continue
		}
		id, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		if wafNoiseRuleIDs[id] {
			continue // 噪音(920350 数字 IP Host):不参与类别/规则/摘要
		}
		ruleIDs = append(ruleIDs, id)
		for _, tag := range wafTagRe.FindAllStringSubmatch(msg, -1) {
			if strings.HasPrefix(tag[1], "attack-") {
				tagSet[strings.TrimPrefix(tag[1], "attack-")] = true
			}
		}
		if firstDetail == "" {
			msgText := ""
			if mm := wafMsgRe.FindStringSubmatch(msg); mm != nil {
				msgText = mm[1]
			}
			dataText := ""
			if dm := wafDataRe.FindStringSubmatch(msg); dm != nil {
				dataText = dm[1]
			}
			firstDetail = strings.TrimSpace(msgText + " " + dataText)
		}
	}
	if len(ruleIDs) == 0 {
		return nil, false // 仅噪音 message:整条跳过
	}
	// 类别:按优先级取最高的 attack tag;无/未知 → other(原始 tag 保留在 Detail)
	category := wafCategoryOther
	best := 0
	for tag := range tagSet {
		if p, ok := wafCategoryPriority[tag]; ok && (best == 0 || p < best) {
			category, best = tag, p
		}
	}
	detail := firstDetail
	if category == wafCategoryOther && len(tagSet) > 0 {
		raw := make([]string, 0, len(tagSet))
		for tag := range tagSet {
			raw = append(raw, tag)
		}
		sort.Strings(raw)
		detail = strings.TrimSpace(detail + " [tags: " + strings.Join(raw, ",") + "]")
	}
	if len([]rune(detail)) > 1024 {
		detail = string([]rune(detail)[:1024])
	}
	action := WafEventActionDetected
	if tx.IsInterrupted {
		action = WafEventActionBlocked
	}
	uri := tx.Request.URI
	if len([]rune(uri)) > 512 {
		uri = string([]rune(uri)[:512])
	}
	createdAt := time.Now()
	if tx.UnixTimestamp > 0 {
		createdAt = time.UnixMilli(tx.UnixTimestamp / 1e6) // 纳秒 → 毫秒
	}
	return &model.WafEvent{
		TxID:      tx.ID,
		SiteID:    siteID,
		ClientIP:  tx.ClientIP,
		Method:    tx.Request.Method,
		URI:       uri,
		RuleIDs:   ruleIDs,
		Category:  category,
		Action:    action,
		Detail:    detail,
		CreatedAt: createdAt,
	}, true
}

// sweepExpired 清理 90 天前事件(SQLite DELETE;失败仅记日志)。
func (s *WafService) sweepExpired() {
	s.lastSweep = time.Now()
	cutoff := time.Now().Add(-wafEventRetention)
	if err := s.DB.Where("created_at < ?", cutoff).Delete(&model.WafEvent{}).Error; err != nil {
		log.Printf("[litepanel] 清理过期 WAF 事件失败: %v", err)
	}
}

// ---------- 事件查询 / 统计 ----------

// visibleSiteIDs viewer 可见站点 ID 集(admin 全部;普通用户=归属+被共享,与站点列表口径一致)。
func (s *WafService) visibleSiteIDs(viewer *Viewer) []uint {
	q := s.DB.Model(&model.Site{})
	if viewer == nil || !viewer.IsAdmin {
		uid := uint(0)
		if viewer != nil {
			uid = viewer.ID
		}
		q = q.Where(
			"user_id = ? OR EXISTS (SELECT 1 FROM share_grants g WHERE g.resource_type = ? AND g.resource_key = CAST(sites.id AS TEXT) AND (g.target_type = ? OR g.target_user_id = ?))",
			uid, model.ShareResSite, model.ShareTypeAll, uid,
		)
	}
	var ids []uint
	if err := q.Pluck("id", &ids).Error; err != nil {
		return []uint{}
	}
	return ids
}

// ListEvents 分页查询攻击事件(id 倒序)。非 admin 仅返回自己有权限的站点(归属/共享)。
func (s *WafService) ListEvents(viewer *Viewer, filter WafEventFilter) ([]model.WafEvent, int64, error) {
	query := s.DB.Model(&model.WafEvent{})
	if viewer == nil || !viewer.IsAdmin {
		ids := s.visibleSiteIDs(viewer)
		if len(ids) == 0 {
			return []model.WafEvent{}, 0, nil
		}
		if filter.SiteID > 0 {
			if !uintIn(filter.SiteID, ids) {
				return []model.WafEvent{}, 0, nil // 站点不可见:空结果
			}
			query = query.Where("site_id = ?", filter.SiteID)
		} else {
			query = query.Where("site_id IN ?", ids)
		}
	} else if filter.SiteID > 0 {
		query = query.Where("site_id = ?", filter.SiteID)
	}
	if filter.Category != "" {
		query = query.Where("category = ?", filter.Category)
	}
	if filter.Action != "" {
		query = query.Where("action = ?", filter.Action)
	}
	if filter.IP != "" {
		query = query.Where("client_ip = ?", filter.IP)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, Errf(500, "查询 WAF 事件失败: %v", err)
	}
	page, pageSize := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var items []model.WafEvent
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, Errf(500, "查询 WAF 事件失败: %v", err)
	}
	if items == nil {
		items = []model.WafEvent{}
	}
	return items, total, nil
}

// ClearEvents 清空全部事件。
func (s *WafService) ClearEvents() error {
	if err := s.DB.Where("1 = 1").Delete(&model.WafEvent{}).Error; err != nil {
		return Errf(500, "清空 WAF 事件失败: %v", err)
	}
	return nil
}

// Stats 近 N 天(1/7/30,默认 7)事件统计;非 admin 限自己可见站点。
func (s *WafService) Stats(viewer *Viewer, days int) (*WafStats, error) {
	if days != 1 && days != 7 && days != 30 {
		days = 7
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := today.AddDate(0, 0, -(days - 1))
	query := s.DB.Model(&model.WafEvent{}).Where("created_at >= ?", since)
	if viewer == nil || !viewer.IsAdmin {
		ids := s.visibleSiteIDs(viewer)
		if len(ids) == 0 {
			return emptyWafStats(now, days), nil
		}
		query = query.Where("site_id IN ?", ids)
	}
	var rows []model.WafEvent
	if err := query.Select("created_at", "action", "category", "client_ip", "site_id", "site_name").Find(&rows).Error; err != nil {
		return nil, Errf(500, "统计 WAF 事件失败: %v", err)
	}
	// 按本地日聚合
	dayKey := func(t time.Time) string { return t.In(now.Location()).Format("2006-01-02") }
	series := make([]WafStatsDayCount, days)
	index := map[string]int{}
	for i := 0; i < days; i++ {
		date := since.AddDate(0, 0, i)
		series[i] = WafStatsDayCount{Date: dayKey(date)}
		index[series[i].Date] = i
	}
	todayKey := dayKey(now)
	stats := &WafStats{Series: series, TopCategories: []WafStatsNameCount{}, TopIps: []WafStatsIPCount{}, TopSites: []WafStatsSiteCount{}}
	catCount := map[string]int{}
	ipCount := map[string]int{}
	siteCount := map[uint]int{}
	siteName := map[uint]string{}
	for i := range rows {
		row := &rows[i]
		if idx, ok := index[dayKey(row.CreatedAt)]; ok {
			series[idx].Events++
			if row.Action == WafEventActionBlocked {
				series[idx].Blocked++
			}
		}
		if dayKey(row.CreatedAt) == todayKey {
			stats.Today.Events++
			if row.Action == WafEventActionBlocked {
				stats.Today.Blocked++
			} else {
				stats.Today.Detected++
			}
		}
		catCount[row.Category]++
		ipCount[row.ClientIP]++
		siteCount[row.SiteID]++
		if row.SiteName != "" {
			siteName[row.SiteID] = row.SiteName
		}
	}
	stats.TopCategories = topNameCounts(catCount, 5)
	stats.TopIps = topIPCounts(ipCount, 5)
	stats.TopSites = topSiteCounts(siteCount, siteName, 5, s.DB)
	return stats, nil
}

// emptyWafStats 无可见站点时的空统计(series 日期轴仍完整)。
func emptyWafStats(now time.Time, days int) *WafStats {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := today.AddDate(0, 0, -(days - 1))
	series := make([]WafStatsDayCount, days)
	for i := 0; i < days; i++ {
		series[i] = WafStatsDayCount{Date: since.AddDate(0, 0, i).Format("2006-01-02")}
	}
	return &WafStats{Series: series, TopCategories: []WafStatsNameCount{}, TopIps: []WafStatsIPCount{}, TopSites: []WafStatsSiteCount{}}
}

// topNameCounts 类别计数 TOP(limit 条,按 count 降序、name 升序稳定排序)。
func topNameCounts(counts map[string]int, limit int) []WafStatsNameCount {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	out := make([]WafStatsNameCount, 0, limit)
	for _, k := range keys {
		if len(out) >= limit {
			break
		}
		out = append(out, WafStatsNameCount{Name: k, Count: counts[k]})
	}
	return out
}

// topIPCounts 来源 IP 计数 TOP。
func topIPCounts(counts map[string]int, limit int) []WafStatsIPCount {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	out := make([]WafStatsIPCount, 0, limit)
	for _, k := range keys {
		if len(out) >= limit {
			break
		}
		out = append(out, WafStatsIPCount{IP: k, Count: counts[k]})
	}
	return out
}

// topSiteCounts 站点计数 TOP;名称优先取站点现主域名,站点已删时用事件快照。
func topSiteCounts(counts map[uint]int, names map[uint]string, limit int, db *gorm.DB) []WafStatsSiteCount {
	keys := make([]uint, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	out := make([]WafStatsSiteCount, 0, limit)
	for _, id := range keys {
		if len(out) >= limit {
			break
		}
		name := names[id]
		if db != nil {
			var site model.Site
			if err := db.First(&site, id).Error; err == nil && len(site.Domains) > 0 {
				name = site.Domains[0]
			}
		}
		out = append(out, WafStatsSiteCount{SiteID: id, Name: name, Count: counts[id]})
	}
	return out
}

// uintIn 线性包含判断(小集合)。
func uintIn(v uint, list []uint) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// ---------- 站点防护集中管理(P1.5)----------

// wafSitesSetMaxIDs 批量设置单次最多站点数。
const wafSitesSetMaxIDs = 200

// WafSiteItem GET /waf/sites 列表项:站点 WAF 状态 + 拦截/事件计数。
type WafSiteItem struct {
	ID           uint           `json:"id"`
	Name         string         `json:"name"` // 主域名(domains[0]);空 domains 用 站点#<id>
	Domains      []string       `json:"domains"`
	Type         string         `json:"type"`
	SiteEnabled  bool           `json:"siteEnabled"` // Site.Enabled(站点自身启停,区别于 WAF 开关)
	Shared       bool           `json:"shared"`      // 当前 viewer 是被共享者(非归属人;admin 恒 false)
	CanManage    bool           `json:"canManage"`   // admin/归属人恒 true;被共享者按授权 manage
	Waf          *model.SiteWaf `json:"waf"`         // nil=未设置=关闭
	BlockedCount int            `json:"blockedCount"`
	EventCount   int            `json:"eventCount"`
}

// WafSiteSkip PUT /waf/sites 跳过项。
type WafSiteSkip struct {
	ID     uint   `json:"id"`
	Reason string `json:"reason"` // not_found | forbidden
}

// WafSiteSetResult PUT /waf/sites 结果。
type WafSiteSetResult struct {
	Updated int           `json:"updated"`
	Skipped []WafSiteSkip `json:"skipped"`
}

// wafSiteEventCount 单站点事件计数(GROUP BY 聚合行)。
type wafSiteEventCount struct {
	SiteID  uint
	Blocked int64
	Total   int64
}

// siteCanManage viewer 对站点是否有 manage 权限(admin/归属人恒真;被共享者按授权;
// Websites 未接线时退化为归属判定)。
func (s *WafService) siteCanManage(viewer *Viewer, site *model.Site) bool {
	if s.Websites != nil {
		return s.Websites.SitePerms(viewer, site).Manage
	}
	return canAccess(viewer, site.UserID)
}

// ListSites 站点防护集中列表:viewer 可见站点(admin 全部含停用;普通用户=归属+被共享,
// 复用 visibleSiteIDs 口径),按 id 升序;一条 GROUP BY 聚合各站拦截数与事件总数(无事件为 0)。
func (s *WafService) ListSites(viewer *Viewer) ([]WafSiteItem, error) {
	ids := s.visibleSiteIDs(viewer)
	items := []WafSiteItem{}
	if len(ids) == 0 {
		return items, nil
	}
	var sites []model.Site
	if err := s.DB.Where("id IN ?", ids).Order("id ASC").Find(&sites).Error; err != nil {
		return nil, Errf(500, "查询站点失败: %v", err)
	}
	// 一条 GROUP BY:拦截数 SUM(CASE action='blocked') 与事件总数,无事件站点不在结果中(取零值)
	var counts []wafSiteEventCount
	if err := s.DB.Model(&model.WafEvent{}).
		Select("site_id, SUM(CASE WHEN action = ? THEN 1 ELSE 0 END) AS blocked, COUNT(*) AS total", WafEventActionBlocked).
		Where("site_id IN ?", ids).
		Group("site_id").
		Scan(&counts).Error; err != nil {
		return nil, Errf(500, "统计 WAF 事件失败: %v", err)
	}
	blocked := make(map[uint]int, len(counts))
	total := make(map[uint]int, len(counts))
	for _, c := range counts {
		blocked[c.SiteID] = int(c.Blocked)
		total[c.SiteID] = int(c.Total)
	}
	for i := range sites {
		site := &sites[i]
		name := fmt.Sprintf("站点#%d", site.ID)
		if len(site.Domains) > 0 {
			name = site.Domains[0]
		}
		domains := site.Domains
		if domains == nil {
			domains = []string{}
		}
		items = append(items, WafSiteItem{
			ID:           site.ID,
			Name:         name,
			Domains:      domains,
			Type:         site.Type,
			SiteEnabled:  site.Enabled,
			Shared:       viewer != nil && !viewer.IsAdmin && site.UserID != viewer.ID,
			CanManage:    s.siteCanManage(viewer, site),
			Waf:          site.Waf,
			BlockedCount: blocked[site.ID],
			EventCount:   total[site.ID],
		})
	}
	return items, nil
}

// SetSites 批量设置站点 WAF 配置(单站开关=批量 of 1):逐 id 取站点(不存在 → skipped
// not_found)、校验 manage 权限(无权限 → skipped forbidden),通过则整体替换 site.Waf 保存;
// 有任一变更走一次现有 applyConfig 管线(整批只热加载一次),全部 skipped 不触发。
// 返回结果与 updated 站点(API 层逐站审计 waf.site.set)。
func (s *WafService) SetSites(viewer *Viewer, ids []uint, waf model.SiteWaf) (*WafSiteSetResult, []*model.Site, error) {
	if len(ids) == 0 {
		return nil, nil, Errf(400, "ids 不能为空")
	}
	if len(ids) > wafSitesSetMaxIDs {
		return nil, nil, Errf(400, "ids 最多 %d 个", wafSitesSetMaxIDs)
	}
	if waf.Mode != model.WafModeDetection && waf.Mode != model.WafModeBlocking {
		return nil, nil, Errf(400, "mode 仅支持 detection/blocking")
	}
	result := &WafSiteSetResult{Updated: 0, Skipped: []WafSiteSkip{}}
	updated := []*model.Site{}
	for _, id := range ids {
		var site model.Site
		if err := s.DB.First(&site, id).Error; err != nil {
			result.Skipped = append(result.Skipped, WafSiteSkip{ID: id, Reason: "not_found"})
			continue
		}
		if !s.siteCanManage(viewer, &site) {
			result.Skipped = append(result.Skipped, WafSiteSkip{ID: id, Reason: "forbidden"})
			continue
		}
		site.Waf = &model.SiteWaf{Enabled: waf.Enabled, Mode: waf.Mode}
		if err := s.DB.Save(&site).Error; err != nil {
			return nil, nil, Errf(500, "保存站点失败: %v", err)
		}
		result.Updated++
		updated = append(updated, &site)
	}
	if result.Updated > 0 && s.Websites != nil {
		if err := s.Websites.applyConfig(); err != nil {
			return result, updated, err
		}
	}
	return result, updated, nil
}
