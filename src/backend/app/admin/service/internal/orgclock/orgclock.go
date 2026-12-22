// Package orgclock 按企业或账套的当地日历换算业务日及其对应的 UTC 时刻。
// 本包只做纯计算，不接数据库；时区库名称由调用方给出，不使用运行环境的本地时区。
package orgclock

import (
	"errors"
	"time"
)

// dateLayout 是当地日期的格式，固定为 YYYY-MM-DD。
const dateLayout = "2006-01-02"

// ErrZone 表示时区为空或无法识别。
var ErrZone = errors.New("时区为空或无法识别")

// ErrDay 表示日期无效、当地没有该日或无法用一个连续区间表示。
var ErrDay = errors.New("日期无效、当地不存在或区间不连续")

// ErrZero 表示时刻为零值。
var ErrZero = errors.New("时刻为零值")

// Day 返回时刻 at 在 zone 中的当地日期，格式 YYYY-MM-DD；零时刻和无效时区返回错误。
func Day(at time.Time, zone string) (string, error) {
	// 零时刻没有可解释的当地日期。
	if at.IsZero() {
		return "", ErrZero
	}
	// 时区须显式给出且可以识别。
	loc, err := load(zone)
	if err != nil {
		return "", err
	}
	return text(at, loc), nil
}

// Start 严格解析 day（YYYY-MM-DD），返回 zone 中该当地日起点的 UTC 时刻。
// 当地零点被跳变越过时取日历进入该日的首个时刻；该日被整体跳过时返回错误。
func Start(day, zone string) (time.Time, error) {
	// 先严格解析日期。
	date, err := parseDay(day)
	if err != nil {
		return time.Time{}, err
	}
	// 再加载时区。
	loc, err := load(zone)
	if err != nil {
		return time.Time{}, err
	}
	// 即使跨日回拨使当地日分成两段，起点仍取首次进入的时刻。
	span, err := date.interval(loc)
	return asUTC(span.from, err)
}

// Period 是企业当地日覆盖的 UTC 区间及其涉及的账套当地日。
type Period struct {
	From     time.Time // 区间起点，UTC 时刻，含。
	Until    time.Time // 区间终点，UTC 时刻，不含。
	BookFrom string    // 账套当地的首日 YYYY-MM-DD，含。
	BookTo   string    // 账套当地的末日 YYYY-MM-DD，含，即 Until 前一纳秒所在的当地日。
}

// Window 返回 day 在 companyZone 中的当地日区间 [From, Until)，以及该区间覆盖的账套当地日。
// 当地日不一定长 24 小时。跨日回拨造成日期不连续时无法返回单一区间。
func Window(day, companyZone, bookZone string) (Period, error) {
	// 先严格解析日期。
	date, err := parseDay(day)
	if err != nil {
		return Period{}, err
	}
	// 企业和账套的时区都必须可以识别。
	company, err := load(companyZone)
	if err != nil {
		return Period{}, err
	}
	book, err := load(bookZone)
	if err != nil {
		return Period{}, err
	}
	return date.period(company, book)
}

// asUTC 在上一步没有出错时把时刻规范为 UTC 表示；零时刻无法与失败区分，按无效处理。
func asUTC(t time.Time, err error) (time.Time, error) {
	// 上一步的错误原样返回。
	if err != nil {
		return time.Time{}, err
	}
	// 零值时间正是公元 1 年 1 月 1 日的 UTC 零点，不能作为有效结果返回。
	if t.IsZero() {
		return time.Time{}, ErrZero
	}
	return t.UTC(), nil
}

// parseDay 严格解析 YYYY-MM-DD，非零填充、多余字符和不存在的日期都不接受。
func parseDay(day string) (civil, error) {
	// 布局中各项都是固定宽度，解析失败即为非法日期。
	parsed, err := time.Parse(dateLayout, day)
	if err != nil {
		return civil{}, ErrDay
	}
	return civil(parsed), nil
}

// load 按名称加载时区；空名称和随运行环境变化的 Local 不作为业务时区。
func load(zone string) (*time.Location, error) {
	// 标准库把空名称当作 UTC、把 Local 当作运行环境时区，这里都不接受。
	if zone == "" || zone == "Local" {
		return nil, ErrZone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, ErrZone
	}
	return loc, nil
}

// text 返回时刻 t 在 loc 中的当地日期文本。
func text(t time.Time, loc *time.Location) string {
	return t.In(loc).Format(dateLayout)
}

// civil 是公历中的一个日期，以 UTC 零点保存，只作当地日历比较的参照，不表示任何时区的时刻。
type civil time.Time

// midnight 返回该日零点按时刻 u 所在时区段的偏移折算出的时刻。
func (c civil) midnight(u time.Time) time.Time {
	_, offset := u.Zone()
	return time.Time(c).Add(-time.Duration(offset) * time.Second)
}

// period 仅把连续的企业业务日折算为账套首末日。
func (c civil) period(company, book *time.Location) (Period, error) {
	span, err := c.interval(company)
	if err != nil {
		return Period{}, err
	}
	// 拒绝将两段业务日拼成整段，否则会漏算或夹带相邻日期。
	if span.split {
		return Period{}, ErrDay
	}
	// 两端保持与 Start 一致的零时刻保护。
	from, until := span.from, span.until
	if from.IsZero() || until.IsZero() {
		return Period{}, ErrZero
	}
	// 账套首末日取区间起点和终点前一纳秒所在的当地日，终点本身不含。
	return Period{From: from, Until: until, BookFrom: text(from, book), BookTo: text(until.Add(-time.Nanosecond), book)}, nil
}
