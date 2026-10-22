package service

import "fmt"

// HTTPError 携带期望的 HTTP 状态码与提示信息,由 API 层映射为失败 envelope。
type HTTPError struct {
	Code int
	Msg  string
}

func (e *HTTPError) Error() string { return e.Msg }

// Errf 构造 HTTPError。
func Errf(code int, format string, a ...any) *HTTPError {
	return &HTTPError{Code: code, Msg: fmt.Sprintf(format, a...)}
}
