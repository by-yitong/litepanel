package service

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// --- UTF-8 跨读切分 ---

func TestTerminalSplitUTF8ASCII(t *testing.T) {
	complete, rem := terminalSplitUTF8([]byte("hello world 123"))
	if complete != "hello world 123" || len(rem) != 0 {
		t.Fatalf("纯 ASCII 应完整返回: complete=%q rem=%v", complete, rem)
	}
}

func TestTerminalSplitUTF8CompleteMultibyte(t *testing.T) {
	full := "中文字😀!ok" // 2/3/4 字节混合 + ASCII
	complete, rem := terminalSplitUTF8([]byte(full))
	if complete != full || len(rem) != 0 {
		t.Fatalf("完整多字节应全部返回: complete=%q rem=%v", complete, rem)
	}
}

func TestTerminalSplitUTF8TruncatedTwoByte(t *testing.T) {
	// "é" = C3 A9,截断在第 2 字节中间:只给首字节
	complete, rem := terminalSplitUTF8([]byte{0xC3})
	if complete != "" || len(rem) != 1 || rem[0] != 0xC3 {
		t.Fatalf("截断 2 字节序列: complete=%q rem=%v", complete, rem)
	}
	// 拼上尾字节后应得到完整字符
	complete, rem = terminalSplitUTF8(append(rem, 0xA9))
	if complete != "é" || len(rem) != 0 {
		t.Fatalf("补全 2 字节序列: complete=%q rem=%v", complete, rem)
	}
}

func TestTerminalSplitUTF8TruncatedThreeByte(t *testing.T) {
	// "中" = E4 B8 AD,逐字节喂入
	var pending []byte
	var got strings.Builder
	for _, b := range []byte("中") {
		pending = append(pending, b)
		text, rem := terminalSplitUTF8(pending)
		got.WriteString(text)
		pending = append(pending[:0], rem...)
		if len(rem) >= 4 {
			t.Fatalf("remainder 应恒小于 4 字节: %v", rem)
		}
	}
	if got.String() != "中" || len(pending) != 0 {
		t.Fatalf("逐字节拼接结果: got=%q pending=%v", got.String(), pending)
	}
}

func TestTerminalSplitUTF8TruncatedFourByte(t *testing.T) {
	// 😀 = F0 9F 98 80,给前 3 字节
	complete, rem := terminalSplitUTF8([]byte{0xF0, 0x9F, 0x98})
	if complete != "" || len(rem) != 3 {
		t.Fatalf("截断 4 字节序列: complete=%q rem=%v", complete, rem)
	}
	complete, rem = terminalSplitUTF8(append(rem, 0x80))
	if complete != "😀" || len(rem) != 0 {
		t.Fatalf("补全 4 字节序列: complete=%q rem=%v", complete, rem)
	}
}

func TestTerminalSplitUTF8LossyInvalid(t *testing.T) {
	// 非法首字节(0xFF)按有损策略替换为 U+FFFD
	complete, rem := terminalSplitUTF8([]byte{0xFF, 'a'})
	if complete != "\uFFFDa" || len(rem) != 0 {
		t.Fatalf("非法字节应有损替换: complete=%q rem=%v", complete, rem)
	}
	// 多字节首字节后跟非续字节:首字节替换,后续 ASCII 保留
	complete, rem = terminalSplitUTF8([]byte{0xE4, 'A'})
	if complete != "\uFFFDA" || len(rem) != 0 {
		t.Fatalf("损坏序列应有损替换: complete=%q rem=%v", complete, rem)
	}
}

func TestTerminalSplitUTF8ByteByByte(t *testing.T) {
	// 模拟泵的跨块拼接:任意按字节切块,最终拼回应还原原文
	full := "hi 中文字 é😀! done\r\n"
	var got strings.Builder
	var pending []byte
	for _, b := range []byte(full) {
		pending = append(pending, b)
		text, rem := terminalSplitUTF8(pending)
		got.WriteString(text)
		pending = append(pending[:0], rem...)
	}
	if got.String() != full {
		t.Fatalf("逐字节切块拼接结果不一致:\n got=%q\nwant=%q", got.String(), full)
	}
}

// --- 消息结构 marshal/unmarshal ---

func TestTerminalClientMessageJSON(t *testing.T) {
	b, err := json.Marshal(terminalClientMessage{Type: terminalMsgInput, Data: "ls -la\r\n"})
	if err != nil {
		t.Fatalf("marshal input 失败: %v", err)
	}
	if want := `{"type":"input","data":"ls -la\r\n"}`; string(b) != want {
		t.Fatalf("input 帧序列化: got=%s want=%s", b, want)
	}

	var resize terminalClientMessage
	if err := json.Unmarshal([]byte(`{"type":"resize","cols":120,"rows":40}`), &resize); err != nil {
		t.Fatalf("unmarshal resize 失败: %v", err)
	}
	if resize.Type != "resize" || resize.Cols != 120 || resize.Rows != 40 {
		t.Fatalf("resize 帧解析: %+v", resize)
	}

	// 未知字段忽略、未知 type 不报错
	var unknown terminalClientMessage
	if err := json.Unmarshal([]byte(`{"type":"ping","extra":1}`), &unknown); err != nil || unknown.Type != "ping" {
		t.Fatalf("未知消息应容忍: %+v err=%v", unknown, err)
	}
}

func TestTerminalServerMessageJSON(t *testing.T) {
	b, err := json.Marshal(terminalServerMessage{Type: terminalMsgOutput, Data: "hello"})
	if err != nil {
		t.Fatalf("marshal output 失败: %v", err)
	}
	if want := `{"type":"output","data":"hello"}`; string(b) != want {
		t.Fatalf("output 帧序列化: got=%s want=%s", b, want)
	}

	// exit 帧必须携带 code,即使为 0
	zero := 0
	b, err = json.Marshal(terminalServerMessage{Type: terminalMsgExit, Code: &zero})
	if err != nil {
		t.Fatalf("marshal exit 失败: %v", err)
	}
	if want := `{"type":"exit","code":0}`; string(b) != want {
		t.Fatalf("exit(0) 帧序列化: got=%s want=%s", b, want)
	}

	neg := -1
	b, _ = json.Marshal(terminalServerMessage{Type: terminalMsgExit, Code: &neg})
	if want := `{"type":"exit","code":-1}`; string(b) != want {
		t.Fatalf("exit(-1) 帧序列化: got=%s want=%s", b, want)
	}
}

// --- 会话上限(假 session 注入)---

func TestTerminalSessionLimit(t *testing.T) {
	svc := NewTerminalService("")
	for i := 0; i < terminalMaxSessions; i++ {
		if _, ok := svc.tryRegister("fake"); !ok {
			t.Fatalf("第 %d 个会话应能登记", i+1)
		}
	}
	if got := svc.SessionCount(); got != terminalMaxSessions {
		t.Fatalf("会话数: got=%d want=%d", got, terminalMaxSessions)
	}

	// 超限连接:先 output 提示后 exit(-1),随后关闭
	conn := newFakeTerminalConn()
	done := make(chan struct{})
	go func() {
		svc.Start(conn, "extra", "")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("超限会话未及时结束")
	}

	frames := conn.frames()
	if len(frames) != 2 {
		t.Fatalf("超限应发 2 帧(output+exit),got %d: %v", len(frames), frames)
	}
	var first, second terminalServerMessage
	if err := json.Unmarshal([]byte(frames[0]), &first); err != nil {
		t.Fatalf("解析第 1 帧失败: %v", err)
	}
	if err := json.Unmarshal([]byte(frames[1]), &second); err != nil {
		t.Fatalf("解析第 2 帧失败: %v", err)
	}
	if first.Type != terminalMsgOutput || !strings.Contains(first.Data, "上限") {
		t.Fatalf("第 1 帧应为上限提示: %+v", first)
	}
	if second.Type != terminalMsgExit || second.Code == nil || *second.Code != -1 {
		t.Fatalf("第 2 帧应为 exit(-1): %+v", second)
	}
	if !conn.isClosed() {
		t.Fatal("超限后应关闭连接")
	}
	if got := svc.SessionCount(); got != terminalMaxSessions {
		t.Fatalf("超限连接不应占用名额: got=%d", got)
	}

	// 释放一个名额后应可再次登记
	for id := range svc.sessions {
		svc.unregister(id)
		break
	}
	if _, ok := svc.tryRegister("new"); !ok {
		t.Fatal("释放名额后应能再次登记")
	}
}

// --- 端到端(真实 bash PTY,环境无 bash 时跳过)---

func TestTerminalStartSessionEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("/bin/bash"); err != nil {
		t.Skip("环境无 /bin/bash,跳过端到端测试")
	}
	svc := NewTerminalService("")
	conn := newFakeTerminalConn()
	done := make(chan struct{})
	go func() {
		svc.Start(conn, "tester", "")
		close(done)
	}()

	conn.send(`{"type":"input","data":"echo litepanel_$((20+3))\r"}`)
	terminalWaitFrame(t, conn, func(m terminalServerMessage) bool {
		return m.Type == terminalMsgOutput && strings.Contains(m.Data, "litepanel_23")
	}, "echo 输出")

	conn.send(`{"type":"input","data":"exit\r"}`)
	terminalWaitFrame(t, conn, func(m terminalServerMessage) bool {
		return m.Type == terminalMsgExit && m.Code != nil && *m.Code == 0
	}, "exit(0)")

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Start 在会话结束后未返回")
	}
	if got := svc.SessionCount(); got != 0 {
		t.Fatalf("会话结束后会话表应为空: got=%d", got)
	}
}

// terminalWaitFrame 轮轮等待首条匹配的服务端帧,超时 Fatal。
func terminalWaitFrame(t *testing.T, c *fakeTerminalConn, match func(terminalServerMessage) bool, desc string) terminalServerMessage {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		for _, f := range c.frames() {
			var msg terminalServerMessage
			if json.Unmarshal([]byte(f), &msg) == nil && match(msg) {
				return msg
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("等待 %s 帧超时,已收到: %v", desc, c.frames())
	return terminalServerMessage{}
}

// --- 假连接(实现 TerminalConn)---

type fakeTerminalConn struct {
	mu        sync.Mutex
	written   []string
	inbox     chan []byte
	closed    chan struct{}
	closeOnce sync.Once
	readLimit int64
}

func newFakeTerminalConn() *fakeTerminalConn {
	return &fakeTerminalConn{inbox: make(chan []byte, 16), closed: make(chan struct{})}
}

func (c *fakeTerminalConn) send(s string) {
	select {
	case c.inbox <- []byte(s):
	case <-c.closed:
	}
}

func (c *fakeTerminalConn) ReadMessage() (int, []byte, error) {
	select {
	case b, ok := <-c.inbox:
		if !ok {
			return 0, nil, errors.New("connection closed")
		}
		return websocket.TextMessage, b, nil
	case <-c.closed:
		return 0, nil, errors.New("connection closed")
	}
}

func (c *fakeTerminalConn) WriteMessage(messageType int, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.written = append(c.written, string(data))
	return nil
}

func (c *fakeTerminalConn) SetReadLimit(limit int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readLimit = limit
}

func (c *fakeTerminalConn) Close() error {
	c.closeOnce.Do(func() { close(c.closed) })
	return nil
}

func (c *fakeTerminalConn) frames() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.written))
	copy(out, c.written)
	return out
}

func (c *fakeTerminalConn) isClosed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}
