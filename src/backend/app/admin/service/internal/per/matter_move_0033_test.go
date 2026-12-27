// 在办异动逐岗核对工资、派出和兼岗变动的实际影响期。
package per

import "testing"

// TestPER0033MoveMatrix 逐项对调同类异动、跨公司和离职的提交顺序。
func TestPER0033MoveMatrix(t *testing.T) {
	for _, kind := range []string{"MOVE", "PROMOTE", "TYPE", "ADD_PART", "END_PART", "SUPPORT", "END_SUPPORT", "PAY", "PROBATION", "TRANSFER"} {
		a, b := pendingCase(1, kind, "A"), pendingCase(2, kind, "A")
		// 跨公司填真实目标，支援必须给出止日。
		if kind == "TRANSFER" {
			a.Target, b.Target = "B", "C"
		}
		if kind == "SUPPORT" {
			a.Period.Until, b.Period.Until = "2026-12-28", "2026-12-28"
		}
		checkPair(t, a, b, true)
		// 再交换异动与离职的在办先后。
		for _, exit := range []string{"EXIT", "EXIT_DATE", "RESTORE"} {
			checkPair(t, a, pendingCase(3, exit, "A"), true)
			checkPair(t, a, pendingCase(3, exit, "D"), false)
		}
	}
}

// TestPER0033Primary 调岗、晋升及变类型彼此互斥。
func TestPER0033Primary(t *testing.T) {
	for _, left := range []string{"MOVE", "PROMOTE", "TYPE"} {
		for _, right := range []string{"MOVE", "PROMOTE", "TYPE"} {
			checkPair(t, pendingCase(1, left, "A"), pendingCase(2, right, "A"), true)
		}
	}
}

// TestPER0033TypePeriod 同日交集、追溯已结束的兼岗与下一变更边界。
func TestPER0033TypePeriod(t *testing.T) {
	change := pendingCase(1, "TYPE", "A")
	change.Period.Until = "2026-12-27"
	for _, kind := range []string{"ADD_PART", "END_PART"} {
		part := pendingCase(2, kind, "A")
		part.Period.From = "2026-12-20"
		part.Period.Until = "2026-12-23"
		checkPair(t, change, part, false)
		// 越过边界一天即有交集。
		part.Period.Until = "2026-12-24"
		checkPair(t, change, part, true)
		part.Period.From, part.Period.Until = "2026-12-27", ""
		checkPair(t, change, part, false)
		checkPair(t, pendingCase(3, "MOVE", "A"), part, false)
	}
}

// TestPER0033Salary 同单位调公司仍与原调薪互斥，单改金额不切支援。
func TestPER0033Salary(t *testing.T) {
	pay, transfer := pendingCase(1, "PAY", "A"), pendingCase(2, "TRANSFER", "A")
	transfer.Target = "B"
	checkPair(t, pay, transfer, true)
	move := pendingCase(3, "MOVE", "A")
	checkPair(t, pay, move, false)
	move.GroupChange = true
	checkPair(t, pay, move, true)
	move.GroupChange, move.UnitChange = false, true
	checkPair(t, pay, move, true)
	// 生效完毕不再拦调薪或合并。
	move.Stage = "EFFECTIVE"
	checkPair(t, pay, move, false)
	merge := pendingCase(4, "MERGE", "A")
	merge.Other = "Z"
	checkPair(t, merge, pendingWork(), false)
}

// pendingWork 提供已生效工作，不应被当成一张在办异动。
func pendingWork() Matter {
	work := pendingCase(6, "WORK", "A")
	work.Stage = "EFFECTIVE"
	return work
}

// TestPER0033Support 在办或实际期间相交皆拦，实际支援不挡离职。
func TestPER0033Support(t *testing.T) {
	support := pendingCase(1, "SUPPORT", "A")
	support.Period.Until = "2026-12-26"
	for _, kind := range []string{"MOVE", "PROMOTE", "TYPE", "TRANSFER", "PAY", "END_PART"} {
		move := pendingCase(2, kind, "A")
		if kind == "TRANSFER" {
			move.Target = "B"
		}
		// 结束支援父段和切换工资组都要核交集。
		move.CutsParent = kind == "END_PART"
		move.GroupChange = kind == "PAY"
		checkSupportPeriod(t, support, move)
	}
	checkPair(t, support, pendingCase(3, "PAY", "A"), false)
	support.Stage = "EFFECTIVE"
	checkPair(t, support, pendingCase(4, "EXIT", "A"), false)
	checkPair(t, support, pendingCase(5, "END_PART", "A"), false)
}

// checkSupportPeriod 在办时不能用未来生效日绕过，已生效时只查实际交集。
func checkSupportPeriod(t *testing.T, support, move Matter) {
	t.Helper()
	checkPair(t, support, move, true)
	move.Period.From = support.Period.Until
	checkPair(t, support, move, true)
	support.Stage = "EFFECTIVE"
	checkPair(t, support, move, false)
	move.Period.From = "2026-12-25"
	checkPair(t, support, move, true)
}

// TestPER0033TypeLimit 追溯到下一已生效类型，不能覆盖预约或同日生效事实。
func TestPER0033TypeLimit(t *testing.T) {
	work := pendingWork()
	work.Period.From = "2026-01-01"
	later := pendingCase(2, "TYPE", "A")
	later.Period.From, later.Stage = "2026-12-28", "EFFECTIVE"
	p, err := TypeChangePeriod(work.Period, "2026-12-23", []Matter{later})
	if err != nil || p.From != "2026-12-23" || p.Until != "2026-12-28" {
		t.Fatal(p, err)
	}
	// 同天禁止重复。
	if _, err = TypeChangePeriod(work.Period, "2026-12-28", []Matter{later}); err == nil {
		t.Fatal("覆盖同日生效")
	}
	later.Stage = "APPROVED"
	if _, err = TypeChangePeriod(work.Period, "2026-12-23", []Matter{later}); err == nil {
		t.Fatal("覆盖预约")
	}
	checkTypeEnd(t, later, work)
}

// checkTypeEnd 已退回不再占位，雇佣截止限制尾段。
func checkTypeEnd(t *testing.T, later, work Matter) {
	t.Helper()
	later.Stage, work.Period.Until = "RETURNED", "2026-12-30"
	if p, err := TypeChangePeriod(work.Period, "2026-12-23", []Matter{later}); err != nil || p.Until != work.Period.Until {
		t.Fatal(p, err)
	}
}

// TestPER0033SupportParent 只结束派出兼岗的同一段才切断支援。
func TestPER0033SupportParent(t *testing.T) {
	support, stop := pendingCase(1, "SUPPORT", "A"), pendingCase(2, "END_PART", "A")
	support.Period.Until = "2026-12-30"
	support.ParentSegment, stop.Segment = "P", "Q"
	checkPair(t, support, stop, false)
	stop.Segment = "P"
	checkPair(t, support, stop, true)
}
