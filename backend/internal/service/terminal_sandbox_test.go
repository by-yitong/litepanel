package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// bwrap 缺失:明确报错,绝不裸跑。
func TestTerminalSandboxMissingBwrap(t *testing.T) {
	sb := &TerminalSandbox{Username: "alice", Home: t.TempDir(), Bwrap: "/nonexistent/bwrap"}
	if _, err := sb.command("/bin/bash"); err == nil || !strings.Contains(err.Error(), "bubblewrap") {
		t.Fatalf("bwrap 缺失应明确报错,got %v", err)
	}
	svc := NewTerminalService("")
	conn := newFakeTerminalConn()
	done := make(chan struct{})
	go func() { svc.StartSandboxed(conn, sb); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("缺 bwrap 时会话未及时结束")
	}
	joined := strings.Join(conn.frames(), "\n")
	if !strings.Contains(joined, "bubblewrap") {
		t.Fatalf("应向终端提示缺 bubblewrap,frames=%s", joined)
	}
}

// 参数构建:隔离命名空间、本人目录可写、共享只读、系统只读、HOME。
func TestTerminalSandboxArgs(t *testing.T) {
	home := t.TempDir()
	shared := t.TempDir()
	sb := &TerminalSandbox{
		UserID: 2, Username: "alice", Home: home,
		Shared: []SharedSiteMount{{Prefix: "/@shared/bob/example.com", Root: shared, Writable: false}},
	}
	cmd, err := sb.command("/bin/bash")
	if err != nil {
		t.Skipf("环境无 bwrap: %v", err)
	}
	args := strings.Join(cmd.Args, " ")
	for _, want := range []string{
		"--unshare-user", "--uid 100002", "--gid 100002",
		"--unshare-pid", "--unshare-ipc", "--cap-drop ALL", "--clearenv",
		"--ro-bind /usr /usr", "--tmpfs /tmp",
		"--bind " + home + " /home/alice",
		"--ro-bind " + shared + " /home/alice/@shared/bob/example.com",
		"--setenv HOME /home/alice", "--chdir /home/alice",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("参数缺 %q\nargs=%s", want, args)
		}
	}
	if strings.Contains(args, "--ro-bind /etc /etc") || strings.Contains(args, "shadow") {
		t.Fatalf("不应整挂 /etc 或暴露 shadow: %s", args)
	}
}

// 集成:真实 bwrap 里普通用户看不到他人目录、写自己目录成功、只读共享写不了。
func TestTerminalSandboxIsolation(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("环境无 bwrap")
	}
	root := t.TempDir()
	alice := filepath.Join(root, "wwwroot", "alice")
	bob := filepath.Join(root, "wwwroot", "bob")
	sharedRO := filepath.Join(root, "wwwroot", "bob", "ro.example.com")
	sharedRW := filepath.Join(root, "wwwroot", "bob", "rw.example.com")
	dataDir := filepath.Join(root, "data")
	for _, d := range []string{alice, sharedRO, sharedRW, filepath.Join(dataDir, "runtimes"), filepath.Join(dataDir, "bin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(bob, "secret.txt"), []byte("bob-secret"), 0o644)
	_ = os.WriteFile(filepath.Join(dataDir, "litepanel.db"), []byte("db"), 0o644)
	// 假运行环境命令
	fakeBin := filepath.Join(dataDir, "bin", "fakenode")
	_ = os.WriteFile(fakeBin, []byte("#!/bin/sh\necho fake-node-ok\n"), 0o755)

	sb := &TerminalSandbox{
		UserID: 2, Username: "alice", Home: alice, DataDir: dataDir,
		Shared: []SharedSiteMount{
			{Prefix: "/@shared/bob/ro.example.com", Root: sharedRO, Writable: false},
			{Prefix: "/@shared/bob/rw.example.com", Root: sharedRW, Writable: true},
		},
	}
	cmd, err := sb.command("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Join([]string{
		"echo UID=$(id -u)",
		"echo HOME=$HOME",
		"pwd",
		"ls /home",
		"cat " + filepath.Join(bob, "secret.txt") + " 2>/dev/null || echo NO_BOB",
		"cat " + filepath.Join(dataDir, "litepanel.db") + " 2>/dev/null || echo NO_DB",
		"test -e /etc/shadow && echo HAS_SHADOW || echo NO_SHADOW",
		"echo mine > ~/mine.txt && echo WRITE_OWN_OK",
		"echo x > /tmp/t.txt && echo WRITE_TMP_OK",
		"echo x > ~/@shared/bob/ro.example.com/x.txt 2>/dev/null && echo WRITE_RO_BAD || echo WRITE_RO_BLOCKED",
		"echo x > ~/@shared/bob/rw.example.com/x.txt && echo WRITE_RW_OK",
		"touch /usr/x 2>/dev/null && echo WRITE_USR_BAD || echo WRITE_USR_BLOCKED",
		"fakenode",
		"ps aux | wc -l",
	}, "; ")
	cmd.Args = append(cmd.Args, "-c", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("bwrap 运行失败(可能禁用 userns): %v\n%s", err, out)
	}
	text := string(out)
	for _, want := range []string{
		"UID=100002",
		"HOME=/home/alice", "/home/alice", "NO_BOB", "NO_DB", "NO_SHADOW",
		"WRITE_OWN_OK", "WRITE_TMP_OK", "WRITE_RO_BLOCKED", "WRITE_RW_OK",
		"WRITE_USR_BLOCKED", "fake-node-ok",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("输出缺 %q\n%s", want, text)
		}
	}
	if strings.Contains(text, "bob-secret") || strings.Contains(text, "WRITE_RO_BAD") {
		t.Fatalf("隔离失效:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(alice, "mine.txt")); err != nil {
		t.Fatalf("本人目录写入应落盘: %v", err)
	}
}
