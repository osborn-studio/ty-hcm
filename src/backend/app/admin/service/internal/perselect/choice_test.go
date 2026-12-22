package perselect

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// TestPERImportApplyChooseDefaultSorted 验证默认整批必须全部合格并按组键排序。
func TestPERImportApplyChooseDefaultSorted(t *testing.T) {
	groups := []Choice{{Key: "group-b", State: "ELIGIBLE"}, {Key: "group-a", State: "ELIGIBLE"}}
	got, err := Choose(groups, nil)
	if err != nil {
		t.Fatalf("默认整批返回错误: %v", err)
	}
	want := []string{"group-a", "group-b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("默认整批结果=%v，期望=%v", got, want)
	}
}

// TestPERImportApplyChooseExplicitOnly 验证明确选择不带入未选组且允许未选组失败。
func TestPERImportApplyChooseExplicitOnly(t *testing.T) {
	groups := []Choice{{Key: "组丙", State: "FAILED"}, {Key: "group-b", State: "ELIGIBLE"}, {Key: "group-a", State: "ELIGIBLE"}}
	got, err := Choose(groups, []string{"group-b", "group-a"})
	if err != nil {
		t.Fatalf("明确选择返回错误: %v", err)
	}
	want := []string{"group-a", "group-b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("明确选择结果=%v，期望=%v", got, want)
	}
}

// badSelection 表示缺失或未获准的选择。
type badSelection struct {
	name     string
	groups   []Choice
	selected []string
}

// TestPERImportApplyChooseRejectsInvalidInput 验证组键、选择、组和状态的边界校验。
func TestPERImportApplyChooseRejectsInvalidInput(t *testing.T) {
	cases := []badSelection{
		{name: "无组", selected: nil},
		{name: "空组键", groups: []Choice{{Key: "", State: "ELIGIBLE"}}},
		{name: "重复组键", groups: []Choice{{Key: "组甲", State: "ELIGIBLE"}, {Key: "组甲", State: "ELIGIBLE"}}},
		// 明确选择必须引用已有且合格的唯一组。
		{name: "空选择", groups: []Choice{{Key: "组甲", State: "ELIGIBLE"}}, selected: []string{""}},
		{name: "重复选择", groups: []Choice{{Key: "组甲", State: "ELIGIBLE"}}, selected: []string{"组甲", "组甲"}},
		{name: "未知选择", groups: []Choice{{Key: "组甲", State: "ELIGIBLE"}}, selected: []string{"组乙"}},
		{name: "非法状态", groups: []Choice{{Key: "组甲", State: "UNKNOWN"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := Choose(tc.groups, tc.selected); err == nil {
				t.Fatalf("非法输入返回结果=%v，期望错误", got)
			}
		})
	}
}

// TestPERImportApplyChooseRejectsNonEligibleDefault 验证默认整批不接受任何非合格组。
func TestPERImportApplyChooseRejectsNonEligibleDefault(t *testing.T) {
	states := []string{"PENDING", "SELECTED", "ACCEPTED", "FAILED", "APPLIED"}
	for _, state := range states {
		t.Run(state, func(t *testing.T) {
			groups := []Choice{{Key: "组甲", State: state}}
			if got, err := Choose(groups, nil); err == nil {
				t.Fatalf("状态%s返回结果=%v，期望错误", state, got)
			}
		})
	}
}

// TestPERImportApplyChooseRejectsNonEligibleSelection 验证明确选择不能选择非合格组。
func TestPERImportApplyChooseRejectsNonEligibleSelection(t *testing.T) {
	groups := []Choice{{Key: "组甲", State: "FAILED"}, {Key: "组乙", State: "ELIGIBLE"}}
	if got, err := Choose(groups, []string{"组甲"}); err == nil {
		t.Fatalf("选择失败组返回结果=%v，期望错误", got)
	}
}

// TestPERImportApplyChooseRejectsOversizedBatch 验证组总数不能超过一万。
func TestPERImportApplyChooseRejectsOversizedBatch(t *testing.T) {
	groups := make([]Choice, 10001)
	for i := range groups {
		groups[i] = Choice{Key: "组" + strconv.Itoa(i), State: "ELIGIBLE"}
	}
	if got, err := Choose(groups, nil); err == nil {
		t.Fatalf("超大批量返回结果长度=%d，期望错误", len(got))
	}
}

// TestPERImportApplyChoosePreservesInputs 验证选组不会改写调用方输入。
func TestPERImportApplyChoosePreservesInputs(t *testing.T) {
	groups := []Choice{{Key: "组乙", State: "ELIGIBLE"}, {Key: "组甲", State: "ELIGIBLE"}}
	selected := []string{"组乙", "组甲"}
	groupsBefore := append([]Choice(nil), groups...)
	selectedBefore := append([]string(nil), selected...)
	if _, err := Choose(groups, selected); err != nil {
		t.Fatalf("保留输入用例返回错误: %v", err)
	}
	if !reflect.DeepEqual(groups, groupsBefore) || !reflect.DeepEqual(selected, selectedBefore) {
		t.Fatalf("输入被改写: 组=%v，选择=%v", groups, selected)
	}
}

// TestPERImportApplyReplayAcceptedStates 验证合法摘要一致时仅重放已受理状态。
func TestPERImportApplyReplayAcceptedStates(t *testing.T) {
	digest := strings.Repeat("a", 64)
	for _, state := range []string{"SELECTED", "ACCEPTED", "FAILED", "APPLIED"} {
		t.Run(state, func(t *testing.T) {
			got, err := Replay(digest, digest, state)
			if err != nil || got != state {
				t.Fatalf("重放结果=%q，错误=%v，期望原状态", got, err)
			}
		})
	}
}

// badReplay 无法依据既有状态确认的请求。
type badReplay struct{ name, saved, actual, state string }

// TestPERImportApplyReplayRejectsInvalidInput 验证摘要不一致、摘要非法及状态非法均拒绝。
func TestPERImportApplyReplayRejectsInvalidInput(t *testing.T) {
	digest := strings.Repeat("a", 64)
	cases := []badReplay{
		{name: "摘要不一致", saved: digest, actual: strings.Repeat("b", 64), state: "SELECTED"},
		{name: "摘要过短", saved: "abc", actual: "abc", state: "SELECTED"},
		{name: "摘要大写", saved: strings.Repeat("A", 64), actual: strings.Repeat("A", 64), state: "SELECTED"},
		{name: "摘要非十六进制", saved: strings.Repeat("g", 64), actual: strings.Repeat("g", 64), state: "SELECTED"},
		// 未受理的状态不能回放。
		{name: "待核状态", saved: digest, actual: digest, state: "PENDING"},
		{name: "合格状态", saved: digest, actual: digest, state: "ELIGIBLE"},
		{name: "未知状态", saved: digest, actual: digest, state: "UNKNOWN"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Replay(tc.saved, tc.actual, tc.state)
			if err == nil || got != "" {
				t.Fatalf("非法重放结果=%q，错误=%v，期望拒绝", got, err)
			}
		})
	}
}

// TestPERImportApplyReplayErrorHidesInputs 验证重放错误不会泄露任何输入内容。
func TestPERImportApplyReplayErrorHidesInputs(t *testing.T) {
	saved := strings.Repeat("c", 64)
	actual := strings.Repeat("d", 64)
	state := "敏感状态"
	_, err := Replay(saved, actual, state)
	if err == nil {
		t.Fatal("非法重放未返回错误")
	}
	for _, input := range []string{saved, actual, state} {
		if strings.Contains(err.Error(), input) {
			t.Fatalf("错误泄露输入内容: %v", err)
		}
	}
}
