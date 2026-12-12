// MySQL 管理 /api/v1/db:服务器 CRUD、库/用户/授权管理、SQL 控制台。
// 同包并行开发:包级符号一律 database/db 前缀或 databaseHandler 方法。
package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// RegisterDatabaseRoutes 注册 /api/v1/db 路由(v0.6 读写分离):
// 库的查看/建/删对所有登录用户开放(归属隔离在 service 层);服务器管理与用户/授权/控制台 admin-only。
func RegisterDatabaseRoutes(authed, admin *gin.RouterGroup, svc *service.DatabaseService, trash *service.TrashService, audit *service.AuditService) {
	h := &databaseHandler{svc: svc, trash: trash, audit: audit}
	s := authed.Group("/db/servers")
	s.GET("", h.listServers)
	s.GET("/:id/databases", h.listDatabases)
	s.POST("/:id/databases", h.createDatabase)
	s.PUT("/:id/databases/:name/password", h.changeDatabasePassword)
	s.DELETE("/:id/databases/:name", h.dropDatabase)

	a := admin.Group("/db/servers")
	a.POST("", h.createServer)
	a.PUT("/:id", h.updateServer)
	a.DELETE("/:id", h.deleteServer)
	a.POST("/:id/test", h.testServer)
	a.GET("/:id/users", h.listUsers)
	a.POST("/:id/users", h.createUser)
	a.PUT("/:id/users", h.updateUser)
	a.DELETE("/:id/users", h.deleteUser)
	a.GET("/:id/grants", h.listGrants)
	a.POST("/:id/grants", h.grantPrivileges)
	a.DELETE("/:id/grants", h.revokePrivileges)
	a.POST("/:id/query", h.query)
	a.GET("/:id/conn-info", h.connInfo)
	a.PUT("/:id/password", h.changePassword)
}

// databaseHandler db 模块 handler(方法不与包级函数冲突)。
type databaseHandler struct {
	svc   *service.DatabaseService
	trash *service.TrashService // 删库入回收站编排(permanent 缺省 false)
	audit *service.AuditService
}

// dbRecord 写操作成功后记录操作日志(v0.5;失败仅记日志)。
func (h *databaseHandler) dbRecord(c *gin.Context, action, targetName, detail string) {
	h.audit.Record(viewerFrom(c), action, "db", nil, targetName, detail)
}

// ---------- 请求 DTO ----------

// dbServerRequest 服务器新增/更新请求(PUT 时 password 空 = 保留旧密码)。
type dbServerRequest struct {
	Name          string `json:"name" binding:"required"`
	Kind          string `json:"kind" binding:"required"` // docker | remote
	Host          string `json:"host"`                    // remote 必填
	Port          int    `json:"port"`                    // remote 默认 3306
	ContainerName string `json:"containerName"`           // docker 必填
	Username      string `json:"username" binding:"required"`
	Password      string `json:"password"`
	Remark        string `json:"remark"`
}

func (r dbServerRequest) toModel() *model.DbServer {
	return &model.DbServer{
		Name:          r.Name,
		Kind:          r.Kind,
		Host:          r.Host,
		Port:          r.Port,
		ContainerName: r.ContainerName,
		Username:      r.Username,
		Password:      r.Password,
		Remark:        r.Remark,
	}
}

// dbCreateDatabaseRequest 建库请求(password 空 = 服务端随机生成 16 位字母数字)。
type dbCreateDatabaseRequest struct {
	Name     string `json:"name" binding:"required"`
	Charset  string `json:"charset"`  // 缺省 utf8mb4
	Password string `json:"password"` // 每库专属账号密码,可空
}

// dbDatabasePasswordRequest 库专属账号改密请求(密码白名单校验在 service)。
type dbDatabasePasswordRequest struct {
	Password string `json:"password" binding:"required"`
}

// dbUserRequest 用户创建/改密请求(host 缺省 "%")。
type dbUserRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Host     string `json:"host"`
}

// dbGrantRequest 授权请求(privilege 仅 POST 使用:all/read/write;database 传 "*" 表示全局)。
type dbGrantRequest struct {
	Username  string `json:"username" binding:"required"`
	Host      string `json:"host"`
	Database  string `json:"database" binding:"required"`
	Privilege string `json:"privilege"`
}

// dbQueryRequest SQL 控制台请求(单条语句)。
type dbQueryRequest struct {
	SQL string `json:"sql" binding:"required"`
}

// dbPasswordRequest 修改服务器管理密码请求(空密码由 service 校验拒绝,redis 模块另行放行空串)。
type dbPasswordRequest struct {
	Password string `json:"password"`
}

// ---------- 服务器 ----------

func (h *databaseHandler) listServers(c *gin.Context) {
	servers, err := h.svc.ListServers()
	if err != nil {
		respondErr(c, err)
		return
	}
	if servers == nil {
		servers = []model.DbServer{}
	}
	ok(c, servers)
}

func (h *databaseHandler) createServer(c *gin.Context) {
	var req dbServerRequest
	if !bindJSON(c, &req) {
		return
	}
	created, err := h.svc.CreateServer(req.toModel())
	if err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.server.create", created.Name, req.Kind)
	ok(c, gin.H{"server": created})
}

func (h *databaseHandler) updateServer(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbServerRequest
	if !bindJSON(c, &req) {
		return
	}
	updated, err := h.svc.UpdateServer(id, req.toModel())
	if err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.server.update", updated.Name, "")
	ok(c, updated)
}

func (h *databaseHandler) deleteServer(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	server, err := h.svc.GetServer(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if err := h.svc.DeleteServer(id); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.server.delete", server.Name, "")
	ok(c, gin.H{"ok": true})
}

func (h *databaseHandler) testServer(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	version, err := h.svc.TestConnection(c.Request.Context(), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"ok": true, "version": version})
}

// ---------- 库 ----------

func (h *databaseHandler) listDatabases(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	list, err := h.svc.ListDatabasesFor(c.Request.Context(), viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if list == nil {
		list = []service.DbDatabaseInfo{}
	}
	ok(c, list)
}

func (h *databaseHandler) createDatabase(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbCreateDatabaseRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.svc.CreateDatabaseFor(c.Request.Context(), viewerFrom(c), id, req.Name, req.Charset, req.Password)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.database.create", res.Name, req.Charset)
	ok(c, res)
}

// changeDatabasePassword 修改库专属账号密码(归属人/admin,与删库同口径;
// ALTER USER + FLUSH,成功后更新归属行 Password)。
func (h *databaseHandler) changeDatabasePassword(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbDatabasePasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	if err := h.svc.ChangeDatabasePassword(c.Request.Context(), viewerFrom(c), id, name, req.Password); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.dbpassword.change", name, "")
	ok(c, gin.H{"ok": true, "message": "密码已更新"})
}

// dropDatabase 删库:permanent=1 维持直删;缺省入回收站(dump 整库落盘后再删,dump 失败则库不动)。
func (h *databaseHandler) dropDatabase(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name := c.Param("name")
	viewer := viewerFrom(c)
	if queryFlag(c, "permanent") {
		if err := h.svc.DropDatabaseFor(c.Request.Context(), viewer, id, name); err != nil {
			respondErr(c, err)
			return
		}
		h.dbRecord(c, "db.database.drop", name, "永久删除")
		ok(c, gin.H{"ok": true})
		return
	}
	if err := h.trash.DropMysqlToTrash(c.Request.Context(), viewer, id, name); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.database.drop", name, "")
	ok(c, gin.H{"ok": true})
}

// ---------- 用户 ----------

func (h *databaseHandler) listUsers(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	users, err := h.svc.ListUsers(c.Request.Context(), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if users == nil {
		users = []service.DbUserInfo{}
	}
	ok(c, users)
}

func (h *databaseHandler) createUser(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbUserRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.CreateUser(c.Request.Context(), id, req.Username, req.Host, req.Password); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.user.create", req.Username, req.Host)
	ok(c, gin.H{"ok": true})
}

func (h *databaseHandler) updateUser(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbUserRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.UpdateUserPassword(c.Request.Context(), id, req.Username, req.Host, req.Password); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.user.update", req.Username, "重置密码")
	ok(c, gin.H{"ok": true})
}

func (h *databaseHandler) deleteUser(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	if err := h.svc.DropUser(c.Request.Context(), id, c.Query("username"), c.Query("host")); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.user.delete", c.Query("username"), c.Query("host"))
	ok(c, gin.H{"ok": true})
}

// ---------- 授权 ----------

func (h *databaseHandler) listGrants(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	grants, err := h.svc.ListGrants(c.Request.Context(), id, c.Query("username"), c.Query("host"))
	if err != nil {
		respondErr(c, err)
		return
	}
	if grants == nil {
		grants = []service.DbGrantInfo{}
	}
	ok(c, grants)
}

func (h *databaseHandler) grantPrivileges(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbGrantRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.GrantPrivileges(c.Request.Context(), id, req.Username, req.Host, req.Database, req.Privilege); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.grant", req.Username, req.Database+" "+req.Privilege)
	ok(c, gin.H{"ok": true})
}

func (h *databaseHandler) revokePrivileges(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbGrantRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.RevokeGrants(c.Request.Context(), id, req.Username, req.Host, req.Database); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.revoke", req.Username, req.Database)
	ok(c, gin.H{"ok": true})
}

// ---------- 连接信息与改密 ----------

// connInfo 连接信息(含明文密码;local 接入附 docker0/出口地址探测)。
func (h *databaseHandler) connInfo(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	info, err := h.svc.ConnInfo(c.Request.Context(), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, info)
}

// changePassword 修改服务器管理账号密码(localhost + '%' 双变体,双写面板与安装记录)。
func (h *databaseHandler) changePassword(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbPasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	server, err := h.svc.GetServer(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if err := h.svc.ChangePassword(c.Request.Context(), id, req.Password); err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.password.change", server.Name, "")
	ok(c, gin.H{"ok": true, "message": "密码已更新"})
}

// ---------- SQL 控制台 ----------

func (h *databaseHandler) query(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req dbQueryRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.svc.RunQuery(c.Request.Context(), id, req.SQL)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.dbRecord(c, "db.query", "", req.SQL)
	ok(c, res)
}
