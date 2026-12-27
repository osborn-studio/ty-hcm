// 处置成功会关闭旧待办，按原请求号回查不应要求该待办仍可操作。
package server_test

import (
	"crypto/rand"
	"maps"
	"reflect"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0015RecoveryReplay 已有人接替和已经暂停两种状态均可按原处置回查。
func TestPER0015RecoveryReplay(t *testing.T) {
	t.Run("Reassign", reassignedReplay15)
	t.Run("Suspend", suspendedReplay15)
	t.Run("Reopened", reopenedRecovery15)
}

// reassignedReplay15 委托到期后重派给原人，只能产生一次换代。
func reassignedReplay15(t *testing.T) {
	t.Helper()
	a := setupTermCatalog(t, poolCatalog0015)
	agent := a.approvalAgent(t, "term_approve", "term_recover")
	delegate := a.approveDelegate(t, "a")
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	expireWorkDelegation(t, delegate, false)
	q := approvalAction(out, "REASSIGN")
	q["reason"] = "原代理到期，按原规则重新派发"
	next := approvalConfirm(t, agent, q)
	// 回查不会再关一代，撤销处置授权后即便保有审批权也要拒绝。
	checkRecoveryReplay15(t, agent, q, next)
	a.revokeRecovery15(t, "per.term_recover")
	agent.call(t, approvalPath+"change", q, 403)
	checkReassignment0015(t, a, d, next)
}

// suspendedReplay15 无合格核看人时先暂停，重试不生成新任务或处置证据。
func suspendedReplay15(t *testing.T) {
	t.Helper()
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "recover", "exception_return")
	out, d := submitEntry0015(t, a)
	originalUse0015(t, false)
	q := approvalAction(out, "SUSPEND")
	blocked := approvalConfirm(t, agent, q)
	checkRecoveryReplay15(t, agent, q, blocked)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx)
	if row.State != "BLOCKED" || row.Generation != 1 || row.Version != 2 {
		t.Fatal("暂停重试改写了原代任务")
	}
	a.resumedReplay15(t, agent, q, blocked)
}

// resumedReplay15 恢复后也能核对原暂停，不重开旧代。
func (a *approvalEnv) resumedReplay15(t *testing.T, agent *fixture, q, blocked object) {
	t.Helper()
	originalUse0015(t, true)
	resume := approvalAction(blocked, "REASSIGN")
	resume["reason"] = "恢复核看权"
	next := approvalConfirm(t, agent, resume)
	checkRecoveryReplay15(t, agent, resume, next)
	checkRecoveryReplay15(t, agent, q, next)
	a.revokeRecovery15(t, "per.recover")
	agent.call(t, approvalPath+"change", q, 403)
}

// reopenedRecovery15 暂停后例外退回，回查只能显示原修订已退回，不得拿到后继稿。
func reopenedRecovery15(t *testing.T) {
	t.Helper()
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "recover", "exception_return")
	out, _ := submitEntry0015(t, a)
	originalUse0015(t, false)
	q := approvalAction(out, "SUSPEND")
	blocked := approvalConfirm(t, agent, q)
	back := approvalAction(blocked, "EXCEPTION_RETURN")
	back["reason"] = "无核看人，退回原经办"
	approvalConfirm(t, agent, back)
	// 直接核对原受理，不能用后继草稿替代。
	before := recoveryCounts15(t, agent)
	got := agent.call(t, approvalPath+"change", q, 200)
	if got["revisionId"] != blocked["revisionId"] || got["acceptNo"] != blocked["acceptNo"] || got["state"] != "RETURNED" ||
		!slices.Equal(before, recoveryCounts15(t, agent)) {
		t.Fatal("暂停回查串到后继修订或新增了受理")
	}
}

// checkRecoveryReplay15 原键只回当前获权进度，异义和带旧版本的新键仍冲突。
func checkRecoveryReplay15(t *testing.T, agent *fixture, q, want object) {
	t.Helper()
	before := recoveryCounts15(t, agent)
	got := agent.call(t, approvalPath+"change", q, 200)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("回查未返回原受理及可见进度")
	}
	// 版本冲突不受回查路径影响。
	for k, v := range map[string]string{"requestId": rand.Text(), "expectedVersion": "99"} {
		bad := maps.Clone(q)
		bad[k] = v
		agent.call(t, approvalPath+"change", bad, 409)
	}
	if !slices.Equal(before, recoveryCounts15(t, agent)) {
		t.Fatal("处置重试重复写入受理、待办、证据或事件")
	}
}

// recoveryCounts15 与通用回查一并核实处置依据。
func recoveryCounts15(t *testing.T, agent *fixture) []int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return append(legacyCounts18(t, agent), int64(agent.db.Client.HcmPerEvidence.Query().CountX(ctx)))
}

// revokeRecovery15 仅去掉独立处置资格，不改变账号、绑定及审批任务。
func (a *approvalEnv) revokeRecovery15(t *testing.T, item string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	grant := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID(item)).OnlyX(ctx)
	q := directRequest(t, a.fixture, grant.UserID, "REVOKE")
	q["recordId"], q["recordVersion"] = grant.ID, grant.Version
	directCommit(t, a.fixture, q)
}
