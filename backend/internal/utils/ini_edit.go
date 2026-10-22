// Package utils 通用工具。
package utils

import (
	"os"
	"strings"
)

// 本文件提供 php.ini 风格配置的行级读取与 upsert:
//   - upsert 只动目标键,注释/空行/其他行原样保留;
//   - 同名激活键(未注释的赋值行)多于一处时去重,保留第一处;
//   - 解析取同名激活键的最后一处(与 PHP 逐行解析"后者生效"语义一致)。

// splitIniLine 解析一行 ini 赋值(未注释),返回 key/value。
// 容忍空白变体("key =", "  key = value  ");空行/注释行/无 = 的行/键含空白的行
// 一律视为非赋值行返回 ok=false(分节头 "[xxx]" 无 = 自然被排除)。
func splitIniLine(line string) (key, value string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	eq := strings.Index(trimmed, "=")
	if eq <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(trimmed[:eq])
	if key == "" || strings.ContainsAny(key, " \t") {
		return "", "", false
	}
	return key, strings.TrimSpace(trimmed[eq+1:]), true
}

// inlineCommentIndex 定位行内注释起点:; 或 # 前是空白且不在引号内;无则返回 -1。
// 这样 "1;/tmp"(session.save_path 多路径)不会被误判为注释。
func inlineCommentIndex(v string) int {
	var quote byte
	for i := 0; i < len(v); i++ {
		c := v[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case ';', '#':
			if i > 0 && (v[i-1] == ' ' || v[i-1] == '\t') {
				return i
			}
		}
	}
	return -1
}

// cleanIniValue 清洗 ini 值:去掉行内注释与成对首尾引号。
func cleanIniValue(v string) string {
	v = strings.TrimSpace(v)
	if idx := inlineCommentIndex(v); idx >= 0 {
		v = strings.TrimSpace(v[:idx])
	}
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
	}
	return v
}

// IniUpsert 行级 upsert:
//   - 已有同名激活键:第一处替换为新值,其余同名激活键删除(去重);
//   - 无:文件尾追加 "key = value"(文件缺结尾换行时先补齐)。
//
// 文件须已存在(调用方负责创建);写入权限沿用原文件,新建时 0644。
func IniUpsert(path, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	first := -1
	var dups []int
	for i, line := range lines {
		k, _, ok := splitIniLine(line)
		if ok && k == key {
			if first < 0 {
				first = i
			} else {
				dups = append(dups, i)
			}
		}
	}
	if first >= 0 {
		lines[first] = key + " = " + value
		// 从后往前删,避免索引位移(第一个索引是保留位,不受影响)
		for i := len(dups) - 1; i >= 0; i-- {
			lines = append(lines[:dups[i]], lines[dups[i]+1:]...)
		}
	} else {
		if n := len(lines); n == 0 || lines[n-1] != "" {
			lines = append(lines, "") // 补结尾换行占位
		}
		lines[len(lines)-1] = key + " = " + value
		lines = append(lines, "")
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
}

// IniRemove 删除 ini 中 key 的全部激活行(键不存在时为 no-op);文件不存在返回错误。
func IniRemove(path, key string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	out := lines[:0]
	for _, line := range lines {
		if k, _, ok := splitIniLine(line); ok && k == key {
			continue
		}
		out = append(out, line)
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")), 0o644)
}

// IniRemoveMatching 删除「激活的 key 行且值包含 valueSubstr」的所有行:
// 键不匹配或无匹配行为 no-op;文件不存在返回错误。
// (与 IniRemove 的区别:仅删值命中的行,用于同键多值场景,如 extension= 的多扩展共存。)
func IniRemoveMatching(path, key, valueSubstr string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	out := lines[:0]
	for _, line := range lines {
		if k, v, ok := splitIniLine(line); ok && k == key && strings.Contains(v, valueSubstr) {
			continue
		}
		out = append(out, line)
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")), 0o644)
}

// ParseIniValues 解析 ini 文本为 key→value:同名激活键取最后一处,
// 值去掉行内注释与成对引号;注释行/空行/非赋值行忽略。
func ParseIniValues(raw string) map[string]string {
	values := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := splitIniLine(line)
		if ok {
			values[k] = cleanIniValue(v)
		}
	}
	return values
}
