// 改期不改原批准指令，按锁后的安排核对到期日。
package perstore

import (
	"testing"
	"time"
)

// TestPER0051Adjusted 原计划较晚，新截止已过，原批准指令不被覆盖。
func TestPER0051Adjusted(t *testing.T) {
	q, v := confirmation0051()
	l := lockedPage0051(t, q.source)
	due := v.duty.at.AddDate(0, 0, 4)
	l.execution.State, l.execution.DueAt, l.cut.CutAt = "READY", due, &v.cut.at
	l.cut.ApprovalID = l.cut.RevisionID + 1
	if _, err := l.confirmation(q, v); err != nil || !l.execution.DueAt.Equal(due) {
		t.Fatal("未按批准的新截止确认", err)
	}
	// 收权先于本代截止，不能沿用旧代投递。
	at := v.cut.at.Add(-time.Second)
	v.cut.at, l.cut.CutAt = at, &at
	if _, err := l.confirmation(q, v); err == nil {
		t.Fatal("套用旧代回执")
	}
}
