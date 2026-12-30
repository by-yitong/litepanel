// Package agentcore 是 LitePanel 内置 server-agent 核心模块(由独立版移植):工具实现与传输无关,
// 经 LP API(/agent/tools)与 MCP(agent_* 工具)暴露,仅管理员可用。
package agentcore

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type Config struct {
	AllowedRoots   []string `json:"allowed_roots"`       // 空或 ["/"] = 全盘
	MaxReadBytes   int64    `json:"max_read_bytes"`      // 默认 1MiB
	MaxOutputBytes int      `json:"max_output_bytes"`    // 默认 64KiB
	DefaultTimeout int      `json:"default_timeout_sec"` // 默认 60
	MaxTimeout     int      `json:"max_timeout_sec"`     // 默认 600
	AuditLog       string   `json:"audit_log"`
	DefaultWorkdir string   `json:"default_workdir"` // exec/job/grep 默认目录
	JobDir         string   `json:"job_dir"`
}

func (c *Config) Defaults() {
	if c.MaxReadBytes <= 0 {
		c.MaxReadBytes = 1 << 20
	}
	if c.MaxOutputBytes <= 0 {
		c.MaxOutputBytes = 64 << 10
	}
	if c.DefaultTimeout <= 0 {
		c.DefaultTimeout = 60
	}
	if c.MaxTimeout <= 0 {
		c.MaxTimeout = 600
	}
}

type Core struct{ Cfg Config }

func New(cfg Config) *Core { cfg.Defaults(); return &Core{Cfg: cfg} }

func (c *Core) allowed(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if len(c.Cfg.AllowedRoots) == 0 {
		return abs, nil
	}
	for _, r := range c.Cfg.AllowedRoots {
		r = filepath.Clean(r)
		if r == "/" || abs == r || strings.HasPrefix(abs, r+"/") {
			return abs, nil
		}
	}
	return "", fmt.Errorf("路径不在允许目录内: %s", abs)
}

func truncate(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	s = s[:max]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s, true
}

type Tool struct {
	Name        string                                 `json:"name"`
	Description string                                 `json:"description"`
	InputSchema map[string]any                         `json:"inputSchema"`
	Run         func(args map[string]any) (any, error) `json:"-"`
}

func str(args map[string]any, k string) string {
	if v, ok := args[k].(string); ok {
		return v
	}
	return ""
}
func num(args map[string]any, k string, def int) int {
	if v, ok := args[k].(float64); ok {
		return int(v)
	}
	return def
}
func boolean(args map[string]any, k string) bool {
	v, _ := args[k].(bool)
	return v
}

func schema(props map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}
func prop(t, d string) map[string]any { return map[string]any{"type": t, "description": d} }

func (c *Core) Tools() []Tool {
	return []Tool{
		{"read_file", "读文件。offset/limit 按行（1起）；二进制返回 base64。", schema(map[string]any{
			"path": prop("string", "绝对路径"), "offset": prop("integer", "起始行"), "limit": prop("integer", "行数")}, "path"),
			func(a map[string]any) (any, error) { return c.readFile(a) }},
		{"write_file", "写文件（覆盖或追加），自动建父目录。content_base64 优先于 content。", schema(map[string]any{
			"path": prop("string", "绝对路径"), "content": prop("string", "文本内容"),
			"content_base64": prop("string", "base64内容"), "append": prop("boolean", "追加"), "mode": prop("string", "八进制权限如 0644")}, "path"),
			func(a map[string]any) (any, error) { return c.writeFile(a) }},
		{"edit_file", "精确替换：old_text 必须恰好出现一次（或 replace_all=true）。", schema(map[string]any{
			"path": prop("string", "绝对路径"), "old_text": prop("string", "原文"), "new_text": prop("string", "新文"),
			"replace_all": prop("boolean", "全部替换")}, "path", "old_text", "new_text"),
			func(a map[string]any) (any, error) { return c.editFile(a) }},
		{"list_dir", "列目录（名称/类型/大小/修改时间）。", schema(map[string]any{
			"path": prop("string", "目录，默认 /")}),
			func(a map[string]any) (any, error) { return c.listDir(a) }},
		{"exec", "跑 shell 命令（bash -c），带超时/工作目录/输出截断。", schema(map[string]any{
			"command": prop("string", "命令"), "workdir": prop("string", "工作目录"),
			"timeout_sec": prop("integer", "超时秒"), "stdin": prop("string", "标准输入")}, "command"),
			func(a map[string]any) (any, error) { return c.execCmd(a) }},
		{"system_info", "系统信息：主机名/内核/CPU/内存/磁盘/负载/运行时间。", schema(map[string]any{}),
			func(a map[string]any) (any, error) { return c.systemInfo() }},
		{"process_list", "进程列表（按内存排序，可按关键词过滤）。", schema(map[string]any{
			"filter": prop("string", "关键词"), "limit": prop("integer", "条数默认30")}),
			func(a map[string]any) (any, error) { return c.processList(a) }},
		{"job_start", "后台跑长任务（构建等），立即返回任务id，输出写日志文件。", schema(map[string]any{
			"command": prop("string", "命令"), "workdir": prop("string", "工作目录")}, "command"),
			func(a map[string]any) (any, error) { return c.jobStart(a) }},
		{"job_status", "查后台任务状态与输出尾部。", schema(map[string]any{
			"id": prop("string", "任务id"), "tail_bytes": prop("integer", "输出尾部字节")}, "id"),
			func(a map[string]any) (any, error) { return c.jobGet(a) }},
		{"job_list", "列后台任务。", schema(map[string]any{}),
			func(a map[string]any) (any, error) { return c.jobList(a) }},
		{"job_kill", "停后台任务。", schema(map[string]any{
			"id": prop("string", "任务id")}, "id"),
			func(a map[string]any) (any, error) { return c.jobKill(a) }},
		{"grep", "文件内容搜索（ripgrep/grep），默认搜默认工作目录。", schema(map[string]any{
			"pattern": prop("string", "正则"), "path": prop("string", "目录/文件"),
			"glob": prop("string", "如 *.go"), "fixed": prop("boolean", "固定字符串"),
			"limit": prop("integer", "最多条数默认100")}, "pattern"),
			func(a map[string]any) (any, error) { return c.grepFiles(a) }},
	}
}

func (c *Core) Call(name string, args map[string]any) (any, error) {
	for _, t := range c.Tools() {
		if t.Name == name {
			return t.Run(args)
		}
	}
	return nil, fmt.Errorf("未知工具: %s", name)
}

func (c *Core) readFile(a map[string]any) (any, error) {
	p, err := c.allowed(str(a, "path"))
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, fmt.Errorf("%s 是目录，用 list_dir", p)
	}
	data, err := io.ReadAll(io.LimitReader(f, c.Cfg.MaxReadBytes+1))
	if err != nil {
		return nil, err
	}
	trunc := int64(len(data)) > c.Cfg.MaxReadBytes
	if trunc {
		data = data[:c.Cfg.MaxReadBytes]
	}
	if !utf8.Valid(data) {
		return map[string]any{"path": p, "size": st.Size(), "encoding": "base64",
			"content_base64": base64.StdEncoding.EncodeToString(data), "truncated": trunc}, nil
	}
	content := string(data)
	offset, limit := num(a, "offset", 0), num(a, "limit", 0)
	totalLines := strings.Count(content, "\n")
	if offset > 0 || limit > 0 {
		lines := strings.SplitAfter(content, "\n")
		start := offset - 1
		if start < 0 {
			start = 0
		}
		if start > len(lines) {
			start = len(lines)
		}
		end := len(lines)
		if limit > 0 && start+limit < end {
			end = start + limit
		}
		content = strings.Join(lines[start:end], "")
	}
	return map[string]any{"path": p, "size": st.Size(), "content": content,
		"total_lines": totalLines, "truncated": trunc}, nil
}

func (c *Core) writeFile(a map[string]any) (any, error) {
	p, err := c.allowed(str(a, "path"))
	if err != nil {
		return nil, err
	}
	var data []byte
	if b64 := str(a, "content_base64"); b64 != "" {
		data, err = base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, fmt.Errorf("content_base64 解码失败: %w", err)
		}
	} else {
		data = []byte(str(a, "content"))
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	mode := os.FileMode(0o644)
	if m := str(a, "mode"); m != "" {
		v, err := strconv.ParseUint(m, 8, 32)
		if err != nil {
			return nil, fmt.Errorf("mode 非八进制: %s", m)
		}
		mode = os.FileMode(v)
	}
	if boolean(a, "append") {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, mode)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if _, err := f.Write(data); err != nil {
			return nil, err
		}
	} else {
		tmp := p + ".agent-tmp"
		if err := os.WriteFile(tmp, data, mode); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, p); err != nil {
			os.Remove(tmp)
			return nil, err
		}
	}
	st, _ := os.Stat(p)
	size := int64(-1)
	if st != nil {
		size = st.Size()
	}
	return map[string]any{"path": p, "written": len(data), "size": size}, nil
}

func (c *Core) editFile(a map[string]any) (any, error) {
	p, err := c.allowed(str(a, "path"))
	if err != nil {
		return nil, err
	}
	oldT, newT := str(a, "old_text"), str(a, "new_text")
	if oldT == "" {
		return nil, fmt.Errorf("old_text 不能为空")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	content := string(data)
	n := strings.Count(content, oldT)
	if n == 0 {
		return nil, fmt.Errorf("old_text 未找到")
	}
	if n > 1 && !boolean(a, "replace_all") {
		return nil, fmt.Errorf("old_text 出现 %d 次，加更多上下文或 replace_all=true", n)
	}
	repl := 1
	if boolean(a, "replace_all") {
		content = strings.ReplaceAll(content, oldT, newT)
		repl = n
	} else {
		content = strings.Replace(content, oldT, newT, 1)
	}
	st, _ := os.Stat(p)
	mode := os.FileMode(0o644)
	if st != nil {
		mode = st.Mode().Perm()
	}
	tmp := p + ".agent-tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	return map[string]any{"path": p, "replacements": repl}, nil
}

func (c *Core) listDir(a map[string]any) (any, error) {
	p := str(a, "path")
	if p == "" {
		p = "/"
	}
	p, err := c.allowed(p)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	type ent struct {
		Name string `json:"name"`
		Dir  bool   `json:"dir"`
		Size int64  `json:"size"`
		Mode string `json:"mode"`
		Mod  string `json:"modified"`
	}
	out := []ent{}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, ent{e.Name(), e.IsDir(), info.Size(),
			info.Mode().String(), info.ModTime().Format(time.RFC3339)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return out[i].Name < out[j].Name
	})
	return map[string]any{"path": p, "entries": out}, nil
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
	hit bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len() < l.max {
		n := l.max - l.buf.Len()
		if n > len(p) {
			n = len(p)
		}
		l.buf.Write(p[:n])
		if n < len(p) {
			l.hit = true
		}
	} else {
		l.hit = true
	}
	return len(p), nil
}

func (c *Core) execCmd(a map[string]any) (any, error) {
	cmdStr := str(a, "command")
	if cmdStr == "" {
		return nil, fmt.Errorf("command 不能为空")
	}
	timeout := num(a, "timeout_sec", c.Cfg.DefaultTimeout)
	if timeout <= 0 {
		timeout = c.Cfg.DefaultTimeout
	}
	if timeout > c.Cfg.MaxTimeout {
		timeout = c.Cfg.MaxTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", cmdStr)
	wd := str(a, "workdir")
	if wd == "" {
		wd = c.Cfg.DefaultWorkdir
	}
	if wd != "" {
		abs, err := c.allowed(wd)
		if err != nil {
			return nil, err
		}
		cmd.Dir = abs
	}
	if stdin := str(a, "stdin"); stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out := &limitedBuffer{max: c.Cfg.MaxOutputBytes}
	errBuf := &limitedBuffer{max: c.Cfg.MaxOutputBytes}
	cmd.Stdout, cmd.Stderr = out, errBuf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	start := time.Now()
	err := cmd.Run()
	exit := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		} else {
			exit = -1
		}
	}
	stdout, _ := truncate(out.buf.String(), c.Cfg.MaxOutputBytes)
	stderr, _ := truncate(errBuf.buf.String(), c.Cfg.MaxOutputBytes)
	return map[string]any{
		"exit_code": exit, "stdout": stdout, "stderr": stderr,
		"stdout_truncated": out.hit, "stderr_truncated": errBuf.hit,
		"timed_out":   ctx.Err() == context.DeadlineExceeded,
		"duration_ms": time.Since(start).Milliseconds(),
	}, nil
}

func readTrim(p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

func (c *Core) systemInfo() (any, error) {
	host, _ := os.Hostname()
	info := map[string]any{
		"hostname": host, "os": runtime.GOOS, "arch": runtime.GOARCH,
		"kernel":  readTrim("/proc/sys/kernel/osrelease"),
		"cpus":    runtime.NumCPU(),
		"loadavg": readTrim("/proc/loadavg"),
		"uptime_sec": func() float64 {
			f := strings.Fields(readTrim("/proc/uptime"))
			if len(f) > 0 {
				v, _ := strconv.ParseFloat(f[0], 64)
				return v
			}
			return 0
		}(),
	}
	mem := map[string]int64{}
	for _, line := range strings.Split(readTrim("/proc/meminfo"), "\n") {
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			v, _ := strconv.ParseInt(parts[1], 10, 64)
			mem[strings.TrimSuffix(parts[0], ":")] = v * 1024
		}
	}
	info["mem_total"] = mem["MemTotal"]
	info["mem_available"] = mem["MemAvailable"]
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err == nil {
		info["disk_total"] = int64(st.Blocks) * st.Bsize
		info["disk_free"] = int64(st.Bavail) * st.Bsize
	}
	if b, err := json.Marshal(info); err == nil {
		_ = b
	}
	return info, nil
}

func (c *Core) processList(a map[string]any) (any, error) {
	limit := num(a, "limit", 30)
	if limit <= 0 {
		limit = 30
	}
	args := []string{"-eo", "pid,user,%cpu,%mem,rss,etime,comm", "--sort=-rss"}
	out, err := exec.Command("ps", args...).Output()
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	filter := strings.ToLower(str(a, "filter"))
	rows := []string{}
	for i, l := range lines {
		if i == 0 {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(l), filter) {
			continue
		}
		rows = append(rows, strings.TrimSpace(l))
		if len(rows) >= limit {
			break
		}
	}
	return map[string]any{"header": "PID USER %CPU %MEM RSS(KB) ELAPSED COMM", "processes": rows}, nil
}
