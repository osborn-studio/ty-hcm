// 先正常入职发号，离职专用确认完成后再由另一名经办恢复，最后独立替代。
package server_test

import (
	"fmt"
	"testing"
	"time"

	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/server"
)

// TestPER0053FormalReplacement 甲办离职，乙恢复，丙独立批准，乙正式解绑后丁替代。
func TestPER0053FormalReplacement(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	db, ctx := a.db.Client, a.ctx
	agent := a.approvalAgent(t, "exit_execute")
	owner := db.HcmPersonBinding.Query().Where(b.PersonKey("m3")).OnlyX(ctx)
	next := a.officer53(t, agent)
	// 首管须在开户后 48 小时内完成真实解绑，安排本日离职、次日确认。
	a.last = a.job.ValidFrom
	a.issue52(t)
	done := a.confirm51(t)
	last := a.last.AddDate(0, 0, 4)
	sent := approvalConfirm(t, agent, correction53(done, last.Format(time.DateOnly)))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 真实解绑结束乙的授权和绑定，批准日期不随替代而改变。
	a.restored53(t, owner.ID, last)
	editorAction(t, a.fixture, float64(owner.UserID), "UNBIND")
	a.replace53(t, next, last)
}

// officer53 四人的账号、动作授权和确认密钥均独立装配。
func (a *formalExit52) officer53(t *testing.T, agent *fixture) *fixture {
	t.Helper()
	other := independentOfficer0054(t, &closing0017{termEnv: &termEnv{approvalEnv: a.approvalEnv}})
	db, ctx := a.db.Client, a.ctx
	m3 := db.HcmPersonBinding.Query().Where(b.PersonKey("m3")).OnlyX(ctx)
	m4 := db.HcmPersonBinding.Query().Where(b.PersonKey("m4")).OnlyX(ctx)
	for _, act := range []string{"confirm_exit", "restore_exit_approve", "verify_exit_replacement"} {
		a.grant52(t, a.account, act)
	}
	// 乙和丁分别具有离职权限，恢复和替代不可相互借用。
	a.grant52(t, m3.UserID, "exit")
	a.grant52(t, m3.UserID, "restore_exit")
	a.grant52(t, m4.UserID, "exit")
	a.grant52(t, m4.UserID, "exit_replace")
	for _, f := range []*fixture{agent, other} {
		f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, a.keys)
	}
	return other
}

// restored53 从生效工作和原始批准关系读取恢复后的新修订，不能伪造续接执行。
func (a *formalExit52) restored53(t *testing.T, owner int64, last time.Time) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	cut := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	prior := db.HcmPerExitCurrent.Query().Where(c.ClosedAtNotNil()).OnlyX(ctx)
	r := db.HcmRevision.GetX(ctx, cut.RevisionID)
	exec := db.HcmExecution.Query().Where(e.RevisionID(r.ID)).OnlyX(ctx)
	if cut.SubmitBindingID != owner || !cut.LastDay.Equal(last) || prior.RevisionID == cut.RevisionID || cut.EmploymentID != a.job.ID {
		t.Fatal("恢复后工作和提出人不符")
	}
	// 第二次占用必须仍归原主岗。
	priorSeat := db.HcmPerSeat.Query().Where(s.RevisionID(a.job.RevisionID)).OnlyX(ctx)
	active := db.HcmPerSeat.Query().Where(s.State("USED"), s.SegmentID(*priorSeat.SegmentID)).OnlyX(ctx)
	if !active.ValidFrom.Equal(prior.LastDay.AddDate(0, 0, 1)) {
		t.Fatal("恢复未从原截止补主岗")
	}
	a.ready = object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "version": fmt.Sprint(r.Version), "generation": 0, "executionVersion": fmt.Sprint(exec.Version)}
}

// replace53 先独立核实，替代送审和终审分别签名，新安排在新末日过后只确认一次。
func (a *formalExit52) replace53(t *testing.T, other *fixture, last time.Time) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	sent := approvalConfirm(t, other, entryAction(a.ready, "EXIT_REPLACE"))
	fresh := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	cut := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	m4 := db.HcmPersonBinding.Query().Where(b.PersonKey("m4")).OnlyX(ctx)
	if cut.SubmitBindingID != m4.ID || !cut.LastDay.Equal(last) {
		t.Fatal("替代未接续恢复后的原日期")
	}
	// 原批准即使沿用同一截止也不得继续确认。
	a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	prior := db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.State("CANCELLED")).OnlyX(ctx)
	if prior.Attempt != 0 || prior.InstructionKey == *cut.CutKey || *prior.RevisionID == cut.RevisionID {
		t.Fatal("替代未封存旧代未发指令")
	}
	a.ready, a.last = fresh, last
	a.confirm51(t)
	a.checkReplacement53(t)
}

// checkReplacement53 替代批准后只增加一次停权和退额，仍沿用原交接。
func (a *formalExit52) checkReplacement53(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	if db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.State("SUCCESS")).CountX(ctx) != 2 || db.HcmPerSeat.Query().Where(s.State("RELEASED")).CountX(ctx) != 2 {
		t.Fatal("再次确认未按本次增量退额，或重复交接计期")
	}
	a.checkExitItems51(t)
}
