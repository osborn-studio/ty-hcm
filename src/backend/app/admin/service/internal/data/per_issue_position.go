// 发起入职时设备端只能提交选择值，部门、工作地和有效上级取自实际岗位与工作。
package data

import (
	"context"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// IssuePosition 只由锁内真实经办范围构造，不能直接绑定请求对象。
type IssuePosition struct {
	Tenant   int64   // 已选企业
	Book     int64   // 发单账套
	Store    int64   // 实际门店
	Post     int64   // 当日选中岗位版本
	Subject  string  // 已核本人或独立登记
	Segments []int64 // 授权经办可选的有效上级任职范围
}

// Arrange 发单前重查当天的真实岗位，不能用上一业务日的预览结果。
func (q IssuePosition) Arrange(ctx context.Context, tx *ent.Tx, terms per.IssueTerms) (per.EntryArrangement, error) {
	return q.arrange(ctx, tx, terms, "ISSUE")
}

// ArrangeImport 批量发单可暂缺无法唯一确定的上级，手工发单和送审仍须核实。
func (q IssuePosition) ArrangeImport(ctx context.Context, tx *ent.Tx, terms per.IssueTerms) (per.EntryArrangement, error) {
	return q.arrange(ctx, tx, terms, "IMPORT")
}

// arrange 复用岗位、组织与建议上级核定。
func (q IssuePosition) arrange(ctx context.Context, tx *ent.Tx, terms per.IssueTerms, action string) (per.EntryArrangement, error) {
	a := &terms.Arrangement
	day, err := time.Parse(time.DateOnly, a.Start)
	if tx == nil || err != nil || q.Tenant <= 0 || q.Book <= 0 || q.Store <= 0 || q.Post <= 0 || q.Subject == "" || a.Store != strconv.FormatInt(q.Store, 10) {
		return per.EntryArrangement{}, orgfacts.ErrInvalid
	}
	set := postSelection{IssuePosition: q, terms: &terms, day: day}
	if err = set.position(ctx, tx); err != nil {
		return per.EntryArrangement{}, err
	}
	if err = set.supervisors(ctx, tx); err != nil {
		return per.EntryArrangement{}, err
	}
	return terms.Check(action)
}

// postSelection 只用于一次授权查询，不缓存工资或身份信息。
type postSelection struct {
	IssuePosition                 // 授权范围
	terms         *per.IssueTerms // 本次用工安排
	day           time.Time       // 实际入职业务日
	reportsTo     string          // 岗位带出的上级岗位
}

// position 复用席位的组织与政策核验。此时不分配任何号码或席位。
func (x *postSelection) position(ctx context.Context, tx *ent.Tx) error {
	a := &x.terms.Arrangement
	row, err := tx.HcmPerPostVersion.Query().Where(v.TenantID(x.Tenant), v.BookID(x.Book), v.OrgID(x.Store), v.ID(x.Post),
		v.CompanyKey(a.Company), v.EmployerKey(a.Company), v.PositionKey(a.Position), v.ReplacedByIsNil(),
		v.ValidFromLTE(x.day), v.Or(v.ValidUntilIsNil(), v.ValidUntilGT(x.day))).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return orgfacts.ErrMissing
	}
	if err != nil {
		return err
	}
	// 岗位只提供建议上级，能否选择仍取决于有效任职和本次授权。
	if row.ReportsTo != nil {
		x.reportsTo = *row.ReportsTo
	}
	a.Department, a.Location = strconv.FormatInt(row.DepartmentID, 10), row.LocationKey
	return x.approved(ctx, tx, row)
}

// approved 岗位启用须有实际组织、部门和覆盖整版的双核依据。
func (x *postSelection) approved(ctx context.Context, tx *ent.Tx, row *ent.HcmPerPostVersion) error {
	c := seatCatalog{tenant: x.Tenant, posts: []*ent.HcmPerPostVersion{row}}
	if err := c.checkOrganizations(ctx, tx); err != nil {
		return err
	}
	if err := c.loadPolicies(ctx, tx); err != nil {
		return err
	}
	period, ok := c.policies[row.PolicyID]
	if !ok || row.DepartmentID <= 0 || !seatCovers(period, seatDates(row.ValidFrom, row.ValidUntil)) {
		return orgfacts.ErrMissing
	}
	return nil
}

// supervisors 权限内任职还须按实际生效日复查，禁止借候选文本越权。
func (x *postSelection) supervisors(ctx context.Context, tx *ent.Tx) error {
	x.terms.Suggested, x.terms.Eligible = nil, nil
	rows, err := tx.HcmPerSegment.Query().Where(s.TenantID(x.Tenant), s.IDIn(x.Segments...), s.ReplacedByIsNil(),
		s.ValidFromLTE(x.day), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(x.day))).ForShare().All(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	// 先归并全部获权段所属工作，避免为每个候选单独查雇佣。
	jobs := map[int64]bool{}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.EmploymentID)
		jobs[r.EmploymentID] = jobs[r.EmploymentID] || r.PositionKey == x.reportsTo && x.reportsTo != ""
	}
	active, err := tx.HcmPerEmployment.Query().Where(e.TenantID(x.Tenant), e.IDIn(ids...), e.ValidFromLTE(x.day),
		e.Or(e.ValidUntilIsNil(), e.ValidUntilGT(x.day))).ForShare().All(ctx)
	if err != nil {
		return err
	}
	return x.eligible(ctx, tx, eligibleJobs(active, jobs))
}

// eligibleJobs 兼职与主岗同时符合时同一自然人只列一次。
func eligibleJobs(rows []*ent.HcmPerEmployment, suggested map[int64]bool) map[int64]bool {
	people := map[int64]bool{}
	for _, job := range rows {
		people[job.PersonID] = people[job.PersonID] || suggested[job.ID]
	}
	return people
}

// eligible 合并的旧档案和员工本人不能单独成为建议上级。
func (x *postSelection) eligible(ctx context.Context, tx *ent.Tx, active map[int64]bool) error {
	ids := make([]int64, 0, len(active))
	for id := range active {
		ids = append(ids, id)
	}
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(x.Tenant), p.IDIn(ids...), p.PersonKeyNEQ(x.Subject),
		p.CanonicalIDIsNil(), p.State("ACTIVE")).ForShare().All(ctx)
	if err != nil {
		return err
	}
	// 候选依据是当前有效根，合并前的名字或旧键不单独提供选择。
	for _, r := range rows {
		x.terms.Eligible = append(x.terms.Eligible, r.PersonKey)
		if active[r.ID] {
			x.terms.Suggested = append(x.terms.Suggested, r.PersonKey)
		}
	}
	return nil
}
