// Auth 认证 API:v0.13 会话化认证(设备会话签发/查看/吊销)+ 扫码协议(App 接入 / 扫码登录)。
// 契约:docs/api/auth.md。
package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

func (s *Server) authStatus(c *gin.Context) {
	ok(c, gin.H{"initialized": s.Panel.Auth.Initialized(), "allowRegister": s.Panel.Settings.RegistrationAllowed()})
}

func (s *Server) authSetup(c *gin.Context) {
	var req setupRequest
	if !bindJSON(c, &req) {
		return
	}
	creds, err := s.Panel.Auth.Setup(req.Username, req.Password)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"token": creds.Token, "sessionId": creds.SessionID})
}

func (s *Server) authLogin(c *gin.Context) {
	var req loginRequest
	if !bindJSON(c, &req) {
		return
	}
	creds, user, err := s.Panel.Auth.Login(req.Username, req.Password, req.DeviceType, req.DeviceName)
	if err != nil {
		respondErr(c, err)
		return
	}
	// 审计 auth.login(失败不阻断);登录前无 viewer,按登录结果构造
	deviceType, deviceName := service.NormalizeDevice(req.DeviceType, req.DeviceName)
	s.Panel.Audit.Record(&service.Viewer{ID: user.ID, Username: user.Username, Role: user.Role, IsAdmin: user.Role == model.RoleAdmin},
		"auth.login", "session", nil, deviceName, "设备类型: "+deviceType)
	ok(c, gin.H{"token": creds.Token, "sessionId": creds.SessionID})
}

// authMe 当前用户信息(v0.5:{id, username, role};菜单偏好扩展:navPrefs,无偏好时为 null;
// v0.14 头像扩展:avatar,未设置/查库失败时为空串 "",已设置为预设键 a01..a12;
// 外观扩展:appearance,未设置时为 null(前端据此保留本地缓存/旧主题键做迁移),已设置时为规范化对象)。
func (s *Server) authMe(c *gin.Context) {
	viewer := viewerFrom(c)
	var user model.User
	var navPrefs *model.NavPrefs
	var appearance *model.AppearancePrefs
	avatar := ""
	if err := s.Panel.DB.First(&user, viewer.ID).Error; err == nil {
		navPrefs = user.NavPrefs
		avatar = user.Avatar
		if user.Appearance != nil {
			appearance = user.Appearance.Normalize()
		}
	}
	ok(c, gin.H{"id": viewer.ID, "username": viewer.Username, "role": viewer.Role, "navPrefs": navPrefs, "avatar": avatar, "appearance": appearance})
}

// authLogout 退出登录:吊销当前会话(契约 2)。
func (s *Server) authLogout(c *gin.Context) {
	viewer := viewerFrom(c)
	s.Panel.Sessions.Revoke(viewer.SessionID, viewer.ID)
	s.audit(c, "auth.logout", "session", nil, viewer.SessionID, "退出登录")
	ok(c, gin.H{"ok": true})
}

// listMySessions 本人未吊销会话,lastSeenAt 降序,current 标记调用方自身会话(契约 3)。
func (s *Server) listMySessions(c *gin.Context) {
	viewer := viewerFrom(c)
	ok(c, s.Panel.Sessions.ListByUser(viewer.ID, viewer.SessionID))
}

// revokeMySession 吊销本人会话(吊销当前会话也合法);非本人/不存在 → 404(契约 4)。
func (s *Server) revokeMySession(c *gin.Context) {
	viewer := viewerFrom(c)
	id := c.Param("id")
	if !s.Panel.Sessions.Revoke(id, viewer.ID) {
		fail(c, http.StatusNotFound, "会话不存在")
		return
	}
	s.audit(c, "auth.device.revoke", "session", nil, id, "移除登录设备")
	ok(c, gin.H{"ok": true})
}

// adminListSessions 全部未吊销会话(admin,条目额外带 username;?userId= 过滤,契约 5)。
func (s *Server) adminListSessions(c *gin.Context) {
	viewer := viewerFrom(c)
	var userID uint
	if raw := c.Query("userId"); raw != "" {
		v, err := strconvParseUint(raw)
		if err != nil {
			fail(c, http.StatusBadRequest, "非法的 userId")
			return
		}
		userID = v
	}
	ok(c, s.Panel.Sessions.ListAll(userID, viewer.SessionID))
}

// adminRevokeSession 管理员吊销任意会话(契约 6);不存在/已吊销 → 404。
func (s *Server) adminRevokeSession(c *gin.Context) {
	id := c.Param("id")
	if !s.Panel.Sessions.Revoke(id, 0) {
		fail(c, http.StatusNotFound, "会话不存在")
		return
	}
	s.audit(c, "auth.device.revoke", "session", nil, id, "管理员吊销会话")
	ok(c, gin.H{"ok": true})
}

// authAppTicket 为当前用户签发 App 扫码绑定 ticket(32 hex、一次性、TTL 300s,契约 7)。
func (s *Server) authAppTicket(c *gin.Context) {
	viewer := viewerFrom(c)
	ticket, expiresAt, err := s.Panel.Sessions.NewAppTicket(viewer.ID)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"ticket": ticket, "expiresAt": expiresAt})
}

// authAppBind App 扫码绑定第一段(公开,契约 8 第二步):校验并消费 ticket,创建 pending 绑定请求;
// 会话不在此签发,待网页端(ticket 签发人)批准后才发令牌。
func (s *Server) authAppBind(c *gin.Context) {
	var req appBindRequest
	if !bindJSON(c, &req) {
		return
	}
	_, deviceName := service.NormalizeDevice(service.DeviceTypeApp, req.DeviceName)
	bindID, userID, expiresAt, err := s.Panel.Sessions.CreateAppBind(req.Ticket, deviceName)
	if err != nil {
		respondErr(c, err)
		return
	}
	var user model.User
	if err := s.Panel.DB.First(&user, userID).Error; err != nil || user.Status != model.UserStatusEnabled {
		// ticket 已消费,禁用/已删除用户不可再凭它进入待批流程
		fail(c, http.StatusBadRequest, "二维码已失效,请重新生成")
		return
	}
	ok(c, gin.H{"bindId": bindID, "status": service.BindStatusPending, "expiresAt": expiresAt})
}

// appBindStatus App 轮询绑定结果(公开,建议 2s 一次,契约 8 第五步):
// approved 附接入载荷且立即消费(此后一律 expired);未知 bindId/已消费 → expired(不泄露存在性)。
func (s *Server) appBindStatus(c *gin.Context) {
	status, res := s.Panel.Sessions.AppBindStatus(c.Param("bindId"))
	if status != service.BindStatusApproved || res == nil {
		ok(c, gin.H{"status": status})
		return
	}
	ok(c, gin.H{
		"status":    status,
		"token":     res.Token,
		"username":  res.Username,
		"role":      res.Role,
		"sessionId": res.SessionID,
	})
}

// appBindPending 网页端查询某 ticket 的待批绑定请求(需认证,契约 8 第三步):
// 仅返回本人 ticket 的 pending 请求;ticket 无效/非本人 → 空列表(不泄露存在性)。
func (s *Server) appBindPending(c *gin.Context) {
	viewer := viewerFrom(c)
	ok(c, gin.H{"requests": s.Panel.Sessions.PendingAppBinds(c.Query("ticket"), viewer.ID)})
}

// appBindDecision 网页端批准/拒绝绑定请求(需认证,契约 8 第四步):
// 请求不存在/非 pending/非本人 ticket → 404(不泄露存在性);approve 建会话置 approved 载荷,
// deny 置 denied;批准的设备以 auth_sessions 行(deviceType=app)记入已授权设备列表。
func (s *Server) appBindDecision(c *gin.Context) {
	viewer := viewerFrom(c)
	var req appBindDecisionRequest
	if !bindJSON(c, &req) {
		return
	}
	var user model.User
	if err := s.Panel.DB.First(&user, viewer.ID).Error; err != nil {
		fail(c, http.StatusUnauthorized, "认证失败或已过期")
		return
	}
	deviceName, decided, err := s.Panel.Sessions.DecideAppBind(c.Param("bindId"), &user, *req.Approve, func(dn string) (*service.SessionCredentials, error) {
		return s.Panel.Auth.IssueSession(&user, service.DeviceTypeApp, dn)
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	if !decided {
		fail(c, http.StatusNotFound, "绑定请求不存在")
		return
	}
	if *req.Approve {
		s.audit(c, "auth.app.bind", "session", nil, deviceName, "App 扫码绑定面板,设备: "+deviceName)
	} else {
		s.audit(c, "auth.app.deny", "session", nil, deviceName, "拒绝 App 扫码绑定,设备: "+deviceName)
	}
	ok(c, gin.H{"ok": true})
}

// qrLoginCreate 网页端发起扫码登录(公开,TTL 180s,记住 deviceName,契约 9)。
func (s *Server) qrLoginCreate(c *gin.Context) {
	var req qrLoginCreateRequest
	if !bindJSON(c, &req) {
		return
	}
	_, deviceName := service.NormalizeDevice(service.DeviceTypeWeb, req.DeviceName)
	qrID, expiresAt, err := s.Panel.Sessions.NewQRLogin(deviceName)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"qrId": qrID, "expiresAt": expiresAt})
}

// qrLoginStatus 网页端轮询扫码状态(公开;confirmed 附登录载荷且立即消费,契约 10)。
func (s *Server) qrLoginStatus(c *gin.Context) {
	status, res := s.Panel.Sessions.QRStatus(c.Param("qrId"))
	if status != service.QRStatusConfirmed || res == nil {
		ok(c, gin.H{"status": status})
		return
	}
	ok(c, gin.H{
		"status":    status,
		"token":     res.Token,
		"username":  res.Username,
		"role":      res.Role,
		"sessionId": res.SessionID,
	})
}

// qrLoginConfirm App 扫码确认网页端登录(需认证):waiting → confirmed 并为扫码用户建 web 会话(契约 11)。
func (s *Server) qrLoginConfirm(c *gin.Context) {
	viewer := viewerFrom(c)
	var user model.User
	if err := s.Panel.DB.First(&user, viewer.ID).Error; err != nil {
		fail(c, http.StatusUnauthorized, "认证失败或已过期")
		return
	}
	deviceName, _, okFlag, err := s.Panel.Sessions.ConfirmQRLogin(c.Param("qrId"), &user, func(dn string) (*service.SessionCredentials, error) {
		return s.Panel.Auth.IssueSession(&user, service.DeviceTypeWeb, dn)
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	if !okFlag {
		fail(c, http.StatusBadRequest, "二维码已失效,请重新扫码")
		return
	}
	s.audit(c, "auth.qr.confirm", "session", nil, deviceName, "扫码确认网页端登录")
	ok(c, gin.H{"ok": true, "deviceName": deviceName})
}
