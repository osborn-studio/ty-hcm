// 名册每份授权独立核准，仅同一任职、门店和有效期间的查阅职责可以逐字段取并集。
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
	Row     scopeproof.Row      // 已核原始来源
	Action  string              // 名册、经办、本店查看或独立备注
	State   string              // 已与目录状态核对的实际视图
	Fields  map[string][]string // 目录和平台共同核准的列
	Period  orgfacts.Period     // 观察日期上限
	Company string              // 仅用于匹配本行真实雇主。
	Base    int64               // 公司版号。
	Edition int64               // 门店授权版号。
	matrix  per.FieldMatrix     // 同事务只读的当前版。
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
		p, ok := r.rosterPermit(row, it, q.View)
		if !ok {
			continue
		}
		list = append(list, p)
	}
	return validatePermits(list, q)
}

// validatePermits 查询前只判断功能和列是否开放，不用隐藏行决定是否返回拒绝。
func validatePermits(list []rosterPermit, q *api.PersonnelRosterQuery) ([]rosterPermit, error) {
	var readers rosterProjection
	for _, p := range list {
		if rosterReader(p.Action) {
			readers = append(readers, p)
		}
	}
	// 备注不能授予查阅资格。对象、组别和每一段观察期间还要重新检查各列。
	if len(readers) == 0 || !readers.canQuery(q) {
		return nil, roles.ErrForbidden
	}
	return list, nil
}

// rosterReader 仅允许明确核准的三类查阅，不从审批、下载或备注资格推导。
func rosterReader(action string) bool {
	return action == "roster" || action == "handle" || action == "storeView"
}

// rosterPermit 先核实目录条件，再校验完整角色资料，不用掩码替代新动作原文。
func (r personnelRead) rosterPermit(row scopeproof.Row, it scopecatalog.Item, view string) (rosterPermit, bool) {
	profile, err := scopecatalog.NormalizeProfile(it.Profile)
	// 流程节点的职责不能直接用于名册查询。
	if err != nil || it.Resource != "personnel" || profile.Flow != "" || profile.Node != "" {
		return rosterPermit{}, false
	}
	// 按原授予的首尾日建立可查区间。
	period, err := per.BusinessPeriod(row.First, row.Last)
	if err != nil {
		return rosterPermit{}, false
	}
	p := rosterPermit{Row: row, Action: it.Action, State: "STATELESS", Fields: profile.Fields, Period: period}
	// 新增职责须先核到实际授权叶子，再按当前视图限制字段。
	if it.Action != "roster" && it.Action != "note" {
		if !rosterReader(it.Action) || !matchesRosterLeaf(it, row) {
			return rosterPermit{}, false
		}
		p.State = rosterState(view)
		p.Fields = per.RosterReadFields(it.Action, p.State, p.Fields)
	}
	// 目录状态和授权行都须覆盖当前请求。
	return p, slices.Contains(profile.States, p.State) && p.allowed(r.q)
}

// matchesRosterLeaf 受控对象编号、动态门店与工资组必须来自同一条授权依据。
func matchesRosterLeaf(it scopecatalog.Item, row scopeproof.Row) bool {
	if row.Key == "" || row.ObjectID == "" || row.ItemID != it.ID || (row.DirectID > 0) == (row.GrantID > 0) {
		return false
	}
	for _, o := range it.Objects {
		if o.ID == row.ObjectID {
			return o.Kind == "STORE" && o.Key == row.Key && o.Group == row.Group
		}
	}
	return false
}

// rosterState 没有真实人员的待入职单不能借用当前主职资格。
func rosterState(view string) string {
	switch view {
	case "", "ACTIVE":
		return "ACTIVE"
	case "EXITED":
		return "EXIT"
	}
	return ""
}

// allowed 查看至少需要同一份工号和姓名权限，独立备注只核本动作。
func (p rosterPermit) allowed(q policy.Request) bool {
	q.Menu, q.Action, q.State, q.Objects, q.Group = "personnel", p.Action, p.State, []string{p.Row.ObjectID}, p.Row.Group
	q.Fields = map[string]string{"note": "write"}
	if rosterReader(p.Action) {
		q.Fields = map[string]string{"staffNo": "read", "name": p.mode("name")}
	}
	return policy.Decide(q, []policy.Grant{p.grant(q)}).Allowed
}

// grant 所有上限只取自同一条角色分配或直授，不能把另一份的字段带进来。
func (p rosterPermit) grant(q policy.Request) policy.Grant {
	row := p.Row
	objects := []string{row.ObjectID}
	g := policy.Grant{Tenant: q.Tenant, Book: row.BookID, Member: q.Member, From: q.At, Until: row.Until,
		First: row.First, Last: row.Last, Enabled: true, Menu: "personnel", Action: p.Action,
		State: []string{p.State}, Fields: p.Fields, Ceiling: objects, Objects: objects}
	if row.Group != "" {
		g.Groups = []string{row.Group}
	}
	return g
}

// rosterFilters 只允许业务定义的原文查询列。
func rosterFilters(q *api.PersonnelRosterQuery) map[string]string {
	return map[string]string{"name": q.Name, "personNo": q.PersonNo, "staffNo": q.StaffNo, "company": q.Company, "store": q.Store, "department": q.Department,
		"payGroup": q.PayGroup, "relation": q.Relation, "status": q.Status, "employmentNo": q.EmploymentNo, "segmentNo": q.SegmentNo}
}

// canQuery 白名单内每个查询列均须在当前可用的查阅职责中获准读取原文。
func (p rosterProjection) canQuery(q *api.PersonnelRosterQuery) bool {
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

// visible 先核当事人、实际主店和时点，再筛选、排序、去重及计数，不能由浏览器指定职责。
func (p rosterPermit) visible(q policy.Request, f rosterFact, day string) bool {
	// 未建档原单仍按旧名册条件判断。
	if f.person == nil {
		return p.Action == "roster"
	}
	// 不展示归属未核实的人员。
	if f.person.PersonKey == "" {
		return false
	}
	// 普通名册可依本份授权查看本人。办理职责对归并后的本人不贡献任何列或统计。
	if p.Action == "roster" {
		return true
	}
	if f.person.PersonKey == q.Actor || f.assignment.Kind != "PRIMARY" || f.person.State != "ACTIVE" {
		return false
	}
	return p.authorizedFields(q, f, day)
}

// authorizedFields 整行的用途与部门归属取自当前任职，不接收请求中的对象号。
func (p rosterPermit) authorizedFields(q policy.Request, f rosterFact, day string) bool {
	q.Action, q.State, q.Date = p.Action, p.State, day
	q.Objects, q.Group = []string{p.Row.ObjectID}, f.raw.PayGroup
	// 只逐项投影此前已与职责求交的原文，整行仍由同一条授权覆盖。
	q.Fields = make(map[string]string, len(p.Fields))
	for key, uses := range p.Fields {
		if len(uses) != 1 {
			return false
		}
		q.Fields[key] = uses[0]
	}
	access := per.FieldAccess{Subject: f.person.PersonKey}
	return access.AllowsVersion(q, []policy.Grant{p.grant(q)}, p.matrix)
}
