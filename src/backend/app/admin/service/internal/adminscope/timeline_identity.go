// 管理时段身份证据：按成员集合批量读取账号、凭据、失效版本和成员角色关系。
package adminscope

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

// memberIDs 返回已加载成员的标识，供固定次数的批量查询使用。
func (t *timeline) memberIDs() []uint32 {
	ids := make([]uint32, 0, len(t.members))
	// 逐项收集成员标识。
	for id := range t.members {
		ids = append(ids, uint32(id))
	}
	return ids
}

// userIDs 返回成员所属的平台账号标识。
func (t *timeline) userIDs() []uint32 {
	ids := make([]uint32, 0, len(t.members))
	// 只收集已加载成员明确指向的账号。
	for _, m := range t.members {
		if m.UserID != nil {
			ids = append(ids, *m.UserID)
		}
	}
	return ids
}

// loadMemberRoles 批量读取本企业成员与受保护预设之间启用、未删除的关系。
func (t *timeline) loadMemberRoles(ctx context.Context) (bool, error) {
	q := t.db.MembershipRole.Query().Where(membershiprole.TenantIDEQ(t.tenantID), membershiprole.RoleIDEQ(t.role),
		membershiprole.MembershipIDIn(t.memberIDs()...), membershiprole.StatusEQ(membershiprole.StatusActive),
		membershiprole.DeletedAtIsNil())
	items, err := q.All(ctx)
	// 关系读取失败不得返回部分结果。
	if err != nil {
		return true, err
	}
	t.memberRoles = make(map[int64]*ent.MembershipRole, len(items))
	// 按成员索引唯一关系，异常重复时标记为不可用。
	for _, row := range items {
		t.addMemberRole(row)
	}
	return len(t.memberRoles) == 0, nil
}

// addMemberRole 将一条成员角色关系按成员标识放入索引。
func (t *timeline) addMemberRole(row *ent.MembershipRole) {
	// 关系必须明确指向成员。
	if row.MembershipID == nil {
		return
	}
	id := int64(*row.MembershipID)
	// 重复关系构成身份歧义，不能选取首条。
	if _, exists := t.memberRoles[id]; exists {
		t.memberRoles[id] = nil
		return
	}
	t.memberRoles[id] = row
}

// loadUsers 批量读取同企业、正常、未删除且核验时刻未锁定的账号。
func (t *timeline) loadUsers(ctx context.Context) (bool, error) {
	q := t.db.User.Query().Where(user.IDIn(t.userIDs()...), user.TenantIDEQ(t.tenantID),
		user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil(), user.UsernameNotNil())
	var err error
	// 锁定账号在核验时刻不具备当前或预约管理资格。
	if t.users, err = collect(ctx, q, userKey, t.unlocked); err != nil || len(t.users) == 0 {
		return true, err
	}
	return false, nil
}

// userKey 返回账号标识的索引键。
func userKey(u *ent.User) int64 { return int64(u.ID) }

// unlocked 账号须有非空登录名，且核验时刻不处于锁定期。
func (t *timeline) unlocked(u *ent.User) bool {
	return u.Username != nil && *u.Username != "" && (u.LockedUntil == nil || !t.at.Before(*u.LockedUntil))
}

// loadCredentials 批量读取各账号同企业、启用、未删除的用户名口令凭据。
func (t *timeline) loadCredentials(ctx context.Context) (bool, error) {
	q := t.db.UserCredential.Query().Where(usercredential.TenantIDEQ(t.tenantID), usercredential.UserIDIn(t.userIDs()...),
		usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername),
		usercredential.CredentialTypeEQ(usercredential.CredentialTypePasswordHash),
		usercredential.StatusEQ(usercredential.StatusEnabled), usercredential.DeletedAtIsNil())
	items, err := q.All(ctx)
	// 凭据读取失败不得退回其他认证方式。
	if err != nil {
		return true, err
	}
	t.credentials = make(map[int64][]*ent.UserCredential, len(t.users))
	// 只保留与账号当前登录名一致的非空主认证凭据。
	for _, row := range items {
		t.addCredential(row)
	}
	return len(t.credentials) == 0, nil
}

// addCredential 把与账号登录名匹配的有效口令凭据按账号归档。
func (t *timeline) addCredential(row *ent.UserCredential) {
	// 凭据必须明确指向已核账号。
	if row.UserID == nil {
		return
	}
	u := t.users[int64(*row.UserID)]
	// 登录名、口令内容和账号必须对应，其他凭据不参与管理资格。
	if u == nil || !primaryCredential(row, u) {
		return
	}
	id := int64(u.ID)
	t.credentials[id] = append(t.credentials[id], row)
}

// primaryCredential 凭据须是与当前登录名匹配的非空主认证口令。
func primaryCredential(row *ent.UserCredential, u *ent.User) bool {
	return row.IsPrimary != nil && *row.IsPrimary && row.Identifier != nil && *row.Identifier == *u.Username &&
		row.Credential != nil && *row.Credential != ""
}

// loadEpochs 批量读取账号失效版本，缺失或版本异常时不提供管理资格。
func (t *timeline) loadEpochs(ctx context.Context) (bool, error) {
	ids := make([]int64, 0, len(t.users))
	// 逐项收集已通过账号状态核验的标识。
	for id := range t.users {
		ids = append(ids, id)
	}
	q := t.db.HcmAccountEpoch.Query().Where(hcmaccountepoch.IDIn(ids...))
	var err error
	// 初始有效版本从首版开始。
	if t.epochs, err = collect(ctx, q, epochID, validEpoch); err != nil || len(t.epochs) == 0 {
		return true, err
	}
	return false, nil
}

// epochID 返回账号失效版本行的标识。
func epochID(row *ent.HcmAccountEpoch) int64 { return row.ID }

// validEpoch 只接受从首版开始的账号失效版本。
func validEpoch(row *ent.HcmAccountEpoch) bool { return row.Version >= 1 }

// identified 核验成员具备唯一成员角色、正常账号、唯一匹配主凭据及有效版本。
func (t *timeline) identified(m *ent.Membership) bool {
	uid := int64(*m.UserID)
	// 只看管理分配时，有成员角色关系即可。
	if t.duty {
		return t.memberRoles[int64(m.ID)] != nil
	}
	// 所有身份证据必须同时存在，匹配凭据不唯一时同样拒绝。
	return t.memberRoles[int64(m.ID)] != nil && t.users[uid] != nil && t.epochs[uid] != nil && len(t.credentials[uid]) == 1
}

// identityWindow 把成员及成员角色关系的起止时刻并入实际覆盖交集。
func (t *timeline) identityWindow(p period, m *ent.Membership) period {
	// 成员自身的有效期参与求交。
	p.fromOptional(m.StartAt)
	p.untilOptional(m.EndAt)
	r := t.memberRoles[int64(m.ID)]
	// 成员角色关系的有效期也参与求交。
	p.fromOptional(r.StartAt)
	p.untilOptional(r.EndAt)
	return p
}

// fromOptional 把可选起点并入区间。
func (p *period) fromOptional(moment *time.Time) {
	// 空起点表示不额外限制。
	if moment != nil {
		p.from(*moment)
	}
}

// untilOptional 把可选终点并入区间。
func (p *period) untilOptional(moment *time.Time) {
	// 空终点表示不额外限制。
	if moment != nil {
		p.until(*moment)
	}
}
