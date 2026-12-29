// PHP 源码编译安装(flavor=source):下载官方 tarball → configure → make -jN →
// make install 到运行环境安装目录,收尾 php.ini / php-fpm 软链 / composer。
// phpize 在线编译扩展(service/php_ext.go)仅支持此 flavor。
package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"litepanel/internal/model"
	"litepanel/internal/utils"
)

// phpSourceVersions 支持源码编译的 PHP 版本(新 → 旧,8.2/8.3/8.4/8.5 分支各取当前最新 patch)。
// 核对日期:2026-10-18,来源 https://www.php.net/releases/index.php?json&max=10&version=8
// (8.5.11 / 8.4.26 / 8.3.35 / 8.2.34,均为当日 security 发布)。
// 更新方法:访问上述地址取各分支最新 patch,替换后保持新 → 旧排序。
var phpSourceVersions = []string{"8.5.11", "8.4.26", "8.3.35", "8.2.34"}

// PHPSourceVersions 支持源码编译的 PHP 版本列表(副本,新 → 旧)。
func PHPSourceVersions() []string {
	return append([]string(nil), phpSourceVersions...)
}

// phpSourceVersionSupported version 是否在源码编译版本表内。
func phpSourceVersionSupported(version string) bool {
	for _, v := range phpSourceVersions {
		if v == version {
			return true
		}
	}
	return false
}

// phpSourceTarballURLs 构造源码包下载地址列表(首选 php.net 官方,失败回退南京大学镜像;
// 逐个尝试,utils.Download 各一次)。包级变量,测试可注入。
var phpSourceTarballURLs = func(version string) []string {
	return []string{
		"https://www.php.net/distributions/php-" + version + ".tar.gz",
		"https://mirrors.nju.edu.cn/php/php-" + version + ".tar.gz",
	}
}

// phpComposerURL composer.phar 下载地址(可选步骤,失败不阻塞安装)。
var phpComposerURL = "https://getcomposer.org/download/latest-stable/composer.phar"

// 包管理器内部键(照 sysstore 模式在新文件实现,不复用其私有方法)。
const (
	phpPMKeyDnf  = "dnf"  // dnf / yum / microdnf 归并
	phpPMKeyApt  = "apt"  // apt-get / apt 归并
	phpPMKeyNone = "none" // 未检测到受支持的包管理器
)

// phpBuildPM 探测包管理器(照 sysstore.detectPM 同款写法):dnf→yum→microdnf→apt-get→apt,
// 归并 dnf/apt;未检测到返回 (phpPMKeyNone, "")。包级变量,测试可注入。
var phpBuildPM = func() (string, string) {
	for _, p := range []struct{ bin, key string }{
		{"dnf", phpPMKeyDnf},
		{"yum", phpPMKeyDnf},
		{"microdnf", phpPMKeyDnf},
		{"apt-get", phpPMKeyApt},
		{"apt", phpPMKeyApt},
	} {
		if _, err := exec.LookPath(p.bin); err == nil {
			return p.key, p.bin
		}
	}
	return phpPMKeyNone, ""
}

// phpBuildPrivileged 是否具备安装权限:euid==0 直接为真;否则 sudo -n true(3s 超时)。
var phpBuildPrivileged = func(ctx context.Context) bool {
	if syscall.Geteuid() == 0 {
		return true
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "sudo", "-n", "true")
	return cmd.Run() == nil
}

// 编译工具链与 dev 库清单(apt/dnf 两套;幂等安装,重复执行无害)。
var phpBuildToolchainPkgs = map[string][]string{
	phpPMKeyApt: {"build-essential", "autoconf", "pkg-config"},
	phpPMKeyDnf: {"gcc", "gcc-c++", "make", "autoconf", "pkgconf-pkg-config"},
}

var phpBuildDevLibPkgs = map[string][]string{
	phpPMKeyApt: {"libxml2-dev", "libsqlite3-dev", "libssl-dev", "libcurl4-openssl-dev", "libonig-dev", "libzip-dev", "libpng-dev", "libjpeg-dev", "libfreetype6-dev"},
	phpPMKeyDnf: {"libxml2-devel", "openssl-devel", "libcurl-devel", "sqlite-devel", "oniguruma-devel", "libzip-devel", "libpng-devel", "libjpeg-turbo-devel", "freetype-devel"},
}

// phpBuildJobs make 并行度 = min(逻辑核数, 物理内存GB, 8),下限 1;
// 物理内存读 /proc/meminfo,读不到按 2GB。
func phpBuildJobs() int {
	memGB := 2
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "MemTotal:") {
				continue
			}
			if fields := strings.Fields(strings.TrimPrefix(line, "MemTotal:")); len(fields) > 0 {
				if kb, err := strconv.Atoi(fields[0]); err == nil && kb > 0 {
					memGB = kb / (1024 * 1024)
					if memGB < 1 {
						memGB = 1
					}
				}
			}
			break
		}
	}
	n := runtime.NumCPU()
	if memGB < n {
		n = memGB
	}
	if n > 8 {
		n = 8
	}
	if n < 1 {
		n = 1
	}
	return n
}

// phpBuildPMExec 特权执行包管理器命令(写任务日志):非 root 前缀 sudo -n;
// apt 系附加 DEBIAN_FRONTEND=noninteractive。
func (s *RuntimeService) phpBuildPMExec(ctx context.Context, taskID uint, log *TaskLogger, name string, args ...string) error {
	env := []string(nil)
	if name == "apt-get" || name == "apt" {
		env = append(env, "DEBIAN_FRONTEND=noninteractive")
	}
	args = withPkgLockWait(name, args)
	if syscall.Geteuid() != 0 {
		args = append([]string{"-n", name}, args...)
		name = "sudo"
	}
	tail := newTailBuffer(32 << 10)
	var out io.Writer = tail
	if log != nil {
		out = io.MultiWriter(log, tail)
	}
	err := s.Tasks.Exec(ctx, taskID, out, "", env, name, args...)
	return pkgLockReadableError(err, tail.String())
}

// installPHPSourceToolchain 编译前置:LookPath 检测 gcc/make/pkg-config/autoconf,
// 缺失则装工具链清单;dev 库不做逐包探测,直接幂等安装(包管理器 -y/-n 重复执行无害)。
func (s *RuntimeService) installPHPSourceToolchain(ctx context.Context, taskID uint, log *TaskLogger, pkgKey, pkgBin string) error {
	// 全局包管理器队列:仅工具链/依赖安装段持锁,后续编译不占用队列
	release, err := s.Tasks.AcquirePkg(ctx, taskID, log)
	if err != nil {
		return err
	}
	defer release()
	var missing []string
	for _, tool := range []string{"gcc", "make", "pkg-config", "autoconf"} {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if pkgKey == phpPMKeyApt {
		log.Logf("更新软件源(%s update)...", pkgBin)
		if err := s.phpBuildPMExec(ctx, taskID, log, pkgBin, "update"); err != nil {
			return fmt.Errorf("%s update 失败: %w", pkgBin, err)
		}
	}
	if len(missing) > 0 {
		pkgs := phpBuildToolchainPkgs[pkgKey]
		log.Logf("检测到缺失工具链(%s),安装: %s", strings.Join(missing, " "), strings.Join(pkgs, " "))
		if err := s.phpBuildPMExec(ctx, taskID, log, pkgBin, append([]string{"install", "-y"}, pkgs...)...); err != nil {
			return fmt.Errorf("安装编译工具链失败: %w", err)
		}
	}
	devPkgs := phpBuildDevLibPkgs[pkgKey]
	log.Logf("安装编译依赖库(幂等): %s", strings.Join(devPkgs, " "))
	if err := s.phpBuildPMExec(ctx, taskID, log, pkgBin, append([]string{"install", "-y"}, devPkgs...)...); err != nil {
		return fmt.Errorf("安装编译依赖库失败: %w", err)
	}
	return nil
}

// phpSourceConfigureArgs configure 参数(PHP 8.x 基线;参数不被当前源码识别时任务直接失败,日志可见)。
func phpSourceConfigureArgs(installPath string) []string {
	return []string{
		"--prefix=" + installPath,
		"--with-config-file-path=" + filepath.Join(installPath, "etc"),
		"--with-openssl",
		"--with-curl",
		"--with-zip",
		"--with-freetype",
		"--with-jpeg",
		"--with-mysqli",
		"--with-pdo-mysql",
		"--enable-mysqlnd",
		"--enable-mbstring",
		"--enable-sockets",
		"--enable-bcmath",
		"--enable-pcntl",
		"--enable-fpm",
		"--enable-opcache",
		"--disable-intl",
		"--disable-fileinfo",
	}
}

// installPHPSource PHP 源码编译安装任务体(任务名「编译安装 PHP <ver>」):
// 工具链/依赖 → 下载 tarball(官方→镜像回退)→ 解压到 buildDir → configure →
// make -jN → make install → php.ini / php-fpm 软链 / composer → php(-fpm) -v 校验 →
// 落库 ready(首个版本设默认 + 命令行配置,复用现有函数)。失败回写 status=error + message。
// 不做原子落位:任务开始 RemoveAll 残留,失败残留由下次安装清理。
func (s *RuntimeService) installPHPSource(ctx context.Context, log *TaskLogger, taskID uint, rt *model.Runtime) error {
	fail := func(err error) error {
		latest, gerr := s.Get(rt.ID)
		if gerr == nil {
			latest.Status = model.RuntimeStatusError
			latest.Message = err.Error()
			s.DB.Save(latest)
		}
		return err
	}

	installPath := s.installPath(rt.Name, rt.Version)
	buildDir := filepath.Join(s.Cfg.DataDir, "source", "php", "php-"+rt.Version)
	_ = os.RemoveAll(buildDir)
	_ = os.RemoveAll(installPath)
	defer func() {
		if rt.Status != model.RuntimeStatusReady {
			_ = os.RemoveAll(buildDir) // 失败清理解压残留
		}
	}()

	// 1. 工具链与编译依赖
	pkgKey, pkgBin := phpBuildPM()
	if pkgKey == phpPMKeyNone {
		return fail(errors.New("未检测到受支持的包管理器(dnf/yum/apt),无法源码编译安装"))
	}
	log.Logf("检查编译工具链与依赖(包管理器: %s)...", pkgBin)
	if err := s.installPHPSourceToolchain(ctx, taskID, log, pkgKey, pkgBin); err != nil {
		return fail(err)
	}

	// 2. 下载 tarball(首选官方,失败回退镜像)
	var tarPath string
	var lastLoggedMB int64
	for _, url := range phpSourceTarballURLs(rt.Version) {
		log.Logf("开始下载 %s", url)
		tmpFile, err := os.CreateTemp("", "litepanel-php-src-*.tar.gz")
		if err != nil {
			return fail(fmt.Errorf("创建临时文件失败: %w", err))
		}
		tmp := tmpFile.Name()
		_ = tmpFile.Close()
		lastLoggedMB = 0
		derr := utils.Download(ctx, s.Client, url, tmp, func(total int64) {
			mb := total / (5 * 1024 * 1024) // 每 5MB 输出一次
			if mb > lastLoggedMB {
				lastLoggedMB = mb
				log.Logf("已下载 %d MB", mb*5)
			}
		})
		if derr == nil {
			tarPath = tmp
			break
		}
		_ = os.Remove(tmp)
		log.Logf("下载失败(尝试下一来源): %v", derr)
	}
	if tarPath == "" {
		return fail(fmt.Errorf("下载 php-%s 源码包失败(官方与镜像源均不可用)", rt.Version))
	}
	defer os.Remove(tarPath)

	// 3. 解压到 buildDir
	if f, err := os.Open(tarPath); err != nil {
		return fail(fmt.Errorf("打开源码包失败: %w", err))
	} else {
		log.Logf("下载完成,解压到 %s ...", buildDir)
		err = utils.ExtractTarGzStrip1(f, buildDir)
		f.Close()
		if err != nil {
			return fail(err)
		}
	}

	// 4. configure(make 不经 bash,直接调 ./configure)
	log.Logf("执行 configure(若参数不被该版本识别,任务失败,详见日志)...")
	if err := s.Tasks.Exec(ctx, taskID, log, buildDir, nil, "./configure", phpSourceConfigureArgs(installPath)...); err != nil {
		return fail(fmt.Errorf("configure 失败: %w", err))
	}

	// 5. make -jN → make install
	jobs := phpBuildJobs()
	log.Logf("执行 make -j%d ...", jobs)
	if err := s.Tasks.Exec(ctx, taskID, log, buildDir, nil, "make", "-j"+strconv.Itoa(jobs)); err != nil {
		return fail(fmt.Errorf("make 失败: %w", err))
	}
	log.Logf("执行 make install ...")
	if err := s.Tasks.Exec(ctx, taskID, log, buildDir, nil, "make", "install"); err != nil {
		return fail(fmt.Errorf("make install 失败: %w", err))
	}

	// 6. 后置:php.ini / php-fpm 软链 / composer(可选)
	binDir := filepath.Join(installPath, "bin")
	etcDir := filepath.Join(installPath, "etc")
	if err := os.MkdirAll(etcDir, 0o755); err != nil {
		return fail(fmt.Errorf("创建 etc 目录失败: %w", err))
	}
	_ = os.MkdirAll(binDir, 0o755)
	iniTarget := filepath.Join(etcDir, "php.ini")
	iniProd := filepath.Join(buildDir, "php.ini-production")
	if _, err := os.Stat(iniProd); err == nil {
		log.Logf("复制 php.ini-production → %s", iniTarget)
		if err := s.Tasks.Exec(ctx, taskID, log, "", nil, "cp", iniProd, iniTarget); err != nil {
			return fail(fmt.Errorf("复制 php.ini 失败: %w", err))
		}
	} else {
		log.Logf("源码包缺少 php.ini-production,写入引导 php.ini")
		if err := os.WriteFile(iniTarget, []byte("; "+phpManagedMarker+" php.ini\n"), 0o644); err != nil {
			return fail(fmt.Errorf("写入 php.ini 失败: %w", err))
		}
	}
	fpmBin := filepath.Join(binDir, "php-fpm")
	log.Logf("创建 php-fpm 软链 ...")
	if err := s.Tasks.Exec(ctx, taskID, log, "", nil, "ln", "-sf", "../sbin/php-fpm", fpmBin); err != nil {
		return fail(fmt.Errorf("创建 php-fpm 软链失败: %w", err))
	}
	// composer 可选:失败仅警告,不阻塞安装
	if err := utils.Download(ctx, s.Client, phpComposerURL, filepath.Join(binDir, "composer.phar"), nil); err != nil {
		log.Logf("下载 composer 失败(跳过): %v", err)
	} else {
		sh := fmt.Sprintf("#!/bin/sh\nexec %q %q \"$@\"\n", filepath.Join(binDir, "php"), filepath.Join(binDir, "composer.phar"))
		if err := os.WriteFile(filepath.Join(binDir, "composer"), []byte(sh), 0o755); err != nil {
			log.Logf("写入 composer 命令失败(跳过): %v", err)
		} else {
			log.Logf("composer 安装完成: %s", filepath.Join(binDir, "composer"))
		}
	}

	// 7. 校验
	binPath := filepath.Join(binDir, "php")
	if err := s.Tasks.Exec(ctx, taskID, log, "", nil, binPath, "-v"); err != nil {
		return fail(fmt.Errorf("php 校验失败: %w", err))
	}
	if err := s.Tasks.Exec(ctx, taskID, log, "", nil, fpmBin, "-v"); err != nil {
		return fail(fmt.Errorf("php-fpm 校验失败: %w", err))
	}

	// 8. 落库
	rt.InstallPath = installPath
	rt.BinPath = binPath
	rt.Flavor = model.RuntimeFlavorSource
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
