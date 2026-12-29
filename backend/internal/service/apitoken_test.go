package service

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litepanel/internal/model"
)

func newApiTokenTest(t *testing.T) (*ApiTokenService, *Viewer, *Viewer) {
	t.Helper()
	db, err := OpenDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	admin := model.User{Username: "admin", Password: "x", Role: model.RoleAdmin, Status: model.UserStatusEnabled}
	user := model.User{Username: "alice", Password: "x", Role: model.RoleUser, Status: model.UserStatusEnabled}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	return newApiTokenService(db),
		&Viewer{ID: admin.ID, Username: "admin", Role: model.RoleAdmin, IsAdmin: true, Source: model.SourceWeb},
		&Viewer{ID: user.ID, Username: "alice", Role: model.RoleUser, Source: model.SourceWeb}
}

func TestApiTokenCreateAuthenticateRevoke(t *testing.T) {
	svc, admin, alice := newApiTokenTest(t)

	tok, plain, err := svc.Create(alice, "ci", model.TokenScopeWrite, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plain, "lp_") || len(plain) != 3+48 {
		t.Fatalf("明文格式不对: %q", plain)
	}
	if tok.Prefix != plain[:8] {
		t.Fatalf("prefix 应为明文前 8 位: %q vs %q", tok.Prefix, plain[:8])
	}
	if tok.TokenHash != HashToken(plain) || strings.Contains(tok.TokenHash, plain) {
		t.Fatal("库里应只存 sha256 哈希")
	}

	user, got, err := svc.Authenticate(plain)
	if err != nil {
		t.Fatal(err)
	}
	if user.Username != "alice" || got.ID != tok.ID || got.LastUsedAt == nil {
		t.Fatalf("认证结果不对: user=%+v tok=%+v", user, got)
	}
	if _, _, err := svc.Authenticate("lp_" + strings.Repeat("0", 48)); err == nil {
		t.Fatal("伪造 token 应认证失败")
	}

	// admin 也只管自己的:看不到 alice 的,也吊销不了。
	items, err := svc.List(admin)
	if err != nil || len(items) != 0 {
		t.Fatalf("admin 列表应为空: %v %v", items, err)
	}
	if err := svc.Revoke(admin, tok.ID); err == nil {
		t.Fatal("admin 不应能吊销他人 token")
	}
	if err := svc.Revoke(alice, tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(plain); err == nil {
		t.Fatal("吊销后应认证失败")
	}
}

func TestApiTokenValidationAndExpiry(t *testing.T) {
	svc, _, alice := newApiTokenTest(t)
	if _, _, err := svc.Create(alice, "", "read", false, nil); err == nil {
		t.Fatal("空名称应报错")
	}
	if _, _, err := svc.Create(alice, "x", "admin", false, nil); err == nil {
		t.Fatal("非法 scope 应报错")
	}
	zero := 0
	if _, _, err := svc.Create(alice, "x", "read", false, &zero); err == nil {
		t.Fatal("expiresInDays=0 应报错")
	}
	// 缺省 scope=read。
	tok, plain, err := svc.Create(alice, "ro", "", false, nil)
	if err != nil || tok.Scope != model.TokenScopeRead {
		t.Fatalf("缺省 scope 应为 read: %+v %v", tok, err)
	}
	// 手工拨过期。
	past := time.Now().Add(-time.Hour)
	if err := svc.db.Model(&model.ApiToken{}).Where("id = ?", tok.ID).Update("expires_at", past).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(plain); err == nil {
		t.Fatal("过期 token 应认证失败")
	}
	// 用户禁用后 token 立即失效。
	_, plain2, err := svc.Create(alice, "w", "write", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.db.Model(&model.User{}).Where("id = ?", alice.ID).
		Update("status", model.UserStatusDisabled).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(plain2); err == nil {
		t.Fatal("禁用用户的 token 应认证失败")
	}
}

func TestApprovalLifecycle(t *testing.T) {
	svc, admin, alice := newApiTokenTest(t)
	a := &model.PendingApproval{
		UserID: alice.ID, TokenID: 1, TokenName: "agent", Method: "POST",
		Path: "/api/v1/crons", Body: "{}", Source: model.SourceMCP,
	}
	if err := svc.CreateApproval(a); err != nil {
		t.Fatal(err)
	}
	if a.Status != model.ApprovalStatusPending {
		t.Fatalf("初始状态应 pending: %s", a.Status)
	}
	// alice 看得到自己的,admin 看全部,他人(用 admin 冒充普通用户查)看不到。
	if items, _ := svc.ListApprovals(alice, "pending"); len(items) != 1 {
		t.Fatalf("alice 应看到 1 条: %d", len(items))
	}
	if items, _ := svc.ListApprovals(admin, ""); len(items) != 1 {
		t.Fatalf("admin 应看到全部: %d", len(items))
	}
	other := &Viewer{ID: 999, Username: "bob"}
	if _, err := svc.GetApproval(other, a.ID); err == nil {
		t.Fatal("他人不应能取审批记录")
	}
	// 原子决定:第一次成功,第二次失败。
	ok, err := svc.DecideApproval(a.ID, model.ApprovalStatusApproved)
	if err != nil || !ok {
		t.Fatalf("首次批准应成功: %v %v", ok, err)
	}
	ok, _ = svc.DecideApproval(a.ID, model.ApprovalStatusRejected)
	if ok {
		t.Fatal("重复决定应失败")
	}
	if err := svc.CompleteApproval(a.ID, 201, strings.Repeat("x", ApprovalResultMax+100)); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetApprovalByID(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.ApprovalStatusExecuted || got.ResultStatus != 201 ||
		len(got.ResultBody) != ApprovalResultMax || got.ExecutedAt == nil || got.DecidedAt == nil {
		t.Fatalf("执行回写不对: %+v", got)
	}
}
