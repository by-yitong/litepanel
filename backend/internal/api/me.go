package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
)

// 按用户菜单偏好(契约见 docs/api/me-preferences.md)。

type updateNavPrefsRequest struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

// navPrefsResponse GET/PUT /me/preferences 的 data 结构(空列表恒为数组,非 null)。
type navPrefsResponse struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

// loadUserNavPrefs 按 viewer 查用户菜单偏好;NULL 时返回全默认(两个空数组)。
func (s *Server) loadUserNavPrefs(c *gin.Context) *navPrefsResponse {
	viewer := viewerFrom(c)
	resp := &navPrefsResponse{Order: []string{}, Hidden: []string{}}
	var user model.User
	if err := s.Panel.DB.First(&user, viewer.ID).Error; err == nil && user.NavPrefs != nil {
		resp.Order = user.NavPrefs.Order
		resp.Hidden = user.NavPrefs.Hidden
		if resp.Order == nil {
			resp.Order = []string{}
		}
		if resp.Hidden == nil {
			resp.Hidden = []string{}
		}
	}
	return resp
}

// GET /api/v1/me/preferences(登录即可;NavPrefs 为 NULL 时返回两个空数组)。
func (s *Server) getMePreferences(c *gin.Context) {
	ok(c, s.loadUserNavPrefs(c))
}

// PUT /api/v1/me/preferences(登录即可;缺省字段视为空数组,校验失败 400)。
func (s *Server) putMePreferences(c *gin.Context) {
	viewer := viewerFrom(c)
	var req updateNavPrefsRequest
	if !bindJSON(c, &req) {
		return
	}
	order := req.Order
	if order == nil {
		order = []string{}
	}
	hidden := req.Hidden
	if hidden == nil {
		hidden = []string{}
	}
	// 校验:任何 id 不在白名单 → 400;hidden 含固定项 → 400
	for _, id := range order {
		if !model.ValidNavMenuID(id) {
			fail(c, http.StatusBadRequest, "未知的菜单项: "+id)
			return
		}
	}
	for _, id := range hidden {
		if !model.ValidNavMenuID(id) {
			fail(c, http.StatusBadRequest, "未知的菜单项: "+id)
			return
		}
		if model.IsFixedNavMenu(id) {
			fail(c, http.StatusBadRequest, "该项固定显示,不可隐藏")
			return
		}
	}
	prefs := &model.NavPrefs{Order: order, Hidden: hidden}
	prefs.Normalize()

	var user model.User
	if err := s.Panel.DB.First(&user, viewer.ID).Error; err != nil {
		respondErr(c, err)
		return
	}
	user.NavPrefs = prefs
	if err := s.Panel.DB.Save(&user).Error; err != nil {
		fail(c, http.StatusInternalServerError, "保存菜单偏好失败: "+err.Error())
		return
	}
	s.audit(c, "me.preferences", "user", &viewer.ID, viewer.Username, "")
	ok(c, &navPrefsResponse{Order: prefs.Order, Hidden: prefs.Hidden})
}
