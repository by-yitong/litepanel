package service

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"gorm.io/gorm"

	"litepanel/internal/model"
)

// 普通用户运行身份:面板用户不是系统用户,映射到专属 uid/gid 段(100000+用户ID),
// 终端与普通用户创建的网站/本地应用默认以此身份运行,绝不以 root 运行。
// 管理员创建的应用保持可配置(RunUser),不受此映射强制。
const panelUIDBase = 100000

// PanelUID 面板用户 ID → 运行 uid/gid(同值)。
func PanelUID(userID uint) uint32 {
	return uint32(panelUIDBase + userID)
}

// ordinaryCredential 归属用户为普通用户且面板 root 时返回其映射身份凭据;
// 管理员/系统归属/非 root 面板返回 nil(保持面板进程身份)。
func ordinaryCredential(db *gorm.DB, ownerID uint) (*syscall.Credential, *model.User) {
	if ownerID == 0 || os.Geteuid() != 0 || db == nil {
		return nil, nil
	}
	var owner model.User
	if err := db.First(&owner, ownerID).Error; err != nil || owner.Role == model.RoleAdmin {
		return nil, nil
	}
	uid := PanelUID(ownerID)
	return &syscall.Credential{Uid: uid, Gid: uid}, &owner
}

// chownIfOwnHome dir 位于本人家目录内时递归同步属主(降权执行前保证可写);
// 家目录外不触碰,防把系统目录属主改掉。
func chownIfOwnHome(wwwRoot string, owner *model.User, dir string) {
	if owner == nil || dir == "" || wwwRoot == "" {
		return
	}
	home := filepath.Join(wwwRoot, owner.Username)
	clean := filepath.Clean(dir)
	if clean == home || strings.HasPrefix(clean, home+string(filepath.Separator)) {
		uid := PanelUID(owner.ID)
		_ = chownTree(clean, uid, uid)
	}
}

// ChownOwnPaths 文件管理器落盘属主:普通用户写操作后,把本人目录内路径属主
// 交给其映射身份(共享目录内不抢属主);管理员(jail 为 nil)/非 root 面板跳过。
func ChownOwnPaths(jail *FilesJail, userID uint, paths ...string) {
	if jail == nil || userID == 0 || os.Geteuid() != 0 {
		return
	}
	uid := PanelUID(userID)
	for _, p := range paths {
		if jail.OwnsServerPath(p) {
			_ = chownTree(p, uid, uid)
		}
	}
}

// chownTree 递归把目录属主改为 uid/gid(不跟随符号链接,链接本身 Lchown)。
// 面板以 root 运行时调用,使降权后的终端/应用能写本人目录;非 root 时调用方跳过。
func chownTree(root string, uid, gid uint32) error {
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // 个别文件消失/无权不阻断整体
		}
		_ = os.Lchown(path, int(uid), int(gid))
		return nil
	})
}

// ensureOrdinaryOwnership root 面板下把本人目录属主交给映射身份,并给可写共享
// 目录加 ACL(共享者 uid rwx + 目录默认 ACL),使降权后共享只读/可写语义不变。
func ensureOrdinaryOwnership(home string, uid uint32, shared []SharedSiteMount) {
	if os.Geteuid() != 0 {
		return
	}
	_ = chownTree(home, uid, uid)
	for _, m := range shared {
		if m.Writable && m.Root != "" {
			grantACLTree(m.Root, uid)
		}
	}
}

// grantACLTree 给目录树加 POSIX ACL:指定 uid rwx;目录另加默认 ACL 使新建文件继承。
func grantACLTree(root string, uid uint32) {
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		perm := uint16(6) // rw-
		if info.IsDir() || info.Mode()&0o111 != 0 {
			perm = 7 // rwx
		}
		setACLUser(path, "system.posix_acl_access", uid, perm)
		if info.IsDir() {
			setACLUser(path, "system.posix_acl_default", uid, 7)
		}
		return nil
	})
}

// POSIX ACL xattr 格式:u32 version=2;条目 {u16 tag, u16 perm, u32 id}。
const (
	aclUserObj  = 0x01
	aclUser     = 0x02
	aclGroupObj = 0x04
	aclMask     = 0x10
	aclOther    = 0x20
)

// setACLUser 在已有 ACL 基础上增改指定 uid 条目并放开 mask;无 ACL 时按文件
// 当前权限位构造基础条目。失败静默(文件系统不支持 ACL 时降级为原权限语义)。
func setACLUser(path, attr string, uid uint32, perm uint16) {
	type entry struct {
		tag, perm uint16
		id        uint32
	}
	var entries []entry
	buf := make([]byte, 4096)
	if n, err := syscall.Getxattr(path, attr, buf); err == nil && n >= 4 {
		for off := 4; off+8 <= n; off += 8 {
			entries = append(entries, entry{
				tag:  binary.LittleEndian.Uint16(buf[off:]),
				perm: binary.LittleEndian.Uint16(buf[off+2:]),
				id:   binary.LittleEndian.Uint32(buf[off+4:]),
			})
		}
	}
	if len(entries) == 0 {
		info, err := os.Stat(path)
		if err != nil {
			return
		}
		mode := uint16(info.Mode().Perm())
		entries = []entry{
			{aclUserObj, mode >> 6 & 7, 0xffffffff},
			{aclGroupObj, mode >> 3 & 7, 0xffffffff},
			{aclOther, mode & 7, 0xffffffff},
		}
	}
	found, hasMask := false, false
	for i := range entries {
		if entries[i].tag == aclUser && entries[i].id == uid {
			entries[i].perm = perm
			found = true
		}
		if entries[i].tag == aclMask {
			entries[i].perm = 7
			hasMask = true
		}
	}
	if !found {
		entries = append(entries, entry{aclUser, perm, uid})
	}
	if !hasMask {
		entries = append(entries, entry{aclMask, 7, 0xffffffff})
	}
	// ACL 条目须按 tag 排序:USER_OBJ, USER..., GROUP_OBJ, GROUP..., MASK, OTHER
	order := map[uint16]int{aclUserObj: 0, aclUser: 1, aclGroupObj: 2, 0x08: 3, aclMask: 4, aclOther: 5}
	for i := 1; i < len(entries); i++ {
		for j := i; j > 0 && order[entries[j].tag] < order[entries[j-1].tag]; j-- {
			entries[j], entries[j-1] = entries[j-1], entries[j]
		}
	}
	out := make([]byte, 4+8*len(entries))
	binary.LittleEndian.PutUint32(out, 2)
	for i, e := range entries {
		binary.LittleEndian.PutUint16(out[4+i*8:], e.tag)
		binary.LittleEndian.PutUint16(out[4+i*8+2:], e.perm)
		binary.LittleEndian.PutUint32(out[4+i*8+4:], e.id)
	}
	_ = syscall.Setxattr(path, attr, out, 0)
}
