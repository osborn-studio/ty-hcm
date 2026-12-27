// 已离职更正只比较实际拟补回的日期，两个方向均使用相同工作快照。
package per

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0033RestoreWork 原工作止于 22 日，补回 23 至 25 日，与 25 日重入有一天冲突。
func TestPER0033RestoreWork(t *testing.T) {
	restore, work := pendingCase(1, "RESTORE", "A"), pendingWork()
	restore.Period.Until = "2026-12-26"
	work.Period.From = "2026-12-25"
	checkPair(t, restore, work, true)
	// 撤销离职没有上界，也不能出现两份同公司工作。
	restore.Period.Until = ""
	checkPair(t, restore, work, true)
}

// TestPER0033RestoreEdges 原工作、次日重入、其他公司及已退回均不误拦。
func TestPER0033RestoreEdges(t *testing.T) {
	restore, work := pendingCase(1, "RESTORE", "A"), pendingWork()
	restore.Period.Until = "2026-12-26"
	work.Period = orgfacts.Period{From: "2026-01-01", Until: restore.Period.From}
	checkPair(t, restore, work, false)
	work.Period = orgfacts.Period{From: restore.Period.Until}
	checkPair(t, restore, work, false)
	work.Company, work.Period.From = "B", restore.Period.From
	checkPair(t, restore, work, false)
	work.Company, restore.Stage = "A", "RETURNED"
	checkPair(t, restore, work, false)
}

// TestPER0033RestoreEmpty 同一首尾的已核空区间不覆盖任何重入日期。
func TestPER0033RestoreEmpty(t *testing.T) {
	restore, work := pendingCase(1, "RESTORE", "A"), pendingWork()
	work.Period.From = "2026-12-21"
	restore.Period.Until = restore.Period.From
	checkPair(t, restore, work, false)
	// 空区间也不放行未完成的同公司重新入职。
	checkPair(t, restore, pendingCase(7, "ENTRY", "A"), true)
	restore.Period.From, restore.Period.Until = "bad", "bad"
	if _, err := CheckMatters(restore, nil); err == nil {
		t.Fatal("无效日期被当成空区间")
	}
}
