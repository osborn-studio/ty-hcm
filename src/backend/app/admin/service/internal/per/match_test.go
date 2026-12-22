// Package per 验证人员可信匹配与重名分类规则。
package per

import (
	"reflect"
	"testing"
)

// perMatchConflictCase 描述一组证据冲突用例。
type perMatchConflictCase struct {
	// 用例名称。
	name string
	// 强标识候选。
	strong []int64
	// 弱标识候选。
	weak []int64
}

// TestPERMatchEmpty 验证没有内部候选时返回 NONE。
func TestPERMatchEmpty(t *testing.T) {
	// 空证据不得产生候选。
	category, candidates := ClassifyMatch(nil, nil)
	if category != "NONE" || candidates != nil {
		t.Fatalf("ClassifyMatch(nil, nil) = (%q, %v), 期望 (NONE, nil)", category, candidates)
	}
}

// TestPERMatchUnique 验证重复强证据及同人弱证据仍可唯一认领。
func TestPERMatchUnique(t *testing.T) {
	// 合成用例覆盖单一、重复及强弱混合的同一人员编号。
	tests := []struct {
		name         string
		strong, weak []int64
	}{
		{name: "单一强证据", strong: []int64{42}},
		{name: "重复强证据", strong: []int64{42, 42, 42}},
		{name: "强弱证据指向同一人", strong: []int64{42, 42}, weak: []int64{42, 42}},
	}
	for _, tt := range tests {
		// 每组的唯一候选都应保留为升序单元素列表。
		t.Run(tt.name, func(t *testing.T) {
			category, candidates := ClassifyMatch(tt.strong, tt.weak)
			if category != "UNIQUE" || !reflect.DeepEqual(candidates, []int64{42}) {
				t.Fatalf("分类结果 = (%q, %v), 期望 (UNIQUE, [42])", category, candidates)
			}
		})
	}
}

// TestPERMatchCandidates 验证弱证据候选及重名候选的排序去重。
func TestPERMatchCandidates(t *testing.T) {
	// 合成编号覆盖单候选、重复候选和重名多候选。
	tests := []struct {
		name       string
		weak, want []int64
	}{
		{name: "单一弱候选", weak: []int64{8}, want: []int64{8}},
		{name: "重复弱候选", weak: []int64{8, 8}, want: []int64{8}},
		{name: "重名多候选乱序", weak: []int64{9, 3, 9, 7, 3}, want: []int64{3, 7, 9}},
	}
	for _, tt := range tests {
		// 所有弱证据均须人工核对，候选按升序去重返回。
		t.Run(tt.name, func(t *testing.T) {
			category, candidates := ClassifyMatch(nil, tt.weak)
			if category != "CANDIDATES" || !reflect.DeepEqual(candidates, tt.want) {
				t.Fatalf("分类结果 = (%q, %v), 期望 (CANDIDATES, %v)", category, candidates, tt.want)
			}
		})
	}
}

// TestPERMatchConflict 验证非法编号及不同人员证据均构成冲突。
func TestPERMatchConflict(t *testing.T) {
	// 合成用例覆盖零、负数、多个强编号及强弱异人。
	tests := []perMatchConflictCase{
		{name: "强证据含零", strong: []int64{0}},
		{name: "弱证据含负数", weak: []int64{7, -1}},
		{name: "多个不同强编号", strong: []int64{7, 9, 7}},
		{name: "强弱证据指向不同人", strong: []int64{7}, weak: []int64{9}},
		{name: "混合证据含非法编号", strong: []int64{7, -7}, weak: []int64{7}},
	}
	for _, tt := range tests {
		// 冲突结果不得泄露任何内部候选。
		t.Run(tt.name, func(t *testing.T) {
			category, candidates := ClassifyMatch(tt.strong, tt.weak)
			if category != "CONFLICT" || candidates != nil {
				t.Fatalf("分类结果 = (%q, %v), 期望 (CONFLICT, nil)", category, candidates)
			}
		})
	}
}

// TestPERMatchInt64Precision 验证大整数编号不会经浮点转换而丢失精度。
func TestPERMatchInt64Precision(t *testing.T) {
	// 两个合成编号均超过 JavaScript 安全整数上限。
	const smaller int64 = 9007199254740993
	const larger int64 = 9007199254740995
	category, candidates := ClassifyMatch(nil, []int64{larger, smaller, larger})
	want := []int64{smaller, larger}
	if category != "CANDIDATES" || !reflect.DeepEqual(candidates, want) {
		t.Fatalf("分类结果 = (%q, %v), 期望 (CANDIDATES, %v)", category, candidates, want)
	}
}

// TestPERMatchMaxInt64 验证 int64 最大值仍是有效正编号。
func TestPERMatchMaxInt64(t *testing.T) {
	// 最大正编号的强弱证据指向同一人时应唯一认领。
	const maxID int64 = 1<<63 - 1
	category, candidates := ClassifyMatch([]int64{maxID}, []int64{maxID})
	if category != "UNIQUE" || !reflect.DeepEqual(candidates, []int64{maxID}) {
		t.Fatalf("分类结果 = (%q, %v), 期望 (UNIQUE, [%d])", category, candidates, maxID)
	}
}

// TestPERMatchInputUnchanged 验证排序及返回结果均不修改输入切片。
func TestPERMatchInputUnchanged(t *testing.T) {
	// 乱序重复输入用于暴露原地排序或切片别名副作用。
	weak := []int64{9, 3, 9, 7}
	original := append([]int64(nil), weak...)
	_, candidates := ClassifyMatch(nil, weak)
	candidates[0] = 100
	if !reflect.DeepEqual(weak, original) {
		t.Fatalf("输入被修改为 %v, 原始值为 %v", weak, original)
	}
}
