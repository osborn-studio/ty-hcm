// P104 待补交仍在入职办理中，名单新增、补录及补缺都要与该登记互斥。
package perstore

import (
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// supplementGroup60 分别准备跨账启用、单行补录与在册补缺。
func supplementGroup60(mode string) OpeningGroup {
	g := openingUnit()
	if mode == "补录" {
		g.Rows = g.Rows[:1]
		g.Current.Count, g.Frozen.Count = 1, 1
	}
	if mode == "补缺" {
		openingExisting(&g)
	}
	return g
}

// TestPER0060Supplement 从真实单据阶段映射后分别交换发单与送核先后，不能借他司绕开。
func TestPER0060Supplement(t *testing.T) {
	for _, mode := range []string{"启用", "补录", "补缺"} {
		g := supplementGroup60(mode)
		guard, err := g.Reserve()
		if err != nil {
			t.Fatal(mode, err)
		}
		entry := concurrentEntry(matterStage(&ent.HcmPerDocket{Kind: "ENTRY", Stage: "SUPPLEMENT"}))
		if _, err = per.CheckMatters(entry, guard); !errors.Is(err, orgfacts.ErrConflict) {
			t.Fatal("送核后漏拦入职", mode, err)
		}
		// 入职先办，原名单不得继续送核，也不能采用已核准的同人组。
		g.Matters = []per.Matter{entry}
		if _, err = g.Reserve(); err == nil {
			t.Fatal("未阻止名单送核", mode)
		}
		d := g.Decide("ACCEPTED", "PASS")
		if d.Action != "RETURN" || len(d.Plan.Create)+len(d.Plan.Pay) != 0 {
			t.Fatal("未整组退回", mode, d.Action)
		}
	}
}
