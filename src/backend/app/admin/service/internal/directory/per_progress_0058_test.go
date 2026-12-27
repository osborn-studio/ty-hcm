// 退回改错后已创建新的尝试，接着办要带回它，不能退回到旧行重新发单。
package directory

import (
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
	"testing"
)

// TestPER0058PriorProgress 原报失败后重报，只校验受理进度变化，改错原件不变。
func TestPER0058PriorProgress(t *testing.T) {
	p, raw := preflightFixture(t)
	x := hireIndex()
	g := hirePlan(t, x).Groups[0]
	h := perselect.LineHistory{Group: g.Key, State: "RETURNED", Digest: g.Unit.Digest, Attempt: "旧尝试", Empty: true, Count: 1}
	x.History[g.Key] = perselect.PriorLine{ID: 7, Record: h}
	first := fromOriginal58(t, x, p, raw)
	if first.Groups[0].Unit.Lines[0].Prior != 7 || first.Groups[0].Unit.Prior != "旧尝试" {
		t.Fatal("前件遗失")
	}
	// 新尝试已经受理，不得把旧尝试误作当前回读凭据。
	h.State, h.Empty, h.Attempt = "ACCEPTED", false, "新尝试"
	x.History[g.Key] = perselect.PriorLine{ID: 8, Record: h}
	next := fromOriginal58(t, x, p, raw)
	got, err := next.Select(p.First, ImportSelection{Snapshot: first.Snapshot, Keys: []string{g.Key}}, allowImports)
	if err != nil || len(got) != 1 || got[0].Original != "新尝试" || got[0].State != "ACCEPTED" {
		t.Fatal("改错重报中断后无法回查", err)
	}
}

// fromOriginal58 同一首传和模板下只用新的已核前件。
func fromOriginal58(t *testing.T, x ImportIndex, p ImportPreflight, raw []byte) ImportPlan {
	t.Helper()
	plan, err := p.Plan(raw, p.First, func([]perfile.Row) (ImportIndex, error) { return x, nil })
	if err != nil {
		t.Fatal(err)
	}
	return plan
}
