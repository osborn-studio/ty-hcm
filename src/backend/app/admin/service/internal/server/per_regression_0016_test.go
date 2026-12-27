// PRD P46、P101、原18 对照真实受理、办理登记、材料和审批快照。
package server_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0016P46Stages 各阶段独立建单，材料引用与内容不随办理代次更换。
func TestPER0016P46Stages(t *testing.T) {
	for _, stage := range []string{"START", "FILL", "VERIFY", "SUPPLEMENT"} {
		t.Run(stage, func(t *testing.T) {
			a := takeoverFixture(t)
			ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
			change := db.HcmPerDocket.UpdateOne(a.docket).SetStage(stage)
			// 未发起没有填写人，其他阶段的员工填写人保持原状。
			if stage == "START" {
				change.SetFillMode("NONE").ClearWriterRef()
			}
			before := change.SaveX(ctx)
			material := db.HcmFileRef.Query().OnlyX(ctx)
			a.officer.call(t, approvalPath+"preview", a.in, 403)
			a.revokeEntry0016(t)
			approvalConfirm(t, a.officer, a.in)
			a.officer.call(t, approvalPath+"change", a.in, 200)
			a.checkStage46(t, before, material)
		})
	}
}

// checkStage46 同一材料和原表单继续使用，接手命令和审计各只有一份。
func (a *takeoverSample) checkStage46(t *testing.T, before *ent.HcmPerDocket, material *ent.HcmFileRef) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	current := db.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, before.Stage, current.Stage)
	require.Equal(t, before.WriterRef, current.WriterRef)
	require.Equal(t, before.Form, current.Form)
	require.Equal(t, before.OwnerEpoch+1, current.OwnerEpoch)
	require.EqualValues(t, a.in["takeoverMemberId"], current.OwnerMember)
	// 新经办只能接续原单，不能另开稿或重建附件。
	require.Equal(t, material.ID, db.HcmFileRef.Query().OnlyIDX(ctx))
	require.Equal(t, a.before.Payload, db.HcmRevision.Query().OnlyX(ctx).Payload)
	cmd := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_TAKEOVER")).OnlyX(ctx)
	require.Equal(t, 1, db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).CountX(ctx))
}

// TestPER0016P46Discard 丢弃未发起草稿也要能定位原修订及其唯一操作记录。
func TestPER0016P46Discard(t *testing.T) {
	m := draftEnv(t)
	draft := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	q := draftTarget(draft)
	q["requestId"], q["confirm"] = rand.Text(), true
	ctx, db := viewer.NewSystemViewerContext(t.Context()), m.db.Client
	old := db.HcmRevision.Query().OnlyX(ctx)
	// 同一确认连点不能覆盖或清除原始资料。
	for range 2 {
		got := m.reader.call(t, draftPath+"void", q, 200)
		require.Equal(t, "VOID", got["state"])
		require.Equal(t, draft["revisionId"], got["revisionId"])
	}
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).OnlyX(ctx)
	require.Equal(t, 1, db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).CountX(ctx))
	require.Equal(t, "VOID", db.HcmRevision.GetX(ctx, old.ID).ApprovalState)
}

// TestPER0016P101Released 退回和撤回后留存新草稿，不得阻挡同岗另一笔转正送审。
func TestPER0016P101Released(t *testing.T) {
	for _, action := range []string{"RETURN", "WITHDRAW"} {
		t.Run(action, func(t *testing.T) {
			a, draft, d := docketTerms14(t)
			sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
			ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
			before := db.HcmRevision.GetX(ctx, d.RevisionID)
			request, actor := approvalAction(sent, action), a.reader
			// 退回由独立审批人操作，撤回由原经办办理。
			if action == "RETURN" {
				request["reason"], actor = "核对日期", a.checker
			}
			approvalConfirm(t, actor, request)
			checkNewDraft14(t, db, before, d)
			a.anotherTerm101(t, before)
		})
	}
}

// anotherTerm101 独立申请另受理，旧修订的快照、受理号和草稿均须保留。
func (a *termEnv) anotherTerm101(t *testing.T, before *ent.HcmRevision) {
	t.Helper()
	next := a.reader.call(t, termPath+"create", a.termSource(t, "STATUS", "REGULAR", 0), 200)
	out := approvalConfirm(t, a.reader, approvalAction(next, "SUBMIT"))
	require.Equal(t, "PENDING", out["state"])
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	old := db.HcmRevision.GetX(ctx, before.ID)
	require.Equal(t, before.Snapshot, old.Snapshot)
	require.Equal(t, before.AcceptNo, old.AcceptNo)
	fresh := db.HcmRevision.Query().Where(hcmrevision.PreviousID(old.ID)).OnlyX(ctx)
	require.Equal(t, "DRAFT", fresh.ApprovalState)
	require.Nil(t, fresh.AcceptNo)
}

// TestPER0016P101KeepReviewer 即使处置人具备重派资格，只要原审批人能办就保留同一个待办。
func TestPER0016P101KeepReviewer(t *testing.T) {
	a := setupTermCatalog(t, poolCatalog0015)
	agent := a.approvalAgent(t, "term_recover", "term_exception_return")
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	first := db.HcmPerTaskPool.Query().OnlyX(ctx)
	// 原待办有合格人员时，换人和终止审批都不能抢走处理机会。
	for _, action := range []string{"REASSIGN", "SUSPEND"} {
		q := approvalAction(out, action)
		// 仅换人要求另写原因。
		if action == "REASSIGN" {
			q["reason"] = "核对在途办理人"
		}
		agent.call(t, approvalPath+"preview", q, 403)
	}
	current := db.HcmPerTaskPool.Query().OnlyX(ctx)
	require.Equal(t, first.ID, current.ID)
	require.Nil(t, current.ClosedAt)
	approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	require.Equal(t, 1, db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).CountX(ctx))
}

// TestPER0016P18Reopen 原18要求同店办理权，不能靠另一店授权或执行权重开。
func TestPER0016P18Reopen(t *testing.T) {
	a := approvalWith(t, executionItems)
	other := a.approvalAgent(t, "execute")
	perDirect(t, a.fixture, a.account, "terminate")
	p := entryProbe()
	p.install(a.reader)
	p.install(a.checker)
	out := executionReady(t, a)
	p.facts.Arrived, p.facts.Permanent = false, true
	blocked := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	done := approvalConfirm(t, a.checker, endRequest(blocked))
	// 先仅有执行权限，再授予另一门店的入职权，两次均不得重开。
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	other.call(t, approvalPath+"preview", entryAction(done, "REOPEN"), 403)
	id := float64(db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.execute")).OnlyX(ctx).UserID)
	q := directRequest(t, a.fixture, id, "GRANT")
	q["itemId"], q["objectId"] = "per.entry", "b"
	directCommit(t, a.fixture, q)
	other.call(t, approvalPath+"preview", entryAction(done, "REOPEN"), 403)
	perDirect(t, a.fixture, id, "entry")
	a.reopen18(t, other, done)
}

// reopen18 增授本店入职办理权后由非原经办重开，原单、受理号及终止证据保留。
func (a *approvalEnv) reopen18(t *testing.T, other *fixture, done object) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	old := db.HcmRevision.Query().OnlyX(ctx)
	fresh := approvalConfirm(t, other, entryAction(done, "REOPEN"))
	require.Equal(t, "DRAFT", fresh["state"])
	require.NotEqual(t, done["revisionId"], fresh["revisionId"])
	require.Empty(t, fresh["execution"])
	// 新稿不沿用审批，也不覆盖提交人和原始快照。
	next := db.HcmRevision.Query().Where(hcmrevision.PreviousID(old.ID)).OnlyX(ctx)
	require.NotEqual(t, old.OwnerBindingID, next.OwnerBindingID)
	require.Nil(t, next.AcceptNo)
	require.Equal(t, old.Snapshot, db.HcmRevision.GetX(ctx, old.ID).Snapshot)
	require.Equal(t, old.AcceptNo, db.HcmRevision.GetX(ctx, old.ID).AcceptNo)
	closed := db.HcmExecution.Query().OnlyX(ctx)
	require.Equal(t, old.ID, closed.RevisionID)
	require.Equal(t, "TERMINATED", closed.State)
	require.NotNil(t, closed.EvidenceRef)
}
