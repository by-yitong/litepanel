// Redis 管理路由(v0.8):契约见 docs/api/database-redis.md(冻结)。
// 实例 CRUD/test、INFO 概览、Key 浏览均为 admin-only。
package api

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// RegisterRedisRoutes 注册 /api/v1/db/redis 路由(v0.8 多类型数据库管理),全部 admin-only。
func RegisterRedisRoutes(authed, admin *gin.RouterGroup, svc *service.RedisService, audit *service.AuditService) {
	_ = authed // 契约:Redis 全部端点 admin-only,不开放给普通登录用户
	h := &redisHandler{svc: svc, audit: audit}
	a := admin.Group("/db/redis/servers")
	a.GET("", h.listServers)
	a.POST("", h.createServer)
	a.PUT("/:id", h.updateServer)
	a.DELETE("/:id", h.deleteServer)
	a.POST("/:id/test", h.testServer)
	a.GET("/:id/stats", h.stats)
	a.GET("/:id/keys", h.listKeys)
	a.POST("/:id/keys", h.createKey)
	a.GET("/:id/key", h.getKey)
	a.PUT("/:id/key", h.setKeyTTL)
	a.PUT("/:id/key/value", h.setKeyValue)
	a.DELETE("/:id/key", h.deleteKey)
	a.GET("/:id/conn-info", h.connInfo)
	a.PUT("/:id/password", h.changePassword)
}

// redisHandler Redis 模块 handler(方法不与包级函数冲突)。
type redisHandler struct {
	svc   *service.RedisService
	audit *service.AuditService
}

// redisRecord 写操作成功后记录操作日志(v0.5;失败仅记日志)。
func (h *redisHandler) redisRecord(c *gin.Context, action, targetName, detail string) {
	h.audit.Record(viewerFrom(c), action, "db", nil, targetName, detail)
}

// redisServerName 取服务器名(用于 key 操作审计 detail;取不到时退回 id)。
func (h *redisHandler) redisServerName(id uint) string {
	if srv, err := h.svc.GetServer(id); err == nil {
		return srv.Name
	}
	return "server#" + strconv.FormatUint(uint64(id), 10)
}

// ---------- 请求 DTO ----------

// redisServerRequest 服务器新增/更新请求(Redis 无 username;password 可为空)。
// PUT 时:password 空 + clearPassword=false = 保留旧密码;clearPassword=true = 置空密码。
type redisServerRequest struct {
	Name          string `json:"name" binding:"required"`
	Kind          string `json:"kind" binding:"required"` // docker | remote
	Host          string `json:"host"`                    // remote 必填
	Port          int    `json:"port"`                    // remote 缺省 6379
	ContainerName string `json:"containerName"`           // docker 必填
	Password      string `json:"password"`                // 可为空(无 auth 实例)
	ClearPassword bool   `json:"clearPassword"`           // 仅 PUT 使用:true=置空密码
	Remark        string `json:"remark"`
}

func (r redisServerRequest) toModel() *model.DbServer {
	return &model.DbServer{
		Name:          r.Name,
		Kind:          r.Kind,
		Host:          r.Host,
		Port:          r.Port,
		ContainerName: r.ContainerName,
		Password:      r.Password,
		Remark:        r.Remark,
	}
}

// redisKeyTTLRequest 改 TTL 请求(ttlSeconds>0=EXPIRE 秒数;<0=PERSIST 永久)。
type redisKeyTTLRequest struct {
	Name       string `json:"name" binding:"required"`
	TTLSeconds int64  `json:"ttlSeconds"`
}

// redisKeyValueRequest 在线改值请求(仅 string 类型)。
type redisKeyValueRequest struct {
	Name  string `json:"name" binding:"required"`
	Value string `json:"value" binding:"required"`
}

// redisPasswordRequest 修改实例密码请求(空串=取消密码,合法)。
type redisPasswordRequest struct {
	Password string `json:"password"`
}

// ---------- 服务器 ----------

func (h *redisHandler) listServers(c *gin.Context) {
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

func (h *redisHandler) createServer(c *gin.Context) {
	var req redisServerRequest
	if !bindJSON(c, &req) {
		return
	}
	created, err := h.svc.CreateServer(req.toModel())
	if err != nil {
		respondErr(c, err)
		return
	}
	h.redisRecord(c, "redis.server.create", created.Name, req.Kind)
	ok(c, created)
}

func (h *redisHandler) updateServer(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req redisServerRequest
	if !bindJSON(c, &req) {
		return
	}
	updated, err := h.svc.UpdateServer(id, req.toModel(), req.ClearPassword)
	if err != nil {
		respondErr(c, err)
		return
	}
	detail := ""
	if req.ClearPassword {
		detail = "清空密码"
	}
	h.redisRecord(c, "redis.server.update", updated.Name, detail)
	ok(c, updated)
}

func (h *redisHandler) deleteServer(c *gin.Context) {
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
	h.redisRecord(c, "redis.server.delete", server.Name, "")
	ok(c, gin.H{"ok": true})
}

func (h *redisHandler) testServer(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	msg, err := h.svc.TestConnection(c.Request.Context(), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"message": msg})
}

// ---------- 概览与 Key 浏览 ----------

func (h *redisHandler) stats(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	stats, err := h.svc.Stats(c.Request.Context(), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, stats)
}

func (h *redisHandler) listKeys(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	count := service.RedisScanCountDefault
	if raw := c.Query("count"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			fail(c, 400, "count 必须为整数")
			return
		}
		count = n
	}
	res, err := h.svc.ListKeys(c.Request.Context(), id, c.Query("cursor"), c.Query("match"), count)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, res)
}

// createKey 新增 key(v0.8.2;载荷直接复用 service.RedisCreateKeyRequest)。
func (h *redisHandler) createKey(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req service.RedisCreateKeyRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.CreateKey(c.Request.Context(), id, &req); err != nil {
		respondErr(c, err)
		return
	}
	h.redisRecord(c, "redis.key.create", req.Key, h.redisServerName(id)+" type="+req.Type)
	ok(c, gin.H{"ok": true, "message": "key 已创建"})
}

func (h *redisHandler) getKey(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	detail, err := h.svc.GetKey(c.Request.Context(), id, c.Query("name"))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, detail)
}

func (h *redisHandler) setKeyTTL(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req redisKeyTTLRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.SetKeyTTL(c.Request.Context(), id, req.Name, req.TTLSeconds); err != nil {
		respondErr(c, err)
		return
	}
	h.redisRecord(c, "redis.key.ttl.update", req.Name,
		h.redisServerName(id)+" ttl="+strconv.FormatInt(req.TTLSeconds, 10)+"s")
	ok(c, gin.H{"ok": true})
}

func (h *redisHandler) setKeyValue(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req redisKeyValueRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := h.svc.SetKeyValue(c.Request.Context(), id, req.Name, req.Value); err != nil {
		respondErr(c, err)
		return
	}
	// 审计不记录 value 内容(可能含敏感数据)
	h.redisRecord(c, "redis.key.value.update", req.Name, h.redisServerName(id))
	ok(c, gin.H{"ok": true})
}

func (h *redisHandler) deleteKey(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	name := c.Query("name")
	if err := h.svc.DeleteKey(c.Request.Context(), id, name); err != nil {
		respondErr(c, err)
		return
	}
	h.redisRecord(c, "redis.key.del", name, h.redisServerName(id))
	ok(c, gin.H{"ok": true})
}

// ---------- 连接信息与改密 ----------

// connInfo 连接信息(含明文密码;local 接入附 docker0/出口地址探测)。
func (h *redisHandler) connInfo(c *gin.Context) {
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

// changePassword 修改实例密码(CONFIG SET requirepass + CONFIG REWRITE;空串=取消密码)。
func (h *redisHandler) changePassword(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req redisPasswordRequest
	if !bindJSON(c, &req) {
		return
	}
	server, err := h.svc.GetServer(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	message, err := h.svc.ChangePassword(c.Request.Context(), id, req.Password)
	if err != nil {
		respondErr(c, err)
		return
	}
	h.redisRecord(c, "redis.password.change", server.Name, "")
	ok(c, gin.H{"ok": true, "message": message})
}
