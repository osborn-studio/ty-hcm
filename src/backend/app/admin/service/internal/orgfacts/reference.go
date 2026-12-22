// B1 只引用已批准的岗位、占用及工资组，不计算可招余额或办理雇佣。
package orgfacts

// CheckReferences 在当前核准范围与任职实际重叠的每个日期段重核三个引用。
func CheckReferences(scope Scope, q Assignment, refs []Reference) error {
	if !scope.valid() || !q.Period.valid() {
		return ErrInvalid
	}
	if !scope.allows(q.TenantID, q.OrgID) || q.BookID != scope.BookID || !scope.Period.overlap(q.Period) {
		return ErrForbidden
	}
	if err := q.basis(); err != nil {
		return err
	}
	// 不允许某岗位的批准名额用于另一岗位。
	active := q.Period.clip(scope.Period)
	periods, err := q.referencePeriods(refs, active)
	if err != nil {
		return err
	}
	for _, kind := range []string{"POSITION", "QUOTA", "PAY_GROUP"} {
		if err = continuous(active, periods[kind]); err != nil {
			return err
		}
	}
	return nil
}

// basis 核对最小任职口径，不从其他来源猜测引用编号或币种。
func (q Assignment) basis() error {
	if !approved(q.Revision, q.Evidence) || !currencyPattern.MatchString(q.Currency) {
		return ErrMissing
	}
	for _, id := range []string{q.Person, q.Employment, q.Segment, q.Position, q.Quota, q.Occupancy, q.PayGroup, q.Payor, q.Employer, q.Worksite} {
		if !text(id, 64) {
			return ErrMissing
		}
	}
	return nil
}

// referencePeriods 只取具体任职段在本组织的核准记录。
func (q Assignment) referencePeriods(rows []Reference, p Period) (map[string][]Period, error) {
	groups := map[string][]Period{}
	for _, r := range rows {
		if r.TenantID != q.TenantID || r.OrgID != q.OrgID || r.Segment != q.Segment {
			continue
		}
		if !r.Period.valid() {
			return nil, ErrInvalid
		}
		if !r.Period.overlap(p) {
			continue
		}
		// 相同期间的错配记录禁止静默忽略。
		if !approved(r.Revision, r.Evidence) {
			return nil, ErrMissing
		}
		if !r.matches(q) {
			return nil, ErrConflict
		}
		groups[r.Kind] = append(groups[r.Kind], r.Period)
	}
	return groups, nil
}

// matches 工资组必须核到发薪方和币种，名额必须同时核到岗位和占用依据。
func (r Reference) matches(a Assignment) bool {
	switch r.Kind {
	case "POSITION":
		return r.ID == a.Position
	case "QUOTA":
		return r.ID == a.Quota && r.Position == a.Position && r.Occupancy == a.Occupancy
	case "PAY_GROUP":
		return r.ID == a.PayGroup && r.Payor == a.Payor && r.Currency == a.Currency
	default:
		return false
	}
}

// continuous 任意时段缺失或有多条核准均不能作为唯一引用。
func continuous(active Period, periods []Period) error {
	for _, part := range active.split(periods) {
		n := 0
		for _, p := range periods {
			if p.covers(part) {
				n++
			}
		}
		// 分开报告未覆盖和多重覆盖。
		if n == 0 {
			return ErrMissing
		}
		if n > 1 {
			return ErrConflict
		}
	}
	return nil
}
