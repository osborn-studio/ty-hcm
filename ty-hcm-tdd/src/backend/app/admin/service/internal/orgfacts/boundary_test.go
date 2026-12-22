// 复核跨边界、部分授权和数值精度，借调只使用原有份额。
package orgfacts

import "testing"

// TestLoanShare 同一雇佣可见原任职时，支援不能凭另一份份额扩大当量。
func TestLoanShare(t *testing.T) {
	a, b := assignment(), assignment()
	b.Kind, b.OrgID, b.Worksite, b.Segment, b.Share = "SECONDMENT", 12, "temporary", "support", "unrelated"
	_, err := Summarize(month(), []Assignment{b, a})
	expect(t, err, ErrConflict)
	// 单店可见支援时不得读取或推断未获权的原店名册。
	s := month()
	s.OrgIDs = []uint32{12}
	result, err := Summarize(s, []Assignment{a, b})
	expect(t, err, nil)
	if result.People != 1 || result.Segments != 1 || result.Periods[0].Value != "1" {
		t.Fatal("支援门店错误采用无权任职")
	}
}

// TestPrecisionAndCalendar 有效数字最多二十位，不能丢失第八位小数。
func TestPrecisionAndCalendar(t *testing.T) {
	a := assignment()
	a.FTE = "123456789012.12345678"
	got, err := Summarize(month(), []Assignment{a})
	expect(t, err, nil)
	if got.Periods[0].Value != a.FTE {
		t.Fatal("当量发生精度损失")
	}
	a.FTE = "1234567890123.12345678"
	_, err = Summarize(month(), []Assignment{a})
	expect(t, err, ErrInvalid)
	// 闰日观察时，前一天结束的行与下个月生效的行均不可展示。
	s := month()
	s.Period.From = "2028-02-29"
	a.Period.Until = s.Period.From
	b := assignment()
	b.Period = Period{From: s.Period.Until}
	got, err = Summarize(s, []Assignment{a, b})
	expect(t, err, nil)
	if !got.Pending || len(got.Periods) > 0 {
		t.Fatal("截止边界错误采纳旧数据")
	}
}
