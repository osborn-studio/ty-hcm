// 离职确认和更正先读统一锁内的原工作和截止依据。
package server_test

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0051ExitLock 批准未执行时只允许读取当前待确认版。
func TestPER0051ExitLock(t *testing.T) { verifyExit0051(t, "PENDING") }

// TestPER0053CorrectionLock 已执行的原离职才能作为更正依据，别的版本不能沿用。
func TestPER0053CorrectionLock(t *testing.T) { verifyExit0051(t, "CONFIRMED") }

// verifyExit0051 实际创建、提交、批准，只有第 8 批待写的截止安排和办理登记由夹具提供。
func verifyExit0051(t *testing.T, state string) {
	t.Helper()
	a := exitSetup(t)

	out := a.exitApproved(t, a.exitSource(t, exitList()))
	if state == "CONFIRMED" {
		approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().Where(hcmrevision.FormKey("exit")).OnlyX(ctx)
	a.probe0051(t, r, state)
}

// probe0051 只有从相同岗位和修订读到的当前安排可办理。
func (a *termEnv) probe0051(t *testing.T, r *ent.HcmRevision, state string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row, cut := a.exitRows0051(t, r, state)
	// 核实旧页、改期及不同状态均不能进入当前锁内的下一个动作。
	q := data.DocketPage{Case: row.CaseID, Revision: r.ID, Version: row.Version, OwnerEpoch: row.OwnerEpoch, FillEpoch: row.FillEpoch}
	want := perstore.ExitPage{ID: cut.ID, Version: cut.Version, Epoch: cut.CutoffEpoch, State: state}
	actor := issueInput(t, a.approvalEnv, r).actor
	probe := func(k perstore.ExitPage) error {
		return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
			_, err := q.LockExit(ctx, tx, actor, k)
			return err
		}).Err
	}
	ensure(t, probe(want))
	// 版本在数据库更新后，原来有效的签署也必须拒绝。
	stale0051(t, probe, want)
	db.HcmPerExitCurrent.UpdateOne(cut).AddCutoffEpoch(1).AddVersion(1).ExecX(ctx)
	if !errors.Is(probe(want), roles.ErrConflict) {
		t.Fatal("截止改期后沿用旧页")
	}
}

// stale0051 版本、代次、状态和安排号任意一项变化均要求重新查核。
func stale0051(t *testing.T, probe func(perstore.ExitPage) error, valid perstore.ExitPage) {
	t.Helper()
	for _, change := range []func(*perstore.ExitPage){
		func(v *perstore.ExitPage) { v.ID++ }, func(v *perstore.ExitPage) { v.Version++ }, func(v *perstore.ExitPage) { v.Epoch++ },
		func(v *perstore.ExitPage) {
			if v.State == "PENDING" {
				v.State = "CONFIRMED"
			} else {
				v.State = "PENDING"
			}
		},
	} {
		// 每次只替换单项，确认每一项均参与核查。
		v := valid
		change(&v)
		if err := probe(v); !errors.Is(err, roles.ErrConflict) {
			t.Fatal("未拒绝不一致的安排", err)
		}
	}
}

// exitRows0051 复用先前实际入职的工作与人员，不按姓名或原号定位。
func (a *termEnv) exitRows0051(t *testing.T, r *ent.HcmRevision, state string) (*ent.HcmPerDocket, *ent.HcmPerExitCurrent) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	p := db.HcmPerPerson.GetX(ctx, job.PersonID)
	d := db.HcmPerDocket.Create().SetTenantID(1).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).SetRevisionID(r.ID).
		SetKind("EXIT").SetSubjectKey(p.PersonKey).SetPersonID(p.ID).SetEmploymentID(job.ID).SetCompanyKey(job.EmployerKey).SetOrgID(4001).
		SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetStage(r.ApprovalState).SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest("per-exit").SetForm([]byte("{}")).SaveX(ctx)
	// 本例批准后无延期、替代和更正。
	cut := db.HcmPerExitCurrent.Create().SetTenantID(1).SetBookID(r.BookID).SetEmploymentID(job.ID).SetRevisionID(r.ID).SetApprovalID(r.ID).
		SetLastDay(a.day.AddDate(0, 0, -1)).SetSubmitBindingID(*r.SubmitterBindingID).SetCutoffEpoch(1).SetState(state).SetCutAt(a.day).SetCutKey("cut").SaveX(ctx)
	return d, cut
}
