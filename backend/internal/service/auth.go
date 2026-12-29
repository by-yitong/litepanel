package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"litepanel/internal/model"
)

const settingJWTSecret = "jwt_secret"

// v0.13 会话化认证:令牌不含 exp,无限期有效;吊销(手动/改密/禁用)是唯一失效途径,由服务端会话控制。

// AuthService 处理初始化、登录、令牌签发与校验、修改密码(v0.13 起签发一律建设备会话)。
type AuthService struct {
	db       *gorm.DB
	sessions *SessionService
	homeBase string // 家目录基址(/home),setup 建管理员时同步系统用户与家目录
}

func newAuthService(db *gorm.DB, sessions *SessionService) *AuthService {
	return &AuthService{db: db, sessions: sessions}
}

// Initialized 是否已创建管理员。
func (s *AuthService) Initialized() bool {
	var count int64
	s.db.Model(&model.User{}).Count(&count)
	return count > 0
}

// Setup 创建管理员并签发会话(setup 创建的首个用户为 admin;设备缺省 web/「网页端」)。
func (s *AuthService) Setup(username, password string) (*SessionCredentials, error) {
	if s.Initialized() {
		return nil, Errf(400, "面板已初始化,禁止重复设置")
	}
	if err := validateCredentials(username, password); err != nil {
		return nil, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, Errf(500, "密码加密失败: %v", err)
	}
	user := &model.User{Username: username, Password: string(hash), Role: model.RoleAdmin, Status: model.UserStatusEnabled}
	if err := s.db.Create(user).Error; err != nil {
		return nil, Errf(500, "创建用户失败: %v", err)
	}
	if err := ProvisionUser(user, s.homeBase); err != nil {
		_ = RemoveSystemUser(user)
		_ = DeleteUserHomeData(user, s.homeBase)
		s.db.Delete(user) // 系统用户/家目录建失败回滚,不留半成品管理员
		return nil, Errf(500, "创建系统用户/家目录失败: %v", err)
	}
	deviceType, deviceName := NormalizeDevice(DeviceTypeWeb, "")
	return s.IssueSession(user, deviceType, deviceName)
}

// Login 校验凭据并签发会话;禁用账号 → 401 账号已被禁用。返回凭据与用户(审计用)。
func (s *AuthService) Login(username, password, deviceType, deviceName string) (*SessionCredentials, *model.User, error) {
	var user model.User
	err := s.db.Where("username = ?", username).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, Errf(401, "用户名或密码错误")
	}
	if err != nil {
		return nil, nil, Errf(500, "查询用户失败: %v", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) != nil {
		return nil, nil, Errf(401, "用户名或密码错误")
	}
	if user.Status == model.UserStatusDisabled {
		return nil, nil, Errf(401, "账号已被禁用")
	}
	deviceType, deviceName = NormalizeDevice(deviceType, deviceName)
	creds, err := s.IssueSession(&user, deviceType, deviceName)
	if err != nil {
		return nil, nil, err
	}
	return creds, &user, nil
}

// ChangePassword 修改当前用户密码。
func (s *AuthService) ChangePassword(username, oldPassword, newPassword string) error {
	var user model.User
	err := s.db.Where("username = ?", username).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Errf(401, "用户不存在")
	}
	if err != nil {
		return Errf(500, "查询用户失败: %v", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(oldPassword)) != nil {
		return Errf(400, "旧密码错误")
	}
	if len(newPassword) < 8 {
		return Errf(400, "新密码长度至少 8 位")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return Errf(500, "密码加密失败: %v", err)
	}
	return s.db.Model(&user).Update("password", string(hash)).Error
}

func validateCredentials(username, password string) error {
	if err := ValidateUsername(username); err != nil {
		return err
	}
	if len(password) < 8 {
		return Errf(400, "密码长度至少 8 位")
	}
	return nil
}

// TokenClaims 解析出的 JWT 声明(uid/role 为 v0.5 新增,sid 会话 id 为 v0.13 新增)。
type TokenClaims struct {
	UID      uint
	Username string
	Role     string
	SID      string
}

// IssueSession 创建设备会话并签发含 sid 的长期令牌(setup/login/app-bind/qr-confirm 统一入口)。
func (s *AuthService) IssueSession(user *model.User, deviceType, deviceName string) (*SessionCredentials, error) {
	sess, err := s.sessions.Issue(user, deviceType, deviceName)
	if err != nil {
		return nil, err
	}
	token, err := s.signToken(user, sess.ID)
	if err != nil {
		s.sessions.Revoke(sess.ID, 0) // 签名失败不留悬挂会话
		return nil, err
	}
	return &SessionCredentials{Token: token, SessionID: sess.ID}, nil
}

// signToken 签发 HS256 JWT(claims:sub/uid/role/sid;长期有效,吊销由服务端会话控制)。
func (s *AuthService) signToken(user *model.User, sid string) (string, error) {
	secret, err := s.jwtSecret()
	if err != nil {
		return "", err
	}
	claims := jwt.MapClaims{
		"sub":  user.Username,
		"uid":  user.ID,
		"role": user.Role,
		"sid":  sid,
		"iat":  time.Now().Unix(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
}

// Parse 校验令牌,返回声明(uid/username/role/sid;旧令牌无 sid,由中间件拒绝)。
func (s *AuthService) Parse(tokenString string) (*TokenClaims, error) {
	secret, err := s.jwtSecret()
	if err != nil {
		return nil, err
	}
	token, err := jwt.Parse(tokenString, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("非法签名算法")
		}
		return secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("令牌无效或已过期")
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, fmt.Errorf("令牌声明无效")
	}
	sub, _ := claims["sub"].(string)
	if sub == "" {
		return nil, fmt.Errorf("令牌缺少用户信息")
	}
	uid, _ := claims["uid"].(float64)
	role, _ := claims["role"].(string)
	sid, _ := claims["sid"].(string)
	return &TokenClaims{UID: uint(uid), Username: sub, Role: role, SID: sid}, nil
}

// jwtSecret 读取(首次生成)JWT secret,随机 32 字节十六进制存 settings 表。
func (s *AuthService) jwtSecret() ([]byte, error) {
	var setting model.Setting
	err := s.db.Where("key = ?", settingJWTSecret).First(&setting).Error
	if err == nil {
		return []byte(setting.Value), nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, Errf(500, "读取密钥失败: %v", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, Errf(500, "生成密钥失败: %v", err)
	}
	setting = model.Setting{Key: settingJWTSecret, Value: hex.EncodeToString(raw)}
	if err := s.db.Create(&setting).Error; err != nil {
		return nil, Errf(500, "保存密钥失败: %v", err)
	}
	return []byte(setting.Value), nil
}
