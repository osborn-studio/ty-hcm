package perroll

import (
	"errors"
	"slices"
	"testing"
)

// openFebruary 是二月一日起持续、没有截止的任职段。
var openFebruary = Window{From: "2028-02-01"}

// closedFebruary 是 2028 年 2 月整月的有限切片。
var closedFebruary = Window{From: "2028-02-01", Until: "2028-03-01"}

// monthCase 描述一个自然月的工资月、账套时区和期望窗口。
type monthCase struct {
	name  string // 场景名称
	month string // 工资月
	zone  string // 账套时区
	want  Window // 期望的半开窗口
}

// sliceCase 描述一次切片的月份、任职段、来源和期望结果。
type sliceCase struct {
	name    string   // 场景名称
	month   string   // 工资月
	segment Window   // 任职段，空止日表示持续
	bounds  []Window // 全部来源的起止日
	want    []Window // 期望切片，按日期升序，nil 表示期望为空
}

// primaryCase 描述一次应通过的主核算判定。
type primaryCase struct {
	name string // 场景名称
	part Window // 待核对的切片
	rows []Book // 账套行，顺序不保证
	want int64  // 期望的唯一主核算账套编号
}

// primaryErrorCase 描述一个应被拒绝的主核算判定。
type primaryErrorCase struct {
	name string // 场景名称
	part Window // 待核对的切片
	rows []Book // 账套行
	want error  // 期望的错误分类
}

// checkMonthBoundary 核对自然月窗口的首日和下月首日。
func checkMonthBoundary(t *testing.T, tc monthCase) {
	t.Helper()
	got, err := Month(tc.month, tc.zone)
	// 换算失败或首末日不符都视为月界错误。
	if err != nil || got != tc.want {
		t.Errorf("%s: Month = (%+v, %v), want (%+v, nil)", tc.name, got, err, tc.want)
	}
}

// checkMonthInvalid 核对非法月份或时区只返回统一错误和空窗口。
func checkMonthInvalid(t *testing.T, tc monthCase) {
	t.Helper()
	got, err := Month(tc.month, tc.zone)
	// 非法输入不得产生任何可用窗口。
	if !errors.Is(err, ErrInvalidWindow) || got != (Window{}) {
		t.Errorf("%s: Month = (%+v, %v), want (empty, ErrInvalidWindow)", tc.name, got, err)
	}
}

// checkSliceCase 核对一个切片场景的顺序、起止日和数量。
func checkSliceCase(t *testing.T, tc sliceCase) {
	t.Helper()
	got, err := Parts(tc.month, tc.segment, tc.bounds)
	// 任意一项不符都视为切片错误。
	if err != nil || !slices.Equal(got, tc.want) {
		t.Errorf("%s: Parts = (%+v, %v), want (%+v, nil)", tc.name, got, err, tc.want)
	}
}

// assertSliceInvalid 核对切片被拒绝时只返回统一错误和空结果。
func assertSliceInvalid(t *testing.T, tc sliceCase) {
	t.Helper()
	got, err := Parts(tc.month, tc.segment, tc.bounds)
	// 非法输入不得产生任何可用切片。
	if !errors.Is(err, ErrInvalidWindow) || got != nil {
		t.Errorf("%s: Parts = (%+v, %v), want (nil, ErrInvalidWindow)", tc.name, got, err)
	}
}

// sliceParts 调用 Parts 并要求成功，返回按日期升序的切片。
func sliceParts(t *testing.T, month string, segment Window, bounds []Window) []Window {
	t.Helper()
	got, err := Parts(month, segment, bounds)
	if err != nil {
		t.Fatalf("Parts(%q, %+v, %+v) error = %v", month, segment, bounds, err)
	}
	return got
}

// sliceBook 构造一段非汇总账套责任，空止日表示持续。
func sliceBook(id int64, from, until string) Book {
	return Book{Period: Window{From: from, Until: until}, ID: id}
}

// sliceSummary 构造一行集团汇总，不取得主核算权。
func sliceSummary(id int64, from, until string) Book {
	return Book{Period: Window{From: from, Until: until}, ID: id, GroupOnly: true}
}

// checkPrimaryCase 核对主核算判定返回期望的唯一账套。
func checkPrimaryCase(t *testing.T, tc primaryCase) {
	t.Helper()
	got, err := Primary(tc.part, tc.rows)
	// 编号不符或报错都视为判定失败。
	if err != nil || got != tc.want {
		t.Errorf("%s: Primary = (%d, %v), want (%d, nil)", tc.name, got, err, tc.want)
	}
}

// assertPrimaryError 核对主核算被拒绝时只返回零值和期望的错误分类。
func assertPrimaryError(t *testing.T, tc primaryErrorCase) {
	t.Helper()
	got, err := Primary(tc.part, tc.rows)
	// 错误分类不符或仍返回编号都视为漏判。
	if !errors.Is(err, tc.want) || got != 0 {
		t.Errorf("%s: Primary = (%d, %v), want (0, %v)", tc.name, got, err, tc.want)
	}
}

// monthBoundaryCases 返回含闰年、跨年、夏令时和海外日历的自然月场景。
func monthBoundaryCases() []monthCase {
	return []monthCase{
		{name: "上海闰年二月含闰日且止于三月一日", month: "2028-02", zone: "Asia/Shanghai", want: Window{From: "2028-02-01", Until: "2028-03-01"}},
		{name: "上海平年二月止于三月一日", month: "2027-02", zone: "Asia/Shanghai", want: Window{From: "2027-02-01", Until: "2027-03-01"}},
		{name: "三十一天月份", month: "2028-01", zone: "Asia/Shanghai", want: Window{From: "2028-01-01", Until: "2028-02-01"}},
		{name: "三十天月份", month: "2028-11", zone: "Asia/Shanghai", want: Window{From: "2028-11-01", Until: "2028-12-01"}},
		{name: "十二月跨年", month: "2028-12", zone: "Asia/Shanghai", want: Window{From: "2028-12-01", Until: "2029-01-01"}},
		{name: "UTC+14 海外日历按当地日期起算", month: "2028-02", zone: "Pacific/Kiritimati", want: Window{From: "2028-02-01", Until: "2028-03-01"}},
		{name: "UTC-11 海外日历跨年按当地日期收尾", month: "2028-12", zone: "Pacific/Pago_Pago", want: Window{From: "2028-12-01", Until: "2029-01-01"}},
		{name: "夏令时开始月不受月中切换影响", month: "2028-03", zone: "America/New_York", want: Window{From: "2028-03-01", Until: "2028-04-01"}},
		{name: "夏令时结束月不受月末切换影响", month: "2028-10", zone: "Europe/London", want: Window{From: "2028-10-01", Until: "2028-11-01"}},
		{name: "最小正年份", month: "0001-01", zone: "UTC", want: Window{From: "0001-01-01", Until: "0001-02-01"}},
	}
}

// monthInvalidCases 返回应被拒绝的月份与时区组合。
func monthInvalidCases() []monthCase {
	return []monthCase{
		{name: "空月份", month: "", zone: "Asia/Shanghai"},
		{name: "月份未补零", month: "2028-2", zone: "Asia/Shanghai"},
		{name: "月份超出范围", month: "2028-13", zone: "Asia/Shanghai"},
		{name: "月份为零", month: "2028-00", zone: "Asia/Shanghai"},
		{name: "月份夹带日期", month: "2028-02-01", zone: "Asia/Shanghai"},
		{name: "零年", month: "0000-01", zone: "Asia/Shanghai"},
		{name: "下月首日超出四位年份", month: "9999-12", zone: "Asia/Shanghai"},
		{name: "月份含前导空格", month: " 2028-02", zone: "Asia/Shanghai"},
		{name: "空时区", month: "2028-02", zone: ""},
		{name: "本机时区别名", month: "2028-02", zone: "Local"},
		{name: "未知时区", month: "2028-02", zone: "Mars/Olympus"},
		{name: "时区大小写不符", month: "2028-02", zone: "asia/shanghai"},
		{name: "时区含尾部空格", month: "2028-02", zone: "Asia/Shanghai "},
	}
}

// shanghaiSegments 返回贯穿样例二月内的三段任职：甲店、乙店和丙店支援。
func shanghaiSegments() []Window {
	return []Window{
		{From: "2028-01-10", Until: "2028-02-16"},
		{From: "2028-02-16"},
		{From: "2028-02-20", Until: "2028-02-23"},
	}
}

// shanghaiBasisChange 返回二十五日更换责任依据的两段来源。
func shanghaiBasisChange() []Window {
	return []Window{{From: "2028-02-01", Until: "2028-02-25"}, {From: "2028-02-25"}}
}

// countSliceRows 统计上海样例各任职段在二月内的输出行数。
func countSliceRows(t *testing.T, segments, bounds []Window) int {
	t.Helper()
	total := 0
	// 每段任职分别切片后累加实际输出行。
	for _, segment := range segments {
		total += len(sliceParts(t, "2028-02", segment, bounds))
	}
	return total
}

// partCutCases 返回按来源起止日切片的边界场景，月份均为 2028 年 2 月。
func partCutCases() []sliceCase {
	whole := []Window{{From: "2028-02-01", Until: "2028-03-01"}}
	return []sliceCase{
		{name: "无来源时整月为一片", month: "2028-02", segment: openFebruary, want: whole},
		{name: "空来源列表同样不切", month: "2028-02", segment: openFebruary, bounds: []Window{}, want: whole},
		{name: "按全部来源起止日切开并排序去重", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-02-25"}, {From: "2028-02-01", Until: "2028-02-16"}, {From: "2028-02-16"}, {From: "2028-02-25", Until: "2028-03-01"}}, want: []Window{{From: "2028-02-01", Until: "2028-02-16"}, {From: "2028-02-16", Until: "2028-02-25"}, {From: "2028-02-25", Until: "2028-03-01"}}},
		{name: "与月界重合的起止日不产生零长切片", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-01-01", Until: "2028-02-01"}, {From: "2028-03-01"}}, want: whole},
		{name: "月份之外的来源起止日不参与切片", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-01-05", Until: "2028-01-10"}, {From: "2028-03-05", Until: "2028-03-10"}}, want: whole},
		{name: "两个来源之间夹出的单日照样保留", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-02-01", Until: "2028-02-20"}, {From: "2028-02-21"}}, want: []Window{{From: "2028-02-01", Until: "2028-02-20"}, {From: "2028-02-20", Until: "2028-02-21"}, {From: "2028-02-21", Until: "2028-03-01"}}},
		{name: "单日任职保留为一片", month: "2028-02", segment: Window{From: "2028-02-21", Until: "2028-02-22"}, want: []Window{{From: "2028-02-21", Until: "2028-02-22"}}},
		{name: "闰日单日任职止于三月一日", month: "2028-02", segment: Window{From: "2028-02-29", Until: "2028-03-01"}, want: []Window{{From: "2028-02-29", Until: "2028-03-01"}}},
		{name: "任职段早于月份开始时裁到月界", month: "2028-02", segment: Window{From: "2027-12-01"}, want: whole},
		{name: "任职段晚于月份开始时从生效日切起", month: "2028-02", segment: Window{From: "2028-02-10"}, bounds: shanghaiBasisChange(), want: []Window{{From: "2028-02-10", Until: "2028-02-25"}, {From: "2028-02-25", Until: "2028-03-01"}}},
		{name: "任职段在月内结束时裁到最后生效日的次日", month: "2028-02", segment: Window{From: "2028-02-10", Until: "2028-02-20"}, want: []Window{{From: "2028-02-10", Until: "2028-02-20"}}},
		{name: "任职段内部再按来源切开", month: "2028-02", segment: Window{From: "2028-02-10", Until: "2028-02-20"}, bounds: []Window{{From: "2028-02-01", Until: "2028-02-15"}, {From: "2028-02-15", Until: "2028-03-01"}}, want: []Window{{From: "2028-02-10", Until: "2028-02-15"}, {From: "2028-02-15", Until: "2028-02-20"}}},
		{name: "任职段正好是整个月", month: "2028-02", segment: Window{From: "2028-02-01", Until: "2028-03-01"}, want: whole},
		{name: "平年二月止于三月一日", month: "2027-02", segment: Window{From: "2027-02-01"}, want: []Window{{From: "2027-02-01", Until: "2027-03-01"}}},
	}
}

// partInvalidCases 返回月份、任职段或任一来源非法的切片场景。
func partInvalidCases() []sliceCase {
	return []sliceCase{
		{name: "月份非法", month: "2028-13", segment: openFebruary},
		{name: "月份为零年", month: "0000-01", segment: openFebruary},
		{name: "任职段起日为空", month: "2028-02", segment: Window{}},
		{name: "任职段起日不存在", month: "2028-02", segment: Window{From: "2028-02-30"}},
		{name: "任职段起日未补零", month: "2028-02", segment: Window{From: "2028-2-01"}},
		{name: "任职段止日不存在", month: "2027-02", segment: Window{From: "2027-02-01", Until: "2027-02-29"}},
		{name: "任职段止日等于起日", month: "2028-02", segment: Window{From: "2028-02-10", Until: "2028-02-10"}},
		{name: "任职段止日早于起日", month: "2028-02", segment: Window{From: "2028-02-10", Until: "2028-02-05"}},
		{name: "任职段为零年日期", month: "2028-02", segment: Window{From: "0000-01-01"}},
		{name: "来源起日为空", month: "2028-02", segment: openFebruary, bounds: []Window{{}}},
		{name: "来源止日不存在", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-02-01", Until: "2028-02-30"}}},
		{name: "来源为零长窗口", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-02-10", Until: "2028-02-10"}}},
		{name: "来源止日早于起日", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-02-15", Until: "2028-02-12"}}},
		{name: "合法来源之外有一个非法来源即拒绝", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-02-01", Until: "2028-02-10"}, {From: "2028-02-15", Until: "2028-02-12"}}},
		{name: "与月份不相交的来源同样须有效", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "2028-03-05", Until: "2028-03-04"}}},
		{name: "来源为零年日期", month: "2028-02", segment: openFebruary, bounds: []Window{{From: "0000-00-00"}}},
	}
}

// primaryValidCases 返回整月切片上应唯一确定的非汇总账套场景。
func primaryValidCases() []primaryCase {
	return []primaryCase{
		{name: "唯一账套自月初持续覆盖", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "")}, want: 7},
		{name: "账套期间宽于切片", part: closedFebruary, rows: []Book{sliceBook(7, "2027-01-01", "2029-01-01")}, want: 7},
		{name: "账套期间恰等于切片", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "2028-03-01")}, want: 7},
		{name: "与切片不相交的账套不参与", part: closedFebruary, rows: []Book{sliceBook(8, "2028-03-01", ""), sliceBook(7, "2028-02-01", "2028-03-01")}, want: 7},
		{name: "集团汇总不取得主核算权", part: closedFebruary, rows: []Book{sliceSummary(9, "2028-02-01", ""), sliceBook(7, "2028-02-01", "")}, want: 7},
		{name: "集团汇总编号为零不影响判定", part: closedFebruary, rows: []Book{sliceSummary(0, "2028-02-01", ""), sliceBook(7, "2028-02-01", "")}, want: 7},
		{name: "同一账套相邻两段期间共同覆盖", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "2028-02-16"), sliceBook(7, "2028-02-16", "")}, want: 7},
		{name: "输入乱序不影响结果", part: closedFebruary, rows: []Book{sliceBook(8, "2028-03-01", ""), sliceBook(7, "2028-01-01", "2028-03-01")}, want: 7},
		{name: "月中切片取覆盖它的账套", part: Window{From: "2028-02-16", Until: "2028-02-25"}, rows: []Book{sliceBook(7, "2028-02-01", "2028-02-16"), sliceBook(8, "2028-02-16", "")}, want: 8},
	}
}

// primaryRejectedCases 返回缺失、部分覆盖和重叠三类应拒绝的主核算场景。
func primaryRejectedCases() []primaryErrorCase {
	return []primaryErrorCase{
		{name: "没有账套行", part: closedFebruary, rows: nil, want: ErrMissingBook},
		{name: "账套都与切片不相交", part: closedFebruary, rows: []Book{sliceBook(8, "2028-03-01", "")}, want: ErrMissingBook},
		{name: "只有集团汇总覆盖", part: closedFebruary, rows: []Book{sliceSummary(9, "2028-02-01", "")}, want: ErrMissingBook},
		{name: "账套只覆盖前半段", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "2028-02-16")}, want: ErrPartialBook},
		{name: "账套只覆盖后半段", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-16", "")}, want: ErrPartialBook},
		{name: "两个账套首尾相接各覆盖一半", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "2028-02-16"), sliceBook(8, "2028-02-16", "")}, want: ErrPartialBook},
		{name: "同一账套中间缺一天", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "2028-02-10"), sliceBook(7, "2028-02-11", "")}, want: ErrPartialBook},
		{name: "集团汇总不能补足缺口", part: closedFebruary, rows: []Book{sliceSummary(9, "2028-02-01", ""), sliceBook(7, "2028-02-01", "2028-02-16")}, want: ErrPartialBook},
		{name: "账套自十六日起而切片自十日起", part: Window{From: "2028-02-10", Until: "2028-02-25"}, rows: []Book{sliceBook(8, "2028-02-16", "")}, want: ErrPartialBook},
		{name: "两个账套都完整覆盖", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", ""), sliceBook(8, "2028-02-01", "")}, want: ErrOverlapBook},
		{name: "完整账套与局部账套同日重叠", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", ""), sliceBook(8, "2028-02-10", "2028-02-20")}, want: ErrOverlapBook},
		{name: "两个局部账套在中部重叠", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "2028-02-10"), sliceBook(8, "2028-02-05", "2028-02-20")}, want: ErrOverlapBook},
		{name: "跨月账套与当月账套重叠", part: closedFebruary, rows: []Book{sliceBook(7, "2027-01-01", "2028-02-20"), sliceBook(8, "2028-02-10", "")}, want: ErrOverlapBook},
		{name: "同一账套相邻两段与另一账套重叠", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "2028-02-16"), sliceBook(7, "2028-02-16", ""), sliceBook(8, "2028-02-10", "2028-02-20")}, want: ErrOverlapBook},
		{name: "同一账套重复行", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", ""), sliceBook(7, "2028-02-01", "")}, want: ErrOverlapBook},
		{name: "同一账套部分重叠", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", "2028-02-20"), sliceBook(7, "2028-02-10", "")}, want: ErrOverlapBook},
		{name: "同一账套一段包含另一段", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", ""), sliceBook(7, "2028-02-10", "2028-02-20")}, want: ErrOverlapBook},
	}
}

// TestPERSlicesMonthNaturalBoundaries 验证自然月按当地日历取首日和下月首日，含闰年、跨年及海外日历。
func TestPERSlicesMonthNaturalBoundaries(t *testing.T) {
	// 逐个核对月份与账套时区组合的首末日。
	for _, tc := range monthBoundaryCases() {
		checkMonthBoundary(t, tc)
	}
}

// TestPERSlicesMonthRejectsInvalidInput 验证月份与时区必须严格有效，不回退到 UTC 或本机时区。
func TestPERSlicesMonthRejectsInvalidInput(t *testing.T) {
	// 逐个核对非法输入的统一错误分类。
	for _, tc := range monthInvalidCases() {
		checkMonthInvalid(t, tc)
	}
}

// TestPERSlicesPartsShanghaiSample 验证上海 2028 年 2 月样例的月初、调店、支援、闰日和三月边界。
func TestPERSlicesPartsShanghaiSample(t *testing.T) {
	segments := shanghaiSegments()
	tests := []sliceCase{
		{name: "甲店裁到月界和调离日", month: "2028-02", segment: segments[0], bounds: shanghaiBasisChange(), want: []Window{{From: "2028-02-01", Until: "2028-02-16"}}},
		{name: "乙店不换依据时一行覆盖闰日到三月一日", month: "2028-02", segment: segments[1], want: []Window{{From: "2028-02-16", Until: "2028-03-01"}}},
		{name: "乙店换依据后拆成两行", month: "2028-02", segment: segments[1], bounds: shanghaiBasisChange(), want: []Window{{From: "2028-02-16", Until: "2028-02-25"}, {From: "2028-02-25", Until: "2028-03-01"}}},
		{name: "丙店支援保持独立三日照", month: "2028-02", segment: segments[2], bounds: shanghaiBasisChange(), want: []Window{{From: "2028-02-20", Until: "2028-02-23"}}},
	}
	// 逐段核对切片的起止日。
	for _, tc := range tests {
		checkSliceCase(t, tc)
	}
}

// TestPERSlicesPartsBasisChangeOnlySplitsRows 验证单纯依据换版只拆输出行，不增加任职段。
func TestPERSlicesPartsBasisChangeOnlySplitsRows(t *testing.T) {
	// 不换依据时三段任职合计三行。
	if got := countSliceRows(t, shanghaiSegments(), nil); got != 3 {
		t.Errorf("rows without basis change = %d, want 3", got)
	}
	// 二十五日只换责任依据后文件为四行，任职仍是三段。
	if got := countSliceRows(t, shanghaiSegments(), shanghaiBasisChange()); got != 4 {
		t.Errorf("rows after basis change = %d, want 4", got)
	}
}

// TestPERSlicesPartsCutsByEveryBound 验证交集按全部来源起止日切开，单日保留且结果升序。
func TestPERSlicesPartsCutsByEveryBound(t *testing.T) {
	// 逐场景核对切片结果。
	for _, tc := range partCutCases() {
		checkSliceCase(t, tc)
	}
}

// TestPERSlicesPartsWithoutIntersection 验证任职段与月份不相交时返回空切片且不报错。
func TestPERSlicesPartsWithoutIntersection(t *testing.T) {
	tests := []sliceCase{
		{name: "任职段在月份开始前已结束", month: "2028-02", segment: Window{From: "2027-12-01", Until: "2028-02-01"}},
		{name: "任职段整段在一月", month: "2028-02", segment: Window{From: "2028-01-01", Until: "2028-01-31"}},
		{name: "任职段在月份结束后才开始", month: "2028-02", segment: Window{From: "2028-03-01"}},
		{name: "任职段整段在三月", month: "2028-02", segment: Window{From: "2028-03-05", Until: "2028-03-10"}},
		{name: "带有覆盖整月的来源仍为空", month: "2028-02", segment: Window{From: "2028-03-01"}, bounds: []Window{{From: "2028-02-01"}}},
	}
	// 期望全部为空切片。
	for _, tc := range tests {
		checkSliceCase(t, tc)
	}
}

// TestPERSlicesPartsRejectsInvalidInput 验证月份、任职段和每个来源都须严格有效，包括与月份无关的来源。
func TestPERSlicesPartsRejectsInvalidInput(t *testing.T) {
	// 逐场景核对统一错误分类和空结果。
	for _, tc := range partInvalidCases() {
		assertSliceInvalid(t, tc)
	}
}

// TestPERSlicesPartsKeepsInputsUnchanged 验证切片不改动来源的顺序和内容，也不与其共用底层数组。
func TestPERSlicesPartsKeepsInputsUnchanged(t *testing.T) {
	bounds := []Window{{From: "2028-02-25"}, {From: "2028-02-01", Until: "2028-02-16"}, {From: "2028-02-16"}}
	original := slices.Clone(bounds)
	got, err := Parts("2028-02", openFebruary, bounds)
	// 调用必须成功且来源保持原样。
	if err != nil || !slices.Equal(bounds, original) {
		t.Fatalf("Parts = (%+v, %v), bounds = %+v, want unchanged %+v", got, err, bounds, original)
	}
	// 改写返回的切片不得影响调用方的来源。
	got[0].From = "changed"
	if !slices.Equal(bounds, original) {
		t.Fatalf("Parts shared backing array with bounds: %+v, want %+v", bounds, original)
	}
}

// TestPERSlicesPrimaryTakesUniqueFullCover 验证只取覆盖完整切片的唯一非汇总账套。
func TestPERSlicesPrimaryTakesUniqueFullCover(t *testing.T) {
	// 逐场景核对返回的账套编号。
	for _, tc := range primaryValidCases() {
		checkPrimaryCase(t, tc)
	}
}

// TestPERSlicesPrimaryRejectsAmbiguity 验证部分覆盖、重叠和缺失均被拒绝并各自分类。
func TestPERSlicesPrimaryRejectsAmbiguity(t *testing.T) {
	// 逐场景核对拒绝的错误分类。
	for _, tc := range primaryRejectedCases() {
		assertPrimaryError(t, tc)
	}
}

// TestPERSlicesPrimaryRejectsInvalidInput 验证切片和每个账套期间都须严格有效，非汇总账套编号须为正。
func TestPERSlicesPrimaryRejectsInvalidInput(t *testing.T) {
	tests := []primaryErrorCase{
		{name: "切片没有止日", part: openFebruary, rows: []Book{sliceBook(7, "2028-02-01", "")}, want: ErrInvalidWindow},
		{name: "切片为零长", part: Window{From: "2028-02-10", Until: "2028-02-10"}, rows: []Book{sliceBook(7, "2028-02-01", "")}, want: ErrInvalidWindow},
		{name: "切片止日早于起日", part: Window{From: "2028-02-10", Until: "2028-02-05"}, rows: []Book{sliceBook(7, "2028-02-01", "")}, want: ErrInvalidWindow},
		{name: "切片日期不存在", part: Window{From: "2028-02-01", Until: "2028-02-30"}, rows: []Book{sliceBook(7, "2028-02-01", "")}, want: ErrInvalidWindow},
		{name: "账套期间止日早于起日", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-15", "2028-02-12")}, want: ErrInvalidWindow},
		{name: "账套期间为零长", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-10", "2028-02-10")}, want: ErrInvalidWindow},
		{name: "账套期间日期不存在", part: closedFebruary, rows: []Book{sliceBook(7, "2027-02-29", "")}, want: ErrInvalidWindow},
		{name: "与切片不相交的账套期间同样须有效", part: closedFebruary, rows: []Book{sliceBook(7, "2028-02-01", ""), sliceBook(8, "2028-03-05", "2028-03-04")}, want: ErrInvalidWindow},
		{name: "非汇总账套编号为零", part: closedFebruary, rows: []Book{sliceBook(0, "2028-02-01", "")}, want: ErrInvalidWindow},
		{name: "非汇总账套编号为负", part: closedFebruary, rows: []Book{sliceBook(-1, "2028-02-01", "")}, want: ErrInvalidWindow},
	}
	// 逐场景核对统一错误分类。
	for _, tc := range tests {
		assertPrimaryError(t, tc)
	}
}

// TestPERSlicesPrimaryKeepsRowsUnchanged 验证主核算判定不改动账套行的顺序和内容。
func TestPERSlicesPrimaryKeepsRowsUnchanged(t *testing.T) {
	rows := []Book{sliceBook(8, "2028-03-01", ""), sliceBook(7, "2028-01-01", "2028-02-16"), sliceBook(7, "2028-02-16", "")}
	original := slices.Clone(rows)
	got, err := Primary(closedFebruary, rows)
	// 乱序输入仍取唯一账套，且行保持原样。
	if err != nil || got != 7 || !slices.Equal(rows, original) {
		t.Fatalf("Primary = (%d, %v), rows = %+v, want 7 and unchanged %+v", got, err, rows, original)
	}
}
