// 跨店支援不产生新的基础份额，必须先在整条时间线上找回原份额。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// checkShares 在同一雇佣内逐段校验，不累加不同账套的重复展示。
func (w EmploymentWindow) checkShares(rows []orgfacts.Assignment) error {
	var bounds []orgfacts.Period
	for _, a := range rows {
		if a.OrgID == 0 || a.BookID < 1 {
			return orgfacts.ErrInvalid
		}
		bounds = append(bounds, a.Period)
	}
	parts, err := timelineParts(w.Period, bounds)
	if err != nil {
		return err
	}
	// 有限段和开放段都使用相同的组织事实算法。
	for _, p := range parts {
		if err = checkSharePart(p, rows); err != nil {
			return err
		}
	}
	return nil
}

// checkSharePart 投影到本切片的主职查看账套，按完整的原始组织集合校验。
func checkSharePart(p orgfacts.Period, rows []orgfacts.Assignment) error {
	active, scope := shareScope(p, rows)
	if err := prepareShares(active, scope.BookID); err != nil {
		return err
	}
	probe, err := finiteProbe(p)
	if err != nil {
		return err
	}
	scope.Period = probe
	_, err = orgfacts.Summarize(scope, active)
	return err
}

// shareScope 取得切片内全部任职和原始组织，保留调用方数据。
func shareScope(p orgfacts.Period, rows []orgfacts.Assignment) ([]orgfacts.Assignment, orgfacts.Scope) {
	var active []orgfacts.Assignment
	scope := orgfacts.Scope{}
	for _, a := range rows {
		if !intersectsWindow(p, a.Period) {
			continue
		}
		if a.Kind == "PRIMARY" {
			scope.BookID, scope.TenantID = a.BookID, a.TenantID
		}
		// 复制值，后续处理不得改写原始凭据。
		active = append(active, a)
		scope.OrgIDs = append(scope.OrgIDs, a.OrgID)
	}
	return active, scope
}

// prepareShares 主职和兼职不能共用原份额。仅改内部统计副本的查看账套。
func prepareShares(rows []orgfacts.Assignment, book int64) error {
	originals := map[string]bool{}
	for i, a := range rows {
		rows[i].BookID = book
		if a.Kind == "SECONDMENT" {
			continue
		}
		if originals[a.Share] {
			return orgfacts.ErrConflict
		}
		originals[a.Share] = true
	}
	// 不能把缺原职的支援记录当作新增份额。
	for _, a := range rows {
		if !originals[a.Share] {
			return orgfacts.ErrMissing
		}
	}
	return nil
}
