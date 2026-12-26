// 手工发起使用服务端复核的岗位和工资组，金额不得经浮点转换。
package per

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0034Amount 合法文本原样保留并逐个拒绝精度、单位混写和控制字符。
func TestPER0034Amount(t *testing.T) {
	// 合法上下界和有意保留的小数末尾零。
	for _, v := range []string{"0.01", "1", "10.1", "01.20", "999999999.99"} {
		amount, err := EntryAmount(v)
		require.NoError(t, err)
		require.Equal(t, v, amount)
	}
	// 既不截位，也不接受符号、分组和科学计数。
	for _, v := range []string{"", "0", "0.00", "-1", "+1", ".01", "1.", "1.000", "2.999", "1000000000", "1000000000.00", "1e2", "10,000", "1元", " 1.2", "1\t", "1\n", "１.２"} {
		_, err := EntryAmount(v)
		require.Error(t, err)
	}
}

// TestPER0034Length 工资在解析前限长，哪怕都是前导零也不能超过 32 个字符。
func TestPER0034Length(t *testing.T) {
	text := strings.Repeat("0", 28) + "1.23"
	_, err := EntryAmount(text)
	require.NoError(t, err)
	for _, p := range []string{"0", strings.Repeat("0", 1<<16)} {
		_, err = EntryAmount(p + text)
		require.Error(t, err)
	}
}

// TestPER0034Canonical 密封与本人展示共用两位小数金额，不用输入原文。
func TestPER0034Canonical(t *testing.T) {
	v, c := issueExample()
	for text, want := range map[string]string{"001": "1.00", "001.2": "1.20", "000.01": "0.01", "000999999999.99": "999999999.99"} {
		v.Amount = text
		offer, err := v.Resolve(c)
		require.NoError(t, err)
		require.Equal(t, want, offer.Amount)
	}
}

// issueExample 唯一上级从岗位带出，工资单位和工作地均为核准结果。
func issueExample() (EntryTerms, EntryCatalog) {
	v := EntryTerms{Company: "A", Store: 2, Position: "P01", Start: "2028-02-29", Employment: "FULL", NoProbation: true, Seat: "COUNT", PayGroup: "monthly", Amount: "1200.50"}
	c := EntryCatalog{Company: "A", Store: 2, Position: "P01", Department: "sales", Worksite: "SH", PayGroup: "monthly", Unit: "元/月", Currency: "CNY",
		Suggested: []string{"lead"}, Eligible: []string{"lead", "other"}}
	return v, c
}

// TestPER0034Supervisor 只自动带出唯一有效建议，其他情况必须由 HR 选定。
func TestPER0034Supervisor(t *testing.T) {
	v, c := issueExample()
	out, err := v.Resolve(c)
	require.NoError(t, err)
	require.Equal(t, "lead", out.Supervisor)
	require.Equal(t, "元/月", out.Unit)
	// 多位、无建议和原建议失效时都不猜人。
	for _, list := range [][]string{nil, {"lead", "other"}, {"expired"}} {
		c.Suggested = list
		_, err = v.Resolve(c)
		require.Error(t, err)
	}
	v.Supervisor = "other"
	out, err = v.Resolve(c)
	require.NoError(t, err)
	require.Equal(t, "other", out.Supervisor)
	v.Supervisor = "expired"
	_, err = v.Resolve(c)
	require.Error(t, err)
}

// TestPER0034Dates 全职二选一，其他三类可以不设试用，按真实自然日核验。
func TestPER0034Dates(t *testing.T) {
	v, c := issueExample()
	v.NoProbation = false
	_, err := v.Resolve(c)
	require.Error(t, err)
	// 试用期可在入职当天结束。
	v.ProbationEnd = v.Start
	_, err = v.Resolve(c)
	require.NoError(t, err)
	v.ProbationEnd = ""
	for _, kind := range []string{"PART_TIME", "INTERN", "LABOR"} {
		v.Employment = kind
		_, err = v.Resolve(c)
		require.NoError(t, err)
	}
}

// TestPER0034Invalid 缺任何必填、日期倒置、超长或控制字符都不得发起。
func TestPER0034Invalid(t *testing.T) {
	for _, edit := range []func(*EntryTerms){
		func(v *EntryTerms) { v.Start = "2027-02-29" }, func(v *EntryTerms) { v.Position = "" }, func(v *EntryTerms) { v.Company = "" },
		func(v *EntryTerms) { v.Store = 0 }, func(v *EntryTerms) { v.PayGroup = "" }, func(v *EntryTerms) { v.Amount = "" },
		func(v *EntryTerms) { v.Employment = "OTHER" }, func(v *EntryTerms) { v.ProbationEnd = v.Start },
		func(v *EntryTerms) { v.NoProbation = false; v.ProbationEnd = "2028-02-28" },
		func(v *EntryTerms) { v.Position = "P01\n" }, func(v *EntryTerms) { v.Position = strings.Repeat("岗", 65) },
		func(v *EntryTerms) { v.Seat = "" }, func(v *EntryTerms) { v.Seat = "EXEMPT" }, func(v *EntryTerms) { v.ExemptReason = "夹带" },
	} {
		// 每次只引入一种异常。
		v, c := issueExample()
		edit(&v)
		_, err := v.Resolve(c)
		require.Error(t, err)
	}
}

// TestPER0034Catalog 不得挪用其他工资组的单位或伪造免占依据。
func TestPER0034Catalog(t *testing.T) {
	for _, edit := range []func(*EntryCatalog){
		func(c *EntryCatalog) { c.PayGroup = "hourly" }, func(c *EntryCatalog) { c.Currency = "cny" }, func(c *EntryCatalog) { c.Unit = "" },
		func(c *EntryCatalog) { c.Worksite = "" }, func(c *EntryCatalog) { c.Department = "" }, func(c *EntryCatalog) { c.Eligible = nil },
	} {
		v, c := issueExample()
		edit(&c)
		_, err := v.Resolve(c)
		require.Error(t, err)
	}
	// 免占须在已核范围并有书面原因。
	checkExemption(t)
}

// checkExemption 权限仍由编制服务负责，手工侧复核本人选择和原因。
func checkExemption(t *testing.T) {
	v, c := issueExample()
	v.Seat, v.ExemptReason = "EXEMPT", "合成依据"
	_, err := v.Resolve(c)
	require.Error(t, err)
	c.CanExempt = true
	_, err = v.Resolve(c)
	require.NoError(t, err)
	// 原因不能超长。
	v.ExemptReason = strings.Repeat("因", 501)
	_, err = v.Resolve(c)
	require.Error(t, err)
}
