// Package service 资源共享(v0.7):站点/容器共享给指定用户或所有人,
// 权限分 view / manage / delete,manage、delete 隐含 view。
package service

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// ShareService 共享授权查询与维护。
type ShareService struct {
	DB *gorm.DB
}

func newShareService(db *gorm.DB) *ShareService {
	return &ShareService{DB: db}
}

// SharePerms 单资源对单个 viewer 的有效权限。
type SharePerms struct {
	View   bool
	Manage bool
	Delete bool
}

// union 权限并集(View 由调用方在命中任意授权后置 true)。
func (p SharePerms) union(other SharePerms) SharePerms {
	return SharePerms{
		View:   p.View || other.View,
		Manage: p.Manage || other.Manage,
		Delete: p.Delete || other.Delete,
	}
}

// sharePermsList 权限集 → 有序列表(恒含 view,顺序 view/manage/delete;恒非 nil)。
func sharePermsList(p SharePerms) []string {
	out := []string{model.SharePermView}
	if p.Manage {
		out = append(out, model.SharePermManage)
	}
	if p.Delete {
		out = append(out, model.SharePermDelete)
	}
	return out
}

// parseSharePerms 存储的权限串 → 集合(空串/非法片段按无处理)。
func parseSharePerms(perms string) SharePerms {
	var p SharePerms
	for _, v := range strings.Split(perms, ",") {
		switch strings.TrimSpace(v) {
		case model.SharePermView:
			p.View = true
		case model.SharePermManage:
			p.Manage = true
		case model.SharePermDelete:
			p.Delete = true
		}
	}
	return p
}

// NormalizeSharePerms 权限串规范:去重、只含合法三值、按 view/manage/delete 排序;
// 空 → 错误;含非法值 → 错误。
func NormalizeSharePerms(perms []string) ([]string, error) {
	if len(perms) == 0 {
		return nil, Errf(400, "perms 不能为空")
	}
	seen := map[string]bool{}
	for _, p := range perms {
		switch p {
		case model.SharePermView, model.SharePermManage, model.SharePermDelete:
		default:
			return nil, Errf(400, "权限值不合法: %s", p)
		}
		seen[p] = true
	}
	out := make([]string, 0, len(seen))
	for _, p := range []string{model.SharePermView, model.SharePermManage, model.SharePermDelete} {
		if seen[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

// viewerShareQuery 当前 viewer 可见授权的公共过滤(target_type='all' OR 指定用户)。
func viewerShareQuery(db *gorm.DB, viewer *Viewer) *gorm.DB {
	uid := uint(0)
	if viewer != nil {
		uid = viewer.ID
	}
	return db.Where("target_type = ? OR target_user_id = ?", model.ShareTypeAll, uid)
}

// PermFor 单资源对单个 viewer 的有效权限:
// 查询 target_type='all' OR target_user_id=viewer.ID 且资源匹配的授权,多条命中取并集;
// 命中任意授权即 View=true(manage/delete 隐含查看);未命中返回零值。
func (s *ShareService) PermFor(viewer *Viewer, rtype, key string) SharePerms {
	var grants []model.ShareGrant
	viewerShareQuery(s.DB, viewer).
		Where("resource_type = ? AND resource_key = ?", rtype, key).
		Find(&grants)
	var perms SharePerms
	for i := range grants {
		perms = perms.union(parseSharePerms(grants[i].Perms))
	}
	if len(grants) > 0 {
		perms.View = true
	}
	return perms
}

// PermIndex viewer 的全部有效授权索引:key 为 "<resourceType>:<resourceKey>",
// 同资源多条授权取并集;admin 走旁路返回空 map。
func (s *ShareService) PermIndex(viewer *Viewer) map[string]SharePerms {
	index := map[string]SharePerms{}
	if viewer == nil || viewer.IsAdmin {
		return index
	}
	var grants []model.ShareGrant
	viewerShareQuery(s.DB, viewer).Find(&grants)
	for i := range grants {
		key := grants[i].ResourceType + ":" + grants[i].ResourceKey
		index[key] = index[key].union(parseSharePerms(grants[i].Perms))
	}
	for key, perms := range index {
		perms.View = true
		index[key] = perms
	}
	return index
}

// ListGrants 某资源的全部授权(管理视角,ORDER BY id ASC),填充 TargetUsername 与 OwnerUsername。
func (s *ShareService) ListGrants(rtype, key string) ([]model.ShareGrant, error) {
	var grants []model.ShareGrant
	if err := s.DB.Where("resource_type = ? AND resource_key = ?", rtype, key).
		Order("id ASC").Find(&grants).Error; err != nil {
		return nil, Errf(500, "查询共享授权失败: %v", err)
	}
	ids := make([]uint, 0, len(grants)*2)
	for i := range grants {
		if grants[i].TargetType == model.ShareTypeUser {
			ids = append(ids, grants[i].TargetUserID)
		}
		ids = append(ids, grants[i].OwnerUserID)
	}
	names := usernamesByIDs(s.DB, ids)
	for i := range grants {
		grants[i].OwnerUsername = names[grants[i].OwnerUserID]
		if grants[i].TargetType == model.ShareTypeUser {
			grants[i].TargetUsername = names[grants[i].TargetUserID]
		}
	}
	if grants == nil {
		grants = []model.ShareGrant{}
	}
	return grants, nil
}

// FindGrant 按唯一键(target/user/all + 资源)查授权;不存在返回 (nil, nil)。
func (s *ShareService) FindGrant(targetType string, targetUserID uint, rtype, key string) (*model.ShareGrant, error) {
	var grant model.ShareGrant
	err := s.DB.Where("target_type = ? AND target_user_id = ? AND resource_type = ? AND resource_key = ?",
		targetType, targetUserID, rtype, key).First(&grant).Error
	if err == nil {
		return &grant, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return nil, Errf(500, "查询共享授权失败: %v", err)
}

// Upsert 按 (target_type,target_user_id,resource_type,resource_key) 查重:
// 存在则更新 Perms 并回填 ID,否则 Create。
func (s *ShareService) Upsert(grant *model.ShareGrant) error {
	existing, err := s.FindGrant(grant.TargetType, grant.TargetUserID, grant.ResourceType, grant.ResourceKey)
	if err != nil {
		return err
	}
	if existing != nil {
		existing.Perms = grant.Perms
		if err := s.DB.Save(existing).Error; err != nil {
			return Errf(500, "保存共享授权失败: %v", err)
		}
		grant.ID = existing.ID
		return nil
	}
	if err := s.DB.Create(grant).Error; err != nil {
		return Errf(500, "创建共享授权失败: %v", err)
	}
	return nil
}

// SharedMountPrefix 被共享站点在文件管理器中的挂载前缀
// (v0.7 唯一实现,文件管理器挂载与 /shares/mine 共用):/@shared/<ownerUsername>/<站点根目录名>。
func SharedMountPrefix(ownerUsername, siteRoot string) string {
	return "/@shared/" + ownerUsername + "/" + filepath.Base(siteRoot)
}

// OwnerNames 批量查询用户名(API 层 /shares/mine 填充 ownerUsername 用)。
func (s *ShareService) OwnerNames(ids []uint) map[uint]string {
	return usernamesByIDs(s.DB, ids)
}

// siteShareKey 站点资源的授权 key(站点 ID 十进制)。
func siteShareKey(siteID uint) string {
	return strconv.FormatUint(uint64(siteID), 10)
}
