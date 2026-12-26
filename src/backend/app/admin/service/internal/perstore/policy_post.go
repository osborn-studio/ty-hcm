// 岗位名册明确核对实际岗位和组织版本，当前账号的岗位不能代替历史名册。
package perstore

import (
	"math"

	"go-wind-admin/app/admin/service/internal/data/ent"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	j "go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/roles"
)

// currentPost 复验实际公司组织有效版、当前岗位归属和上级岗位依据。
func (x *policyDesk) currentPost(s *postPolicy) error {
	if s.Revision != x.next.RevisionNo || s.PositionID > math.MaxUint32 || s.Dept > math.MaxUint32 || x.Tenant > math.MaxUint32 {
		return roles.ErrConflict
	}
	org, err := x.tx.HcmOrgVersion.Query().Where(o.ID(s.OrgVersion), o.TenantID(x.Tenant), o.OrgID(s.Units[0]), o.Status("ON")).ForShare().Only(x.ctx)
	if err != nil {
		return err
	}
	if !x.covers(org.ValidFrom, org.ValidUntil) {
		return roles.ErrConflict
	}
	return x.position(s)
}

// position 原有岗位必须在本企业和已核准组织内启用。
func (x *policyDesk) position(s *postPolicy) error {
	v, err := x.tx.Position.Query().Where(j.TenantID(uint32(x.Tenant)), j.ID(uint32(s.PositionID)), j.OrgUnitID(uint32(s.Dept)),
		j.Code(s.Position), j.StatusEQ(j.StatusOn), j.DeletedAtIsNil()).ForShare().Only(x.ctx)
	if err != nil {
		return err
	}
	if v.StartAt != nil && v.StartAt.After(x.next.ValidFrom) || v.EndAt != nil && (x.next.ValidUntil == nil || x.next.ValidUntil.After(*v.EndAt)) {
		return roles.ErrConflict
	}
	return x.postDependencies(s)
}

// postDependencies 同一额度键跨账套始终属于同一公司、组织与岗位，不能借续版换池。
func (x *policyDesk) postDependencies(s *postPolicy) error {
	same := p.And(p.CompanyKey(s.Company), p.OrgID(s.Units[0]), p.PositionKey(s.Position))
	clash, err := x.tx.HcmPerPostVersion.Query().Where(p.TenantID(x.Tenant), p.Or(p.And(same, p.QuotaKeyNEQ(s.Quota)),
		p.And(p.QuotaKey(s.Quota), p.Not(same)))).Exist(x.ctx)
	if err != nil {
		return err
	}
	if clash {
		return roles.ErrConflict
	}
	return x.postCommitments(s)
}

// postCommitments 已发额度不能越过被收短的岗位版本。
func (x *policyDesk) postCommitments(s *postPolicy) error {
	if x.prior != nil {
		busy, err := x.tx.HcmPerCapacity.Query().Where(c.TenantID(x.Tenant), c.QuotaKey(s.Quota), c.SupersededByIsNil(),
			c.Or(c.ValidUntilIsNil(), c.ValidUntilGT(x.next.ValidFrom))).Exist(x.ctx)
		if err != nil {
			return err
		}
		if busy {
			return roles.ErrConflict
		}
	}
	return x.reportsTo(s)
}

// reportsTo 有上级时必须能回查同企业、公司与账套的有效岗位版。
func (x *policyDesk) reportsTo(s *postPolicy) error {
	if s.Reports == nil {
		return nil
	}
	v, err := x.tx.HcmPerPostVersion.Query().Where(p.TenantID(x.Tenant), p.CompanyKey(s.Company), p.EmployerKey(s.Employer),
		p.BookID(x.Book), p.PositionKey(*s.Reports), p.ReplacedByIsNil(), p.ValidFromLTE(x.next.ValidFrom),
		p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(x.next.ValidFrom))).Order(ent.Asc(p.FieldID)).Limit(2).ForShare().Only(x.ctx)
	if err != nil {
		return err
	}
	// 有效区间不能因跨账套或上级异动漏掉后半段。
	if !x.covers(v.ValidFrom, v.ValidUntil) {
		return roles.ErrConflict
	}
	return nil
}

// roster 整个期间已核实。先收口旧名册，再追加指向本版的原始记录。
func (x *policyDesk) roster(s *postPolicy) error {
	n := x.next
	if a := x.prior; a != nil {
		count, err := x.tx.HcmPerPostVersion.Update().Where(p.TenantID(x.Tenant), p.PolicyID(a.ID), p.ReplacedByIsNil(), p.ValidUntilIsNil(),
			p.BookID(x.Book), p.QuotaKey(s.Quota), p.ValidFrom(a.ValidFrom)).SetValidUntil(n.ValidFrom).Save(x.ctx)
		if err != nil {
			return err
		}
		if count != 1 {
			return roles.ErrConflict
		}
	}
	// 业务岗位号和岗位原件分开保留。
	return x.tx.HcmPerPostVersion.Create().SetTenantID(x.Tenant).SetBookID(x.Book).SetPolicyID(n.ID).SetCompanyKey(s.Company).
		SetEmployerKey(s.Employer).SetOrgID(s.Units[0]).SetOrgVersionID(s.OrgVersion).SetDepartmentID(s.Dept).SetPositionKey(s.Position).
		SetPositionID(s.PositionID).SetNillableReportsTo(s.Reports).SetLocationKey(s.Location).SetQuotaKey(s.Quota).
		SetValidFrom(n.ValidFrom).SetNillableValidUntil(n.ValidUntil).Exec(x.ctx)
}
