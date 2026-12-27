// 0044 只验证锁内候选，测试不落审批、授权或占用。
package directory

import (
	"reflect"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// probationChange 合同计划试用在 10 日结束，确认日早晚不替换批准日 15 日。
func probationChange() (MoveGuard, *ent.HcmPerTerm) {
	g := confirmedMove()
	g.Ref.Kind = "PROBATION"
	plan := payrollTime("2028-02-11")
	return g, &ent.HcmPerTerm{ID: 19, TenantID: g.Ref.Tenant, RevisionID: 23, EmploymentID: g.Ref.Job, Axis: "STATUS", ValueKey: "PROBATION",
		ValidFrom: payrollTime("2027-12-10"), PlannedUntil: &plan}
}

// TestPER0044Regularize 过期并迟确认仅按批准日切目标雇佣的状态，不碰另一份工作。
func TestPER0044Regularize(t *testing.T) {
	g, old := probationChange()
	other := *old
	other.EmploymentID++
	other.ValueKey = "REGULAR"
	var impact MoveImpact
	g.Check = func(v MoveImpact) error { impact = v; return nil }
	// 闰日确认，仍从 15 日开始正式。
	g.Today = "2028-02-29"
	got, e := g.Regularize([]*ent.HcmPerTerm{&other, old})
	if e != nil || got.PreviousID != old.ID || got.Before.From != "2027-12-10" || got.Before.Until != g.Ref.Day || got.After.From != g.Ref.Day || got.After.Until != "" || got.Value != "REGULAR" {
		t.Fatal("迟确认日期或状态错误", e)
	}
	if impact.MoveRef != g.Ref || impact.CutsParent || impact.NewAmount || old.ValidUntil != nil || old.ValueKey != "PROBATION" {
		t.Fatal("转正改变其他轴或原件")
	}
}

// TestPER0044NoTimer 到期不能自动转正，早办、缺批准、失权或后续预约均保留试用。
func TestPER0044NoTimer(t *testing.T) {
	for _, change := range []func(*MoveGuard){
		func(g *MoveGuard) { g.Confirmed = false }, func(g *MoveGuard) { g.Approved = false }, func(g *MoveGuard) { g.Today = "2028-02-14" },
		func(g *MoveGuard) { g.Today = "" }, func(g *MoveGuard) { g.Ref.Day = "2028-02-30" }, func(g *MoveGuard) { g.Authorized = false },
		func(g *MoveGuard) { g.Check = func(MoveImpact) error { return roles.ErrConflict } }, func(g *MoveGuard) { g.Ref.Kind = "MOVE" },
	} {
		g, row := probationChange()
		change(&g)
		original := orgDigest(row)
		if got, e := g.Regularize([]*ent.HcmPerTerm{row}); e == nil || !reflect.DeepEqual(got, StatusChange{}) || orgDigest(row) != original {
			t.Error("未经完整确认改变了状态")
		}
	}
}

// TestPER0044Prior 拒绝不在试用、重复确认和已经预约的未来状态。
func TestPER0044Prior(t *testing.T) {
	g, row := probationChange()
	regular := *row
	regular.ValueKey = "REGULAR"
	later := regular
	later.ID, later.ValidFrom = 29, payrollTime("2028-03-01")
	for _, rows := range [][]*ent.HcmPerTerm{nil, {nil}, {&regular}, {row, row}, {row, &later}} {
		if got, e := g.Regularize(rows); e == nil || !reflect.DeepEqual(got, StatusChange{}) {
			t.Error("接续了错误的原状态")
		}
	}
}
