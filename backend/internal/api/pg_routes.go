// PostgreSQL 管理路由(v0.8):契约见 docs/api/database-pg.md(冻结)。
// 服务器 CRUD/test、角色/授权/控制台为 admin-only;库的查看/创建/删除对所有登录用户开放(归属隔离在 service 层)。
package api

import (
	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// RegisterPgRoutes 注册 /api/v1/db/pg 路由(v0.8 多类型数据库管理)。
func RegisterPgRoutes(authed, admin *gin.RouterGroup, svc *service.PgService, trash *service.TrashService, audit *service.AuditService) {
	h := &pgHandler{svc: svc, trash: trash, audit: audit}
	s := authed.Group("/db/pg/servers")
	s.GET("", h.listServers)
	s.GET("/:id/databases", h.listDatabases)
	s.POST("/:id/databases", h.createDatabase)
	s.PUT("/:id/databases/:name/password", h.changeDatabasePassword)
	s.DELETE("/:id/databases/:name", h.dropDatabase)

	a := admin.Group("/db/pg/servers")
	a.POST("", h.createServer)
	a.PUT("/:id", h.updateServer)
	a.DELETE("/:id", h.deleteServer)
	a.POST("/:id/test", h.testServer)
	a.GET("/:id/roles", h.listRoles)
	a.POST("/:id/roles", h.createRole)
	a.PUT("/:id/roles/:username", h.updateRole)
	a.DELETE("/:id/roles/:username", h.deleteRole)
	a.POST("/:id/grants", h.grantPrivileges)
	a.DELETE("/:id/grants", h.revokePrivileges)
	a.POST("/:id/query", h.query)
	a.GET("/:id/conn-info", h.connInfo)
	a.PUT("/:id/password", h.changePassword)
}

// pgHandler PostgreSQL 模块 handler(方法不与包级函数冲突)。
type pgHandler struct {
	svc   *service.PgService
	trash *service.TrashService // 删库入回收站编排(permanent 缺省 false)
	audit *service.AuditService
}

// pgRecord 写操作成功后记录操作日志(失败仅记日志)。
func (h *pgHandler) pgRecord(c *gin.Context, action, targetName, detail string) {
	h.audit.Record(viewerFrom(c), action, "db", nil, targetName, detail)
}

// ---------- 请求 DTO ----------

// pgServerRequest 服务器新增/更新请求(PUT 时 password 空 = 保留旧密码)。
type pgServerRequest struct {
	Name          string `json:"name" binding:"required"`
	Kind          string `json:"kind" binding:"required"` // docker | remote
	Host          string `json:"host"`                    // remote 必填
	Port          int    `json:"port"`                    // remote 默认 5432
	ContainerName string `json:"containerName"`           // docker 必填
	Username      string `json:"username" binding:"required"`
	Password      string `json:"password"`
	Remark        string `json:"remark"`
}

func (r pgServerRequest) toModel() *model.DbServer {
	return &model.DbServer{
		Name:          r.Name,
		Type:          "postgres",
		Kind:          r.Kind,
		Host:          r.Host,
		Port:          r.Port,
		ContainerName: r.ContainerName,
		Username:      r.Username,
		Password:      r.Password,
		Remark:        r.Remark,
	}
}

// pgCreateDatabaseRequest 建库请求(普通用户实际库名自动加 <username>_ 前缀;
// password 空 = 服务端随机生成 16 位字母数字)。
type pgCreateDatabaseRequest struct {
	Name     string `json:"name" binding:"required"`
	Password string `json:"password"` // 每库专属角色密码,可空
}

// pgRoleRequest 建角色请求。
type pgRoleRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// pgRolePasswordRequest 改角色密码请求(角色名在路径参数)。
type pgRolePasswordRequest struct {
	Password string `json:"password" binding:"required"`
}

// pgGrantRequest 授权请求(privilege 仅 POST 使用:all/read/write)。
type pgGrantRequest struct {
	Username  string `json:"username" binding:"required"`
	Database  string `json:"database" binding:"required"`
	Privilege string `json:"privilege"`
}

// pgQueryRequest SQL 控制台请求(单条语句)。
type pgQueryRequest struct {
	SQL string `json:"sql" binding:"required"`
}

// pgPasswordRequest 修改服务器管理密码请求(空密码由 service 校验拒绝)。
type pgPasswordRequest struct {
	Password string `json:"password"`
}

// ---------- 服务器 ----------

func (h *pgHandler) listServers(c *gin.Context) {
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

func (h *pgHandler) createServer(c *gin.Context) {
	var req pgServerRequest
	if !bindJSON(c, &req) {
		return
	}
	created, err := h.svc.CreateServer(req.toModel())
	if err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.server.create", created.Name, req.Kind)
	ok(c, gin.H{"server": created})
}

func (h *pgHandler) updateServer(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgServerRequest
	if !bindJSON(c, &req) {
		return
	}
	updated, err := h.svc.UpdateServer(id, req.toModel())
	if err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.server.update", updated.Name, "")
	ok(c, updated)
}

func (h *pgHandler) deleteServer(c *gin.Context) {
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
	h.pgRecord(c, "pg.server.delete", server.Name, "")
	ok(c, gin.H{"ok": true})
}

func (h *pgHandler) testServer(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	res, err := h.svc.TestConnection(c.Request.Context(), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"ok": true, "message": res.Message, "version": res.Version})
}

// ---------- 库 ----------

func (h *pgHandler) listDatabases(c *gin.Context) {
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
		list = []service.PgDatabaseInfo{}
	}
	ok(c, list)
}

func (h *pgHandler) createDatabase(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgCreateDatabaseRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.svc.CreateDatabaseFor(c.Request.Context(), viewerFrom(c), id, req.Name, req.Password)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.database.create", res.Name, "")
	ok(c, res)
}

// changeDatabasePassword 修改库专属角色密码(归属人/admin,与删库同口径;
// ALTER ROLE,成功后更新归属行 Password)。
func (h *pgHandler) changeDatabasePassword(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgRolePasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	name := c.Param("name")
	if err := h.svc.ChangeDatabasePassword(c.Request.Context(), viewerFrom(c), id, name, req.Password); err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.dbpassword.change", name, "")
	ok(c, gin.H{"ok": true, "message": "密码已更新"})
}

// dropDatabase 删库:permanent=1 维持直删;缺省入回收站(pg_dump 整库落盘后再删,dump 失败则库不动)。
func (h *pgHandler) dropDatabase(c *gin.Context) {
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
		h.pgRecord(c, "pg.database.drop", name, "永久删除")
		ok(c, gin.H{"ok": true})
		return
	}
	if err := h.trash.DropPgToTrash(c.Request.Context(), viewer, id, name); err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.database.drop", name, "")
	ok(c, gin.H{"ok": true})
}

// ---------- 角色 ----------

func (h *pgHandler) listRoles(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	roles, err := h.svc.ListRoles(c.Request.Context(), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if roles == nil {
		roles = []service.PgRoleInfo{}
	}
	ok(c, roles)
}

func (h *pgHandler) createRole(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgRoleRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.CreateRole(c.Request.Context(), id, req.Username, req.Password); err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.role.create", req.Username, "")
	ok(c, gin.H{"ok": true})
}

func (h *pgHandler) updateRole(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgRolePasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.UpdateRolePassword(c.Request.Context(), id, c.Param("username"), req.Password); err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.role.update", c.Param("username"), "重置密码")
	ok(c, gin.H{"ok": true})
}

func (h *pgHandler) deleteRole(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	if err := h.svc.DropRole(c.Request.Context(), id, c.Param("username")); err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.role.delete", c.Param("username"), "")
	ok(c, gin.H{"ok": true})
}

// ---------- 授权 ----------

func (h *pgHandler) grantPrivileges(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgGrantRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.GrantPrivileges(c.Request.Context(), id, req.Username, req.Database, req.Privilege); err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.grant", req.Username, req.Database+" "+req.Privilege)
	ok(c, gin.H{"ok": true})
}

func (h *pgHandler) revokePrivileges(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgGrantRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.RevokeGrants(c.Request.Context(), id, req.Username, req.Database); err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.revoke", req.Username, req.Database)
	ok(c, gin.H{"ok": true})
}

// ---------- 连接信息与改密 ----------

// connInfo 连接信息(含明文密码;local 接入附 docker0/出口地址探测)。
func (h *pgHandler) connInfo(c *gin.Context) {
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

// changePassword 修改服务器管理角色密码(ALTER ROLE,双写面板与安装记录)。
func (h *pgHandler) changePassword(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgPasswordRequest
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
	h.pgRecord(c, "pg.password.change", server.Name, "")
	ok(c, gin.H{"ok": true, "message": "密码已更新"})
}

// ---------- SQL 控制台 ----------

func (h *pgHandler) query(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req pgQueryRequest
	if !bindJSON(c, &req) {
		return
	}
	res, err := h.svc.RunQuery(c.Request.Context(), id, req.SQL)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.pgRecord(c, "pg.query", "", req.SQL)
	ok(c, res)
}
