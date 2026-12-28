// 正式关联单跨原截止，先核已发起的实际停权，再由当前经办补核。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// pendingCut52 取服务登记的本代待发意图，核对它与当地截止一致，不直接改写停权结果。
func (a *formalExit52) pendingCut52(t *testing.T) *ent.HcmPerDelivery {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	cut := db.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(ctx)
	task := db.HcmPerDelivery.Query().Where(d.InstructionKey(*cut.CutKey), d.State("PENDING"), d.Kind("EXIT_CUT")).OnlyX(ctx)
	next := cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly)
	if task.NextAt.In(a.zone).Format(time.DateOnly) != next || task.NextAt.In(a.zone).Hour() != 0 || task.Attempt != 0 || cut.CutAt != nil {
		t.Fatal("停权意图与当地截止不符")
	}
	return task
}

// TestPER0052FormalCrossCancel 跨日后旧批准预览作废，同一单补核后取消。
func TestPER0052FormalCrossCancel(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	a.issue52(t)
	q := entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "双方同意继续在岗"
	sent := approvalConfirm(t, a.reader, q)
	old := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	// 过原截止后旧批准预览作废，须由当前经办补核。
	task := a.cutByJob52(t)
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

// cutByJob52 用授权时钟越过原截止，再由后台入口按同一处理器停权，返回带回执的意图。
func (a *formalExit52) cutByJob52(t *testing.T) *ent.HcmPerDelivery {
	t.Helper()
	task := a.pendingCut52(t)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	return a.db.Client.HcmPerDelivery.GetX(a.ctx, task.ID)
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
