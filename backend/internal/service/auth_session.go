package service

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// v0.13 会话化认证与扫码协议常量。
const (
	DeviceTypeWeb = "web"
	DeviceTypeApp = "app"

	// DefaultWebDeviceName 设备名缺省值(未传 deviceName 时)。
	DefaultWebDeviceName = "网页端"

	appTicketTTL     = 5 * time.Minute  // POST /auth/app-ticket 有效期
	qrLoginTTL       = 3 * time.Minute  // POST /auth/qr-login 有效期
	qrConfirmGrace   = 10 * time.Minute // confirmed 二维码宽限期:expiresAt 起再保留 10 分钟供网页端轮询,过后清扫(P2-1)
	lastSeenThrottle = time.Minute      // LastSeenAt 节流:距今 >60s 才写库

	maxMemoryTokens    = 256 // tickets / qrs / binds 各自的内存条目上限,超限拒绝新建返回 429(P2-1)
	deviceNameMaxRunes = 128 // 设备名上限(按字符截断)
)

// 扫码登录轮询状态(GET /auth/qr-login/:qrId 的 status 取值)。
const (
	QRStatusWaiting   = "waiting"
	QRStatusScanned   = "scanned"
	QRStatusConfirmed = "confirmed"
	QRStatusExpired   = "expired"
)

// App 绑定待批轮询状态(GET /auth/app-bind/:bindId 的 status 取值)。
const (
	BindStatusPending  = "pending"
	BindStatusApproved = "approved"
	BindStatusDenied   = "denied"
	BindStatusExpired  = "expired"
)

// NormalizeDevice 设备类型与名称归一(setup/login/app-bind/qr-login 共用口径):
// deviceType 非 app 一律按 web;deviceName 去首尾空白,空 → 「网页端」,超 128 字符按字符截断。
func NormalizeDevice(deviceType, deviceName string) (string, string) {
	if deviceType != DeviceTypeApp {
		deviceType = DeviceTypeWeb
	}
	deviceName = strings.TrimSpace(deviceName)
	if runes := []rune(deviceName); len(runes) > deviceNameMaxRunes {
		deviceName = string(runes[:deviceNameMaxRunes])
	}
	if deviceName == "" {
		deviceName = DefaultWebDeviceName
	}
	return deviceType, deviceName
}

// SessionItem 会话列表条目(GET /auth/sessions;admin 列表额外带 username)。
type SessionItem struct {
	ID         string    `json:"id"`
	DeviceType string    `json:"deviceType"`
	DeviceName string    `json:"deviceName"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	Current    bool      `json:"current"`
	Username   string    `json:"username,omitempty"` // 仅 admin 列表填充
}

// SessionCredentials 会话签发结果:令牌(含 sid)+ 会话 id。
type SessionCredentials struct {
	Token     string `json:"token"`
	SessionID string `json:"sessionId"`
}

// SessionService 设备会话管理(v0.13):会话签发/校验/吊销 + App 接入 ticket、绑定待批与扫码登录内存态。
// ticket、绑定请求与扫码状态机为内存态(重启丢失可接受,契约允许)。
type SessionService struct {
	db *gorm.DB

	mu      sync.Mutex
	tickets map[string]appTicketEntry
	qrs     map[string]qrLoginEntry
	binds   map[string]appBindEntry
}

// appTicketEntry App 扫码绑定 ticket:一次性,绑定签发用户。
type appTicketEntry struct {
	userID    uint
	expiresAt time.Time
}

// appBindEntry App 扫码绑定待批请求(v0.13 修订两段式授权):App 消费 ticket 后挂起,
// 由网页端(ticket 签发人)批准/拒绝;批准即建 app 会话并把载荷存入条目等 App 轮询消费。
// approved 载荷含有效 JWT,轮询消费或超宽限期清扫;pending/denied 过期(取 ticket 原过期时刻)后随 sweep 清理。
type appBindEntry struct {
	ticket      string // 来源 ticket(网页端凭它查询待批列表并判定归属)
	userID      uint   // ticket 签发人 = 唯一有权决策者 = 会话归属用户
	deviceName  string
	status      string // pending | approved | denied
	requestedAt time.Time
	expiresAt   time.Time // 取 ticket 原过期时刻
	username    string
	role        string
	token       string
	sessionID   string
}

// qrLoginEntry 扫码登录状态机:waiting →(App 确认)→ confirmed →(网页端轮询)→ 消费为 expired;
// waiting 超时未确认 → expired;confirmed 超过 expiresAt+宽限期未消费亦按 expired 清理。
// scanned 为确认过程中的瞬态预占标记。
type qrLoginEntry struct {
	deviceName string
	status     string
	userID     uint
	username   string
	role       string
	token      string
	sessionID  string
	expiresAt  time.Time
}

// QRLoginResult 扫码 confirmed 时随轮询返回的登录载荷。
type QRLoginResult struct {
	UserID     uint
	Username   string
	Role       string
	Token      string
	SessionID  string
	DeviceName string
}

// AppBindResult 绑定 approved 时随轮询返回的接入载荷。
type AppBindResult struct {
	Token     string
	Username  string
	Role      string
	SessionID string
}

// AppBindItem 待批绑定请求条目(GET /auth/app-bind/pending 的 requests 元素)。
type AppBindItem struct {
	BindID      string    `json:"bindId"`
	DeviceName  string    `json:"deviceName"`
	RequestedAt time.Time `json:"requestedAt"`
}

func newSessionService(db *gorm.DB) *SessionService {
	return &SessionService{db: db, tickets: map[string]appTicketEntry{}, qrs: map[string]qrLoginEntry{}, binds: map[string]appBindEntry{}}
}

// randomHex 生成 n 字节随机数的 hex 串(2n 字符)。
func randomHex(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// Issue 创建设备会话(ID 32 字节 hex)。
func (s *SessionService) Issue(user *model.User, deviceType, deviceName string) (*model.AuthSession, error) {
	id, err := randomHex(32)
	if err != nil {
		return nil, Errf(500, "生成会话标识失败: %v", err)
	}
	now := time.Now()
	sess := &model.AuthSession{
		ID:         id,
		UserID:     user.ID,
		Username:   user.Username,
		DeviceType: deviceType,
		DeviceName: deviceName,
		CreatedAt:  now,
		LastSeenAt: now,
	}
	if err := s.db.Create(sess).Error; err != nil {
		return nil, Errf(500, "创建会话失败: %v", err)
	}
	return sess, nil
}

// Validate 会话有效性:不存在或已吊销 → false;有效时按节流更新 LastSeenAt(距今 >60s 才写库)。
func (s *SessionService) Validate(id string) bool {
	var sess model.AuthSession
	if err := s.db.Where("id = ?", id).First(&sess).Error; err != nil {
		return false
	}
	if sess.RevokedAt != nil {
		return false
	}
	if now := time.Now(); now.Sub(sess.LastSeenAt) > lastSeenThrottle {
		s.db.Model(&model.AuthSession{}).Where("id = ?", id).Update("last_seen_at", now)
	}
	return true
}

// Revoke 吊销指定会话;requireUserID > 0 时限定归属(本人会话才可吊销)。
// 只命中未吊销会话,未命中(不存在/已吊销/非本人)返回 false,由调用方映射 404。
func (s *SessionService) Revoke(id string, requireUserID uint) bool {
	q := s.db.Model(&model.AuthSession{}).Where("id = ? AND revoked_at IS NULL", id)
	if requireUserID > 0 {
		q = q.Where("user_id = ?", requireUserID)
	}
	return q.Update("revoked_at", time.Now()).RowsAffected > 0
}

// ListByUser 某用户的未吊销会话,lastSeenAt 降序;currentID 标记调用方自身会话。
func (s *SessionService) ListByUser(userID uint, currentID string) []SessionItem {
	return s.listSessions(s.db.Where("user_id = ?", userID), currentID, false)
}

// ListAll 全部未吊销会话(admin 列表,条目额外带 username);userID > 0 时按用户过滤。
func (s *SessionService) ListAll(userID uint, currentID string) []SessionItem {
	q := s.db
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	return s.listSessions(q, currentID, true)
}

func (s *SessionService) listSessions(q *gorm.DB, currentID string, withUsername bool) []SessionItem {
	var rows []model.AuthSession
	if err := q.Where("revoked_at IS NULL").Order("last_seen_at DESC").Order("id DESC").Find(&rows).Error; err != nil {
		return []SessionItem{}
	}
	items := make([]SessionItem, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		item := SessionItem{
			ID:         r.ID,
			DeviceType: r.DeviceType,
			DeviceName: r.DeviceName,
			CreatedAt:  r.CreatedAt,
			LastSeenAt: r.LastSeenAt,
			Current:    r.ID == currentID,
		}
		if withUsername {
			item.Username = r.Username
		}
		items = append(items, item)
	}
	return items
}

// RevokeUserSessionsExcept 吊销某用户除 exceptID 外的全部未吊销会话(改密自动吊销钩子)。
func (s *SessionService) RevokeUserSessionsExcept(userID uint, exceptID string) {
	s.db.Model(&model.AuthSession{}).
		Where("user_id = ? AND revoked_at IS NULL AND id != ?", userID, exceptID).
		Update("revoked_at", time.Now())
}

// RevokeAllForUser 吊销某用户全部未吊销会话(admin 重置密码/禁用自动吊销钩子)。
func (s *SessionService) RevokeAllForUser(userID uint) {
	s.db.Model(&model.AuthSession{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Update("revoked_at", time.Now())
}

// DeleteAllForUser 删除某用户全部会话行(删除用户钩子,连吊销标记一并清掉)。
func (s *SessionService) DeleteAllForUser(userID uint) {
	s.db.Where("user_id = ?", userID).Delete(&model.AuthSession{})
}

// ---------- App 扫码绑定 ticket(POST /auth/app-ticket → POST /auth/app-bind) ----------

// NewAppTicket 为登录用户签发绑定 ticket:32 hex、一次性、TTL 300s、绑定签发人。
// 内存条目超上限(先清扫过期)→ 429,防认证用户无限刷制造内存增长。
func (s *SessionService) NewAppTicket(userID uint) (string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	if len(s.tickets) >= maxMemoryTokens {
		return "", time.Time{}, Errf(429, "绑定二维码创建过于频繁,请稍后再试")
	}
	ticket, err := randomHex(16)
	if err != nil {
		return "", time.Time{}, Errf(500, "生成 ticket 失败: %v", err)
	}
	expiresAt := time.Now().Add(appTicketTTL)
	s.tickets[ticket] = appTicketEntry{userID: userID, expiresAt: expiresAt}
	return ticket, expiresAt, nil
}

// CreateAppBind App 扫码绑定两段式第一段(公开,契约 POST /auth/app-bind):校验并消费 ticket
// (一次性),创建 pending 绑定请求(bindId 32 hex、expiresAt 取 ticket 原过期时刻),等网页端批准。
// ticket 无效/过期/已用 → 400;binds 条目超上限(先清扫过期)→ 429,此时不动 ticket。
// 设备名由调用方按 NormalizeDevice(app, …) 归一后传入。
func (s *SessionService) CreateAppBind(ticket, deviceName string) (bindID string, userID uint, expiresAt time.Time, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	if len(s.binds) >= maxMemoryTokens { // 先查容量再消费,ticket 不因 429 被白白吃掉
		return "", 0, time.Time{}, Errf(429, "绑定请求创建过于频繁,请稍后再试")
	}
	uid, ticketExpiresAt, ok := s.consumeTicketLocked(ticket)
	if !ok {
		return "", 0, time.Time{}, Errf(400, "二维码已失效,请重新生成")
	}
	id, err := randomHex(16)
	if err != nil {
		return "", 0, time.Time{}, Errf(500, "生成绑定请求标识失败: %v", err)
	}
	s.binds[id] = appBindEntry{
		ticket:      ticket,
		userID:      uid,
		deviceName:  deviceName,
		status:      BindStatusPending,
		requestedAt: time.Now(),
		expiresAt:   ticketExpiresAt,
	}
	return id, uid, ticketExpiresAt, nil
}

// consumeTicketLocked 校验并消费 ticket(一次性,调用方须持锁):无效/过期/已用 → ok=false。
func (s *SessionService) consumeTicketLocked(ticket string) (userID uint, expiresAt time.Time, ok bool) {
	entry, exists := s.tickets[ticket]
	if !exists {
		return 0, time.Time{}, false
	}
	delete(s.tickets, ticket) // 一次性:取出即删,过期与否都不可复用
	if time.Now().After(entry.expiresAt) {
		return 0, time.Time{}, false
	}
	return entry.userID, entry.expiresAt, true
}

// AppBindStatus App 轮询绑定状态(契约 GET /auth/app-bind/:bindId):pending|approved|denied|expired;
// 未知 bindId/已消费 → expired(不泄露存在性)。approved 时返回接入载荷并立即消费
// (仅首次轮询可见,此后一律 expired);approved 超过 expiresAt+宽限期仍未被轮询消费 →
// 按 expired 处理并清理(内含有效 JWT,不可永久驻留)。
func (s *SessionService) AppBindStatus(bindID string) (string, *AppBindResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.binds[bindID]
	if !exists {
		return BindStatusExpired, nil
	}
	now := time.Now()
	switch entry.status {
	case BindStatusPending:
		if now.After(entry.expiresAt) { // 网页端未在 ticket 有效期内决策 → 过期
			delete(s.binds, bindID)
			return BindStatusExpired, nil
		}
	case BindStatusApproved:
		if now.After(entry.expiresAt.Add(qrConfirmGrace)) {
			delete(s.binds, bindID) // 超宽限期:App 未消费,防止含有效 JWT 的条目永久驻留
			return BindStatusExpired, nil
		}
		res := &AppBindResult{Token: entry.token, Username: entry.username, Role: entry.role, SessionID: entry.sessionID}
		delete(s.binds, bindID) // 立即消费:此后轮询一律 expired
		return BindStatusApproved, res
	}
	return entry.status, nil // denied(保留至 expiresAt+宽限期供 App 轮询到结果)或未过期 pending
}

// PendingAppBinds 网页端查询某 ticket 的待批绑定请求(契约 GET /auth/app-bind/pending):
// 仅返回属于该用户(ticket 签发人)的 pending 条目,按 requestedAt 升序;
// ticket 不存在、不属于该用户或无待批请求 → 空列表(不泄露存在性)。
func (s *SessionService) PendingAppBinds(ticket string, userID uint) []AppBindItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	items := []AppBindItem{}
	for id, b := range s.binds {
		if b.ticket == ticket && b.userID == userID && b.status == BindStatusPending {
			items = append(items, AppBindItem{BindID: id, DeviceName: b.deviceName, RequestedAt: b.requestedAt})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].RequestedAt.Equal(items[j].RequestedAt) {
			return items[i].RequestedAt.Before(items[j].RequestedAt)
		}
		return items[i].BindID < items[j].BindID
	})
	return items
}

// DecideAppBind 网页端批准/拒绝绑定请求(契约 POST /auth/app-bind/:bindId/decision,原子):
// 请求须存在、pending 且属于该用户(ticket 签发人),否则 decided=false(调用方 → 404,不泄露存在性)。
// approve=true 时调用 issue 为该用户创建 app 会话(deviceName 用绑定请求存的)并置 approved 载荷,
// issue 失败回退 pending 可重试,原样返回 err;deny 置 denied(App 轮询可见,超期由 sweep 清理)。
func (s *SessionService) DecideAppBind(bindID string, user *model.User, approve bool, issue func(deviceName string) (*SessionCredentials, error)) (deviceName string, decided bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	entry, exists := s.binds[bindID]
	if !exists || entry.status != BindStatusPending || entry.userID != user.ID {
		return "", false, nil
	}
	if !approve {
		entry.status = BindStatusDenied
		s.binds[bindID] = entry
		return entry.deviceName, true, nil
	}
	creds, err := issue(entry.deviceName)
	if err != nil {
		return "", true, err // 保持 pending,网页端可重试
	}
	entry.status = BindStatusApproved
	entry.username = user.Username
	entry.role = user.Role
	entry.token = creds.Token
	entry.sessionID = creds.SessionID
	s.binds[bindID] = entry
	return entry.deviceName, true, nil
}

// ---------- App 扫码确认网页端登录(POST /auth/qr-login → GET/POST /auth/qr-login/:qrId) ----------

// NewQRLogin 创建扫码登录二维码:32 hex、TTL 180s,记住网页端 deviceName(确认建会话时用)。
// 内存条目超上限(先清扫过期)→ 429,防认证用户无限刷制造内存增长与 auth_sessions 行。
func (s *SessionService) NewQRLogin(deviceName string) (string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked()
	if len(s.qrs) >= maxMemoryTokens {
		return "", time.Time{}, Errf(429, "登录二维码创建过于频繁,请稍后再试")
	}
	qrID, err := randomHex(16)
	if err != nil {
		return "", time.Time{}, Errf(500, "生成二维码标识失败: %v", err)
	}
	expiresAt := time.Now().Add(qrLoginTTL)
	s.qrs[qrID] = qrLoginEntry{deviceName: deviceName, status: QRStatusWaiting, expiresAt: expiresAt}
	return qrID, expiresAt, nil
}

// QRStatus 轮询扫码状态:waiting|scanned|confirmed|expired;未知 qrId/已消费 → expired。
// confirmed 时返回登录载荷并立即消费(仅首次轮询可见,此后一律 expired);
// confirmed 超过 expiresAt+宽限期仍未被轮询消费 → 按 expired 处理并清理(内含有效 JWT,不可永久驻留)。
func (s *SessionService) QRStatus(qrID string) (string, *QRLoginResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.qrs[qrID]
	if !exists {
		return QRStatusExpired, nil
	}
	now := time.Now()
	if entry.status == QRStatusWaiting && now.After(entry.expiresAt) {
		delete(s.qrs, qrID)
		return QRStatusExpired, nil
	}
	if entry.status == QRStatusConfirmed {
		if now.After(entry.expiresAt.Add(qrConfirmGrace)) {
			delete(s.qrs, qrID) // 超宽限期:网页端未消费,防止含有效 JWT 的条目永久驻留
			return QRStatusExpired, nil
		}
		res := &QRLoginResult{
			UserID:     entry.userID,
			Username:   entry.username,
			Role:       entry.role,
			Token:      entry.token,
			SessionID:  entry.sessionID,
			DeviceName: entry.deviceName,
		}
		delete(s.qrs, qrID) // 立即消费:此后轮询一律 expired
		return QRStatusConfirmed, res
	}
	return entry.status, nil
}

// ConfirmQRLogin App 扫码确认(原子):仅 waiting 且未过期可确认,否则 ok=false(调用方 → 400)。
// 确认时置 confirmed 并调用 issue 为扫码用户创建 web 会话(deviceName 用创建时存的);
// issue 失败回退 waiting 可重试,原样返回 err。confirmed 条目在 expiresAt+宽限期内等网页端
// 轮询消费,超期由 sweepLocked 清理(内含有效 JWT,不可永久驻留)。
func (s *SessionService) ConfirmQRLogin(qrID string, user *model.User, issue func(deviceName string) (*SessionCredentials, error)) (deviceName string, creds *SessionCredentials, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.qrs[qrID]
	if !exists || entry.status != QRStatusWaiting || time.Now().After(entry.expiresAt) {
		return "", nil, false, nil
	}
	entry.status = QRStatusScanned // 预占,防并发重复确认
	s.qrs[qrID] = entry
	creds, err = issue(entry.deviceName)
	if err != nil {
		entry.status = QRStatusWaiting
		s.qrs[qrID] = entry
		return "", nil, true, err
	}
	entry.status = QRStatusConfirmed
	entry.userID = user.ID
	entry.username = user.Username
	entry.role = user.Role
	entry.token = creds.Token
	entry.sessionID = creds.SessionID
	s.qrs[qrID] = entry
	return entry.deviceName, creds, true, nil
}

// sweepLocked 清理过期条目(调用方须持锁):过期 ticket、过期未确认二维码,以及超过
// expiresAt+宽限期仍未被轮询消费的 confirmed 二维码(轮询间隔 2s,宽限 10 分钟,误清窗口可控;
// 该条目内含有效 JWT,确认后网页端不再轮询时不可永久驻留内存)。
// binds:过期 pending 立即清;approved(含 JWT)与 denied(保留结果供 App 轮询)超 expiresAt+宽限期清。
func (s *SessionService) sweepLocked() {
	now := time.Now()
	for k, t := range s.tickets {
		if now.After(t.expiresAt) {
			delete(s.tickets, k)
		}
	}
	for k, q := range s.qrs {
		switch {
		case q.status == QRStatusConfirmed:
			if now.After(q.expiresAt.Add(qrConfirmGrace)) {
				delete(s.qrs, k)
			}
		case now.After(q.expiresAt):
			delete(s.qrs, k)
		}
	}
	for k, b := range s.binds {
		switch {
		case b.status == BindStatusApproved || b.status == BindStatusDenied:
			if now.After(b.expiresAt.Add(qrConfirmGrace)) {
				delete(s.binds, k)
			}
		case now.After(b.expiresAt): // pending 超过 ticket 原过期时刻:网页端未决策,作废
			delete(s.binds, k)
		}
	}
}
