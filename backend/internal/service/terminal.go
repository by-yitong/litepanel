package service

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
)

// 终端会话常量。
const (
	terminalMaxSessions   = 5              // 并发会话上限
	terminalReadBufSize   = 8 * 1024       // pty→ws 读缓冲
	terminalReadLimit     = int64(1 << 20) // ws 单条消息读上限 1MB
	terminalShellPath     = "/bin/bash"    // 首选 shell
	terminalShellFallback = "/bin/sh"      // bash 缺失时回退
	terminalTERM          = "xterm-256color"
	terminalInitCols      = 80
	terminalInitRows      = 24
)

// 终端 WS 消息 type 取值。
const (
	terminalMsgInput  = "input"
	terminalMsgResize = "resize"
	terminalMsgOutput = "output"
	terminalMsgExit   = "exit"
)

// TerminalService 管理交互式终端会话(WebSocket + PTY),内部维护会话表与并发上限。
type TerminalService struct {
	DataDir  string // 面板数据目录(沙箱挂载 runtimes/bin 用)
	mu       sync.Mutex
	sessions map[uint64]*terminalSession
	nextID   uint64
	limit    int
}

// terminalSession 会话表登记项。
type terminalSession struct {
	id        uint64
	username  string
	shell     string
	startedAt time.Time
}

// NewTerminalService 创建终端服务;dataDir 供普通用户沙箱只读挂载运行环境。
func NewTerminalService(dataDir string) *TerminalService {
	return &TerminalService{
		DataDir:  dataDir,
		sessions: make(map[uint64]*terminalSession),
		limit:    terminalMaxSessions,
	}
}

// SessionCount 当前并发会话数。
func (s *TerminalService) SessionCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

// tryRegister 原子地登记一个新会话;超出并发上限时返回 false。
func (s *TerminalService) tryRegister(username string) (*terminalSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sessions) >= s.limit {
		return nil, false
	}
	s.nextID++
	sess := &terminalSession{id: s.nextID, username: username, startedAt: time.Now()}
	s.sessions[sess.id] = sess
	return sess, true
}

// unregister 移除会话登记。
func (s *TerminalService) unregister(id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, id)
}

// TerminalConn 抽象 WebSocket 连接(*websocket.Conn 满足),便于测试注入假连接。
type TerminalConn interface {
	ReadMessage() (int, []byte, error)
	WriteMessage(messageType int, data []byte) error
	SetReadLimit(limit int64)
	Close() error
}

// TerminalKeepalive 可选保活能力(*websocket.Conn 满足):未实现时跳过 ping/pong。
type TerminalKeepalive interface {
	SetReadDeadline(t time.Time) error
	SetPongHandler(h func(appData string) error)
	WriteControl(messageType int, data []byte, deadline time.Time) error
}

// 保活参数:30s 一次 ping,读超时 120s(浏览器自动回 pong)。
const (
	terminalPingInterval = 30 * time.Second
	terminalReadTimeout  = 120 * time.Second
)

// Start 在已升级的 WebSocket 连接上运行一个 PTY 会话,阻塞直至会话结束。
// 超出并发上限时:先发 output 提示与 exit -1,再关闭连接并返回。
// cwd 非空时会话工作目录设为该目录(v0.6:普通用户锁定 <wwwroot>/<username>)。
func (s *TerminalService) Start(conn TerminalConn, username, cwd string) {
	ws := &terminalWSWriter{conn: conn}
	conn.SetReadLimit(terminalReadLimit)

	sess, ok := s.tryRegister(username)
	if !ok {
		ws.writeOutput("会话数已达上限(最多 5 个),请先关闭其他终端会话后再试")
		ws.writeExit(-1)
		_ = ws.close()
		return
	}

	shell := terminalShell()
	cmd := exec.Command(shell)
	cmd.Env = terminalEnviron()
	if cwd != "" {
		cmd.Dir = cwd
	}
	s.run(conn, sess, cmd, shell)
}

// StartSandboxed 普通用户终端:bubblewrap 隔离后运行;bwrap 缺失明确报错,不裸跑。
func (s *TerminalService) StartSandboxed(conn TerminalConn, sb *TerminalSandbox) {
	ws := &terminalWSWriter{conn: conn}
	conn.SetReadLimit(terminalReadLimit)
	sess, ok := s.tryRegister(sb.Username)
	if !ok {
		ws.writeOutput("会话数已达上限(最多 5 个),请先关闭其他终端会话后再试")
		ws.writeExit(-1)
		_ = ws.close()
		return
	}
	if sb.DataDir == "" {
		sb.DataDir = s.DataDir
	}
	shell := terminalShell()
	cmd, err := sb.command(shell)
	if err != nil {
		s.unregister(sess.id)
		ws.writeOutput("启动终端失败: " + err.Error())
		ws.writeExit(-1)
		_ = ws.close()
		return
	}
	s.run(conn, sess, cmd, shell)
}

// run 在已升级连接上运行 PTY 命令,阻塞直至会话结束。
func (s *TerminalService) run(conn TerminalConn, sess *terminalSession, cmd *exec.Cmd, shell string) {
	ws := &terminalWSWriter{conn: conn}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: terminalInitRows, Cols: terminalInitCols})
	if err != nil {
		s.unregister(sess.id)
		ws.writeOutput("启动终端失败: " + err.Error())
		ws.writeExit(-1)
		_ = ws.close()
		return
	}
	sess.shell = shell

	// 任一泵结束 → 杀进程,保证其余泵与 Wait 均能退出。
	var killOnce sync.Once
	killProcess := func() {
		killOnce.Do(func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		})
	}
	finished := make(chan struct{})

	// 泵 1:pty → ws(8KB 读缓冲,尾部不完整 UTF-8 序列留待下一块拼接)。
	go func() {
		defer killProcess()
		buf := make([]byte, terminalReadBufSize)
		var pending []byte
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				if len(pending) > 0 {
					chunk = append(pending, chunk...)
				}
				text, rem := terminalSplitUTF8(chunk)
				pending = append(pending[:0], rem...)
				if text != "" {
					ws.writeOutput(text)
				}
			}
			if err != nil {
				return
			}
		}
	}()

	// 泵 2:ws → pty(解析 JSON 文本帧,input 写入 PTY,resize 调整尺寸)。
	// 保活:半开连接(拔线/NAT 超时)会让 ReadMessage 永不返回、会话占坑;
	// 对支持保活的连接启用 ping/pong + 读超时,超时走正常清理路径。
	go func() {
		defer killProcess()
		var ka TerminalKeepalive
		if c, ok := conn.(TerminalKeepalive); ok {
			ka = c
			_ = ka.SetReadDeadline(time.Now().Add(terminalReadTimeout))
			ka.SetPongHandler(func(string) error {
				_ = ka.SetReadDeadline(time.Now().Add(terminalReadTimeout))
				return nil
			})
			stopPing := make(chan struct{})
			defer close(stopPing)
			go func() {
				ticker := time.NewTicker(terminalPingInterval)
				defer ticker.Stop()
				for {
					select {
					case <-ticker.C:
						_ = ka.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second))
					case <-stopPing:
						return
					}
				}
			}()
		}
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if ka != nil {
				_ = ka.SetReadDeadline(time.Now().Add(terminalReadTimeout))
			}
			var msg terminalClientMessage
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg.Type {
			case terminalMsgInput:
				_, _ = ptmx.Write([]byte(msg.Data))
			case terminalMsgResize:
				if msg.Cols > 0 && msg.Rows > 0 {
					_ = pty.Setsize(ptmx, &pty.Winsize{Cols: msg.Cols, Rows: msg.Rows})
				}
			}
		}
	}()

	// 泵 3:进程退出通知 → 发 exit 消息 → 清理会话与连接。
	go func() {
		defer close(finished)
		err := cmd.Wait()
		killProcess()
		ws.writeExit(terminalExitCode(err))
		_ = ptmx.Close()
		_ = ws.close()
		s.unregister(sess.id)
	}()

	<-finished
}

// terminalClientMessage 客户端→服务端消息。
type terminalClientMessage struct {
	Type string `json:"type"`           // input / resize
	Data string `json:"data,omitempty"` // input 载荷
	Cols uint16 `json:"cols,omitempty"` // resize 列数
	Rows uint16 `json:"rows,omitempty"` // resize 行数
}

// terminalServerMessage 服务端→客户端消息。
type terminalServerMessage struct {
	Type string `json:"type"`           // output / exit
	Data string `json:"data,omitempty"` // output 载荷
	Code *int   `json:"code,omitempty"` // exit 退出码
}

// terminalWSWriter 串行化 WebSocket 写(gorilla/websocket 不允许并发写)。
type terminalWSWriter struct {
	mu   sync.Mutex
	conn TerminalConn
}

func (w *terminalWSWriter) writeMessage(msg terminalServerMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.WriteMessage(websocket.TextMessage, data)
}

func (w *terminalWSWriter) writeOutput(text string) {
	w.writeMessage(terminalServerMessage{Type: terminalMsgOutput, Data: text})
}

func (w *terminalWSWriter) writeExit(code int) {
	w.writeMessage(terminalServerMessage{Type: terminalMsgExit, Code: &code})
}

func (w *terminalWSWriter) close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.conn.Close()
}

// terminalSplitUTF8 从字节块中取出开头完整的 UTF-8 文本;尾部不完整的多字节序列作为
// remainder 留待与下一块拼接(长度恒 < 4)。非法字节按有损策略替换为 U+FFFD。
func terminalSplitUTF8(b []byte) (complete string, remainder []byte) {
	var sb strings.Builder
	i := 0
	for i < len(b) {
		n := terminalSeqLen(b[i])
		if n == 0 {
			sb.WriteRune(utf8.RuneError)
			i++
			continue
		}
		// 已可见的续字节若不合法,该序列永远无法补全,立即有损替换
		valid := true
		for j := 1; j < n && i+j < len(b); j++ {
			if b[i+j]&0xC0 != 0x80 {
				valid = false
				break
			}
		}
		if !valid {
			sb.WriteRune(utf8.RuneError)
			i++
			continue
		}
		if i+n > len(b) {
			break // 尾部不完整多字节序列(可见续字节均合法),留待下一块
		}
		sb.Write(b[i : i+n])
		i += n
	}
	return sb.String(), b[i:]
}

// terminalSeqLen 按 UTF-8 首字节推断序列长度;0 表示非法首字节。
func terminalSeqLen(c byte) int {
	switch {
	case c < 0x80:
		return 1
	case c&0xE0 == 0xC0:
		return 2
	case c&0xF0 == 0xE0:
		return 3
	case c&0xF8 == 0xF0:
		return 4
	default:
		return 0
	}
}

// terminalExitCode 从 cmd.Wait 结果提取退出码;非正常退出返回 -1。
func terminalExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

// terminalShell 首选 /bin/bash,LookPath 失败回退 /bin/sh。
func terminalShell() string {
	if _, err := exec.LookPath(terminalShellPath); err == nil {
		return terminalShellPath
	}
	return terminalShellFallback
}

// terminalEnviron 继承当前环境并强制 TERM=xterm-256color。
func terminalEnviron() []string {
	src := os.Environ()
	env := make([]string, 0, len(src)+1)
	for _, kv := range src {
		if strings.HasPrefix(kv, "TERM=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "TERM="+terminalTERM)
}
