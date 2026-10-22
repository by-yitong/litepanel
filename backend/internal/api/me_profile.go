package api

import (
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
)

// 个人资料(头像)契约见 docs/api/me-profile.md:avatar 三态并存——
// 空串 "" = 默认首字母;预设键 a01..a12;自定义路径 /api/v1/avatars/<uid>.png(POST /me/avatar 上传所得)。

// customAvatarPathRe 合法自定义头像路径(POST /me/avatar 成功后返回并写入 users.avatar 的格式)。
var customAvatarPathRe = regexp.MustCompile(`^/api/v1/avatars/[0-9]+\.png$`)

type updateMeProfileRequest struct {
	Avatar *string `json:"avatar"` // 指针区分「未传」与「显式空串」:未传 → 400,null 同样按未传处理
}

// PUT /api/v1/me/profile(登录即可):设置/清除头像(预设键或自定义路径)。
// 语义:未传 avatar 字段 → 400「缺少 avatar」;显式传 "" = 清除,合法;
// 其他不在白名单(a01..a12)且非合法自定义路径的值 → 400。成功记审计 me.profile(user, viewer.ID)。
func (s *Server) updateMeProfile(c *gin.Context) {
	viewer := viewerFrom(c)
	var req updateMeProfileRequest
	if !bindJSON(c, &req) {
		return
	}
	if req.Avatar == nil {
		fail(c, http.StatusBadRequest, "缺少 avatar 字段")
		return
	}
	avatar := *req.Avatar
	if avatar != "" && !model.ValidAvatarKey(avatar) && !customAvatarPathRe.MatchString(avatar) {
		fail(c, http.StatusBadRequest, "未知的头像键: "+avatar)
		return
	}
	var user model.User
	if err := s.Panel.DB.First(&user, viewer.ID).Error; err != nil {
		respondErr(c, err)
		return
	}
	user.Avatar = avatar
	if err := s.Panel.DB.Save(&user).Error; err != nil {
		fail(c, http.StatusInternalServerError, "保存头像失败: "+err.Error())
		return
	}
	s.audit(c, "me.profile", "user", &viewer.ID, viewer.Username, "")
	ok(c, gin.H{"id": user.ID, "username": user.Username, "role": user.Role, "avatar": user.Avatar})
}
