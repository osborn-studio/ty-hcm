// 通过原单终审验证离职安排、停权指令和在途互斥。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0050ApprovedCut 逾期批准由处理器真实停权，确认前仍不释放实占或复制交接。
func TestPER0050ApprovedCut(t *testing.T) {
	a := exit0017(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	c := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	if d.EmploymentID == nil || *d.EmploymentID != job.ID || c.EmploymentID != job.ID || c.RevisionID != a.row.ID || c.ApprovalID != a.row.ID || c.SubmitBindingID != *a.row.SubmitterBindingID {
		t.Fatal("截止没有绑定当前工作和原提交人")
	}
	// 最后工作日为昨天，终审已由处理器写出实际停权；确认前仍不改变工作和实占。
	if c.CutoffEpoch != 1 || c.State != "PENDING" || !c.LastDay.Equal(a.day.AddDate(0, 0, -1)) || c.CutAt == nil || c.CutKey == nil || job.ExitRef != nil || db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" || db.HcmPerHandoff.Query().CountX(ctx) != 0 {
		t.Fatal("逾期批准未记录真实停权或提前改变原工作")
	}
	a.checkCutTask0050(t, c)
	a.interlock0050(t, d)
}

// checkCutTask0050 停权意图必须绑定核准的截止、实际时刻和成功回执。
func (a *closing0017) checkCutTask0050(t *testing.T, c *ent.HcmPerExitCurrent) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	v := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).OnlyX(ctx)
	if v.State != "SUCCESS" || v.Attempt != 1 || v.InstructionKey != *c.CutKey || v.RevisionID == nil || *v.RevisionID != a.row.ID || !v.NextAt.Equal(db.HcmPerInstruction.Query().OnlyX(ctx).DueAt) {
		t.Fatal("缺少原截止对应的唯一停权意图")
	}
	if c.CutAt == nil || c.CutAt.Before(v.NextAt) || v.ReceiptKey == nil || v.ReceiptRef == nil || !per.TermReference(*v.ReceiptKey) || !per.TermReference(*v.ReceiptRef) {
		t.Fatal("缺少实际停权时刻或有效回执")
	}
}

// interlock0050 原单停权后也能重新锁定，改期和替代都要核对截止版本。
func (a *closing0017) interlock0050(t *testing.T, d *ent.HcmPerDocket) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	actor := issueInput(t, a.approvalEnv, a.row).actor
	result := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, actor, roles.AccountOperation{}); err != nil {
			return err
		}
		cut, busy, err := perstore.LoadExitInterlock(ctx, tx, d, 0)
		if err == nil && (cut == nil || cut.RevisionID != a.row.ID || busy != (per.ExitInterlock{})) {
			return roles.ErrConflict
		}
		if err != nil {
			return err
		}
		// 截止前尚无实际停权记录也应允许核实原单。
		_, err = (perstore.ExitPage{ID: cut.ID, Version: cut.Version, Epoch: cut.CutoffEpoch, State: cut.State}).Load(ctx, tx, d)
		return err
	})
	ensure(t, result.Err)
}
