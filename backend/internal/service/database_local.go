// 本机数据库自动接入(v0.9):软件商店(sys_apps)安装的 mysql/mariadb、postgresql、redis
// 自动维护一条 kind="local" 的 DbServer(host 固定 127.0.0.1,命令构造走 remote 路径);
// 另提供 /api/v1/db/detect-local 的本机端口 TCP 探测。包级符号一律 dbLocal/db 前缀。
package service

import (
	"errors"
	"fmt"
	"log"
	"net"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// local 接入固定口径。
const (
	// dbLocalHost local 接入固定主机地址(host 输入被忽略)。
	dbLocalHost = "127.0.0.1"
	// dbLocalProbeTimeout 单端口 TCP 探测超时。
	dbLocalProbeTimeout = 500 * time.Millisecond
)

// 三类型默认端口(与各类型 remote 分支缺省一致)。
const (
	dbLocalMySQLPort = 3306
	dbLocalPgPort    = 5432
	dbLocalRedisPort = 6379
)

// dbLocalSyncDef 单类型的同步口径:命中 sys_apps 哪些 app_id、落库的字段标准值。
type dbLocalSyncDef struct {
	dbType      string   // db_servers.type
	appIDs      []string // sys_apps.app_id 命中集合(按序取首个 installed)
	name        string   // 标准名称(每次同步覆盖)
	username    string   // 标准用户名(redis 存空)
	port        int      // 标准端口
	usePassword bool     // true = 密码取 sys_apps.Password;false = 恒空(redis 默认无密码)
}

// dbLocalSyncDefs 三类型的同步口径(mysql 优先于 mariadb:同时安装时取 mysql 口径)。
var dbLocalSyncDefs = []dbLocalSyncDef{
	{dbType: "mysql", appIDs: []string{"mysql", "mariadb"}, name: "本机 MySQL", username: "root", port: dbLocalMySQLPort, usePassword: true},
	{dbType: "postgres", appIDs: []string{"postgresql"}, name: "本机 PostgreSQL", username: "postgres", port: dbLocalPgPort, usePassword: true},
	{dbType: "redis", appIDs: []string{"redis"}, name: "本机 Redis", username: "", port: dbLocalRedisPort, usePassword: false},
}

// syncLocalServers 把 sys_apps 中已安装(status=installed)的 mysql/mariadb、postgresql、redis
// 同步为各类型一条 kind="local" 的 DbServer:
//   - 无目标行 → 创建(名称/用户名/端口/密码按上表标准值);
//   - 已有目标行(db_servers WHERE type=<类型> AND kind="local")→ name/username/password/port/
//     host/containerName 每次同步为标准值,remark 保留;
//   - sys_apps 无记录或 status != installed → 不创建也不删除已有 local 行(用户可能手动接入过);
//   - 任何失败仅记日志,不向调用方报错(触发点在三个 ListServers 与 NewPanel,不阻断列表)。
func syncLocalServers(db *gorm.DB) {
	if db == nil {
		return
	}
	for _, def := range dbLocalSyncDefs {
		password, found := "", false
		for _, appID := range def.appIDs {
			var rec model.SysApp
			err := db.Where("app_id = ? AND status = ?", appID, model.SysAppStatusInstalled).First(&rec).Error
			if err == nil {
				found = true
				if def.usePassword {
					password = rec.Password
				}
				break
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				log.Printf("[litepanel] 同步本机 %s:查询 sys_apps(%s)失败: %v", def.dbType, appID, err)
				break
			}
		}
		if !found {
			continue // 未安装(或状态非 installed):不创建、不动已有 local 行
		}
		var srv model.DbServer
		err := db.Where("type = ? AND kind = ?", def.dbType, "local").First(&srv).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			row := model.DbServer{
				Type: def.dbType, Name: def.name, Kind: "local",
				Host: dbLocalHost, Port: def.port,
				Username: def.username, Password: password,
			}
			if err := db.Create(&row).Error; err != nil {
				log.Printf("[litepanel] 同步本机 %s:创建 local 接入记录失败: %v", def.dbType, err)
			}
		case err != nil:
			log.Printf("[litepanel] 同步本机 %s:查询 local 接入记录失败: %v", def.dbType, err)
		default:
			srv.Name = def.name
			srv.Kind = "local"
			srv.Host = dbLocalHost
			srv.Port = def.port
			srv.ContainerName = ""
			srv.Username = def.username
			srv.Password = password // remark 等其余字段保留
			if err := db.Save(&srv).Error; err != nil {
				log.Printf("[litepanel] 同步本机 %s:更新 local 接入记录失败: %v", def.dbType, err)
			}
		}
	}
}

// ---------- 本机端口探测(GET /api/v1/db/detect-local)----------

// DbLocalDetect 本机数据库默认端口探测结果(端口可连 = true)。
type DbLocalDetect struct {
	Mysql    bool `json:"mysql"`
	Postgres bool `json:"postgres"`
	Redis    bool `json:"redis"`
}

// dbLocalDialTimeout TCP 拨号抽象(包级变量,测试注入)。
var dbLocalDialTimeout = net.DialTimeout

// dbProbeLocalPort 探测 127.0.0.1:port 是否可连(单口 500ms 超时;拒绝/超时均视为未监听)。
func dbProbeLocalPort(port int) bool {
	conn, err := dbLocalDialTimeout("tcp", fmt.Sprintf("%s:%d", dbLocalHost, port), dbLocalProbeTimeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// DetectLocalDatabases TCP 探测本机数据库默认端口(3306/5432/6379),
// 供前端提示用户「接入」手动安装在本机的库(接入仍走正常创建端点,kind=local)。
func DetectLocalDatabases() DbLocalDetect {
	return DbLocalDetect{
		Mysql:    dbProbeLocalPort(dbLocalMySQLPort),
		Postgres: dbProbeLocalPort(dbLocalPgPort),
		Redis:    dbProbeLocalPort(dbLocalRedisPort),
	}
}
