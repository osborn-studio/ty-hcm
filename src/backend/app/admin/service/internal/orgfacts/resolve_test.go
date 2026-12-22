// 按同一账套的核准日期与职责校验独立单元测试，无数据库或系统时钟依赖。
package orgfacts

import (
	"errors"
	"testing"
)

// month 仅企业 1 的两个已授权门店。
func month() Scope {
	return Scope{TenantID: 1, BookID: 9, OrgIDs: []uint32{11, 12}, Period: Period{From: "2028-02-01", Until: "2028-03-01"}}
}

// rule 构造一条独立审批的主体职责。
func rule(duty, party string) Rule {
	return Rule{TenantID: 1, OrgID: 11, Duty: duty, Party: party, Priority: 2, Period: month().Period, Revision: 1, Evidence: "approval"}
}

// expect 错误只暴露处理类型，不透露越权对象。
func expect(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("实际 %v，期望 %v", err, want)
	}
}

// TestPayorSplit 同店按雇佣、工资组和工作地匹配，较小正数优先，跨月中变更分别核对。
func TestPayorSplit(t *testing.T) {
	q := Request{OrgID: 11, Duties: []string{"PAYOR"}, Match: Match{Employment: "e1", PayGroup: "pay", Worksite: "west"}}
	base, special := rule("PAYOR", "a"), rule("PAYOR", "b")
	special.Priority, special.Match, special.Period.From = 1, q.Match, "2028-02-16"
	other := special
	other.Match.PayGroup = "foreign"
	got, err := Resolve(month(), q, []Rule{special, other, base})
	expect(t, err, nil)
	if len(got) != 2 || got[0].Period.Until != special.Period.From || got[0].Rules[0].Party != "a" ||
		got[1].Period.From != special.Period.From || got[1].Rules[0].Party != "b" {
		t.Fatal("未在责任变更日切分")
	}
	// 并列、缺失或未获批都不能留下一部分已经采用的结果。
	rows, err := Resolve(month(), q, []Rule{special, special, base})
	expect(t, err, ErrConflict)
	if rows != nil {
		t.Fatal("并列的最高优先级产生了部分结果")
	}
	_, err = Resolve(month(), q, []Rule{special})
	expect(t, err, ErrMissing)
}

// TestResolveBounds 不能按登录企业补值或接受不存在的业务日。
func TestResolveBounds(t *testing.T) {
	q := Request{OrgID: 11, Duties: []string{"EMPLOYER"}}
	r := rule("EMPLOYER", "legal")
	r.TenantID++
	_, err := Resolve(month(), q, []Rule{r})
	expect(t, err, ErrMissing)
	r.TenantID = 1
	r.Evidence = ""
	_, err = Resolve(month(), q, []Rule{r})
	expect(t, err, ErrMissing)
	// 不以相邻日期纠正不存在的自然日。
	r.Evidence, r.Period.From = "proof", "2028-02-30"
	_, err = Resolve(month(), q, []Rule{r})
	expect(t, err, ErrInvalid)
	q.OrgID = 99
	_, err = Resolve(month(), q, nil)
	expect(t, err, ErrForbidden)
}
