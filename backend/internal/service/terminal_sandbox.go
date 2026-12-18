package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// TerminalSandbox 普通用户终端的 bubblewrap 隔离描述。
// 管理员不走沙箱;普通用户只能看到本人目录、被共享目录与只读系统目录。
type TerminalSandbox struct {
	UserID   uint // 面板用户 ID,映射运行 uid/gid(100000+ID),沙箱内绝不为 root
	Username string
	Home     string            // 宿主路径:<wwwroot>/<username>,沙箱内挂到 /home/<username>(同时保留宿主路径别名)
	Shared   []SharedSiteMount // 被共享站点,按 Writable 决定 bind / ro-bind
	DataDir  string            // 面板数据目录(仅取 runtimes/bin 子目录只读挂载)
	Bwrap    string            // bwrap 路径,空则 LookPath(测试可注入不存在的路径)
}

// sandboxHome 沙箱内 HOME。
func (sb *TerminalSandbox) sandboxHome() string {
	return "/home/" + sb.Username
}

// command 构建 bwrap 命令; bwrap 缺失时返回明确错误,绝不静默裸跑。
func (sb *TerminalSandbox) command(shell string) (*exec.Cmd, error) {
	bwrap := sb.Bwrap
	if bwrap == "" {
		p, err := exec.LookPath("bwrap")
		if err != nil {
			return nil, fmt.Errorf("未安装 bubblewrap(bwrap),普通用户终端已禁用以避免越权访问,请管理员安装 bubblewrap 后重试")
		}
		bwrap = p
	} else if _, err := os.Stat(bwrap); err != nil {
		return nil, fmt.Errorf("未安装 bubblewrap(bwrap),普通用户终端已禁用以避免越权访问,请管理员安装 bubblewrap 后重试")
	}
	if sb.Username == "" || sb.Home == "" {
		return nil, fmt.Errorf("终端沙箱参数不完整")
	}
	if err := os.MkdirAll(sb.Home, 0o755); err != nil {
		return nil, fmt.Errorf("创建用户目录失败: %w", err)
	}

	uid := PanelUID(sb.UserID)
	uidStr := strconv.FormatUint(uint64(uid), 10)
	// root 面板:本人目录属主交给映射身份、可写共享加 ACL,降权后仍可写;
	// 非 root 面板(开发环境)靠 userns 映射显示普通身份,文件访问仍为面板用户。
	ensureOrdinaryOwnership(sb.Home, uid, sb.Shared)
	args := []string{
		"--unshare-user", "--uid", uidStr, "--gid", uidStr,
		"--unshare-pid", "--unshare-ipc", "--unshare-uts",
		"--hostname", "litepanel",
		"--die-with-parent",
		"--cap-drop", "ALL",
		"--clearenv",
	}
	// 系统目录只读:usr 整体;/bin 等为软链时建软链,否则只读绑定。
	args = append(args, "--ro-bind", "/usr", "/usr")
	for _, d := range []string{"/bin", "/sbin", "/lib", "/lib64"} {
		if target, err := os.Readlink(d); err == nil {
			args = append(args, "--symlink", target, d)
		} else if _, err := os.Stat(d); err == nil {
			args = append(args, "--ro-bind", d, d)
		}
	}
	// /etc 只挂必要文件(整挂会暴露 shadow 等敏感文件)。
	for _, f := range []string{
		"/etc/passwd", "/etc/group", "/etc/nsswitch.conf", "/etc/resolv.conf",
		"/etc/hosts", "/etc/localtime", "/etc/ld.so.cache",
	} {
		if _, err := os.Stat(f); err == nil {
			args = append(args, "--ro-bind", f, f)
		}
	}
	for _, d := range []string{"/etc/ssl", "/etc/ca-certificates", "/etc/pki"} {
		if _, err := os.Stat(d); err == nil {
			args = append(args, "--ro-bind", d, d)
		}
	}
	args = append(args,
		"--proc", "/proc",
		"--dev", "/dev",
		"--tmpfs", "/tmp",
		"--dir", "/run",
		"--dir", "/home",
	)
	// 本人目录可写:HOME 与宿主路径双挂载(站点配置里的绝对路径仍可用)。
	home := sb.sandboxHome()
	args = append(args, "--bind", sb.Home, home)
	if filepath.Clean(sb.Home) != home {
		args = append(args, "--bind", sb.Home, sb.Home)
	}
	// 被共享目录:挂到 ~/​@shared/<owner>/<name>,只读共享用 ro-bind。
	for _, m := range sb.Shared {
		if m.Root == "" {
			continue
		}
		if _, err := os.Stat(m.Root); err != nil {
			continue
		}
		dest := filepath.Join(home, strings.TrimPrefix(m.Prefix, "/"))
		kind := "--ro-bind"
		if m.Writable {
			kind = "--bind"
		}
		args = append(args, kind, m.Root, dest)
	}
	// 面板运行环境只读挂载(保留宿主路径,bin 软链指向 runtimes 绝对路径)。
	pathDirs := []string{}
	if sb.DataDir != "" {
		for _, sub := range []string{"runtimes", "bin"} {
			dir := filepath.Join(sb.DataDir, sub)
			if _, err := os.Stat(dir); err == nil {
				args = append(args, "--ro-bind", dir, dir)
				if sub == "bin" {
					pathDirs = append(pathDirs, dir)
				}
			}
		}
	}
	pathDirs = append(pathDirs, "/usr/local/bin", "/usr/bin", "/bin")
	lang := os.Getenv("LANG")
	if lang == "" {
		lang = "C.UTF-8"
	}
	args = append(args,
		"--setenv", "HOME", home,
		"--setenv", "USER", sb.Username,
		"--setenv", "LOGNAME", sb.Username,
		"--setenv", "SHELL", shell,
		"--setenv", "TERM", terminalTERM,
		"--setenv", "LANG", lang,
		"--setenv", "PATH", strings.Join(pathDirs, ":"),
		"--setenv", "TMPDIR", "/tmp",
		"--chdir", home,
		shell,
	)
	cmd := exec.Command(bwrap, args...)
	if os.Geteuid() == 0 {
		// 真降权:bwrap 进程本身以映射 uid 运行,沙箱内外都不是 root
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Credential: &syscall.Credential{Uid: uid, Gid: uid},
		}
	}
	return cmd, nil
}
