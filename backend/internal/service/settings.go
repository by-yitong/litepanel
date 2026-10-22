package service

import (
	"path/filepath"

	"gorm.io/gorm"

	"litepanel/internal/config"
)

// SettingsData 设置信息(契约字段)。
type SettingsData struct {
	DataDir      string `json:"dataDir"`
	ServerPort   string `json:"serverPort"`
	PanelVersion string `json:"panelVersion"`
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
		DataDir:      filepath.Clean(s.cfg.DataDir),
		ServerPort:   s.cfg.Port,
		PanelVersion: config.Version,
	}
}

// ChangePassword 修改当前用户密码。
func (s *SettingsService) ChangePassword(username, oldPassword, newPassword string) error {
	return s.auth.ChangePassword(username, oldPassword, newPassword)
}
