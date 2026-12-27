// 办理前的失权只能影响这次更正，原确认、已核资料和交接结果不随之变动。
package perstore

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
)

// close0053 在原身份已经永久失权后，另由有权独立者核清更正未执行。
func close0053() (exitCorrection, exitRestoreView, flow.ExitAmendmentReview) {
	q, v := restore0053("2026-12-31")
	v.approver.state = "PERMANENT_LOSS"
	e := &v.execution
	e.State, e.IssueCode, e.EvidenceRef = "BLOCKED", "PER_IDENTITY_LOST", "失权依据"
	p := flow.ExitAmendmentReview{EmployeeKey: q.original.source.employee, Verified: true, Unapplied: true,
		Approval: flow.Revision{State: "APPROVED", Submitter: q.submitter.actor, Frozen: q.rule}, Obstacle: e.IssueCode,
		Excluded: []string{"甲", "乙", "丙", "旧经办"}}
	// 冻结当前受阻版本供独立处置人签署。
	p.Current.Actor, p.Current.Business, p.Current.RootBusiness = party0054(8, "处置人").actor, "AMEND", "EXIT"
	p.Current.State, p.Current.InputDigest, p.Current.BasisDigest = e.State, e.Identity.InputDigest, e.Identity.InputDigest
	p.Current.RevisionID, p.Current.ExecutionID = q.change.revisionID, q.change.executionID
	p.Current.Generation, p.Current.BlockID = 1, 21
	p.Signed = p.Current
	p.Request = flow.Command{Action: "TERMINATE", CommandID: 13, Reason: "批准人永久失权", EvidenceRef: "证实未办",
		Authorized: true, Permanent: true, ExpectedVersion: e.Version, At: v.at}
	return q, v, p
}

// TestPER0053ReleaseChangeOnly 永久失权须由独立人员另核，退额仅指向本次更正的增量预留。
func TestPER0053ReleaseChangeOnly(t *testing.T) {
	q, v, p := close0053()
	before := v.current
	end, err := q.terminate(v, p)
	if err != nil || end.execution.State != "TERMINATED" || end.execution.Identity != q.change.effect || end.releaseRevision != q.change.revisionID || before != v.current {
		t.Fatalf("错误终止或退额 %+v %v", end, err)
	}
	// 终止完成后再次点击不能取得第二份退额建议。
	v.execution = end.execution
	rejectTermination0053(t, q, v, p)
}

// rejectTermination0053 拒绝不能夹带清除、恢复或退额。
func rejectTermination0053(t *testing.T, q exitCorrection, v exitRestoreView, p flow.ExitAmendmentReview) {
	t.Helper()
	if end, err := q.terminate(v, p); err == nil || end != (exitCorrectionClosure{}) {
		t.Fatalf("不应终止更正 %+v %v", end, err)
	}
}

// TestPER0053CloseRequiresProof 不能拿他单凭据、换办理人、从待查状态或借临时失权直接终止。
func TestPER0053CloseRequiresProof(t *testing.T) {
	for name, edit := range map[string]func(*exitRestoreView, *flow.ExitAmendmentReview){
		"临时失权":  func(v *exitRestoreView, _ *flow.ExitAmendmentReview) { v.approver.state = "TEMPORARY_LOSS" },
		"已恢复":   func(v *exitRestoreView, _ *flow.ExitAmendmentReview) { v.approver.state = "ACTIVE" },
		"未确认结果": func(v *exitRestoreView, _ *flow.ExitAmendmentReview) { v.execution.State = "CHECKING" },
		"他单证据":  func(_ *exitRestoreView, p *flow.ExitAmendmentReview) { p.Current.ExecutionID++; p.Signed = p.Current },
		// 自然人回避与指令业务类型均按核准依据判断。
		"原审批人别名": func(v *exitRestoreView, _ *flow.ExitAmendmentReview) { v.aliases["处置人"] = "丙" },
		"换成调薪": func(_ *exitRestoreView, p *flow.ExitAmendmentReview) {
			p.Current.RootBusiness = "MOVE"
			p.Signed = p.Current
		},
		"未核清": func(_ *exitRestoreView, p *flow.ExitAmendmentReview) { p.Unapplied = false },
	} {
		t.Run(name, func(t *testing.T) {
			q, v, p := close0053()
			edit(&v, &p)
			rejectTermination0053(t, q, v, p)
		})
	}
}

// TestPER0053InvalidBasis 原批准后换卡且证实不能沿用，须按失效依据处置，不能套用他人失权凭据。
func TestPER0053InvalidBasis(t *testing.T) {
	q, v, p := close0053()
	v.approver.state = "ACTIVE"
	v.basis.card = "乙再次换卡"
	rejectTermination0053(t, q, v, p)
	// 先核准该类永久障碍并使旧批准无法沿用。
	v.execution.IssueCode, p.Obstacle = "PER_BASIS_INVALID", "PER_BASIS_INVALID"
	p.Request.Reason = "现卡依据不能沿用"
	if end, err := q.terminate(v, p); err != nil || end.releaseRevision != q.change.revisionID {
		t.Fatalf("永久依据失效未限于更正 %+v %v", end, err)
	}
	v.basis = q.basis
	rejectTermination0053(t, q, v, p)
}
