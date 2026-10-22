package service

import (
	"strconv"
	"strings"
	"time"
)

// CronSchedule 5 字段 cron 表达式(分 时 日 月 周)的解析结果,纯内存、零外部依赖。
type CronSchedule struct {
	spec   string
	minute cronField // 0-59
	hour   cronField // 0-23
	dom    cronField // 1-31(日)
	month  cronField // 1-12
	dow    cronField // 0-7(0 与 7 均为周日,解析后归一为 0)
}

// cronField 单个字段的命中位图;restricted=false 表示裸 `*`(无限制)。
// 日/周两字段是否受限决定标准 cron 的 OR 匹配语义。
type cronField struct {
	bits       uint64
	restricted bool
}

func (f cronField) match(v int) bool { return f.bits&(1<<uint(v)) != 0 }

// ParseCronSpec 解析 5 字段 cron 表达式,支持 `*`、`*/n`、`a`、`a-b`、`a-b/n`、`a/n`
// 与逗号列表组合(如 `30 3 * * *`、`*/10 * * * *`、`1,15 2-6/2 * * 1-5`)。
// 非法表达式返回 400 的 HTTPError。
func ParseCronSpec(spec string) (*CronSchedule, error) {
	fields := strings.Fields(spec)
	if len(fields) != 5 {
		return nil, Errf(400, "cron 表达式必须为 5 个字段(分 时 日 月 周): %q", spec)
	}
	ranges := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	names := [5]string{"分", "时", "日", "月", "周"}
	parsed := [5]cronField{}
	for i, field := range fields {
		f, err := cronParseField(field, ranges[i][0], ranges[i][1], names[i])
		if err != nil {
			return nil, err
		}
		parsed[i] = f
	}
	// 周字段 7 归一为 0(均为周日)
	if parsed[4].bits&(1<<7) != 0 {
		parsed[4].bits |= 1
		parsed[4].bits &^= 1 << 7
	}
	return &CronSchedule{
		spec:   spec,
		minute: parsed[0],
		hour:   parsed[1],
		dom:    parsed[2],
		month:  parsed[3],
		dow:    parsed[4],
	}, nil
}

// cronParseField 解析单个字段:逗号分隔的若干项,每项为 `*`/`a`/`a-b` 可带 `/n` 步长。
func cronParseField(s string, min, max int, name string) (cronField, error) {
	f := cronField{}
	for _, part := range strings.Split(s, ",") {
		if part == "" {
			return f, Errf(400, "cron %s 字段含空列表项: %q", name, s)
		}
		rangePart, stepPart := part, ""
		hasStep := false
		if i := strings.IndexByte(part, '/'); i >= 0 {
			rangePart, stepPart, hasStep = part[:i], part[i+1:], true
		}
		lo, hi := min, max
		isStar := rangePart == "*"
		if !isStar {
			var err error
			lo, hi, err = cronParseRange(rangePart, min, max, name)
			if err != nil {
				return f, err
			}
		}
		step := 1
		if hasStep {
			v, err := strconv.Atoi(stepPart)
			if err != nil || v < 1 {
				return f, Errf(400, "cron %s 字段步长非法: %q", name, part)
			}
			step = v
		}
		// 裸 * 视为无限制;*/n 或任何显式取值视为受限
		if !isStar || hasStep {
			f.restricted = true
		}
		for v := lo; v <= hi; v += step {
			f.bits |= 1 << uint(v)
		}
	}
	if f.restricted && f.bits == 0 {
		return f, Errf(400, "cron %s 字段为空集合: %q", name, s)
	}
	return f, nil
}

// cronParseRange 解析单值 `a` 或区间 `a-b`(均含端点),校验取值范围与区间方向。
func cronParseRange(s string, min, max int, name string) (int, int, error) {
	loStr, hiStr := s, s
	if i := strings.IndexByte(s, '-'); i >= 0 {
		loStr, hiStr = s[:i], s[i+1:]
	}
	lo, err1 := strconv.Atoi(loStr)
	hi, err2 := strconv.Atoi(hiStr)
	if err1 != nil || err2 != nil {
		return 0, 0, Errf(400, "cron %s 字段数值非法: %q", name, s)
	}
	if lo < min || hi > max {
		return 0, 0, Errf(400, "cron %s 字段取值超出范围 [%d,%d]: %q", name, min, max, s)
	}
	if lo > hi {
		return 0, 0, Errf(400, "cron %s 字段区间起点大于终点: %q", name, s)
	}
	return lo, hi, nil
}

// Next 返回 t 之后(严格大于,精确到分钟)的下一次触发时间;
// 4 年内不存在触发点(如 2 月 30 日)时返回零值。
func (s *CronSchedule) Next(t time.Time) time.Time {
	loc := t.Location()
	base := t.Truncate(time.Minute).Add(time.Minute)
	limit := base.AddDate(4, 0, 0)
	for day := time.Date(base.Year(), base.Month(), base.Day(), 0, 0, 0, 0, loc); day.Before(limit); day = day.AddDate(0, 0, 1) {
		if !s.month.match(int(day.Month())) || !s.dayMatch(day) {
			continue
		}
		for h := 0; h <= 23; h++ {
			if !s.hour.match(h) {
				continue
			}
			for m := 0; m <= 59; m++ {
				if !s.minute.match(m) {
					continue
				}
				cand := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
				if !cand.Before(base) {
					return cand
				}
			}
		}
	}
	return time.Time{}
}

// dayMatch 标准 cron 日/周匹配:两字段均受限时按 OR(命中任一即可),
// 仅一方受限时只看该方,均为 `*` 时任意日命中。
func (s *CronSchedule) dayMatch(day time.Time) bool {
	domHit := s.dom.match(day.Day())
	dowHit := s.dow.match(int(day.Weekday()))
	switch {
	case s.dom.restricted && s.dow.restricted:
		return domHit || dowHit
	case s.dom.restricted:
		return domHit
	case s.dow.restricted:
		return dowHit
	default:
		return true
	}
}
