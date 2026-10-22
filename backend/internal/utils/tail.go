// Package utils 提供通用工具:文件 tail、下载、tar.gz 解压。
package utils

import (
	"bytes"
	"io"
	"os"
)

// TailLines 读取文件末尾 n 行(文件不存在返回空切片)。
func TailLines(path string, n int) ([]string, error) {
	if n <= 0 {
		n = 200
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	lines := splitLines(data)
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// ReadFrom 从 offset 处读取文件新增长度内容,返回内容与新的读取偏移。
// 文件不存在时返回空内容与原 offset。
func ReadFrom(path string, offset int64) ([]byte, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, offset, nil
		}
		return nil, offset, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, offset, err
	}
	if info.Size() <= offset {
		return nil, offset, nil
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return nil, offset, err
	}
	return buf, offset + int64(len(buf)), nil
}

// FileSize 返回文件大小,不存在返回 0。
func FileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func splitLines(data []byte) []string {
	data = bytes.TrimSuffix(data, []byte("\n"))
	if len(data) == 0 {
		return []string{}
	}
	parts := bytes.Split(data, []byte("\n"))
	lines := make([]string, 0, len(parts))
	for _, p := range parts {
		lines = append(lines, string(bytes.TrimSuffix(p, []byte("\r"))))
	}
	return lines
}
