// Package per 提供人事业务值与组织事实之间的适配。
package per

import (
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// BusinessPeriod 将含首尾的自然日转换为含起不含止的业务期间。
func BusinessPeriod(first, last string) (orgfacts.Period, error) {
	from, err := parseDay(first)
	// 首日必须是严格格式的真实公历日期。
	if err != nil {
		return orgfacts.Period{}, orgfacts.ErrInvalid
	}
	// 空止日只保留首日，表示开放末段。
	if last == "" {
		return orgfacts.Period{From: first}, nil
	}
	// 按自然日后移一日，并拒绝无法表示的次日。
	until, err := businessUntil(from, last)
	if err != nil {
		return orgfacts.Period{}, orgfacts.ErrInvalid
	}
	return orgfacts.Period{From: first, Until: until}, nil
}

// businessUntil 校验最后生效日并求其首个失效日。
func businessUntil(from time.Time, last string) (string, error) {
	lastDay, err := parseDay(last)
	// 最后生效日不得早于首日。
	if err != nil || lastDay.Before(from) {
		return "", orgfacts.ErrInvalid
	}
	// 次日计算统一使用日历日规则。
	return nextDay(lastDay)
}

// MonthPeriod 将 YYYY-MM 月份转换为当月首日至下月首日的半开期间。
func MonthPeriod(month string) (orgfacts.Period, error) {
	first, err := parseMonth(month)
	// 月份必须是正年份的严格格式输入。
	if err != nil {
		return orgfacts.Period{}, orgfacts.ErrInvalid
	}
	// 下月首日由日历月推进得到。
	until := first.AddDate(0, 1, 0).Format("2006-01") + "-01"
	// 无法使用标准日期格式表示的下月首日必须拒绝。
	if _, err := parseDay(until); err != nil {
		return orgfacts.Period{}, orgfacts.ErrInvalid
	}
	return orgfacts.Period{From: month + "-01", Until: until}, nil
}

// parseMonth 严格解析正年份的 YYYY-MM 月份。
func parseMonth(month string) (time.Time, error) {
	first, err := time.Parse("2006-01", month)
	// 回写结果必须一致，排除零年及非补零输入。
	if err != nil || first.Year() <= 0 || first.Format("2006-01") != month {
		return time.Time{}, orgfacts.ErrInvalid
	}
	return first, nil
}

// PeriodBounds 将有限业务期间转换为指定 IANA 时区的两个当地零点。
func PeriodBounds(period orgfacts.Period, zone string) (time.Time, time.Time, error) {
	// 空名称和本机别名不能替代明确的 IANA 时区。
	if zone == "" || zone == "Local" {
		return time.Time{}, time.Time{}, orgfacts.ErrInvalid
	}
	from, until, err := parseFinitePeriod(period)
	// 开放或非法期间不能形成有限时刻边界。
	if err != nil {
		return time.Time{}, time.Time{}, orgfacts.ErrInvalid
	}
	location, err := time.LoadLocation(zone)
	// 时区名称必须能由运行环境的时区数据解析。
	if err != nil {
		return time.Time{}, time.Time{}, orgfacts.ErrInvalid
	}
	// 分别求首日和失效日的当地零点，不做二十四小时平移。
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, location)
	end := time.Date(until.Year(), until.Month(), until.Day(), 0, 0, 0, 0, location)
	// 时区库可能将不存在的日期或零点自动校正，归属日不明时拒绝入账。
	if !isMidnight(start, period.From) || !isMidnight(end, period.Until) || !start.Before(end) {
		return time.Time{}, time.Time{}, orgfacts.ErrInvalid
	}
	return start, end, nil
}

// isMidnight 只接受输入业务日真实存在的当地零点。
func isMidnight(t time.Time, day string) bool {
	return t.Format(time.DateOnly) == day && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0
}

// InclusiveLast 将有限半开期间的首个失效日还原为最后生效日。
func InclusiveLast(period orgfacts.Period) (string, error) {
	_, until, err := parseFinitePeriod(period)
	// 开放或非法期间没有可展示的最后生效日。
	if err != nil {
		return "", orgfacts.ErrInvalid
	}
	// 首个失效日的前一日仍在期间内。
	return until.AddDate(0, 0, -1).Format(time.DateOnly), nil
}

// parseFinitePeriod 校验并解析含起不含止的有限期间。
func parseFinitePeriod(period orgfacts.Period) (time.Time, time.Time, error) {
	from, err := parseDay(period.From)
	// 首日必须为真实公历日期。
	if err != nil {
		return time.Time{}, time.Time{}, orgfacts.ErrInvalid
	}
	until, err := parseDay(period.Until)
	// 有限期间必须具有严格晚于首日的失效日。
	if err != nil || !from.Before(until) {
		return time.Time{}, time.Time{}, orgfacts.ErrInvalid
	}
	return from, until, nil
}

// parseDay 严格解析正年份的 YYYY-MM-DD 公历日期。
func parseDay(value string) (time.Time, error) {
	day, err := time.Parse(time.DateOnly, value)
	// 解析结果回写后必须与原值一致，排除零年及非补零输入。
	if err != nil || day.Year() <= 0 || day.Format(time.DateOnly) != value {
		return time.Time{}, orgfacts.ErrInvalid
	}
	return day, nil
}

// nextDay 按日历日计算次日，并核对结果仍能使用标准日期格式。
func nextDay(day time.Time) (string, error) {
	next := day.AddDate(0, 0, 1).Format(time.DateOnly)
	// 超出四位年份的日期不能进入组织事实期间。
	if _, err := parseDay(next); err != nil {
		return "", orgfacts.ErrInvalid
	}
	return next, nil
}

// BusinessDates 将数据库半开期间还原为展示首末日，空末日表示长期。
func BusinessDates(p orgfacts.Period, final bool) (string, string, error) {
	// 末段无截止时仅回显生效日，不构造极大日期。
	if p.Until == "" && final {
		// 开放段同样必须有合法的生效日。
		if _, err := parseDay(p.From); err != nil {
			return "", "", err
		}
		return p.From, "", nil
	}
	last, err := InclusiveLast(p)
	if err != nil {
		return "", "", err
	}
	return p.From, last, nil
}
