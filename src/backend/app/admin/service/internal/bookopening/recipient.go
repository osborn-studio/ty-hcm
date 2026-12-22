// 首管资格必须始终与批准时的身份、成员、企业一致。
package bookopening

import (
	"context"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"time"
)

// verifiedRecipients 在同一企业内批量排除已过期的任命。
func verifiedRecipients(ctx context.Context, db *ent.Client, rows []approval) ([]approval, error) {
	ids := make([]int64, 0, len(rows))

	for _, r := range rows {
		ids = append(ids, int64(r.AdminID))

	}
	epochs, err := db.HcmAccountEpoch.Query().Where(hcmaccountepoch.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	return matchingRecipients(ctx, db, rows, epochs)
}

// matchingRecipients 成员及账号版本均为核准时的值才保留开账申请。
func matchingRecipients(ctx context.Context, db *ent.Client, rows []approval, epochs []*ent.HcmAccountEpoch) ([]approval, error) {
	versions := map[uint32]int64{}
	for _, v := range epochs {
		versions[uint32(v.ID)] = v.Version
	}
	users := make([]uint32, 0, len(rows))
	for _, r := range rows {
		users = append(users, r.AdminID)
	}
	members, err := currentMembers(ctx, db, rows[0].TenantID, users)
	if err != nil {
		return nil, err
	}
	var result []approval
	for _, r := range rows {
		if members[r.AdminID] == r.AdminMemberID && versions[r.AdminID] == r.AdminEpoch {
			result = append(result, r)
		}
	}
	return result, nil
}

// currentMembers 成员有歧义时排除该账号，不退回任意一个成员。
func currentMembers(ctx context.Context, db *ent.Client, tenant uint32, ids []uint32) (map[uint32]uint32, error) {
	now := time.Now()
	rows, err := db.Membership.Query().Where(membership.TenantID(tenant), membership.UserIDIn(ids...), membership.StatusEQ(membership.StatusActive),
		membership.DeletedAtIsNil(), membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(now)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(now))).All(ctx)
	byUser := map[uint32]uint32{}
	for _, m := range rows {
		if m.UserID == nil {
			continue
		}
		if _, exists := byUser[*m.UserID]; exists {
			byUser[*m.UserID] = 0
		} else {
			byUser[*m.UserID] = m.ID
		}
	}
	return byUser, err
}

// extend 写入完成后用真实管理查询核对可用性，首管无法管理就整单回滚。
func (req *application) extend(ctx context.Context, tx *ent.Tx, in adminseed.Input, by adminseed.Opener) (int64, error) {
	id, err := adminseed.Extend(ctx, tx, in, by)
	if err != nil {
		return 0, err
	}
	subject := adminscope.Subject{TenantID: in.TenantID, UserID: in.UserID, MembershipID: in.MembershipID, RoleID: in.RoleID}
	books, err := adminscope.Active(ctx, tx.Client(), subject, time.Now())
	if err != nil {
		return 0, err
	}
	for _, b := range books {
		if b.ID == id {
			return id, nil
		}
	}
	return 0, ErrForbidden
}
