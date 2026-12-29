// Package utils 提供通用工具:文件 tail、下载、tar.gz 解压。
package utils

import (
	"bytes"
	"io"
	"os"
)

// maxTailBytes TailLines 向前扫描的字节上限:超长行/超大 tail 时不全量读文件,
// 达到上限后返回已扫到的尾部行(首行若被截断则丢弃)。
const maxTailBytes = 16 << 20

// TailLines 读取文件末尾 n 行(文件不存在返回空切片)。
// 从文件尾部按块 seek 向前读,凑够 n 行即停,大文件不全量载入。
func TailLines(path string, n int) ([]string, error) {
	if n <= 0 {
		n = 200
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size == 0 {
		return []string{}, nil
	}

	const block = 64 << 10
	var chunks [][]byte // 自后向前收集,最后逆序拼接
	newlines := 0
	offset := size
	for offset > 0 && newlines <= n && size-offset < maxTailBytes {
		read := int64(block)
		if read > offset {
			read = offset
		}
		if remain := maxTailBytes - (size - offset); read > remain {
			read = remain
		}
		offset -= read
		buf := make([]byte, read)
		if _, err := f.ReadAt(buf, offset); err != nil && err != io.EOF {
			return nil, err
		}
		newlines += bytes.Count(buf, []byte("\n"))
		chunks = append(chunks, buf)
	}
	var data []byte
	for i := len(chunks) - 1; i >= 0; i-- {
		data = append(data, chunks[i]...)
	}
	lines := splitLines(data)
	if offset > 0 && len(lines) > 0 {
		// 未读到文件头:首行可能是被截断的残行,丢弃
		lines = lines[1:]
	}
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
