// 只回避参与当次核实的人。改期后须重核实际截止。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0054ReviewEpoch 原经办失权后，甲核旧日，乙在同代或新代重核，甲申请。
func TestPER0054ReviewEpoch(t *testing.T) {
	for _, stage := range []string{"same", "changed"} {
		t.Run(stage, func(t *testing.T) {
			a := futureReplacement0054(t)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			other := independentOfficer0054(t, a)
			agent := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey("m4")).OnlyX(ctx)
			perDirect(t, a.fixture, agent.UserID, "verify_exit_replacement")
			perDirect(t, a.fixture, a.account, "exit_replace")
			perDirect(t, a.fixture, a.account, "exit")
			want := 403
			// 只有改期生效才解除旧核实的回避。
			if stage == "changed" {
				a.approve52(t, approvalConfirm(t, a.officer, a.change52("RESCHEDULE_EXIT")))
				extendExitScope0054(t, a)
				want = 200
			}
			approvalConfirm(t, other, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
			a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), want)
		})
	}
}
