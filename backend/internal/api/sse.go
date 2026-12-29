package api

import (
	"bufio"
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"litepanel/internal/utils"
)

// maxLogTail 日志接口 tail 上限,防超大 tail 把整份日志读进内存/响应。
const maxLogTail = 5000

// queryTail 解析 tail 参数,默认 200,上限 maxLogTail。
func queryTail(c *gin.Context) int {
	if v := c.Query("tail"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			if n > maxLogTail {
				return maxLogTail
			}
			return n
		}
	}
	return 200
}

// queryFollow follow=1 时为 true。
func queryFollow(c *gin.Context) bool {
	return c.Query("follow") == "1"
}

// streamTextFile follow 模式:tail N 行后 1s 轮询文件增长,每行一条 SSE 事件。
func streamTextFile(c *gin.Context, path string, tail int) {
	setSSEHeaders(c)
	c.Writer.Flush()

	lines, err := utils.TailLines(path, tail)
	if err != nil {
		writeSSE(c, fmt.Sprintf("读取日志失败: %v", err))
		c.Writer.Flush()
		return
	}
	for _, line := range lines {
		writeSSE(c, line)
	}
	c.Writer.Flush()

	offset := utils.FileSize(path)
	ctx := c.Request.Context()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			data, _, err := utils.ReadFrom(path, offset)
			if err != nil || len(data) == 0 {
				continue
			}
			// 只发送完整行,残行等下轮
			idx := bytes.LastIndexByte(data, '\n')
			if idx < 0 {
				continue
			}
			chunk := data[:idx+1]
			offset += int64(len(chunk))
			for _, line := range splitLinesLocal(chunk) {
				writeSSE(c, line)
			}
			c.Writer.Flush()
		}
	}
}

// plainTextFile 非 follow 模式:返回尾部 N 行文本。
func plainTextFile(c *gin.Context, path string, tail int) {
	lines, err := utils.TailLines(path, tail)
	if err != nil {
		fail(c, http.StatusInternalServerError, "读取日志失败: "+err.Error())
		return
	}
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(joinLinesLocal(lines)))
}

// streamCommand follow 模式:把命令输出按行转 SSE,直到 ctx 取消。
func streamCommand(c *gin.Context, run func(w *lineWriter) error) {
	setSSEHeaders(c)
	c.Writer.Flush()
	w := &lineWriter{flush: func() { c.Writer.Flush() }, write: func(s string) { writeSSE(c, s) }}
	_ = run(w)
}

// lineWriter 按行切分输出并逐行回调。
type lineWriter struct {
	buf   bytes.Buffer
	write func(line string)
	flush func()
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	for {
		idx := bytes.IndexByte(w.buf.Bytes(), '\n')
		if idx < 0 {
			break
		}
		line := w.buf.Next(idx + 1)
		line = bytes.TrimSuffix(line, []byte("\n"))
		line = bytes.TrimSuffix(line, []byte("\r"))
		w.write(string(line))
	}
	if w.flush != nil {
		w.flush()
	}
	return len(p), nil
}

func setSSEHeaders(c *gin.Context) {
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
}

func writeSSE(c *gin.Context, line string) {
	fmt.Fprintf(c.Writer, "data: %s\n\n", line)
}

func splitLinesLocal(data []byte) []string {
	var lines []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}

func joinLinesLocal(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}
