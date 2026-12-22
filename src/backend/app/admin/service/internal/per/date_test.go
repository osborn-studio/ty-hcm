// 人事业务日期测试覆盖自然日、月界、时区和非法边界。
package per

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// periodBoundsCase 描述一个有限期间的属地零点边界。
type periodBoundsCase struct {
	name     string          // 场景名称
	period   orgfacts.Period // 输入的半开期间
	zone     string          // IANA 时区
	from     time.Time       // 期望的起点时刻
	until    time.Time       // 期望的终点时刻
	duration time.Duration   // 期望的实际时长
}

// periodBoundsInvalidCase 描述一个应被拒绝的期间时区组合。
type periodBoundsInvalidCase struct {
	name   string          // 场景名称
	period orgfacts.Period // 输入期间
	zone   string          // 输入时区
}

// TestPERValuesDateBusinessPeriod 验证含首尾的输入只转换一次为半开期间。
func TestPERValuesDateBusinessPeriod(t *testing.T) {
	tests := []struct {
		name  string          // 场景名称
		first string          // 首个生效日
		last  string          // 最后生效日，空值表示长期
		want  orgfacts.Period // 期望的半开期间
	}{
		{"同日", "2028-02-29", "2028-02-29", orgfacts.Period{From: "2028-02-29", Until: "2028-03-01"}},
		{"跨年", "2027-12-31", "2027-12-31", orgfacts.Period{From: "2027-12-31", Until: "2028-01-01"}},
		{"开放末段", "2028-02-16", "", orgfacts.Period{From: "2028-02-16"}},
	}
	// 逐场景核对首日和首个失效日。
	for _, tt := range tests {
		got, err := BusinessPeriod(tt.first, tt.last)
		if err != nil || got != tt.want {
			t.Errorf("%s: got=(%+v, %v), want=(%+v, nil)", tt.name, got, err, tt.want)
		}
	}
}

// TestPERValuesDateBusinessPeriodInvalid 验证非法日期、倒置边界和不可表示的次日均被拒绝。
func TestPERValuesDateBusinessPeriodInvalid(t *testing.T) {
	tests := []struct {
		name  string // 场景名称
		first string // 首个生效日
		last  string // 最后生效日
	}{
		{"空首日", "", "2028-02-01"},
		{"非补零日期", "2028-2-01", "2028-02-01"},
		{"不存在首日", "2028-02-30", "2028-03-01"},
		{"零年首日", "0000-01-01", ""},
		{"非法止日", "2028-02-01", "2028-02-30"},
		{"止日早于首日", "2028-02-02", "2028-02-01"},
		{"次日超出日期格式", "9999-12-31", "9999-12-31"},
	}
	// 所有非法输入都必须返回统一错误和零值期间。
	for _, tt := range tests {
		got, err := BusinessPeriod(tt.first, tt.last)
		assertPERInvalidPeriod(t, tt.name, got, err)
	}
}

// assertPERInvalidPeriod 核对期间解析失败时只返回统一错误和零值。
func assertPERInvalidPeriod(t *testing.T, name string, got orgfacts.Period, err error) {
	t.Helper()
	if err != orgfacts.ErrInvalid || got != (orgfacts.Period{}) {
		t.Errorf("%s: got=(%+v, %v), want=(zero, ErrInvalid)", name, got, err)
	}
}

// TestPERValuesDateInclusiveLast 验证有限半开期间可还原为原输入的最后生效日。
func TestPERValuesDateInclusiveLast(t *testing.T) {
	tests := []struct {
		name  string // 场景名称
		first string // 首个生效日
		last  string // 原始最后生效日
	}{
		{"闰日", "2028-02-01", "2028-02-29"},
		{"跨年", "2027-12-01", "2027-12-31"},
		{"同日", "2028-02-29", "2028-02-29"},
	}
	// 先完成一次入库换算，再核对展示反算结果。
	for _, tt := range tests {
		period, err := BusinessPeriod(tt.first, tt.last)
		got, lastErr := InclusiveLast(period)
		if err != nil || lastErr != nil || got != tt.last {
			t.Errorf("%s: got=(%q, %v), conversion=%v, want=(%q, nil)", tt.name, got, lastErr, err, tt.last)
		}
	}
}

// TestPERValuesDateInclusiveLastInvalid 验证开放、空长、倒置及非法边界不能反算止日。
func TestPERValuesDateInclusiveLastInvalid(t *testing.T) {
	tests := []struct {
		name   string          // 场景名称
		period orgfacts.Period // 待反算的期间
	}{
		{"零值期间", orgfacts.Period{}},
		{"开放期间", orgfacts.Period{From: "2028-02-01"}},
		{"非法首日", orgfacts.Period{From: "2028-02-30", Until: "2028-03-01"}},
		{"零年首日", orgfacts.Period{From: "0000-01-01", Until: "0001-01-01"}},
		{"空长期间", orgfacts.Period{From: "2028-02-01", Until: "2028-02-01"}},
		{"倒置期间", orgfacts.Period{From: "2028-03-01", Until: "2028-02-01"}},
		{"非法上界", orgfacts.Period{From: "2028-02-01", Until: "2028-02-30"}},
	}
	// 反算失败时不得返回可被误用的日期文本。
	for _, tt := range tests {
		got, err := InclusiveLast(tt.period)
		assertPERInvalidDate(t, tt.name, got, err)
	}
}

// assertPERInvalidDate 核对日期反算失败时不返回可用文本。
func assertPERInvalidDate(t *testing.T, name, got string, err error) {
	t.Helper()
	if err != orgfacts.ErrInvalid || got != "" {
		t.Errorf("%s: got=(%q, %v), want=(empty, ErrInvalid)", name, got, err)
	}
}

// TestPERValuesDateMonthPeriod 验证月份转换为当月首日至下月首日的半开期间。
func TestPERValuesDateMonthPeriod(t *testing.T) {
	tests := []struct {
		name  string          // 场景名称
		month string          // 输入月份
		want  orgfacts.Period // 期望的月份期间
	}{
		{"上海闰月", "2028-02", orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"}},
		{"跨年月份", "2027-12", orgfacts.Period{From: "2027-12-01", Until: "2028-01-01"}},
	}
	// 月界按日历月推进，不按固定天数计算。
	for _, tt := range tests {
		got, err := MonthPeriod(tt.month)
		if err != nil || got != tt.want {
			t.Errorf("%s: got=(%+v, %v), want=(%+v, nil)", tt.name, got, err, tt.want)
		}
	}
}

// TestPERValuesDateMonthPeriodInvalid 验证非法月份及无法表示下月首日的输入。
func TestPERValuesDateMonthPeriodInvalid(t *testing.T) {
	// 每个输入都必须以统一错误和零值期间拒绝。
	for _, month := range []string{"", "2028-2", "2028-13", "2028-02-01", "0000-01", "9999-12"} {
		got, err := MonthPeriod(month)
		assertPERInvalidPeriod(t, "month="+month, got, err)
	}
}

// TestPERValuesDatePeriodBounds 验证有限期间按属地日历求零点，夏令时日不固定为二十四小时。
func TestPERValuesDatePeriodBounds(t *testing.T) {
	tests := []periodBoundsCase{
		{"上海闰月", orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"}, "Asia/Shanghai",
			time.Date(2028, 1, 31, 16, 0, 0, 0, time.UTC), time.Date(2028, 2, 29, 16, 0, 0, 0, time.UTC), 29 * 24 * time.Hour},
		{"纽约夏令时开始", orgfacts.Period{From: "2028-03-12", Until: "2028-03-13"}, "America/New_York",
			time.Date(2028, 3, 12, 5, 0, 0, 0, time.UTC), time.Date(2028, 3, 13, 4, 0, 0, 0, time.UTC), 23 * time.Hour},
		{"纽约夏令时结束", orgfacts.Period{From: "2028-11-05", Until: "2028-11-06"}, "America/New_York",
			time.Date(2028, 11, 5, 4, 0, 0, 0, time.UTC), time.Date(2028, 11, 6, 5, 0, 0, 0, time.UTC), 25 * time.Hour},
	}
	// 逐场景核对实际时刻、当地零点和经过时长。
	for _, tt := range tests {
		checkPERPeriodBounds(t, tt)
	}
}

// checkPERPeriodBounds 核对期间边界及夏令时引起的实际时长。
func checkPERPeriodBounds(t *testing.T, tt periodBoundsCase) {
	t.Helper()
	from, until, err := PeriodBounds(tt.period, tt.zone)
	if err != nil {
		t.Errorf("%s: unexpected error: %v", tt.name, err)
		return
	}
	// UTC 时刻必须与自然日边界一致。
	if !from.Equal(tt.from) || !until.Equal(tt.until) {
		t.Errorf("%s: bounds=(%s, %s), want=(%s, %s)", tt.name, from, until, tt.from, tt.until)
	}
	// 返回边界必须保留输入时区且为当地零点。
	if from.Hour() != 0 || until.Hour() != 0 || from.Location().String() != tt.zone || until.Location().String() != tt.zone {
		t.Errorf("%s: bounds are not local midnights in %s", tt.name, tt.zone)
	}
	if until.Sub(from) != tt.duration {
		t.Errorf("%s: duration=%s, want=%s", tt.name, until.Sub(from), tt.duration)
	}
}

// TestPERValuesDatePeriodBoundsInvalid 验证开放、非法期间及非 IANA 时区均被拒绝。
func TestPERValuesDatePeriodBoundsInvalid(t *testing.T) {
	valid := orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"}
	tests := []periodBoundsInvalidCase{
		{"开放期间", orgfacts.Period{From: "2028-02-01"}, "Asia/Shanghai"},
		{"空长期间", orgfacts.Period{From: "2028-02-01", Until: "2028-02-01"}, "Asia/Shanghai"},
		{"倒置期间", orgfacts.Period{From: "2028-03-01", Until: "2028-02-01"}, "Asia/Shanghai"},
		{"非法首日", orgfacts.Period{From: "2028-02-30", Until: "2028-03-01"}, "Asia/Shanghai"},
		{"空时区", valid, ""},
		{"本地时区别名", valid, "Local"},
		{"未知时区", valid, "Mars/Base"},
	}
	// 失败时两个时刻都必须保持零值。
	for _, tt := range tests {
		from, until, err := PeriodBounds(tt.period, tt.zone)
		if err != orgfacts.ErrInvalid || !from.IsZero() || !until.IsZero() {
			t.Errorf("%s: got=(%v, %v, %v), want=(zero, zero, ErrInvalid)", tt.name, from, until, err)
		}
	}
}
