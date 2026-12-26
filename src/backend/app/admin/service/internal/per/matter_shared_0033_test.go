// 合拆和共用资料按企业内双方档案判断，重识别须返回该人的名单组。
package per

import (
	"errors"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0033Shared 合拆查两根，共用修改只在送审及之后挡入职。
func TestPER0033Shared(t *testing.T) {
	merge := pendingCase(1, "MERGE", "A")
	merge.Subject, merge.Other = "B", "A"
	for _, kind := range []string{"ENTRY", "ENTRY_DATE", "EXIT", "EXIT_DATE", "RESTORE", "PROFILE", "ROSTER", "MOVE", "PAY"} {
		checkPair(t, merge, pendingCase(2, kind, "C"), true)
		merge.Kind = "SPLIT"
		checkPair(t, merge, pendingCase(2, kind, "C"), true)
		merge.Kind = "MERGE"
	}
	// 手机、证件和卡统一按共用修改处理。
	profile := pendingCase(3, "PROFILE", "A")
	for _, kind := range []string{"ENTRY", "PROFILE", "ROSTER"} {
		checkPair(t, profile, pendingCase(4, kind, "B"), true)
	}
	entry := pendingCase(4, "ENTRY", "B")
	entry.Stage = "ISSUED"
	checkPair(t, entry, profile, false)
}

// TestPER0033RecoveryPriority 外公司恢复影响已送审入职时只拦恢复，先恢复要求重核。
func TestPER0033RecoveryPriority(t *testing.T) {
	entry, restore := pendingCase(1, "ENTRY", "A"), pendingCase(2, "RESTORE", "B")
	restore.ChangesShared = true
	if _, err := CheckMatters(restore, []Matter{entry}); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("放过影响在审入职的恢复")
	}
	if _, err := CheckMatters(entry, []Matter{restore}); err != nil {
		t.Fatal("反向挡住入职")
	}
	// 恢复已完成，入职按现状重新核对。
	restore.Stage = "EFFECTIVE"
	if r, err := CheckMatters(entry, []Matter{restore}); err != nil || !r.Recheck {
		t.Fatal("漏核共用资料", err)
	}
}

// TestPER0033LateMatch 后认出同人，入职优先退该人整组，其他人不受影响。
func TestPER0033LateMatch(t *testing.T) {
	entry, roster := pendingCase(1, "ENTRY", "A"), pendingCase(2, "ROSTER", "B")
	roster.LateMatch = true
	unrelated := roster
	unrelated.Subject, unrelated.ID = "C", 3
	hit, err := CheckMatters(entry, []Matter{roster, unrelated, roster})
	if err != nil || !slices.Equal(hit.ReturnGroups, []int64{2}) {
		t.Fatalf("误退名单 %+v %v", hit, err)
	}
	// 已写入名单依现状重核，未明先回查，不能假设可退。
	roster.Stage = "UNKNOWN"
	checkPair(t, entry, roster, true)
	roster.Stage = "EFFECTIVE"
	if r, err := CheckMatters(entry, []Matter{roster}); err != nil || !r.Recheck || len(r.ReturnGroups) > 0 {
		t.Fatal("误退已办成名单", r, err)
	}
}

// TestPER0033Linked 仅排除受理的原单，关联改动之间仍冲突，未知不解锁。
func TestPER0033Linked(t *testing.T) {
	exit, change := pendingCase(1, "EXIT", "A"), pendingCase(2, "EXIT_DATE", "A")
	change.Parent = exit.ID
	checkPair(t, exit, change, false)
	other := pendingCase(3, "EXIT_REPLACE", "A")
	other.Parent = exit.ID
	checkPair(t, change, other, true)
	exit.Stage = "UNKNOWN"
	checkPair(t, exit, change, true)
	// 非本人可见范围只返回冲突类别。
	exit.Visible = false
	if r, err := CheckMatters(change, []Matter{exit}); !errors.Is(err, orgfacts.ErrConflict) || r.CaseID != 0 || r.Day != "" {
		t.Fatal("越权暴露冲突")
	}
}

// TestPER0033RelatedActions 调整排除自己的原单但不能排除其他在办操作。
func TestPER0033RelatedActions(t *testing.T) {
	entry, change := pendingCase(1, "ENTRY", "A"), pendingCase(2, "ENTRY_DATE", "A")
	change.Parent = entry.ID
	checkPair(t, entry, change, false)
	for _, kind := range []string{"ENTRY_EXEC", "ENTRY_CLOSE", "ENTRY_RESUME", "ENTRY_DATE"} {
		action := pendingCase(3, kind, "A")
		action.Parent = entry.ID
		checkPair(t, change, action, true)
	}
	entry.Stage = "UNKNOWN"
	checkPair(t, entry, change, true)
}

// TestPER0033Finished 名单或恢复已办成后按实际工作核对，不再用原流程长期挡单。
func TestPER0033Finished(t *testing.T) {
	entry := pendingCase(1, "ENTRY", "A")
	for _, kind := range []string{"RESTORE", "ROSTER"} {
		done := pendingCase(2, kind, "A")
		done.Stage = "EFFECTIVE"
		checkPair(t, entry, done, false)
		checkPair(t, pendingCase(3, "PROFILE", "A"), done, false)
		// 写入后的实际在职不能被忽略。
		work := pendingCase(4, "WORK", "A")
		work.Stage = "EFFECTIVE"
		if _, err := CheckMatters(entry, []Matter{done, work}); !errors.Is(err, orgfacts.ErrConflict) {
			t.Fatal("漏核已生效的同公司工作")
		}
	}
}

// TestPER0033HiddenGroup 已归根但无权查看的名单组不能进入对外结果。
func TestPER0033HiddenGroup(t *testing.T) {
	entry, group := pendingCase(1, "ENTRY", "A"), pendingCase(2, "ROSTER", "B")
	group.LateMatch, group.Visible = true, false
	hit, err := CheckMatters(entry, []Matter{group, group})
	if err != nil || len(hit.ReturnGroups) > 0 || hit.CaseID != 0 || hit.Day != "" {
		t.Fatal("透露名单组号", hit, err)
	}
}

// TestPER0033InternalGroup 内部按整组执行，公开结果只保留可见部分，冲突时不执行半份。
func TestPER0033InternalGroup(t *testing.T) {
	entry, group := pendingCase(1, "ENTRY", "A"), pendingCase(2, "ROSTER", "B")
	group.LateMatch, group.Visible = true, false
	visible := group
	visible.ID, visible.Visible = 3, true
	rows := []Matter{group, visible, group}
	hit, actions, err := PlanMatterReturns(entry, rows)
	if err != nil || !slices.Equal(hit.ReturnGroups, []int64{3}) || !slices.Equal(actions, []int64{2, 3}) {
		t.Fatal("内外名单未分开", hit, actions, err)
	}
	// 后续发现其他冲突，整组动作全部撤销。
	_, actions, err = PlanMatterReturns(entry, append(rows, pendingCase(5, "ENTRY", "A")))
	if err == nil || len(actions) != 0 {
		t.Fatal("仍下达部分退组", actions, err)
	}
}
