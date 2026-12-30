// 离职更正后按最新生效结果区分原单历史和实际截止。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// correctedExit5 真实发号、停权、确认和当前授权，交接查看单独授予。
func correctedExit5(t *testing.T) (*formalExit52, object) {
	t.Helper()
	return prepareCorrection5(t, false)
}

// prepareCorrection5 仅退撤场景在推进业务日之前单独授予退撤资格。
func prepareCorrection5(t *testing.T, inactive bool) (*formalExit52, object) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: restoreCatalog5})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	for _, action := range []string{"restore_exit", "handle"} {
		a.grant52(t, x.maker.User.UserID, action)
	}
	for _, action := range []string{"restore_exit_approve", "confirm_exit"} {
		a.grant52(t, x.account, action)
	}
	// 管理会话仍有效时完成授权，办理时另验各自的十日业务授权。
	if inactive {
		a.grant52(t, a.maker.User.UserID, "exit_withdraw")
		a.grant52(t, a.account, "exit_return")
	}
	a.issue52(t)
	return a, a.confirm51(t)
}

// TestPERPage0005RevokeExit 撤销前仍按原确认，撤销后只剩历史和交接。
func TestPERPage0005RevokeExit(t *testing.T) {
	a, done := correctedExit5(t)
	stale := pendingAction(t, a.reader, correction53(done, ""))
	original := pageList1(t, a.reader, "exits", object{"tab": "已离职"})
	require.Contains(t, original["actions"], "RESTORE_EXIT")
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	pending := pageList1(t, a.reader, "exits", object{"tab": "已离职"})
	require.Equal(t, original["purgeHold"], pending["purgeHold"])
	require.Equal(t, original["purgeOn"], pending["purgeOn"])
	require.NotContains(t, pending["actions"], "RESTORE_EXIT")
	// 已经封存的原工作截止不再参与当前清除计算。
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	row := pageList1(t, a.reader, "exits", object{})
	closedExitRow5(t, row, "离职已撤销，已恢复在职")
	checkNoExit5(t, a.reader, done, stale)
}

// checkNoExit5 旧单号即便直接构造新请求也不能再次更正。
func checkNoExit5(t *testing.T, f *fixture, done, stale object) {
	t.Helper()
	out := f.call(t, "enterprise-personnel/exits/list", object{"tab": "已离职"}, 200)
	require.Equal(t, "0", out["total"])
	require.Empty(t, out["items"])
	f.call(t, approvalPath+"preview", correction53(done, ""), 409)
	f.call(t, approvalPath+"change", stale, 409)
}

// closedExitRow5 历史单不再确认、不再更正，交接说明仍由原权限控制。
func closedExitRow5(t *testing.T, row object, situation string) {
	t.Helper()
	require.Equal(t, "已取消", row["progress"])
	require.Equal(t, "已取消", row["tab"])
	require.Equal(t, situation, row["situation"])
	require.ElementsMatch(t, []string{"VIEW", "FOLLOWUP"}, row["actions"])
	require.NotContains(t, row, "purgeOn")
	require.NotContains(t, row, "purgeHold")
}

// TestPERPage0005PostponeExit 延后到未来会新立待离职单。
func TestPERPage0005PostponeExit(t *testing.T) {
	a, done := correctedExit5(t)
	stale := pendingAction(t, a.reader, correction53(done, ""))
	last := a.last.AddDate(0, 0, 3).Format(time.DateOnly)
	sent := approvalConfirm(t, a.reader, correction53(done, last))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 两份单据分别进入自己的页签，不能从原单再次更正。
	out := a.reader.call(t, "enterprise-personnel/exits/list", object{"tab": "已取消"}, 200)
	require.Equal(t, "1", out["total"])
	old := out["items"].([]any)[0].(object)
	require.Equal(t, done["caseId"], old["caseId"])
	closedExitRow5(t, old, "离职日期已延后到"+last+"，请到新的待离职单办理")
	current := a.reader.call(t, "enterprise-personnel/exits/list", object{"tab": "待离职"}, 200)
	require.Equal(t, "1", current["total"])
	row := current["items"].([]any)[0].(object)
	require.Equal(t, last, row["effectiveOn"])
	require.NotEqual(t, done["caseId"], row["caseId"])
	require.Contains(t, row["actions"], "RESCHEDULE_EXIT")
	checkNoExit5(t, a.reader, done, stale)
}

// TestPERPage0005PastExit 补回历史不恢复在职，仍可按更新后的截止继续更正。
func TestPERPage0005PastExit(t *testing.T) {
	a, done := correctedExit5(t)
	a.choose0037(t, a.last.AddDate(0, 0, 3).Format(time.DateOnly))
	last := a.last.AddDate(0, 0, 1).Format(time.DateOnly)
	sent := approvalConfirm(t, a.reader, correction53(done, last))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	row := pageList1(t, a.reader, "exits", object{"tab": "已离职"})
	require.Equal(t, last, row["effectiveOn"])
	// 只补历史时应按新截止筛选，不能仍用送审前的末日。
	filtered := pageList1(t, a.reader, "exits", object{"from": last, "to": last})
	require.Equal(t, row["caseId"], filtered["caseId"])
	require.Contains(t, row["actions"], "RESTORE_EXIT")
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 200)
}

// restoreCatalog5 另授离职退回权限，原测试目录已含撤回。
func restoreCatalog5(items []object) []object {
	rows := followupHandleExtend(pageExitCatalog1(items))
	return addReplacementReturn0054(rows)[:len(rows)+1]
}

// TestPERPage0005InactiveCorrection 退回和撤回都不应停止原截止的计时。
func TestPERPage0005InactiveCorrection(t *testing.T) {
	a, done := prepareCorrection5(t, true)
	origin := pageList1(t, a.reader, "exits", object{"tab": "已离职"})
	for _, op := range []string{"WITHDRAW", "RETURN"} {
		sent := approvalConfirm(t, a.reader, correction53(done, ""))
		q := approvalAction(sent, op)
		f := a.reader
		// 只有独立审批人可以退回。
		if op == "RETURN" {
			f = a.checker
			q["reason"] = "保留原确认结果"
		}
		approvalConfirm(t, f, q)
		row := pageList1(t, a.reader, "exits", object{"tab": "已离职"})
		require.Equal(t, origin["purgeHold"], row["purgeHold"])
		require.Equal(t, origin["purgeOn"], row["purgeOn"])
		require.Contains(t, row["actions"], "RESTORE_EXIT")
	}
}
