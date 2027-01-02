// 在职名单采用的员工办离职：名单原单的步骤停在核对，已采用的不算在办，待核对的仍要先等结果。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// TestPER0052OpeningExit 在职名单采用后，这位员工的离职可以送审和批准。
func TestPER0052OpeningExit(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	x.manager0037(t)
	seg := x.db.Client.HcmPerSegment.GetX(x.ctx, x.primary)
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, seg.EmploymentID))
	// 采用名单不改原单步骤，是否办结只看核对结果。
	require.Equal(t, "REVIEW", x.db.Client.HcmPerDocket.Query().Where(d.Kind("REVIEW")).OnlyX(x.ctx).Stage)
	a.issue52(t)
	require.Equal(t, "APPROVED", a.ready["state"])
}

// TestPER0052OpeningPendingExit 同一员工还有名单在等核对时，离职不能送审。名单退回以后可以。
func TestPER0052OpeningPendingExit(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	draft := a.draft52(t)
	sent := submitIssuedSupplement60(t, a.formal0037, a.job.ID)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	check := openingCheck60(sent)
	check["decision"], check["returnReason"] = "RETURN", "名单资料待核实"
	require.Equal(t, "RETURNED", a.checker.call(t, openingPath60+"review", check, 200)["state"])
	approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
}
