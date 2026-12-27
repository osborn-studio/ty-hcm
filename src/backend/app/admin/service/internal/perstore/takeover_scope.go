// 查重冲突在经办人过滤前按全企业候选引用重建，不向调用方显示隐藏范围。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/flow"
	"slices"
	"time"
)

// DocketFilter 依当前修订和可验证的执行凭据排除已办结单。
type DocketFilter func([]*ent.HcmPerDocket) ([]*ent.HcmPerDocket, error)

// CandidateScope 同名组、在办登记和在职主店共同限定授予范围。
type CandidateScope struct {
	Tenant     int64        // 受控企业。
	Day        time.Time    // 当前账套日。
	People     []int64      // 候选档案及别名。
	Stores     []int64      // 受影响门店，不按操作者过滤。
	InProgress DocketFilter // 复用组织依赖的办结判定。
}

// Load 在办单和在职段均批量查，结果排序后纳入预览签署。
func (c *CandidateScope) Load(ctx context.Context, tx *ent.Tx) error {
	drafts, err := c.dockets(ctx, tx)
	if err != nil {
		return err
	}
	for _, v := range drafts {
		c.Stores = append(c.Stores, v.OrgID)
		// 原单已按来源核实两侧，同店不需要第二个组织，跨店不能漏掉接收店。
		if v.OtherOrgID != nil {
			c.Stores = append(c.Stores, *v.OtherOrgID)
		}
	}
	return c.primary(ctx, tx)
}

// dockets 同根档案按编号命中，只有未填编号的登记可以稳定人员键补查。
func (c *CandidateScope) dockets(ctx context.Context, tx *ent.Tx) ([]*ent.HcmPerDocket, error) {
	slices.Sort(c.People)
	c.People = slices.Compact(c.People)
	keys, err := tx.HcmPerPerson.Query().Where(p.TenantID(c.Tenant), p.IDIn(c.People...)).ForShare().Select(p.FieldPersonKey).Strings(ctx)
	if err != nil {
		return nil, err
	}
	if c.InProgress == nil || len(keys) != len(c.People) || slices.Contains(keys, "") {
		return nil, flow.ErrConflict
	}
	// 不能以展示阶段代替是否已办结，也不能从其他人的登记借到受限门店。
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(c.Tenant),
		d.Or(d.PersonIDIn(c.People...), d.And(d.PersonIDIsNil(), d.SubjectKeyIn(keys...)))).
		Select(d.FieldTenantID, d.FieldBookID, d.FieldCaseID, d.FieldRevisionID, d.FieldOrgID, d.FieldOtherOrgID).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return c.InProgress(rows)
}

// primary 查当前有效雇佣所在的主店。
func (c *CandidateScope) primary(ctx context.Context, tx *ent.Tx) error {
	jobs, err := tx.HcmPerEmployment.Query().Where(e.TenantID(c.Tenant), e.PersonIDIn(c.People...), e.ValidFromLTE(c.Day), e.Or(e.ValidUntilIsNil(), e.ValidUntilGT(c.Day))).IDs(ctx)
	if err != nil {
		return err
	}
	// 历史已替换的任职不再定义当前主店。
	rows, err := tx.HcmPerSegment.Query().Where(s.TenantID(c.Tenant), s.EmploymentIDIn(jobs...), s.ReplacedByIsNil(), s.Kind("PRIMARY"),
		s.ValidFromLTE(c.Day), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(c.Day))).Select(s.FieldOrgID).All(ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		c.Stores = append(c.Stores, v.OrgID)
	}
	slices.Sort(c.Stores)
	c.Stores = slices.Compact(c.Stores)
	return nil
}
