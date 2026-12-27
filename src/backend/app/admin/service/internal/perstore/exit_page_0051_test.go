// 从锁后事实进入已有的确认和更正判定，执行指令与截止同时核实。
package perstore

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// lockedPage0051 同一份真实字段结构供确认与更正分别验证。
func lockedPage0051(t *testing.T, s exitSource) LockedExit {
	t.Helper()
	a, e := s.arrangement, s.effect
	last, err := time.Parse(time.DateOnly, a.LastDay)
	if err != nil {
		t.Fatal(err)
	}
	return LockedExit{job: &ent.HcmPerEmployment{EmploymentNo: a.Employment, EmployerKey: s.company}, person: s.employee,
		cut: &ent.HcmPerExitCurrent{TenantID: int64(a.Tenant), State: a.State, LastDay: last, SubmitBindingID: a.SubmitBindingID, CutoffEpoch: a.CutoffEpoch, RevisionID: a.RevisionID},
		execution: &ent.HcmExecution{TenantID: int64(e.TenantID), BookID: e.BookID, InstructionKey: e.InstructionKey, HandlerCode: e.HandlerCode, EffectKey: e.EffectKey,
			InputDigest: e.InputDigest, DueAt: last, Version: 3}}
}

// TestPER0051LockedPlan 以平台当前指令取代调用方缓存，迟到的其他截止不能复用。
func TestPER0051LockedPlan(t *testing.T) {
	q, v := confirmation0051()
	l := lockedPage0051(t, q.source)
	l.execution.State, l.execution.DueAt, l.cut.CutAt = "READY", v.execution.DueAt, &v.cut.at
	v.execution.State = "UNKNOWN"
	result, err := l.confirmation(q, v)
	if err != nil || result.confirmed.State != "CONFIRMED" {
		t.Fatal("未按当前安排确认", err)
	}
	// 证据晚于本次截止代时须重新核实。
	l.cut.CutoffEpoch++
	if _, err = l.confirmation(q, v); err == nil {
		t.Fatal("跨代重复确认")
	}
}

// TestPER0053LockedDecision 只认相同原执行的最新确认，不能套用别的已执行回执。
func TestPER0053LockedDecision(t *testing.T) {
	q, v := restore0053("2026-12-31")
	o := q.original
	l := lockedPage0051(t, o.source)
	l.revision = &ent.HcmRevision{ID: o.issue.revisionID, CaseID: o.issue.caseID, AcceptNo: &o.issue.acceptance}
	l.execution.ID, l.execution.State, l.execution.ReceiptKey = o.issue.executionID, "APPLIED", &o.receipt
	if d := l.correction(q, v); d.action != "APPLY" || d.write == nil {
		t.Fatal("缺完整更正依据", d.action)
	}
	// 最新回执不同，不得退回按旧申请作决定。
	l.execution.ReceiptKey = nil
	if d := l.correction(q, v); d.action != "REJECT" || d.write != nil {
		t.Fatal("复用旧执行")
	}
}
