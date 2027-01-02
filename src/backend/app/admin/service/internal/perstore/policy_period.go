// 政策与派生事实使用同一事务和同一生效日，切换后仍保留原件的签认关系。
package perstore

import (
	"slices"
	"time"

	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperperiodlock"
	"go-wind-admin/app/admin/service/internal/roles"
)

// checkRelease 除首版外还须保持实际作用键一致。旧内容无法核实就停止换版。
func (x *policyDesk) checkRelease(s policySpec) error {
	if s.enable != nil && s.enable.From != x.next.ValidFrom.Format(time.DateOnly) {
		return roles.ErrConflict
	}
	if x.prior != nil && x.prior.State == "CONFIRMED" {
		old, err := parsePolicy(x.key.kind, x.prior.Spec)
		if err != nil || !s.sameTarget(old) {
			return roles.ErrConflict
		}
	}
	// 依赖须在核对当下重读，提前失败时不收口。
	if s.enable != nil {
		return x.checkEnable(s)
	}
	if s.duty != nil {
		return x.checkDuty(s.duty)
	}
	if s.post != nil {
		return x.currentPost(s.post)
	}
	if s.capacity != nil {
		return x.coverage(s.capacity)
	}
	return nil
}

// sameTarget 同一稳定键不得改挂企业、雇主、额度、编号域或锁期业务。
func (s policySpec) sameTarget(old policySpec) bool {
	if old.Subtype != s.Subtype || old.Company != s.Company || old.Zone != s.Zone || !slices.Equal(s.Books, old.Books) || !slices.Equal(s.Units, old.Units) {
		return false
	}
	switch {
	case s.route != nil:
		return s.route.Form == old.route.Form && s.route.Object == old.route.Object
	// 岗位和额度不能另起业务键。
	case s.post != nil:
		return s.post.Position == old.post.Position && s.post.Quota == old.post.Quota && s.post.Employer == old.post.Employer
	case s.capacity != nil:
		return s.capacity.Position == old.capacity.Position && s.capacity.Quota == old.capacity.Quota
	case s.lock != nil:
		return s.lock.Code == old.lock.Code
	default:
		return s.sameBusiness(old)
	}
}

// sameBusiness 启用主体与核算组也只能在原键上续版。
func (s policySpec) sameBusiness(old policySpec) bool {
	switch {
	case s.enable != nil:
		return s.enable.Employer == old.enable.Employer
	case s.duty != nil:
		return s.duty.Group == old.duty.Group
	case s.pay != nil:
		return s.pay.Group == old.pay.Group
	default:
		return s.Series == old.Series
	}
}

// period 锁定原行只收短有效日期，绝不修改原生效时刻、公司或批准依据。
func (x *policyDesk) period(s *lockPolicy) error {
	n := x.next
	if a := x.prior; a != nil {
		count, err := x.tx.HcmPerPeriodLock.Update().Where(l.TenantID(x.Tenant), l.BookID(x.Book), l.CompanyKey(s.Company),
			l.BusinessCode(s.Code), l.ValidFrom(a.ValidFrom), l.ValidUntilIsNil(), l.RevokedAtIsNil(), l.PolicyID(a.ID)).
			SetValidUntil(n.ValidFrom).AddVersion(1).Save(x.ctx)
		if err != nil {
			return err
		}
		if count != 1 {
			return roles.ErrConflict
		}
	}
	// 同业务任何重叠锁均由排他约束拒绝，调用方须回滚整笔事务。
	return x.tx.HcmPerPeriodLock.Create().SetTenantID(x.Tenant).SetBookID(x.Book).SetCompanyKey(s.Company).SetBusinessCode(s.Code).
		SetPolicyID(n.ID).SetValidFrom(n.ValidFrom).SetNillableValidUntil(n.ValidUntil).SetProofKey(n.ApprovalRef).SetActivatedAt(s.At).Exec(x.ctx)
}

// covers 左闭右开区间必须被同一依据完整覆盖，开放末段不能借有限期依据。
func (x *policyDesk) covers(from time.Time, until *time.Time) bool {
	n := x.next
	return !from.After(n.ValidFrom) && (until == nil || n.ValidUntil != nil && !until.Before(*n.ValidUntil))
}
