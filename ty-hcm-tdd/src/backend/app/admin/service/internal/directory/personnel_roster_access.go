// 名册当前授权与业务观察期分开判定，不跨授权拼接字段。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"slices"
)

// rosterPermit 保留整份独立批准依据。
type rosterPermit struct {
	Row    scopeproof.Row      // 已核原始来源
	Action string              // 名册或独立备注
	Fields map[string][]string // 目录和平台共同核准的列
	Period orgfacts.Period     // 观察日期上限
}

// mode 未知模式与无权都不发布字段。
func (p rosterPermit) mode(key string) string {
	for _, v := range []string{"read", "masked"} {
		if slices.Contains(p.Fields[key], v) {
			return v
		}
	}
	return ""
}

// rosterPermits 授权不足的筛选即使当前没有数据也不能执行。
func (r personnelRead) rosterPermits(q *api.PersonnelRosterQuery) ([]rosterPermit, error) {
	items := personnelItems(r.cat)
	var list []rosterPermit

	for _, row := range r.proof.Rows {
		it := items[row.ItemID]
		if row.Kind != "STORE" || r.proof.Denied(r.cat, it.ID, row.ObjectID) {
			continue
		}
		// 每次只处理一份授权。
		p, ok := r.rosterPermit(row, it)
		if !ok {
			continue
		}
		list = append(list, p)
	}
	return validatePermits(list, q)
}

// validatePermits 所有可能命中的门店都要具备筛选和排序原文权。
func validatePermits(list []rosterPermit, q *api.PersonnelRosterQuery) ([]rosterPermit, error) {
	read := false
	for _, p := range list {
		if p.Action != "roster" {
			continue
		}
		if !p.canQuery(q) {
			return nil, roles.ErrForbidden
		}
		read = true
	}
	// 单独的备注授权不能用于读取。
	if !read {
		return nil, roles.ErrForbidden
	}
	return list, nil
}

// rosterPermit 当前有效期、业务日、独立对象和字段同时命中。
func (r personnelRead) rosterPermit(row scopeproof.Row, it scopecatalog.Item) (rosterPermit, bool) {
	profile, err := scopecatalog.NormalizeProfile(it.Profile)
	if err != nil || it.Action != "roster" && it.Action != "note" {
		return rosterPermit{}, false
	}
	period, err := per.BusinessPeriod(row.First, row.Last)
	if err != nil {
		return rosterPermit{}, false
	}
	p := rosterPermit{row, it.Action, profile.Fields, period}
	return p, p.allowed(r.q, it, profile)
}

// allowed 完整角色资料只能参与本次对象判定。
func (p rosterPermit) allowed(q policy.Request, it scopecatalog.Item, profile scopecatalog.Profile) bool {
	row := p.Row
	q.Menu, q.Action, q.State, q.Objects, q.Group = "personnel", it.Action, "STATELESS", []string{row.ObjectID}, row.Group
	q.Fields = map[string]string{"note": "write"}
	if it.Action == "roster" {
		q.Fields = map[string]string{"staffNo": "read", "name": p.mode("name")}
	}
	// 禁止借用其他角色的原文字段或流程权限。
	g := policy.Grant{Tenant: q.Tenant, Book: row.BookID, Member: q.Member, From: q.At, Until: row.Until,
		First: row.First, Last: row.Last, Enabled: true, Menu: it.Resource, Action: it.Action, Flow: profile.Flow,
		Node: profile.Node, State: profile.States, Fields: p.Fields, Ceiling: q.Objects, Objects: q.Objects}
	if row.Group != "" {
		g.Groups = []string{row.Group}
	}
	return policy.Decide(q, []policy.Grant{g}).Allowed
}

// rosterFilters 只允许业务定义的原文查询列。
func rosterFilters(q *api.PersonnelRosterQuery) map[string]string {
	return map[string]string{"name": q.Name, "personNo": q.PersonNo, "staffNo": q.StaffNo, "company": q.Company, "store": q.Store, "department": q.Department,
		"payGroup": q.PayGroup, "relation": q.Relation, "status": q.Status, "employmentNo": q.EmploymentNo, "segmentNo": q.SegmentNo}
}

// canQuery 列白名单与原文资格同时生效。
func (p rosterPermit) canQuery(q *api.PersonnelRosterQuery) bool {
	fields := rosterFilters(q)
	if _, ok := fields[q.OrderBy]; q.OrderBy != "" && !ok {
		return false
	}
	for k, v := range fields {
		if (v != "" || q.OrderBy == k) && p.mode(k) != "read" {
			return false
		}
	}
	return true
}

// rosterPeriod 日、月份或含首末的期间三选一。
func rosterPeriod(q *api.PersonnelRosterQuery) (orgfacts.Period, error) {
	if q == nil || !slices.Contains([]string{"", "ACTIVE", "PENDING", "HISTORY", "EXITED"}, q.View) ||
		!slices.Contains([]string{"", "PERSON", "EMPLOYMENT", "SEGMENT"}, q.Grain) || q.Page < 0 || q.Size < 0 || q.Size > 100 {
		return orgfacts.Period{}, roles.ErrInvalid
	}
	switch {
	case q.Day != "" && q.Month+q.First+q.Last == "":
		return per.BusinessPeriod(q.Day, q.Day)
	// 月份和明确期间不得混用。
	case q.Month != "" && q.Day+q.First+q.Last == "":
		return per.MonthPeriod(q.Month)
	case q.Day+q.Month == "" && q.First != "" && q.Last != "":
		return per.BusinessPeriod(q.First, q.Last)
	}
	return orgfacts.Period{}, roles.ErrInvalid
}

// rosterClip 仅返回查询、获权、事实三者的交集。
func rosterClip(span orgfacts.Period, limits ...orgfacts.Period) (orgfacts.Period, bool) {
	for _, l := range limits {
		span.From = max(span.From, l.From)
		if l.Until != "" && (span.Until == "" || l.Until < span.Until) {
			span.Until = l.Until
		}
	}
	return span, span.Until != "" && span.From < span.Until
}
