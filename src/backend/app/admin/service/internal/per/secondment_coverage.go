// 接收侧只核验非主职依据；兼岗可沿用工作止日，支援须明确起止日。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// CheckAdditional 接收段不能改变既存主职的连续性。
func (p CoveragePlan) CheckAdditional(s SegmentBasis) error {
	a := s.Assignment
	if (a.Kind != "SECONDMENT" && a.Kind != "PART_TIME") || !validWindow(a.Period) || a.Kind == "SECONDMENT" && a.Period.Until == "" {
		return orgfacts.ErrInvalid
	}
	// 原有限任职入口已经单独核过工作，新增开放申请必须提供工作依据。
	if len(p.Terms) > 0 || a.Period.Until == "" {
		span, err := p.additionalPeriod(a)
		if err != nil {
			return err
		}
		s.Assignment.Period = span
	}
	return p.checkBasis(s)
}

// additionalPeriod 只对没有填写止日的兼岗补工作上界，显式超期不裁短。
func (p CoveragePlan) additionalPeriod(a orgfacts.Assignment) (orgfacts.Period, error) {
	var found bool
	for _, w := range p.Terms {
		if w.Employment != a.Employment || w.Tenant != a.TenantID {
			continue
		}
		if a.Period.Until == "" {
			a.Period.Until = w.Period.Until
		}
		// 同一个工作必须只有一份可信的期间。
		if found || !validWindow(w.Period) || !w.contains(a) {
			return orgfacts.Period{}, orgfacts.ErrConflict
		}
		found = true
	}
	if !found {
		return orgfacts.Period{}, orgfacts.ErrMissing
	}
	return a.Period, nil
}

// SecondmentAt 只在原任职有效日展示原店或实际支援店，接收方授权另验。
func SecondmentAt(parent, child orgfacts.Assignment, day string) (orgfacts.Assignment, error) {
	date, err := BusinessPeriod(day, day)
	if err != nil || !periodCovers(parent.Period, date) {
		return orgfacts.Assignment{}, orgfacts.ErrInvalid
	}
	if !validDispatch(parent, child) {
		return orgfacts.Assignment{}, orgfacts.ErrConflict
	}
	if err = checkDispatchShare(parent, child); err != nil {
		return orgfacts.Assignment{}, err
	}
	// 原店不随支援变更，最后一天的次日自动回原段。
	if periodCovers(child.Period, date) {
		return child, nil
	}
	return parent, nil
}

// validDispatch 接收方岗位独立且期间有限，不能从其他工作或支援段再次派出。
func validDispatch(parent, child orgfacts.Assignment) bool {
	if parent.Kind != "PRIMARY" && parent.Kind != "PART_TIME" || child.Kind != "SECONDMENT" || child.Position == "" {
		return false
	}
	if child.Employment != parent.Employment || child.TenantID != parent.TenantID || child.OrgID == parent.OrgID || child.BookID <= 0 {
		return false
	}
	if !validWindow(parent.Period) || !validWindow(child.Period) || child.Period.Until == "" {
		return false
	}
	return periodCovers(parent.Period, child.Period)
}

// checkDispatchShare 仅在临时汇总副本上投影到同一账套，复用组织层定点份额和支付归属核对。
func checkDispatchShare(parent, child orgfacts.Assignment) error {
	if parent.PayGroup == "" || parent.Payor == "" || parent.Currency == "" || child.Worksite == "" {
		return orgfacts.ErrMissing
	}
	s := orgfacts.Scope{TenantID: parent.TenantID, BookID: parent.BookID, OrgIDs: []uint32{parent.OrgID, child.OrgID}, Period: child.Period}
	child.BookID = parent.BookID
	got, err := SecondmentSummary(s, []orgfacts.Assignment{parent, child})
	if err != nil {
		return err
	}
	// 必须恰有一份派出来源和一份接收事实。
	if got.Employments != 1 || got.People != 1 || got.Segments != 2 {
		return orgfacts.ErrConflict
	}
	return nil
}
