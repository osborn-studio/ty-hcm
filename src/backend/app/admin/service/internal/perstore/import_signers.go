// 名单审核在企业锁内同时核对原经办和当前核对人，不接受同名或换绑后的账号。
package perstore

import (
	"context"
	"math"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/roles"
)

// identities 同一次原组提交必须对应同一经办成员和来源，不允许各账套混挂。
func (x OpeningSubmission) identities(ctx context.Context, tx *ent.Tx, a roles.Actor, rows []MirrorReview) error {
	original := rows[0].Maker
	if original.Member < 1 || original.Member > math.MaxUint32 || original.Binding == x.Binding {
		return roles.ErrForbidden
	}
	for _, r := range rows {
		if r.Maker.Member != original.Member || r.Maker.Binding != original.Binding {
			return roles.ErrForbidden
		}
	}
	return x.members(ctx, tx, a, rows[0])
}

// members 对照当前有效成员读取双方真实账号，未绑定的邀请不能办理。
func (x OpeningSubmission) members(ctx context.Context, tx *ent.Tx, a roles.Actor, row MirrorReview) error {
	original := row.Maker
	members, err := tx.Membership.Query().Where(m.TenantID(a.TenantID), m.IDIn(a.MembershipID, uint32(original.Member)), m.StatusEQ(m.StatusActive), m.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	// 成员必须原样对应各自的登录账号，邀请记录可能没有账号。
	users := map[int64]int64{}
	for _, v := range members {
		if v.UserID != nil {
			users[int64(v.ID)] = int64(*v.UserID)
		}
	}
	if len(users) != 2 || users[int64(a.MembershipID)] != int64(a.UserID) || users[original.Member] == int64(a.UserID) {
		return roles.ErrForbidden
	}
	return x.signers(ctx, tx, row, users)
}

// signers 复用第 2 批的同企业归并链，在原始绑定与当前根上分别回避。
func (x OpeningSubmission) signers(ctx context.Context, tx *ent.Tx, row MirrorReview, users map[int64]int64) error {
	now, err := roles.CurrentTime(ctx, tx, uint32(row.Revision.Tenant))
	if err != nil {
		return err
	}
	people, err := tx.HcmPersonBinding.Query().Where(b.IDIn(x.Binding, row.Maker.Binding), b.BoundAtLTE(now), b.EndedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	// 旧绑定结束或转给别的账号时，即使姓名相同也不能再办。
	if !x.activePair(row, users, people) {
		return roles.ErrForbidden
	}
	return x.samePeople(ctx, tx, people)
}

// activePair 同时验证实际账号和绑定号，不能用对方的绑定。
func (x OpeningSubmission) activePair(row MirrorReview, users map[int64]int64, people []*ent.HcmPersonBinding) bool {
	if len(people) != 2 {
		return false
	}
	for _, p := range people {
		member := row.Maker.Member
		if p.ID == x.Binding {
			member = row.Checker.Member
		}
		if users[member] != p.UserID {
			return false
		}
	}
	return true
}

// samePeople 归根后仍须对应核权时的两位独立自然人。
func (x OpeningSubmission) samePeople(ctx context.Context, tx *ent.Tx, people []*ent.HcmPersonBinding) error {
	desk := policyDesk{ctx: ctx, tx: tx, PolicySession: PolicySession{Tenant: x.Attempt.Ref.Tenant, Binding: x.Binding}}
	if err := desk.distinctPeople(people); err != nil {
		return err
	}
	if desk.actor != x.Group.Review.Checker.Root || desk.maker != x.Group.Review.Maker.Root {
		return roles.ErrForbidden
	}
	return nil
}
