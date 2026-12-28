// 对照本人登记、现成审批池和到岗流程验证补查同名及新修订送审。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0037LateName 已经亲验后新增同名仍须补核，原核验和批准不能重做。
func TestPER0037LateName(t *testing.T) {
	lateName0037(t, true)
}

// TestPER0037WaitInspection 核对后仍待亲验，只有实际亲验后才能发号。
func TestPER0037WaitInspection(t *testing.T) {
	lateName0037(t, false)
}

// lateName0037 两份入职按相同姓名独立办理，第二位先办成，触发原单补核。
func lateName0037(t *testing.T, inspected bool) {
	t.Helper()
	x, _ := startNameEnv28(t, nameCatalog28)
	x.employ0037(t, formalApplicant0037{})
	name := "补核后沿用原批准"
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID), before: x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: ap}
	if inspected {
		a.formalVisit0037(t, v)
		v.reader.call(t, approvalPath+"preview", entryAction(ap, "DISPATCH"), 200)
	}
	// 另一单独立办理后恢复原单材料服务，核实不会提前发号。
	x.employ0037(t, formalApplicant0037{Name: name}.applicant0037(3))
	x.platform.Materials = func(int64) data.SecretRepo { return v.store }
	finishLateName0037(t, x, a, v)
}

// finishLateName0037 真实核对任务逐件看证并提交结论，核清后沿用批准。
func finishLateName0037(t *testing.T, x *formal0037, a *registeredExecution, v *intake0035) {
	t.Helper()
	d, db, ctx := a.docket, x.db.Client, x.ctx
	q := entryAction(a.ready, "DISPATCH")
	staff := db.HcmPerStaffOwner.Query().Where(hcmperstaffowner.SubjectKey(d.SubjectKey))
	x.reader.call(t, approvalPath+"preview", q, 409)
	require.False(t, staff.Clone().ExistX(ctx), "未核同名已经发号")
	decideRevision28(t, x, d.RevisionID)
	// 原批准仍有效，未完成亲验的原单仍须补齐亲验。
	if !db.HcmPerArrival.Query().Where(hcmperarrival.RevisionID(d.RevisionID)).ExistX(ctx) {
		x.reader.call(t, approvalPath+"preview", q, 409)
		require.Equal(t, "ARRIVAL", db.HcmPerDocket.GetX(ctx, d.ID).Stage)
		require.False(t, staff.Clone().ExistX(ctx), "核清同名后越过亲验")
		a.docket = db.HcmPerDocket.GetX(ctx, d.ID)
		a.formalVisit0037(t, v)
	}
	a.applyAdded16(t, x.added0037())
	require.Equal(t, 1, db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).CountX(ctx))
	require.True(t, staff.Clone().ExistX(ctx), "核清同名后未沿原批准执行")
}

// TestPER0037Return 审批人退回、原经办补交，原有额度和核看证据均不能复用。
func TestPER0037Return(t *testing.T) {
	a, draft, _ := entry0037(t, true)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	old := db.HcmPerDocket.Query().OnlyX(ctx)
	completeView0015(t, a, "independent_checker")
	q := approvalAction(sent, "RETURN")
	q["reason"] = "请重新核对入职材料"
	next := approvalConfirm(t, a.checker, q)
	// 单据保留在办，只退此次新增的两段预留和本次号额。
	d := db.HcmPerDocket.GetX(ctx, old.ID)
	a.returned0037(t, old, d)
	asset0015(t, a, d)
	resubmitted := approvalConfirm(t, a.reader, approvalAction(next, "SUBMIT"))
	if db.HcmPerNumberHold.Query().Where(n.RevisionID(d.RevisionID), n.State("RESERVED")).CountX(ctx) != 1 ||
		db.HcmPerSeat.Query().Where(s.RevisionID(d.RevisionID), s.State("HELD")).CountX(ctx) != 2 {
		t.Fatal("重送未独立预留")
	}
	a.checker.call(t, approvalPath+"preview", approvalAction(resubmitted, "APPROVE"), 400)
	completeView0015(t, a, "independent_checker")
	approvalConfirm(t, a.checker, approvalAction(resubmitted, "APPROVE"))
}

// returned0037 原审保留退回依据及单号，新的在办尚未送审。
func (a *approvalEnv) returned0037(t *testing.T, old, d *ent.HcmPerDocket) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	e := db.HcmPerExclusion.Query().OnlyX(ctx)
	if d.RevisionID == old.RevisionID || e.RevisionID != d.RevisionID || e.ClosedAt != nil || d.Stage != "RETURNED" ||
		db.HcmRevision.GetX(ctx, old.RevisionID).ApprovalState != "RETURNED" || db.HcmRevision.GetX(ctx, d.RevisionID).ApprovalState != "DRAFT" {
		t.Fatal("错误的退回版本或在办")
	}
	if db.HcmPerNumberHold.Query().Where(n.RevisionID(old.RevisionID), n.State("RETURNED")).CountX(ctx) != 1 ||
		db.HcmPerSeat.Query().Where(s.RevisionID(old.RevisionID), s.State("RELEASED")).CountX(ctx) != 2 {
		t.Fatal("原号额或编制未归还")
	}
}

// TestPER0037ExceptionReturn 有资格时不能暂停。无人时先保留号额与两片预留，核清后才退回。
func TestPER0037ExceptionReturn(t *testing.T) {
	a, draft, _ := entry0037(t, true)
	agent := a.approvalAgent(t, "recover", "exception_return")
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	agent.call(t, approvalPath+"preview", approvalAction(sent, "SUSPEND"), 403)
	originalUse0015(t, false)
	blocked := approvalConfirm(t, agent, approvalAction(sent, "SUSPEND"))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	old := db.HcmPerDocket.Query().OnlyX(ctx)
	if db.HcmTask.Query().OnlyX(ctx).State != "BLOCKED" || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "RESERVED" ||
		db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx) != 2 {
		t.Fatal("无人核看时未受阻或提前释放预留")
	}
	// 例外退回仍须按原修订核查并只生成一个待补新稿。
	q := approvalAction(blocked, "EXCEPTION_RETURN")
	q["reason"] = "重查仍无人可核，退回本次入职"
	approvalConfirm(t, agent, q)
	a.returned0037(t, old, db.HcmPerDocket.GetX(ctx, old.ID))
	if db.HcmExecution.Query().ExistX(ctx) || db.HcmRevision.Query().CountX(ctx) != 2 {
		t.Fatal("例外退回后多出执行或修订")
	}
}
