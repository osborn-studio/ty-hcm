// 双向在办冲突只依赖已归根的合成案例，发起、送审及执行使用同一判据。
package per

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// pendingCase 模拟另一账套也可见的企业内在办单。
func pendingCase(id int64, kind, company string) Matter {
	return Matter{Tenant: 1, Subject: "A", Company: company, ID: id, Kind: kind, Stage: "PENDING",
		Period: orgfacts.Period{From: "2026-12-23"}, Visible: true}
}

// checkPair 先后顺序调换不改变双向限制，拦截必须给出稳定分类。
func checkPair(t *testing.T, a, b Matter, blocked bool) {
	t.Helper()
	for range 2 {
		hit, err := CheckMatters(a, []Matter{b})
		if blocked && (!errors.Is(err, orgfacts.ErrConflict) || hit.CaseID != b.ID) || !blocked && err != nil {
			t.Fatalf("%s 对 %s，预期阻断 %v，实际 %+v %v", a.Kind, b.Kind, blocked, hit, err)
		}
		a, b = b, a
	}
}

// TestPER0033EntryMatrix 入职始于发单，名单跨公司互斥，调入同时核两公司。
func TestPER0033EntryMatrix(t *testing.T) {
	entry := pendingCase(1, "ENTRY", "B")
	entry.Stage = "ISSUED"
	transfer := pendingCase(2, "TRANSFER", "A")
	transfer.Target = "B"
	for _, kind := range []string{"ENTRY", "ROSTER", "RESTORE", "EXIT", "ENTRY_DATE", "EXIT_DATE"} {
		row := pendingCase(3, kind, "B")
		checkPair(t, entry, row, true)
		checkPair(t, transfer, row, true)
		row.Company = "C"
		checkPair(t, entry, row, kind == "ENTRY" || kind == "ENTRY_DATE" || kind == "ROSTER")
		checkPair(t, transfer, row, false)
	}
	// 受影响双方均不得与另一调入并存。
	other := pendingCase(4, "TRANSFER", "C")
	other.Target = "B"
	checkPair(t, other, transfer, true)
	checkPair(t, transfer, pendingCase(5, "EXIT", "A"), true)
}

// TestPER0033History 目标公司在职及重叠历史阻断，与原工号一致的补缺例外。
func TestPER0033History(t *testing.T) {
	entry := pendingCase(1, "ENTRY", "A")
	work := pendingCase(2, "WORK", "A")
	work.Stage = "EFFECTIVE"
	checkPair(t, entry, work, true)
	roster := pendingCase(3, "ROSTER", "A")
	checkPair(t, roster, work, true)
	roster.SameNumber = true
	checkPair(t, roster, work, false)
	// 已确认的历史在前一日结束，允许重新入职。
	work.Period = orgfacts.Period{From: "2020-01-01", Until: entry.Period.From}
	checkPair(t, entry, work, false)
	work.Period.Until = "2026-12-24"
	checkPair(t, entry, work, true)
}

// TestPER0033States 退回异动让路，未办完的入职仍在，未明和受阻继续拦。
func TestPER0033States(t *testing.T) {
	row := pendingCase(1, "ENTRY", "A")
	other := pendingCase(2, "ENTRY", "B")
	for _, stage := range []string{"RETURNED", "WITHDRAWN", "BLOCKED", "UNKNOWN", "APPROVED", "ISSUED", "CLOSED", "DRAFT"} {
		row.Stage = stage
		checkPair(t, row, other, stage != "CLOSED" && stage != "DRAFT")
		exit := pendingCase(3, "EXIT", "A")
		exit.Stage = stage
		checkPair(t, exit, pendingCase(4, "EXIT", "A"), stage == "BLOCKED" || stage == "UNKNOWN" || stage == "APPROVED")
	}
}
