// Package per 提供人员可信匹配与重名分类的领域纯函数。
package per

import "slices"

// ClassifyMatch 根据强弱证据返回匹配分类及内部候选。
func ClassifyMatch(strong, weak []int64) (string, []int64) {
	// 任一非正编号都使整组证据失效。
	if hasNonPositive(strong) || hasNonPositive(weak) {
		return "CONFLICT", nil
	}
	// 没有强证据时，全部弱候选都需要人工核对。
	if len(strong) == 0 {
		return classifyWeak(weak)
	}
	candidateID := strong[0]
	// 强弱证据中存在不同人员编号时不可唯一认领。
	if hasDifferent(strong, candidateID) || hasDifferent(weak, candidateID) {
		return "CONFLICT", nil
	}
	return "UNIQUE", []int64{candidateID}
}

// classifyWeak 对没有强证据的弱候选进行分类。
func classifyWeak(weak []int64) (string, []int64) {
	// 弱候选统一升序去重，空集合单独分类。
	candidates := sortedUnique(weak)
	if len(candidates) == 0 {
		return "NONE", nil
	}
	return "CANDIDATES", candidates
}

// hasDifferent 检查集合是否包含指定人员之外的编号。
func hasDifferent(ids []int64, candidateID int64) bool {
	// 重复指向同一人员不构成冲突。
	for _, id := range ids {
		if id != candidateID {
			return true
		}
	}
	return false
}

// hasNonPositive 检查编号集合是否包含零或负数。
func hasNonPositive(ids []int64) bool {
	// 非正编号均不是有效的内部人员候选。
	for _, id := range ids {
		if id <= 0 {
			return true
		}
	}
	return false
}

// sortedUnique 返回输入编号的升序去重复制，保留原输入顺序。
func sortedUnique(ids []int64) []int64 {
	// 空输入统一返回空候选。
	if len(ids) == 0 {
		return nil
	}
	// 复制后排序，避免修改调用方切片。
	result := append([]int64(nil), ids...)
	slices.Sort(result)
	return slices.Compact(result)
}
