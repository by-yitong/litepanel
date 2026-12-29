package service

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"litepanel/internal/model"
)

// newSessionTestEnv 会话服务测试环境(临时 sqlite + SessionService)。
func newSessionTestEnv(t *testing.T) *SessionService {
	t.Helper()
	gdb, err := OpenDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); sqlDB.Close() })
	return newSessionService(gdb)
}

func testUser(id uint) *model.User {
	return &model.User{ID: id, Username: "u", Role: model.RoleAdmin, Status: model.UserStatusEnabled}
}

// TestNormalizeDevice 设备归一口径:非 app 一律 web;空名缺省「网页端」;超 128 字符按字符截断。
func TestNormalizeDevice(t *testing.T) {
	if dt, dn := NormalizeDevice("", ""); dt != DeviceTypeWeb || dn != DefaultWebDeviceName {
		t.Fatalf("全缺省应为 web/网页端: %s/%s", dt, dn)
	}
	if dt, dn := NormalizeDevice("app", "  Pixel 8  "); dt != DeviceTypeApp || dn != "Pixel 8" {
		t.Fatalf("app 应保留且设备名去空白: %s/%s", dt, dn)
	}
	if dt, _ := NormalizeDevice("tv", "x"); dt != DeviceTypeWeb {
		t.Fatalf("非法 deviceType 应归一为 web: %s", dt)
	}
	long := strings.Repeat("设", 200)
	_, dn := NormalizeDevice("app", long)
	if got := len([]rune(dn)); got != deviceNameMaxRunes {
		t.Fatalf("设备名应截断到 %d 字符,实际 %d", deviceNameMaxRunes, got)
	}
}

// TestAppTicketOneTimeAndExpiry ticket 一次性:消费即失效;过期 ticket 不可用。
func TestAppTicketOneTimeAndExpiry(t *testing.T) {
	svc := newSessionTestEnv(t)

	ticket, expiresAt, err := svc.NewAppTicket(1)
	if err != nil {
		t.Fatalf("签发 ticket 失败: %v", err)
	}
	if l := len(ticket); l != 32 {
		t.Fatalf("ticket 应为 32 hex 字符,实际 %d", l)
	}
	if d := time.Until(expiresAt); d <= 0 || d > appTicketTTL {
		t.Fatalf("expiresAt 应在 %v 内: %v", appTicketTTL, d)
	}
	// 一次性:首个消费者成功(取回签发人与原过期时刻),重复消费失败
	svc.mu.Lock()
	uid, exp, ok := svc.consumeTicketLocked(ticket)
	svc.mu.Unlock()
	if !ok || uid != 1 || !exp.Equal(expiresAt) {
		t.Fatalf("首次消费应成功且绑定签发人: uid=%d ok=%v exp=%v", uid, ok, exp)
	}
	svc.mu.Lock()
	if _, _, ok := svc.consumeTicketLocked(ticket); ok {
		svc.mu.Unlock()
		t.Fatal("同一 ticket 二次消费应失败(一次性)")
	}
	svc.mu.Unlock()

	// 过期:直接把内存条目 expiresAt 拨到过去
	ticket2, _, err := svc.NewAppTicket(2)
	if err != nil {
		t.Fatalf("签发 ticket2 失败: %v", err)
	}
	svc.mu.Lock()
	e := svc.tickets[ticket2]
	e.expiresAt = time.Now().Add(-time.Second)
	svc.tickets[ticket2] = e
	svc.mu.Unlock()
	svc.mu.Lock()
	if uid, _, ok := svc.consumeTicketLocked(ticket2); ok {
		svc.mu.Unlock()
		t.Fatalf("过期 ticket 应消费失败: uid=%d", uid)
	}
	if _, _, ok := svc.consumeTicketLocked("nonexistent"); ok {
		svc.mu.Unlock()
		t.Fatal("未知 ticket 应消费失败")
	}
	svc.mu.Unlock()
}

// TestQRLoginStateMachine 全状态机:waiting →(确认)→ confirmed →(轮询)→ 消费为 expired;
// 重复确认/确认已消费/未知 qrId 一律不可;TTL 过期后不可确认、轮询 expired。
func TestQRLoginStateMachine(t *testing.T) {
	svc := newSessionTestEnv(t)
	issue := func(string) (*SessionCredentials, error) {
		return &SessionCredentials{Token: "tok", SessionID: "sess"}, nil
	}

	qrID, expiresAt, err := svc.NewQRLogin("Chrome 浏览器")
	if err != nil {
		t.Fatalf("创建二维码失败: %v", err)
	}
	if l := len(qrID); l != 32 {
		t.Fatalf("qrId 应为 32 hex 字符,实际 %d", l)
	}
	if d := time.Until(expiresAt); d <= 0 || d > qrLoginTTL {
		t.Fatalf("expiresAt 应在 %v 内: %v", qrLoginTTL, d)
	}

	// waiting
	if status, res := svc.QRStatus(qrID); status != QRStatusWaiting || res != nil {
		t.Fatalf("初始状态应为 waiting: %s %v", status, res)
	}
	// 未知 qrId → expired
	if status, _ := svc.QRStatus("unknown"); status != QRStatusExpired {
		t.Fatalf("未知 qrId 应 expired: %s", status)
	}

	// 确认:waiting → confirmed,载荷含凭据,deviceName 用创建时存的
	dn, creds, ok, err := svc.ConfirmQRLogin(qrID, testUser(7), issue)
	if err != nil || !ok {
		t.Fatalf("waiting 状态应可确认: ok=%v err=%v", ok, err)
	}
	if dn != "Chrome 浏览器" || creds.Token != "tok" || creds.SessionID != "sess" {
		t.Fatalf("确认返回不符: dn=%s creds=%+v", dn, creds)
	}
	// 重复确认:已非 waiting → 拒绝
	if _, _, ok, _ := svc.ConfirmQRLogin(qrID, testUser(7), issue); ok {
		t.Fatal("confirmed 后再确认应拒绝")
	}

	// 轮询:confirmed 附载荷并立即消费
	status, res := svc.QRStatus(qrID)
	if status != QRStatusConfirmed || res == nil {
		t.Fatalf("确认后应返回 confirmed+载荷: %s %v", status, res)
	}
	if res.UserID != 7 || res.Token != "tok" || res.SessionID != "sess" || res.DeviceName != "Chrome 浏览器" {
		t.Fatalf("confirmed 载荷不符: %+v", res)
	}
	// 消费后轮询一律 expired
	if status, res := svc.QRStatus(qrID); status != QRStatusExpired || res != nil {
		t.Fatalf("消费后应 expired: %s %v", status, res)
	}
}

// TestQRLoginTTLExpire 超时未确认:不可确认、轮询 expired。
func TestQRLoginTTLExpire(t *testing.T) {
	svc := newSessionTestEnv(t)
	qrID, _, err := svc.NewQRLogin("web")
	if err != nil {
		t.Fatalf("创建二维码失败: %v", err)
	}
	svc.mu.Lock()
	e := svc.qrs[qrID]
	e.expiresAt = time.Now().Add(-time.Second)
	svc.qrs[qrID] = e
	svc.mu.Unlock()
	if _, _, ok, _ := svc.ConfirmQRLogin(qrID, testUser(1), func(string) (*SessionCredentials, error) {
		return &SessionCredentials{}, nil
	}); ok {
		t.Fatal("过期二维码不可确认")
	}
	if status, _ := svc.QRStatus(qrID); status != QRStatusExpired {
		t.Fatalf("过期二维码轮询应 expired: %s", status)
	}
}

// TestQRLoginConfirmedGraceSweep P2-1 回归:confirmed 条目超过 expiresAt+宽限期未被轮询消费时,
// 被 sweepLocked 清扫且轮询一律 expired(条目内含有效 JWT,不可永久驻留);
// 宽限期内的 confirmed 条目不受清扫影响。
func TestQRLoginConfirmedGraceSweep(t *testing.T) {
	svc := newSessionTestEnv(t)
	issue := func(string) (*SessionCredentials, error) {
		return &SessionCredentials{Token: "tok", SessionID: "sess"}, nil
	}

	// 超宽限期:拨针 expiresAt 到宽限期之外,任一 New* 触发清扫后应消失
	qrID, _, err := svc.NewQRLogin("Chrome 浏览器")
	if err != nil {
		t.Fatalf("创建二维码失败: %v", err)
	}
	if _, _, ok, err := svc.ConfirmQRLogin(qrID, testUser(1), issue); err != nil || !ok {
		t.Fatalf("确认应成功: ok=%v err=%v", ok, err)
	}
	svc.mu.Lock()
	e := svc.qrs[qrID]
	e.expiresAt = time.Now().Add(-qrConfirmGrace - time.Second)
	svc.qrs[qrID] = e
	svc.mu.Unlock()
	if _, _, err := svc.NewAppTicket(1); err != nil { // 触发 sweepLocked
		t.Fatalf("触发清扫失败: %v", err)
	}
	svc.mu.Lock()
	_, exists := svc.qrs[qrID]
	svc.mu.Unlock()
	if exists {
		t.Fatal("超宽限期的 confirmed 条目应被清扫")
	}
	if status, res := svc.QRStatus(qrID); status != QRStatusExpired || res != nil {
		t.Fatalf("清扫后轮询应 expired: %s %v", status, res)
	}

	// 宽限期内(expiresAt 已过但未超 10 分钟):清扫保留,轮询仍可消费载荷
	qrID2, _, err := svc.NewQRLogin("Safari")
	if err != nil {
		t.Fatalf("创建二维码失败: %v", err)
	}
	if _, _, ok, err := svc.ConfirmQRLogin(qrID2, testUser(1), issue); err != nil || !ok {
		t.Fatalf("确认应成功: ok=%v err=%v", ok, err)
	}
	svc.mu.Lock()
	e2 := svc.qrs[qrID2]
	e2.expiresAt = time.Now().Add(-time.Minute) // 过期 1 分钟,仍在 10 分钟宽限内
	svc.qrs[qrID2] = e2
	svc.mu.Unlock()
	if _, _, err := svc.NewAppTicket(1); err != nil { // 触发 sweepLocked
		t.Fatalf("触发清扫失败: %v", err)
	}
	svc.mu.Lock()
	_, exists = svc.qrs[qrID2]
	svc.mu.Unlock()
	if !exists {
		t.Fatal("宽限期内的 confirmed 条目不应被清扫")
	}
	if status, res := svc.QRStatus(qrID2); status != QRStatusConfirmed || res == nil || res.Token != "tok" {
		t.Fatalf("宽限期内轮询应仍可消费 confirmed 载荷: %s %v", status, res)
	}
}

// TestSessionStoreCapacity P2-1 回归:tickets / qrs 各有总量上限,超限新建拒绝(429);
// 消费/腾出空间后可恢复新建。
func TestSessionStoreCapacity(t *testing.T) {
	svc := newSessionTestEnv(t)

	// tickets:填满至上限,再建 → 429
	for i := 0; i < maxMemoryTokens; i++ {
		if _, _, err := svc.NewAppTicket(1); err != nil {
			t.Fatalf("第 %d 个 ticket 不应被拒: %v", i+1, err)
		}
	}
	_, _, err := svc.NewAppTicket(1)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 429 {
		t.Fatalf("tickets 超限应 429: %v", err)
	}
	// 消费一个腾出空间 → 可再建
	svc.mu.Lock()
	var one string
	for k := range svc.tickets {
		one = k
		break
	}
	if _, _, ok := svc.consumeTicketLocked(one); !ok {
		svc.mu.Unlock()
		t.Fatal("已有 ticket 应可消费")
	}
	svc.mu.Unlock()
	if _, _, err := svc.NewAppTicket(1); err != nil {
		t.Fatalf("腾出空间后应可新建 ticket: %v", err)
	}

	// qrs:同上限
	for i := 0; i < maxMemoryTokens; i++ {
		if _, _, err := svc.NewQRLogin("web"); err != nil {
			t.Fatalf("第 %d 个二维码不应被拒: %v", i+1, err)
		}
	}
	_, _, err = svc.NewQRLogin("web")
	if !errors.As(err, &he) || he.Code != 429 {
		t.Fatalf("qrs 超限应 429: %v", err)
	}
	// 消费(轮询走 expired 清理)一个 waiting 条目腾位
	svc.mu.Lock()
	for k := range svc.qrs {
		delete(svc.qrs, k) // 模拟一个条目被消费/清理
		break
	}
	svc.mu.Unlock()
	if _, _, err := svc.NewQRLogin("web"); err != nil {
		t.Fatalf("腾出空间后应可新建二维码: %v", err)
	}
}

// TestSessionValidateThrottleAndRevoke 校验与吊销:LastSeenAt >60s 才更新;吊销后无效;归属限定。
func TestSessionValidateThrottleAndRevoke(t *testing.T) {
	svc := newSessionTestEnv(t)
	sess, err := svc.Issue(testUser(1), DeviceTypeWeb, DefaultWebDeviceName)
	if err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	if len(sess.ID) != 64 {
		t.Fatalf("会话 id 应为 64 字符 hex: %s", sess.ID)
	}

	// 节流:60s 内重复校验不写库,LastSeenAt 保持创建值
	if !svc.Validate(sess.ID) {
		t.Fatal("新会话应有效")
	}
	var before model.AuthSession
	if err := svc.db.Where("id = ?", sess.ID).First(&before).Error; err != nil {
		t.Fatal(err)
	}
	if !svc.Validate(sess.ID) {
		t.Fatal("节流窗口内会话仍应有效")
	}
	var after model.AuthSession
	if err := svc.db.Where("id = ?", sess.ID).First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if !before.LastSeenAt.Equal(after.LastSeenAt) {
		t.Fatalf("节流窗口内 LastSeenAt 不应更新: %v → %v", before.LastSeenAt, after.LastSeenAt)
	}

	// 超过 60s:校验触发更新
	past := time.Now().Add(-2 * time.Minute)
	if err := svc.db.Model(&model.AuthSession{}).Where("id = ?", sess.ID).Update("last_seen_at", past).Error; err != nil {
		t.Fatal(err)
	}
	if !svc.Validate(sess.ID) {
		t.Fatal("会话应有效")
	}
	var touched model.AuthSession
	if err := svc.db.Where("id = ?", sess.ID).First(&touched).Error; err != nil {
		t.Fatal(err)
	}
	if touched.LastSeenAt.Before(past) {
		t.Fatalf("超过节流窗口后 LastSeenAt 应被更新: %v", touched.LastSeenAt)
	}

	// 吊销:本人可吊销,吊销后无效;重复吊销/他人吊销不命中
	if !svc.Revoke(sess.ID, 1) {
		t.Fatal("本人吊销应命中")
	}
	if svc.Validate(sess.ID) {
		t.Fatal("吊销后会话应无效")
	}
	if svc.Revoke(sess.ID, 1) {
		t.Fatal("重复吊销不应命中")
	}
	other, err := svc.Issue(testUser(2), DeviceTypeWeb, "x")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Revoke(other.ID, 1) {
		t.Fatal("非本人吊销不应命中")
	}

	// 列表:未吊销才可见,LastSeenAt 降序,Current 标记正确
	if items := svc.ListByUser(1, ""); len(items) != 0 {
		t.Fatalf("user1 会话已全部吊销,列表应为空: %v", items)
	}
	alive, err := svc.Issue(testUser(1), DeviceTypeApp, "Pixel")
	if err != nil {
		t.Fatal(err)
	}
	items := svc.ListByUser(1, alive.ID)
	if len(items) != 1 || !items[0].Current || items[0].DeviceType != DeviceTypeApp || items[0].Username != "" {
		t.Fatalf("本人列表条目不符: %+v", items)
	}
	// admin 列表:全量、带 username、current 标记、userId 过滤
	adminItems := svc.ListAll(0, alive.ID)
	if len(adminItems) != 2 {
		t.Fatalf("admin 全量列表应含 2 条(user1 存活 + user2 存活): %+v", adminItems)
	}
	if adminItems[0].ID != alive.ID || !adminItems[0].Current || adminItems[0].Username != "u" {
		t.Fatalf("admin 列表首条应为 current 会话且带 username: %+v", adminItems[0])
	}
	if got := svc.ListAll(2, ""); len(got) != 1 || got[0].Username != "u" || got[0].Current {
		t.Fatalf("userId=2 过滤应只含 user2 的会话: %+v", got)
	}
	if got := svc.ListAll(1, ""); len(got) != 1 || got[0].ID != alive.ID {
		t.Fatalf("userId=1 过滤应只含 user1 存活会话: %+v", got)
	}
}

// TestAppBindTwoPhase 两段式绑定状态机:bind 挂起 → 签发人批准 → 轮询拿载荷并消费 → expired;
// 签发人拒绝 → denied 无载荷;非签发人决策/已决请求再决策被拒;ticket 一次性(重放 400);未知 bindId → expired。
func TestAppBindTwoPhase(t *testing.T) {
	svc := newSessionTestEnv(t)
	issue := func(string) (*SessionCredentials, error) {
		return &SessionCredentials{Token: "tok", SessionID: "sess"}, nil
	}

	ticket, exp, err := svc.NewAppTicket(1)
	if err != nil {
		t.Fatalf("签发 ticket 失败: %v", err)
	}
	bindID, uid, bindExp, err := svc.CreateAppBind(ticket, "Pixel 8")
	if err != nil {
		t.Fatalf("创建绑定请求失败: %v", err)
	}
	if l := len(bindID); l != 32 {
		t.Fatalf("bindId 应为 32 hex 字符,实际 %d", l)
	}
	if uid != 1 || !bindExp.Equal(exp) {
		t.Fatalf("绑定请求应继承签发人与 ticket 原过期时刻: uid=%d exp=%v want=%v", uid, bindExp, exp)
	}
	// ticket 一次性:同 ticket 重放 → 400
	_, _, _, err = svc.CreateAppBind(ticket, "x")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 {
		t.Fatalf("重放 ticket 应 400: %v", err)
	}

	// 挂起:App 轮询 pending,网页端仅签发人可查到待批请求
	if status, res := svc.AppBindStatus(bindID); status != BindStatusPending || res != nil {
		t.Fatalf("初始应 pending: %s %v", status, res)
	}
	if items := svc.PendingAppBinds(ticket, 1); len(items) != 1 || items[0].BindID != bindID || items[0].DeviceName != "Pixel 8" {
		t.Fatalf("签发人待批列表不符: %+v", items)
	}
	if items := svc.PendingAppBinds(ticket, 2); len(items) != 0 {
		t.Fatalf("非签发人不应查到他人 ticket 的待批请求: %+v", items)
	}
	if status, _ := svc.AppBindStatus("nonexistent"); status != BindStatusExpired {
		t.Fatalf("未知 bindId 应 expired: %s", status)
	}

	// 决策:非签发人 → 拒;签发人批准 → approved 载荷
	if _, decided, _ := svc.DecideAppBind(bindID, testUser(2), true, issue); decided {
		t.Fatal("非签发人决策应被拒绝")
	}
	dn, decided, err := svc.DecideAppBind(bindID, testUser(1), true, issue)
	if err != nil || !decided || dn != "Pixel 8" {
		t.Fatalf("批准应成功: dn=%s decided=%v err=%v", dn, decided, err)
	}
	status, res := svc.AppBindStatus(bindID)
	if status != BindStatusApproved || res == nil || res.Token != "tok" || res.Username != "u" || res.Role != "admin" || res.SessionID != "sess" {
		t.Fatalf("approved 轮询应附载荷: %s %+v", status, res)
	}
	// 消费后轮询一律 expired;已决请求再决策 → 拒
	if status, res := svc.AppBindStatus(bindID); status != BindStatusExpired || res != nil {
		t.Fatalf("消费后应 expired: %s %v", status, res)
	}
	if _, decided, _ := svc.DecideAppBind(bindID, testUser(1), false, issue); decided {
		t.Fatal("已消费的请求再决策应被拒绝")
	}

	// 拒绝:置 denied,App 轮询可见且无载荷
	ticket2, _, err := svc.NewAppTicket(1)
	if err != nil {
		t.Fatalf("签发 ticket2 失败: %v", err)
	}
	bindID2, _, _, err := svc.CreateAppBind(ticket2, "iPad")
	if err != nil {
		t.Fatalf("创建绑定请求 2 失败: %v", err)
	}
	if dn, decided, err := svc.DecideAppBind(bindID2, testUser(1), false, issue); err != nil || !decided || dn != "iPad" {
		t.Fatalf("拒绝应成功: dn=%s decided=%v err=%v", dn, decided, err)
	}
	if status, res := svc.AppBindStatus(bindID2); status != BindStatusDenied || res != nil {
		t.Fatalf("拒绝后轮询应 denied 无载荷: %s %v", status, res)
	}
}

// TestAppBindExpiryAndSweep pending 超过 ticket 原过期时刻:被 sweep 清理且轮询 expired;
// approved/denied 在 expiresAt+宽限期内保留(approved 轮询仍可消费),超宽限期被清理(载荷含 JWT,不可永久驻留)。
func TestAppBindExpiryAndSweep(t *testing.T) {
	svc := newSessionTestEnv(t)
	issue := func(string) (*SessionCredentials, error) {
		return &SessionCredentials{Token: "tok", SessionID: "sess"}, nil
	}
	setExpires := func(id string, d time.Duration) {
		t.Helper()
		svc.mu.Lock()
		b := svc.binds[id]
		b.expiresAt = time.Now().Add(d)
		svc.binds[id] = b
		svc.mu.Unlock()
	}
	exists := func(id string) bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		_, ok := svc.binds[id]
		return ok
	}

	// pending 超时:拨针到过期,不轮询,任一 New* 触发清扫后条目消失、轮询 expired
	ticket, _, err := svc.NewAppTicket(1)
	if err != nil {
		t.Fatalf("签发 ticket 失败: %v", err)
	}
	pendingID, _, _, err := svc.CreateAppBind(ticket, "Pixel")
	if err != nil {
		t.Fatalf("创建绑定请求失败: %v", err)
	}
	setExpires(pendingID, -time.Second)
	if _, _, err := svc.NewAppTicket(1); err != nil { // 触发 sweepLocked
		t.Fatalf("触发清扫失败: %v", err)
	}
	if exists(pendingID) {
		t.Fatal("过期 pending 条目应被 sweep 清理")
	}
	if status, _ := svc.AppBindStatus(pendingID); status != BindStatusExpired {
		t.Fatalf("过期 pending 轮询应 expired: %s", status)
	}

	// approved 超宽限期:清理且轮询 expired
	ticket2, _, err := svc.NewAppTicket(1)
	if err != nil {
		t.Fatalf("签发 ticket2 失败: %v", err)
	}
	approvedID, _, _, err := svc.CreateAppBind(ticket2, "iPad")
	if err != nil {
		t.Fatalf("创建绑定请求 2 失败: %v", err)
	}
	if _, _, err := svc.DecideAppBind(approvedID, testUser(1), true, issue); err != nil {
		t.Fatalf("批准失败: %v", err)
	}
	setExpires(approvedID, -qrConfirmGrace-time.Second)
	if _, _, err := svc.NewAppTicket(1); err != nil { // 触发 sweepLocked
		t.Fatalf("触发清扫失败: %v", err)
	}
	if exists(approvedID) {
		t.Fatal("超宽限期的 approved 条目应被 sweep 清理")
	}
	if status, res := svc.AppBindStatus(approvedID); status != BindStatusExpired || res != nil {
		t.Fatalf("清理后轮询应 expired: %s %v", status, res)
	}

	// 宽限期内的 approved:清扫保留,轮询仍可消费载荷
	ticket3, _, err := svc.NewAppTicket(1)
	if err != nil {
		t.Fatalf("签发 ticket3 失败: %v", err)
	}
	graceID, _, _, err := svc.CreateAppBind(ticket3, "Watch")
	if err != nil {
		t.Fatalf("创建绑定请求 3 失败: %v", err)
	}
	if _, _, err := svc.DecideAppBind(graceID, testUser(1), true, issue); err != nil {
		t.Fatalf("批准失败: %v", err)
	}
	setExpires(graceID, -time.Minute)                 // 过期 1 分钟,仍在 10 分钟宽限内
	if _, _, err := svc.NewAppTicket(1); err != nil { // 触发 sweepLocked
		t.Fatalf("触发清扫失败: %v", err)
	}
	if !exists(graceID) {
		t.Fatal("宽限期内的 approved 条目不应被清扫")
	}
	if status, res := svc.AppBindStatus(graceID); status != BindStatusApproved || res == nil || res.Token != "tok" {
		t.Fatalf("宽限期内轮询应仍可消费 approved 载荷: %s %v", status, res)
	}

	// denied 超宽限期:清理且轮询 expired
	ticket4, _, err := svc.NewAppTicket(1)
	if err != nil {
		t.Fatalf("签发 ticket4 失败: %v", err)
	}
	deniedID, _, _, err := svc.CreateAppBind(ticket4, "TV")
	if err != nil {
		t.Fatalf("创建绑定请求 4 失败: %v", err)
	}
	if _, _, err := svc.DecideAppBind(deniedID, testUser(1), false, issue); err != nil {
		t.Fatalf("拒绝失败: %v", err)
	}
	setExpires(deniedID, -qrConfirmGrace-time.Second)
	if _, _, err := svc.NewAppTicket(1); err != nil { // 触发 sweepLocked
		t.Fatalf("触发清扫失败: %v", err)
	}
	if exists(deniedID) {
		t.Fatal("超宽限期的 denied 条目应被 sweep 清理")
	}
	if status, _ := svc.AppBindStatus(deniedID); status != BindStatusExpired {
		t.Fatalf("清理后轮询应 expired: %s", status)
	}
}

// TestAppBindCapacity binds 超总量上限(先清扫过期)→ 429,且 429 不消费 ticket(腾位后同 ticket 可建)。
func TestAppBindCapacity(t *testing.T) {
	svc := newSessionTestEnv(t)
	ticket, _, err := svc.NewAppTicket(1)
	if err != nil {
		t.Fatalf("签发 ticket 失败: %v", err)
	}
	svc.mu.Lock()
	for i := 0; i < maxMemoryTokens; i++ {
		svc.binds[strconv.Itoa(i)] = appBindEntry{status: BindStatusPending, expiresAt: time.Now().Add(time.Minute)}
	}
	svc.mu.Unlock()
	_, _, _, err = svc.CreateAppBind(ticket, "Pixel")
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 429 {
		t.Fatalf("binds 超限应 429: %v", err)
	}
	svc.mu.Lock()
	delete(svc.binds, "0") // 腾出一个位置
	svc.mu.Unlock()
	if _, _, _, err := svc.CreateAppBind(ticket, "Pixel"); err != nil {
		t.Fatalf("429 不应消费 ticket,腾位后应可创建: %v", err)
	}
}
