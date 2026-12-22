// 统计先剪裁授权，再分别按人、雇佣、任职段和实际份额去重。
package orgfacts

import "testing"

// TestTransfer 同一人同一雇主月中调店，重复的汇总来源不能重复计入。
func TestTransfer(t *testing.T) {
	a, b := assignment(), assignment()
	a.Period.Until, b.Period.From = "2028-02-16", "2028-02-16"
	b.OrgID, b.Segment, b.Worksite = 12, "moved", "second"
	result, err := Summarize(month(), []Assignment{b, a, a})
	expect(t, err, nil)
	if result.People != 1 || result.Employments != 1 || result.Segments != 2 || len(result.Periods) != 2 {
		t.Fatal("月中调动统计错误")
	}
	if result.Periods[1].Period != b.Period || result.Periods[1].Value != "1" {
		t.Fatal("未按有效边界展示全职当量")
	}
	// 仅有原店历史范围，移出后的任职段不可回读。
	s := month()
	s.OrgIDs = []uint32{11}
	result, err = Summarize(s, []Assignment{a, b})
	expect(t, err, nil)
	if result.Segments != 1 || len(result.Periods) != 1 || result.Periods[0].Period != a.Period {
		t.Fatal("返回了无权调入店的统计")
	}
}

// TestAssignments 并行雇佣和复聘按雇佣编号计，兼岗按实际份额计，借调份额不重复。
func TestAssignments(t *testing.T) {
	a, b, c, d, e := assignment(), assignment(), assignment(), assignment(), assignment()
	a.FTE = "0.75"
	b.Kind, b.Share, b.Segment, b.FTE = "PART_TIME", "extra", "part", "0.25"
	c.Kind, c.OrgID, c.Worksite, c.Segment, c.FTE = "SECONDMENT", 12, "branch", "temp", "0.75"
	// 第二份雇佣在月中结束，该店复聘保留永久人员号。
	d.OrgID, d.Segment, d.Employment, d.Employer, d.PayGroup = 12, "parallel", "second", "other", "group2"
	d.Period.Until = "2028-02-16"
	e.OrgID, e.Segment, e.Employment, e.Period.From = 12, "rehire", "third", d.Period.Until
	r, err := Summarize(month(), []Assignment{e, d, c, b, a})
	expect(t, err, nil)
	if r.People != 1 || r.Employments != 3 || r.Segments != 5 || len(r.Periods) != 2 {
		t.Fatal("复聘或并行雇佣统计错误")
	}
	if r.Periods[0].Value != "2" || r.Periods[1].Value != "2" {
		t.Fatal("借调重复计入或兼职未计入")
	}
	d.Person = ""
	assertSingleStore(t, []Assignment{e, d, c, b, a})
}

// assertSingleStore 仅获一家权限时只统计本店原有雇佣，不能因无权数据失效而泄露信息。
func assertSingleStore(t *testing.T, rows []Assignment) {
	t.Helper()
	s := month()
	s.OrgIDs = []uint32{11}
	r, err := Summarize(s, rows)
	expect(t, err, nil)
	if r.People != 1 || r.Employments != 1 || r.Segments != 2 || r.Periods[0].Value != "1" {
		t.Fatal("授权裁剪不正确")
	}
}

// TestAssignmentProof 不能因缺少份额、来源错误或借调跨实际雇主而误报结果。
func TestAssignmentProof(t *testing.T) {
	a, b := assignment(), assignment()
	b.Segment, b.Kind, b.OrgID = "loan", "SECONDMENT", 12
	b.Employer = "other"
	_, err := Summarize(month(), []Assignment{a, b})
	expect(t, err, ErrConflict)
	b.Employer, b.FTE = a.Employer, "0.5"
	_, err = Summarize(month(), []Assignment{a, b})
	expect(t, err, ErrConflict)
	// 不允许缺失与数值零混淆。
	a.FTE = ""
	_, err = Summarize(month(), []Assignment{a})
	expect(t, err, ErrMissing)
	a.FTE = "0"
	got, err := Summarize(month(), []Assignment{a})
	expect(t, err, nil)
	if got.Periods[0].Value != "0" {
		t.Fatal("明示零份额不能丢失")
	}
}
