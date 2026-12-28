// 消息经核实确有到店时，原单必须先补记真实日期与交接。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	arow "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// verifiedMessage43 消息所指昨天，本人实际日须由有权者另行补报。
func verifiedMessage43(t *testing.T) (*formal0037, *registeredExecution, object) {
	t.Helper()
	x, a := approved0043(t)
	day := a.before.BusinessDate.AddDate(0, 0, -1).Format(time.DateOnly)
	msg := a.arrival42(t, "message", a.messageBody42(day, "门店通知"), 200)
	a.verify42(t, verify42Case{msg["arrivalId"].(string), "VERIFY", "核实本人来过，具体日期须补报", 200})
	a.reader.call(t, approvalPath+"preview", cancel0017(a.ready, "NO_SHOW"), 409)
	q := endRequest(a.blockArrivalMessage43(t))
	q["reason"] = "原经办绑定永久结束，核实本人来过"
	return x, a, q
}

// TestPER0043VerifiedMessageHTTP 不能从核实属实的消息推导缺勤或实到日。
func TestPER0043VerifiedMessageHTTP(t *testing.T) {
	x, a, q := verifiedMessage43(t)
	a.checker.call(t, approvalPath+"preview", q, 409)
	d := x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID)
	a.officer.call(t, reissuePath43, reissueRequest43(d), 409)
	db := x.db.Client
	require.Zero(t, db.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(a.before.ID)).CountX(x.ctx))
	require.Zero(t, db.HcmPerArrival.Query().Where(arow.CaseID(d.CaseID), arow.Or(arow.Kind("NO_SHOW"), arow.ActualDayNotNil())).CountX(x.ctx))
}

// TestPER0043SupplementReportHTTP 受阻后补报到只认实际日期，关单沿用当天交接。
func TestPER0043SupplementReportHTTP(t *testing.T) {
	x, a, q := verifiedMessage43(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	report := a.officerArrival42(t, "report", a.reportBody42(day, "补报今日到店"))
	row := a.arrivalRow42(t, report)
	require.NotNil(t, row.ActualDay)
	require.Equal(t, day, row.ActualDay.Format(time.DateOnly))
	x.checkBlockedOwner43(t, a)
	x.closed0043(t, a, q)
	stop := x.stopProof0043(t, a)
	require.Equal(t, "REPORT", stop["state"])
	require.EqualValues(t, row.ID, stop["report"])
	require.EqualValues(t, x.attendance0043(t, a, row), stop["handoff"])
}

// checkBlockedOwner43 受阻补报保留原经办已结束的绑定，不能改挂当前报到人。
func (x *formal0037) checkBlockedOwner43(t *testing.T, a *registeredExecution) {
	t.Helper()
	db := x.db.Client
	ev := db.HcmPerEvidence.Query().Where(hcmperevidence.ProofKind("REGISTER"), hcmperevidence.RevisionID(a.docket.RevisionID)).OnlyX(x.ctx)
	b := db.HcmPersonBinding.GetX(x.ctx, a.before.OwnerBindingID)
	require.NotNil(t, b.EndedAt)
	var basis struct {
		Owner data.FollowupOwner // 冻结的原责任人
	}
	require.NoError(t, json.Unmarshal(ev.Basis, &basis))
	require.Equal(t, data.FollowupOwner{Member: a.docket.OwnerMember, Binding: b.ID, Key: b.PersonKey}, basis.Owner)
	require.NotEqual(t, b.ID, ev.BindingID)
}
