// 已获权的永久人员、雇佣关系和任职段分别计数，不能相加各门店小计。
package orgfacts

import "slices"

// Summary 不包含个人标识，期间内只列出有核准依据的 FTE 段。
type Summary struct {
	People      int   `json:"people"`      // 永久人员去重数
	Employments int   `json:"employments"` // 雇佣关系数
	Segments    int   `json:"segments"`    // 任职有效段数
	Periods     []FTE `json:"periods"`     // 已核分段，不跨期折算
	Pending     bool  `json:"pending"`     // 未提供核准来源
}

// Summarize 按授权、稳定编号和本次统计期间裁剪，借调不生成新的基础份额。
func Summarize(scope Scope, rows []Assignment) (Summary, error) {
	active, err := visibleAssignments(scope, rows)
	if err != nil {
		return Summary{}, err
	}
	return summarize(scope.Period, active)
}

// visibleAssignments 先过滤账套和历史可见范围，再校验同一段的多份来源是否一致。
func visibleAssignments(s Scope, rows []Assignment) ([]Assignment, error) {
	selected, err := selectedRows(s, rows)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]Assignment)
	var active []Assignment
	for _, r := range selected {
		// 相同任职段只能重用原事实，不能通过汇总带入另一份记录。
		if old, found := seen[r.Segment]; found {
			if old != r {
				return nil, ErrConflict
			}
			continue
		}
		seen[r.Segment] = r
		active = append(active, r)
	}
	return active, nil
}

// identity 一份雇佣只能归属于同一永久人员及同一实际雇主。
type identity struct {
	person   string // 永久人员号
	employer string // 合同雇主
}

// summarize 复聘与并行雇佣按独立关系去重，跨店调动保留各段。
func summarize(period Period, rows []Assignment) (Summary, error) {
	people := make(map[string]bool)
	relations := make(map[string]identity)
	bounds := make([]Period, 0, len(rows))
	for _, a := range rows {
		if err := a.countable(); err != nil {
			return Summary{}, err
		}
		owner := identity{a.Person, a.Employer}
		if old, ok := relations[a.Employment]; ok && old != owner {
			return Summary{}, ErrConflict
		}
		// 先核对同一雇佣下的主体一致性，再累计人数。
		people[a.Person], relations[a.Employment] = true, owner
		bounds = append(bounds, a.Period)
	}
	periods, err := ftePeriods(period.split(bounds), rows)
	if err != nil {
		return Summary{}, err
	}
	return Summary{People: len(people), Employments: len(relations), Segments: len(rows), Periods: periods, Pending: len(rows) == 0}, nil
}

// countable 只核对统计所需事实，不凭人员查询权限推断工资明细权限。
func (a Assignment) countable() error {
	if !approved(a.Revision, a.Evidence) || a.FTE == "" {
		return ErrMissing
	}
	for _, key := range []string{a.Person, a.Employment, a.Segment, a.Employer, a.Share} {
		if !text(key, 64) {
			return ErrMissing
		}
	}
	// 调店记为相接的任职段，复聘使用新的雇佣号。
	if !slices.Contains([]string{"PRIMARY", "PART_TIME", "SECONDMENT"}, a.Kind) {
		return ErrInvalid
	}
	return nil
}
