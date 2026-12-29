package service

import (
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"litepanel/internal/model"
)

// UserSummary 用户列表条目(含名下资源计数,契约字段)。
type UserSummary struct {
	ID        uint      `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	Status    string    `json:"status"`
	AppCount  int64     `json:"appCount"`
	SiteCount int64     `json:"siteCount"`
	CreatedAt time.Time `json:"createdAt"`
}

// UserUpdate 更新用户的可选字段(nil 表示不修改)。
type UserUpdate struct {
	Password *string
	Status   *string
	Role     *string
}

// UserService 用户管理(admin-only):列表、创建、重置密码/启停/改角色、删除。
// v0.13:重置密码/禁用自动吊销该用户全部会话,删除用户连带删除其会话行。
type UserService struct {
	db       *gorm.DB
	sessions *SessionService
	homeBase string // 家目录基址(/home),建/删用户同步系统用户与家目录
}

func newUserService(db *gorm.DB, sessions *SessionService) *UserService {
	return &UserService{db: db, sessions: sessions}
}

// List 用户列表(id 升序),附名下应用/站点计数(group by 批量统计)。
func (s *UserService) List() ([]UserSummary, error) {
	var users []model.User
	if err := s.db.Order("id ASC").Find(&users).Error; err != nil {
		return nil, Errf(500, "查询用户失败: %v", err)
	}
	counts := func(m any) map[uint]int64 {
		var rows []struct {
			UserID uint
			Cnt    int64
		}
		s.db.Model(m).Select("user_id, COUNT(*) AS cnt").Group("user_id").Scan(&rows)
		out := make(map[uint]int64, len(rows))
		for _, r := range rows {
			out[r.UserID] = r.Cnt
		}
		return out
	}
	appCounts := counts(&model.App{})
	siteCounts := counts(&model.Site{})
	items := make([]UserSummary, 0, len(users))
	for i := range users {
		u := &users[i]
		items = append(items, UserSummary{
			ID:        u.ID,
			Username:  u.Username,
			Role:      u.Role,
			Status:    u.Status,
			AppCount:  appCounts[u.ID],
			SiteCount: siteCounts[u.ID],
			CreatedAt: u.CreatedAt,
		})
	}
	return items, nil
}

// Get 查询用户,不存在返回 404。
func (s *UserService) Get(id uint) (*model.User, error) {
	var user model.User
	if err := s.db.First(&user, id).Error; err != nil {
		return nil, Errf(404, "用户不存在")
	}
	return &user, nil
}

// Create 创建用户(校验同 setup);role 缺省 user。
func (s *UserService) Create(username, password, role string) (*model.User, error) {
	if role == "" {
		role = model.RoleUser
	}
	if role != model.RoleAdmin && role != model.RoleUser {
		return nil, Errf(400, "不支持的角色: %s", role)
	}
	if err := validateCredentials(username, password); err != nil {
		return nil, err
	}
	var count int64
	s.db.Model(&model.User{}).Where("username = ?", username).Count(&count)
	if count > 0 {
		return nil, Errf(400, "用户名已存在: %s", username)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, Errf(500, "密码加密失败: %v", err)
	}
	user := &model.User{Username: username, Password: string(hash), Role: role, Status: model.UserStatusEnabled}
	if err := s.db.Create(user).Error; err != nil {
		return nil, Errf(500, "创建用户失败: %v", err)
	}
	if err := ProvisionUser(user, s.homeBase); err != nil {
		_ = RemoveSystemUser(user)
		_ = DeleteUserHomeData(user, s.homeBase)
		s.db.Delete(user) // 系统用户/家目录建失败回滚,不留半成品用户
		return nil, Errf(500, "创建系统用户/家目录失败: %v", err)
	}
	return user, nil
}

// Update 重置密码/启停/改角色,带自保护与最后管理员保护。
func (s *UserService) Update(viewer *Viewer, id uint, req UserUpdate) (*model.User, error) {
	user, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if req.Password != nil && len(*req.Password) < 8 {
		return nil, Errf(400, "密码长度至少 8 位")
	}
	if req.Status != nil && *req.Status != model.UserStatusEnabled && *req.Status != model.UserStatusDisabled {
		return nil, Errf(400, "不支持的状态: %s", *req.Status)
	}
	if req.Role != nil && *req.Role != model.RoleAdmin && *req.Role != model.RoleUser {
		return nil, Errf(400, "不支持的角色: %s", *req.Role)
	}

	losePrivilege := (req.Status != nil && *req.Status == model.UserStatusDisabled) ||
		(req.Role != nil && *req.Role == model.RoleUser)
	if losePrivilege {
		// 不能禁用/降级自己
		if viewer != nil && viewer.ID == user.ID {
			return nil, Errf(400, "不能禁用或降级当前登录的管理员")
		}
		// 目标当前是启用的 admin 且此次变更会使其失去 admin 能力时,系统至少保留一个启用的管理员
		if user.Role == model.RoleAdmin && user.Status == model.UserStatusEnabled {
			var others int64
			s.db.Model(&model.User{}).
				Where("role = ? AND status = ? AND id != ?", model.RoleAdmin, model.UserStatusEnabled, user.ID).
				Count(&others)
			if others == 0 {
				return nil, Errf(400, "系统至少需要保留一个启用的管理员")
			}
		}
	}

	if req.Password != nil {
		hash, err := bcrypt.GenerateFromPassword([]byte(*req.Password), bcrypt.DefaultCost)
		if err != nil {
			return nil, Errf(500, "密码加密失败: %v", err)
		}
		user.Password = string(hash)
	}
	if req.Status != nil {
		user.Status = *req.Status
	}
	if req.Role != nil {
		user.Role = *req.Role
	}
	if err := s.db.Save(user).Error; err != nil {
		return nil, Errf(500, "保存用户失败: %v", err)
	}
	// v0.13 自动吊销:重置密码或禁用 → 该用户全部会话立即失效
	if req.Password != nil || (req.Status != nil && *req.Status == model.UserStatusDisabled) {
		s.sessions.RevokeAllForUser(user.ID)
	}
	return user, nil
}

// Delete 删除用户;名下有应用或站点时拒绝;不能删除自己;任务记录保留(历史)。
// 同步删除真实系统用户与家目录 /home/<username>。
func (s *UserService) Delete(viewer *Viewer, id uint) error {
	user, err := s.Get(id)
	if err != nil {
		return err
	}
	if viewer != nil && viewer.ID == user.ID {
		return Errf(400, "不能删除当前登录用户")
	}
	var appCount, siteCount int64
	s.db.Model(&model.App{}).Where("user_id = ?", user.ID).Count(&appCount)
	s.db.Model(&model.Site{}).Where("user_id = ?", user.ID).Count(&siteCount)
	if appCount > 0 || siteCount > 0 {
		return Errf(400, "该用户名下仍有 %d 个应用、%d 个站点,请先清理后再删除", appCount, siteCount)
	}
	// 同步清理真实系统用户与家目录(名下应用/站点已在上方拦截,此处只剩家目录本身)
	if err := RemoveSystemUser(user); err != nil {
		return Errf(500, "删除系统用户失败: %v", err)
	}
	if err := DeleteUserHomeData(user, s.homeBase); err != nil {
		return Errf(500, "删除用户家目录失败: %v", err)
	}
	if err := s.db.Delete(user).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return Errf(500, "删除用户失败: %v", err)
		}
	}
	s.sessions.DeleteAllForUser(user.ID) // v0.13 连带删除该用户全部会话行
	return nil
}
