// orgcompare 包测试目录候选核对的身份、差异、排序和输入校验规则。
package orgcompare

import (
	"reflect"
	"strings"
	"testing"
)

// rejectionCase 描述一组应被拒绝的目录输入。
type rejectionCase struct {
	// name 是用例名称。
	name string
	// previous 是旧目录候选。
	previous []Candidate
	// current 是新目录候选。
	current []Candidate
}

// candidate 构造字段完整且名称相同的目录候选。
func candidate(id uint32, code string) Candidate {
	return Candidate{ID: id, Code: code, Name: "同名门店", Path: "/根/同名门店"}
}

// assertCompareResult 核对成功结果及其完整差异内容。
func assertCompareResult(t *testing.T, previous, current []Candidate, want []Difference) {
	t.Helper()
	// 执行真实公开入口。
	differences, err := Compare(previous, current)
	// 合法输入不得返回错误。
	if err != nil {
		t.Fatalf("期望无错误，实际为 %v", err)
	}
	// 完整核对差异类型、顺序和前后快照。
	if !reflect.DeepEqual(differences, want) {
		t.Fatalf("差异不符：期望 %#v，实际 %#v", want, differences)
	}
}

// assertRejected 核对非法输入没有错误以外的返回值。
func assertRejected(t *testing.T, name string, previous, current []Candidate) {
	t.Helper()
	// 执行对比以触发输入校验。
	differences, err := Compare(previous, current)
	// 非法输入必须返回错误。
	if err == nil {
		t.Fatalf("%s：期望错误，实际无错误", name)
	}
	// 非法输入不得返回部分差异。
	if differences != nil {
		t.Fatalf("%s：期望空差异，实际为 %#v", name, differences)
	}
}

// TestCompareDistinguishesSameNameCandidates 验证同名多店仍按稳定 ID 对比。
func TestCompareDistinguishesSameNameCandidates(t *testing.T) {
	first := candidate(1, "A")
	second := candidate(2, "B")
	third := candidate(3, "C")
	// 构造同名门店的删除和新增，避免按名称误合并。
	want := []Difference{
		{ID: 1, Kind: "REMOVED", Before: first},
		{ID: 3, Kind: "ADDED", After: third},
	}
	assertCompareResult(t, []Candidate{second, first}, []Candidate{third, second}, want)
}

// TestCompareReportsRenameAndReparent 验证同一 ID 的改名和改隶生成变更。
func TestCompareReportsRenameAndReparent(t *testing.T) {
	before := candidate(7, "S007")
	after := before
	after.Name = "调整后门店"
	after.Path = "/根/新上级/调整后门店"
	// 变更必须同时保留调整前后的完整候选。
	want := []Difference{{ID: 7, Kind: "CHANGED", Before: before, After: after}}
	assertCompareResult(t, []Candidate{before}, []Candidate{after}, want)
}

// TestCompareDoesNotMergeSameCodeAcrossSides 验证跨侧同编码不同 ID 不合并。
func TestCompareDoesNotMergeSameCodeAcrossSides(t *testing.T) {
	before := candidate(4, "SHARED")
	after := candidate(9, "SHARED")
	// 相同编码属于不同身份时，应分别报告删除和新增。
	want := []Difference{
		{ID: 4, Kind: "REMOVED", Before: before},
		{ID: 9, Kind: "ADDED", After: after},
	}
	assertCompareResult(t, []Candidate{before}, []Candidate{after}, want)
}

// TestCompareUnchangedInput 验证无差异结果且不修改调用方输入。
func TestCompareUnchangedInput(t *testing.T) {
	previous := []Candidate{candidate(2, "B"), candidate(1, "A")}
	current := []Candidate{candidate(1, "A"), candidate(2, "B")}
	previousCopy := append([]Candidate(nil), previous...)
	currentCopy := append([]Candidate(nil), current...)
	// 相同身份和字段在不同顺序下不应产生差异。
	differences, err := Compare(previous, current)
	if err != nil || len(differences) != 0 {
		t.Fatalf("期望无差异且无错误，实际差异=%#v，错误=%v", differences, err)
	}
	// 对比过程不得排序或改写原输入切片。
	if !reflect.DeepEqual(previous, previousCopy) || !reflect.DeepEqual(current, currentCopy) {
		t.Fatalf("输入被修改：旧目录=%#v，新目录=%#v", previous, current)
	}
}

// TestCompareSortsDifferencesDeterministically 验证重复执行均按 ID 升序。
func TestCompareSortsDifferencesDeterministically(t *testing.T) {
	beforeChanged := candidate(20, "T20")
	afterChanged := beforeChanged
	afterChanged.Name = "调整后"
	removed := candidate(30, "T30")
	added := candidate(10, "T10")
	// 结果顺序必须与映射遍历顺序无关。
	want := []Difference{
		{ID: 10, Kind: "ADDED", After: added},
		{ID: 20, Kind: "CHANGED", Before: beforeChanged, After: afterChanged},
		{ID: 30, Kind: "REMOVED", Before: removed},
	}
	for index := 0; index < 20; index++ {
		assertCompareResult(t, []Candidate{removed, beforeChanged}, []Candidate{afterChanged, added}, want)
	}
}

// TestCompareRejectsZeroAndDuplicateIdentities 验证零 ID、重复 ID 和重复编码均被拒绝。
func TestCompareRejectsZeroAndDuplicateIdentities(t *testing.T) {
	tests := []rejectionCase{
		{name: "旧目录零ID", previous: []Candidate{{Code: "ZERO", Name: "门店", Path: "/门店"}}},
		{name: "新目录零ID", current: []Candidate{{Code: "ZERO", Name: "门店", Path: "/门店"}}},
		{name: "旧目录重复ID", previous: []Candidate{candidate(1, "A"), candidate(1, "B")}},
		{name: "新目录重复ID", current: []Candidate{candidate(1, "A"), candidate(1, "B")}},
		{name: "旧目录重复编码", previous: []Candidate{candidate(1, "SAME"), candidate(2, "SAME")}},
		{name: "新目录重复编码", current: []Candidate{candidate(1, "SAME"), candidate(2, "SAME")}},
	}
	// 逐条核对身份和同侧编码约束。
	for _, test := range tests {
		assertRejected(t, test.name, test.previous, test.current)
	}
}

// TestCompareRejectsEmptyAndBlankFields 验证名称、编码和路径不得为空或全空白。
func TestCompareRejectsEmptyAndBlankFields(t *testing.T) {
	tests := []rejectionCase{
		{name: "空编码", previous: []Candidate{{ID: 1, Name: "门店", Path: "/门店"}}},
		{name: "空名称", current: []Candidate{{ID: 1, Code: "A", Path: "/门店"}}},
		{name: "空路径", previous: []Candidate{{ID: 1, Code: "A", Name: "门店"}}},
		{name: "空白编码", current: []Candidate{{ID: 1, Code: " \t", Name: "门店", Path: "/门店"}}},
		{name: "空白名称", previous: []Candidate{{ID: 1, Code: "A", Name: "　", Path: "/门店"}}},
		{name: "空白路径", current: []Candidate{{ID: 1, Code: "A", Name: "门店", Path: "\n\t"}}},
	}
	// 两侧的空字段和全空白字段均不得通过。
	for _, test := range tests {
		assertRejected(t, test.name, test.previous, test.current)
	}
}

// TestCompareRejectsSurroundingWhitespace 验证名称、编码和路径不得含首尾空格。
func TestCompareRejectsSurroundingWhitespace(t *testing.T) {
	tests := []rejectionCase{
		{name: "编码前空格", previous: []Candidate{{ID: 1, Code: " A", Name: "门店", Path: "/门店"}}},
		{name: "编码后空格", current: []Candidate{{ID: 1, Code: "A ", Name: "门店", Path: "/门店"}}},
		{name: "名称前空格", current: []Candidate{{ID: 1, Code: "A", Name: " 门店", Path: "/门店"}}},
		{name: "名称后空格", previous: []Candidate{{ID: 1, Code: "A", Name: "门店 ", Path: "/门店"}}},
		{name: "路径前空格", previous: []Candidate{{ID: 1, Code: "A", Name: "门店", Path: " /门店"}}},
		{name: "路径后空格", current: []Candidate{{ID: 1, Code: "A", Name: "门店", Path: "/门店 "}}},
	}
	// 逐条核对三个文本字段的首尾空白约束。
	for _, test := range tests {
		assertRejected(t, test.name, test.previous, test.current)
	}
}

// TestCompareSanitizesErrorsAndOmitsPartialResults 验证错误脱敏且失败时无部分结果。
func TestCompareSanitizesErrorsAndOmitsPartialResults(t *testing.T) {
	secret := Candidate{ID: 4294967295, Code: "保密编码 ", Name: "保密名称", Path: "/保密路径"}
	// 新目录先放置可新增项，再放非法项，确保实现不会提前返回差异。
	differences, err := Compare([]Candidate{candidate(1, "OLD")}, []Candidate{candidate(2, "NEW"), secret})
	if err == nil || differences != nil {
		t.Fatalf("期望仅有错误，实际差异=%#v，错误=%v", differences, err)
	}
	// 错误文本不得包含任何原始标识或敏感字段。
	for _, value := range []string{"4294967295", secret.Code, secret.Name, secret.Path} {
		if strings.Contains(err.Error(), value) {
			t.Fatalf("错误泄露原输入：%v", err)
		}
	}
}
