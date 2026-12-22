// 核对服务端受控 JSON 的组织、任职、主体、引用及核算结果。
package orgfacts

import (
	"encoding/json"
	"os"
	"testing"
)

// sample 单份测试数据不包含真实身份、账号、薪资和凭据。
func sample(t *testing.T) Bundle {
	t.Helper()
	f, err := os.Open("testdata/sample.json")
	expect(t, err, nil)
	defer func() { expect(t, f.Close(), nil) }()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	var b Bundle
	expect(t, d.Decode(&b), nil)
	return b
}

// TestReport 同一日核对五个主体，成本分摊与核算结果按独立来源计。
func TestReport(t *testing.T) {
	data := sample(t)
	out, err := Evaluate(month(), data)
	expect(t, err, nil)
	if out.Pending || out.People != 1 || out.Employments != 1 || out.Segments != 1 || out.Costs != 2 || out.Postings != 1 || len(out.Parties) != 5 {
		t.Fatalf("来源未完整核准 %+v", out)
	}
	// 只获另一店权限时，不能从计数或待核信息猜测其他店。
	s := month()
	s.OrgIDs = []uint32{12}
	out, err = Evaluate(s, data)
	expect(t, err, nil)
	if !out.Pending || len(out.Parties) != 0 || out.People+out.Costs+out.Postings != 0 {
		t.Fatal("未过滤无权事实")
	}
}

// TestReportDependency 禁止缺关键引用、责任冲突、雇主更改、工资组与金额币种不符的结果。
func TestReportDependency(t *testing.T) {
	data := sample(t)
	for _, change := range []func(*Bundle){
		func(b *Bundle) { b.Rules = append(b.Rules, b.Rules[0]) },
		func(b *Bundle) { b.Rules = b.Rules[1:] },
		func(b *Bundle) { b.References = b.References[1:] },
		func(b *Bundle) { b.Assignments[0].Employer = "unapproved" },
		func(b *Bundle) { b.Postings[0].Currency = "USD" },
		func(b *Bundle) { b.Costs = nil },
	} {
		// 每个场景使用相同原始核准来源。
		b := cloneBundle(data)
		change(&b)
		out, err := Evaluate(month(), b)
		if err == nil || out.Postings != 0 || len(out.Parties) > 0 {
			t.Fatal("异常输入仍产生了可采用的结果")
		}
	}
}

// cloneBundle 避免复用切片造成相邻断言相互影响。
func cloneBundle(b Bundle) Bundle {
	b.Assignments = append([]Assignment(nil), b.Assignments...)
	b.Postings = append([]Posting(nil), b.Postings...)
	return b
}

// TestPendingParties 尚无任职样本时，只回读可确定的核准主体，不虚构人数。
func TestPendingParties(t *testing.T) {
	b := Bundle{Rules: []Rule{rule("PAYOR", "approved")}}
	r, err := Evaluate(month(), b)
	expect(t, err, nil)
	if !r.Pending || len(r.Parties) != 1 || r.Parties[0].Party != "approved" {
		t.Fatal("缺任职样本仍应按权查看已有独立职责")
	}
	b.Rules = append(b.Rules, rule("PAYOR", "conflict"))
	_, err = Evaluate(month(), b)
	expect(t, err, ErrConflict)
}
