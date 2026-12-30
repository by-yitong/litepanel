package agentcore

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

type job struct {
	ID       string     `json:"id"`
	Command  string     `json:"command"`
	Workdir  string     `json:"workdir"`
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`
	ExitCode *int       `json:"exit_code,omitempty"`
	Running  bool       `json:"running"`
	logPath  string
	cmd      *exec.Cmd
}

var (
	jobsMu sync.Mutex
	jobs   = map[string]*job{}
)

func (c *Core) jobDir() string {
	d := filepath.Join(os.TempDir(), "litepanel-agent-jobs")
	if c.Cfg.JobDir != "" {
		d = c.Cfg.JobDir
	}
	os.MkdirAll(d, 0o755)
	return d
}

func (c *Core) jobStart(a map[string]any) (any, error) {
	cmdStr := str(a, "command")
	if cmdStr == "" {
		return nil, fmt.Errorf("command 不能为空")
	}
	wd := str(a, "workdir")
	if wd == "" {
		wd = c.Cfg.DefaultWorkdir
	}
	if wd != "" {
		abs, err := c.allowed(wd)
		if err != nil {
			return nil, err
		}
		wd = abs
	}
	b := make([]byte, 6)
	rand.Read(b)
	id := "job-" + hex.EncodeToString(b)
	logPath := filepath.Join(c.jobDir(), id+".log")
	f, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("bash", "-c", cmdStr)
	cmd.Dir = wd
	cmd.Stdout, cmd.Stderr = f, f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		f.Close()
		return nil, err
	}
	j := &job{ID: id, Command: cmdStr, Workdir: wd, Started: time.Now(), Running: true, logPath: logPath, cmd: cmd}
	jobsMu.Lock()
	jobs[id] = j
	jobsMu.Unlock()
	go func() {
		err := cmd.Wait()
		f.Close()
		now := time.Now()
		exit := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				exit = ee.ExitCode()
			} else {
				exit = -1
			}
		}
		jobsMu.Lock()
		j.Running = false
		j.Finished = &now
		j.ExitCode = &exit
		jobsMu.Unlock()
	}()
	return map[string]any{"id": id, "command": cmdStr, "workdir": wd, "log": logPath, "running": true}, nil
}

func (c *Core) jobGet(a map[string]any) (any, error) {
	id := str(a, "id")
	jobsMu.Lock()
	j, ok := jobs[id]
	jobsMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("任务不存在: %s（服务重启后任务表清空，日志文件仍在 jobs 目录）", id)
	}
	// 读日志尾部
	tail := num(a, "tail_bytes", c.Cfg.MaxOutputBytes)
	if tail <= 0 || tail > c.Cfg.MaxOutputBytes {
		tail = c.Cfg.MaxOutputBytes
	}
	var output string
	trunc := false
	if data, err := os.ReadFile(j.logPath); err == nil {
		if len(data) > tail {
			data = data[len(data)-tail:]
			trunc = true
		}
		output = string(data)
	}
	res := map[string]any{"id": j.ID, "command": j.Command, "workdir": j.Workdir,
		"running": j.Running, "started": j.Started.Format(time.RFC3339),
		"output": output, "output_truncated_head": trunc, "log": j.logPath}
	if j.ExitCode != nil {
		res["exit_code"] = *j.ExitCode
	}
	if j.Finished != nil {
		res["finished"] = j.Finished.Format(time.RFC3339)
		res["duration_ms"] = j.Finished.Sub(j.Started).Milliseconds()
	}
	return res, nil
}

func (c *Core) jobList(a map[string]any) (any, error) {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	out := []map[string]any{}
	for _, j := range jobs {
		m := map[string]any{"id": j.ID, "command": j.Command, "running": j.Running,
			"started": j.Started.Format(time.RFC3339)}
		if j.ExitCode != nil {
			m["exit_code"] = *j.ExitCode
		}
		out = append(out, m)
	}
	return map[string]any{"jobs": out}, nil
}

func (c *Core) jobKill(a map[string]any) (any, error) {
	id := str(a, "id")
	jobsMu.Lock()
	j, ok := jobs[id]
	jobsMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("任务不存在: %s", id)
	}
	if !j.Running || j.cmd == nil || j.cmd.Process == nil {
		return map[string]any{"id": id, "running": false, "note": "已结束"}, nil
	}
	syscall.Kill(-j.cmd.Process.Pid, syscall.SIGTERM)
	return map[string]any{"id": id, "killed": true}, nil
}

// grep 文件搜索：优先 ripgrep，其次 grep -rn
func (c *Core) grepFiles(a map[string]any) (any, error) {
	pattern := str(a, "pattern")
	if pattern == "" {
		return nil, fmt.Errorf("pattern 不能为空")
	}
	path := str(a, "path")
	if path == "" {
		path = c.Cfg.DefaultWorkdir
	}
	if path == "" {
		path = "/"
	}
	abs, err := c.allowed(path)
	if err != nil {
		return nil, err
	}
	limit := num(a, "limit", 100)
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if _, err := regexp.Compile(pattern); err != nil && !boolean(a, "fixed") {
		return nil, fmt.Errorf("正则无效: %w", err)
	}
	var cmd *exec.Cmd
	if rg, err := exec.LookPath("rg"); err == nil {
		args := []string{"-n", "--no-heading", "--max-count", "5", "-m", "5"}
		if boolean(a, "fixed") {
			args = append(args, "-F")
		}
		if g := str(a, "glob"); g != "" {
			args = append(args, "-g", g)
		}
		args = append(args, "--", pattern, abs)
		cmd = exec.Command(rg, args...)
	} else {
		args := []string{"-rn", "--exclude-dir=.git", "--exclude-dir=node_modules", "--binary-files=without-match"}
		if boolean(a, "fixed") {
			args = append(args, "-F")
		}
		if g := str(a, "glob"); g != "" {
			args = append(args, "--include="+g)
		}
		args = append(args, "--", pattern, abs)
		cmd = exec.Command("grep", args...)
	}
	out := &limitedBuffer{max: c.Cfg.MaxOutputBytes}
	cmd.Stdout = out
	cmd.Stderr = &limitedBuffer{max: 4096}
	cmd.Run() // grep 无匹配 exit 1 正常
	lines := []string{}
	for _, l := range strings.Split(strings.TrimRight(out.buf.String(), "\n"), "\n") {
		if l == "" {
			continue
		}
		if len(l) > 500 {
			l = l[:500]
		}
		lines = append(lines, l)
		if len(lines) >= limit {
			break
		}
	}
	return map[string]any{"pattern": pattern, "path": abs, "matches": lines,
		"count": len(lines), "truncated": out.hit || len(lines) >= limit}, nil
}
