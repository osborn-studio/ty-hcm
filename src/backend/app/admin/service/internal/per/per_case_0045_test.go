// 新增兼岗与支援明确区分类别，不能按是否填写结束日期推断。
package per

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0045Open 无止日兼岗按实际工作止日或开放末段核对依据。
func TestPER0045Open(t *testing.T) {
	p := coverageProposal()
	s := p.Segments[0]
	s.Assignment.Kind = "PART_TIME"
	if err := p.CheckAdditional(s); err != nil {
		t.Fatal("开放兼岗", err)
	}
	// 岗位依据提前结束时，只能覆盖有真实工作上界的期间。
	s.References[0].Period.Until = "2028-03-01"
	if err := p.CheckAdditional(s); err == nil {
		t.Fatal("开放尾段缺依据")
	}
	p.Terms[0].Period.Until = "2028-03-01"
	if err := p.CheckAdditional(s); err != nil {
		t.Fatal("未按工作止日裁剪", err)
	}
	if s.Assignment.Period.Until != "" || s.Assignment.Kind != "PART_TIME" {
		t.Fatal("改写原兼岗")
	}
}

// TestPER0045Kinds 必填支援起止，显式超出雇佣期的兼岗不得偷偷截断。
func TestPER0045Kinds(t *testing.T) {
	p := coverageProposal()
	s := p.Segments[0]
	s.Assignment.Kind = "SECONDMENT"
	if err := p.CheckAdditional(s); err == nil {
		t.Fatal("无止日支援")
	}
	s.Assignment.Kind = "PART_TIME"
	p.Terms[0].Period.Until = "2028-03-01"
	s.Assignment.Period = orgfacts.Period{From: "2028-02-15", Until: "2028-03-02"}
	if err := p.CheckAdditional(s); err == nil {
		t.Fatal("越过工作止日")
	}
	// 其他工作的依据不能证明本段。
	p.Terms[0].Employment = "other"
	s.Assignment.Period.Until = ""
	if err := p.CheckAdditional(s); err == nil {
		t.Fatal("以他人工作补止日")
	}
}

// additionalSupport 兼职派出三天，接收账不同但原份额不变。
func additionalSupport() (orgfacts.Assignment, orgfacts.Assignment) {
	parent := coverageAssignment()
	parent.Kind, parent.FTE = "PART_TIME", "0.2500"
	child := parent
	child.Kind, child.Segment, child.OrgID, child.BookID = "SECONDMENT", "loan", 4, 9
	child.Worksite, child.Position, child.FTE = "other", "temporary", "0.25"
	child.Period = orgfacts.Period{From: "2028-02-27", Until: "2028-03-01"}
	return parent, child
}

// TestPER0045Support 跨闰日支援仍沿用父段份额，到期后自然显示原店。
func TestPER0045Support(t *testing.T) {
	parent, child := additionalSupport()
	for day, want := range map[string]orgfacts.Assignment{
		"2028-02-26": parent, "2028-02-27": child, "2028-02-29": child, "2028-03-01": parent,
	} {
		got, err := SecondmentAt(parent, child, day)
		if err != nil || got != want {
			t.Fatal("工作店或原份额错误", day, got, err)
		}
	}
	// 接收店不分配新编制，不能释放派出单位。
	support := SeatNeed{Job: parent.Segment, Kind: child.Kind, Quota: child.Quota, FTE: child.FTE, Period: child.Period}
	delta, err := PlanSeats([]SeatNeed{support}, nil, []SeatPart{occupiedRelation(support)})
	if err != nil || len(delta.Release)+len(delta.Add)+len(delta.Keep) != 0 {
		t.Fatal("支援重复计算", delta, err)
	}
}

// TestPER0045Terms 共用工资组、发薪方、币种、原份额与精确数量缺一不可。
func TestPER0045Terms(t *testing.T) {
	for _, mutate := range []func(*orgfacts.Assignment){
		func(a *orgfacts.Assignment) { a.PayGroup = "other" }, func(a *orgfacts.Assignment) { a.Payor = "other" },
		func(a *orgfacts.Assignment) { a.Currency = "USD" }, func(a *orgfacts.Assignment) { a.Share = "other" },
		func(a *orgfacts.Assignment) { a.FTE = "0.25000001" }, func(a *orgfacts.Assignment) { a.Employment = "other" },
		func(a *orgfacts.Assignment) { a.Period.Until = "" }, func(a *orgfacts.Assignment) { a.Period.From = "2028-01-31" },
		func(a *orgfacts.Assignment) { a.Kind = "PART_TIME" }, func(a *orgfacts.Assignment) { a.Position = "" },
	} {
		parent, child := additionalSupport()
		mutate(&child)
		// 每次只变一项，采用前核实整体。
		if _, err := SecondmentAt(parent, child, "2028-02-29"); err == nil {
			t.Fatal("支援错用原额", child)
		}
	}
}

// TestPER0045Parent 父段只覆盖部分日期即拒绝，不能在父段期外恢复原店。
func TestPER0045Parent(t *testing.T) {
	parent, child := additionalSupport()
	parent.Period.Until = "2028-02-29"
	if _, err := SecondmentAt(parent, child, "2028-02-28"); err == nil {
		t.Fatal("支援跨出父段")
	}
	parent.Period.Until = child.Period.Until
	if _, err := SecondmentAt(parent, child, child.Period.Until); err == nil {
		t.Fatal("已结束原岗仍显示")
	}
	parent.Period.Until = ""
	// 支援本身不构成新的派出来源。
	parent.Kind = "SECONDMENT"
	if _, err := SecondmentAt(parent, child, "2028-02-28"); err == nil {
		t.Fatal("支援再次派出")
	}
}
