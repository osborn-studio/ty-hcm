// 正式关联单跨原截止，先核已发起的实际停权，再由当前经办补核。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// cut52 仅模拟外部停权成功，必须先有服务登记的本代待发意图。
func (a *formalExit52) cut52(t *testing.T) *ent.HcmPerDelivery {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	cut := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	task := db.HcmPerDelivery.Query().Where(d.InstructionKey(*cut.CutKey), d.State("PENDING"), d.Kind("EXIT_CUT")).OnlyX(ctx)
	next := cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly)
	if task.NextAt.In(a.zone).Format(time.DateOnly) != next || task.NextAt.In(a.zone).Hour() != 0 || task.Attempt != 0 || cut.CutAt != nil {
		t.Fatal("停权意图与当地截止不符")
	}
	a.choose0037(t, next)
	at := task.NextAt.Add(time.Second)
	vctx := viewer.NewSystemViewerContext(ctx)
	tx, err := db.Tx(vctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := directory.RunExitCut(vctx, tx, task, at); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return db.HcmPerDelivery.GetX(ctx, task.ID)
}

// TestPER0052FormalCrossCancel 跨日后旧批准预览作废，同一单补核后取消。
func TestPER0052FormalCrossCancel(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	a.issue52(t)
	q := entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "双方同意继续在岗"
	sent := approvalConfirm(t, a.reader, q)
	old := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	task := a.cut52(t)
	a.checker.call(t, approvalPath+"change", old, 409)
	blocked := a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	if !strings.Contains(fmt.Sprint(blocked), "核查") {
		t.Fatal("没有提示经办跨日补核")
	}
	// 审批人不能代办。
	recheck := approvalAction(sent, "RECHECK_EXIT")
	a.checker.call(t, approvalPath+"preview", recheck, 403)
	approvalConfirm(t, a.reader, recheck)
	end := approvalAction(sent, "APPROVE")
	approvalConfirm(t, a.checker, end)
	a.checker.call(t, approvalPath+"change", end, 200)
	a.cancelled52(t, task)
}

// cancelled52 取消不洗掉已执行的收权，不解除实占、不生成离职交接。
func (a *formalExit52) cancelled52(t *testing.T, task *ent.HcmPerDelivery) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	v := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	old := db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT")).OnlyX(ctx)
	if v.State != "CANCELLED" || v.ClosedAt == nil || v.CutAt == nil || old.ID != task.ID || old.State != "SUCCESS" || *old.ReceiptRef != *task.ReceiptRef {
		t.Fatal("取消重置了停权或没有结束安排")
	}
	job := db.HcmPerEmployment.GetX(ctx, a.job.ID)
	seat := db.HcmPerSeat.Query().Where(s.RevisionID(a.job.RevisionID)).OnlyX(ctx)
	if job.ValidUntil != nil || job.ExitRef != nil || seat.State != "USED" || seat.ValidUntil != nil || db.HcmPerHandoff.Query().ExistX(ctx) {
		t.Fatal("取消后原工作或实占异常")
	}
}
