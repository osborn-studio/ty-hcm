// 待核原件必须能在原账套和当前身份下准确还原。历史已经结束的来源不参与补件。
package allocation

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// missingSource 仅为受理时真实存在、有效或已预约、且尚无已核历史的原件提供补证。
func (x *operation) missingSource(q SourceRequest) (grantbasis.Grant, error) {
	var v grantbasis.Grant
	if q.Row <= 0 || q.User == 0 || q.Version <= 0 || q.Binding <= 0 || !q.Evidence.Valid() {
		return v, roles.ErrInvalid
	}
	if err := x.targetAccount(q.User); err != nil {
		return v, err
	}
	if q.Binding != x.target.BindingID || x.target.PersonKey == x.catalog.ManagerKey(x.actor.UserID) {
		return v, roles.ErrForbidden
	}
	at, err := x.original(q)
	if err != nil {
		return v, roles.ErrConflict
	}
	v = grantbasis.Grant{Tenant: int64(x.actor.TenantID), Book: x.actor.BookID, Kind: q.Kind, Row: q.Row, Binding: q.Binding,
		At: x.now, Person: x.target.PersonKey, From: at.Format(time.RFC3339Nano)}
	// 同号不同原表分开核对。过期、撤销或者曾有工作来源都不能重授旧键。
	rows, err := x.tx.HcmPerGrantBasis.Query().Where(sourceOf(v)).Limit(2).All(x.ctx)
	if err != nil {
		return v, err
	}
	if len(rows) > 1 || len(rows) == 1 && !pendingBasis(rows[0], v) {
		return v, roles.ErrConflict
	}
	return v, nil
}

// pendingBasis 待核仅可属于原人员绑定，且必须仍在当次核准的授权期间。
func pendingBasis(r *ent.HcmPerGrantBasis, v grantbasis.Grant) bool {
	return r.Kind == "PENDING" && r.State == "PENDING" && r.BindingID == v.Binding && r.SourceKey == v.Kind &&
		r.AccessLinkID == nil && r.StartAt.Before(v.At) && (r.EndAt == nil || r.EndAt.After(v.At))
}

// sourceOf 核准类型与工作稳定键都指原表，不接受另一授权同号。
func sourceOf(v grantbasis.Grant) predicate.HcmPerGrantBasis {
	return b.And(b.TenantID(v.Tenant), b.BookID(v.Book), b.GrantRowID(v.Row), b.Or(b.SourceKey(v.Kind), b.SourceKeyHasPrefix(v.Kind+".")))
}

// endPending 不改申请时的原文或凭据，另起已核实的依据行。
func (x *operation) endPending(v grantbasis.Grant) error {
	return x.tx.HcmPerGrantBasis.Update().Where(sourceOf(v), b.State("PENDING"), b.BindingID(v.Binding)).
		SetEndAt(x.now).SetUpdatedAt(x.now).AddVersion(1).Exec(x.ctx)
}

// original 三张原表共用身份判定，只有受托方绑定能作为委托来源。
func (x *operation) original(q SourceRequest) (time.Time, error) {
	tenant, book, member := int64(x.actor.TenantID), x.actor.BookID, int64(x.target.MembershipID)
	switch q.Kind {
	case grantbasis.Assignment:
		row, err := x.tx.HcmAssignment.Query().Where(a.TenantID(tenant), a.BookID(book), a.ID(q.Row), a.Version(q.Version),
			a.MembershipID(member), a.BindingID(q.Binding), a.ValidUntilGT(x.now), a.Or(a.RevokedAtIsNil(), a.RevokedAtGT(x.now))).Only(x.ctx)
		if err != nil {
			return time.Time{}, err
		}
		return row.ValidFrom, nil
	case grantbasis.Direct:
		row, err := x.tx.HcmDirectGrant.Query().Where(g.TenantID(tenant), g.BookID(book), g.ID(q.Row), g.Version(q.Version),
			g.MembershipID(member), g.UserID(int64(q.User)), g.BindingID(q.Binding), g.ValidUntilGT(x.now), g.Or(g.RevokedAtIsNil(), g.RevokedAtGT(x.now))).Only(x.ctx)
		if err != nil {
			return time.Time{}, err
		}
		return row.ValidFrom, nil
	case grantbasis.Delegation:
		return x.delegatedOrigin(q)
	default:
		return time.Time{}, roles.ErrInvalid
	}
}

// delegatedOrigin 委托补件须另核原委托双方仍然有资格。
func (x *operation) delegatedOrigin(q SourceRequest) (time.Time, error) {
	row, err := x.tx.HcmDelegation.Query().Where(d.TenantID(int64(x.actor.TenantID)), d.BookID(x.actor.BookID), d.ID(q.Row), d.Version(q.Version),
		d.DelegateMemberID(int64(x.target.MembershipID)), d.DelegateBindingID(q.Binding), d.ValidUntilGT(x.now), d.Or(d.RevokedAtIsNil(), d.RevokedAtGT(x.now))).Only(x.ctx)
	if err != nil {
		return time.Time{}, err
	}
	return row.ValidFrom, x.verifyDelegation(row)
}
