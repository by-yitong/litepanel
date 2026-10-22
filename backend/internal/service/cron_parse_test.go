package service

import (
	"testing"
	"time"
)

func TestCronParseValid(t *testing.T) {
	for _, spec := range []string{
		"30 3 * * *",
		"*/10 * * * *",
		"1,15 2-6/2 * * 1-5",
		"* * * * *",
		"0 0 29 2 *",
		"0 0 * * 0",
		"0 0 * * 7",
		"59 23 31 12 *",
		"0 0 1-7/2,10 * *",
		"5/15 * * * *", // a/n 等价 a-max/n
		"0 4 * * 1",    // 每周一
		"*/30 8-18 * * *",
	} {
		if _, err := ParseCronSpec(spec); err != nil {
			t.Errorf("解析 %q 应成功,实际: %v", spec, err)
		}
	}
}

func TestCronParseInvalid(t *testing.T) {
	for _, spec := range []string{
		"",             // 空串
		"30 3 * *",     // 4 字段
		"30 3 * * * *", // 6 字段
		"60 * * * *",   // 分越界
		"*/0 * * * *",  // 步长 0
		"* 24 * * *",   // 时越界
		"* * 0 * *",    // 日 0
		"* * 32 * *",   // 日越界
		"* * * 0 *",    // 月 0
		"* * * 13 *",   // 月越界
		"* * * * 8",    // 周 8
		"*/x * * * *",  // 步长非数字
		"10-5 * * * *", // 区间倒置
		"1,,2 * * * *", // 空列表项
		"a * * * *",    // 非数字
		"1-2-3 * * * *",
		"-5 * * * *",
		"*, * * * *",
	} {
		if _, err := ParseCronSpec(spec); err == nil {
			t.Errorf("解析 %q 应失败", spec)
		}
	}
}

// TestCronParseErrorStatus 非法表达式的错误应映射为 400。
func TestCronParseErrorStatus(t *testing.T) {
	_, err := ParseCronSpec("bad spec")
	if err == nil {
		t.Fatal("应返回错误")
	}
	if code := err.(*HTTPError).Code; code != 400 {
		t.Fatalf("错误码应为 400,实际 %d", code)
	}
}

// TestCronScheduleNext 覆盖刻度、跨日/月/年、闰年、周日 0/7 等价、DOM/DOW OR 语义与不可达日期。
func TestCronScheduleNext(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	at := func(y int, mo time.Month, d, h, mi int) time.Time {
		return time.Date(y, mo, d, h, mi, 0, 0, loc)
	}
	cases := []struct {
		name string
		spec string
		from time.Time
		want time.Time
	}{
		{"每天一次跨日", "30 3 * * *", at(2026, 10, 17, 10, 0), at(2026, 10, 18, 3, 30)},
		{"当天晚些时刻", "30 3 * * *", at(2026, 10, 17, 2, 0), at(2026, 10, 17, 3, 30)},
		{"每10分钟下一刻度", "*/10 * * * *", at(2026, 10, 17, 10, 1), at(2026, 10, 17, 10, 10)},
		{"恰在刻度上取下一轮", "*/10 * * * *", at(2026, 10, 17, 10, 10), at(2026, 10, 17, 10, 20)},
		{"秒数不影响取整", "5 * * * *", at(2026, 10, 17, 10, 4).Add(59 * time.Second), at(2026, 10, 17, 10, 5)},
		{"当天最后时刻", "59 23 * * *", at(2026, 10, 17, 10, 0), at(2026, 10, 17, 23, 59)},
		{"复合列表区间步长跨周末", "1,15 2-6/2 * * 1-5", at(2026, 10, 16, 23, 0), at(2026, 10, 19, 2, 1)},
		{"闰年2月29日", "0 0 29 2 *", at(2026, 10, 17, 0, 0), at(2028, 2, 29, 0, 0)},
		{"周日按0", "0 0 * * 0", at(2026, 10, 17, 12, 0), at(2026, 10, 18, 0, 0)},
		{"周日按7等价", "0 0 * * 7", at(2026, 10, 17, 12, 0), at(2026, 10, 18, 0, 0)},
		{"仅周一", "0 4 * * 1", at(2026, 10, 17, 12, 0), at(2026, 10, 19, 4, 0)},
		{"仅周五", "0 0 * * 5", at(2026, 10, 17, 12, 0), at(2026, 10, 23, 0, 0)},
		{"仅13号跨月", "0 0 13 * *", at(2026, 10, 17, 0, 0), at(2026, 11, 13, 0, 0)},
		{"DOM与DOW受限取OR-先到周五", "0 0 13 * 5", at(2026, 10, 17, 12, 0), at(2026, 10, 23, 0, 0)},
		{"月末31号", "0 0 31 * *", at(2026, 10, 17, 0, 0), at(2026, 10, 31, 0, 0)},
		{"跨年月初", "0 0 1 1 *", at(2026, 12, 31, 12, 0), at(2027, 1, 1, 0, 0)},
		{"年末", "0 12 31 12 *", at(2026, 10, 17, 0, 0), at(2026, 12, 31, 12, 0)},
		{"2月30日不可达", "0 0 30 2 *", at(2026, 10, 17, 0, 0), time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := ParseCronSpec(tc.spec)
			if err != nil {
				t.Fatalf("解析 %q 失败: %v", tc.spec, err)
			}
			got := s.Next(tc.from)
			if tc.want.IsZero() {
				if !got.IsZero() {
					t.Fatalf("4 年内应无可达时间,实际返回 %v", got)
				}
				return
			}
			if got.IsZero() {
				t.Fatalf("应返回 %v,实际零值", tc.want)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("期望 %v,实际 %v", tc.want, got)
			}
		})
	}
}

// TestCronScheduleNextSequential 连续 Next 应严格递增且逐个命中表达式。
func TestCronScheduleNextSequential(t *testing.T) {
	s, err := ParseCronSpec("*/10 * * * *")
	if err != nil {
		t.Fatal(err)
	}
	prev := time.Date(2026, 10, 17, 10, 3, 30, 0, time.UTC)
	for i := 0; i < 6; i++ {
		next := s.Next(prev)
		if next.IsZero() {
			t.Fatalf("第 %d 次意外返回零值", i+1)
		}
		if !next.After(prev) {
			t.Fatalf("Next 应严格递增: prev=%v next=%v", prev, next)
		}
		if next.Minute()%10 != 0 {
			t.Fatalf("命中分钟 %d 不是 10 的倍数", next.Minute())
		}
		prev = next
	}
}
