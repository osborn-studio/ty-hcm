// 人事业务展示必须能把入库的半开期间无损还原，长期仅限末段。
package per_test

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPERValuesDatesRoundTrip 空止日表示一直有效，不能与日期错误混为一谈。
func TestPERValuesDatesRoundTrip(t *testing.T) {
	for _, last := range []string{"", "2028-02-29", "2028-03-31"} {
		const first = "2028-02-29"
		period, err := per.BusinessPeriod(first, last)
		if err != nil {
			t.Fatal(err)
		}
		// 末段展示只做一次半开到闭区间的转换。
		from, through, err := per.BusinessDates(period, true)
		if err != nil || from != first || through != last {
			t.Fatalf("原止日 %q，展示 %q 至 %q，错误 %v", last, from, through, err)
		}
	}
}

// TestPERValuesDatesOpenGuard 缺少合法首日或非末段缺失截止日，均不得展示为长期任职。
func TestPERValuesDatesOpenGuard(t *testing.T) {
	for _, first := range []string{"", "2027-02-29", "2028-02-29"} {
		period := orgfacts.Period{From: first}
		// 对合法首日使用非末段，对非法首日验证开放末段也受限。
		from, last, err := per.BusinessDates(period, first != "2028-02-29")
		if err != orgfacts.ErrInvalid || from != "" || last != "" {
			t.Errorf("错误期间 %q 返回 %q 到 %q，错误 %v", first, from, last, err)
		}
	}
}

// TestPERValuesDateMissingMidnight 账套当地无该日或零点被跳过，不能悄悄落到前一天。
func TestPERValuesDateMissingMidnight(t *testing.T) {
	gaps := map[string]orgfacts.Period{
		"Pacific/Apia":      {From: "2011-12-30", Until: "2011-12-31"},
		"America/Sao_Paulo": {From: "2018-11-03", Until: "2018-11-04"},
	}
	// 只有确实存在的当地零点才可作为结算边界。
	for zone, p := range gaps {
		start, end, err := per.PeriodBounds(p, zone)
		if err != orgfacts.ErrInvalid || !start.IsZero() || !end.IsZero() {
			t.Errorf("%s 缺失零点，实际 %v ~ %v，错误 %v", zone, start, end, err)
		}
	}
}
