// 核准时同事务处理前版、后版、计数器和实际使用事实。
package perstore

import (
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// publish 核实依赖后方可改变任一行，后续拒绝均返回给事务所有者回滚。
func (x *policyDesk) publish(d PolicyDecision, s policySpec) (*ent.HcmPerPolicy, error) {
	counter, err := x.prepareCounter(s)
	if err != nil {
		return nil, err
	}
	if err = x.checkedClose(d, s); err != nil {
		return nil, err
	}
	// 先核准后发布才能通过数据库的真实采用检查。
	v, err := x.decision("CONFIRMED")
	if err != nil {
		return nil, err
	}
	if err = x.publishLinks(s, counter); err != nil {
		return nil, err
	}
	return v, nil
}

// checkedClose 在开始修改任何一行前核实已批依赖和前版。
func (x *policyDesk) checkedClose(d PolicyDecision, s policySpec) error {
	if err := x.checkRelease(s); err != nil {
		return err
	}
	// 启用、锁期、岗位、容量、核算没有完成原预约复核就不能发布。
	if x.Impact == nil && x.next.Kind == "APPROVAL" && s.route == nil {
		return roles.ErrForbidden
	}
	if x.Impact != nil {
		if err := x.Impact(s.impact(x)); err != nil {
			return err
		}
	}
	return x.closePrior(d)
}

// publishLinks 原事务中落关联事实，任一步失败都不能交付成功结果。
func (x *policyDesk) publishLinks(s policySpec, c policyCounter) error {
	switch {
	case s.route != nil:
		return x.publishFlow(s.route)
	case s.lock != nil:
		return x.period(s.lock)
	case s.post != nil:
		return x.roster(s.post)
	case s.capacity != nil:
		return x.limit(s.capacity)
	default:
		return c.publish(x)
	}
}

// closePrior 前后日期相同只允许一次明确的未采用作废。有限期原件不得改写。
func (x *policyDesk) closePrior(d PolicyDecision) error {
	a, n := x.prior, x.next
	if a == nil {
		if d.Previous != 0 || d.Void {
			return roles.ErrConflict
		}
		return nil
	}
	if d.Previous != a.ID || a.ClosedBy != nil || n.RevisionNo <= a.RevisionNo || n.ValidFrom.Before(a.ValidFrom) {
		return roles.ErrConflict
	}
	return x.handover(d)
}

// handover 原引用只保存首次后继，不把同日更正改写到更早的收口记录中。
func (x *policyDesk) handover(d PolicyDecision) error {
	a, n := x.prior, x.next
	body, err := normalizedSpec(a.Spec)
	if err != nil || digest(body) != a.Digest || a.ApprovalRef == "" {
		return roles.ErrConflict
	}
	// 同日起时只能作废尚未采用的核准件。
	if n.ValidFrom.Equal(a.ValidFrom) {
		if !d.Void || a.State != "CONFIRMED" {
			return roles.ErrForbidden
		}
		return x.voidPrior()
	}
	if d.Void || a.ValidUntil != nil {
		return roles.ErrConflict
	}
	return x.tx.HcmPerPolicy.UpdateOne(a).Where(p.Version(a.Version), p.ClosedByIsNil()).SetValidUntil(n.ValidFrom).
		SetClosedBy(n.ID).AddVersion(1).Exec(x.ctx)
}

// voidPrior 用与数据库提交保护完全相同的七表采用定义，禁止用前端提供的未用标志。
func (x *policyDesk) voidPrior() error {
	used, err := x.tx.HcmPerPolicy.Query().Where(p.TenantID(x.Tenant), p.ID(x.prior.ID), func(s *sql.Selector) {
		s.Where(sql.ExprP("per_policy_adopted(hcm_per_policy)"))
	}).Exist(x.ctx)
	if err != nil {
		return err
	}
	if used {
		return roles.ErrForbidden
	}
	return x.tx.HcmPerPolicy.UpdateOne(x.prior).Where(p.Version(x.prior.Version), p.State("CONFIRMED")).
		SetState("VOIDED").SetVoidedAt(x.Now.UTC().Truncate(time.Microsecond)).AddVersion(1).Exec(x.ctx)
}
