// 入职准备使用与直接发单相同的门店范围和绑定。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/roles"
)

// prepareEntry 在本次选账快照下复核门店办理权。
func (w *workSession) prepareEntry(s SelfAccess, store string) (*entrySession, error) {
	if _, err := parseStore(store); err != nil {
		return nil, err
	}
	// 直接发起不接受外部来源。
	e := &entrySession{workSession: w, pageSelection: true, input: &api.PersonnelDraftRequest{ObjectId: store}}
	return e, e.entryAccess(s)
}

// CheckEntryLogin 先查入职办理权限，查不到本人核实依据时一律视为占用。
func (s SelfAccess) CheckEntryLogin(ctx context.Context, q *api.EntryLoginQuery) (*api.EntryLoginResult, error) {
	if !validKey(q.GetLogin()) || q.Registration != "" && !validKey(q.Registration) {
		return nil, roles.ErrInvalid
	}
	return personnelWork(ctx, s, personnelReadOnly, func(w *workSession) (*api.EntryLoginResult, error) {
		e, err := w.prepareEntry(s, q.Store)
		if err != nil {
			return nil, err
		}
		// 只投影四态。
		state, err := e.loginState(q)
		return &api.EntryLoginResult{State: state}, err
	})
}

// loginState 与开户按同一登录名及删除条件查重。
func (e *entrySession) loginState(q *api.EntryLoginQuery) (string, error) {
	u, err := e.Tx.User.Query().Where(user.UsernameEQ(q.Login), user.DeletedAtIsNil()).Select(user.FieldID, user.FieldStatus).Only(e.ctx)
	if ent.IsNotFound(err) {
		return "NONE", nil
	}
	if err != nil {
		return "", err
	}
	// 未证明归属时不能显示其他账号状态。
	ok, err := e.sameLoginOwner(q.Registration, u.ID)
	if err != nil || !ok {
		return "TAKEN", err
	}
	if u.Status == nil || *u.Status != user.StatusNormal && *u.Status != user.StatusPending {
		return "DISABLED", nil
	}
	return "EXISTING", nil
}

// sameLoginOwner 核实本人登记、企业成员和当前绑定，不用姓名比对。
func (e *entrySession) sameLoginOwner(key string, id uint32) (bool, error) {
	if key == "" {
		return false, nil
	}
	row, err := e.Tx.HcmPerRegistration.Query().Where(reg.TenantID(int64(e.Actor.TenantID)), reg.IssueBookID(e.Actor.BookID),
		reg.IssuerMember(int64(e.Actor.MembershipID)), reg.RegKey(key), reg.State("VERIFIED"), reg.AliasIDIsNil()).Only(e.ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// 已核登记的原始门店必须和本次获权门店一致。
	if row.CompanyKey == nil {
		return false, nil
	}
	scope := NewEntryRegistrationDigests(EntryRegistrationDigestInput{Tenant: e.Actor.TenantID, Book: e.Actor.BookID, Company: *row.CompanyKey, Store: e.store, Key: key})
	if scope.Scope != row.ScopeDigest {
		return false, nil
	}
	return e.boundLogin(id, row.SubjectKey)
}

// boundLogin 同一企业成员必须仍与登记主体绑定。
func (e *entrySession) boundLogin(id uint32, subject string) (bool, error) {
	member, err := e.Tx.Membership.Query().Where(membership.TenantID(e.Actor.TenantID), membership.UserID(id), membership.DeletedAtIsNil()).Exist(e.ctx)
	if err != nil || !member {
		return false, err
	}
	return e.Tx.HcmPersonBinding.Query().Where(binding.UserID(int64(id)), binding.PersonKey(subject), binding.BoundAtLTE(e.Now), binding.EndedAtIsNil()).Exist(e.ctx)
}
