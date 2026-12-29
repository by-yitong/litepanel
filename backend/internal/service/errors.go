package service

import "fmt"

// HTTPError 携带期望的 HTTP 状态码与提示信息,由 API 层映射为失败 envelope。
// Hint 为结构化修复提示(给 API/CLI/MCP 调用方看的下一步),可空;响应中恒带 hint 字段。
type HTTPError struct {
	Code int
	Msg  string
	Hint string
}

func (e *HTTPError) Error() string { return e.Msg }

// Errf 构造 HTTPError。
func Errf(code int, format string, a ...any) *HTTPError {
	return &HTTPError{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// ErrfHint 构造带修复提示的 HTTPError。
func ErrfHint(code int, hint, format string, a ...any) *HTTPError {
	return &HTTPError{Code: code, Msg: fmt.Sprintf(format, a...), Hint: hint}
}
