// 编制变动按名册和实际占用单位核实，不以当前在岗人数代替已预占席位。
package perstore

import (
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	post "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// coverage 核准名册原件、版号和容量期间须全部吻合，其他门店不能借用额度键。
func (x *policyDesk) coverage(s *capacityPolicy) error {
	row, err := x.tx.HcmPerPostVersion.Query().Where(post.ID(s.Post), post.TenantID(x.Tenant), post.CompanyKey(s.Company),
		post.OrgID(s.Units[0]), post.BookID(x.Book), post.PositionKey(s.Position), post.QuotaKey(s.Quota), post.ReplacedByIsNil()).ForShare().Only(x.ctx)
	if err != nil {
		return err
	}
	if !x.covers(row.ValidFrom, row.ValidUntil) {
		return roles.ErrConflict
	}
	return x.rosterCoverage(s, row)
}

// rosterCoverage 取名册实际依据，不能仅凭一条同名岗位。
func (x *policyDesk) rosterCoverage(s *capacityPolicy, row *ent.HcmPerPostVersion) error {
	v, err := x.tx.HcmPerPolicy.Query().Where(p.TenantID(x.Tenant), p.ID(row.PolicyID), p.Kind("APPROVAL"), p.State("CONFIRMED"),
		p.RevisionNo(s.Revision)).ForShare().Only(x.ctx)
	if err != nil {
		return err
	}
	// 按单据原文重算，不能只接受表面版本。
	body, err := normalizedSpec(v.Spec)
	if err != nil || digest(body) != v.Digest {
		return roles.ErrConflict
	}
	spec, err := parsePolicy(v.Kind, v.Spec)
	if err != nil || spec.post == nil || spec.post.OrgVersion != row.OrgVersionID || spec.post.Quota != s.Quota || !x.covers(v.ValidFrom, v.ValidUntil) {
		return roles.ErrConflict
	}
	return x.heldUnits(s)
}

// heldUnits 释放的纯预占不再占位，已转实的历史仍按实际日期计算。有限后版不得遗落更晚的预留。
func (x *policyDesk) heldUnits(s *capacityPolicy) error {
	rows, err := x.tx.HcmPerSeat.Query().Where(SeatPeriod, u.TenantID(x.Tenant), u.QuotaKey(s.Quota), u.SupersededByIsNil(),
		u.Or(u.StateIn("HELD", "USED"), u.SegmentIDNotNil()), u.Or(u.ValidUntilIsNil(), u.ValidUntilGT(x.next.ValidFrom))).
		Order(ent.Asc(u.FieldID)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	units, err := SeatUnits(x.ctx, x.tx, rows, map[string]SeatScope{s.Quota: {Company: s.Company, Org: s.Units[0]}})
	if errors.Is(err, orgfacts.ErrConflict) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	return x.checkSeatLimit(s, rows, units)
}

// checkSeatLimit 映射后的单位必须位于有效版本内且足以覆盖后续在办。
func (x *policyDesk) checkSeatLimit(s *capacityPolicy, rows []*ent.HcmPerSeat, units map[int64]int32) error {
	for _, row := range rows {
		// 核准容量不能小于任一已核单位的序号。
		if units[row.ID] > *s.Limit {
			return roles.ErrConflict
		}
		if until := x.next.ValidUntil; until != nil && (row.ValidUntil == nil || row.ValidUntil.After(*until)) {
			return roles.ErrConflict
		}
	}
	return nil
}

// limit 新旧版同日交接，不改旧额度值和历史单位。
func (x *policyDesk) limit(s *capacityPolicy) error {
	n := x.next
	if a := x.prior; a != nil {
		count, err := x.tx.HcmPerCapacity.Update().Where(c.TenantID(x.Tenant), c.PolicyID(a.ID), c.QuotaKey(s.Quota), c.CompanyKey(s.Company),
			c.OrgID(s.Units[0]), c.PositionKey(s.Position), c.SupersededByIsNil(), c.ValidUntilIsNil(), c.ValidFrom(a.ValidFrom)).
			SetValidUntil(n.ValidFrom).AddVersion(1).Save(x.ctx)
		if err != nil {
			return err
		}
		if count != 1 {
			return roles.ErrConflict
		}
	}
	// 排他约束覆盖跨账套的同一业务键。
	return x.tx.HcmPerCapacity.Create().SetTenantID(x.Tenant).SetPolicyID(n.ID).SetCompanyKey(s.Company).SetOrgID(s.Units[0]).
		SetPositionKey(s.Position).SetQuotaKey(s.Quota).SetLimitCount(*s.Limit).SetValidFrom(n.ValidFrom).SetNillableValidUntil(n.ValidUntil).Exec(x.ctx)
}
