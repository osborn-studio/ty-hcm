package scopeproof

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"time"
)

// users 只读取候选所需的编号和姓名，不读取账户凭据。
func (x *teamReader) users() error {
	k := x.k
	rows, err := x.db.User.Query().Where(user.TenantID(k.TenantID), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil(),
		user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(k.At))).Select(user.FieldID, user.FieldRealname).All(x.ctx)
	if err != nil {
		return err
	}
	x.accounts = map[uint32]*ent.User{}
	ids := make([]int64, 0, len(rows))
	for _, u := range rows {
		x.accounts[u.ID] = u
		ids = append(ids, int64(u.ID))
	}
	return x.links(ids)
}

// links 绑定缺失或有歧义一律不使用，不能跨账号沿用。
func (x *teamReader) links(ids []int64) error {
	epochs, err := x.db.HcmAccountEpoch.Query().Where(hcmaccountepoch.IDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	x.epochs = map[uint32]int64{}
	for _, v := range epochs {
		x.epochs[uint32(v.ID)] = v.Version
	}
	rows, err := x.db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserIDIn(ids...), hcmpersonbinding.BoundAtLTE(x.k.At), hcmpersonbinding.EndedAtIsNil()).All(x.ctx)
	if err != nil {
		return err
	}
	return x.indexPeople(rows)
}

// staff 对同一账号在企业内具有多条有效成员记录时，所有关联均不纳入。
func (x *teamReader) staff() error {
	k := x.k
	rows, err := x.db.Membership.Query().Where(membership.TenantID(k.TenantID), membership.StatusEQ(membership.StatusActive), membership.UserIDGT(0),
		membership.DeletedAtIsNil(), membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(k.At)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(k.At))).All(x.ctx)
	if err != nil {
		return err
	}
	counts := map[uint32]int{}
	for _, m := range rows {
		counts[*m.UserID]++
	}
	x.out.Members = map[uint32]*Colleague{}
	x.readers = map[int64]*reader{}
	for _, m := range rows {
		if counts[*m.UserID] == 1 {
			x.member(m)
		}
	}
	return nil
}

// member 建立彼此独立的身份快照，只共用已核验的账套及组织事实。
func (x *teamReader) member(m *ent.Membership) {
	id := *m.UserID
	u, b := x.accounts[id], x.bindings[id]
	if u == nil || b == nil || x.epochs[id] < 1 || b.PersonKey == "" {
		return
	}
	v := &Colleague{UserID: id, MembershipID: m.ID, BindingID: b.ID, Person: b.PersonKey}
	if u.Realname != nil {
		v.Name = *u.Realname
	}
	k := Key{TenantID: x.k.TenantID, BookID: x.k.BookID, UserID: id, MembershipID: m.ID, Epoch: x.epochs[id], At: x.k.At}
	x.readers[int64(m.ID)] = &reader{ctx: x.ctx, db: x.db, k: k, binding: b.ID, book: x.book, zone: x.bookZone(), organizations: x.organizations,
		end: earliest(time.Time{}, x.expiry, m.EndAt), roleNames: map[int64]string{}, roleEnds: map[int64]*time.Time{}, assignments: map[int64]*ent.HcmAssignment{}}
	x.out.Members[m.ID] = v
}

// indexPeople 对同账号存在多重绑定的资料拒绝确定身份。
func (x *teamReader) indexPeople(rows []*ent.HcmPersonBinding) error {

	x.bindings = map[uint32]*ent.HcmPersonBinding{}
	for _, r := range rows {
		id := uint32(r.UserID)
		if _, ok := x.bindings[id]; ok {
			x.bindings[id] = nil
		} else {
			x.bindings[id] = r
		}
	}
	return nil

}
