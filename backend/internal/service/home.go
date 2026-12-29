package service

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"litepanel/internal/config"
	"litepanel/internal/model"
)

// 每用户真实家目录模型:/home/<username>(基址 cfg.HomeBase 可覆盖),
// 站点默认根 /home/<username>/www/<主域名>,应用/日志落 ~/apps、~/logs。
// 创建面板用户时同步建真实系统用户(uid/gid=100000+面板ID,与降权身份一致,
// shell nologin、不设密码、不给 SSH 登录);旧 <DataDir>/wwwroot/<username>
// 在启动时自动迁移进家目录。管理员同样有家目录与系统用户。

// usernameRe 新建用户名格式:小写字母/下划线开头,字母数字下划线连字符,3-32 字符。
var usernameRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{2,31}$`)

// reservedUsernames 系统保留名黑名单(与系统账号/服务撞名一律拒绝新建)。
// admin 不在内:面板默认管理员,创建系统用户前查冲突即可。
var reservedUsernames = map[string]bool{
	"root": true, "www-data": true, "nginx": true, "mysql": true,
	"postgres": true, "redis": true, "docker": true, "nobody": true,
	"daemon": true, "bin": true, "sys": true, "sync": true, "games": true,
	"man": true, "lp": true, "mail": true, "news": true, "uucp": true,
	"proxy": true, "backup": true, "list": true, "irc": true, "gnats": true,
	"systemd-network": true, "systemd-resolve": true, "systemd-timesync": true,
	"messagebus": true, "sshd": true, "ftp": true, "www": true, "git": true,
	"ubuntu": true, "debian": true, "centos": true, "nfsnobody": true,
	"polkitd": true, "usbmux": true, "avahi": true, "colord": true,
	"pulse": true, "gdm": true, "sddm": true, "lightdm": true,
}

// ValidateUsername 新建用户(setup/管理员创建)用户名校验:格式白名单+保留名。
func ValidateUsername(username string) error {
	if !usernameRe.MatchString(username) {
		return Errf(400, "用户名需 3-32 字符,小写字母或下划线开头,仅含小写字母、数字、下划线、连字符")
	}
	if reservedUsernames[username] {
		return Errf(400, "用户名 %s 为系统保留名,请换一个", username)
	}
	return nil
}

// safeHomeSegment 存量用户名能否安全用作家目录段(防路径穿越):
// 新格式必然安全;旧格式(如大写)只要是单段且非 . / .. 也可落目录,
// 只是不建系统用户。不安全段返回 false,迁移与建目录跳过并记日志,不锁登录。
func safeHomeSegment(username string) bool {
	if username == "" || username == "." || username == ".." {
		return false
	}
	return !strings.ContainsAny(username, "/\\") && !strings.ContainsRune(username, 0)
}

// UserHomeDir 用户真实家目录 <homeBase>/<username>。
func UserHomeDir(homeBase, username string) string {
	return filepath.Join(homeBase, username)
}

// UserWWWDir 站点默认根基址 <homeBase>/<username>/www。
func UserWWWDir(homeBase, username string) string {
	return filepath.Join(homeBase, username, "www")
}

// homeBaseOf 配置缺失时回退 /home(root)或相对 home(非 root 开发)。
func homeBaseOf(cfg *config.Config) string {
	if cfg != nil && cfg.HomeBase != "" {
		return cfg.HomeBase
	}
	if cfg != nil && cfg.DataDir != "" {
		// 手工构造配置(测试/嵌入)未填 HomeBase:回退数据目录内,不碰真实 /home
		return filepath.Join(cfg.DataDir, "home")
	}
	if os.Geteuid() == 0 {
		return "/home"
	}
	return "home"
}

// 系统用户操作的可注入钩子(测试替换,避免真改系统账号)。
var (
	sysGeteuid     = os.Geteuid
	sysLookupUser  = user.Lookup
	sysLookupGroup = user.LookupGroup
	sysLookupID    = user.LookupId
	sysRunCmd      = func(name string, args ...string) error {
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
		return nil
	}
)

// nologinShell 本机 nologin shell 路径,找不到回退 /bin/false。
func nologinShell() string {
	for _, p := range []string{"/usr/sbin/nologin", "/sbin/nologin", "/usr/bin/nologin"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "/bin/false"
}

// EnsureSystemUser 幂等同步真实系统用户:uid/gid=100000+面板ID,home 为家目录,
// shell nologin、不设密码。非 root 面板(开发环境)跳过;存量用户名不符合新格式
// 跳过(只建目录);同名系统用户 uid 不符、或 uid 被他人占用 → 报错不覆盖。
func EnsureSystemUser(u *model.User, homeBase string) error {
	if u == nil || sysGeteuid() != 0 {
		return nil
	}
	if homeBase != "/home" {
		// 自定义家目录基址(开发/测试)只建目录,不动系统账号
		return nil
	}
	if ValidateUsername(u.Username) != nil {
		log.Printf("[litepanel] 用户 %s 不符合新用户名格式,跳过系统用户同步(家目录照常)", u.Username)
		return nil
	}
	uid := PanelUID(u.ID)
	uidStr := strconv.FormatUint(uint64(uid), 10)
	home := UserHomeDir(homeBase, u.Username)
	shell := nologinShell()

	if existing, err := sysLookupUser(u.Username); err == nil {
		if existing.Uid != uidStr || existing.Gid != uidStr {
			return fmt.Errorf("系统用户 %s 已存在但 uid/gid=%s/%s 与面板映射 %s 不符,拒绝覆盖", u.Username, existing.Uid, existing.Gid, uidStr)
		}
		// 已存在且身份一致:校正 home/shell 后幂等返回
		if existing.HomeDir != home {
			if err := sysRunCmd("usermod", "-d", home, u.Username); err != nil {
				return err
			}
		}
		return sysRunCmd("usermod", "-s", shell, u.Username)
	}
	if other, err := sysLookupID(uidStr); err == nil && other.Username != u.Username {
		return fmt.Errorf("uid %s 已被系统用户 %s 占用,拒绝为面板用户 %s 建系统用户", uidStr, other.Username, u.Username)
	}
	// 同名组:不存在则建;存在但 gid 不符报错
	if grp, err := sysLookupGroup(u.Username); err == nil {
		if grp.Gid != uidStr {
			return fmt.Errorf("系统组 %s 已存在但 gid=%s 与面板映射 %s 不符,拒绝覆盖", u.Username, grp.Gid, uidStr)
		}
	} else if err := sysRunCmd("groupadd", "-g", uidStr, u.Username); err != nil {
		return err
	}
	// -M 不自动建家目录(面板统一建并设权限);不设密码即锁定,无 SSH 登录
	return sysRunCmd("useradd", "-u", uidStr, "-g", uidStr, "-d", home, "-s", shell, "-M", u.Username)
}

// RemoveSystemUser 删除面板用户时同步删系统用户(不删家目录,目录由调用方处置)。
// 非 root 跳过;系统用户不存在视为已清理;uid 与面板映射不符时拒绝删除(防误删系统账号)。
func RemoveSystemUser(u *model.User) error {
	if u == nil || sysGeteuid() != 0 {
		return nil
	}
	existing, err := sysLookupUser(u.Username)
	if err != nil {
		return nil // 不存在,已清理
	}
	uidStr := strconv.FormatUint(uint64(PanelUID(u.ID)), 10)
	if existing.Uid != uidStr {
		return fmt.Errorf("系统用户 %s 的 uid=%s 与面板映射 %s 不符,拒绝删除", u.Username, existing.Uid, uidStr)
	}
	if err := sysRunCmd("userdel", u.Username); err != nil {
		return err
	}
	// 主组通常随 userdel 一并删除;残留同名组且 gid 吻合时补删,失败不阻断
	if grp, err := sysLookupGroup(u.Username); err == nil && grp.Gid == uidStr {
		_ = sysRunCmd("groupdel", u.Username)
	}
	return nil
}

// EnsureUserHome 幂等建家目录结构并设权限/属主:
// 家目录 0711(他人不可读、Nginx worker 可穿越),www 0755(nginx 可读),
// apps/logs 0700。属主为本人映射 uid/gid(root 面板时)。
func EnsureUserHome(u *model.User, homeBase string) error {
	if u == nil || !safeHomeSegment(u.Username) {
		return fmt.Errorf("用户名 %q 不能用作家目录", usernameOf(u))
	}
	home := UserHomeDir(homeBase, u.Username)
	for _, sub := range []struct {
		path string
		perm os.FileMode
	}{
		{home, 0o711},
		{filepath.Join(home, "www"), 0o755},
		{filepath.Join(home, "apps"), 0o700},
		{filepath.Join(home, "logs"), 0o700},
	} {
		if err := os.MkdirAll(sub.path, sub.perm); err != nil {
			return fmt.Errorf("创建目录 %s 失败: %w", sub.path, err)
		}
		// MkdirAll 不改已存在目录权限,显式校正(家目录 711 是 nginx 穿越前提)
		_ = os.Chmod(sub.path, sub.perm)
		if sysGeteuid() == 0 {
			uid := int(PanelUID(u.ID))
			_ = os.Lchown(sub.path, uid, uid)
		}
	}
	return nil
}

func usernameOf(u *model.User) string {
	if u == nil {
		return ""
	}
	return u.Username
}

// ProvisionUser 创建/启动补建统一入口:系统用户 + 家目录。任一失败返回错误。
func ProvisionUser(u *model.User, homeBase string) error {
	if homeBase == "" {
		homeBase = homeBaseOf(nil)
	}
	if err := EnsureSystemUser(u, homeBase); err != nil {
		return err
	}
	return EnsureUserHome(u, homeBase)
}

// EnsureAllUserHomes 启动时对全部存量用户:迁移旧目录 → 补建系统用户与家目录。
// 单个用户失败只记日志不阻断面板启动(登录不受影响),下次启动重试。
func EnsureAllUserHomes(db *gorm.DB, cfg *config.Config) {
	if db == nil || cfg == nil {
		return
	}
	var users []model.User
	if err := db.Order("id ASC").Find(&users).Error; err != nil {
		log.Printf("[litepanel] 家目录补建:查询用户失败: %v", err)
		return
	}
	for i := range users {
		u := &users[i]
		if err := MigrateLegacyUserHome(db, cfg, u); err != nil {
			log.Printf("[litepanel] 用户 %s 旧目录迁移失败(下次启动重试): %v", u.Username, err)
		}
		if err := ProvisionUser(u, cfg.HomeBase); err != nil {
			log.Printf("[litepanel] 用户 %s 系统用户/家目录补建失败: %v", u.Username, err)
		}
	}
}

// MigrateLegacyUserHome 把旧 <LegacyWWWRoot>/<username> 迁入真实家目录,
// 并改写 DB 中指向旧目录的绝对路径。幂等:旧目录不存在时仍改写 DB 引用
// (覆盖"文件已迁、DB 未改"的中间态);迁移失败保留旧目录可重试,不丢数据。
func MigrateLegacyUserHome(db *gorm.DB, cfg *config.Config, u *model.User) error {
	if u == nil || cfg == nil || !safeHomeSegment(u.Username) {
		return nil
	}
	legacy := filepath.Join(cfg.LegacyWWWRoot, u.Username)
	home := UserHomeDir(cfg.HomeBase, u.Username)
	if filepath.Clean(legacy) == filepath.Clean(home) {
		return nil
	}
	if info, err := os.Stat(legacy); err == nil && info.IsDir() {
		if err := moveTreeMerge(legacy, home); err != nil {
			return err
		}
		// 迁完清理旧空目录;仍有残留(冲突文件)时保留并报错提示
		if err := os.Remove(legacy); err != nil {
			if entries, rerr := os.ReadDir(legacy); rerr == nil && len(entries) > 0 {
				return fmt.Errorf("旧目录 %s 仍有 %d 项未迁(目标冲突),已保留", legacy, len(entries))
			}
		}
		log.Printf("[litepanel] 用户 %s 目录已迁移 %s → %s", u.Username, legacy, home)
	}
	return rewriteLegacyPaths(db, u, legacy, home)
}

// moveTreeMerge 把 src 内容并入 dst:同盘 rename,跨盘拷贝后删源;
// 两边同名目录递归合并,同名文件冲突报错保留源文件。
func moveTreeMerge(src, dst string) error {
	if err := os.MkdirAll(dst, 0o711); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	var firstErr error
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if err := moveEntry(s, d); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func moveEntry(src, dst string) error {
	srcInfo, err := os.Lstat(src)
	if err != nil {
		return err
	}
	dstInfo, dstErr := os.Lstat(dst)
	if dstErr == nil {
		if srcInfo.IsDir() && dstInfo.IsDir() {
			if err := moveTreeMerge(src, dst); err != nil {
				return err
			}
			return os.Remove(src)
		}
		return fmt.Errorf("目标已存在,保留源文件: %s → %s", src, dst)
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// 跨盘或 rename 失败:拷贝校验后删源
	if err := copyTree(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

// copyTree 递归拷贝(保留权限与符号链接,属主由后续 EnsureUserHome/chown 校正)。
func copyTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	case info.IsDir():
		if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	default:
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
}

// rewritePathPrefix 路径等于旧基址或位于其下时换成新基址,否则原样。
func rewritePathPrefix(p, oldBase, newBase string) string {
	if p == "" {
		return p
	}
	clean := filepath.Clean(p)
	if clean == oldBase {
		return newBase
	}
	if strings.HasPrefix(clean, oldBase+string(filepath.Separator)) {
		return filepath.Join(newBase, strings.TrimPrefix(clean, oldBase+string(filepath.Separator)))
	}
	return p
}

// rewriteLegacyPaths 改写 DB 里该用户指向旧目录的绝对路径引用:
// 站点 root/cert/key、应用 workdir/venv/envFile/volumes、计划任务命令文本、回收站原路径。
func rewriteLegacyPaths(db *gorm.DB, u *model.User, legacy, home string) error {
	if db == nil {
		return nil
	}
	var sites []model.Site
	if err := db.Where("user_id = ?", u.ID).Find(&sites).Error; err == nil {
		for i := range sites {
			s := &sites[i]
			root := rewritePathPrefix(s.Root, legacy, home)
			cert := rewritePathPrefix(s.CertPath, legacy, home)
			key := rewritePathPrefix(s.KeyPath, legacy, home)
			if root != s.Root || cert != s.CertPath || key != s.KeyPath {
				s.Root, s.CertPath, s.KeyPath = root, cert, key
				db.Save(s)
			}
		}
	}
	var apps []model.App
	if err := db.Where("user_id = ?", u.ID).Find(&apps).Error; err == nil {
		for i := range apps {
			a := &apps[i]
			workdir := rewritePathPrefix(a.Workdir, legacy, home)
			venv := rewritePathPrefix(a.VenvPath, legacy, home)
			envFile := rewritePathPrefix(a.EnvFile, legacy, home)
			volumes := make([]model.VolumeMapping, len(a.Volumes))
			volChanged := false
			for j, v := range a.Volumes {
				volumes[j] = v
				volumes[j].Host = rewritePathPrefix(v.Host, legacy, home)
				if volumes[j].Host != v.Host {
					volChanged = true
				}
			}
			if workdir != a.Workdir || venv != a.VenvPath || envFile != a.EnvFile || volChanged {
				a.Workdir, a.VenvPath, a.EnvFile, a.Volumes = workdir, venv, envFile, volumes
				db.Save(a)
			}
		}
	}
	var crons []model.CronJob
	if err := db.Where("user_id = ?", u.ID).Find(&crons).Error; err == nil {
		for i := range crons {
			c := &crons[i]
			if strings.Contains(c.Command, legacy) {
				db.Model(c).Update("command", strings.ReplaceAll(c.Command, legacy, home))
			}
		}
	}
	var trash []model.FileTrashItem
	if err := db.Where("user_id = ?", u.ID).Find(&trash).Error; err == nil {
		for i := range trash {
			t := &trash[i]
			orig := rewritePathPrefix(t.OrigPath, legacy, home)
			view := rewritePathPrefix(t.OrigPathView, legacy, home)
			if orig != t.OrigPath || view != t.OrigPathView {
				t.OrigPath, t.OrigPathView = orig, view
				db.Save(t)
			}
		}
	}
	return nil
}

// DeleteUserHomeData 删用户时清理家目录(现有语义:名下有应用/站点先拒绝删除,
// 故到这里只剩家目录本身)。目录不存在视为已清理;路径不安全段跳过。
func DeleteUserHomeData(u *model.User, homeBase string) error {
	if homeBase == "" {
		homeBase = homeBaseOf(nil)
	}
	if u == nil || !safeHomeSegment(u.Username) {
		return nil
	}
	home := UserHomeDir(homeBase, u.Username)
	if filepath.Clean(home) == filepath.Clean(homeBase) {
		return errors.New("家目录路径异常,拒绝删除")
	}
	return os.RemoveAll(home)
}
