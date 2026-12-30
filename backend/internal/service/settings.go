package service

import (
	"errors"
	"path/filepath"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// SettingAllowRegister 允许用户自助注册开关的 settings 键(默认关闭,管理员开启后才可注册)。
const SettingAllowRegister = "allow_register"

// SettingsData 设置信息(契约字段)。
type SettingsData struct {
	DataDir       string `json:"dataDir"`
	ServerPort    string `json:"serverPort"`
	PanelVersion  string `json:"panelVersion"`
	AllowRegister bool   `json:"allowRegister"`
}

// SettingsService 面板设置。
type SettingsService struct {
	cfg  *config.Config
	db   *gorm.DB
	auth *AuthService
}

func newSettingsService(cfg *config.Config, db *gorm.DB, auth *AuthService) *SettingsService {
	return &SettingsService{cfg: cfg, db: db, auth: auth}
}

// Get 读取设置。
func (s *SettingsService) Get() *SettingsData {
	return &SettingsData{
		DataDir:       filepath.Clean(s.cfg.DataDir),
		ServerPort:    s.cfg.Port,
		PanelVersion:  config.Version,
		AllowRegister: s.RegistrationAllowed(),
	}
}

// ChangePassword 修改当前用户密码。
func (s *SettingsService) ChangePassword(username, oldPassword, newPassword string) error {
	return s.auth.ChangePassword(username, oldPassword, newPassword)
}

// RegistrationAllowed 是否允许用户自助注册(未设置/读失败一律关闭,安全默认)。
func (s *SettingsService) RegistrationAllowed() bool {
	var setting model.Setting
	if err := s.db.Where("key = ?", SettingAllowRegister).First(&setting).Error; err != nil {
		return false
	}
	return setting.Value == "1"
}

// SetAllowRegister 设置自助注册开关,持久化到 settings 表,重启不丢。
func (s *SettingsService) SetAllowRegister(allow bool) error {
	value := "0"
	if allow {
		value = "1"
	}
	setting := model.Setting{Key: SettingAllowRegister, Value: value}
	err := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&setting).Error
	if err != nil && !errors.Is(err, gorm.ErrDuplicatedKey) {
		return Errf(500, "保存注册开关失败: %v", err)
	}
	return nil
}

// GetSetting 读 settings 键值;不存在返回 ok=false。
func (s *SettingsService) GetSetting(key string) (string, bool) {
	var setting model.Setting
	if err := s.db.Where("key = ?", key).First(&setting).Error; err != nil {
		return "", false
	}
	return setting.Value, true
}

// SetSetting 写 settings 键值(upsert,持久化重启不丢)。
func (s *SettingsService) SetSetting(key, value string) error {
	setting := model.Setting{Key: key, Value: value}
	err := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&setting).Error
	if err != nil && !errors.Is(err, gorm.ErrDuplicatedKey) {
		return Errf(500, "保存设置失败: %v", err)
	}
	return nil
}
