// 在完整雇佣范围校验主职与同一自然人的并行关系。
package per

import (
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// EmploymentWindow 仅从有效修订还原，不接收客户端自证。
type EmploymentWindow struct {
	Tenant     uint32          // 所属企业
	Person     string          // 永久人员号
	Employment string          // 雇佣号
	Employer   string          // 实际用工方
	Period     orgfacts.Period // 雇佣起止
	Proof      string          // 独立关系依据
	Parallel   bool            // 已被核准为可并行关系
}

// CheckEmploymentTimeline 一次检查同企业全部相关雇佣和任职段。
func CheckEmploymentTimeline(terms []EmploymentWindow, rows []orgfacts.Assignment) error {
	if err := checkContracts(terms); err != nil {
		return err
	}
	byTerm, err := groupSegments(rows)
	if err != nil {
		return err
	}
	for _, term := range terms {
		if err := term.checkPrimary(byTerm[term.Employment]); err != nil {
			return err
		}
		// 未申报雇佣的剩余任职不能被丢弃。
		delete(byTerm, term.Employment)
	}
	if len(byTerm) != 0 {
		return orgfacts.ErrConflict
	}
	return nil
}

// groupSegments 永久段号只取有效修订，同号多次出现不能静默去重。
func groupSegments(rows []orgfacts.Assignment) (map[string][]orgfacts.Assignment, error) {
	byTerm := make(map[string][]orgfacts.Assignment)
	seen := make(map[string]bool)
	for _, a := range rows {
		if seen[a.Segment] {
			return nil, orgfacts.ErrConflict
		}
		seen[a.Segment] = true
		byTerm[a.Employment] = append(byTerm[a.Employment], a)
	}
	return byTerm, nil
}

// checkPrimary 核准的主职段按日期首尾相接，最后一段与雇佣同时结束。
func (w EmploymentWindow) checkPrimary(rows []orgfacts.Assignment) error {
	if !validWindow(w.Period) || w.Tenant == 0 || strings.TrimSpace(w.Proof) == "" {
		return orgfacts.ErrInvalid
	}
	// 只取本雇佣的主职排序，其余段也必须属于雇佣期。
	var primary []orgfacts.Period
	for _, a := range rows {
		if !w.contains(a) {
			return orgfacts.ErrConflict
		}
		if a.Kind == "PRIMARY" {
			primary = append(primary, a.Period)
		}
	}
	// 份额只能在主职全覆盖的雇佣内计算。
	if err := w.contiguous(primary); err != nil {
		return err
	}
	return w.checkShares(rows)
}

// contiguous 通过移动首个未覆盖日期，检测缺口和重叠。
func (w EmploymentWindow) contiguous(primary []orgfacts.Period) error {
	if len(primary) == 0 {
		return orgfacts.ErrMissing
	}
	// 只排序新切片，不改变原始任职顺序。
	slices.SortFunc(primary, func(a, b orgfacts.Period) int { return strings.Compare(a.From, b.From) })
	cursor := w.Period.From
	for _, p := range primary {
		if cursor != p.From {
			return orgfacts.ErrConflict
		}
		cursor = p.Until
	}
	if cursor != w.Period.Until {
		return orgfacts.ErrMissing
	}
	return nil
}

// validWindow 复用业务日期规则，同时允许真实开放尾段。
func validWindow(p orgfacts.Period) bool {
	_, _, err := BusinessDates(p, true)
	return err == nil
}

// contains 引用其他雇佣或超出雇佣期的任职不能作为依据。
func (w EmploymentWindow) contains(a orgfacts.Assignment) bool {
	return w.Tenant == a.TenantID && w.Person == a.Person && w.Employment == a.Employment && w.Employer == a.Employer &&
		validWindow(a.Period) && w.Period.From <= a.Period.From &&
		(w.Period.Until == "" || a.Period.Until != "" && a.Period.Until <= w.Period.Until)
}

// checkContracts 相同人员同一实际雇主的并行期间必须有独立依据。
func checkContracts(terms []EmploymentWindow) error {
	if len(terms) == 0 {
		return orgfacts.ErrMissing
	}
	groups := map[[2]string][]EmploymentWindow{}
	for _, w := range terms {
		if w.Tenant != terms[0].Tenant || w.Person == "" || w.Employer == "" || w.Employment == "" {
			return orgfacts.ErrInvalid
		}
		key := [2]string{w.Person, w.Employer}
		// 跨雇主及相接复聘不要求并行凭据。
		for _, prev := range groups[key] {
			if intersectsWindow(prev.Period, w.Period) && (!w.Parallel || !prev.Parallel || strings.TrimSpace(prev.Proof) == strings.TrimSpace(w.Proof)) {
				return orgfacts.ErrConflict
			}
		}
		groups[key] = append(groups[key], w)
	}
	return nil
}

// intersectsWindow 半开日期在同日交接时不重叠。
func intersectsWindow(a, b orgfacts.Period) bool {
	return (a.Until == "" || b.From < a.Until) && (b.Until == "" || a.From < b.Until)
}
