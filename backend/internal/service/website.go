package service

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
	"litepanel/internal/utils"
)

// caddyResolveURLFunc 解析 Caddy 官方 tar.gz 下载地址(包级变量,测试可注入)。
// 官方 release 资产名带版本号(如 caddy_2.11.7_linux_amd64.tar.gz,包内平铺无顶层目录),
// latest/download 固定名不存在,需经 GitHub API 解析实际地址。
var caddyResolveURLFunc = func(ctx context.Context, client *http.Client, arch string) (string, error) {
	if arch != "arm64" {
		arch = "amd64"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/caddyserver/caddy/releases/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "LitePanel")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("获取 Caddy 最新版本失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("获取 Caddy 最新版本失败: HTTP %d", resp.StatusCode)
	}
	var rel struct {
		Assets []struct {
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", fmt.Errorf("解析 Caddy 版本信息失败: %w", err)
	}
	suffix := "_linux_" + arch + ".tar.gz"
	for _, a := range rel.Assets {
		// 资产 URL 形如 .../download/v2.11.7/caddy_2.11.7_linux_amd64.tar.gz(版本号在 /download/ 之后)
		if strings.Contains(a.BrowserDownloadURL, "/caddy_") && strings.HasSuffix(a.BrowserDownloadURL, suffix) {
			return a.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("未找到 Caddy linux/%s tar.gz 资产", arch)
}

// Caddy 安装变体(POST /websites/install 的 variant)。
const (
	CaddyVariantStandard = "standard" // 官方原版(GitHub 官方 release tar.gz)
	CaddyVariantWaf      = "waf"      // WAF 增强版(dist 仓库托管裸二进制,内嵌 coraza WAF 引擎)
)

// caddyVariantSetting Setting 键:最近一次安装的 Caddy 变体(Status 展示用)。
const caddyVariantSetting = "caddy_variant"

// caddyWafDistURL WAF 增强版下载地址(冻结):GitHub latest/download 永久重定向到
// by-yitong/litepanel-dist 仓库 Release caddy-waf-v2.11.7 的裸二进制资产(非 tar.gz,
// 走 latest/download 无 API 无限流)。
const caddyWafDistURL = "https://github.com/by-yitong/litepanel-dist/releases/latest/download/caddy-waf-linux-amd64"

// caddyWafResolveURLFunc 解析 WAF 增强版下载地址(包级变量,测试可注入):
// env LITEPANEL_CADDY_WAF_URL 可覆盖整串 URL,缺省用冻结 dist 地址。
var caddyWafResolveURLFunc = func(ctx context.Context, client *http.Client, arch string) (string, error) {
	if u := os.Getenv("LITEPANEL_CADDY_WAF_URL"); u != "" {
		return u, nil
	}
	return caddyWafDistURL, nil
}

// publicIPClient 公网 IP 探测客户端(5s 超时)。
var publicIPClient = &http.Client{Timeout: 5 * time.Second}

// validDomainRe 合法域名:多标签,允许 *. 通配符前缀,字符集 [a-zA-Z0-9.-]。
var validDomainRe = regexp.MustCompile(`^(\*\.)?([a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?\.)+[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?$`)

// isSiteAddrEntry 判定条目是否为「地址条目」(可选 IPv4 + ':' + 端口,如 :8080 / 192.168.1.10:8080)。
// 合法域名不含 ':',含 ':' 即按地址条目处理。
func isSiteAddrEntry(entry string) bool {
	return strings.Contains(entry, ":")
}

// validSiteAddr 校验地址条目:可选 IPv4 + ':' + 端口。端口 1-65535;
// IPv4 四段各 0-255 且首位段不得为 0(整体 0.0.0.0 例外允许),拒绝前导零。
func validSiteAddr(entry string) bool {
	host, port, ok := strings.Cut(entry, ":")
	if !ok {
		return false
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return false
	}
	if host == "" { // ":8080" 监听全部地址
		return true
	}
	parts := strings.Split(host, ".")
	if len(parts) != 4 {
		return false
	}
	allZero := true
	for _, p := range parts {
		if len(p) > 1 && p[0] == '0' { // 前导零(如 01)拒绝
			return false
		}
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || v > 255 {
			return false
		}
		if v != 0 {
			allZero = false
		}
	}
	// 首位段为 0 仅整体 0.0.0.0 允许
	return parts[0] != "0" || allZero
}

// validSiteEntry 条目合法性:地址条目按地址规则,其余按域名规则;
// 纯 IPv4 形态(四段全数字、无端口)不属于合法域名,按地址条目缺失端口拒绝。
func validSiteEntry(entry string) bool {
	if isSiteAddrEntry(entry) {
		return validSiteAddr(entry)
	}
	if isIPv4Shaped(entry) {
		return false
	}
	return validDomainRe.MatchString(entry)
}

// isIPv4Shaped 判定「IPv4 形态」:点分四段且每段全数字(无端口)。
func isIPv4Shaped(entry string) bool {
	parts := strings.Split(entry, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}

// siteEntryDirName 条目派生目录名:地址条目把 ':' 替换为 '_'(:8080 → _8080),域名条目原样。
func siteEntryDirName(entry string) string {
	return strings.ReplaceAll(entry, ":", "_")
}

// validSiteTypes 合法站点类型(9 个;binary 为 v0.10.1 新增,由 API 层编排建应用后走统一管线)。
var validSiteTypes = map[string]bool{
	model.SiteTypeStatic: true,
	model.SiteTypePHP:    true,
	model.SiteTypeNode:   true,
	model.SiteTypeGo:     true,
	model.SiteTypePython: true,
	model.SiteTypeJava:   true,
	model.SiteTypeDocker: true,
	model.SiteTypeProxy:  true,
	model.SiteTypeBinary: true,
}

// CaddyStatus /api/v1/websites/status 载荷。
type CaddyStatus struct {
	Installed  bool   `json:"installed"`
	Version    string `json:"version"`
	Running    bool   `json:"running"`
	HTTPPort   int    `json:"httpPort"`
	HTTPSPort  int    `json:"httpsPort"`
	BinaryPath string `json:"binaryPath"`
	ConfigPath string `json:"configPath"`
	Variant    string `json:"variant"` // standard|waf;空串=未安装或存量安装未知
}

// DNSCheckResult /api/v1/sites/dns-check 载荷。
type DNSCheckResult struct {
	Domain   string   `json:"domain"`
	Resolved []string `json:"resolved"`
	LocalIPs []string `json:"localIps"`
	PublicIP *string  `json:"publicIp"`
	Match    *bool    `json:"match"`
}

// caddyProc Caddy 子进程句柄。
type caddyProc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

// WebsiteService 网站模块:Caddy 安装/进程托管/Caddyfile 生成热加载 + 站点 CRUD。
type WebsiteService struct {
	DB         *gorm.DB
	Cfg        *config.Config
	Tasks      *TaskManager
	Docker     *DockerService
	PHPFPM     *PHPFPMService
	Client     *http.Client
	Shares     *ShareService // 共享授权查询(v0.7;nil 时按无授权处理)
	Apps       *AppService   // 项目类型站点删除联动卸载应用(v0.10.1 binary,v0.11 推广;nil 时跳过联动)
	Waf        *WafService   // WAF 模块(生成注入/审计日志清理;nil 时 WAF 相关逻辑全部跳过)
	caddyDir   string
	sitesDir   string // v0.8 每站 conf 目录 <DataDir>/caddy/sites
	binaryPath string
	configPath string
	logPath    string
	siteLogDir string
	wwwroot    string
	httpPort   int
	httpsPort  int
	mu         sync.Mutex
	proc       *caddyProc
	ensureWG   sync.WaitGroup // php-fpm 异步拉起跟踪(测试/关停等待用,v0.16)
}

func newWebsiteService(db *gorm.DB, cfg *config.Config, tm *TaskManager, docker *DockerService, phpFPM *PHPFPMService) *WebsiteService {
	wwwroot := cfg.WWWRoot
	if wwwroot == "" {
		wwwroot = filepath.Join(cfg.DataDir, "wwwroot")
	}
	caddyDir := filepath.Join(cfg.DataDir, "caddy")
	return &WebsiteService{
		DB:         db,
		Cfg:        cfg,
		Tasks:      tm,
		Docker:     docker,
		PHPFPM:     phpFPM,
		Client:     &http.Client{},
		caddyDir:   caddyDir,
		sitesDir:   filepath.Join(caddyDir, "sites"),
		binaryPath: filepath.Join(caddyDir, "caddy"),
		configPath: filepath.Join(caddyDir, "Caddyfile"),
		logPath:    filepath.Join(caddyDir, "caddy.log"),
		siteLogDir: filepath.Join(cfg.DataDir, "logs", "sites"),
		wwwroot:    wwwroot,
		httpPort:   envIntOrDefault("LITEPANEL_CADDY_HTTP_PORT", caddyDefaultHTTPPort),
		httpsPort:  envIntOrDefault("LITEPANEL_CADDY_HTTPS_PORT", caddyDefaultHTTPSPort),
	}
}

// WWWRootBase 静态站点默认根目录基址(/api/v1/sites/options 用):
// v0.7.1 起统一规则——任何已登录用户(含 admin)都返回 <wwwroot>/<username>,
// 磁盘层级不再区分角色(目录不预创建,建站时自然生成);viewer 缺失时退回 wwwroot 根。
func (s *WebsiteService) WWWRootBase(viewer *Viewer) string {
	if viewer != nil && viewer.Username != "" {
		return filepath.Join(s.wwwroot, viewer.Username)
	}
	return s.wwwroot
}

// wwwrootBaseOf 归属用户的静态根目录基址(站点更新时按资源归属人推导;与 WWWRootBase 同规则)。
func (s *WebsiteService) wwwrootBaseOf(user *model.User) string {
	if user != nil && user.Username != "" {
		return filepath.Join(s.wwwroot, user.Username)
	}
	return s.wwwroot
}

// ownerBase 按站点归属用户推导基址;归属人不存在(历史数据)时退回 wwwroot 根。
func (s *WebsiteService) ownerBase(userID uint) string {
	if userID == 0 {
		return s.wwwroot
	}
	var user model.User
	if err := s.DB.First(&user, userID).Error; err != nil {
		return s.wwwroot
	}
	return s.wwwrootBaseOf(&user)
}

func envIntOrDefault(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 65536 {
			return n
		}
	}
	return def
}

// ---------- Caddy 状态 / 安装 / 进程托管 ----------

// Status Caddy 当前状态(installed 由二进制文件判定,running 由内存句柄判定)。
func (s *WebsiteService) Status() CaddyStatus {
	installed := s.IsInstalled()
	version := ""
	if installed {
		if out, err := exec.Command(s.binaryPath, "version").Output(); err == nil {
			version = strings.TrimSpace(string(out))
			// caddy version 输出形如 "v2.11.7 h1:<hash>",仅保留版本号
			if i := strings.IndexAny(version, " \t"); i >= 0 {
				version = version[:i]
			}
		}
	}
	return CaddyStatus{
		Installed:  installed,
		Version:    version,
		Running:    s.IsRunning(),
		HTTPPort:   s.httpPort,
		HTTPSPort:  s.httpsPort,
		BinaryPath: s.binaryPath,
		ConfigPath: s.configPath,
		Variant:    s.caddyVariantOf(installed),
	}
}

// caddyVariantOf 已安装时读取记录的安装变体(standard/waf);
// 未安装或存量安装(无记录/值非法)返回空串。运行时真伪由 GET /waf/status 的
// available(list-modules 探测)兜底,此处不做重复探测。
func (s *WebsiteService) caddyVariantOf(installed bool) string {
	if !installed {
		return ""
	}
	var setting model.Setting
	if err := s.DB.Where("key = ?", caddyVariantSetting).First(&setting).Error; err != nil {
		return ""
	}
	switch setting.Value {
	case CaddyVariantStandard, CaddyVariantWaf:
		return setting.Value
	}
	return ""
}

// IsInstalled 二进制是否已落盘。
func (s *WebsiteService) IsInstalled() bool {
	info, err := os.Stat(s.binaryPath)
	return err == nil && !info.IsDir()
}

// IsRunning Caddy 进程是否在运行(内存句柄判定)。
func (s *WebsiteService) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc != nil
}

// LogPath Caddy 日志文件路径(API 层读取用)。
func (s *WebsiteService) LogPath() string {
	return s.logPath
}

// siteLogArchives 站点访问日志的滚动归档列表。caddy 归档命名为
// <去掉 .log 的基础名>-<时间戳>[-size].log.gz(实测 v2.11.7),按前缀匹配且不会误伤 site-<ID+1> 等相邻站点。
func siteLogArchives(logPath string) ([]string, error) {
	return filepath.Glob(strings.TrimSuffix(logPath, ".log") + "-*")
}

// SiteLogPath 站点访问日志文件路径 <DataDir>/logs/sites/site-<ID>.log(API 层读取用)。
func (s *WebsiteService) SiteLogPath(siteID uint) string {
	return filepath.Join(s.siteLogDir, fmt.Sprintf("site-%d.log", siteID))
}

// SitePHPLogPath 站点 PHP 错误日志文件路径 <DataDir>/logs/sites/site-<ID>-php.log
// (由 Caddyfile 中 php_fastcgi 块的 env PHP_VALUE 注入;API 层读取用)。
func (s *WebsiteService) SitePHPLogPath(siteID uint) string {
	return filepath.Join(s.siteLogDir, fmt.Sprintf("site-%d-php.log", siteID))
}

// ensurePHPSiteLogFiles 确保各启用 PHP 站点的错误日志文件存在且 worker 用户可写:
// 文件由面板用户预创建并放开 0666(php-fpm worker 为 www-data 等非特权用户,仅追加)。
// 在配置应用/启动时统一兜底,保证站点收到的第一个报错就能落盘。
func (s *WebsiteService) ensurePHPSiteLogFiles() {
	if s.siteLogDir == "" {
		return
	}
	var sites []model.Site
	if err := s.DB.Where("enabled = ?", true).Find(&sites).Error; err != nil {
		return
	}
	_ = os.MkdirAll(s.siteLogDir, 0o755)
	// caddy 加载配置时会自建目录链且权限 0700,php-fpm worker(www-data 等)无法穿越,
	// 每级都显式放开到 0755(MkdirAll 对已存在目录不会纠正权限)
	_ = os.Chmod(s.siteLogDir, 0o755)
	_ = os.Chmod(filepath.Dir(s.siteLogDir), 0o755)
	for i := range sites {
		if sites[i].Type != model.SiteTypePHP {
			continue
		}
		f, err := os.OpenFile(s.SitePHPLogPath(sites[i].ID), os.O_CREATE|os.O_APPEND, 0o666)
		if err != nil {
			continue
		}
		_ = f.Chmod(0o666)
		f.Close()
	}
}

// removeSiteLogs 删除单个站点日志文件与其滚动归档(复用 siteLogArchives;
// 文件不存在忽略,其他失败仅记日志,不阻断调用方)。
func (s *WebsiteService) removeSiteLogs(siteID uint, logPath, what string) {
	if err := os.Remove(logPath); err != nil && !os.IsNotExist(err) {
		log.Printf("[litepanel] 删除站点 %d 的%s失败: %v", siteID, what, err)
	}
	// 滚动归档一并清理,失败同样仅记日志
	if archives, err := siteLogArchives(logPath); err == nil {
		for _, f := range archives {
			if err := os.Remove(f); err != nil {
				log.Printf("[litepanel] 删除站点 %d 的日志归档 %s 失败: %v", siteID, f, err)
			}
		}
	}
}

// Install 异步安装 Caddy(viewer 为发起人,写入任务快照):variant=standard(缺省)安装
// 官方原版,waf 安装 WAF 增强版(内嵌 coraza WAF 引擎);非法 variant → 400。
func (s *WebsiteService) Install(viewer *Viewer, variant string) (*model.Task, error) {
	if variant == "" {
		variant = CaddyVariantStandard
	}
	if variant != CaddyVariantStandard && variant != CaddyVariantWaf {
		return nil, Errf(400, "不支持的 Caddy 安装变体: %s(仅支持 standard/waf)", variant)
	}
	if s.IsInstalled() {
		return nil, Errf(400, "Caddy 已安装")
	}
	task, err := s.Tasks.CreateFor(viewer, model.TaskTypeComponentInstall, "安装 Caddy", "component", nil)
	if err != nil {
		return nil, err
	}
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.install(ctx, log, task.ID, variant)
	})
	return task, nil
}

// install 安装任务体,按 variant 分支:
//   - standard(官方原版,行为与历史版本一致):解析下载地址 → 流式下载(进度进日志)
//     → 解包 tar.gz 取 caddy 二进制 → 原子落位 → chmod 0755 → exec version 校验
//   - waf(WAF 增强版):见 installWaf
//
// 安装成功后把变体写入 Setting caddy_variant(重复安装覆盖;失败仅记日志不阻断——
// 二进制已可用,variant 显示为空串,重装可补记)。
func (s *WebsiteService) install(ctx context.Context, log *TaskLogger, taskID uint, variant string) error {
	if variant == CaddyVariantWaf {
		return s.installWaf(ctx, log, taskID)
	}
	url, err := caddyResolveURLFunc(ctx, s.Client, runtime.GOARCH)
	if err != nil {
		return err
	}
	log.Logf("开始下载 %s", url)
	tmpPath, err := s.downloadCaddyArtifact(ctx, log, url)
	if err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	// 官方包为 tar.gz 且包内平铺:解出 caddy 成员后落位
	binTmp := tmpPath + ".bin"
	defer os.Remove(binTmp)
	if err := extractTarMember(tmpPath, "caddy", binTmp); err != nil {
		return err
	}
	if err := os.Chmod(binTmp, 0o755); err != nil {
		return fmt.Errorf("设置可执行权限失败: %w", err)
	}
	if err := os.Rename(binTmp, s.binaryPath); err != nil {
		return fmt.Errorf("落位 Caddy 二进制失败: %w", err)
	}

	log.Logf("校验二进制 ...")
	if err := s.Tasks.Exec(ctx, taskID, log, "", nil, s.binaryPath, "version"); err != nil {
		return fmt.Errorf("Caddy 版本校验失败: %w", err)
	}
	s.recordCaddyVariant(CaddyVariantStandard)
	log.Logf("Caddy 安装完成(官方原版): %s", s.binaryPath)
	return nil
}

// installWaf WAF 增强版安装(dist 仓库托管的裸二进制,非 tar.gz):
// 下载 → chmod → **落位前在临时路径完成全部校验**(exec version 通过后再跑 list-modules,
// 输出须含 http.handlers.waf)→ 全过才原子 rename 落位并记录 caddy_variant=waf;
// 产物异常时不落位(已有二进制不被覆盖)、不写 Setting,任务失败并提示可改装官方原版。
func (s *WebsiteService) installWaf(ctx context.Context, log *TaskLogger, taskID uint) error {
	url, err := caddyWafResolveURLFunc(ctx, s.Client, runtime.GOARCH)
	if err != nil {
		return err
	}
	log.Logf("开始下载 WAF 增强版 %s", url)
	tmpPath, err := s.downloadCaddyArtifact(ctx, log, url)
	if err != nil {
		return err
	}
	defer os.Remove(tmpPath)

	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return fmt.Errorf("设置可执行权限失败: %w", err)
	}
	// 校验在临时路径完成,失败不触碰正式二进制
	log.Logf("校验二进制 ...")
	if err := s.Tasks.Exec(ctx, taskID, log, "", nil, tmpPath, "version"); err != nil {
		return fmt.Errorf("Caddy 版本校验失败: %w", err)
	}
	out, err := wafExecListModules(tmpPath)
	if err != nil {
		return fmt.Errorf("WAF 产物校验失败(list-modules 执行失败): %s", summarizeOutput(out, err))
	}
	if !strings.Contains(out, wafCaddyModuleID) {
		return fmt.Errorf("WAF 产物校验失败: 未检测到 %s 模块,下载产物可能异常,请改装官方原版(variant=standard)", wafCaddyModuleID)
	}
	if err := os.Rename(tmpPath, s.binaryPath); err != nil {
		return fmt.Errorf("落位 Caddy 二进制失败: %w", err)
	}
	s.recordCaddyVariant(CaddyVariantWaf)
	log.Logf("Caddy 安装完成(WAF 增强版,含 OWASP CRS): %s", s.binaryPath)
	return nil
}

// downloadCaddyArtifact 流式下载到 caddyDir 下的临时文件(进度每 5MB 进日志),返回临时文件路径;
// 下载失败时清理临时文件。调用方负责后续清理(defer os.Remove)。
func (s *WebsiteService) downloadCaddyArtifact(ctx context.Context, log *TaskLogger, url string) (string, error) {
	if err := os.MkdirAll(s.caddyDir, 0o755); err != nil {
		return "", fmt.Errorf("创建 Caddy 目录失败: %w", err)
	}
	tmp, err := os.CreateTemp(s.caddyDir, ".caddy-download-*")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpPath := tmp.Name()
	tmp.Close()

	var lastLoggedMB int64
	if err := utils.Download(ctx, s.Client, url, tmpPath, func(total int64) {
		mb := total / (5 * 1024 * 1024) // 每 5MB 输出一次
		if mb > lastLoggedMB {
			lastLoggedMB = mb
			log.Logf("已下载 %d MB", mb*5)
		}
	}); err != nil {
		os.Remove(tmpPath)
		return "", err
	}
	info, _ := os.Stat(tmpPath)
	log.Logf("下载完成,共 %d MB", info.Size()/(1024*1024))
	return tmpPath, nil
}

// recordCaddyVariant 把安装变体写入 Setting caddy_variant(重复安装覆盖);
// 失败仅记日志不阻断调用方(二进制已落位可用,variant 显示为空串,重装可覆盖)。
func (s *WebsiteService) recordCaddyVariant(variant string) {
	setting := model.Setting{Key: caddyVariantSetting, Value: variant}
	if err := s.DB.Where("key = ?", caddyVariantSetting).Assign(setting).FirstOrCreate(&setting).Error; err != nil {
		log.Printf("[litepanel] 记录 Caddy 变体(%s)失败: %v", variant, err)
	}
}

// extractTarMember 从 tar.gz 包中解出指定名称的普通文件(忽略目录与其他成员)。
func extractTarMember(tarPath, name, destPath string) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return fmt.Errorf("打开 Caddy 包失败: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("解压 Caddy 包失败: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("读取 Caddy 包失败: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || filepath.Clean(hdr.Name) != name {
			continue
		}
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return fmt.Errorf("写出 Caddy 二进制失败: %w", err)
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return fmt.Errorf("写出 Caddy 二进制失败: %w", err)
		}
		return out.Close()
	}
	return fmt.Errorf("Caddy 包中未找到 %s", name)
}

// Operate Caddy 生命周期:start/stop/restart。
func (s *WebsiteService) Operate(operation string) error {
	switch operation {
	case "start":
		return s.Start()
	case "stop":
		return s.Stop()
	case "restart":
		if err := s.Stop(); err != nil {
			return err
		}
		return s.Start()
	default:
		return Errf(400, "不支持的操作: %s", operation)
	}
}

// Start 启动 Caddy 子进程(先保证主文件与各站点 .conf 已按当前站点数据生成;已在运行时幂等)。
func (s *WebsiteService) Start() error {
	if !s.IsInstalled() {
		return Errf(400, "Caddy 未安装")
	}
	confs, mainContent, enabled, err := s.renderAllConfs()
	if err != nil {
		return err
	}
	if enabled == 0 {
		return Errf(400, "没有启用的站点,先创建并启用站点再启动 Caddy")
	}
	if err := s.writeAllConfs(confs, mainContent); err != nil {
		return err
	}
	s.ensurePHPSiteLogFiles()
	if s.IsRunning() {
		return nil
	}
	if err := os.MkdirAll(s.caddyDir, 0o755); err != nil {
		return Errf(500, "创建 Caddy 目录失败: %v", err)
	}
	logFile, err := os.OpenFile(s.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return Errf(500, "打开 Caddy 日志文件失败: %v", err)
	}
	cmd := exec.Command(s.binaryPath, "run", "--config", s.configPath, "--adapter", "caddyfile")
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return Errf(500, "Caddy 启动失败: %v", err)
	}
	proc := &caddyProc{cmd: cmd, done: make(chan struct{})}
	s.mu.Lock()
	s.proc = proc
	s.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		close(proc.done)
		s.mu.Lock()
		if s.proc == proc {
			s.proc = nil
		}
		s.mu.Unlock()
		logFile.Close()
	}()
	return nil
}

// Stop 停止 Caddy:SIGTERM 进程组,10s 未退出 SIGKILL;未运行时幂等。
func (s *WebsiteService) Stop() error {
	s.mu.Lock()
	proc := s.proc
	s.proc = nil
	s.mu.Unlock()
	if proc == nil {
		return nil
	}
	if proc.cmd.Process != nil {
		_ = syscall.Kill(-proc.cmd.Process.Pid, syscall.SIGTERM)
	}
	select {
	case <-proc.done:
	case <-time.After(10 * time.Second):
		if proc.cmd.Process != nil {
			_ = syscall.Kill(-proc.cmd.Process.Pid, syscall.SIGKILL)
		}
		<-proc.done
	}
	return nil
}

// Reload 热加载配置;Caddy 未运行时跳过(返回 nil)。
func (s *WebsiteService) Reload() error {
	if !s.IsRunning() {
		return nil
	}
	cmd := exec.Command(s.binaryPath, "reload", "--config", s.configPath, "--adapter", "caddyfile")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return Errf(500, "Caddy 热加载失败: %s", summarizeOutput(string(out), err))
	}
	return nil
}

// summarizeOutput 提取 stderr/stdout 摘要(截断 300 字符)。
func summarizeOutput(out string, err error) string {
	msg := strings.TrimSpace(out)
	if msg == "" {
		msg = err.Error()
	}
	if len(msg) > 300 {
		msg = msg[:300] + "..."
	}
	return msg
}

// Recover 面板启动恢复:先做 v2 布局存量迁移,再在已安装且存在 enabled 站点时自动拉起。
func (s *WebsiteService) Recover() {
	if !s.IsInstalled() {
		return
	}
	s.migrateCaddyLayout()
	var count int64
	s.DB.Model(&model.Site{}).Where("enabled = ?", true).Count(&count)
	if count == 0 {
		return
	}
	if err := s.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "[litepanel] 自动拉起 Caddy 失败: %v\n", err)
	}
}

// ---------- Caddyfile 生成 / 读取(v2 布局) ----------

// caddyLayoutSetting Setting 键:配置布局版本(v2 = 主文件 import + 每站 .conf)。
const caddyLayoutSetting = "caddy_layout"

// siteConf 单站渲染产物。
type siteConf struct {
	id      uint
	content string
}

// siteConfPath 站点 conf 文件路径 <DataDir>/caddy/sites/site-<ID>.conf。
func (s *WebsiteService) siteConfPath(id uint) string {
	return filepath.Join(s.sitesDir, fmt.Sprintf("site-%d.conf", id))
}

// loadResolvedSites 按当前站点数据加载全部站点并解析 upstream(docker 应用 → 127.0.0.1:<host 端口>)。
func (s *WebsiteService) loadResolvedSites() ([]model.Site, error) {
	var sites []model.Site
	if err := s.DB.Order("id ASC").Find(&sites).Error; err != nil {
		return nil, Errf(500, "查询站点失败: %v", err)
	}
	for i := range sites {
		sites[i].Upstream = s.resolveUpstream(&sites[i])
	}
	return sites, nil
}

// renderSiteConf 渲染单个站点的 .conf 内容(解析 upstream 后走纯函数);
// php 站点的 php_fastcgi 地址按站点 PHPVersion 解析(v0.16 多实例,unix socket);
// waf 为 WAF 注入上下文(nil=不注入),须与全量渲染使用同一上下文(prevalidateSite 保证)。
func (s *WebsiteService) renderSiteConf(site *model.Site, waf *WafGenContext) string {
	resolved := *site
	resolved.Upstream = s.resolveUpstream(site)
	return GenerateSiteConf(&resolved, s.PHPFPM.AddrFor(&resolved), s.siteLogDir, waf)
}

// wafGenContext 按已加载站点计算 WAF 注入上下文(Waf 未接线 → nil)。
func (s *WebsiteService) wafGenContext(sites []model.Site) *WafGenContext {
	if s.Waf == nil {
		return nil
	}
	return s.Waf.GenContextFor(sites)
}

// wafGenContextCurrent 按当前库内站点数据计算 WAF 注入上下文(单站即时渲染路径用)。
func (s *WebsiteService) wafGenContextCurrent() *WafGenContext {
	sites, err := s.loadResolvedSites()
	if err != nil {
		return nil
	}
	return s.wafGenContext(sites)
}

// renderAllWithWaf 渲染全部站点 conf + 主文件,附返 WAF 注入上下文(调用方渲染单站替换内容时复用)。
func (s *WebsiteService) renderAllWithWaf() ([]siteConf, string, int, *WafGenContext, error) {
	sites, err := s.loadResolvedSites()
	if err != nil {
		return nil, "", 0, nil, err
	}
	waf := s.wafGenContext(sites)
	confs := make([]siteConf, 0, len(sites))
	enabled := 0
	for i := range sites {
		if sites[i].Enabled {
			enabled++
		}
		confs = append(confs, siteConf{id: sites[i].ID, content: s.renderSiteConf(&sites[i], waf)})
	}
	return confs, GenerateMainCaddyfile(sites, s.httpPort, s.httpsPort, waf != nil), enabled, waf, nil
}

// renderAllConfs 渲染全部站点 conf + 主文件,返回启用站点数。
func (s *WebsiteService) renderAllConfs() ([]siteConf, string, int, error) {
	confs, mainContent, enabled, _, err := s.renderAllWithWaf()
	return confs, mainContent, enabled, err
}

// renderMainContent 仅渲染主文件内容(全局块 + import 行)。
func (s *WebsiteService) renderMainContent() (string, error) {
	sites, err := s.loadResolvedSites()
	if err != nil {
		return "", err
	}
	return GenerateMainCaddyfile(sites, s.httpPort, s.httpsPort, s.wafGenContext(sites) != nil), nil
}

// writeSiteConfContent 站点 conf 原子落盘(临时文件 + rename)。
func (s *WebsiteService) writeSiteConfContent(id uint, content string) error {
	if err := os.MkdirAll(s.sitesDir, 0o755); err != nil {
		return Errf(500, "创建站点配置目录失败: %v", err)
	}
	tmp, err := os.CreateTemp(s.sitesDir, ".site-*.conf")
	if err != nil {
		return Errf(500, "创建临时文件失败: %v", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return Errf(500, "写入站点配置失败: %v", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return Errf(500, "写入站点配置失败: %v", err)
	}
	if err := os.Rename(tmpPath, s.siteConfPath(id)); err != nil {
		os.Remove(tmpPath)
		return Errf(500, "落盘站点配置失败: %v", err)
	}
	return nil
}

// writeAllConfs 落盘全部站点 conf 与主文件(临时目录会被 caddy validate 流程清理)。
func (s *WebsiteService) writeAllConfs(confs []siteConf, mainContent string) error {
	if err := os.MkdirAll(s.sitesDir, 0o755); err != nil {
		return Errf(500, "创建站点配置目录失败: %v", err)
	}
	for _, cf := range confs {
		if err := s.writeSiteConfContent(cf.id, cf.content); err != nil {
			return err
		}
	}
	return s.writeCaddyfileContent(mainContent)
}

// validateConfs 组装全量配置到临时目录(主文件 + sites/ 全部副本,changedID 站用 changedContent)
// 并执行 caddy validate;二进制不存在(未安装/测试环境)→ 跳过(返回 nil,与现状一致)。
// 校验不落盘正式文件;失败返回 500 带 stderr 摘要。
func (s *WebsiteService) validateConfs(mainContent string, confs []siteConf, changedID uint, changedContent string) error {
	if !s.IsInstalled() {
		return nil
	}
	tmpDir, err := os.MkdirTemp(s.caddyDir, ".validate-")
	if err != nil {
		return Errf(500, "创建校验临时目录失败: %v", err)
	}
	defer os.RemoveAll(tmpDir)
	if err := os.MkdirAll(filepath.Join(tmpDir, "sites"), 0o755); err != nil {
		return Errf(500, "创建校验临时目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "Caddyfile"), []byte(mainContent), 0o644); err != nil {
		return Errf(500, "写入校验临时文件失败: %v", err)
	}
	for _, cf := range confs {
		content := cf.content
		if cf.id == changedID {
			content = changedContent
		}
		name := filepath.Join(tmpDir, "sites", fmt.Sprintf("site-%d.conf", cf.id))
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			return Errf(500, "写入校验临时文件失败: %v", err)
		}
	}
	cmd := exec.Command(s.binaryPath, "validate", "--config", filepath.Join(tmpDir, "Caddyfile"), "--adapter", "caddyfile")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return Errf(500, "配置校验失败: %s", summarizeOutput(string(out), err))
	}
	return nil
}

// prevalidateSite 站点保存前置校验:用内存态站点渲染 conf 替换其在全量配置中的现内容
// 参与 caddy validate;失败时调用方不得落库,保证 rawMode 复位与字段变更不会先于磁盘生效。
func (s *WebsiteService) prevalidateSite(site *model.Site) error {
	if !s.IsInstalled() {
		return nil
	}
	confs, mainContent, _, waf, err := s.renderAllWithWaf()
	if err != nil {
		return err
	}
	return s.validateConfs(mainContent, confs, site.ID, s.renderSiteConf(site, waf))
}

// applyConfig 站点变更后统一管线:渲染全部站点 conf → caddy validate(二进制存在时)→
// 通过才落盘站点文件与主文件 → 热加载。零启用站点维持既有 Stop() 行为(占位文件写盘后停进程)。
func (s *WebsiteService) applyConfig() error {
	confs, mainContent, enabled, err := s.renderAllConfs()
	if err != nil {
		return err
	}
	if enabled == 0 {
		// 落盘占位 conf 与主文件保持磁盘与库一致,再停进程
		if err := s.writeAllConfs(confs, mainContent); err != nil {
			return err
		}
		return s.Stop()
	}
	if err := s.validateConfs(mainContent, confs, 0, ""); err != nil {
		return err
	}
	if err := s.writeAllConfs(confs, mainContent); err != nil {
		return err
	}
	s.ensurePHPSiteLogFiles()
	return s.Reload()
}

// migrateCaddyLayout 存量单文件布局一次性迁移(v0.8):
// 主 Caddyfile 存在且不含 import sites/ → 按当前站点数据写全部站点 .conf、重写主文件、
// 置 Setting caddy_layout="v2"。无主文件(未安装/首次)不处理,首次 applyConfig 按新布局自然写入。
func (s *WebsiteService) migrateCaddyLayout() {
	data, err := os.ReadFile(s.configPath)
	if err != nil {
		return // 无主文件不处理
	}
	if strings.Contains(string(data), importLine) {
		return // 已是 v2 布局
	}
	confs, mainContent, _, err := s.renderAllConfs()
	if err != nil {
		log.Printf("[litepanel] 站点配置迁移失败(渲染): %v", err)
		return
	}
	if err := s.writeAllConfs(confs, mainContent); err != nil {
		log.Printf("[litepanel] 站点配置迁移失败(写盘): %v", err)
		return
	}
	setting := model.Setting{Key: caddyLayoutSetting, Value: "v2"}
	if err := s.DB.Where("key = ?", caddyLayoutSetting).Assign(setting).FirstOrCreate(&setting).Error; err != nil {
		log.Printf("[litepanel] 记录配置布局版本失败: %v", err)
		return
	}
	log.Printf("[litepanel] Caddyfile 已迁移为 v2 布局(主文件 import + 每站独立 .conf)")
}

// resolveUpstream 解析站点 upstream:upstreamAppId 指向 docker 应用时用 127.0.0.1:<第一个 host 端口>,
// 否则(应用不存在/非 docker/无端口映射)用 upstream 字符串原样。
func (s *WebsiteService) resolveUpstream(site *model.Site) string {
	if site.UpstreamAppID == nil {
		return site.Upstream
	}
	var app model.App
	if err := s.DB.First(&app, *site.UpstreamAppID).Error; err != nil {
		return site.Upstream
	}
	if app.Mode != model.AppModeDocker || len(app.Ports) == 0 || app.Ports[0].Host <= 0 {
		return site.Upstream
	}
	return fmt.Sprintf("127.0.0.1:%d", app.Ports[0].Host)
}

// RenderCaddyfile 按当前站点数据渲染主 Caddyfile 内容(全局块 + import 行;站点指令在各站点 .conf 内)。
func (s *WebsiteService) RenderCaddyfile() (string, error) {
	return s.renderMainContent()
}

// writeCaddyfileContent 将配置全文原子落盘(临时文件 + rename)。
func (s *WebsiteService) writeCaddyfileContent(content string) error {
	if err := os.MkdirAll(s.caddyDir, 0o755); err != nil {
		return Errf(500, "创建 Caddy 目录失败: %v", err)
	}
	tmp, err := os.CreateTemp(s.caddyDir, ".Caddyfile-*")
	if err != nil {
		return Errf(500, "创建临时文件失败: %v", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return Errf(500, "写入 Caddyfile 失败: %v", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return Errf(500, "写入 Caddyfile 失败: %v", err)
	}
	if err := os.Rename(tmpPath, s.configPath); err != nil {
		os.Remove(tmpPath)
		return Errf(500, "落盘 Caddyfile 失败: %v", err)
	}
	return nil
}

// ReadConfig 读取主 Caddyfile 全文;文件不存在时返回按当前站点数据即时渲染的内容(不落盘;
// 零启用站点返回空串,与旧布局语义一致)。
func (s *WebsiteService) ReadConfig() (string, error) {
	data, err := os.ReadFile(s.configPath)
	if err == nil {
		return string(data), nil
	}
	if os.IsNotExist(err) {
		_, mainContent, enabled, err := s.renderAllConfs()
		if err != nil {
			return "", err
		}
		if enabled == 0 {
			return "", nil
		}
		return mainContent, nil
	}
	return "", Errf(500, "读取 Caddyfile 失败: %v", err)
}

// ---------- 站点 CRUD ----------

// NullableUint 可空 uint:区分「字段未提供」与「显式传 null(清空)」。
type NullableUint struct {
	Set   bool
	Value *uint
}

// UnmarshalJSON 实现 json.Unmarshaler。
func (n *NullableUint) UnmarshalJSON(data []byte) error {
	n.Set = true
	if string(data) == "null" {
		n.Value = nil
		return nil
	}
	var v uint
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	n.Value = &v
	return nil
}

// SiteUpdate 更新站点的可选字段(nil / Set=false 表示不修改)。
// Mode 不在其中:Mode 由 Type 推导,而 Type 不可变。
// v0.8 新增配置面板字段(指针,nil=不修改;Hotlink/AccessCtl 整体替换,nil=不修改);
// v0.16 新增 PHPVersion(仅 php 站点;nil=不修改)。
type SiteUpdate struct {
	Domains       *[]string
	Type          *string
	Remark        *string
	UpstreamAppID NullableUint
	Upstream      *string
	Root          *string
	HTTPSMode     *string
	CertPath      *string
	KeyPath       *string
	Enabled       *bool
	RunDir        *string
	OpenBasedir   *bool
	PHPVersion    *string
	IndexDocs     *[]string
	RewriteName   *string
	RewriteCustom *string
	Redirects     *[]model.SiteRedirect
	ProxyRules    *[]model.SiteProxyRule
	Hotlink       *model.SiteHotlink
	AccessCtl     *model.SiteAccessCtl
	Waf           *model.SiteWaf
}

// SitePerms 站点对 viewer 的有效权限(v0.7):admin 或归属人 → 全 true;
// 否则查共享授权(Shares 为 nil 时按无授权处理,返回零值)。
func (s *WebsiteService) SitePerms(viewer *Viewer, site *model.Site) SharePerms {
	if site == nil {
		return SharePerms{}
	}
	if canAccess(viewer, site.UserID) {
		return SharePerms{View: true, Manage: true, Delete: true}
	}
	if s.Shares == nil {
		return SharePerms{}
	}
	return s.Shares.PermFor(viewer, model.ShareResSite, siteShareKey(site.ID))
}

// rootViewOf 站点根目录在文件管理器中的用户视角路径(空 = 无可跳转目录):
// admin → 服务端绝对路径;归属人 → /home/<用户名>/<目录名>(与终端家目录一致);
// 被共享者 → /home/<用户名>/@shared/<owner>/<目录名>(不可挂载则空)。
func (s *WebsiteService) rootViewOf(viewer *Viewer, site *model.Site) string {
	if site == nil || site.Root == "" {
		return ""
	}
	if viewer == nil || viewer.IsAdmin {
		return site.Root
	}
	if site.UserID == viewer.ID {
		base := s.WWWRootBase(viewer)
		root := filepath.Clean(site.Root)
		if pathWithin(base, root) {
			if rel, err := filepath.Rel(base, root); err == nil {
				if rel == "." {
					return "/home/" + viewer.Username
				}
				return "/home/" + viewer.Username + "/" + filepath.ToSlash(rel)
			}
		}
		return ""
	}
	if site.Shared {
		if prefix, ok := s.ShareMountPrefixFor(site, site.OwnerUsername); ok {
			return "/home/" + viewer.Username + prefix
		}
	}
	return ""
}

// ListSites 站点列表(v0.5 按 viewer 归属;v0.7 普通用户额外可见被共享给自己的站点)。
func (s *WebsiteService) ListSites(viewer *Viewer) ([]model.Site, error) {
	var sites []model.Site
	q := s.DB.Model(&model.Site{})
	if viewer == nil {
		q = q.Where("user_id = ?", 0) // 保守:无 viewer 时不放行共享
	} else if !viewer.IsAdmin {
		uid := viewer.ID
		q = q.Where(
			"user_id = ? OR EXISTS (SELECT 1 FROM share_grants g WHERE g.resource_type = ? AND g.resource_key = CAST(sites.id AS TEXT) AND (g.target_type = ? OR g.target_user_id = ?))",
			uid, model.ShareResSite, model.ShareTypeAll, uid,
		)
	}
	if err := q.Order("id ASC").Find(&sites).Error; err != nil {
		return nil, Errf(500, "查询站点失败: %v", err)
	}
	s.fillOwners(sites)
	for i := range sites {
		sites[i].SharedPerms = []string{}
		sites[i].NormalizeConfigFields()
	}
	// v0.7:非归属行标记被共享状态并填有效权限(并集)
	if viewer != nil && !viewer.IsAdmin && s.Shares != nil {
		index := s.Shares.PermIndex(viewer)
		for i := range sites {
			if sites[i].UserID == viewer.ID {
				continue
			}
			if perms, hit := index[model.ShareResSite+":"+siteShareKey(sites[i].ID)]; hit && perms.View {
				sites[i].Shared = true
				sites[i].SharedPerms = sharePermsList(perms)
			}
		}
	}
	// rootView 依赖 Shared/OwnerUsername,须在两者填充后计算
	for i := range sites {
		sites[i].RootView = s.rootViewOf(viewer, &sites[i])
	}
	return sites, nil
}

// fillOwners 批量填充归属用户名(内存 map,避免 N+1)。
func (s *WebsiteService) fillOwners(sites []model.Site) {
	ids := make([]uint, 0, len(sites))
	for i := range sites {
		ids = append(ids, sites[i].UserID)
	}
	names := usernamesByIDs(s.DB, ids)
	for i := range sites {
		sites[i].OwnerUsername = names[sites[i].UserID]
	}
}

func (s *WebsiteService) fillOwner(site *model.Site) {
	names := usernamesByIDs(s.DB, []uint{site.UserID})
	site.OwnerUsername = names[site.UserID]
}

// GetSite 查询站点(v0.5 归属校验:普通用户访问他人站点按 404 处理;
// v0.7 被共享者可查看,响应带 Shared/SharedPerms),不存在返回 404。
func (s *WebsiteService) GetSite(viewer *Viewer, id uint) (*model.Site, error) {
	var site model.Site
	if err := s.DB.First(&site, id).Error; err != nil {
		return nil, Errf(404, "站点不存在")
	}
	if !canAccess(viewer, site.UserID) {
		perms := s.SitePerms(viewer, &site)
		if !perms.View {
			return nil, Errf(404, "站点不存在")
		}
		site.Shared = true
		site.SharedPerms = sharePermsList(perms)
	} else {
		site.SharedPerms = []string{}
	}
	s.fillOwner(&site)
	site.RootView = s.rootViewOf(viewer, &site)
	site.NormalizeConfigFields()
	return &site, nil
}

// CreateSite 校验并创建站点(v0.5 归属当前 viewer)
// (类型校验 → 域名校验 → Type 推导 Mode/root → 规则校验 → 创建根目录),
// static/php 类型在全部校验通过后才创建根目录并写入占位首页(避免 400 请求留下半成品目录);
// php 站点 phpVersion 缺省回填默认运行环境 minor(v0.16);
// 成功后重生成 Caddyfile 并热加载,php 站点保存成功后异步拉起对应版本实例(失败仅记日志)。
func (s *WebsiteService) CreateSite(viewer *Viewer, site *model.Site) (*model.Site, error) {
	if err := s.validateSiteType(site); err != nil {
		return nil, err
	}
	if site.Type == model.SiteTypePHP && site.PHPVersion == "" {
		site.PHPVersion = s.PHPFPM.DefaultMinor()
	}
	if err := s.validateDomains(site, 0); err != nil {
		return nil, err
	}
	if err := s.applySiteType(site, s.WWWRootBase(viewer)); err != nil {
		return nil, err
	}
	if err := s.validateRules(site); err != nil {
		return nil, err
	}
	if err := s.ensureStaticRoot(site.Root, site.Domains[0], site.Type); err != nil {
		return nil, err
	}
	// 普通用户站点文件属主归本人(终端/PHP/应用以本人身份运行可写)
	if viewer != nil && !viewer.IsAdmin {
		ensureOrdinaryOwnership(s.WWWRootBase(viewer), PanelUID(viewer.ID), nil)
	}
	site.ID = 0
	if viewer != nil {
		site.UserID = viewer.ID
		site.OwnerUsername = viewer.Username
	}
	if err := s.DB.Create(site).Error; err != nil {
		return nil, Errf(500, "创建站点失败: %v", err)
	}
	site.SharedPerms = []string{} // 归属人行恒为 [](非 null)
	site.RootView = s.rootViewOf(viewer, site)
	site.NormalizeConfigFields()
	if site.Type == model.SiteTypePHP {
		s.ensurePHPFPMRunningAsync(site)
	}
	if err := s.applyConfig(); err != nil {
		return site, err
	}
	return site, nil
}

// UpdateSite 应用可选字段变更并校验(type 不可变),成功后重生成该站 .conf(validate+落盘)并热加载。
// Waf 指针语义与 Hotlink/AccessCtl 一致:整体替换,nil=不修改。
// root 缺省回填按站点归属用户的 wwwroot 基址推导;RawMode 站点被重新生成覆盖后复位 false;
// phpVersion 变更后异步拉起对应版本实例(v0.16)。
func (s *WebsiteService) UpdateSite(site *model.Site, req SiteUpdate) (*model.Site, error) {
	if req.Type != nil && *req.Type != site.Type {
		return nil, Errf(400, "站点类型不可修改")
	}
	if req.Domains != nil {
		site.Domains = *req.Domains
	}
	if req.Remark != nil {
		site.Remark = *req.Remark
	}
	if req.UpstreamAppID.Set {
		site.UpstreamAppID = req.UpstreamAppID.Value
	}
	if req.Upstream != nil {
		site.Upstream = *req.Upstream
	}
	if req.Root != nil {
		site.Root = *req.Root
	}
	if req.HTTPSMode != nil {
		site.HTTPSMode = *req.HTTPSMode
	}
	if req.CertPath != nil {
		site.CertPath = *req.CertPath
	}
	if req.KeyPath != nil {
		site.KeyPath = *req.KeyPath
	}
	if req.Enabled != nil {
		site.Enabled = *req.Enabled
	}
	if req.RunDir != nil {
		site.RunDir = strings.Trim(*req.RunDir, "/")
	}
	if req.OpenBasedir != nil {
		site.OpenBasedir = *req.OpenBasedir
	}
	if req.PHPVersion != nil {
		site.PHPVersion = *req.PHPVersion
	}
	if req.IndexDocs != nil {
		site.IndexDocs = *req.IndexDocs
	}
	if req.RewriteName != nil {
		site.RewriteName = *req.RewriteName
	}
	if req.RewriteCustom != nil {
		site.RewriteCustom = *req.RewriteCustom
	}
	if req.Redirects != nil {
		site.Redirects = *req.Redirects
	}
	if req.ProxyRules != nil {
		site.ProxyRules = *req.ProxyRules
	}
	if req.Hotlink != nil {
		site.Hotlink = req.Hotlink
	}
	if req.AccessCtl != nil {
		site.AccessCtl = req.AccessCtl
	}
	if req.Waf != nil {
		site.Waf = req.Waf
	}
	if err := s.validateSiteType(site); err != nil {
		return nil, err
	}
	if err := s.validateDomains(site, site.ID); err != nil {
		return nil, err
	}
	if err := s.applySiteType(site, s.ownerBase(site.UserID)); err != nil {
		return nil, err
	}
	if err := s.validateRules(site); err != nil {
		return nil, err
	}
	// 面板字段变更会重生成并覆盖该站 .conf:DB.Save 前先用内存态参与全量校验,
	// 失败时不落库,避免 rawMode 复位/新字段入库而磁盘仍是手改内容。
	if err := s.prevalidateSite(site); err != nil {
		return nil, err
	}
	site.RawMode = false // 重新生成并覆盖该站 .conf,复位手改标记
	if err := s.DB.Save(site).Error; err != nil {
		return nil, Errf(500, "保存站点失败: %v", err)
	}
	if req.PHPVersion != nil && site.Type == model.SiteTypePHP {
		s.ensurePHPFPMRunningAsync(site)
	}
	if err := s.applyConfig(); err != nil {
		site.NormalizeConfigFields()
		return site, err
	}
	site.NormalizeConfigFields()
	return site, nil
}

// OperateSite enable/disable(v0.5 归属校验),成功后重生成 Caddyfile 并热加载;
// php 站点 enable 后异步拉起对应版本实例(失败仅记日志)。
func (s *WebsiteService) OperateSite(viewer *Viewer, id uint, operation string) (*model.Site, error) {
	site, err := s.GetSite(viewer, id)
	if err != nil {
		return nil, err
	}
	switch operation {
	case "enable":
		site.Enabled = true
	case "disable":
		site.Enabled = false
	default:
		return nil, Errf(400, "不支持的操作: %s", operation)
	}
	// 启停会重生成并覆盖该站 .conf:DB.Save 前先全量校验(同 UpdateSite,防状态不一致)
	if err := s.prevalidateSite(site); err != nil {
		return nil, err
	}
	site.RawMode = false // 启停会重新生成并覆盖该站 .conf,复位手改标记
	if err := s.DB.Save(site).Error; err != nil {
		return nil, Errf(500, "保存站点失败: %v", err)
	}
	if operation == "enable" && site.Type == model.SiteTypePHP {
		s.ensurePHPFPMRunningAsync(site)
	}
	if err := s.applyConfig(); err != nil {
		site.NormalizeConfigFields()
		return site, err
	}
	site.NormalizeConfigFields()
	return site, nil
}

// ensurePHPFPMRunning 拉起站点所用 minor 的 php-fpm 实例(未运行时;幂等);
// 失败仅记日志,不阻断调用方。
func (s *WebsiteService) ensurePHPFPMRunning(site *model.Site) {
	minor := s.PHPFPM.MinorFor(site)
	if minor == "" {
		log.Printf("[litepanel] 拉起 php-fpm 失败: 无可用的 PHP 运行环境")
		return
	}
	if err := s.PHPFPM.EnsureRunning(minor); err != nil {
		log.Printf("[litepanel] 拉起 php-fpm(%s) 失败: %v", minor, err)
	}
}

// ensurePHPFPMRunningAsync 异步拉起(Add 在同步路径完成,Wait 可靠);
// 拉起 goroutine 经 WaitGroup 跟踪,WaitPHPFPMEnsure 可等待收尾(测试/关停用)。
func (s *WebsiteService) ensurePHPFPMRunningAsync(site *model.Site) {
	s.ensureWG.Add(1)
	go func() {
		defer s.ensureWG.Done()
		s.ensurePHPFPMRunning(site)
	}()
}

// WaitPHPFPMEnsure 等待全部在途的异步拉起 goroutine 结束。
func (s *WebsiteService) WaitPHPFPMEnsure() { s.ensureWG.Wait() }

// MarkSiteOpenPort v0.12:记录/清除站点的防火墙放行标记(建站放行成功后置 true,
// 删除站点时 API 层据此回收规则)。
func (s *WebsiteService) MarkSiteOpenPort(id uint, open bool) error {
	if err := s.DB.Model(&model.Site{}).Where("id = ?", id).Update("open_port", open).Error; err != nil {
		return Errf(500, "记录站点放行标记失败: %v", err)
	}
	return nil
}

// DeleteSite 删除站点(v0.5 归属校验;v0.7 被共享且含 delete 权限者可删,由 API 层把关),
// 成功后删除该站点的访问日志与 PHP 错误日志文件及滚动归档(失败仅记日志,不阻断删除)、
// 级联清理共享授权(失败仅记日志)并重生成 Caddyfile 热加载;
// v0.10.1:binary 站点删除后联动卸载其关联本地进程应用(v0.11 推广到 node/go/python/java,
// 见 uninstallLinkedApp,其他类型无联动)。
func (s *WebsiteService) DeleteSite(viewer *Viewer, id uint) error {
	site, err := s.GetSite(viewer, id)
	if err != nil {
		return err
	}
	if err := s.DB.Delete(site).Error; err != nil {
		return Errf(500, "删除站点失败: %v", err)
	}
	s.removeSiteLogs(site.ID, s.SiteLogPath(site.ID), "访问日志")
	s.removeSiteLogs(site.ID, s.SitePHPLogPath(site.ID), "PHP 错误日志")
	// WAF 审计日志一并清理(Waf 未接线时跳过)
	if s.Waf != nil {
		s.removeSiteLogs(site.ID, s.Waf.AuditLogPath(site.ID), "WAF 审计日志")
	}
	// 站点 conf 一并删除(残留会被主文件 import 继续加载;失败仅记日志,applyConfig 会重写主文件)
	if err := os.Remove(s.siteConfPath(site.ID)); err != nil && !os.IsNotExist(err) {
		log.Printf("[litepanel] 删除站点 %d 的配置文件失败: %v", site.ID, err)
	}
	if err := s.DB.Where("resource_type = ? AND resource_key = ?", model.ShareResSite, siteShareKey(site.ID)).
		Delete(&model.ShareGrant{}).Error; err != nil {
		log.Printf("[litepanel] 清理站点 %d 的共享授权失败: %v", site.ID, err)
	}
	s.uninstallLinkedApp(viewer, site)
	return s.applyConfig()
}

// uninstallLinkedApp 项目类型站点删除联动(v0.10.1 binary;v0.11 推广到 node/go/python/java):
// 仅项目类型且 UpstreamAppID 非空时,经现有 Operate("uninstall") 异步卸载路径卸载关联应用
// (含 local 进程停止与目录清理);应用已不存在/联动失败仅记日志,不影响删站结果;其他类型一律不联动。
func (s *WebsiteService) uninstallLinkedApp(viewer *Viewer, site *model.Site) {
	if !model.IsProjectSiteType(site.Type) || site.UpstreamAppID == nil {
		return
	}
	if s.Apps == nil {
		log.Printf("[litepanel] 删除站点 %d 跳过联动卸载应用: 应用服务未接线", site.ID)
		return
	}
	var app model.App
	if err := s.DB.First(&app, *site.UpstreamAppID).Error; err != nil {
		log.Printf("[litepanel] 删除站点 %d 联动卸载应用失败(应用不存在): %v", site.ID, err)
		return
	}
	if _, _, err := s.Apps.Operate(viewer, &app, "uninstall"); err != nil {
		log.Printf("[litepanel] 删除站点 %d 联动卸载应用 %d 失败: %v", site.ID, app.ID, err)
	}
}

// SharedSiteMount 被共享站点在文件管理器中的挂载(v0.7)。
type SharedSiteMount struct {
	Prefix   string // 用户视角挂载前缀,如 /@shared/alice/example.com
	Root     string // 服务端绝对路径(站点 Root)
	Owner    string // 归属用户名
	Name     string // 主域名
	Writable bool   // 是否可写(manage 权限)
}

// SharedSiteMounts viewer 可用的被共享站点挂载(给文件管理器):
// admin/nil viewer 返回空;仅取可挂载站点(见 ShareMountPrefixFor)且非本人归属;
// 前缀重复时首条生效(跳过后续,同一前缀只挂一个目录)。
func (s *WebsiteService) SharedSiteMounts(viewer *Viewer) []SharedSiteMount {
	mounts := []SharedSiteMount{}
	if viewer == nil || viewer.IsAdmin || s.Shares == nil {
		return mounts
	}
	index := s.Shares.PermIndex(viewer)
	ids := make([]uint, 0, len(index))
	permsByID := map[uint]SharePerms{}
	for key, perms := range index {
		if !strings.HasPrefix(key, model.ShareResSite+":") {
			continue
		}
		id, err := strconv.ParseUint(strings.TrimPrefix(key, model.ShareResSite+":"), 10, 64)
		if err != nil {
			continue
		}
		ids = append(ids, uint(id))
		permsByID[uint(id)] = perms
	}
	if len(ids) == 0 {
		return mounts
	}
	var sites []model.Site
	if err := s.DB.Where("id IN ?", ids).Order("id ASC").Find(&sites).Error; err != nil {
		return mounts
	}
	ownerIDs := make([]uint, 0, len(sites))
	for i := range sites {
		ownerIDs = append(ownerIDs, sites[i].UserID)
	}
	names := usernamesByIDs(s.DB, ownerIDs)
	seen := map[string]bool{}
	for i := range sites {
		site := &sites[i]
		if site.UserID == viewer.ID {
			continue
		}
		owner := names[site.UserID]
		prefix, mountable := s.ShareMountPrefixFor(site, owner)
		if !mountable { // 非 static/根目录为空/归属用户名缺失/根目录在 wwwroot 之外
			continue
		}
		if seen[prefix] {
			continue // 前缀重复时首条生效
		}
		seen[prefix] = true
		name := ""
		if len(site.Domains) > 0 {
			name = site.Domains[0]
		}
		mounts = append(mounts, SharedSiteMount{
			Prefix:   prefix,
			Root:     site.Root,
			Owner:    owner,
			Name:     name,
			Writable: permsByID[site.ID].Manage,
		})
	}
	return mounts
}

// ShareMountPrefixFor 站点作为被共享挂载时的用户视角前缀(v0.7 安全边界):
// 仅 static 且 Root 非空且 Root 位于面板 wwwroot 内的站点可挂载——防止归属人或
// 持 manage 的被共享者把 root 改到 wwwroot 之外,再借共享挂载获得任意路径的文件浏览。
// /shares/mine 与文件管理器挂载共用此口径,保证一致。
func (s *WebsiteService) ShareMountPrefixFor(site *model.Site, ownerUsername string) (string, bool) {
	if site == nil || site.Mode != model.SiteModeStatic || site.Root == "" || ownerUsername == "" {
		return "", false
	}
	root := filepath.Clean(site.Root)
	if !pathWithin(s.wwwroot, root) {
		return "", false
	}
	return SharedMountPrefix(ownerUsername, root), true
}

// validateSiteType 站点类型与备注校验(创建与更新共用);php 需已安装运行环境,
// 且 phpVersion(若指定)须命中某 ready php 运行环境的 minor(v0.16);
// 非 php 站点携带 phpVersion → 400。
func (s *WebsiteService) validateSiteType(site *model.Site) error {
	if site.Type != model.SiteTypePHP && site.PHPVersion != "" {
		return Errf(400, "仅 PHP 站点支持版本")
	}
	switch site.Type {
	case "":
		return Errf(400, "必须指定站点类型")
	case model.SiteTypePHP:
		if !s.PHPFPM.HasReadyRuntime() {
			return Errf(400, "PHP 运行环境未安装，请先在「运行环境」页安装 PHP")
		}
		if site.PHPVersion != "" && !s.PHPFPM.MinorReady(site.PHPVersion) {
			return Errf(400, "PHP 版本未安装: %s", site.PHPVersion)
		}
	}
	if !validSiteTypes[site.Type] {
		return Errf(400, "不支持的站点类型: %s", site.Type)
	}
	if len(site.Remark) > 255 {
		return Errf(400, "备注不能超过 255 个字符")
	}
	return nil
}

// applySiteType 按 Type 推导 Mode 并处理 root(纯推导,无目录副作用;建目录由 CreateSite 在
// 全部校验通过后调 ensureStaticRoot):
//   - static/php → mode=static;root 为空时自动取 <base>/<主域名>(base 为归属用户的 wwwroot 基址,
//     v0.7.1 起统一为 <wwwroot>/<username>,admin 亦不例外;v0.5~v0.7 admin 为 wwwroot 根)
//   - 其余类型 → mode=proxy;忽略/清空 root,不创建目录
func (s *WebsiteService) applySiteType(site *model.Site, base string) error {
	if site.Type == model.SiteTypeStatic || site.Type == model.SiteTypePHP {
		site.Mode = model.SiteModeStatic
		if site.Root == "" && len(site.Domains) > 0 {
			// 地址条目的 ':' 替换为 '_' 派生目录名(:8080 → <base>/_8080)
			site.Root = filepath.Join(base, siteEntryDirName(site.Domains[0]))
		}
		return nil
	}
	site.Mode = model.SiteModeProxy
	site.Root = ""
	return nil
}

// ensureStaticRoot 创建静态站点根目录(0o755);目录为新建时写入含域名的占位首页(UTF-8):
// php 站点写 index.php(PHP 代码),其余写 index.html,已存在目录一律不覆盖。
func (s *WebsiteService) ensureStaticRoot(root, domain string, siteType string) error {
	if root == "" {
		return nil
	}
	_, statErr := os.Stat(root)
	existed := statErr == nil
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Errf(500, "创建站点根目录失败: %v", err)
	}
	if existed {
		return nil
	}
	if siteType == model.SiteTypePHP {
		content := fmt.Sprintf(`<?php
// 站点 %s 占位首页,可替换为您的 PHP 程序
header('Content-Type: text/html; charset=utf-8');
echo '<!DOCTYPE html>
<html>
<head><meta charset="utf-8"><title>%s</title></head>
<body style="font-family: sans-serif; text-align: center; padding-top: 10vh">
<h1>%s</h1>
<p>PHP 站点已创建,当前页面由 index.php 生成。</p>
</body>
</html>';
`, domain, domain, domain)
		if err := os.WriteFile(filepath.Join(root, "index.php"), []byte(content), 0o644); err != nil {
			return Errf(500, "写入占位 index.php 失败: %v", err)
		}
		return nil
	}
	content := fmt.Sprintf("<!DOCTYPE html>\n<html>\n<head><meta charset=\"utf-8\"><title>%s</title></head>\n<body><h1>%s</h1><p>站点已创建,请上传站点文件。</p></body>\n</html>\n", domain, domain)
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte(content), 0o644); err != nil {
		return Errf(500, "写入占位 index.html 失败: %v", err)
	}
	return nil
}

// validateDomains 域名校验(非空、格式、去重、跨站点占用);excludeID 为更新时排除自身的站点 id。
func (s *WebsiteService) validateDomains(site *model.Site, excludeID uint) error {
	if len(site.Domains) == 0 {
		return Errf(400, "必须指定域名")
	}
	seen := map[string]bool{}
	for _, d := range site.Domains {
		if !validSiteEntry(d) {
			return Errf(400, "域名不合法: %s", d)
		}
		if seen[d] {
			return Errf(400, "域名重复: %s", d)
		}
		seen[d] = true
	}
	var others []model.Site
	if err := s.DB.Find(&others).Error; err != nil {
		return Errf(500, "查询站点失败: %v", err)
	}
	for i := range others {
		if others[i].ID == excludeID {
			continue
		}
		for _, d := range others[i].Domains {
			if seen[d] {
				return Errf(400, "域名已被站点 %d 使用: %s", others[i].ID, d)
			}
		}
	}
	return nil
}

// validateRules Mode/HTTPSMode 业务规则校验(Mode 应已由 Type 推导)。
func (s *WebsiteService) validateRules(site *model.Site) error {
	switch site.Mode {
	case model.SiteModeProxy:
		hasApp := site.UpstreamAppID != nil
		hasUpstream := site.Upstream != ""
		if site.Type == model.SiteTypeBinary {
			// binary 站点由 API 层编排:UpstreamAppID 与 Upstream(127.0.0.1:<port>)成对回填,须同时存在
			if !hasApp || !hasUpstream {
				return Errf(400, "binary 站点必须同时携带 upstreamAppId 与 upstream")
			}
		} else if model.IsProjectSiteType(site.Type) {
			// v0.11 项目类型站点(node/go/python/java)由 API 层编排建应用时二者成对回填;
			// 手动反代场景仍允许仅提供其一,两者都不提供才拒绝
			if !hasApp && !hasUpstream {
				return Errf(400, "proxy 模式必须且只能提供 upstreamAppId 或 upstream 其一")
			}
		} else if hasApp == hasUpstream {
			return Errf(400, "proxy 模式必须且只能提供 upstreamAppId 或 upstream 其一")
		}
		if hasApp {
			var count int64
			s.DB.Model(&model.App{}).Where("id = ?", *site.UpstreamAppID).Count(&count)
			if count == 0 {
				return Errf(400, "上游应用不存在: %d", *site.UpstreamAppID)
			}
		}
	case model.SiteModeStatic:
		if site.Root == "" {
			return Errf(400, "static 模式必须指定 root")
		}
	default:
		return Errf(400, "不支持的模式: %s", site.Mode)
	}
	switch site.HTTPSMode {
	case model.SiteHTTPSModeAuto, model.SiteHTTPSModeHTTP:
	case model.SiteHTTPSModeManual:
		if site.CertPath == "" || site.KeyPath == "" {
			return Errf(400, "manual 模式必须指定证书与私钥路径")
		}
		if info, err := os.Stat(site.CertPath); err != nil || info.IsDir() {
			return Errf(400, "证书文件不存在: %s", site.CertPath)
		}
		if info, err := os.Stat(site.KeyPath); err != nil || info.IsDir() {
			return Errf(400, "私钥文件不存在: %s", site.KeyPath)
		}
	default:
		return Errf(400, "不支持的 httpsMode: %s", site.HTTPSMode)
	}
	return s.validateConfigPanelRules(site)
}

// validateConfigPanelRules v0.8 站点配置面板字段校验(设计第六节):
// runDir / indexDocs / rewriteName+rewriteCustom / redirects / proxyRules / hotlink / accessCtl。
func (s *WebsiteService) validateConfigPanelRules(site *model.Site) error {
	// runDir:Trim "/" 后为空或不含 ".."、不以 / 开头;长度 ≤128
	if len(site.RunDir) > 128 {
		return Errf(400, "运行目录不能超过 128 个字符")
	}
	if cleaned := strings.Trim(site.RunDir, "/"); cleaned != "" {
		if strings.Contains(cleaned, "..") {
			return Errf(400, "运行目录不能包含 ..")
		}
	}
	// indexDocs:每项 ^[A-Za-z0-9._-]+$,1..10 项(空 = 未设置/清空,允许)
	if len(site.IndexDocs) > 10 {
		return Errf(400, "默认文档最多 10 项")
	}
	indexDocRe := regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	for _, d := range site.IndexDocs {
		if !indexDocRe.MatchString(d) {
			return Errf(400, "默认文档不合法: %s", d)
		}
	}
	// 伪静态:rewriteName 必须在模板集合或 ""/custom;custom 时 rewriteCustom 非空;≤2000 字符
	if !validRewriteName(site.RewriteName) {
		return Errf(400, "不支持的伪静态模板: %s", site.RewriteName)
	}
	if len(site.RewriteCustom) > 2000 {
		return Errf(400, "自定义伪静态内容不能超过 2000 个字符")
	}
	if site.RewriteName == model.RewriteCustom && strings.TrimSpace(site.RewriteCustom) == "" {
		return Errf(400, "自定义伪静态内容不能为空")
	}
	// 重定向规则 ≤20 条
	if len(site.Redirects) > 20 {
		return Errf(400, "重定向规则最多 20 条")
	}
	for _, r := range site.Redirects {
		if err := s.validateRedirectRule(r); err != nil {
			return err
		}
	}
	// 路径反代规则 ≤20 条
	if len(site.ProxyRules) > 20 {
		return Errf(400, "路径代理规则最多 20 条")
	}
	for _, pr := range site.ProxyRules {
		if !strings.HasPrefix(pr.Path, "/") || len(pr.Path) <= 1 {
			return Errf(400, "路径代理规则必须以 / 开头且长度大于 1: %s", pr.Path)
		}
		if strings.TrimSpace(pr.Target) == "" {
			return Errf(400, "路径代理目标不能为空")
		}
	}
	// 防盗链:enabled 时 domains 1..20(逐项过域名校验)、exts 每项 ^[a-z0-9]{1,8}$ 且 1..30 个
	if h := site.Hotlink; h != nil && h.Enabled {
		if len(h.Domains) < 1 || len(h.Domains) > 20 {
			return Errf(400, "防盗链域名数量须在 1..20 之间")
		}
		for _, d := range h.Domains {
			if !validDomainRe.MatchString(d) {
				return Errf(400, "防盗链域名不合法: %s", d)
			}
		}
		if len(h.Exts) < 1 || len(h.Exts) > 30 {
			return Errf(400, "防盗链后缀数量须在 1..30 之间")
		}
		extRe := regexp.MustCompile(`^[a-z0-9]{1,8}$`)
		for _, e := range h.Exts {
			if !extRe.MatchString(e) {
				return Errf(400, "防盗链后缀不合法: %s", e)
			}
		}
	}
	// 访问限制:mode ∈ {off,allow,deny};非 off 时 ips 1..50 且均可解析
	if acl := site.AccessCtl; acl != nil {
		switch acl.Mode {
		case "off":
		case "allow", "deny":
			if len(acl.IPs) < 1 || len(acl.IPs) > 50 {
				return Errf(400, "IP 列表数量须在 1..50 之间")
			}
			for _, ip := range acl.IPs {
				if _, _, err := net.ParseCIDR(ip); err != nil && net.ParseIP(ip) == nil {
					return Errf(400, "IP 或 CIDR 不合法: %s", ip)
				}
			}
		default:
			return Errf(400, "不支持的访问限制模式: %s", acl.Mode)
		}
	}
	// WAF:mode ∈ {detection,blocking}
	if w := site.Waf; w != nil && w.Mode != model.WafModeDetection && w.Mode != model.WafModeBlocking {
		return Errf(400, "不支持的 WAF 模式: %s", w.Mode)
	}
	return nil
}

// validateRedirectRule 单条重定向规则校验(设计第六节):
//   - code ∈ {301,302,307,308};type ∈ {host,path}
//   - path 型:from 以 / 开头、长度>1、无空白与 {};to 非空
//   - host 型:from 过 validSiteEntry(合法域名/地址条目)且不得与任何站点域名重复
//     (地址条目重复由 caddy validate 兜底);to 非空、http(s):// 开头、无 {}
func (s *WebsiteService) validateRedirectRule(r model.SiteRedirect) error {
	switch r.Code {
	case 301, 302, 307, 308:
	default:
		return Errf(400, "重定向状态码不合法: %d", r.Code)
	}
	switch r.Type {
	case siteRedirectPath:
		if !strings.HasPrefix(r.From, "/") || len(r.From) <= 1 {
			return Errf(400, "重定向来源必须以 / 开头且长度大于 1: %s", r.From)
		}
		if strings.ContainsAny(r.From, " \t\r\n{}") {
			return Errf(400, "重定向来源不能包含空白或花括号: %s", r.From)
		}
	case siteRedirectHost:
		if !validSiteEntry(r.From) {
			return Errf(400, "重定向来源不合法: %s", r.From)
		}
		var others []model.Site
		if err := s.DB.Find(&others).Error; err != nil {
			return Errf(500, "查询站点失败: %v", err)
		}
		for i := range others {
			for _, d := range others[i].Domains {
				if d == r.From {
					return Errf(400, "重定向来源与站点域名重复: %s", r.From)
				}
			}
		}
	default:
		return Errf(400, "重定向类型不合法: %s", r.Type)
	}
	if strings.TrimSpace(r.To) == "" {
		return Errf(400, "重定向目标不能为空")
	}
	if strings.ContainsAny(r.To, "{}") {
		return Errf(400, "重定向目标不能包含花括号: %s", r.To)
	}
	if r.Type == siteRedirectHost && !strings.HasPrefix(r.To, "http://") && !strings.HasPrefix(r.To, "https://") {
		return Errf(400, "host 型重定向目标必须以 http(s):// 开头: %s", r.To)
	}
	return nil
}

// ---------- 站点配置文件(GET/PUT config)----------

// SiteConfig 站点配置文件载荷(GET /sites/:id/config)。
type SiteConfig struct {
	Content string `json:"content"`
	RawMode bool   `json:"rawMode"`
	Path    string `json:"path"`
}

// GetSiteConfig 读取站点 .conf 内容;文件不存在时按 DB 即时渲染(不落盘)。
func (s *WebsiteService) GetSiteConfig(site *model.Site) (*SiteConfig, error) {
	path := s.siteConfPath(site.ID)
	data, err := os.ReadFile(path)
	if err == nil {
		return &SiteConfig{Content: string(data), RawMode: site.RawMode, Path: path}, nil
	}
	if !os.IsNotExist(err) {
		return nil, Errf(500, "读取站点配置失败: %v", err)
	}
	return &SiteConfig{Content: s.renderSiteConf(site, s.wafGenContextCurrent()), RawMode: site.RawMode, Path: path}, nil
}

// UpdateSiteConfigRequest PUT /sites/:id/config 请求(content 手改 与 reset 重生成 二选一)。
type UpdateSiteConfigRequest struct {
	Content *string
	Reset   bool
}

// UpdateSiteConfig 保存站点配置文件:
//   - content 手改:validate 通过才落盘(不落盘时零副作用),置 rawMode=true
//   - reset 重生成:按 DB 数据渲染覆盖,rawMode=false
//
// validate/reload 失败返回 500 带 stderr 摘要。成功返回最终内容与 rawMode。
func (s *WebsiteService) UpdateSiteConfig(site *model.Site, req UpdateSiteConfigRequest) (*SiteConfig, error) {
	if req.Reset && req.Content != nil {
		return nil, Errf(400, "content 与 reset 只能提供其一")
	}
	confs, mainContent, _, waf, err := s.renderAllWithWaf()
	if err != nil {
		return nil, err
	}
	var finalContent string
	newRawMode := false
	switch {
	case req.Reset:
		finalContent = s.renderSiteConf(site, waf)
		newRawMode = false
	case req.Content != nil:
		finalContent = *req.Content
		newRawMode = true
	default:
		return nil, Errf(400, "content 与 reset 必须提供其一")
	}
	if err := s.validateConfs(mainContent, confs, site.ID, finalContent); err != nil {
		return nil, err // 校验失败不落盘
	}
	if err := s.writeSiteConfContent(site.ID, finalContent); err != nil {
		return nil, err
	}
	// 主文件缺失(从未生成过)时补齐,保证 reload/启动可用
	if _, err := os.Stat(s.configPath); os.IsNotExist(err) {
		if err := s.writeCaddyfileContent(mainContent); err != nil {
			return nil, err
		}
	}
	site.RawMode = newRawMode
	if err := s.DB.Model(site).Update("raw_mode", newRawMode).Error; err != nil {
		return nil, Errf(500, "保存站点失败: %v", err)
	}
	if err := s.Reload(); err != nil {
		return nil, err
	}
	return &SiteConfig{Content: finalContent, RawMode: newRawMode, Path: s.siteConfPath(site.ID)}, nil
}

// ---------- DNS 检查 ----------

// MatchDNS 判定域名解析结果是否指向本机(纯函数):
// resolved 与 localIps∪{publicIp} 有交集 → true;无交集且 publicIp 为 nil → null(无法判定);否则 false。
func MatchDNS(resolved, localIPs []string, publicIP *string) *bool {
	set := make(map[string]bool, len(localIPs)+1)
	for _, ip := range localIPs {
		set[ip] = true
	}
	if publicIP != nil {
		set[*publicIP] = true
	}
	for _, ip := range resolved {
		if set[ip] {
			v := true
			return &v
		}
	}
	if publicIP == nil {
		return nil
	}
	v := false
	return &v
}

// DNSCheck 解析域名并与本机 IP 比对(解析失败时 resolved 为空,不算错误)。
func (s *WebsiteService) DNSCheck(domain string) (*DNSCheckResult, error) {
	if domain == "" {
		return nil, Errf(400, "必须指定 domain")
	}
	resolved, _ := net.LookupHost(domain)
	if resolved == nil {
		resolved = []string{}
	}
	local := localIPAddresses()
	if local == nil {
		local = []string{}
	}
	public := fetchPublicIP()
	return &DNSCheckResult{
		Domain:   domain,
		Resolved: resolved,
		LocalIPs: local,
		PublicIP: public,
		Match:    MatchDNS(resolved, local, public),
	}, nil
}

// localIPAddresses 本机所有网卡 IP。
func localIPAddresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []string
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip != nil {
				ips = append(ips, ip.String())
			}
		}
	}
	return ips
}

// fetchPublicIP 探测公网出口 IP,失败返回 nil(5s 超时)。
func fetchPublicIP() *string {
	req, err := http.NewRequest(http.MethodGet, "https://api.ipify.org", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "LitePanel/0.1.0")
	resp, err := publicIPClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	buf := make([]byte, 64)
	n, _ := resp.Body.Read(buf)
	ip := strings.TrimSpace(string(buf[:n]))
	if ip == "" {
		return nil
	}
	return &ip
}
