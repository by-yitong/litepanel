// FilesJail(v0.6):普通用户的文件管理器路径牢笼。
// 用户视角路径翻译到 <root> 内,响应路径回译回用户视角;穿越与符号链接逃逸拒绝。
// v0.7:支持额外挂载(被共享站点目录挂到 ~/​@shared/<owner>/<目录名>),
// 挂载内按各自 root 校验穿越与符号链接逃逸,可写性按挂载配置。
// 家目录视角:与终端 bubblewrap 一致,本人目录显示为 /home/<用户名>,
// 共享在 /home/<用户名>/@shared 下;旧视角(/、/@shared/...)仍兼容解析。
package service

import (
	"os"
	"path/filepath"
	"strings"
)

// jailMount 单个挂载:用户视角前缀 → 服务端 root(v0.7)。
type jailMount struct {
	prefix   string
	root     string
	writable bool
}

// FilesJail 把用户视角路径解析到 root 内;root 在首次使用时自动创建。
type FilesJail struct {
	root     string
	viewRoot string // 家目录视角前缀(/home/<用户名>);空 = 旧视角(根为 /)
	mounts   []jailMount
}

// NewFilesJail 创建牢笼并确保 root 存在。
func NewFilesJail(root string) (*FilesJail, error) {
	if err := os.MkdirAll(root, filesNewDirPerm); err != nil {
		return nil, Errf(500, "初始化用户目录失败: %v", err)
	}
	return &FilesJail{root: filepath.Clean(root)}, nil
}

// NewFilesJailHome 创建带家目录视角的牢笼:本人目录在文件管理器中显示为
// /home/<username>(与终端 bubblewrap 内 HOME 一致),共享挂载随之位于其下。
func NewFilesJailHome(root, username string) (*FilesJail, error) {
	j, err := NewFilesJail(root)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(root, 0o711) // 家目录:他人不可读,Nginx 可穿越
	if username != "" {
		j.viewRoot = "/home/" + username
	}
	return j, nil
}

// Root 牢笼根(服务端绝对路径)。
func (j *FilesJail) Root() string { return j.root }

// ViewRoot 家目录视角前缀;旧视角返回 "/"。
func (j *FilesJail) ViewRoot() string {
	if j.viewRoot == "" {
		return "/"
	}
	return j.viewRoot
}

// normalize 把用户视角路径归一到牢笼内相对视角(/、/x、/@shared/...):
// 家目录视角下仅接受 viewRoot 本身及其子路径;旧视角路径(/、/@shared/...)
// 兼容接受(旧书签/回收站记录);其余(/etc、/home/<他人> 等)拒绝。
func (j *FilesJail) normalize(p string) (string, bool) {
	if j.viewRoot == "" {
		return p, strings.HasPrefix(p, "/")
	}
	if p == j.viewRoot {
		return "/", true
	}
	if strings.HasPrefix(p, j.viewRoot+"/") {
		return strings.TrimPrefix(p, j.viewRoot), true
	}
	// 旧视角兼容:旧版根为本人目录,/x 即 ~/x(含 /@shared/...);
	// 仍落在牢笼内,不触达系统文件。唯独 /home/<他人> 与 /home 本身拒绝,
	// 避免与家目录视角混淆越界。
	if p == "/home" || strings.HasPrefix(p, "/home/") {
		return "", false
	}
	return p, true
}

// IsHomePath p 是否为家目录本身(列表时注入虚拟 @shared 入口用)。
func (j *FilesJail) IsHomePath(p string) bool {
	rel, ok := j.normalize(p)
	return ok && rel == "/"
}

// OwnsServerPath 服务端路径是否位于本人目录内(非共享挂载内)。
func (j *FilesJail) OwnsServerPath(p string) bool {
	clean := filepath.Clean(p)
	if !pathWithin(j.root, clean) {
		return false
	}
	for i := range j.mounts {
		if pathWithin(j.mounts[i].root, clean) {
			return false
		}
	}
	return true
}

// HasMounts 是否有共享挂载。
func (j *FilesJail) HasMounts() bool { return len(j.mounts) > 0 }

// VirtualList 虚拟目录列表:~/@shared → owner 列表,~/@shared/<owner> → 挂载名列表。
// 与终端里 bwrap 挂载出的目录层级一致;非虚拟路径返回 ok=false。
func (j *FilesJail) VirtualList(p string) ([]string, bool) {
	rel, ok := j.normalize(p)
	if !ok || len(j.mounts) == 0 {
		return nil, false
	}
	rel = strings.TrimSuffix(rel, "/")
	if rel == "/@shared" {
		seen := map[string]bool{}
		names := []string{}
		for _, m := range j.mounts {
			parts := strings.Split(strings.TrimPrefix(m.prefix, "/@shared/"), "/")
			if len(parts) >= 2 && !seen[parts[0]] {
				seen[parts[0]] = true
				names = append(names, parts[0])
			}
		}
		return names, true
	}
	if strings.HasPrefix(rel, "/@shared/") {
		owner := strings.TrimPrefix(rel, "/@shared/")
		if owner == "" || strings.Contains(owner, "/") {
			return nil, false
		}
		names := []string{}
		for _, m := range j.mounts {
			parts := strings.Split(strings.TrimPrefix(m.prefix, "/@shared/"), "/")
			if len(parts) >= 2 && parts[0] == owner {
				names = append(names, strings.Join(parts[1:], "/"))
			}
		}
		if len(names) > 0 {
			return names, true
		}
	}
	return nil, false
}

// Mount 追加挂载:prefix 形如 /@shared/alice/example.com;重复 prefix 忽略(首条生效)。
func (j *FilesJail) Mount(prefix, root string, writable bool) {
	prefix = filepath.Clean(prefix)
	for i := range j.mounts {
		if j.mounts[i].prefix == prefix {
			return
		}
	}
	j.mounts = append(j.mounts, jailMount{prefix: prefix, root: filepath.Clean(root), writable: writable})
}

// Writable 用户视角路径是否可写:挂载内按挂载配置;其余(自身 root 内)恒 true;
// 非绝对路径视为未匹配 → false。
func (j *FilesJail) Writable(p string) bool {
	rel, ok := j.normalize(p)
	if !ok {
		return false
	}
	if m, ok := j.matchMount(rel); ok {
		return m.writable
	}
	// 虚拟层级 ~/​@shared 与 ~/​@shared/<owner> 本身不可写(只能进挂载内操作)
	if rel == "/@shared" || (strings.HasPrefix(rel, "/@shared/") && !strings.Contains(strings.TrimPrefix(rel, "/@shared/"), "/")) {
		return false
	}
	return true
}

// Resolve 用户视角路径 → 服务端路径。p 必须以 / 开头;先按整段前缀匹配挂载
// (prefix 相等或 p 以 prefix+"/" 开头,以原始路径匹配,含未清理的 ../ 片段),
// 命中则 Clean 后落在该挂载 root 内且符号链接解析后仍须在其内;未命中走 root 自身逻辑,
// 否则 403。
func (j *FilesJail) Resolve(p string) (string, error) {
	if !strings.HasPrefix(p, "/") {
		return "", Errf(400, "路径必须以 / 开头")
	}
	rel, ok := j.normalize(p)
	if !ok {
		return "", Errf(403, "路径超出可用范围")
	}
	p = rel
	if m, ok := j.matchMount(p); ok {
		full := filepath.Join(m.root, strings.TrimPrefix(p, m.prefix))
		if !pathWithin(m.root, full) {
			return "", Errf(403, "路径超出可用范围")
		}
		if !evalWithin(m.root, full) {
			return "", Errf(403, "路径超出可用范围")
		}
		return full, nil
	}
	full := filepath.Join(j.root, p)
	if !pathWithin(j.root, full) {
		return "", Errf(403, "路径超出可用范围")
	}
	// 符号链接逃逸:对最深已存在路径做 EvalSymlinks,解析结果必须仍在 root 内
	if !evalWithin(j.root, full) {
		return "", Errf(403, "路径超出可用范围")
	}
	return full, nil
}

// Restore 服务端路径 → 用户视角路径:先遍历挂载(real 路径落在挂载 root 内 →
// prefix+"/"+rel),未命中再走 root 自身(root 自身为 "/")。
func (j *FilesJail) Restore(p string) string {
	legacy := j.restoreLegacy(p)
	if j.viewRoot == "" || !strings.HasPrefix(legacy, "/") {
		return legacy
	}
	if legacy == "/" {
		return j.viewRoot
	}
	return j.viewRoot + legacy
}

// restoreLegacy 服务端路径 → 牢笼内相对视角(/、/@shared/...)。
func (j *FilesJail) restoreLegacy(p string) string {
	clean := filepath.Clean(p)
	for i := range j.mounts {
		m := &j.mounts[i]
		if !pathWithin(m.root, clean) {
			continue
		}
		rel, err := filepath.Rel(m.root, clean)
		if err != nil {
			continue
		}
		if rel == "." {
			return m.prefix
		}
		return m.prefix + "/" + filepath.ToSlash(rel)
	}
	if clean == j.root {
		return "/"
	}
	if rel, err := filepath.Rel(j.root, clean); err == nil && !strings.HasPrefix(rel, "..") {
		return "/" + filepath.ToSlash(rel)
	}
	return p
}

// matchMount 按整段前缀匹配挂载(prefix 相等或 p 以 prefix+"/" 开头)。
func (j *FilesJail) matchMount(p string) (*jailMount, bool) {
	for i := range j.mounts {
		m := &j.mounts[i]
		if p == m.prefix || strings.HasPrefix(p, m.prefix+"/") {
			return m, true
		}
	}
	return nil, false
}

// pathWithin 路径是否在 root 内(相等也算)。
func pathWithin(root, p string) bool {
	clean := filepath.Clean(p)
	return clean == root || strings.HasPrefix(clean, root+string(filepath.Separator))
}

// evalWithin 对 full 的最深已存在路径做符号链接解析,结果必须仍在 root 内。
// 返回 false 表示逃逸;EvalSymlinks 失败(路径尚不存在等)按放行,与 v0.6 行为一致。
func evalWithin(root, full string) bool {
	probe := full
	for {
		if _, err := os.Lstat(probe); err == nil {
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	if resolved, err := filepath.EvalSymlinks(probe); err == nil {
		return pathWithin(root, resolved)
	}
	return true
}
