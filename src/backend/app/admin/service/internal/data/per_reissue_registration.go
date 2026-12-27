// 重开在原人员命令中检查新号条件、本人原账号和两单关联，不提前分配号码。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CheckReissue 仅校验本公司原号或当前核准的可发余额，新单送审仍须另行留额。
func (q NumberRequest) CheckReissue(ctx context.Context, tx *ent.Tx) error {
	no, err := q.Lookup.Resolve()
	if err != nil {
		return err
	}
	if no != "" {
		_, err = q.reuse(ctx, tx, no)
		return err
	}
	// 没有原号才需要可用的核准号段。
	s, err := q.lockSeries(ctx, tx)
	if err != nil {
		return err
	}
	if err = staffAvailability(s); err != nil {
		return err
	}
	if _, err = q.lockedStaffRule(ctx, tx, s); err != nil {
		return err
	}
	return q.checkBalance(ctx, tx, s)
}

// pendingAgain 原单尚未激活时只复用原登记已核准、未换绑且仍禁登的专号。
func (in EntryRegistration) pendingAgain(ctx context.Context, tx *ent.Tx, access *ent.HcmPerEntryAccessCreate) error {
	o := in.Owner
	if o == nil || o.Binding != 0 || in.Login != "" || in.Name != "" || in.PendingSource <= 0 {
		return roles.ErrInvalid
	}
	r, err := tx.HcmPerEntryAccess.Query().Where(a.ID(in.PendingSource), a.TenantID(int64(in.Tenant)), a.BookID(in.Book), a.UserID(int64(o.User)),
		a.MemberID(int64(o.Member)), a.Epoch(o.Epoch), a.Dedicated(true), a.BindingIDIsNil(), a.State("CANCELLED"), a.ExpiresAtGT(in.At)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if err = in.pendingProof(ctx, tx, r); err != nil {
		return err
	}
	access.SetUserID(r.UserID).SetMemberID(r.MemberID).SetEpoch(r.Epoch).SetDedicated(true).SetState("PENDING")
	return nil
}

// pendingProof 本次本人、公司、核准登记和专号代次必须仍完全对应。
func (in EntryRegistration) pendingProof(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess) error {
	if err := in.Owner.activeMember(ctx, tx, in.Tenant, in.At); err != nil {
		return err
	}
	e, err := tx.HcmAccountEpoch.Get(ctx, r.UserID)
	if err != nil {
		return err
	}
	if e.Version != r.Epoch {
		return roles.ErrConflict
	}
	if err = entryProof(tx.User.Query().Where(user.TenantID(in.Tenant), user.ID(in.Owner.User), user.StatusEQ(user.StatusPending), user.DeletedAtIsNil()).Exist(ctx)); err != nil {
		return err
	}
	return in.unbound(ctx, tx, r)
}

// unbound 未激活专号不得在核实后已经绑定他人。
func (in EntryRegistration) unbound(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess) error {
	bound, err := tx.HcmPersonBinding.Query().Where(b.UserID(r.UserID), b.EndedAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if bound {
		return roles.ErrConflict
	}
	return entryProof(tx.HcmPerRegistration.Query().Where(g.ID(r.RegistrationID), g.TenantID(r.TenantID), g.IssueBookID(r.BookID), g.CaseID(r.CaseID),
		g.SubjectKey(in.Subject), g.CompanyKey(in.Company), g.VerifiedRef(in.VerifiedRef), g.AliasIDIsNil(), g.State("VERIFIED")).Exist(ctx))
}
