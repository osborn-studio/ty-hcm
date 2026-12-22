// 通过本企业启用账号和有效成员定位受控人员，所有查询按对象集合批量完成。
package orgscope

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// boundPeople 当前未解除且实际已经生效的人员绑定才可使用。
func (q Query) boundPeople(ctx context.Context, db *ent.Client, keys []string) (map[string]period, error) {
	rows, err := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKeyIn(keys...),
		hcmpersonbinding.BoundAtLTE(q.At), hcmpersonbinding.EndedAtIsNil()).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	bindings := map[uint32]*ent.HcmPersonBinding{}
	// 同名的其他企业账号也须经本企业账号及成员核对。
	for _, r := range rows {
		if id := uint32(r.UserID); id > 0 && int64(id) == r.UserID {
			bindings[id] = r
		}
	}
	members, err := q.currentMembers(ctx, db, slices.Collect(maps.Keys(bindings)))
	if err != nil {
		return nil, err
	}
	return personPeriods(bindings, members), nil
}

// currentMembers 排除停用、删除、锁定、已到期或尚未生效的身份。
func (q Query) currentMembers(ctx context.Context, db *ent.Client, ids []uint32) ([]*ent.Membership, error) {
	users, err := db.User.Query().Where(user.TenantID(q.TenantID), user.IDIn(ids...), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil(),
		user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(q.At))).IDs(ctx)
	if err != nil || len(users) == 0 {
		return nil, err
	}
	// 仅核对本企业、当前有效的成员关系。
	return db.Membership.Query().Where(membership.TenantID(q.TenantID), membership.UserIDIn(users...),
		membership.DeletedAtIsNil(), membership.StatusEQ(membership.StatusActive),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(q.At)), membership.Or(membership.EndAtIsNil(), membership.EndAtGT(q.At))).All(ctx)
}

// personPeriods 同一账号的多个当前成员身份有歧义，不任取一条替代。
func personPeriods(bindings map[uint32]*ent.HcmPersonBinding, rows []*ent.Membership) map[string]period {
	unique := map[uint32]*ent.Membership{}
	for _, m := range rows {
		if m.UserID == nil {
			continue
		}
		uid := *m.UserID
		if _, seen := unique[uid]; seen {
			unique[uid] = nil
		} else {
			unique[uid] = m
		}
	}
	out := map[string]period{}
	// 同一人员可有多个账号，只取能够有效核实的共同期间。
	for uid, m := range unique {
		binding := bindings[uid]
		if m != nil && binding != nil {
			out[binding.PersonKey] = combinePerson(out[binding.PersonKey], binding, m)
		}
	}
	return out
}

// combinePerson 以最近绑定和最早成员失效时刻确定保守的可用范围。
func combinePerson(p period, b *ent.HcmPersonBinding, m *ent.Membership) period {
	if b.BoundAt.After(p.changed) {
		p.changed = b.BoundAt
	}
	if m.StartAt != nil && m.StartAt.After(p.changed) {
		p.changed = *m.StartAt
	}
	if m.EndAt != nil {
		p.next = earlier(p.next, *m.EndAt)
	}
	return p
}
