// FilesJail(v0.6):普通用户的文件管理器路径牢笼。
// 用户视角路径(/x)翻译到 <root>/x,响应路径回译回用户视角;穿越与符号链接逃逸拒绝。
// v0.7:支持额外挂载(被共享站点目录挂到 /@shared/<owner>/<目录名>),
// 挂载内按各自 root 校验穿越与符号链接逃逸,可写性按挂载配置。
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
	root   string
	mounts []jailMount
}

// NewFilesJail 创建牢笼并确保 root 存在。
func NewFilesJail(root string) (*FilesJail, error) {
	if err := os.MkdirAll(root, filesNewDirPerm); err != nil {
		return nil, Errf(500, "初始化用户目录失败: %v", err)
	}
	return &FilesJail{root: filepath.Clean(root)}, nil
}

// Root 牢笼根(服务端绝对路径)。
func (j *FilesJail) Root() string { return j.root }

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
	if m, ok := j.matchMount(p); ok {
		return m.writable
	}
	return strings.HasPrefix(p, "/")
}

// Resolve 用户视角路径 → 服务端路径。p 必须以 / 开头;先按整段前缀匹配挂载
// (prefix 相等或 p 以 prefix+"/" 开头,以原始路径匹配,含未清理的 ../ 片段),
// 命中则 Clean 后落在该挂载 root 内且符号链接解析后仍须在其内;未命中走 root 自身逻辑,
// 否则 403。
func (j *FilesJail) Resolve(p string) (string, error) {
	if !strings.HasPrefix(p, "/") {
		return "", Errf(400, "路径必须以 / 开头")
	}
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
