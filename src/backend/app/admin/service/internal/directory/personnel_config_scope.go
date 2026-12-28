// 备齐报告按当前登录与配置门店授权限定可见公司和有效配置事实。
package directory

import (
	"slices"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// readinessAccess 管理员独立验证当前管理身份与账套，不要求额外的人员业务绑定。
func (s SelfAccess) readinessAccess(x *workSession) (personnelRead, error) {
	if !s.User.Admin {
		_, r, err := x.policyState(s)
		return r, err
	}
	var r personnelRead
	tenant, err := s.configTenant(x, false)
	if err != nil {
		return r, err
	}
	// 采用当前账套业务日判断规则有效期。
	zone, err := s.personnelLocation(x.ctx, x.Tx.Client())
	if err != nil {
		return r, err
	}
	r.q.Tenant, r.q.Book, r.q.Date = tenant, s.User.BookID, x.Now.In(zone).Format(time.DateOnly)
	return r, nil
}

// readinessGrant 每组门店必须同属一个动作、一次分配或直授。
type readinessGrant struct {
	action string   // 配置动作
	source [4]int64 // 直授、角色、授权和分配
}

// readinessScope 保存当前业务日仍完整有效的授权叶子。
type readinessScope map[readinessGrant]map[int64]bool

// readinessStores 只收取同一账套、完整门店、当前未被拒绝的授权。
func (r personnelRead) readinessStores() readinessScope {
	scope := readinessScope{}
	items := personnelItems(r.cat)
	for _, row := range r.proof.Rows {
		it, ok := items[row.ItemID]
		if !ok || it.Action != per.ConfigLoad && it.Action != per.ConfigConfirm || r.proof.Denied(r.cat, it.ID, row.ObjectID) {
			continue
		}
		id, err := strconv.ParseInt(row.Key, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != row.Key || !configObjectMatches(r.q, it, row) || !personnelCapability(r.q, it, row) {
			continue
		}
		// 不能把多次授予拼成覆盖整个配置的资格。
		g := readinessGrant{it.Action, [4]int64{row.DirectID, row.RoleID, row.GrantID, row.AssignmentID}}
		if scope[g] == nil {
			scope[g] = map[int64]bool{}
		}
		scope[g][id] = true
	}
	return scope
}

// covers 同一授权缺少任一门店就不能把整条规则计入报告。
func (s readinessScope) covers(ids []int64) bool {
	for _, units := range s {
		if len(ids) > 0 && !slices.ContainsFunc(ids, func(id int64) bool { return !units[id] }) {
			return true
		}
	}
	return false
}

// scopedReadiness 显式公司和自动推导使用同一过滤，越界和不存在均不列出。
func (x *workSession) scopedReadiness(r personnelRead, companies []string, rows []*ent.HcmPerPolicy, facts []policyFact) (*ConfigReadiness, error) {
	scope := r.readinessStores()
	visible, err := x.readinessEmployers(scope)
	if err != nil {
		return nil, err
	}
	// 允许已在本店准备的公司参与首次部署检查，待核配置本身不能消除缺项。
	for _, row := range rows {
		d, err := perstore.DescribePolicy(row.Kind, row.Spec)
		if err == nil && d.Company != "" && slices.Equal(d.Books, []int64{r.q.Book}) && scope.covers(d.Units) {
			visible[d.Company] = true
		}
	}
	companies = slices.DeleteFunc(companies, func(key string) bool { return !visible[key] })
	facts = slices.DeleteFunc(facts, func(f policyFact) bool {
		return !slices.Equal(f.desc.Books, []int64{r.q.Book}) || !scope.covers(f.desc.Units)
	})
	return readinessCompaniesResult(companies, r.q.Tenant, r.q.Book, facts), nil
}

// readinessEmployers 沿用组织版本、主账及编制中的公司与门店对应。
func (x *workSession) readinessEmployers(scope readinessScope) (map[string]bool, error) {
	session := fieldSession{workSession: x}
	orgs, err := session.fieldStores()
	if err != nil {
		return nil, err
	}
	// 只保留至少有一家可见门店的公司。
	visible := map[string]bool{}
	for company, ids := range orgs {
		for _, id := range ids {
			if scope.covers([]int64{int64(id)}) {
				visible[company] = true
				break
			}
		}
	}
	return visible, nil
}
