package service

// 文件管理器服务:全部为本地文件系统操作,无状态。
// 契约见 docs/plan-six-features.md 第 1 节。
// 并行开发约定:包级符号一律以 files 前缀命名(或挂在 FilesService 上)。

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	filesMaxTextSize        = 2 << 20            // 文本文件读写上限 2MB
	filesSearchTimeout      = 5 * time.Second    // 搜索超时
	filesSearchDefaultLimit = 200                // 搜索默认条数
	filesSearchMaxLimit     = 1000               // 搜索条数上限
	filesNewFilePerm        = os.FileMode(0o644) // 新建文件默认权限
	filesNewDirPerm         = os.FileMode(0o755) // 新建目录默认权限
)

// filesProtectedPrefixes 写操作禁区前缀(/proc /sys /dev)。
var filesProtectedPrefixes = []string{"/proc", "/sys", "/dev"}

// filesRenameFunc os.Rename 的可注入包装(测试模拟跨设备 EXDEV)。
var filesRenameFunc = os.Rename

// FilesService 文件管理器服务(无状态)。
type FilesService struct{}

// NewFilesService 构造文件管理器服务。
func NewFilesService() *FilesService { return &FilesService{} }

// FilesEntry 目录条目。
type FilesEntry struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	IsDir   bool   `json:"isDir"`
	Mode    string `json:"mode"`
	ModTime string `json:"modTime"`
}

// FilesListResult 目录列表结果。
type FilesListResult struct {
	Path    string       `json:"path"`
	Entries []FilesEntry `json:"entries"`
}

// FilesContentResult 文本文件读取结果(binary 恒为 false,二进制文件直接 400)。
type FilesContentResult struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Content string `json:"content"`
	Binary  bool   `json:"binary"`
}

// FilesSearchEntry 搜索结果条目。
type FilesSearchEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	IsDir bool   `json:"isDir"`
}

// ---------- 内部工具 ----------

// filesCheckAbs 校验路径为绝对路径,返回清理后的路径。
func filesCheckAbs(p string) (string, error) {
	if p == "" || !strings.HasPrefix(p, "/") {
		return "", Errf(http.StatusBadRequest, "路径必须以 / 开头: %q", p)
	}
	return filepath.Clean(p), nil
}

// filesCheckWritable 写操作路径校验:必须绝对路径,且不允许落在 /proc /sys /dev 下。
func filesCheckWritable(p string) (string, error) {
	clean, err := filesCheckAbs(p)
	if err != nil {
		return "", err
	}
	for _, prefix := range filesProtectedPrefixes {
		if clean == prefix || strings.HasPrefix(clean, prefix+"/") {
			return "", Errf(http.StatusBadRequest, "禁止对系统目录执行写操作: %s", prefix)
		}
	}
	return clean, nil
}

// filesStat stat 并映射错误(不存在 → 404,其余 → 500)。
func filesStat(p string) (os.FileInfo, error) {
	info, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, Errf(http.StatusNotFound, "路径不存在: %s", p)
		}
		return nil, Errf(http.StatusInternalServerError, "访问路径失败: %v", err)
	}
	return info, nil
}

// filesParentExists 校验父目录存在且为目录。
func filesParentExists(p string) bool {
	info, err := os.Stat(filepath.Dir(p))
	return err == nil && info.IsDir()
}

// filesIsText 二进制检测:utf8.Valid 且不含 NUL 字节视为文本。
func filesIsText(data []byte) bool {
	return utf8.Valid(data) && !bytes.Contains(data, []byte{0})
}

// filesCopyFile 复制单个文件并保留权限。
func filesCopyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// filesCopyTree 递归复制:目录、常规文件、符号链接(保留源权限)。
func filesCopyTree(src, dst string) error {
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
		if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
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
			if err := filesCopyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	case info.Mode().IsRegular():
		if err := os.MkdirAll(filepath.Dir(dst), filesNewDirPerm); err != nil {
			return err
		}
		return filesCopyFile(src, dst, info.Mode().Perm())
	default:
		return nil // socket / fifo / device 跳过
	}
}

// filesWriteTar 把 root(文件或目录)写入 tar Writer,归档内根名为 filepath.Base(root)。
func filesWriteTar(tw *tar.Writer, root string) error {
	parent := filepath.Dir(root)
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(parent, p)
		if err != nil {
			return err
		}
		hdr := &tar.Header{Name: filepath.ToSlash(rel), ModTime: info.ModTime()}
		mode := info.Mode()
		switch {
		case mode&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = link
			hdr.Mode = int64(mode.Perm())
		case info.IsDir():
			hdr.Typeflag = tar.TypeDir
			hdr.Mode = int64(mode.Perm())
			hdr.Name += "/"
		case mode.IsRegular():
			hdr.Typeflag = tar.TypeReg
			hdr.Mode = int64(mode.Perm())
			hdr.Size = info.Size()
		default:
			return nil // socket / fifo / device 跳过
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
}

// filesArchiveTarget 校验压缩包内条目名(拒绝 ../ 穿越与绝对路径),返回解压目标全路径。
func filesArchiveTarget(dest, name string) (string, error) {
	name = strings.TrimSpace(filepath.ToSlash(name))
	if name == "" || strings.ContainsRune(name, 0) {
		return "", Errf(http.StatusBadRequest, "压缩包内含非法路径: %q", name)
	}
	cleaned := filepath.Clean(strings.TrimPrefix(name, "/"))
	if cleaned == "." {
		return dest, nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", Errf(http.StatusBadRequest, "压缩包内含非法路径(路径穿越): %q", name)
	}
	target := filepath.Join(dest, cleaned)
	if target != dest && !strings.HasPrefix(target, dest+string(filepath.Separator)) {
		return "", Errf(http.StatusBadRequest, "压缩包内含非法路径(路径穿越): %q", name)
	}
	return target, nil
}

// filesExtractTarGz 解压 tar.gz 到 dest(逐条目做穿越校验)。
func filesExtractTarGz(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return Errf(http.StatusBadRequest, "不是合法的 gzip/tar.gz 文件: %v", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return Errf(http.StatusBadRequest, "损坏的 tar.gz 文件: %v", err)
		}
		target, err := filesArchiveTarget(dest, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			perm := os.FileMode(hdr.Mode).Perm()
			if perm == 0 {
				perm = filesNewDirPerm
			}
			if err := os.MkdirAll(target, perm); err != nil {
				return err
			}
		case tar.TypeReg:
			perm := os.FileMode(hdr.Mode).Perm()
			if perm == 0 {
				perm = filesNewFilePerm
			}
			if err := os.MkdirAll(filepath.Dir(target), filesNewDirPerm); err != nil {
				return err
			}
			// 防预置符号链接劫持:目标已存在且不是常规文件时拒绝覆盖
			if info, err := os.Lstat(target); err == nil && !info.Mode().IsRegular() {
				return Errf(http.StatusBadRequest, "解压目标被非常规文件占用: %s", target)
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		default:
			// 符号链接/硬链接等特殊条目一律跳过:Linkname 可指向 dest 外任意路径,
			// 后续普通条目经由该链接即可写出 dest(安全审查 P0 修复)
		}
	}
}

// filesExtractZip 解压 zip 到 dest(逐条目做穿越校验)。
func filesExtractZip(src, dest string) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return Errf(http.StatusBadRequest, "不是合法的 zip 文件: %v", err)
	}
	defer zr.Close()
	for _, zf := range zr.File {
		target, err := filesArchiveTarget(dest, zf.Name)
		if err != nil {
			return err
		}
		info := zf.FileInfo()
		if info.IsDir() {
			perm := info.Mode().Perm()
			if perm == 0 {
				perm = filesNewDirPerm
			}
			if err := os.MkdirAll(target, perm); err != nil {
				return err
			}
			continue
		}
		perm := info.Mode().Perm()
		if perm == 0 {
			perm = filesNewFilePerm
		}
		if err := os.MkdirAll(filepath.Dir(target), filesNewDirPerm); err != nil {
			return err
		}
		// 防预置符号链接劫持(与 tar 分支同策略)
		if info, err := os.Lstat(target); err == nil && !info.Mode().IsRegular() {
			return Errf(http.StatusBadRequest, "解压目标被非常规文件占用: %s", target)
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
		if err != nil {
			rc.Close()
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			rc.Close()
			return err
		}
		out.Close()
		rc.Close()
	}
	return nil
}

// ---------- 公开操作 ----------

// List 目录列表:目录优先、同类按名称排序;all=false 时隐藏 . 开头条目。
func (s *FilesService) List(path string, all bool) (*FilesListResult, error) {
	clean, err := filesCheckAbs(path)
	if err != nil {
		return nil, err
	}
	info, err := filesStat(clean)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, Errf(http.StatusBadRequest, "不是目录: %s", clean)
	}
	dirEntries, err := os.ReadDir(clean)
	if err != nil {
		return nil, Errf(http.StatusInternalServerError, "读取目录失败: %v", err)
	}
	entries := make([]FilesEntry, 0, len(dirEntries))
	for _, e := range dirEntries {
		if !all && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		ei, err := e.Info()
		if err != nil {
			continue // 条目消失等竞态:跳过
		}
		isDir := ei.IsDir()
		size := int64(0)
		if !isDir {
			size = ei.Size()
		}
		entries = append(entries, FilesEntry{
			Name:    e.Name(),
			Size:    size,
			IsDir:   isDir,
			Mode:    ei.Mode().String(),
			ModTime: ei.ModTime().Format(time.RFC3339),
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	return &FilesListResult{Path: clean, Entries: entries}, nil
}

// ReadContent 读取文本文件:>2MB 或二进制 → 400,不存在 → 404。
func (s *FilesService) ReadContent(path string) (*FilesContentResult, error) {
	clean, err := filesCheckAbs(path)
	if err != nil {
		return nil, err
	}
	info, err := filesStat(clean)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, Errf(http.StatusBadRequest, "不能读取目录内容: %s", clean)
	}
	if info.Size() > filesMaxTextSize {
		return nil, Errf(http.StatusBadRequest, "文件超过 2MB,拒绝读取: %s", clean)
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return nil, Errf(http.StatusInternalServerError, "读取文件失败: %v", err)
	}
	if !filesIsText(data) {
		return nil, Errf(http.StatusBadRequest, "二进制文件不支持读取: %s", clean)
	}
	return &FilesContentResult{Path: clean, Size: int64(len(data)), Content: string(data), Binary: false}, nil
}

// SaveContent 保存文本:已存在则保留原权限,新文件 0644。
func (s *FilesService) SaveContent(path, content string) error {
	clean, err := filesCheckWritable(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(clean)
	if err != nil && !os.IsNotExist(err) {
		return Errf(http.StatusInternalServerError, "访问路径失败: %v", err)
	}
	if info != nil && info.IsDir() {
		return Errf(http.StatusBadRequest, "目标是目录,不能保存文件内容: %s", clean)
	}
	if !filesParentExists(clean) {
		return Errf(http.StatusBadRequest, "父目录不存在: %s", filepath.Dir(clean))
	}
	perm := filesNewFilePerm
	if info != nil {
		perm = info.Mode().Perm()
	}
	if err := os.WriteFile(clean, []byte(content), perm); err != nil {
		return Errf(http.StatusInternalServerError, "保存文件失败: %v", err)
	}
	// WriteFile 仅在新建时应用权限,已存在文件显式回写原权限
	if err := os.Chmod(clean, perm); err != nil {
		return Errf(http.StatusInternalServerError, "回写文件权限失败: %v", err)
	}
	return nil
}

// Mkdir 新建目录(含父级),已存在 → 400。
func (s *FilesService) Mkdir(path string) error {
	clean, err := filesCheckWritable(path)
	if err != nil {
		return err
	}
	if _, err := os.Stat(clean); err == nil {
		return Errf(http.StatusBadRequest, "路径已存在: %s", clean)
	}
	if err := os.MkdirAll(clean, filesNewDirPerm); err != nil {
		return Errf(http.StatusInternalServerError, "创建目录失败: %v", err)
	}
	return nil
}

// Create 新建空文件(0644),已存在 → 400。
func (s *FilesService) Create(path string) error {
	clean, err := filesCheckWritable(path)
	if err != nil {
		return err
	}
	if !filesParentExists(clean) {
		return Errf(http.StatusBadRequest, "父目录不存在: %s", filepath.Dir(clean))
	}
	f, err := os.OpenFile(clean, os.O_CREATE|os.O_EXCL|os.O_WRONLY, filesNewFilePerm)
	if err != nil {
		if os.IsExist(err) {
			return Errf(http.StatusBadRequest, "文件已存在: %s", clean)
		}
		return Errf(http.StatusInternalServerError, "创建文件失败: %v", err)
	}
	return f.Close()
}

// Rename 重命名/移动单项:源不存在 → 404,目标已存在 → 400。
func (s *FilesService) Rename(path, newPath string) error {
	return s.Move(path, newPath)
}

// Copy 递归复制(保留权限):源不存在 → 404,目标已存在 → 400。
func (s *FilesService) Copy(src, dst string) error {
	srcClean, err := filesCheckWritable(src)
	if err != nil {
		return err
	}
	dstClean, err := filesCheckWritable(dst)
	if err != nil {
		return err
	}
	if _, err := filesStat(srcClean); err != nil {
		return err
	}
	if _, err := os.Stat(dstClean); err == nil {
		return Errf(http.StatusBadRequest, "目标路径已存在: %s", dstClean)
	}
	if err := filesCopyTree(srcClean, dstClean); err != nil {
		return Errf(http.StatusInternalServerError, "复制失败: %v", err)
	}
	return nil
}

// Move 移动:优先 os.Rename,跨设备(EXDEV)回退复制+删除。
func (s *FilesService) Move(src, dst string) error {
	srcClean, err := filesCheckWritable(src)
	if err != nil {
		return err
	}
	dstClean, err := filesCheckWritable(dst)
	if err != nil {
		return err
	}
	if _, err := filesStat(srcClean); err != nil {
		return err
	}
	if _, err := os.Stat(dstClean); err == nil {
		return Errf(http.StatusBadRequest, "目标路径已存在: %s", dstClean)
	}
	if !filesParentExists(dstClean) {
		return Errf(http.StatusBadRequest, "目标父目录不存在: %s", filepath.Dir(dstClean))
	}
	err = filesRenameFunc(srcClean, dstClean)
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.EXDEV) {
		if err := filesCopyTree(srcClean, dstClean); err != nil {
			return Errf(http.StatusInternalServerError, "跨设备移动(复制阶段)失败: %v", err)
		}
		if err := os.RemoveAll(srcClean); err != nil {
			return Errf(http.StatusInternalServerError, "跨设备移动(删除源)失败: %v", err)
		}
		return nil
	}
	return Errf(http.StatusInternalServerError, "移动失败: %v", err)
}

// filesIsHTTPError 判断错误是否已是 HTTPError(避免二次包装)。
func filesIsHTTPError(err error) bool {
	var he *HTTPError
	return errors.As(err, &he)
}

// Delete 批量递归删除,不存在的跳过。
func (s *FilesService) Delete(paths []string) error {
	for _, p := range paths {
		clean, err := filesCheckWritable(p)
		if err != nil {
			return err
		}
		if err := filesCheckNotCriticalRoot(clean); err != nil {
			return err
		}
		if _, err := os.Lstat(clean); err != nil {
			continue // 不存在:跳过
		}
		if err := os.RemoveAll(clean); err != nil {
			return Errf(http.StatusInternalServerError, "删除失败 %s: %v", clean, err)
		}
	}
	return nil
}

// filesCriticalRoots 顶层系统目录:整目录递归删除几乎必然是误操作,直接拒绝(子路径不受限)。
var filesCriticalRoots = map[string]struct{}{
	"/": {}, "/bin": {}, "/boot": {}, "/dev": {}, "/etc": {}, "/home": {}, "/lib": {},
	"/lib64": {}, "/media": {}, "/mnt": {}, "/opt": {}, "/proc": {}, "/root": {}, "/run": {},
	"/sbin": {}, "/srv": {}, "/sys": {}, "/tmp": {}, "/usr": {}, "/var": {},
}

// filesCheckNotCriticalRoot 拒绝对顶层系统目录本身的递归删除。
func filesCheckNotCriticalRoot(clean string) error {
	if _, hit := filesCriticalRoots[clean]; hit {
		return Errf(http.StatusBadRequest, "拒绝删除顶层系统目录 %s(如确有必要请进入其子目录操作)", clean)
	}
	return nil
}

// Chmod 批量修改权限,mode 为八进制字符串(如 "0644"),解析失败 → 400;不存在的跳过。
func (s *FilesService) Chmod(paths []string, mode string) error {
	m, err := strconv.ParseUint(mode, 8, 32)
	if err != nil {
		return Errf(http.StatusBadRequest, "mode 解析失败(需八进制字符串,如 0644): %q", mode)
	}
	for _, p := range paths {
		clean, err := filesCheckWritable(p)
		if err != nil {
			return err
		}
		if err := os.Chmod(clean, os.FileMode(m).Perm()); err != nil {
			if os.IsNotExist(err) {
				continue // 不存在:跳过
			}
			return Errf(http.StatusInternalServerError, "chmod 失败 %s: %v", clean, err)
		}
	}
	return nil
}

// Compress 打包 tar.gz:dest 需以 .tar.gz/.tgz 结尾,归档内条目以各 path 的 basename 为根。
func (s *FilesService) Compress(paths []string, dest string) error {
	destClean, err := filesCheckWritable(dest)
	if err != nil {
		return err
	}
	dl := strings.ToLower(destClean)
	if !strings.HasSuffix(dl, ".tar.gz") && !strings.HasSuffix(dl, ".tgz") {
		return Errf(http.StatusBadRequest, "dest 必须以 .tar.gz 或 .tgz 结尾: %s", destClean)
	}
	if len(paths) == 0 {
		return Errf(http.StatusBadRequest, "paths 不能为空")
	}
	cleans := make([]string, 0, len(paths))
	for _, p := range paths {
		clean, err := filesCheckWritable(p)
		if err != nil {
			return err
		}
		if _, err := filesStat(clean); err != nil {
			return err
		}
		// dest 不能落在待压缩路径内部(会自吞)
		if destClean == clean || strings.HasPrefix(destClean, clean+string(filepath.Separator)) {
			return Errf(http.StatusBadRequest, "dest 不能位于待压缩路径内部: %s", clean)
		}
		cleans = append(cleans, clean)
	}
	if !filesParentExists(destClean) {
		return Errf(http.StatusBadRequest, "dest 父目录不存在: %s", filepath.Dir(destClean))
	}
	f, err := os.Create(destClean)
	if err != nil {
		return Errf(http.StatusInternalServerError, "创建压缩包失败: %v", err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, p := range cleans {
		if err := filesWriteTar(tw, p); err != nil {
			tw.Close()
			gz.Close()
			f.Close()
			return Errf(http.StatusInternalServerError, "写入 tar.gz 失败: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		gz.Close()
		f.Close()
		return Errf(http.StatusInternalServerError, "关闭 tar 写入器失败: %v", err)
	}
	if err := gz.Close(); err != nil {
		f.Close()
		return Errf(http.StatusInternalServerError, "关闭 gzip 写入器失败: %v", err)
	}
	return f.Close()
}

// Extract 解压 .tar.gz/.tgz/.zip 到 dest,其余格式 → 400;逐条目拒绝路径穿越。
func (s *FilesService) Extract(src, dest string) error {
	srcClean, err := filesCheckWritable(src)
	if err != nil {
		return err
	}
	destClean, err := filesCheckWritable(dest)
	if err != nil {
		return err
	}
	sl := strings.ToLower(srcClean)
	isTar := strings.HasSuffix(sl, ".tar.gz") || strings.HasSuffix(sl, ".tgz")
	isZip := strings.HasSuffix(sl, ".zip")
	if !isTar && !isZip {
		return Errf(http.StatusBadRequest, "仅支持 .tar.gz / .tgz / .zip: %s", srcClean)
	}
	info, err := filesStat(srcClean)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return Errf(http.StatusBadRequest, "压缩包是目录: %s", srcClean)
	}
	if err := os.MkdirAll(destClean, filesNewDirPerm); err != nil {
		return Errf(http.StatusInternalServerError, "创建解压目录失败: %v", err)
	}
	if isTar {
		if err := filesExtractTarGz(srcClean, destClean); err != nil {
			if filesIsHTTPError(err) {
				return err
			}
			return Errf(http.StatusInternalServerError, "解压 tar.gz 失败: %v", err)
		}
		return nil
	}
	if err := filesExtractZip(srcClean, destClean); err != nil {
		if filesIsHTTPError(err) {
			return err
		}
		return Errf(http.StatusInternalServerError, "解压 zip 失败: %v", err)
	}
	return nil
}

// Download 校验下载路径:不存在 → 404,目录 → 400。返回清理后的路径供 FileAttachment。
func (s *FilesService) Download(path string) (string, error) {
	clean, err := filesCheckAbs(path)
	if err != nil {
		return "", err
	}
	info, err := filesStat(clean)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", Errf(http.StatusBadRequest, "不能下载目录: %s", clean)
	}
	return clean, nil
}

// Upload 保存 multipart 文件到目标目录(同名覆盖,0644),文件名取 basename 防穿越。
func (s *FilesService) Upload(dir string, headers []*multipart.FileHeader) error {
	dirClean, err := filesCheckWritable(dir)
	if err != nil {
		return err
	}
	info, err := os.Stat(dirClean)
	if err != nil || !info.IsDir() {
		return Errf(http.StatusBadRequest, "目标目录不存在: %s", dirClean)
	}
	for _, h := range headers {
		name := filepath.Base(strings.ReplaceAll(h.Filename, "\\", "/"))
		if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
			return Errf(http.StatusBadRequest, "非法的上传文件名: %q", h.Filename)
		}
		in, err := h.Open()
		if err != nil {
			return Errf(http.StatusInternalServerError, "读取上传文件失败: %v", err)
		}
		out, err := os.OpenFile(filepath.Join(dirClean, name), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, filesNewFilePerm)
		if err != nil {
			in.Close()
			return Errf(http.StatusInternalServerError, "保存上传文件失败: %v", err)
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			in.Close()
			return Errf(http.StatusInternalServerError, "写入上传文件失败: %v", err)
		}
		out.Close()
		in.Close()
	}
	return nil
}

// Search 有界搜索:名称包含 q(不区分大小写),最多 limit 条(默认 200,上限 1000)或 5 秒超时即停。
func (s *FilesService) Search(root, q string, limit int) ([]FilesSearchEntry, error) {
	rootClean, err := filesCheckAbs(root)
	if err != nil {
		return nil, err
	}
	if _, err := filesStat(rootClean); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = filesSearchDefaultLimit
	}
	if limit > filesSearchMaxLimit {
		limit = filesSearchMaxLimit
	}
	results := []FilesSearchEntry{}
	if strings.TrimSpace(q) == "" {
		return results, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), filesSearchTimeout)
	defer cancel()
	needle := strings.ToLower(q)
	_ = filepath.WalkDir(rootClean, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 无权限等:跳过该分支
		}
		if ctx.Err() != nil {
			return fs.SkipAll // 超时:保留已收集结果
		}
		if p == rootClean {
			return nil
		}
		if strings.Contains(strings.ToLower(d.Name()), needle) {
			info, err := d.Info()
			if err != nil {
				return nil
			}
			isDir := info.IsDir()
			size := int64(0)
			if !isDir {
				size = info.Size()
			}
			results = append(results, FilesSearchEntry{Path: p, Size: size, IsDir: isDir})
			if len(results) >= limit {
				return fs.SkipAll
			}
		}
		return nil
	})
	return results, nil
}
