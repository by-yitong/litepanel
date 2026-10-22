package service

import (
	"path/filepath"
	"testing"

	"litepanel/internal/model"
)

// newTestShareService 独立临时库的共享服务 + 预置用户(admin/alice/bob/carol)。
func newTestShareService(t *testing.T) (*ShareService, map[string]*Viewer) {
	t.Helper()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); sqlDB.Close() })
	viewers := map[string]*Viewer{}
	for i, name := range []string{"admin", "alice", "bob", "carol"} {
		role := model.RoleUser
		if name == "admin" {
			role = model.RoleAdmin
		}
		user := &model.User{Username: name, Password: "x", Role: role, Status: model.UserStatusEnabled}
		if err := db.Create(user).Error; err != nil {
			t.Fatalf("造用户 %s 失败: %v", name, err)
		}
		viewers[name] = &Viewer{ID: user.ID, Username: name, Role: role, IsAdmin: role == model.RoleAdmin}
		if i == 0 {
			viewers["__id"] = nil // 占位,避免误用
		}
	}
	return &ShareService{DB: db}, viewers
}

// mustGrant 直接落一条授权(测试铺底)。
func mustGrant(t *testing.T, s *ShareService, targetType string, targetUserID uint, rtype, key, perms string) {
	t.Helper()
	grant := &model.ShareGrant{
		TargetType: targetType, TargetUserID: targetUserID,
		ResourceType: rtype, ResourceKey: key, OwnerUserID: 1, Perms: perms,
	}
	if err := s.Upsert(grant); err != nil {
		t.Fatalf("造授权失败: %v", err)
	}
}

// TestSharePermFor user/all/并集/未命中四种场景;命中任意授权即 View=true。
func TestSharePermFor(t *testing.T) {
	s, viewers := newTestShareService(t)
	bob, carol := viewers["bob"], viewers["carol"]

	mustGrant(t, s, model.ShareTypeUser, bob.ID, model.ShareResSite, "5", "view,manage")
	mustGrant(t, s, model.ShareTypeAll, 0, model.ShareResSite, "5", "view,delete")
	mustGrant(t, s, model.ShareTypeUser, bob.ID, model.ShareResContainer, "a1b2c3", "view")

	// user + all 两条命中 → 并集 view/manage/delete
	if p := s.PermFor(bob, model.ShareResSite, "5"); !p.View || !p.Manage || !p.Delete {
		t.Fatalf("bob 对 site:5 应为全权限并集: %+v", p)
	}
	// 仅 all 命中 → view+delete,无 manage
	if p := s.PermFor(carol, model.ShareResSite, "5"); !p.View || p.Manage || !p.Delete {
		t.Fatalf("carol 对 site:5 应为 view+delete: %+v", p)
	}
	// 容器授权(user)
	if p := s.PermFor(bob, model.ShareResContainer, "a1b2c3"); !p.View || p.Manage || p.Delete {
		t.Fatalf("bob 对 container:a1b2c3 应仅 view: %+v", p)
	}
	// 未命中
	if p := s.PermFor(carol, model.ShareResSite, "6"); p.View || p.Manage || p.Delete {
		t.Fatalf("未命中应零权限: %+v", p)
	}
	// nil viewer 不命中(all 的 target_user_id=0 但 target_type 恒 'all' 才生效,
	// nil viewer id=0 与 all 条件叠加——all 本就对所有人生效,故 all 授权对 nil viewer 也命中)
	if p := s.PermFor(nil, model.ShareResSite, "5"); !p.View {
		t.Fatalf("all 授权对任意 viewer 生效: %+v", p)
	}
}

// TestSharePermIndex viewer 全量授权索引;admin 返回空 map。
func TestSharePermIndex(t *testing.T) {
	s, viewers := newTestShareService(t)
	bob := viewers["bob"]

	mustGrant(t, s, model.ShareTypeUser, bob.ID, model.ShareResSite, "5", "view,manage")
	mustGrant(t, s, model.ShareTypeAll, 0, model.ShareResContainer, "a1b2c3", "view,delete")
	mustGrant(t, s, model.ShareTypeUser, bob.ID, model.ShareResSite, "5", "view,delete") // 同 key upsert 覆盖前值

	index := s.PermIndex(bob)
	if len(index) != 2 {
		t.Fatalf("bob 索引应有 2 项: %+v", index)
	}
	// site:5 的 user 授权被 upsert 覆盖为 view,delete(同唯一键不并集,以最后一次为准)
	if p := index["site:5"]; !p.View || p.Manage || !p.Delete {
		t.Fatalf("site:5 应为覆盖后的 view+delete: %+v", p)
	}
	if p := index["container:a1b2c3"]; !p.View || !p.Delete || p.Manage {
		t.Fatalf("container:a1b2c3 应为 view+delete: %+v", p)
	}

	// admin 走旁路返回空 map
	if index := s.PermIndex(viewers["admin"]); len(index) != 0 {
		t.Fatalf("admin 索引应为空: %+v", index)
	}
}

// TestShareNormalizePerms 合法/去重排序/空/非法值。
func TestShareNormalizePerms(t *testing.T) {
	if got, err := NormalizeSharePerms([]string{"manage", "view"}); err != nil || len(got) != 2 || got[0] != "view" || got[1] != "manage" {
		t.Fatalf("规范排序不符: %v %v", got, err)
	}
	if got, err := NormalizeSharePerms([]string{"delete", "view", "delete", "manage", "view"}); err != nil || len(got) != 3 {
		t.Fatalf("去重排序不符: %v %v", got, err)
	}
	if _, err := NormalizeSharePerms(nil); err == nil {
		t.Fatal("空 perms 应报错")
	}
	if _, err := NormalizeSharePerms([]string{"view", "root"}); err == nil {
		t.Fatal("非法值应报错")
	}
}

// TestShareUpsert 建新与更新回填 ID;ListGrants 填充用户名。
func TestShareUpsert(t *testing.T) {
	s, viewers := newTestShareService(t)
	bob := viewers["bob"]

	grant := &model.ShareGrant{
		TargetType: model.ShareTypeUser, TargetUserID: bob.ID,
		ResourceType: model.ShareResSite, ResourceKey: "9", OwnerUserID: 2, Perms: "view",
	}
	if err := s.Upsert(grant); err != nil {
		t.Fatalf("创建授权失败: %v", err)
	}
	firstID := grant.ID

	// 同键再次 Upsert → 更新 Perms 并回填 ID,不新建行
	grant2 := &model.ShareGrant{
		TargetType: model.ShareTypeUser, TargetUserID: bob.ID,
		ResourceType: model.ShareResSite, ResourceKey: "9", OwnerUserID: 2, Perms: "view,manage,delete",
	}
	if err := s.Upsert(grant2); err != nil {
		t.Fatalf("更新授权失败: %v", err)
	}
	if grant2.ID != firstID {
		t.Fatalf("upsert 应回填原 ID: got %d want %d", grant2.ID, firstID)
	}
	grants, err := s.ListGrants(model.ShareResSite, "9")
	if err != nil || len(grants) != 1 {
		t.Fatalf("应仍只有 1 条授权: %v %v", grants, err)
	}
	if grants[0].Perms != "view,manage,delete" {
		t.Fatalf("perms 应已更新: %s", grants[0].Perms)
	}
	if grants[0].TargetUsername != "bob" {
		t.Fatalf("targetUsername 应填充: %q", grants[0].TargetUsername)
	}

	// 空结果返回 [] 非 nil
	empty, err := s.ListGrants(model.ShareResSite, "404")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("空授权应返回 []: %v %v", empty, err)
	}
}

// TestSharedMountPrefix 挂载前缀唯一实现:/@shared/<owner>/<根目录名>。
func TestSharedMountPrefix(t *testing.T) {
	if got := SharedMountPrefix("alice", "/srv/www/alice/example.com"); got != "/@shared/alice/example.com" {
		t.Fatalf("挂载前缀不符: %s", got)
	}
}
