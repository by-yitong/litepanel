package service

import (
	"gorm.io/gorm"

	"litepanel/internal/model"
)

// Viewer 当前请求用户视图(认证中间件注入;admin 旁路归属过滤)。
// viewerID viewer 为 nil 时返回 0(系统归属)。
func viewerID(v *Viewer) uint {
	if v == nil {
		return 0
	}
	return v.ID
}

type Viewer struct {
	ID        uint
	Username  string
	Role      string
	IsAdmin   bool
	SessionID string // v0.13 当前设备会话 id(吊销当前会话/会话列表 current 标记用)

	// API Token 认证扩展(JWT 登录时 Source=web,其余为空):
	Source          string // web|api|cli|mcp(见 model.Source*)
	TokenID         uint   // API Token 记录 id(web 为 0)
	TokenName       string // API Token 名称快照(审计用)
	TokenScope      string // read|write(web 为空,不受只读门控)
	RequireApproval bool   // token 写请求需人工审批
}

// Scope 归属过滤查询帮助:admin 原样返回,普通用户附加 user_id = viewer.ID。
// viewer 为 nil 时按 user_id = 0 处理(安全默认:不命中任何归属行)。
func Scope(db *gorm.DB, viewer *Viewer) *gorm.DB {
	if viewer != nil && viewer.IsAdmin {
		return db
	}
	uid := uint(0)
	if viewer != nil {
		uid = viewer.ID
	}
	return db.Where("user_id = ?", uid)
}

// canAccess 归属判定:admin 无限制;普通用户仅本人资源(user_id=0 的历史行不算任何人)。
func canAccess(viewer *Viewer, userID uint) bool {
	return viewer != nil && (viewer.IsAdmin || (userID != 0 && viewer.ID == userID))
}

// usernamesByIDs 批量查询用户名(列表 ownerUsername 填充用,避免 N+1)。
func usernamesByIDs(db *gorm.DB, ids []uint) map[uint]string {
	names := make(map[uint]string, len(ids))
	if len(ids) == 0 {
		return names
	}
	var users []model.User
	if err := db.Where("id IN ?", ids).Find(&users).Error; err != nil {
		return names
	}
	for i := range users {
		names[users[i].ID] = users[i].Username
	}
	return names
}
