// 所有变化日先切片，再在每个条件恒定的区间内核验。
package per

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"slices"
)

// timelineParts 保留最后一个开放区间，不把空末日替换为月末。
func timelineParts(target orgfacts.Period, bounds []orgfacts.Period) ([]orgfacts.Period, error) {
	if !validWindow(target) {
		return nil, orgfacts.ErrInvalid
	}
	days := []string{target.From}
	for _, p := range bounds {
		if !validWindow(p) {
			return nil, orgfacts.ErrInvalid
		}
		// 仅保留目标区间内部边界。
		for _, d := range []string{p.From, p.Until} {
			if d > target.From && (target.Until == "" || d < target.Until) {
				days = append(days, d)
			}
		}
	}
	return splitDays(days, target.Until), nil
}

// splitDays 只对内存日期排序，外部凭据及历史顺序保持不变。
func splitDays(days []string, until string) []orgfacts.Period {
	slices.Sort(days)
	days = append(slices.Compact(days), until)
	var parts []orgfacts.Period
	for i := 1; i < len(days); i++ {
		parts = append(parts, orgfacts.Period{From: days[i-1], Until: days[i]})
	}
	return parts
}

// finiteProbe 开放末段在已穷尽变化边界后仅用首个自然日调用有限范围算法。
func finiteProbe(p orgfacts.Period) (orgfacts.Period, error) {
	if p.Until != "" {
		return p, nil
	}
	day, err := parseDay(p.From)
	if err != nil {
		return orgfacts.Period{}, err
	}
	p.Until, err = nextDay(day)
	return p, err
}

// segmentScope 每次只核当前段的实际组织与主账套，期间由已切分的边界给出。
func segmentScope(a orgfacts.Assignment, part orgfacts.Period) orgfacts.Scope {
	return orgfacts.Scope{TenantID: a.TenantID, BookID: a.BookID, OrgIDs: []uint32{a.OrgID}, Period: part}
}
