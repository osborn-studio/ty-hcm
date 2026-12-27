// 关联单实际生效后，旧截止与批准的时间顺序决定窗口可否延长。
package server_test

import (
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0055RescheduledExit 0052 在旧窗口结束前改期，旧截止后仍可用，生效前已到期或已关闭的不得恢复。
func TestPER0055RescheduledExit(t *testing.T) {
	changedExit55(t, "RESCHEDULE_EXIT")
}

// TestPER0055CancelledExit 0052 核准撤销后不再套用已经失效的工作期限。
func TestPER0055CancelledExit(t *testing.T) {
	changedExit55(t, "CANCEL_EXIT")
}

// changedExit55 采用真实关联执行结束时刻区分生效前后的旧截止，不改离职事实。
func changedExit55(t *testing.T, action string) {
	a := futureExit52(t)
	m := jobMaterial55(t, a)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	sent := approvalConfirm(t, a.reader, a.change52(action))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	applied := db.HcmExecution.Query().Where(x.RevisionID(cut.ApprovalID)).OnlyX(ctx)
	if applied.State != "APPLIED" || applied.FinishedAt == nil {
		t.Fatal("关联单没有真实生效")
	}
	// 只模拟旧缓存边界，实际读时两个边界均已过去。
	end := applied.FinishedAt.Add(time.Microsecond)
	if !end.Before(time.Now()) {
		t.Fatal("合成边界未到")
	}
	m.windows55(t, end, *applied.FinishedAt)
}

// windows55 单独覆盖旧保留期、旧使用期、已到期和已封闭，不让一个条件掩盖另一个。
func (m *material55) windows55(t *testing.T, end, applied time.Time) {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), m.db.Client
	set := db.HcmPerRetention.Query().Where(u.SecretID(m.file.Secret)).OnlyX(ctx)
	set.Update().SetDueAt(end).SetUseUntil(end).ExecX(ctx)
	m.access55(t, true)
	set.Update().SetDueAt(applied).SetUseUntil(end).ExecX(ctx)
	m.access55(t, false)
	set.Update().SetDueAt(end).SetUseUntil(applied).ExecX(ctx)
	m.access55(t, false)
	// 窗口尚未届满也绝不重开以前已经关闭的用途。
	set.Update().SetDueAt(end).SetUseUntil(end).SetState("CLOSED").SetClosedAt(applied).ExecX(ctx)
	m.access55(t, false)
}
