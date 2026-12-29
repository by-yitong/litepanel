// Package cli 实现 LitePanel 同一二进制的 CLI 子命令与 MCP(stdio)服务。
//
// 两者都不直连数据库,只按 HTTP API 契约调面板服务:
// base 默认 http://127.0.0.1:8899,路径前缀 /api/v1,Bearer token 鉴权,
// 响应 envelope {code,message,data},错误可带 hint。
// 连接配置优先级:--url/--token 旗标 > 环境变量 LITEPANEL_URL/LITEPANEL_TOKEN
// > ~/.config/litepanel/config.json({"url":...,"token":...})> 默认值。
package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultBaseURL 面板默认地址(与 config 默认端口 8899 一致)。
const DefaultBaseURL = "http://127.0.0.1:8899"

// ConnConfig 连接配置。
type ConnConfig struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// configFilePath 配置文件路径:~/.config/litepanel/config.json
// (遵循 XDG_CONFIG_HOME,由 os.UserConfigDir 决定)。
func configFilePath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "litepanel", "config.json"), nil
}

// LoadConnConfig 解析连接配置。explicitURL/explicitToken 为旗标值,空表示未指定。
// 配置文件不存在不算错误;存在但解析失败返回错误(避免静默用错配置)。
func LoadConnConfig(explicitURL, explicitToken string) (ConnConfig, error) {
	cfg := ConnConfig{URL: DefaultBaseURL}
	if path, err := configFilePath(); err == nil {
		raw, err := os.ReadFile(path)
		switch {
		case err == nil:
			var fileCfg ConnConfig
			if err := json.Unmarshal(raw, &fileCfg); err != nil {
				return cfg, fmt.Errorf("配置文件 %s 解析失败: %w", path, err)
			}
			if fileCfg.URL != "" {
				cfg.URL = fileCfg.URL
			}
			if fileCfg.Token != "" {
				cfg.Token = fileCfg.Token
			}
		case !os.IsNotExist(err):
			return cfg, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
		}
	}
	if v := os.Getenv("LITEPANEL_URL"); v != "" {
		cfg.URL = v
	}
	if v := os.Getenv("LITEPANEL_TOKEN"); v != "" {
		cfg.Token = v
	}
	if explicitURL != "" {
		cfg.URL = explicitURL
	}
	if explicitToken != "" {
		cfg.Token = explicitToken
	}
	cfg.URL = strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	if cfg.URL == "" {
		cfg.URL = DefaultBaseURL
	}
	return cfg, nil
}

// APIError 面板 API 错误(envelope code/message/hint)。
type APIError struct {
	Code       int    `json:"code"`
	Message    string `json:"message"`
	Hint       string `json:"hint,omitempty"`
	HTTPStatus int    `json:"-"`
}

func (e *APIError) Error() string {
	if e.Hint != "" {
		return fmt.Sprintf("%s (code %d)\n提示: %s", e.Message, e.Code, e.Hint)
	}
	return fmt.Sprintf("%s (code %d)", e.Message, e.Code)
}

// envelope 面板统一响应。hint 契约位置未定死:兼容顶层 hint 与 data.hint。
type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Hint    string          `json:"hint"`
	Data    json.RawMessage `json:"data"`
}

// Client 面板 HTTP API 客户端。Source 写入 X-LitePanel-Source 请求头(cli|mcp)。
type Client struct {
	Base   string // 形如 http://127.0.0.1:8899(可带或不带 /api/v1 后缀)
	Token  string
	Source string
	HTTP   *http.Client
}

// NewClient 按连接配置建客户端。
func NewClient(cfg ConnConfig, source string) *Client {
	return &Client{
		Base:   cfg.URL,
		Token:  cfg.Token,
		Source: source,
		HTTP:   &http.Client{Timeout: 120 * time.Second},
	}
}

// apiBase 拼 /api/v1 前缀(用户已写全则不重复)。
func (c *Client) apiBase() string {
	base := strings.TrimRight(c.Base, "/")
	if strings.HasSuffix(base, "/api/v1") {
		return base
	}
	return base + "/api/v1"
}

func (c *Client) newRequest(method, path string, body any) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("请求体编码失败: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.apiBase()+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.Source != "" {
		req.Header.Set("X-LitePanel-Source", c.Source)
	}
	return req, nil
}

func (c *Client) do(req *http.Request) (int, []byte, string, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, "", &APIError{
			Code:    0,
			Message: fmt.Sprintf("连接面板失败 (%s): %v", c.Base, err),
			Hint:    "确认面板服务已启动,或用 --url / LITEPANEL_URL 指定正确地址",
		}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, nil, "", fmt.Errorf("读取响应失败: %w", err)
	}
	return resp.StatusCode, raw, resp.Header.Get("Content-Type"), nil
}

// parseEnvelope 解析 envelope;成功返回 data 原始 JSON,失败返回 *APIError。
func (c *Client) parseEnvelope(status int, raw []byte) (json.RawMessage, error) {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, &APIError{
			Code:       status,
			Message:    fmt.Sprintf("面板返回非 JSON 响应 (HTTP %d): %s", status, truncate(string(raw), 200)),
			HTTPStatus: status,
		}
	}
	if status >= 200 && status < 300 && env.Code == 0 {
		if len(env.Data) == 0 {
			return json.RawMessage("null"), nil
		}
		return env.Data, nil
	}
	code := env.Code
	if code == 0 {
		code = status
	}
	msg := env.Message
	if msg == "" {
		msg = fmt.Sprintf("请求失败 (HTTP %d)", status)
	}
	hint := env.Hint
	if hint == "" && len(env.Data) > 0 {
		var dataHint struct {
			Hint string `json:"hint"`
		}
		if json.Unmarshal(env.Data, &dataHint) == nil {
			hint = dataHint.Hint
		}
	}
	if status == http.StatusUnauthorized && c.Token == "" && hint == "" {
		hint = "未配置 token:设置环境变量 LITEPANEL_TOKEN,或写入 ~/.config/litepanel/config.json 的 token 字段"
	}
	return nil, &APIError{Code: code, Message: msg, Hint: hint, HTTPStatus: status}
}

// Do 发 JSON 请求,返回 envelope 的 data 原始 JSON。
func (c *Client) Do(method, path string, body any) (json.RawMessage, error) {
	req, err := c.newRequest(method, path, body)
	if err != nil {
		return nil, err
	}
	status, raw, _, err := c.do(req)
	if err != nil {
		return nil, err
	}
	return c.parseEnvelope(status, raw)
}

// DoText 发请求并返回纯文本(日志类接口成功时返回 text/plain,失败仍是 envelope JSON)。
func (c *Client) DoText(method, path string) (string, error) {
	req, err := c.newRequest(method, path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/plain, application/json")
	status, raw, contentType, err := c.do(req)
	if err != nil {
		return "", err
	}
	if status >= 200 && status < 300 && !strings.Contains(contentType, "application/json") {
		return string(raw), nil
	}
	// JSON 响应:可能是 envelope(成功 data 为字符串,或错误)。
	data, err := c.parseEnvelope(status, raw)
	if err != nil {
		return "", err
	}
	var s string
	if json.Unmarshal(data, &s) == nil {
		return s, nil
	}
	return string(data), nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
