// Package service 聚合面板全部业务服务。
package service

import (
	"log"
	"os"
	"path/filepath"

	"gorm.io/gorm"

	"litepanel/internal/config"
)

// Panel 服务聚合根。
type Panel struct {
	Cfg         *config.Config
	DB          *gorm.DB
	Auth        *AuthService
	Sessions    *SessionService // v0.13 设备会话(签发/校验/吊销)+ 扫码协议内存态
	Tasks       *TaskManager
	Docker      *DockerService
	DockerExtra *DockerExtraService // Docker 管理扩展(镜像/网络/卷/编排/仓库/信息)
	Runtimes    *RuntimeService
	Apps        *AppService
	Dashboard   *DashboardService
	System      *SystemService
	Resources   *ResourceService // 系统资源详情(实时采集,无持久化)
	Settings    *SettingsService
	Websites    *WebsiteService
	PHPFPM      *PHPFPMService
	Users       *UserService
	Audit       *AuditService
	ApiTokens   *ApiTokenService // API Token 签发/认证 + 写审批(PendingApproval)
	Shares      *ShareService
	Files       *FilesService
	Crons       *CronService
	Database    *DatabaseService
	Pg          *PgService     // v0.8:PostgreSQL 管理
	Redis       *RedisService  // v0.8:Redis 管理
	Sqlite      *SqliteService // v0.8:SQLite 文件库管理
	Trash       *TrashService  // 回收站(文件+数据库删除默认入站,可恢复/清空)
	Terminal    *TerminalService
	Firewall    *FirewallService
	Waf         *WafService // WAF 模块(全局配置/事件采集/查询统计)
	Store       *StoreService
	StoreSrc    *StoreSourceService // 应用源(1Panel 格式仓库拉取并导入目录)
	SysStore    *SysStoreService
	Process     *ProcessService // 系统进程管理(实时采集,无持久化)
	Agent       *AgentService   // 内置 server-agent(读写文件/跑命令,仅管理员)
	localMgr    *LocalManager
}

// NewPanel 装配全部服务并执行启动恢复。
func NewPanel(cfg *config.Config, db *gorm.DB) *Panel {
	// 配置归一化:Load 已填生产值;手工构造(测试/嵌入)缺省回退数据目录内,
	// 避免测试触碰真实 /home 与系统账号。
	if cfg.HomeBase == "" {
		cfg.HomeBase = filepath.Join(cfg.DataDir, "home")
	}
	if cfg.LegacyWWWRoot == "" {
		cfg.LegacyWWWRoot = filepath.Join(cfg.DataDir, "wwwroot")
	}
	tm := newTaskManager(db, cfg.DataDir)
	tm.homeBase = cfg.HomeBase
	docker := newDockerService()
	local := newLocalManager(db, cfg.DataDir)
	local.homeBase = cfg.HomeBase
	sessions := newSessionService(db) // v0.13 先建会话服务,auth 签发与 users 钩子都依赖它
	auth := newAuthService(db, sessions)
	auth.homeBase = cfg.HomeBase
	phpFPM := newPHPFPMService(db, cfg)

	p := &Panel{
		Cfg:         cfg,
		DB:          db,
		Auth:        auth,
		Sessions:    sessions,
		Tasks:       tm,
		Docker:      docker,
		DockerExtra: NewDockerExtraService(db, cfg.DataDir, docker, tm),
		localMgr:    local,
	}
	p.Runtimes = newRuntimeService(db, cfg, tm)
	p.Runtimes.PHPFPM = phpFPM // php.ini 写入后按需重启 fpm
	p.Apps = newAppService(db, cfg, tm, docker, local)
	p.Dashboard = newDashboardService(db, docker)
	p.System = newSystemService(cfg, docker)
	p.Resources = newResourceService()
	p.Settings = newSettingsService(cfg, db, auth)
	// v0.7:共享授权服务先构造,供站点模块与 API 层共用
	shares := newShareService(db)
	p.Websites = newWebsiteService(db, cfg, tm, docker, phpFPM)
	p.Websites.Shares = shares
	p.Websites.Apps = p.Apps    // v0.10.1:binary 站点删除联动卸载本地进程应用
	p.Dashboard.shares = shares // v0.7.2:mine 概览共享计数
	p.Shares = shares
	p.PHPFPM = phpFPM
	p.Users = newUserService(db, sessions)
	p.Users.homeBase = cfg.HomeBase
	p.Audit = newAuditService(db)
	p.ApiTokens = newApiTokenService(db)

	// v0.2 六大功能模块接线(cron 构造即启动调度,无需 Shutdown)
	p.Files = NewFilesService()
	p.Crons = NewCronService(db, cfg.DataDir, tm)
	p.Database = NewDatabaseService(db)
	p.Pg = NewPgService(db)
	p.Redis = NewRedisService(db)
	p.Sqlite = NewSqliteService(db, cfg)
	// 回收站:依赖 MySQL/PG/SQLite 模块;构造后启动过期清理循环(启动即清一次,此后每 24 小时)
	p.Trash = NewTrashService(db, cfg, p.Database, p.Pg, p.Sqlite)
	p.Trash.StartCleanupLoop()
	p.Terminal = NewTerminalService(cfg.DataDir)
	p.Firewall = NewFirewallService()
	// WAF:与 Websites 互指(生成注入用 GenContext、配置更新走 applyConfig、删站清审计日志)
	p.Waf = newWafService(db, cfg, p.Websites)
	p.Websites.Waf = p.Waf
	p.Store = NewStoreService(db, p.Apps, cfg)
	p.StoreSrc = NewStoreSourceService(db, tm, cfg)
	p.SysStore = NewSysStoreService(db, tm)
	p.Process = NewProcessService()
	p.Agent = newAgentService(cfg, db, p.Settings)
	syncLocalServers(db) // v0.9 软件商店安装的本机数据库自动接入(kind=local)

	p.ensureDirs()
	EnsureAllUserHomes(db, cfg) // 存量用户:旧 wwwroot 迁移进 /home + 补建系统用户/家目录(先于站点恢复)
	tm.RecoverInterrupted()
	p.StoreSrc.RecoverInterrupted() // 中断的 store_sync 任务已被标 failed,同步中的源状态回正为 error
	p.Runtimes.RecoverInterruptedInstalls()
	local.Recover()
	p.PHPFPM.BackfillSiteVersions() // v0.16 一次性回填存量 php 站点版本(先于 Nginx/fpm 拉起)
	p.Websites.Recover()
	p.PHPFPM.Recover()
	p.Runtimes.RecoverShellCommands()
	p.Waf.EnsureConfig()   // WAF 全局配置单行 + 审计目录 ensure(幂等)
	p.Waf.StartCollector() // WAF 事件采集循环(解析站点访问日志)
	return p
}

// Shutdown 面板退出前的清理(停止本地应用进程、php-fpm 全部实例与 Nginx,策略一致)。
func (p *Panel) Shutdown() {
	p.localMgr.StopAll()
	p.PHPFPM.StopAll()
	p.Waf.StopCollector()
	_ = p.Websites.Stop()
}

func (p *Panel) ensureDirs() {
	for _, sub := range []string{"", "apps", "tasks", "runtimes", "bin", "nginx", "nginx/sites", "nginx/acme-webroot", "logs/sites", "php-fpm", "sqlite", "compose", "trash", "trash/files", "trash/db", "store", "store/assets", "store/repos"} {
		dir := filepath.Join(p.Cfg.DataDir, sub)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Printf("[litepanel] 创建数据目录失败 %s: %v", dir, err)
		}
	}
}
