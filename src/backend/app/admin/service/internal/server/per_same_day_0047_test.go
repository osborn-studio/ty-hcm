// 同组同日办结顺序不得改变两项已获批的调整结果，换岗后仍复核新店资格。
package server_test

import (
	"testing"

	j "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// secondStore47 同公司的接收岗具备独立核准的岗位、名额和工资用途。
func (a *transferEnv) secondStore47(t *testing.T) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	id := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	a.transferGrant(t, a.userID, "pay_change", "b")
	grant := a.transferGrant(t, a.account, "pay_approve", "b")
	a.transferGrant(t, id, "term_execute", "b")
	a.otherPosition44(t)
	return grant
}

// finishBoth47 两种顺序都实际确认、复投并检查工作及金额，交接不能重复。
func (s *salary47) finishBoth47(t *testing.T, move, pay object, moveFirst bool) {
	t.Helper()
	if !moveFirst {
		move, pay = pay, move
	}
	s.confirmBoth47(t, move)
	if moveFirst {
		s.recheckStore47(t, pay)
	}
	s.confirmBoth47(t, pay)
	// 两套回执都成功后直接检查历史区间，不能只看当前展示。
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	prior := db.HcmPerSegment.Query().Where(j.ValidUntil(s.day)).OnlyX(ctx)
	next := db.HcmPerSegment.Query().Where(j.ValidUntilIsNil()).OnlyX(ctx)
	if prior.OrgID != 4001 || next.OrgID != 4002 || prior.EmploymentID != next.EmploymentID || prior.PayGroup != next.PayGroup || !next.ValidFrom.Equal(s.day) || db.HcmPerHandoff.Query().CountX(ctx) != 1 {
		t.Fatal("同日调店与调薪未独立生效或重复交接")
	}
	s.readAt47(t, -1, amount47{"MONTH", "CNY", "11832.26"})
	s.readAt47(t, 0, amount47{"MONTH", "CNY", "12947.58"})
}

// recheckStore47 新店撤回终审人权限后，原店的批准与已取得的执行预览不能代替它。
func (s *salary47) recheckStore47(t *testing.T, pay object) {
	t.Helper()
	q := pendingAction(t, s.officer, entryAction(pay, "DISPATCH"))
	revoke := directRequest(t, s.fixture, s.account, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = s.grant["id"], s.grant["version"]
	directCommit(t, s.fixture, revoke)
	s.officer.call(t, approvalPath+"change", q, 409)
	s.readAt47(t, 0, amount47{"MONTH", "CNY", "11832.26"})
	a := &transferEnv{termEnv: s.termEnv}
	a.transferGrant(t, s.account, "pay_approve", "b")
}

// confirmBoth47 只凭同一审批结果及其实际执行人办理。
func (s *salary47) confirmBoth47(t *testing.T, row object) {
	t.Helper()
	q := entryAction(row, "DISPATCH")
	if approvalConfirm(t, s.officer, q)["execution"] != "APPLIED" || s.officer.call(t, approvalPath+"change", q, 200)["execution"] != "APPLIED" {
		t.Fatal("同日确认未实际生效")
	}
}
