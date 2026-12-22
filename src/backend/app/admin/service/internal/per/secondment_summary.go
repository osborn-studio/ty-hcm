// 正式任职按业务日和核准份额去重，保留单店查看时的最小范围。
package per

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"slices"
)

// SecondmentSummary 在组织事实统计前确认原额、独立兼职和支援没有重复。
func SecondmentSummary(scope orgfacts.Scope, rows []orgfacts.Assignment) (orgfacts.Summary, error) {
	out, err := orgfacts.Summarize(scope, rows)
	if err != nil {
		return orgfacts.Summary{}, err
	}
	for _, part := range out.Periods {
		if duplicateShare(scope, part.Period, rows) {
			return orgfacts.Summary{}, orgfacts.ErrConflict
		}
	}
	return out, nil
}

// usageKey 一个切片内原职和支援分别至多出现一段。
type usageKey struct {
	employment string // 份额只在雇佣内唯一
	share      string // 原受理份额
	loan       bool   // 支援与派出段可同时存在
}

// duplicateShare 使用已核准的有限切片，仅检验本次可见的事实。
func duplicateShare(scope orgfacts.Scope, p orgfacts.Period, rows []orgfacts.Assignment) bool {
	used := map[usageKey]string{}
	for _, a := range rows {
		if a.TenantID != scope.TenantID || a.BookID != scope.BookID || !slices.Contains(scope.OrgIDs, a.OrgID) || !intersectsWindow(p, a.Period) {
			continue
		}
		k := usageKey{a.Employment, a.Share, a.Kind == "SECONDMENT"}
		// 同段同值的重复显示已由组织事实层验证，不形成另一个占用。
		if old, ok := used[k]; ok && old != a.Segment {
			return true
		}
		used[k] = a.Segment
	}
	return false
}

// VisibleQuantities 同一段可被多个授权或状态分成不连续的交集，逐切片核对。
func VisibleQuantities(s orgfacts.Scope, rows []orgfacts.Assignment) ([]orgfacts.FTE, error) {
	var bounds []orgfacts.Period
	for _, a := range rows {
		bounds = append(bounds, a.Period)
	}
	parts, err := timelineParts(s.Period, bounds)
	if err != nil {
		return nil, err
	}
	var out []orgfacts.FTE
	// 同一原段在同一切片仅采用一次。
	for _, part := range parts {
		s.Period = part
		got, err := SecondmentSummary(s, quantitySlice(part, rows))
		if err != nil {
			return nil, err
		}
		out = append(out, got.Periods...)
	}
	return out, nil
}

// quantitySlice 切片边界来自全部已筛选的有效版本，不填补授权间隙。
func quantitySlice(p orgfacts.Period, rows []orgfacts.Assignment) []orgfacts.Assignment {
	var out []orgfacts.Assignment
	for _, a := range rows {
		if intersectsWindow(p, a.Period) {
			a.Period = p
			out = append(out, a)
		}
	}
	return out
}
