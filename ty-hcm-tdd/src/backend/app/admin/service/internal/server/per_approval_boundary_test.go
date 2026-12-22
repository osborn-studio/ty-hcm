// 缺失依据、规则目标漂移及同人自审均不得继续受理。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERApprovalSelf 冻结前命中原经办人，无论管理员配置如何均不能受理。
func TestPERApprovalSelf(t *testing.T) {
	a := approvalSetup(t)
	saved := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m1"}), 200)
	a.reader.call(t, approvalPath+"preview", approvalAction(saved, "SUBMIT"), 409)
	a.unaccepted(t)
}

// unaccepted 核对送审前无受理号、待办、指令及持有记录。
func (a *approvalEnv) unaccepted(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rev := db.HcmRevision.Query().OnlyX(ctx)
	if rev.AcceptNo != nil || rev.ApprovalState != "DRAFT" || db.HcmTask.Query().CountX(ctx) != 0 || db.HcmPerSeat.Query().CountX(ctx) != 0 || db.HcmExecution.Query().CountX(ctx) != 0 {
		t.Fatal("受阻前置条件产生受理副作用")
	}
}

// TestPERApprovalEvidence 没有核准凭据的占用号不能进入受理。
func TestPERApprovalEvidence(t *testing.T) {
	a := approvalSetup(t)
	saved := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	q := pendingAction(t, a.reader, approvalAction(saved, "SUBMIT"))
	a.unaccepted(t)
	changed := a.reader.call(t, draftPath+"save", draftSave(saved, "occupancyKey", "unknown"), 200)
	a.reader.call(t, approvalPath+"change", q, 409)
	a.reader.call(t, approvalPath+"preview", approvalAction(changed, "SUBMIT"), 404)
	a.unaccepted(t)
}

// TestPERApprovalFrozen 不允许在同一规则行直接替换批准目标。
func TestPERApprovalFrozen(t *testing.T) {
	a := approvalSetup(t)
	out := a.submitApproval(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmFlowRule.Query().OnlyX(ctx)
	// 只在本用例专属合成规则模拟上游错改。
	row.Update().SetNodes([]byte(`[{"Code":"approve","Action":"approve","Mode":"PERSON","PersonKey":"m1"}]`)).ExecX(ctx)
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 409)
	if db.HcmExecution.Query().CountX(ctx) != 0 {
		t.Fatal("目标被替换后仍可审批")
	}
}
