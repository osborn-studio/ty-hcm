// 一份原额在转店和跨店支援时按业务日去重，不能把组织小计相加。
package per_test

import (
	"errors"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// loanRows 十六日转乙店，二十至二十二日支援丙店。
func loanRows() (orgfacts.Scope, []orgfacts.Assignment) {
	s := orgfacts.Scope{TenantID: 1, BookID: 1, OrgIDs: []uint32{1, 2, 3}, Period: orgfacts.Period{From: "2028-01-01", Until: "2028-02-01"}}
	a := orgfacts.Assignment{TenantID: 1, BookID: 1, OrgID: 1, Person: "p", Employer: "co", Employment: "job", Segment: "a", Kind: "PRIMARY", Share: "one", FTE: "1.0", PayGroup: "group", Payor: "co", Currency: "CNY", Revision: 1, Evidence: "proof", Period: orgfacts.Period{From: s.Period.From, Until: "2028-01-16"}}
	b := a
	b.OrgID, b.Segment, b.Period = 2, "b", orgfacts.Period{From: a.Period.Until}
	c := b
	c.OrgID, c.Segment, c.Kind, c.Period = 3, "c", "SECONDMENT", orgfacts.Period{From: "2028-01-20", Until: "2028-01-23"}
	return s, []orgfacts.Assignment{a, b, c}
}

// TestPERSecondmentSummary 去重后各切片均保留一份原额。
func TestPERSecondmentSummary(t *testing.T) {
	s, rows := loanRows()
	got, err := per.SecondmentSummary(s, rows)
	if err != nil || got.People != 1 || got.Employments != 1 || got.Segments != 3 || len(got.Periods) != 4 {
		t.Fatal(got, err)
	}
	for _, part := range got.Periods {
		if part.Value != "1" {
			t.Fatal(part)
		}
	}
	// 接收店无权见到原职，错误的隐藏数据也不能改变可见结果。
	s.OrgIDs = []uint32{3}
	rows[1].FTE = "bad"
	got, err = per.SecondmentSummary(s, rows)
	if err != nil || got.Segments != 1 || got.People != 1 || len(got.Periods) != 1 || got.Periods[0].Value != "1" {
		t.Fatal(got, err)
	}
}

// TestPERSecondmentAdditional 独立份额可新增，明确零值计人，另一雇佣独立计量。
func TestPERSecondmentAdditional(t *testing.T) {
	s, rows := loanRows()
	add := rows[2]
	add.Kind, add.Share, add.Segment, add.FTE = "PART_TIME", "two", "d", "0.25"
	zero := add
	zero.Person, zero.Employment, zero.Segment, zero.Kind, zero.FTE = "other", "zero", "e", "PRIMARY", "0"
	parallel := zero
	parallel.Person, parallel.Employment, parallel.Segment, parallel.Employer, parallel.FTE = "p", "extra", "f", "co2", "0.1"
	// 同一天有三个雇佣，仍只计两个人。
	s.Period = add.Period
	got, err := per.SecondmentSummary(s, append(rows, add, zero, parallel))
	if err != nil || got.People != 2 || got.Employments != 3 || got.Segments != 5 || len(got.Periods) != 1 || got.Periods[0].Value != "1.35" {
		t.Fatal(got, err)
	}
}

// TestPERSecondmentCollision 重叠支援、原额兼职和核算矛盾均拒绝。
func TestPERSecondmentCollision(t *testing.T) {
	s, rows := loanRows()
	for _, kind := range []string{"SECONDMENT", "PART_TIME"} {
		dup := rows[2]
		dup.Kind, dup.Segment = kind, "x"
		if _, err := per.SecondmentSummary(s, append(rows, dup)); !errors.Is(err, orgfacts.ErrConflict) {
			t.Errorf("%s 重复份额 %v", kind, err)
		}
	}
	// 同日相接可采用，原值或支付责任变化会被识别。
	next := rows[2]
	next.Segment, next.Period = "d", orgfacts.Period{From: rows[2].Period.Until, Until: "2028-01-26"}
	if _, err := per.SecondmentSummary(s, append(rows, next)); err != nil {
		t.Fatal(err)
	}
	next.PayGroup = "conflict"
	if _, err := per.SecondmentSummary(s, append(rows, next)); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("工资组不一致", err)
	}
}
