// 关联申请的补核提示要跟着实际情况走：需要补核时才出现，补完就消失。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// recheckNotice 一张办理中的取消离职申请，用来看经办列表上的提示。
type recheckNotice struct {
	*formalExit52        // 原离职单
	sent          object // 取消离职的申请
}

// newRecheckNotice 离职获批后，由经办提交取消申请。
func newRecheckNotice(t *testing.T) *recheckNotice {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: pageExitCatalog1})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.issue52(t)
	q := entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "人员继续任职"
	return &recheckNotice{formalExit52: a, sent: approvalConfirm(t, a.reader, q)}
}

// expect 核对提示里有没有“请补核”。补核按钮和这句话一起出现，一起消失。
func (n *recheckNotice) expect(t *testing.T, want bool) {
	t.Helper()
	row := pageList1(t, n.reader, "exits", object{})
	linked := row["linked"].([]any)[0].(object)
	require.Equal(t, n.sent["caseId"], linked["caseId"])
	require.Contains(t, row["situation"], "暂不能确认离职")
	if want {
		require.Contains(t, row["situation"], "请补核")
		require.Contains(t, linked["actions"], "RECHECK_EXIT")
		return
	}
	require.NotContains(t, row["situation"], "补核")
	require.NotContains(t, linked["actions"], "RECHECK_EXIT")
}

// recheck 经办补一次核。
func (n *recheckNotice) recheck(t *testing.T) {
	t.Helper()
	approvalConfirm(t, n.reader, approvalAction(n.sent, "RECHECK_EXIT"))
}

// passLastDay 走到原离职日的第二天，并完成当天的停权。
func (n *recheckNotice) passLastDay(t *testing.T) {
	t.Helper()
	_, task := n.exitTask(t, n.job.ID)
	n.choose0037(t, n.last.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, n.runCut(t, task))
}

// TestPER58RecheckNotice P93 送审当天不提示，跨日后提示，补核后消失，再过一天又提示。
func TestPER58RecheckNotice(t *testing.T) {
	n := newRecheckNotice(t)
	// 送审时已经核过当天的依据。原离职日还没过，改资料也不用补核。
	n.expect(t, false)
	n.db.Client.HcmPerProfile.Update().AddVersion(1).ExecX(n.ctx)
	n.expect(t, false)
	pendingAction(t, n.checker, approvalAction(n.sent, "APPROVE"))
	n.passLastDay(t)
	n.expect(t, true)
	n.recheck(t)
	n.expect(t, false)
	// 补核只管当天。
	n.choose0037(t, n.last.AddDate(0, 0, 2).Format(time.DateOnly))
	n.expect(t, true)
	n.recheck(t)
	n.expect(t, false)
	approvalConfirm(t, n.checker, approvalAction(n.sent, "APPROVE"))
}

// TestPER58RecheckChanged P93 补核后资料或任职又改过，提示要重新出现，审批也确实被拦住。
func TestPER58RecheckChanged(t *testing.T) {
	n := newRecheckNotice(t)
	n.passLastDay(t)
	n.recheck(t)
	n.expect(t, false)
	changes := []func(){
		func() { n.db.Client.HcmPerProfile.Update().AddVersion(1).ExecX(n.ctx) },
		func() { n.db.Client.HcmPerSegment.Update().AddVersion(1).ExecX(n.ctx) },
		func() { n.db.Client.HcmPerEmployment.Update().AddVersion(1).ExecX(n.ctx) },
	}
	// 三类依据各改一次，都要重新补核才能批准。
	for _, change := range changes {
		change()
		n.expect(t, true)
		n.checker.call(t, approvalPath+"preview", approvalAction(n.sent, "APPROVE"), 409)
		n.recheck(t)
		n.expect(t, false)
	}
	approvalConfirm(t, n.checker, approvalAction(n.sent, "APPROVE"))
}
