// Users 用户管理 API(v0.5,admin-only;路由挂 admin 组);
// v0.7 增 GET /users/options(全部登录用户,共享目标选择用)。
package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// userOptionItem 共享目标候选用户(GET /users/options 响应元素)。
type userOptionItem struct {
	Username string `json:"username"`
	Role     string `json:"role"`
}

// userOptions 启用状态的用户选项(id 升序;v0.7 全部登录用户可用)。
func (s *Server) userOptions(c *gin.Context) {
	var users []model.User
	if err := s.Panel.DB.Where("status = ?", model.UserStatusEnabled).Order("id ASC").Find(&users).Error; err != nil {
		fail(c, http.StatusInternalServerError, "查询用户失败: "+err.Error())
		return
	}
	items := make([]userOptionItem, 0, len(users))
	for i := range users {
		items = append(items, userOptionItem{Username: users[i].Username, Role: users[i].Role})
	}
	ok(c, gin.H{"users": items})
}

func (s *Server) listUsers(c *gin.Context) {
	items, err := s.Panel.Users.List()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, items)
}

func (s *Server) createUser(c *gin.Context) {
	var req createUserRequest
	if !bindJSON(c, &req) {
		return
	}
	user, err := s.Panel.Users.Create(req.Username, req.Password, req.Role)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "user.create", "user", &user.ID, user.Username, "角色: "+user.Role)
	ok(c, user)
}

func (s *Server) updateUser(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req updateUserRequest
	if !bindJSON(c, &req) {
		return
	}
	updated, err := s.Panel.Users.Update(viewerFrom(c), id, service.UserUpdate{
		Password: req.Password,
		Status:   req.Status,
		Role:     req.Role,
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "user.update", "user", &id, updated.Username, userUpdateDetail(req))
	ok(c, updated)
}

// userUpdateDetail 审计摘要:列出实际变更项。
func userUpdateDetail(req updateUserRequest) string {
	var changes []string
	if req.Password != nil {
		changes = append(changes, "重置密码")
	}
	if req.Status != nil {
		changes = append(changes, "状态: "+*req.Status)
	}
	if req.Role != nil {
		changes = append(changes, "角色: "+*req.Role)
	}
	return strings.Join(changes, ", ")
}

func (s *Server) deleteUser(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	user, err := s.Panel.Users.Get(id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if err := s.Panel.Users.Delete(viewerFrom(c), id); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "user.delete", "user", &id, user.Username, "")
	ok(c, gin.H{"ok": true})
}
