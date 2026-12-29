// 在职名单批量加载岗位、号主、核算及编制，在内存按人试算。
package directory

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// openingChecks 同一次文件检查的只读依据和剩余名额。
type openingChecks struct {
	template string                                       // 核准主公司
	options  map[int64]map[string]perstore.OpeningOptions // 各公司启用依据
	posts    map[[3]string]*ent.HcmPerPostVersion         // 公司和岗位的有效版本
	free     map[string]int32                             // 本次剩余编制
	owners   map[[2]string]string                         // 公司原工号的现有归属
	profiles map[string]perstore.OpeningProfile           // 原号持有人的姓名和证件引用
	version  []int64                                      // 按稳定岗位顺序生成的依赖
}

// openingChecks 号主及现职补缺均不按单行查库。
func (s *openingSheet) openingChecks(t perstore.ImportTemplateRef) (*openingChecks, error) {
	options, err := s.lookup.OpeningOptions(s.ctx, s.Tx.Client(), s.units())
	if err != nil {
		return nil, err
	}
	c := &openingChecks{template: t.Company, options: options, posts: map[[3]string]*ent.HcmPerPostVersion{}, free: map[string]int32{}, owners: map[[2]string]string{}}
	if err = s.checkOwners(c); err != nil {
		return nil, err
	}
	return c, s.checkSeats(c)
}

// checkOwners 用正式号主查找，不把补缺行当新增占编。
func (s *openingSheet) checkOwners(c *openingChecks) error {
	_, companies, numbers := openingPairs(slices.Concat(s.people...))
	owners, err := s.openingOwnerRows(companies, numbers)
	if err != nil {
		return err
	}
	for _, v := range owners {
		c.owners[[2]string{v.CompanyKey, v.StaffNo}] = v.SubjectKey
	}
	// 只有命中原号才比对所有者。
	if len(c.owners) > 0 {
		q := data.OpeningFactQuery{Tenant: s.lookup.Tenant, At: s.Now, Keys: s.vault.Keys}
		c.profiles, err = q.OpeningOwners(s.ctx, s.Tx, slices.Collect(maps.Values(c.owners)))
	}
	return err
}

// checkSeats 只在授权门店按启用日读实际岗位和余额。
func (s *openingSheet) checkSeats(c *openingChecks) error {
	q := s.lookup
	rows, err := s.Tx.HcmPerPostVersion.Query().Where(p.TenantID(q.Tenant), p.BookID(q.Book), p.OrgIDIn(s.units()...), p.ReplacedByIsNil()).Order(p.ByID()).All(s.ctx)
	if err != nil {
		return err
	}
	day := func(post *ent.HcmPerPostVersion) time.Time { return c.options[post.OrgID][post.EmployerKey].Day }
	// 不允许以过期岗位代替启用日版本。
	rows = slices.DeleteFunc(rows, func(r *ent.HcmPerPostVersion) bool {
		d := day(r)
		return r.ValidFrom.After(d) || r.ValidUntil != nil && !r.ValidUntil.After(d)
	})
	balances, err := data.PostBalancesAt(s.ctx, s.Tx, rows, day)
	if err != nil {
		return err
	}
	// 同一批额度按稳定岗位顺序绑定。
	for i, r := range rows {
		c.posts[[3]string{r.EmployerKey, fmt.Sprint(r.OrgID), r.PositionKey}] = r
		c.free[r.QuotaKey] = balances[i].Free
		c.version = append(c.version, r.ID, c.options[r.OrgID][r.EmployerKey].Policy)
	}
	return nil
}

// inspectRow 共用正式办理的岗位、入职日、用工及员工状态校验。
func (s *openingSheet) inspectRow(r perfile.Row, c *openingChecks) {
	v := r.Values
	company := v["公司"]
	post := c.posts[openingPostKey(r)]
	opt := c.options[s.stores[v["门店"]]][company]
	duty := opt.Groups[v["工资组"]]
	// 未获权门店或不适用模板不提示外部资料。
	if s.row.Values["公司"] != c.template || s.stores[v["门店"]] == 0 {
		s.issue(r, "公司或门店不适用", "核对模板公司和该门店的在职名单提交权限")
	} else if duty == nil {
		s.issue(r, "缺少启用日或核算资料", "请核准公司启用日、核算责任和工资组")
	} else if post == nil {
		s.issue(r, "岗位不存在或已失效", "核对启用日的门店和岗位")
	} else {
		s.checkJob(r, c, post, duty)
	}
}

// checkJob 校验后只使用批量查询得到的额度。
func (s *openingSheet) checkJob(r perfile.Row, c *openingChecks, post *ent.HcmPerPostVersion, duty *perstore.DutyFacts) {
	v := r.Values
	x := openingSession{post: post, duty: duty, row: r, rule: perstore.OpeningPolicy{Day: c.options[post.OrgID][v["公司"]].Day}}
	if x.checkOpeningRow() != nil {
		s.issue(r, "任职资料与启用依据不符", "核对部门、用工、日期、状态、金额和编制选择")
		return
	}
	// 当前原号由真实现档持有时，留给正式补缺校验。
	owner := c.owners[[2]string{v["公司"], v["原工号"]}]
	if owner != "" && !s.matchesOwner(c.profiles[owner], r) {
		s.issue(r, "原工号与现档不符", "核实本公司原工号、姓名和证件归属")
	}
	if owner == "" && r.IssueTerms().Capacity == "COUNT" && c.free[post.QuotaKey] < 1 {
		s.issue(r, "岗位编制不足", "请先核实并调整本岗位可用编制")
	}
	c.version = append(c.version, duty.Duty.ID, duty.Payroll.ID)
}

// take 按核准岗位扣减本次内存试算的可用数。
func (c *openingChecks) take(r perfile.Row) {
	v := r.Values
	if r.IssueTerms().Capacity == "COUNT" && c.owners[[2]string{v["公司"], v["原工号"]}] == "" {
		post := c.posts[openingPostKey(r)]
		c.free[post.QuotaKey]--
	}
}

// matchesOwner 缺失证件可按原规则补录，已存在的证件和姓名不能被覆盖。
func (s *openingSheet) matchesOwner(current perstore.OpeningProfile, r perfile.Row) bool {
	x := openingSession{row: r, vault: s.vault}
	refs, err := x.profileRefs()
	return err == nil && current.MatchesOwner(refs)
}

// units 只对本次文件中已获提交权的门店读取政策与额度。
func (s *openingSheet) units() []int64 {
	units := map[int64]bool{}
	for _, rows := range s.people {
		for _, r := range rows {
			if id := s.stores[r.Values["门店"]]; id > 0 {
				units[id] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(units))
}

// openingPostKey 岗位须与原公司和门店一起定位。
func openingPostKey(r perfile.Row) [3]string {
	v := r.Values
	return [3]string{v["公司"], v["门店"], v["岗位"]}
}
