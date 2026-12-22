// 当地日历换算的纯逻辑测试，覆盖 UTC、上海、纽约夏令时、跨日和被跳过的当地日。
package orgclock

import (
	"errors"
	"testing"
	"time"
)

// 用例共用的时区名。
const (
	utc      = "UTC"              // 协调世界时，没有夏令时。
	shanghai = "Asia/Shanghai"    // 上海，固定 UTC+8。
	newYork  = "America/New_York" // 纽约，每年 3 月和 11 月切换夏令时。
	azores   = "Atlantic/Azores"  // 亚速尔群岛，冬令时 UTC-1，进入夏令时当天零点被跳过。
	beirut   = "Asia/Beirut"      // 贝鲁特退出夏令时，前一日 23 时重复。
	apia     = "Pacific/Apia"     // 萨摩亚，2011-12-30 整日被跳过。
	bogota   = "America/Bogota"   // 波哥大，固定 UTC-5。
)

// moment 解析 RFC3339 时刻，用例以此给出精确到纳秒的 UTC 期望值。
func moment(t *testing.T, iso string) time.Time {
	t.Helper()
	// 夹具本身写错时直接终止用例。
	parsed, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		t.Fatalf("夹具时刻 %q 无法解析：%v", iso, err)
	}
	return parsed
}

// inZone 把时刻改用 zone 的位置表示，瞬时不变，用于确认换算只看瞬时。
func inZone(t *testing.T, at time.Time, zone string) time.Time {
	t.Helper()
	// 夹具用的时区必须可以加载。
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatalf("夹具时区 %q 无法加载：%v", zone, err)
	}
	return at.In(loc)
}

// dayCase 是一次当地日期换算及其期望。
type dayCase struct {
	at   time.Time // 待换算的时刻。
	zone string    // 时区名。
	want string    // 期望的当地日期。
}

// name 返回用例名。
func (c dayCase) name() string {
	return c.zone + "/" + c.want
}

// run 调用 Day 并核对当地日期。
func (c dayCase) run(t *testing.T) {
	t.Helper()
	// 只通过公开入口换算。
	got, err := Day(c.at, c.zone)
	// 日期文本须与期望完全一致。
	if err != nil || got != c.want {
		t.Errorf("期望 %s，实际 %s（错误 %v），时刻 %s，时区 %s", c.want, got, err, c.at, c.zone)
	}
}

// probe 是一次应当被拒绝的调用及其期望错误。
type probe struct {
	label string       // 用例名。
	call  func() error // 被测调用，返回其错误。
	want  error        // 期望的错误。
}

// name 返回用例名。
func (p probe) name() string {
	return p.label
}

// run 执行被测调用，核对错误与期望一致。
func (p probe) run(t *testing.T) {
	t.Helper()
	// 错误须与期望一致。
	if got := p.call(); !errors.Is(got, p.want) {
		t.Errorf("期望 %v，实际 %v", p.want, got)
	}
}

// dayProbe 构造一次 Day 调用的拒绝用例。
func dayProbe(name string, at time.Time, zone string, want error) probe {
	return probe{label: name, call: func() error { _, err := Day(at, zone); return err }, want: want}
}

// Day 把同一个 UTC 时刻换算成各时区的当地日期：上海已是次日，纽约还是当天。
func TestDayZones(t *testing.T) {
	// 上海 2026-12-19 零点整，对应 UTC 前一天 16:00。
	at := moment(t, "2026-12-18T16:00:00Z")
	runCases(t, []dayCase{
		{at, utc, "2026-12-18"},
		{at, shanghai, "2026-12-19"},
		{at, newYork, "2026-12-18"},
		// 时刻带什么位置无关，只按瞬时换算。
		{inZone(t, at, shanghai), utc, "2026-12-18"},
		{inZone(t, at, newYork), shanghai, "2026-12-19"},
	})
}

// Day 的边界：当地午夜前后一纳秒落在不同的日，夏令时跳变和 25 小时的日子不改变日期。
func TestDayBoundaries(t *testing.T) {
	runCases(t, []dayCase{
		{moment(t, "2026-12-18T15:59:59.999999999Z"), shanghai, "2026-12-18"},
		{moment(t, "2026-12-18T16:00:00Z"), shanghai, "2026-12-19"},
		{moment(t, "2026-12-19T04:59:59.999999999Z"), newYork, "2026-12-18"},
		{moment(t, "2026-12-19T05:00:00Z"), newYork, "2026-12-19"},
		// 2026-03-08 02:00 纽约拨快到 03:00，当天只有 23 小时。
		{moment(t, "2026-03-08T06:59:59Z"), newYork, "2026-03-08"},
		{moment(t, "2026-03-08T07:00:00Z"), newYork, "2026-03-08"},
		// 2026-11-01 02:00 纽约拨回 01:00，当天有 25 小时。
		{moment(t, "2026-11-01T05:59:59Z"), newYork, "2026-11-01"},
		{moment(t, "2026-11-01T06:00:00Z"), newYork, "2026-11-01"},
		{moment(t, "2026-11-02T04:59:59.999999999Z"), newYork, "2026-11-01"},
		{moment(t, "2026-11-02T05:00:00Z"), newYork, "2026-11-02"},
	})
}

// Day 不接受零时刻、空时区、随运行环境变化的 Local 和无法识别的时区名。
func TestDayRejects(t *testing.T) {
	// 其余字段都有效的时刻。
	at := moment(t, "2026-12-18T16:00:00Z")
	runCases(t, []probe{
		dayProbe("zero_moment", time.Time{}, utc, ErrZero),
		dayProbe("empty_zone", at, "", ErrZone),
		dayProbe("local_zone", at, "Local", ErrZone),
		dayProbe("unknown_zone", at, "Mars/Olympus", ErrZone),
		dayProbe("lowercase_zone", at, "asia/shanghai", ErrZone),
		dayProbe("padded_zone", at, " UTC", ErrZone),
	})
}

// mustStart 解析当地日的起点，失败时终止用例。
func mustStart(t *testing.T, day, zone string) time.Time {
	t.Helper()
	// 夹具用的起点必须可以解析。
	start, err := Start(day, zone)
	if err != nil {
		t.Fatalf("日期 %s 时区 %s 没有起点：%v", day, zone, err)
	}
	return start
}

// mustDay 换算时刻的当地日期，失败时终止用例。
func mustDay(t *testing.T, at time.Time, zone string) string {
	t.Helper()
	// 夹具用的日期必须可以换算。
	day, err := Day(at, zone)
	if err != nil {
		t.Fatalf("时刻 %s 时区 %s 没有当地日期：%v", at, zone, err)
	}
	return day
}

// nextDay 返回公历上的下一日，供用例计算当日时长。
func nextDay(t *testing.T, day string) string {
	t.Helper()
	// 夹具用的日期必须可以解析。
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil {
		t.Fatalf("夹具日期 %q 无法解析：%v", day, err)
	}
	return parsed.AddDate(0, 0, 1).Format("2006-01-02")
}

// startCase 是一次当地日起点解析及其期望。
type startCase struct {
	day  string    // 当地日。
	zone string    // 时区名。
	from time.Time // 期望的起点 UTC 时刻。
}

// name 返回用例名。
func (c startCase) name() string {
	return c.zone + "/" + c.day
}

// run 调用 Start 并核对起点时刻及其 UTC 表示。
func (c startCase) run(t *testing.T) {
	t.Helper()
	// 只通过公开入口解析。
	got, err := Start(c.day, c.zone)
	// 起点须是期望的瞬时，并以 UTC 表示。
	if err != nil || !got.Equal(c.from) || got.Location() != time.UTC {
		t.Errorf("期望 %s，实际 %s（错误 %v），日期 %s，时区 %s", c.from, got, err, c.day, c.zone)
	}
}

// startProbe 构造一次 Start 调用的拒绝用例。
func startProbe(name, day, zone string, want error) probe {
	return probe{label: name, call: func() error { _, err := Start(day, zone); return err }, want: want}
}

// Start 把各地当日零点换算为 UTC 时刻；纽约冬令时比夏令时晚一小时开始。
func TestStartZones(t *testing.T) {
	runCases(t, []startCase{
		{"2026-12-18", utc, moment(t, "2026-12-18T00:00:00Z")},
		{"2026-12-18", shanghai, moment(t, "2026-12-17T16:00:00Z")},
		{"2026-07-18", shanghai, moment(t, "2026-07-17T16:00:00Z")},
		{"2026-12-18", newYork, moment(t, "2026-12-18T05:00:00Z")},
		{"2026-07-18", newYork, moment(t, "2026-07-18T04:00:00Z")},
		// 月末、跨年和闰日按公历推进。
		{"2026-12-31", utc, moment(t, "2026-12-31T00:00:00Z")},
		{"2027-01-01", shanghai, moment(t, "2026-12-31T16:00:00Z")},
		{"2024-02-29", newYork, moment(t, "2024-02-29T05:00:00Z")},
		{"2026-03-01", newYork, moment(t, "2026-03-01T05:00:00Z")},
	})
}

// 纽约 2026-03-08 当天只有 23 小时，2026-11-01 当天有 25 小时，相邻各日的起点随之相差一小时。
func TestStartDaylightSaving(t *testing.T) {
	runCases(t, []startCase{
		{"2026-03-07", newYork, moment(t, "2026-03-07T05:00:00Z")},
		{"2026-03-08", newYork, moment(t, "2026-03-08T05:00:00Z")},
		{"2026-03-09", newYork, moment(t, "2026-03-09T04:00:00Z")},
		{"2026-10-31", newYork, moment(t, "2026-10-31T04:00:00Z")},
		{"2026-11-01", newYork, moment(t, "2026-11-01T04:00:00Z")},
		{"2026-11-02", newYork, moment(t, "2026-11-02T05:00:00Z")},
	})
}

// length 是一个当地日从起点到下一日起点的时长。
type length struct {
	day   string        // 当地日。
	zone  string        // 时区名。
	hours time.Duration // 期望的当日时长。
}

// name 返回用例名。
func (c length) name() string {
	return c.zone + "/" + c.day
}

// run 计算该日与下一日起点之间的时长并核对。
func (c length) run(t *testing.T) {
	t.Helper()
	// 当日及其下一日的起点。
	from, until := mustStart(t, c.day, c.zone), mustStart(t, nextDay(t, c.day), c.zone)
	// 两个起点之间的时长须与期望一致。
	if got := until.Sub(from); got != c.hours {
		t.Errorf("期望 %v，实际 %v，日期 %s，时区 %s", c.hours, got, c.day, c.zone)
	}
}

// 当地日不总是 24 小时：夏令时开始 23 小时、结束 25 小时，零点被跳过或重复时同样如此。
func TestStartDayLength(t *testing.T) {
	runCases(t, []length{
		{"2026-03-07", newYork, 24 * time.Hour},
		{"2026-03-08", newYork, 23 * time.Hour},
		{"2026-11-01", newYork, 25 * time.Hour},
		{"2026-03-29", azores, 23 * time.Hour},
		{"2026-10-24", beirut, 25 * time.Hour},
	})
}

// 亚速尔群岛跳过零点后从 01:00 开始。贝鲁特回拨后前一日 23 时重复，次日零点推迟一小时。
func TestStartOddMidnight(t *testing.T) {
	runCases(t, []startCase{
		{"2026-03-28", azores, moment(t, "2026-03-28T01:00:00Z")},
		{"2026-03-29", azores, moment(t, "2026-03-29T01:00:00Z")},
		{"2026-03-30", azores, moment(t, "2026-03-30T00:00:00Z")},
		{"2026-10-24", beirut, moment(t, "2026-10-23T21:00:00Z")},
		{"2026-10-25", beirut, moment(t, "2026-10-24T22:00:00Z")},
		{"2026-10-26", beirut, moment(t, "2026-10-25T22:00:00Z")},
	})
}

// 公元 1 年 1 月 1 日在 UTC 的零点恰好是零值时间而被拒绝，在东八区落在前一年，正常返回。
func TestStartYearOne(t *testing.T) {
	// 东八区在公元 1 年尚无统一标准时间，时区库按上海地方平时 +8:05:43 计。
	runCases(t, []startCase{{"0001-01-01", shanghai, moment(t, "0000-12-31T15:54:17Z")}})
}

// 萨摩亚 2011-12-30 整日被跳过：该日没有起点，前后两日仍然可用且首尾相接。
func TestStartSkippedDay(t *testing.T) {
	// 被跳过的当地日不能解析出起点。
	if _, err := Start("2011-12-30", apia); !errors.Is(err, ErrDay) {
		t.Errorf("期望 %v，实际 %v", ErrDay, err)
	}
	// 前一日和后一日的起点分别落在各自的当地日。
	before, after := mustStart(t, "2011-12-29", apia), mustStart(t, "2011-12-31", apia)
	// 两个起点各自的当地日期。
	first, second := mustDay(t, before, apia), mustDay(t, after, apia)
	// 前一日紧接后一日，中间不会多出一天。
	if first != "2011-12-29" || second != "2011-12-31" || after.Sub(before) > 24*time.Hour {
		t.Errorf("前一日 %s 起 %s，后一日 %s 起 %s", first, before, second, after)
	}
}

// Start 只接受严格的 YYYY-MM-DD，非零填充、多余字符和不存在的日期都不接受。
func TestStartRejectsDays(t *testing.T) {
	runCases(t, []probe{
		startProbe("empty_day", "", utc, ErrDay),
		startProbe("single_digit_month", "2026-1-05", utc, ErrDay),
		startProbe("single_digit_day", "2026-01-5", utc, ErrDay),
		startProbe("compact_day", "20260105", utc, ErrDay),
		startProbe("short_year", "26-01-05", utc, ErrDay),
		startProbe("slash_day", "2026/01/05", utc, ErrDay),
		startProbe("day_with_time", "2026-01-05T00:00:00Z", utc, ErrDay),
		startProbe("leading_space", " 2026-01-05", utc, ErrDay),
		startProbe("trailing_space", "2026-01-05 ", utc, ErrDay),
		// 格式正确但日期不存在或超出当月范围。
		startProbe("february_30", "2026-02-30", utc, ErrDay),
		startProbe("not_leap_year", "2026-02-29", utc, ErrDay),
		startProbe("month_13", "2026-13-05", utc, ErrDay),
		startProbe("month_0", "2026-00-05", utc, ErrDay),
		startProbe("day_0", "2026-01-00", utc, ErrDay),
		startProbe("day_32", "2026-01-32", utc, ErrDay),
	})
}

// Start 不接受零时刻结果、无效时区和被整体跳过的当地日。
func TestStartRejectsContext(t *testing.T) {
	runCases(t, []probe{
		startProbe("zero_result", "0001-01-01", utc, ErrZero),
		startProbe("empty_zone", "2026-01-05", "", ErrZone),
		startProbe("local_zone", "2026-01-05", "Local", ErrZone),
		startProbe("unknown_zone", "2026-01-05", "Mars/Olympus", ErrZone),
		startProbe("skipped_day", "2011-12-30", apia, ErrDay),
	})
}

// 三个哨兵错误互不包容，调用方可以用 errors.Is 区分时区、日期和零时刻问题。
func TestSentinels(t *testing.T) {
	// pairs 列出需要区分的两两组合。
	pairs := [][2]error{{ErrZone, ErrDay}, {ErrDay, ErrZero}, {ErrZero, ErrZone}}
	// 任一哨兵都不应匹配另一个。
	for _, pair := range pairs {
		if errors.Is(pair[0], pair[1]) || errors.Is(pair[1], pair[0]) {
			t.Errorf("%v 与 %v 不应互相匹配", pair[0], pair[1])
		}
	}
}

// named 是能报出用例名并独立运行为子测试的用例。
type named interface {
	name() string     // 用例名。
	run(t *testing.T) // 以子测试方式运行。
}

// runCases 把一组用例逐条作为子测试运行。
func runCases[T named](t *testing.T, cases []T) {
	t.Helper()
	// 每条用例独立成子测试，失败时可以直接定位。
	for _, c := range cases {
		t.Run(c.name(), c.run)
	}
}

// expected 是用文本书写的期望区间。
type expected struct {
	from     string // 区间起点瞬时，含。
	until    string // 区间终点瞬时，不含。
	bookFrom string // 账套当地的首日，含。
	bookTo   string // 账套当地的末日，含。
}

// expect 按起止瞬时和账套首末日构造期望区间。
func expect(from, until, bookFrom, bookTo string) expected {
	return expected{from, until, bookFrom, bookTo}
}

// period 把文本期望解析为区间，写错时终止用例。
func (e expected) period(t *testing.T) Period {
	t.Helper()
	return Period{From: moment(t, e.from), Until: moment(t, e.until), BookFrom: e.bookFrom, BookTo: e.bookTo}
}

// input 是一次 Window 调用的入参。
type input struct {
	day         string // 企业当地日。
	companyZone string // 企业时区名。
	bookZone    string // 账套时区名。
}

// windowCase 是一次企业当地日区间计算及其期望。
type windowCase struct {
	input          // 调用入参。
	want  expected // 期望的区间。
}

// name 返回用例名。
func (c windowCase) name() string {
	return c.day + ":" + c.companyZone + ">" + c.bookZone
}

// run 调用 Window 并逐项核对区间。
func (c windowCase) run(t *testing.T) {
	t.Helper()
	// 只通过公开入口计算。
	got, err := Window(c.day, c.companyZone, c.bookZone)
	// 端点瞬时、UTC 表示和账套首末日须与期望完全一致。
	want := c.want.period(t)
	if err != nil || !got.From.Equal(want.From) || !got.Until.Equal(want.Until) ||
		got.From.Location() != time.UTC || got.Until.Location() != time.UTC ||
		got.BookFrom != want.BookFrom || got.BookTo != want.BookTo {
		t.Errorf("期望 %+v，实际 %+v（错误 %v），入参 %+v", want, got, err, c.input)
	}
}

// rejection 是一次应当被拒绝的 Window 调用。
type rejection struct {
	label string // 用例名。
	in    input  // 调用入参。
	want  error  // 期望的错误。
}

// name 返回用例名。
func (r rejection) name() string {
	return r.label
}

// run 调用 Window，核对只返回期望的错误和零值区间。
func (r rejection) run(t *testing.T) {
	t.Helper()
	// 只通过公开入口计算。
	got, err := Window(r.in.day, r.in.companyZone, r.in.bookZone)
	// 失败时不得留下半截区间。
	if !errors.Is(err, r.want) || got != (Period{}) {
		t.Errorf("期望 %v，实际 %v（区间 %+v），入参 %+v", r.want, err, got, r.in)
	}
}

// 企业与账套在同一时区时，区间正好是该当地日，账套首末日都是这一天。
func TestWindowSameZone(t *testing.T) {
	runCases(t, []windowCase{
		{input{"2026-12-18", utc, utc}, expect("2026-12-18T00:00:00Z", "2026-12-19T00:00:00Z", "2026-12-18", "2026-12-18")},
		{input{"2026-12-18", shanghai, shanghai}, expect("2026-12-17T16:00:00Z", "2026-12-18T16:00:00Z", "2026-12-18", "2026-12-18")},
		{input{"2026-07-18", newYork, newYork}, expect("2026-07-18T04:00:00Z", "2026-07-19T04:00:00Z", "2026-07-18", "2026-07-18")},
	})
}

// 纽约夏令时切换当天：2026-03-08 的区间只有 23 小时，2026-11-01 的区间长达 25 小时。
func TestWindowDaylightSaving(t *testing.T) {
	runCases(t, []windowCase{
		{input{"2026-03-08", newYork, newYork}, expect("2026-03-08T05:00:00Z", "2026-03-09T04:00:00Z", "2026-03-08", "2026-03-08")},
		{input{"2026-03-08", newYork, utc}, expect("2026-03-08T05:00:00Z", "2026-03-09T04:00:00Z", "2026-03-08", "2026-03-09")},
		{input{"2026-11-01", newYork, newYork}, expect("2026-11-01T04:00:00Z", "2026-11-02T05:00:00Z", "2026-11-01", "2026-11-01")},
		{input{"2026-11-01", newYork, utc}, expect("2026-11-01T04:00:00Z", "2026-11-02T05:00:00Z", "2026-11-01", "2026-11-02")},
	})
}

// 跨日：上海的一天在纽约从前一日持续到当日，纽约的一天在上海从当日持续到次日。
func TestWindowAcrossZones(t *testing.T) {
	runCases(t, []windowCase{
		{input{"2026-12-18", shanghai, newYork}, expect("2026-12-17T16:00:00Z", "2026-12-18T16:00:00Z", "2026-12-17", "2026-12-18")},
		{input{"2026-07-18", shanghai, newYork}, expect("2026-07-17T16:00:00Z", "2026-07-18T16:00:00Z", "2026-07-17", "2026-07-18")},
		{input{"2026-12-18", newYork, shanghai}, expect("2026-12-18T05:00:00Z", "2026-12-19T05:00:00Z", "2026-12-18", "2026-12-19")},
	})
}

// 右端点不含：端点恰好落在账套当地零点时，末日是前一天而不是端点所在的日。
func TestWindowEndsBeforeMidnight(t *testing.T) {
	runCases(t, []windowCase{
		// 纽约冬令时的一天在波哥大（固定 UTC-5）正好是同一个日历日。
		{input{"2026-12-18", newYork, bogota}, expect("2026-12-18T05:00:00Z", "2026-12-19T05:00:00Z", "2026-12-18", "2026-12-18")},
		// UTC 的一天在上海从 08:00 到次日 08:00，末日是次日。
		{input{"2026-12-18", utc, shanghai}, expect("2026-12-18T00:00:00Z", "2026-12-19T00:00:00Z", "2026-12-18", "2026-12-19")},
	})
}

// 零点被跳过、重复或整日被跳过时，区间随当地日历伸缩，右端点是下一个实际存在的当地日的起点。
func TestWindowOddDays(t *testing.T) {
	// 萨摩亚当时实行夏令时（UTC-10），2011-12-31 的起点同时是 2011-12-29 的右端点，中间的 12-30 被整日跳过。
	afterSkip := mustStart(t, "2011-12-31", apia).Format(time.RFC3339Nano)
	runCases(t, []windowCase{
		// 亚速尔群岛 2026-03-29 从 01:00 开始，当天只有 23 小时。
		{input{"2026-03-29", azores, utc}, expect("2026-03-29T01:00:00Z", "2026-03-30T00:00:00Z", "2026-03-29", "2026-03-29")},
		// 贝鲁特 2026-10-24 的 23:00 到 24:00 出现两次，当天长达 25 小时。
		{input{"2026-10-24", beirut, utc}, expect("2026-10-23T21:00:00Z", "2026-10-24T22:00:00Z", "2026-10-23", "2026-10-24")},
		{input{"2011-12-29", apia, utc}, expect("2011-12-29T10:00:00Z", afterSkip, "2011-12-29", "2011-12-30")},
	})
}

// Window 不接受非法日期、无效时区、零时刻端点和被整体跳过的当地日。
func TestWindowRejects(t *testing.T) {
	runCases(t, []rejection{
		{"empty_day", input{"", shanghai, newYork}, ErrDay},
		{"unpadded_day", input{"2026-12-8", shanghai, newYork}, ErrDay},
		{"missing_day", input{"2026-02-29", shanghai, newYork}, ErrDay},
		{"empty_company_zone", input{"2026-12-18", "", newYork}, ErrZone},
		{"local_company_zone", input{"2026-12-18", "Local", newYork}, ErrZone},
		{"unknown_company_zone", input{"2026-12-18", "Mars/Olympus", newYork}, ErrZone},
		{"empty_book_zone", input{"2026-12-18", shanghai, ""}, ErrZone},
		{"local_book_zone", input{"2026-12-18", shanghai, "Local"}, ErrZone},
		{"unknown_book_zone", input{"2026-12-18", shanghai, "Mars/Olympus"}, ErrZone},
		{"skipped_day", input{"2011-12-30", apia, utc}, ErrDay},
		{"zero_from", input{"0001-01-01", utc, utc}, ErrZero},
		{"zero_until", input{"0000-12-31", utc, utc}, ErrZero},
	})
}
