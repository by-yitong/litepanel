package service

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/ulikunitz/xz"

	"litepanel/internal/model"
	"litepanel/internal/utils"
)

// phpLegacyVersion legacy PHP 版本:static-php.dev 源无 7.x 分发,
// 改从 Ubuntu focal 归档提取官方 deb 包安装(非 static-php.dev 源)。
const phpLegacyVersion = "7.4"

// phpLegacyDebPathTpls Ubuntu focal 归档 9 个 deb 的 pool 路径模板(%s 为 arch 后缀 amd64/arm64)。
// 顺序即安装顺序:cli/fpm/common 为主件,mysql/mbstring 为扩展,后 4 个为运行库依赖
// (openssl/libsodium/apparmor/mysql client,glibc 向前兼容,提取后即可用)。
var phpLegacyDebPathTpls = []string{
	"pool/main/p/php7.4/php7.4-cli_7.4.3-4ubuntu2.29_%s.deb",
	"pool/universe/p/php7.4/php7.4-fpm_7.4.3-4ubuntu2.29_%s.deb",
	"pool/main/p/php7.4/php7.4-common_7.4.3-4ubuntu2.29_%s.deb",
	"pool/main/p/php7.4/php7.4-mysql_7.4.3-4ubuntu1_%s.deb",
	"pool/universe/p/php7.4/php7.4-mbstring_7.4.3-4ubuntu2.29_%s.deb",
	"pool/main/o/openssl/libssl1.1_1.1.1f-1ubuntu2.24_%s.deb",
	"pool/main/libs/libsodium/libsodium23_1.0.18-1_%s.deb",
	"pool/main/a/apparmor/libapparmor1_2.13.3-7ubuntu5_%s.deb",
	"pool/main/m/mysql-8.0/libmysqlclient21_8.0.19-0ubuntu5_%s.deb",
}

// phpLegacyDebURLs 按 arch 构造 9 个 deb 的下载地址(包级变量,测试可注入)。
// amd64 → archive.ubuntu.com,arm64 → ports.ubuntu.com。
var phpLegacyDebURLs = func(arch string) []string {
	base := "http://archive.ubuntu.com/ubuntu"
	suffix := "amd64"
	if arch == "arm64" {
		base = "http://ports.ubuntu.com/ubuntu"
		suffix = "arm64"
	}
	urls := make([]string, len(phpLegacyDebPathTpls))
	for i, tpl := range phpLegacyDebPathTpls {
		urls[i] = base + "/" + fmt.Sprintf(tpl, suffix)
	}
	return urls
}

// phpLegacyLibDir deb 内共享库目录(按 arch)。
func phpLegacyLibDir(arch string) string {
	if arch == "arm64" {
		return "aarch64-linux-gnu"
	}
	return "x86_64-linux-gnu"
}

// phpLegacyINI 生成 php.ini:extension_dir 指向提取出的扩展目录,扩展加载顺序固定
// (pdo_mysql 必须在 pdo 之后,实测顺序不可变)。
func phpLegacyINI(dest string) string {
	return fmt.Sprintf("extension_dir=%q\nextension=mysqlnd.so\nextension=pdo.so\nextension=pdo_mysql.so\nextension=mysqli.so\nextension=mbstring.so\n",
		filepath.Join(dest, "rootfs", "usr", "lib", "php", "20190902"))
}

// phpLegacyWrapper 生成 0755 sh 包装脚本:设置 LD_LIBRARY_PATH 与 PHPRC 后 exec 提取出的真身。
func phpLegacyWrapper(dest, arch, target string) string {
	return fmt.Sprintf("#!/bin/sh\nexport LD_LIBRARY_PATH=%q\nexport PHPRC=%q\nexec %q \"$@\"\n",
		filepath.Join(dest, "rootfs", "usr", "lib", phpLegacyLibDir(arch)),
		filepath.Join(dest, "php.ini"),
		filepath.Join(dest, "rootfs", target))
}

// installPHPLegacy php 7.4 legacy 安装:逐包下载 Ubuntu focal deb → 纯 Go 解包(ar + xz + tar)
// 到 <dest>/rootfs/ → 生成 php.ini 与 bin/php、bin/php-fpm 包装脚本 → exec php -v 校验
// (输出须含 "PHP 7.4")→ 落位安装目录;IsDefault/状态流转/失败回写与 installPHP 一致。
// bin/php-fpm 命名与 installPHP 布局兼容,php_fpm.go 无需感知差异。
func (s *RuntimeService) installPHPLegacy(ctx context.Context, log *TaskLogger, taskID uint, rt *model.Runtime) error {
	fail := func(err error) error {
		latest, gerr := s.Get(rt.ID)
		if gerr == nil {
			latest.Status = model.RuntimeStatusError
			latest.Message = err.Error()
			s.DB.Save(latest)
		}
		return err
	}

	arch := runtime.GOARCH
	dest := s.installPath(rt.Name, rt.Version)
	tmpDir := dest + ".downloading"
	rootfs := filepath.Join(tmpDir, "rootfs")
	_ = os.RemoveAll(tmpDir)
	defer os.RemoveAll(tmpDir)
	if err := os.MkdirAll(rootfs, 0o755); err != nil {
		return fail(fmt.Errorf("创建临时目录失败: %w", err))
	}

	urls := phpLegacyDebURLs(arch)
	for i, url := range urls {
		log.Logf("(%d/%d) 开始下载 %s", i+1, len(urls), url)
		tmpFile, err := os.CreateTemp("", "litepanel-php-legacy-*.deb")
		if err != nil {
			return fail(fmt.Errorf("创建临时文件失败: %w", err))
		}
		tmpPath := tmpFile.Name()
		tmpFile.Close()
		var lastLoggedMB int64
		err = utils.Download(ctx, s.Client, url, tmpPath, func(total int64) {
			mb := total / (1024 * 1024) // 每 1MB 输出一次(deb 单包较小)
			if mb > lastLoggedMB {
				lastLoggedMB = mb
				log.Logf("已下载 %d MB", mb)
			}
		})
		if err == nil {
			info, _ := os.Stat(tmpPath)
			log.Logf("(%d/%d) 下载完成,共 %d KB,开始提取 ...", i+1, len(urls), info.Size()/1024)
			err = ExtractDeb(tmpPath, rootfs)
		}
		os.Remove(tmpPath)
		if err != nil {
			return fail(err)
		}
	}

	// php.ini 与包装脚本引用最终安装路径(dest),内容先按 dest 生成再随目录整体落位
	if err := os.WriteFile(filepath.Join(tmpDir, "php.ini"), []byte(phpLegacyINI(dest)), 0o644); err != nil {
		return fail(fmt.Errorf("生成 php.ini 失败: %w", err))
	}
	wrappers := []struct{ name, target string }{
		{"php", "usr/bin/php7.4"},
		{"php-fpm", "usr/sbin/php-fpm7.4"},
	}
	for _, w := range wrappers {
		path := filepath.Join(tmpDir, "bin", w.name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fail(fmt.Errorf("创建 bin 目录失败: %w", err))
		}
		if err := os.WriteFile(path, []byte(phpLegacyWrapper(dest, arch, w.target)), 0o755); err != nil {
			return fail(fmt.Errorf("生成 %s 包装脚本失败: %w", w.name, err))
		}
	}

	_ = os.RemoveAll(dest)
	if err := os.Rename(tmpDir, dest); err != nil {
		return fail(fmt.Errorf("移动安装目录失败: %w", err))
	}

	binPath := filepath.Join(dest, "bin", "php")
	capture := &outputCapture{w: log}
	if err := s.Tasks.Exec(ctx, taskID, capture, "", nil, binPath, "-v"); err != nil {
		return fail(fmt.Errorf("php 校验失败: %w", err))
	}
	if !strings.Contains(capture.String(), "PHP "+phpLegacyVersion) {
		return fail(fmt.Errorf("php 校验失败: 输出未包含 PHP %s", phpLegacyVersion))
	}

	rt.InstallPath = dest
	rt.BinPath = binPath
	var count int64
	s.DB.Model(&model.Runtime{}).Where("name = ?", rt.Name).Count(&count)
	if count <= 1 {
		rt.IsDefault = true
		if err := s.ensureDefaultSymlink(rt.Name, binPath); err != nil {
			return fail(err)
		}
		// 同步配置到 /usr/local/bin(shell PATH;冲突 → 任务失败)
		if err := s.installCommandLineCommand(rt); err != nil {
			return fail(err)
		}
	}
	rt.Status = model.RuntimeStatusReady
	rt.Message = ""
	if err := s.DB.Save(rt).Error; err != nil {
		return fail(err)
	}
	log.Logf("安装完成: %s", binPath)
	return nil
}

// outputCapture 包装 TaskLogger,透传写入的同时捕获命令输出,用于输出内容校验。
type outputCapture struct {
	w  io.Writer
	mu sync.Mutex
	sb strings.Builder
}

func (o *outputCapture) Write(p []byte) (int, error) {
	o.mu.Lock()
	o.sb.Write(p)
	o.mu.Unlock()
	return o.w.Write(p)
}

func (o *outputCapture) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.sb.String()
}

// ---------- deb(ar 归档)纯 Go 解包 ----------

var (
	xzMagic   = []byte{0xFD, '7', 'z', 'X', 'Z', 0x00}
	gzipMagic = []byte{0x1F, 0x8B}
)

// ExtractDeb 解包 deb 包:ar 归档内定位 data.tar.(xz|gz) 成员(跳过 debian-binary 与 control),
// 解压 tar 并把全部成员按原路径展开到 <dest>(含目录/普通文件/符号链接,失败成员跳过不中断)。
// 不依赖任何外部命令。
func ExtractDeb(debPath, dest string) error {
	data, err := os.ReadFile(debPath)
	if err != nil {
		return fmt.Errorf("读取 deb 包失败: %w", err)
	}
	member, err := arMember(data, "data.tar")
	if err != nil {
		return err
	}
	var tr *tar.Reader
	switch {
	case bytes.HasPrefix(member, xzMagic):
		xr, err := xz.NewReader(bytes.NewReader(member))
		if err != nil {
			return fmt.Errorf("解压 data.tar.xz 失败: %w", err)
		}
		tr = tar.NewReader(xr)
	case bytes.HasPrefix(member, gzipMagic):
		gz, err := gzip.NewReader(bytes.NewReader(member))
		if err != nil {
			return fmt.Errorf("解压 data.tar.gz 失败: %w", err)
		}
		defer gz.Close()
		tr = tar.NewReader(gz)
	default:
		return fmt.Errorf("不支持的 data.tar 压缩格式(仅支持 xz/gz)")
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("读取 data.tar 失败: %w", err)
		}
		// Clean("/"+name) 消解绝对前缀与 .. 逃逸
		target := filepath.Join(dest, filepath.Clean("/"+hdr.Name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, hdr.FileInfo().Mode().Perm()); err != nil {
				return fmt.Errorf("创建目录 %s 失败: %w", target, err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("创建目录 %s 失败: %w", filepath.Dir(target), err)
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, hdr.FileInfo().Mode().Perm())
			if err != nil {
				return fmt.Errorf("写出文件 %s 失败: %w", target, err)
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return fmt.Errorf("写出文件 %s 失败: %w", target, err)
			}
			out.Close()
		case tar.TypeSymlink, tar.TypeLink:
			// 符号链接/硬链接失败不中断(提取的 deb 链接多为便捷入口,缺失不影响包装脚本)
			_ = os.Remove(target)
			if hdr.Typeflag == tar.TypeSymlink {
				_ = os.Symlink(hdr.Linkname, target)
			} else {
				_ = os.Link(filepath.Join(dest, filepath.Clean("/"+hdr.Linkname)), target)
			}
		}
	}
}

// arMember 从 ar 归档字节流取出指定成员("!<arch>\n" magic + 60 字节头 × N,成员体 2 字节对齐)。
// 名字按「去掉结尾 '/' 后等于 name 或以 name. 开头」匹配,如 "data.tar" 匹配 "data.tar.xz/"。
func arMember(data []byte, name string) ([]byte, error) {
	const magic = "!<arch>\n"
	if len(data) < len(magic) || string(data[:len(magic)]) != magic {
		return nil, fmt.Errorf("非法 ar 归档(缺少 magic)")
	}
	off := len(magic)
	for off+60 <= len(data) {
		hdr := data[off : off+60]
		// 头布局:名字[0:16] 修改时间[16:28] 属主[28:34] 属组[34:40] 模式[40:48] 大小[48:58] 尾标[58:60]
		memberName := strings.TrimRight(strings.TrimSpace(string(hdr[:16])), "/")
		size, err := strconv.ParseInt(strings.TrimSpace(string(hdr[48:58])), 10, 64)
		if err != nil || size < 0 {
			return nil, fmt.Errorf("解析 ar 成员 %s 大小失败", memberName)
		}
		off += 60
		if int64(len(data))-int64(off) < size {
			return nil, fmt.Errorf("ar 成员 %s 数据不完整", memberName)
		}
		if memberName == name || strings.HasPrefix(memberName, name+".") {
			return data[off : off+int(size)], nil
		}
		off += int(size)
		if size%2 == 1 {
			off++ // 成员体按 2 字节对齐,奇数大小后跟 1 字节填充
		}
	}
	return nil, fmt.Errorf("ar 归档中未找到成员 %s", name)
}
