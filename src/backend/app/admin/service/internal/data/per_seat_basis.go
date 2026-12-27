// 在锁内重读未替代的岗位名册和额度，校验公司、门店、岗位与额度一一对应。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// seatPlace 业务岗位不按办理账套拆池。
type seatPlace struct {
	company  string // 公司
	org      int64  // 门店
	position string // 稳定岗位
}

// seatCatalog 企业锁内一次批量查询所需的核准依据。
type seatCatalog struct {
	tenant     int64                     // 限定同企业
	places     map[seatPlace]string      // 稳定岗位至额度
	quotas     map[string]seatPlace      // 额度至岗位
	posts      []*ent.HcmPerPostVersion  // 未被替代的核准名册
	capacities []*ent.HcmPerCapacity     // 未被替代的额度版
	policies   map[int64]orgfacts.Period // 经双人核准的政策适用期
}

// limits 同批不能以两个额度键分别领同一岗位，也不能让两个岗位用同一额度。
func (q *SeatOrder) limits(ctx context.Context, tx *ent.Tx) ([]per.SeatLimit, error) {
	b := seatCatalog{tenant: q.Document.TenantID, places: make(map[seatPlace]string), quotas: make(map[string]seatPlace)}
	if len(q.Jobs) == 0 {
		return nil, orgfacts.ErrMissing
	}
	// 先确定查询全集，避免按行补锁。
	q.fixed = ""
	if err := b.indexJobs(*q); err != nil {
		return nil, err
	}
	if err := b.load(ctx, tx); err != nil {
		return nil, err
	}
	if len(b.posts) == 0 && len(b.capacities) == 0 && q.Original.OriginalUnit() != "" {
		return q.fixedLimit()
	}
	return b.checkedLimits(q.Jobs)
}

// indexJobs 按双向键检查整单。
func (b seatCatalog) indexJobs(q SeatOrder) error {
	for _, j := range q.Jobs {
		p := seatPlace{j.Company, j.OrgID, j.Position}
		if !j.valid() || j.OrgID <= 0 && q.Original.OriginalUnit() == "" {
			return orgfacts.ErrInvalid
		}
		if !b.matches(p, j.Need.Quota) {
			return orgfacts.ErrConflict
		}
		b.places[p], b.quotas[j.Need.Quota] = j.Need.Quota, p
	}
	return nil
}

// matches 同时校验两个方向，包括另一账套或日期不重叠的异键。
func (b seatCatalog) matches(p seatPlace, key string) bool {
	slot, known := b.quotas[key]
	return (!known || slot == p) && (b.places[p] == "" || b.places[p] == key)
}

// load 按主键升序读两个方向的命中项，历史被替代版本不参与。
func (b *seatCatalog) load(ctx context.Context, tx *ent.Tx) error {
	posts, limits := b.predicates()
	var err error
	b.posts, err = tx.HcmPerPostVersion.Query().Where(hcmperpostversion.TenantID(b.tenant),
		hcmperpostversion.ReplacedByIsNil(), hcmperpostversion.Or(posts...)).Order(ent.Asc(hcmperpostversion.FieldID)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	// 减编、换键和跨账预约必须使用同一批次视图。
	b.capacities, err = tx.HcmPerCapacity.Query().Where(hcmpercapacity.TenantID(b.tenant),
		hcmpercapacity.SupersededByIsNil(), hcmpercapacity.Or(limits...)).Order(ent.Asc(hcmpercapacity.FieldID)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	if err = b.checkOrganizations(ctx, tx); err != nil {
		return err
	}
	return b.loadPolicies(ctx, tx)
}

// predicates 按额度和真实三元组并查，不能仅凭申请自报的额度定位。
func (b seatCatalog) predicates() ([]predicate.HcmPerPostVersion, []predicate.HcmPerCapacity) {
	var posts []predicate.HcmPerPostVersion
	var limits []predicate.HcmPerCapacity
	for p, key := range b.places {
		posts = append(posts, hcmperpostversion.QuotaKey(key), hcmperpostversion.And(hcmperpostversion.CompanyKey(p.company),
			hcmperpostversion.OrgID(p.org), hcmperpostversion.PositionKey(p.position)))
		limits = append(limits, hcmpercapacity.QuotaKey(key), hcmpercapacity.And(hcmpercapacity.CompanyKey(p.company),
			hcmpercapacity.OrgID(p.org), hcmpercapacity.PositionKey(p.position)))
	}
	return posts, limits
}

// checkOrganizations 岗位必须落在真实有效组织版，不能只核当前组织号。
func (b seatCatalog) checkOrganizations(ctx context.Context, tx *ent.Tx) error {
	ids := make([]int64, 0, len(b.posts))
	for _, p := range b.posts {
		ids = append(ids, p.OrgVersionID)
	}
	rows, err := tx.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(b.tenant), hcmorgversion.IDIn(ids...),
		hcmorgversion.Status("ON")).Order(ent.Asc(hcmorgversion.FieldID)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	return b.checkPosts(rows)
}

// checkPosts 逐个对照实际组织、版本和日期。
func (b seatCatalog) checkPosts(rows []*ent.HcmOrgVersion) error {
	byID := make(map[int64]*ent.HcmOrgVersion)
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, p := range b.posts {
		o := byID[p.OrgVersionID]
		if o == nil || o.OrgID != p.OrgID || !seatCovers(seatDates(o.ValidFrom, o.ValidUntil), seatDates(p.ValidFrom, p.ValidUntil)) {
			return orgfacts.ErrConflict
		}
	}
	return nil
}

// loadPolicies 只认已核准且覆盖整个引用版本的岗位和额度政策，用途与摘要由政策入口另验。
func (b *seatCatalog) loadPolicies(ctx context.Context, tx *ent.Tx) error {
	ids := make([]int64, 0, len(b.posts)+len(b.capacities))
	for _, p := range b.posts {
		ids = append(ids, p.PolicyID)
	}
	for _, c := range b.capacities {
		ids = append(ids, c.PolicyID)
	}
	// 未核、作废和旧兼容版均不能承接新预留。
	rows, err := tx.HcmPerPolicy.Query().Where(hcmperpolicy.TenantID(b.tenant), hcmperpolicy.IDIn(ids...),
		hcmperpolicy.State("CONFIRMED"), hcmperpolicy.Kind("APPROVAL")).Order(ent.Asc(hcmperpolicy.FieldID)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	b.policies = make(map[int64]orgfacts.Period)
	for _, p := range rows {
		b.policies[p.ID] = seatDates(p.ValidFrom, p.ValidUntil)
	}
	return nil
}

// seatDates PostgreSQL date 本身就是业务日期，不能再按机器的当地时区换日。
func seatDates(start time.Time, end *time.Time) orgfacts.Period {
	p := orgfacts.Period{From: start.Format(time.DateOnly)}
	if end != nil {
		p.Until = end.Format(time.DateOnly)
	}
	return p
}

// seatCovers 无界尾只由无界版本承担，缺少生效日不是有效依据。
func seatCovers(p, x orgfacts.Period) bool {
	return p.From != "" && p.From <= x.From && (p.Until == "" || x.Until != "" && x.Until <= p.Until)
}

// checkedLimits 先核岗位名册再核额度，每版容量必须完整落在同一岗位版本里。
func (b seatCatalog) checkedLimits(jobs []SeatJob) ([]per.SeatLimit, error) {
	periods := make(map[string][]orgfacts.Period)
	for _, p := range b.posts {
		span := seatDates(p.ValidFrom, p.ValidUntil)
		if !b.matches(seatPlace{p.CompanyKey, p.OrgID, p.PositionKey}, p.QuotaKey) || !seatCovers(b.policies[p.PolicyID], span) {
			return nil, orgfacts.ErrConflict
		}
		periods[p.QuotaKey] = append(periods[p.QuotaKey], span)
	}
	// 免占和支援仍须有真实岗位。
	for _, j := range jobs {
		if !seatCovered(periods[j.Need.Quota], j.Need.Period) {
			return nil, orgfacts.ErrMissing
		}
	}
	return b.alignedLimits(periods)
}

// seatCovered 查询按主键加锁，按日期查找每个相接版本，不能假定主键即时间顺序。
func seatCovered(rows []orgfacts.Period, need orgfacts.Period) bool {
	day := need.From
	for range rows {
		end := seatWindowEnd(rows, day)
		// 没有版本推进时说明期间中间缺日。
		if end == day {
			return false
		}
		if end == "" || need.Until != "" && end >= need.Until {
			return true
		}
		day = end
	}
	return false
}

// alignedLimits 限额缺日和零额度由统一切片算法分别报告。
func (b seatCatalog) alignedLimits(periods map[string][]orgfacts.Period) ([]per.SeatLimit, error) {
	limits := make([]per.SeatLimit, 0, len(b.capacities))
	for _, c := range b.capacities {
		span := seatDates(c.ValidFrom, c.ValidUntil)
		if !b.matches(seatPlace{c.CompanyKey, c.OrgID, c.PositionKey}, c.QuotaKey) || !seatCovers(b.policies[c.PolicyID], span) {
			return nil, orgfacts.ErrConflict
		}
		// 容量跨越两版即使总期间覆盖也不允许。
		found := false
		for _, p := range periods[c.QuotaKey] {
			found = found || seatCovers(p, span)
		}
		if !found {
			return nil, orgfacts.ErrConflict
		}
		limits = append(limits, per.SeatLimit{Quota: c.QuotaKey, Limit: c.LimitCount, Period: span, Version: c.ID})
	}
	return limits, nil
}

// seatWindowEnd 依据排他期间唯一定位当日版本，无覆盖时返回原日。
func seatWindowEnd(rows []orgfacts.Period, day string) string {
	for _, r := range rows {
		if r.From <= day && (r.Until == "" || day < r.Until) {
			return r.Until
		}
	}
	return day
}
