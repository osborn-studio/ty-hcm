// 异动及离职新修订必须从首步重审，原审批和原说明不可改写。
package server_test

import (
	"crypto/rand"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// 页面只操作待提交的修订。
const pageRevisionPath = "enterprise-personnel/drafts/revision/"

// revisionBody 目标版本与原工作版本分开提交。
func revisionBody(row object) object {
	return object{"caseId": row["caseId"], "revisionId": row["revisionId"], "revisionNo": row["revisionNo"], "expectedVersion": row["version"]}
}

// draftReturn 真实提交并由独立审批人退回。
func (a *termEnv) draftReturn(t *testing.T, draft object) object {
	reasonVault0016(t, a.checker)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	back := approvalAction(sent, "RETURN")
	back["reason"] = "请核实原申请日期"
	next := approvalConfirm(t, a.checker, back)
	require.Equal(t, "2", next["revisionNo"])
	return next
}

// TestPERPage0002DraftMove 经办修改生效日期后重提，旧意见保持不变。
func TestPERPage0002DraftMove(t *testing.T) {
	a := setupTermCatalog(t, termReturn0016)
	a.publishTerms(t)
	perDirect(t, a.fixture, a.account, "term_return")
	moveVault47(t, a.reader)
	installPool0015(t, a.fixture)
	draft := a.reader.call(t, movePath44, a.moveInput44(t, 0), 200)
	next := a.draftReturn(t, draft)
	q := revisionBody(next)
	q["move"] = a.moveInput44(t, 1)
	a.pageResubmit(t, draft, q)
}

// pageExitEnv 为审批人独立授予退回资格，原建单夹具仅授予批准。
func pageExitEnv(t *testing.T) *closing0017 {
	a := setupTermCatalog(t, func(items []object) []object { return addReplacementReturn0054(exitClosingItems(items)) })
	originalUse0033(t, a)
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.userID, "exit_withdraw")
	perDirect(t, a.fixture, a.account, "exit_approve")
	perDirect(t, a.fixture, a.account, "exit_return")
	// 原审批规则只设一名独立审批人。
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	installPool0015(t, a.fixture)
	legacyExitInventory(t, a.fixture)
	issueVault50(t, a.reader, a.checker)
	return &closing0017{termEnv: a}
}

// TestPERPage0002DraftExit 离职改原因和说明，仍用原单和既有审批。
func TestPERPage0002DraftExit(t *testing.T) {
	a := pageExitEnv(t)
	draft := a.reader.call(t, issuePath50, a.issueInput50(t), 200)
	next := a.draftReturn(t, draft)
	q := revisionBody(next)
	exit := a.issueInput50(t)
	exit["reason"], exit["explanation"] = "PERSONAL", "合成个人原因说明"
	q["exit"] = exit
	a.pageResubmit(t, draft, q)
}

// TestPERPage0002DraftExitWithdraw 离职本人撤回后可改原因重提。
func TestPERPage0002DraftExitWithdraw(t *testing.T) {
	a := pageExitEnv(t)
	draft := a.reader.call(t, issuePath50, a.issueInput50(t), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	next := approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
	old := a.pageRevision(t, draft)
	exit := a.issueInput50(t)
	exit["reason"] = "PERSONAL"
	q := revisionBody(next)
	q["exit"] = exit
	saved := a.reader.call(t, pageRevisionPath+"save", q, 200)
	again := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	a.reader.verifyPageHistory(t, old, again)
	require.Contains(t, string(a.pageRevision(t, again).Payload), "PERSONAL")
}

// pageRevision 回读指定持久化修订，避免以页面摘要代替核查。
func (f *fixture) pageRevision(t *testing.T, row object) *ent.HcmRevision {
	id, err := strconv.ParseInt(row["revisionId"].(string), 10, 64)
	require.NoError(t, err)
	return f.db.Client.HcmRevision.GetX(viewer.NewSystemViewerContext(t.Context()), id)
}

// pageResubmit 核对同号重放、旧版本冲突和原修订快照。
func (a *termEnv) pageResubmit(t *testing.T, draft, q object) {
	old := a.pageRevision(t, draft)
	require.NotNil(t, old.DecisionReason)
	saved := a.reader.call(t, pageRevisionPath+"save", q, 200)
	require.Equal(t, saved, a.reader.call(t, pageRevisionPath+"save", q, 200))
	require.Equal(t, q["revisionId"], saved["revisionId"])
	require.NotEqual(t, q["expectedVersion"], saved["version"])
	// 旧版点击以及送审后再次编辑均拒绝。
	for _, field := range []string{"move", "exit"} {
		if in, ok := q[field].(object); ok {
			in["requestId"] = rand.Text()
		}
	}
	a.reader.call(t, pageRevisionPath+"save", q, 409)
	sent := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	a.verifyPageHistory(t, old, sent)
	// 管理账号没有该原单，实际经办人仍受审批中状态限制。
	a.pageDelete(t, sent, 404)
	a.reader.pageDelete(t, sent, 409)
}

// verifyPageHistory 审批第一步与旧意见、快照、载荷均需核对。
func (f *fixture) verifyPageHistory(t *testing.T, old *ent.HcmRevision, sent object) {
	row := f.pageRevision(t, sent)
	require.Equal(t, old.ID, *row.PreviousID)
	require.Equal(t, int32(1), *row.CurrentStep)
	require.Equal(t, "PENDING", row.ApprovalState)
	require.NotEqual(t, old.Payload, row.Payload)
	// 修改仅限新修订。
	prior := f.db.Client.HcmRevision.GetX(viewer.NewSystemViewerContext(t.Context()), old.ID)
	require.Equal(t, old.DecisionReason, prior.DecisionReason)
	require.Equal(t, old.Snapshot, prior.Snapshot)
	require.Equal(t, old.Payload, prior.Payload)
}

// pageDelete 未送审草稿按版本确认删除，已送审不可删。
func (f *fixture) pageDelete(t *testing.T, draft object, status int) {
	q := revisionBody(draft)
	q["requestId"], q["confirm"] = rand.Text(), true
	got := f.call(t, pageRevisionPath+"void", q, status)
	if status == 200 {
		require.Equal(t, "VOID", got["state"])
		require.Equal(t, got, f.call(t, pageRevisionPath+"void", q, 200))
		require.Equal(t, "VOID", f.pageRevision(t, draft).ApprovalState)
	}
}

// TestPERPage0002DraftDeleteMove 首稿可以删除。
func TestPERPage0002DraftDeleteMove(t *testing.T) {
	a := moveSetup44(t)
	draft := a.reader.call(t, movePath44, a.moveInput44(t, 0), 200)
	a.reader.pageDelete(t, draft, 200)
}

// TestPERPage0002DraftDeleteExit 删除退回稿后保留原退回记录，允许重新申请。
func TestPERPage0002DraftDeleteExit(t *testing.T) {
	a := pageExitEnv(t)
	draft := a.reader.call(t, issuePath50, a.issueInput50(t), 200)
	next := a.draftReturn(t, draft)
	old := a.pageRevision(t, draft)
	a.reader.pageDelete(t, next, 200)
	require.Equal(t, old.DecisionReason, a.pageRevision(t, draft).DecisionReason)
	a.reader.call(t, issuePath50, a.issueInput50(t), 200)
}

// TestPERPage0002DraftWithdraw 提前结束兼岗撤回后修改末日，再从第一步送审。
func TestPERPage0002DraftWithdraw(t *testing.T) {
	a, segment := endLaterWithCatalog45(t, endWithdrawCatalog45, true, nil)
	draft := a.reader.call(t, postEnd45, a.end45(segment, a.date7(4)), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	next := approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
	old := a.reader.pageRevision(t, draft)
	q := revisionBody(next)
	q["assignmentEnd"] = a.end45(segment, a.date7(5))
	saved := a.reader.call(t, pageRevisionPath+"save", q, 200)
	again := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	a.reader.verifyPageHistory(t, old, again)
}
