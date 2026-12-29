package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// ApiTokenService API Token 与写审批:token 签发/吊销/认证,PendingApproval 落库与状态流转。
// 明文 token 只在 Create 返回值中出现一次,库里只存 sha256 哈希。
type ApiTokenService struct {
	db *gorm.DB
}

func newApiTokenService(db *gorm.DB) *ApiTokenService {
	return &ApiTokenService{db: db}
}

// TokenPrefix 明文 token 前缀,认证中间件据此与 JWT 分流。
const TokenPrefix = "lp_"

// HashToken 明文 → sha256 hex(入库与查库共用)。
func HashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// Create 为 viewer 本人签发 token,返回记录与明文(仅此一次)。
// scope 空缺省 read;expiresInDays 为 nil 表示永不过期,非 nil 须为正数。
func (s *ApiTokenService) Create(viewer *Viewer, name, scope string, requireApproval bool, expiresInDays *int) (*model.ApiToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 64 {
		return nil, "", ErrfHint(400, "name 必填且不超过 64 个字符,例如 {\"name\":\"ci-deploy\",\"scope\":\"write\"}", "token 名称不合法")
	}
	if scope == "" {
		scope = model.TokenScopeRead
	}
	if scope != model.TokenScopeRead && scope != model.TokenScopeWrite {
		return nil, "", ErrfHint(400, "scope 只能是 read(只读)或 write(可写)", "scope 不合法: %s", scope)
	}
	var expiresAt *time.Time
	if expiresInDays != nil {
		if *expiresInDays <= 0 || *expiresInDays > 3650 {
			return nil, "", ErrfHint(400, "expiresInDays 须为 1~3650 的整数,或省略表示永不过期", "expiresInDays 不合法")
		}
		t := time.Now().Add(time.Duration(*expiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}
	raw := make([]byte, 24) // 24 字节 = 48 位 hex
	if _, err := rand.Read(raw); err != nil {
		return nil, "", Errf(500, "生成 token 失败: %v", err)
	}
	plain := TokenPrefix + hex.EncodeToString(raw)
	tok := &model.ApiToken{
		UserID:          viewerID(viewer),
		Name:            name,
		TokenHash:       HashToken(plain),
		Prefix:          plain[:8],
		Scope:           scope,
		RequireApproval: requireApproval,
		ExpiresAt:       expiresAt,
	}
	if err := s.db.Create(tok).Error; err != nil {
		return nil, "", Errf(500, "创建 token 失败: %v", err)
	}
	return tok, plain, nil
}

// List 本人全部 token(id 倒序;admin 也只看自己的)。
func (s *ApiTokenService) List(viewer *Viewer) ([]model.ApiToken, error) {
	var items []model.ApiToken
	if err := s.db.Where("user_id = ?", viewerID(viewer)).Order("id DESC").Find(&items).Error; err != nil {
		return nil, Errf(500, "查询 token 失败: %v", err)
	}
	if items == nil {
		items = []model.ApiToken{}
	}
	return items, nil
}

// Revoke 吊销本人 token(物理删除,立即失效);不存在或非本人 → 404。
func (s *ApiTokenService) Revoke(viewer *Viewer, id uint) error {
	res := s.db.Where("id = ? AND user_id = ?", id, viewerID(viewer)).Delete(&model.ApiToken{})
	if res.Error != nil {
		return Errf(500, "吊销 token 失败: %v", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrfHint(404, "先 GET /api/v1/api-tokens 确认 id;只能吊销自己的 token", "token 不存在")
	}
	return nil
}

// Authenticate 明文 token → (用户, token 记录);校验存在/未过期/用户未禁用,
// 并节流更新 lastUsedAt(距上次 >60s 才写库,与设备会话一致)。
func (s *ApiTokenService) Authenticate(plain string) (*model.User, *model.ApiToken, error) {
	var tok model.ApiToken
	if err := s.db.Where("token_hash = ?", HashToken(plain)).First(&tok).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrfHint(401, "token 无效或已被吊销,请在面板重新创建 API Token", "API Token 无效")
		}
		return nil, nil, Errf(500, "校验 token 失败: %v", err)
	}
	if tok.ExpiresAt != nil && time.Now().After(*tok.ExpiresAt) {
		return nil, nil, ErrfHint(401, "token 已过期,请在面板重新创建 API Token", "API Token 已过期")
	}
	var user model.User
	if err := s.db.First(&user, tok.UserID).Error; err != nil {
		return nil, nil, ErrfHint(401, "token 所属用户不存在,请联系管理员", "API Token 无效")
	}
	if user.Status == model.UserStatusDisabled {
		return nil, nil, ErrfHint(401, "账号已被禁用,请联系管理员", "账号已被禁用")
	}
	if tok.LastUsedAt == nil || time.Since(*tok.LastUsedAt) > time.Minute {
		now := time.Now()
		_ = s.db.Model(&model.ApiToken{}).Where("id = ?", tok.ID).Update("last_used_at", now).Error
		tok.LastUsedAt = &now
	}
	return &user, &tok, nil
}

// ---- 写审批(PendingApproval) ----

// 审批记录 body/resultBody 截断上限(字节)。
const (
	ApprovalBodyMax   = 4 << 20 // 原请求体上限,超限写请求直接 413 不落审批
	ApprovalResultMax = 8192
)

// CreateApproval 落一条待批记录(中间件拦截写请求时调用)。
func (s *ApiTokenService) CreateApproval(a *model.PendingApproval) error {
	a.Status = model.ApprovalStatusPending
	if err := s.db.Create(a).Error; err != nil {
		return Errf(500, "创建审批记录失败: %v", err)
	}
	return nil
}

// ListApprovals 审批列表(id 倒序):本人记录,admin 看全部;status 非空时按状态过滤。
func (s *ApiTokenService) ListApprovals(viewer *Viewer, status string) ([]model.PendingApproval, error) {
	q := s.db.Model(&model.PendingApproval{})
	if viewer == nil || !viewer.IsAdmin {
		q = q.Where("user_id = ?", viewerID(viewer))
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var items []model.PendingApproval
	if err := q.Order("id DESC").Limit(200).Find(&items).Error; err != nil {
		return nil, Errf(500, "查询审批记录失败: %v", err)
	}
	if items == nil {
		items = []model.PendingApproval{}
	}
	return items, nil
}

// GetApproval 按 id 取审批记录;普通用户只能取自己的(他人记录按不存在处理)。
func (s *ApiTokenService) GetApproval(viewer *Viewer, id uint) (*model.PendingApproval, error) {
	var a model.PendingApproval
	q := s.db.Where("id = ?", id)
	if viewer == nil || !viewer.IsAdmin {
		q = q.Where("user_id = ?", viewerID(viewer))
	}
	if err := q.First(&a).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrfHint(404, "先 GET /api/v1/approvals 确认 id 与状态", "审批记录不存在")
		}
		return nil, Errf(500, "查询审批记录失败: %v", err)
	}
	return &a, nil
}

// GetApprovalByID 内部重放校验用:不做归属过滤(调用方已校验进程内密钥)。
func (s *ApiTokenService) GetApprovalByID(id uint) (*model.PendingApproval, error) {
	var a model.PendingApproval
	if err := s.db.First(&a, id).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

// TokenByID 按 id 取 token(审批重放前校验 token 仍存在/未过期)。
func (s *ApiTokenService) TokenByID(id uint) (*model.ApiToken, error) {
	var tok model.ApiToken
	if err := s.db.First(&tok, id).Error; err != nil {
		return nil, err
	}
	return &tok, nil
}

// DecideApproval 原子状态流转 pending → approved|rejected(防并发重复决定);
// 返回 false 表示记录已不在 pending 状态。
func (s *ApiTokenService) DecideApproval(id uint, status string) (bool, error) {
	now := time.Now()
	res := s.db.Model(&model.PendingApproval{}).
		Where("id = ? AND status = ?", id, model.ApprovalStatusPending).
		Updates(map[string]any{"status": status, "decided_at": now})
	if res.Error != nil {
		return false, Errf(500, "更新审批状态失败: %v", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// CompleteApproval 重放完成后回写执行结果,status 置 executed。
func (s *ApiTokenService) CompleteApproval(id uint, resultStatus int, resultBody string) error {
	if len(resultBody) > ApprovalResultMax {
		resultBody = resultBody[:ApprovalResultMax]
	}
	now := time.Now()
	return s.db.Model(&model.PendingApproval{}).Where("id = ?", id).
		Updates(map[string]any{
			"status":        model.ApprovalStatusExecuted,
			"executed_at":   now,
			"result_status": resultStatus,
			"result_body":   resultBody,
		}).Error
}
