package api

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// 注册限流:同 IP 10 分钟内最多 5 次尝试(成功失败都计),防批量刷号。
const (
	registerLimitWindow = 10 * time.Minute
	registerLimitMax    = 5
)

var registerAttempts = struct {
	sync.Mutex
	byIP map[string][]time.Time
}{byIP: map[string][]time.Time{}}

func registerRateLimited(ip string) bool {
	now := time.Now()
	registerAttempts.Lock()
	defer registerAttempts.Unlock()
	kept := registerAttempts.byIP[ip][:0]
	for _, t := range registerAttempts.byIP[ip] {
		if now.Sub(t) < registerLimitWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) >= registerLimitMax {
		registerAttempts.byIP[ip] = kept
		return true
	}
	registerAttempts.byIP[ip] = append(kept, now)
	return false
}

// authRegister 自助注册(公开):后台开关关闭时直接拒绝(后端校验,不只藏前端入口);
// 开启时走与管理员建用户完全相同的路径(用户名白名单/保留名/查重/家目录+系统用户同步),
// 注册为普通用户,成功自动登录签发会话。
func (s *Server) authRegister(c *gin.Context) {
	if !s.Panel.Settings.RegistrationAllowed() {
		failHint(c, http.StatusForbidden, "面板未开放注册", "管理员可在面板「设置 → 用户管理」开启「允许用户注册」")
		return
	}
	if registerRateLimited(c.ClientIP()) {
		failHint(c, http.StatusTooManyRequests, "注册尝试过于频繁,请稍后再试", "同 IP 10 分钟内最多 5 次注册尝试")
		return
	}
	var req registerRequest
	if !bindJSON(c, &req) {
		return
	}
	user, err := s.Panel.Users.Create(req.Username, req.Password, model.RoleUser)
	if err != nil {
		respondErr(c, err)
		return
	}
	deviceType, deviceName := service.NormalizeDevice(req.DeviceType, req.DeviceName)
	creds, err := s.Panel.Auth.IssueSession(user, deviceType, deviceName)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.Panel.Audit.Record(&service.Viewer{ID: user.ID, Username: user.Username, Role: user.Role},
		"auth.register", "user", &user.ID, user.Username, "自助注册,设备类型: "+deviceType)
	ok(c, gin.H{"token": creds.Token, "sessionId": creds.SessionID})
}

// updateRegisterSetting 管理员开关自助注册(admin-only),持久化到 settings 表。
func (s *Server) updateRegisterSetting(c *gin.Context) {
	var req updateRegisterSettingRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := s.Panel.Settings.SetAllowRegister(*req.AllowRegister); err != nil {
		respondErr(c, err)
		return
	}
	detail := "关闭用户注册"
	if *req.AllowRegister {
		detail = "开启用户注册"
	}
	s.audit(c, "settings.register", "settings", nil, "allowRegister", detail)
	ok(c, gin.H{"allowRegister": *req.AllowRegister})
}
