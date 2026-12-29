// WAF 模块:全局/站点级配置、Nginx 内置规则事件采集与查询统计。
// 底层为 Nginx 配置注入的内置规则(攻击特征匹配 + limit_req 限流,见 nginxconf.go wafFragment),
// 命中事件经站点访问日志(litepanel_waf JSON 格式)由后台采集器解析入库。
// 注意:与旧版 Coraza/OWASP CRS 不等价,规则覆盖面明显更小(见 README 功能差距说明)。
package service

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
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

// wafCategories 内置规则类别集合。
var wafCategories = map[string]bool{
	"sqli": true, "xss": true, "rce": true, "lfi": true,
	"scanner": true, "protocol": true, "other": true,
}

// wafCategoryOther 未命中 attack tag 或不在优先级表内的类别。
const wafCategoryOther = "other"

// WafEventAction 事件动作。
const (
	WafEventActionBlocked  = "blocked"  // 拦截(is_interrupted=true)
	WafEventActionDetected = "detected" // 检测放行
)

// 采集器常量。
const (
	wafCollectInterval = 2 * time.Second // 采集 tick
	wafEventRetention  = 90 * 24 * time.Hour
	wafSweepInterval   = time.Hour
)

// WafStatus GET /waf/status 载荷。
type WafStatus struct {
	Available     bool   `json:"available"`     // Nginx 是否已安装(WAF 内置规则前提)
	NginxRunning  bool   `json:"nginxRunning"`  // Nginx 进程是否运行
	ActiveSites   int    `json:"activeSites"`   // WAF 生效站点数(全局开 && nginx 可用 && 站点开)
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
	siteLogDir       string          // 站点访问日志目录(采集源)
	mu               sync.Mutex
	offsets          map[string]int64 // 访问日志文件 → 已消费字节 offset(内存态,重启从头读,靠 TxID 唯一索引去重)
	stopCh           chan struct{}
	lastSweep        time.Time
	collectorStarted bool // StartCollector 幂等标记
}

// newWafService 构造 WAF 服务。
func newWafService(db *gorm.DB, cfg *config.Config, websites *WebsiteService) *WafService {
	return &WafService{
		DB:         db,
		Cfg:        cfg,
		Websites:   websites,
		siteLogDir: filepath.Join(cfg.DataDir, "logs", "sites"),
		offsets:    map[string]int64{},
		stopCh:     make(chan struct{}),
	}
}

// Available Nginx 是否已安装(内置 WAF 规则前提)。
func (s *WafService) Available() bool {
	return s.Websites != nil && s.Websites.IsInstalled()
}

// EnsureConfig 确保全局 WAF 配置单行存在(启动时调用,幂等;失败仅记日志)。
func (s *WafService) EnsureConfig() {
	_ = os.MkdirAll(s.siteLogDir, 0o755)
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
// 全局开 && nginx 已安装 && 存在 enabled+Waf.Enabled 站点。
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
	return &WafGenContext{}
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
		NginxRunning:  s.Websites != nil && s.Websites.IsRunning(),
		ActiveSites:   activeSites,
		GlobalEnabled: cfg.Enabled,
		DefaultMode:   cfg.DefaultMode,
	}, nil
}

// ---------- 事件采集器 ----------

// StartCollector 启动后台采集循环(Panel 启动时调用,幂等)。
// 不以 Nginx 已安装为前提:运行期才安装的面板,采集循环空转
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

// collectOnce 扫描站点访问日志 site-<ID>.log,按内存 offset 增量消费新行。
func (s *WafService) collectOnce() {
	matches, err := filepath.Glob(filepath.Join(s.siteLogDir, "site-*.log"))
	if err != nil {
		return
	}
	for _, path := range matches {
		siteID, ok := wafSiteIDFromLogPath(path)
		if !ok {
			continue
		}
		s.collectFile(path, siteID)
	}
}

// wafSiteIDFromLogPath 从 site-<ID>.log 文件名解析 SiteID(排除 -error/-php 日志)。
func wafSiteIDFromLogPath(path string) (uint, bool) {
	base := strings.TrimSuffix(filepath.Base(path), ".log")
	if !strings.HasPrefix(base, "site-") {
		return 0, false
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(base, "site-"), 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

// collectFile 增量读取单个访问日志文件:从内存 offset 起读完整行(末尾无换行的半行留待下次),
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

// handleAuditLine 解析单条访问日志(JSON 行)并入库;无 WAF 命中的行跳过。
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

// nginxAccessLine Nginx litepanel_waf 访问日志 JSON 行结构。
type nginxAccessLine struct {
	Time       string `json:"time"`
	RemoteAddr string `json:"remote_addr"`
	Method     string `json:"method"`
	URI        string `json:"uri"`
	Status     int    `json:"status"`
	RequestID  string `json:"request_id"`
	WafRule    string `json:"waf_rule"`
	WafCat     string `json:"waf_category"`
	WafDetail  string `json:"waf_detail"`
}

// parseWafAuditLine 解析单条访问日志为 WafEvent;无 waf_rule 命中或坏 JSON → ok=false。
func parseWafAuditLine(siteID uint, line string) (*model.WafEvent, bool) {
	var entry nginxAccessLine
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		return nil, false
	}
	if entry.WafRule == "" {
		return nil, false
	}
	ruleID, err := strconv.Atoi(entry.WafRule)
	if err != nil {
		return nil, false
	}
	category := entry.WafCat
	if !wafCategories[category] {
		category = wafCategoryOther
	}
	action := WafEventActionDetected
	if entry.Status == 403 {
		action = WafEventActionBlocked
	}
	uri := entry.URI
	if len([]rune(uri)) > 512 {
		uri = string([]rune(uri)[:512])
	}
	detail := entry.WafDetail
	if len([]rune(detail)) > 1024 {
		detail = string([]rune(detail)[:1024])
	}
	createdAt := time.Now()
	if t, err := time.Parse(time.RFC3339, entry.Time); err == nil {
		createdAt = t
	}
	txID := entry.RequestID
	if txID == "" {
		txID = fmt.Sprintf("site%d-%s-%s", siteID, entry.Time, entry.RemoteAddr)
	}
	return &model.WafEvent{
		TxID:      txID,
		SiteID:    siteID,
		ClientIP:  entry.RemoteAddr,
		Method:    entry.Method,
		URI:       uri,
		RuleIDs:   []int{ruleID},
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
