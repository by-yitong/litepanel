package service

import (
	"log"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// AuditService 操作日志:写操作成功后落库 + 分页查询。
type AuditService struct {
	db *gorm.DB
}

func newAuditService(db *gorm.DB) *AuditService {
	return &AuditService{db: db}
}

// Record 同步落一条操作日志(失败仅记日志,不影响业务响应);detail 截断到 255 字符。
func (s *AuditService) Record(viewer *Viewer, action, targetType string, targetID *uint, targetName, detail string) {
	if len([]rune(detail)) > 255 {
		detail = string([]rune(detail)[:255])
	}
	if len([]rune(targetName)) > 255 {
		targetName = string([]rune(targetName)[:255])
	}
	entry := &model.AuditLog{
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		TargetName: targetName,
		Detail:     detail,
	}
	if viewer != nil {
		entry.UserID = viewer.ID
		entry.Username = viewer.Username
		entry.Source = viewer.Source
		if entry.Source == "" {
			entry.Source = model.SourceWeb
		}
		entry.TokenName = viewer.TokenName
	}
	if err := s.db.Create(entry).Error; err != nil {
		log.Printf("[litepanel] 写入操作日志失败 action=%s: %v", action, err)
	}
}

// List 分页查询操作日志(id 倒序)。非 admin 强制只看自己的记录(传 userId 过滤也只作用于
// 自己的记录,即与他人 id 无交集时返回空);admin 返回全部,可按 userID/action 过滤。
func (s *AuditService) List(viewer *Viewer, page, pageSize int, userID uint, action string) ([]model.AuditLog, int64, error) {
	query := s.db.Model(&model.AuditLog{})
	if viewer == nil || !viewer.IsAdmin {
		uid := uint(0)
		if viewer != nil {
			uid = viewer.ID
		}
		if userID > 0 && userID != uid {
			return []model.AuditLog{}, 0, nil
		}
		query = query.Where("user_id = ?", uid)
	} else if userID > 0 {
		query = query.Where("user_id = ?", userID)
	}
	if action != "" {
		query = query.Where("action = ?", action)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, Errf(500, "查询操作日志失败: %v", err)
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var items []model.AuditLog
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, Errf(500, "查询操作日志失败: %v", err)
	}
	return items, total, nil
}
