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
	Shares      *ShareService
	Files       *FilesService
	Crons       *CronService
	Database    *DatabaseService
	Pg          *PgService     // v0.8:PostgreSQL 管理
	Redis       *RedisService  // v0.8:Redis 管理
	Sqlite      *SqliteService // v0.8:SQLite 文件库管理
	Terminal    *TerminalService
	Firewall    *FirewallService
	Store       *StoreService
	SysStore    *SysStoreService
	Process     *ProcessService // 系统进程管理(实时采集,无持久化)
	localMgr    *LocalManager
}

// NewPanel 装配全部服务并执行启动恢复。
func NewPanel(cfg *config.Config, db *gorm.DB) *Panel {
	tm := newTaskManager(db, cfg.DataDir)
	docker := newDockerService()
	local := newLocalManager(db, cfg.DataDir)
	sessions := newSessionService(db) // v0.13 先建会话服务,auth 签发与 users 钩子都依赖它
	auth := newAuthService(db, sessions)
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
	p.Audit = newAuditService(db)

	// v0.2 六大功能模块接线(cron 构造即启动调度,无需 Shutdown)
	p.Files = NewFilesService()
	p.Crons = NewCronService(db, cfg.DataDir, tm)
	p.Database = NewDatabaseService(db)
	p.Pg = NewPgService(db)
	p.Redis = NewRedisService(db)
	p.Sqlite = NewSqliteService(db, cfg)
	p.Terminal = NewTerminalService()
	p.Firewall = NewFirewallService()
	p.Store = NewStoreService(db, p.Apps, cfg)
	p.SysStore = NewSysStoreService(db, tm)
	p.Process = NewProcessService()
	syncLocalServers(db) // v0.9 软件商店安装的本机数据库自动接入(kind=local)

	p.ensureDirs()
	tm.RecoverInterrupted()
	p.Runtimes.RecoverInterruptedInstalls()
	local.Recover()
	p.Websites.Recover()
	p.PHPFPM.Recover()
	p.Runtimes.RecoverShellCommands()
	return p
}

// Shutdown 面板退出前的清理(停止本地应用进程、php-fpm 与 Caddy,策略一致)。
func (p *Panel) Shutdown() {
	p.localMgr.StopAll()
	_ = p.PHPFPM.Stop()
	_ = p.Websites.Stop()
}

func (p *Panel) ensureDirs() {
	for _, sub := range []string{"", "apps", "tasks", "runtimes", "bin", "caddy", "caddy/sites", "php-fpm", "sqlite", "compose"} {
		dir := filepath.Join(p.Cfg.DataDir, sub)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Printf("[litepanel] 创建数据目录失败 %s: %v", dir, err)
		}
	}
}
