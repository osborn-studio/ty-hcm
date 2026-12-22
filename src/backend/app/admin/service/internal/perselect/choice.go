package perselect

import (
	"errors"
	"sort"
)

const maxChoiceGroups = 10000

var (
	errInvalidChoice = errors.New("选组参数无效")
	errInvalidReplay = errors.New("重放参数无效")
)

// Choice 表示服务器读出的一个关联组及其状态。
type Choice struct {
	// Key 是服务器读出的稳定组键。
	Key string
	// State 是服务器读出的组状态。
	State string
}

// Choose 按默认整批或明确选择返回可受理的组键。
func Choose(groups []Choice, selected []string) ([]string, error) {
	// 先校验完整组快照，避免未选组携带非法数据。
	if err := validateGroups(groups); err != nil {
		return nil, err
	}
	// 空选择表示默认整批，非空选择表示只处理明确组键。
	if len(selected) == 0 {
		return chooseAll(groups)
	}
	return chooseSelected(groups, selected)
}

// validateGroups 校验组数量、组键、状态和组键唯一性。
func validateGroups(groups []Choice) error {
	// 空批次和超大批次均不允许进入选择流程。
	if len(groups) == 0 || len(groups) > maxChoiceGroups {
		return errInvalidChoice
	}
	seen := make(map[string]struct{}, len(groups))
	// 逐组检查服务器快照的完整有效性。
	for _, group := range groups {
		if group.Key == "" || !validChoiceState(group.State) {
			return errInvalidChoice
		}
		if _, exists := seen[group.Key]; exists {
			return errInvalidChoice
		}
		seen[group.Key] = struct{}{}
	}
	return nil
}

// validChoiceState 判断组状态是否属于受控状态集合。
func validChoiceState(state string) bool {
	switch state {
	case "PENDING", "ELIGIBLE", "SELECTED", "ACCEPTED", "FAILED", "APPLIED":
		return true
	default:
		return false
	}
}

// chooseAll 在所有组合格时返回排序后的完整组键集合。
func chooseAll(groups []Choice) ([]string, error) {
	keys := make([]string, 0, len(groups))
	// 默认整批要求每一组都明确合格。
	for _, group := range groups {
		if group.State != "ELIGIBLE" {
			return nil, errInvalidChoice
		}
		keys = append(keys, group.Key)
	}
	// 排序副本，保持服务器读出的组顺序不变。
	sort.Strings(keys)
	return keys, nil
}

// chooseSelected 仅返回明确指定且合格的组键。
func chooseSelected(groups []Choice, selected []string) ([]string, error) {
	byKey := make(map[string]Choice, len(groups))
	// 建立只读查找索引，不改变调用方组切片。
	for _, group := range groups {
		byKey[group.Key] = group
	}
	return selectEligible(byKey, selected)
}

// selectEligible 校验明确选择并返回排序后的组键副本。
func selectEligible(byKey map[string]Choice, selected []string) ([]string, error) {
	seen := make(map[string]struct{}, len(selected))
	keys := make([]string, 0, len(selected))
	// 逐项核对选择，禁止空键、重复键、未知键和非合格组。
	for _, key := range selected {
		if key == "" {
			return nil, errInvalidChoice
		}
		if _, exists := seen[key]; exists {
			return nil, errInvalidChoice
		}
		group, exists := byKey[key]
		if !exists || group.State != "ELIGIBLE" {
			return nil, errInvalidChoice
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	// 排序新建结果，保持调用方选择顺序不变。
	sort.Strings(keys)
	return keys, nil
}

// Replay 在摘要一致且合法时重放已受理状态。
func Replay(saved, actual, state string) (string, error) {
	// 摘要不一致、摘要非法或状态未受理时统一拒绝。
	if saved != actual || !validDigest(saved) || !replayableState(state) {
		return "", errInvalidReplay
	}
	return state, nil
}

// validDigest 判断摘要是否为六十四位小写十六进制字符串。
func validDigest(digest string) bool {
	// 先限制字节长度，再逐字节限制字符范围。
	if len(digest) != 64 {
		return false
	}
	for i := 0; i < len(digest); i++ {
		char := digest[i]
		digit := char >= '0' && char <= '9'
		lower := char >= 'a' && char <= 'f'
		if !digit && !lower {
			return false
		}
	}
	return true
}

// replayableState 判断状态是否属于允许重放的已受理状态。
func replayableState(state string) bool {
	switch state {
	case "SELECTED", "ACCEPTED", "FAILED", "APPLIED":
		return true
	default:
		return false
	}
}
