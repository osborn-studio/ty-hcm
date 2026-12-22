// 同一授权边界先过滤账套、企业、历史组织和区间，再读取可见业务内容。
package orgfacts

// scoped 仅内部核准来源可实现这一接口。
type scoped interface {
	visibleIn(Scope) (bool, error) // 当前核验范围是否包含该行
}

// selectedRows 只从上游已确认的范围复制本次可用事实，不更改输入顺序或内容。
func selectedRows[T scoped](s Scope, rows []T) ([]T, error) {
	if !s.valid() {
		return nil, ErrInvalid
	}
	var selected []T
	for _, r := range rows {
		visible, err := r.visibleIn(s)
		if err != nil {
			return nil, err
		}
		if visible {
			selected = append(selected, r)
		}
	}
	return selected, nil
}

// visibleIn 任职历史必须在当前获准查看的账套。
func (a Assignment) visibleIn(s Scope) (bool, error) {
	if a.BookID != s.BookID {
		return false, nil
	}
	return s.visible(a.TenantID, a.OrgID, a.Period)
}

// visibleIn 原结果的主核算账套不能代替当前查看授权。
func (p Posting) visibleIn(s Scope) (bool, error) {
	if p.BookID != s.BookID {
		return false, nil
	}
	return s.visible(p.TenantID, p.OrgID, p.Period)
}

// visibleIn 组织级分摊规则按核准来源和组织判断。
func (c Cost) visibleIn(s Scope) (bool, error) {
	return s.visible(c.TenantID, c.OrgID, c.Period)
}
