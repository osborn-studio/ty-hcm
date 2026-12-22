// Package orgcompare 提供同一客户授权范围内新旧目录候选的纯内存核对。
package orgcompare

import (
	"errors"
	"sort"
	"strings"
)

const (
	// kindAdded 表示新目录新增的身份。
	kindAdded = "ADDED"
	// kindRemoved 表示旧目录身份已移除。
	kindRemoved = "REMOVED"
	// kindChanged 表示同一身份的字段发生变化。
	kindChanged = "CHANGED"
)

// errInvalidCandidate 使用固定文本避免错误泄露原输入。
var errInvalidCandidate = errors.New("目录候选无效")

// Candidate 描述一个由稳定非零 ID 标识的目录候选。
type Candidate struct {
	// ID 是跨目录保持稳定且非零的身份标识。
	ID uint32
	// Code 是目录候选编码，同一侧必须唯一。
	Code string
	// Name 是目录候选名称，不参与身份合并。
	Name string
	// Path 是目录候选的完整隶属路径。
	Path string
}

// Difference 描述一个目录身份的新增、删除或字段变更。
type Difference struct {
	// ID 是发生差异的稳定身份标识。
	ID uint32
	// Kind 是 ADDED、REMOVED 或 CHANGED。
	Kind string
	// Before 是旧目录快照，新增时为零值。
	Before Candidate
	// After 是新目录快照，删除时为零值。
	After Candidate
}

// Compare 校验两侧候选并按稳定 ID 返回确定顺序的实际差异。
func Compare(previous, current []Candidate) ([]Difference, error) {
	// 先完整校验并索引旧目录，失败时不产生差异。
	previousByID, err := indexCandidates(previous)
	if err != nil {
		return nil, err
	}
	// 再完整校验并索引新目录，避免返回部分核对结果。
	currentByID, err := indexCandidates(current)
	if err != nil {
		return nil, err
	}
	// 仅收集实际差异，并按身份标识稳定排序。
	differences := collectDifferences(previousByID, currentByID)
	sort.Slice(differences, func(left, right int) bool {
		return differences[left].ID < differences[right].ID
	})
	return differences, nil
}

// indexCandidates 校验单侧候选并建立 ID 索引。
func indexCandidates(candidates []Candidate) (map[uint32]Candidate, error) {
	indexed := make(map[uint32]Candidate, len(candidates))
	codes := make(map[string]struct{}, len(candidates))
	// 逐项校验字段、身份唯一性和同侧编码唯一性。
	for _, item := range candidates {
		if !validCandidate(item) {
			return nil, errInvalidCandidate
		}
		if _, exists := indexed[item.ID]; exists {
			return nil, errInvalidCandidate
		}
		if _, exists := codes[item.Code]; exists {
			return nil, errInvalidCandidate
		}
		indexed[item.ID] = item
		codes[item.Code] = struct{}{}
	}
	return indexed, nil
}

// validCandidate 检查非零身份以及文本字段的非空和边界空白规则。
func validCandidate(candidate Candidate) bool {
	// 零值不能作为跨侧稳定身份。
	if candidate.ID == 0 {
		return false
	}
	// 三个文本字段均不得为空、全空白或含首尾空白。
	for _, value := range []string{candidate.Code, candidate.Name, candidate.Path} {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || trimmed != value {
			return false
		}
	}
	return true
}

// collectDifferences 按 ID 精确匹配并收集新增、删除和真实字段变化。
func collectDifferences(previous, current map[uint32]Candidate) []Difference {
	differences := make([]Difference, 0)
	// 核对旧目录中的删除项和同 ID 变更项。
	for id, before := range previous {
		after, exists := current[id]
		if !exists {
			differences = append(differences, Difference{ID: id, Kind: kindRemoved, Before: before})
			continue
		}
		if before != after {
			differences = append(differences, Difference{ID: id, Kind: kindChanged, Before: before, After: after})
		}
	}
	// 核对仅存在于新目录的新增身份。
	for id, after := range current {
		if _, exists := previous[id]; !exists {
			differences = append(differences, Difference{ID: id, Kind: kindAdded, After: after})
		}
	}
	return differences
}
