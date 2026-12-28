// 重开保留已核清的事实和已结束的改期，不得把这些历史误判为在途。
package server_test

import (
	"github.com/stretchr/testify/require"
	arow "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"testing"
)

// TestPER0043ReissueDismissedHTTP 未决异议拒绝未到，核实不成立后可按唯一未到决定重开。
func TestPER0043ReissueDismissedHTTP(t *testing.T) {
	x, a := approved0043(t)
	other := a.approvalAgent(t, "entry", "verify")
	issue := a.arrival42(t, "objection", a.objectionBody42(t, "OBJECTION", "本人提出证件号码不符"), 200)
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "核对本人和门店确未到岗"
	a.reader.call(t, approvalPath+"preview", q, 409)
	a.verify42(t, verify42Case{issue["arrivalId"].(string), "INVALID", "已核实原批准资料准确", 200})
	require.Equal(t, "TERMINATED", approvalConfirm(t, a.reader, q)["execution"])
	// 重开按旧单结束版，保留异议及其结论原件。
	old := x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID)
	x.reissue43(t, other, old)
	kinds, err := x.db.Client.HcmPerArrival.Query().Where(arow.CaseID(old.CaseID)).Select(arow.FieldKind).Strings(x.ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"OBJECTION", "INVALID", "NO_SHOW"}, kinds)
}

// TestPER0043ReissueEndedDatesHTTP 两种未批准结束的改期都不应挡住整单独立终止后的重开。
func TestPER0043ReissueEndedDatesHTTP(t *testing.T) {
	for _, action := range []string{"WITHDRAW", "RETURN"} {
		t.Run(action, func(t *testing.T) { reopenEndedDates43(t, action) })
	}
}

// reopenEndedDates43 在审改期先由原经办撤回或审批人退回，再因原经办永久失权独立关单。
func reopenEndedDates43(t *testing.T, action string) {
	t.Helper()
	f := beginDate41(t, 1)
	out := f.reader.call(t, datePath41+"submit", f.input(0, "change-before-end"), 200)
	q := approvalAction(dateDeskItem41(t, f.x, out), action)
	actor := f.reader
	if action == "RETURN" {
		actor = f.checker
		q["reason"] = "请复核入职日期"
	}
	approvalConfirm(t, actor, q)
	// 独立处置与另人按结束版重开，两次点击只建立一份新单。
	f.officer = f.approvalAgent(t, "execute", "entry", "verify")
	stop := endRequest(f.blockArrivalMessage43(t))
	stop["reason"] = "已核实原绑定永久结束且本人未到"
	f.x.closed0043(t, f.registeredExecution, stop)
	old := f.x.db.Client.HcmPerDocket.GetX(f.x.ctx, f.docket.ID)
	req := reissueRequest43(old)
	got := f.officer.call(t, reissuePath43, req, 200)
	require.Equal(t, got, f.officer.call(t, reissuePath43, req, 200))
	f.x.verifyReissue43(t, old, got)
}
