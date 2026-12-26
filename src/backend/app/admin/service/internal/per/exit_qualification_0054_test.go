// 核验离职改期批准后失权的跨日边界，恢复后另立修订由新提交人负责。
package per

import "testing"

// TestPER0054RecoveryApproval 原批准已包含恢复，执行拖到新截止后仍要查该次恢复资格。
func TestPER0054RecoveryApproval(t *testing.T) {
	change, progress := pending0052(t, "2026-12-28")
	progress.IncludesRecovery = true
	// 二十七日批准恢复，二十九日续办时只补历史，不能跳过原审批人现权。
	progress.At = tick0052(29)
	check := ExitRecheck{BindingID: 22, Authorized: true, Dates: change0052().Dates}
	if change.CanApply(progress, check) {
		t.Fatal("批准人的恢复资格尚未复核，新截止已过仍不能续办")
	}
	check.RecoveryVerified = true
	if !change.CanApply(progress, check) {
		t.Fatal("原人原绑定恢复并重核通过，应允许补历史")
	}
	// 从未包含恢复的历史改动仍按普通批准处理。
	progress.IncludesRecovery, check.RecoveryVerified = false, false
	if !change.CanApply(progress, check) {
		t.Fatal("纯历史批准不应要求额外恢复核查")
	}
}
