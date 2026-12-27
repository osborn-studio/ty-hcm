// 初始管理员只能把原有的唯一管理分配挂入刚核验的人员关联。
package accountwrite

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// FirstLink 保存服务端读取的原始分配和范围版本，外部不能直接指定保留目标。
type FirstLink struct {
	assignment   int64     // 未关联的原管理分配
	version      int64     // 分配修订
	book         int64     // 账套
	role         int64     // 已核准的管理预设
	scope        int64     // 该分配唯一的管理范围
	scopeVersion int64     // 成员范围修订
	from         time.Time // 分配原始起点
	until        time.Time // 分配原始终点
	revoked      time.Time // 预约撤销时刻
}

// InitialAdmin 在上层已确认本人管理资格后核对无历史绑定、无其他当前或预约分配。
func InitialAdmin(ctx context.Context, tx *ent.Tx, in Input, book int64) (FirstLink, error) {
	history, err := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(in.UserID))).Exist(ctx)
	// 结束的历史同样排除首次本人关联。
	if err != nil || history {
		return FirstLink{}, err
	}
	rows, err := tx.HcmAssignment.Query().Where(hcmassignment.MembershipID(int64(in.MembershipID)),
		hcmassignment.ValidUntilGT(in.At), hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(in.At))).Limit(2).All(ctx)
	// 只允许单一分配，不能先按角色或账套过滤掉额外分配。
	if err != nil || len(rows) != 1 {
		return FirstLink{}, err
	}
	a := rows[0]
	// 原管理分配由初始化账号本人建立，且尚未固定到任何关联。
	if a.TenantID != int64(in.TenantID) || a.BookID != book || a.AssignedBy != int64(in.UserID) || a.BindingID != nil || a.ValidFrom.After(in.At) {
		return FirstLink{}, nil
	}
	return originalScope(ctx, tx, a, in.At)
}

// originalScope 唯一分配已由管理时间线证实有效，另有角色投影或额外范围时不允许继承。
func originalScope(ctx context.Context, tx *ent.Tx, a *ent.HcmAssignment, at time.Time) (FirstLink, error) {
	other, err := tx.MembershipRole.Query().Where(membershiprole.MembershipID(uint32(a.MembershipID)), membershiprole.RoleIDNEQ(uint32(a.RoleID)),
		membershiprole.DeletedAtIsNil(), membershiprole.Or(membershiprole.EndAtIsNil(), membershiprole.EndAtGT(at))).Exist(ctx)
	// 禁止借首次关联保留其他尚未结束的平台角色。
	if err != nil || other {
		return FirstLink{}, err
	}
	scopes, err := tx.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(a.ID)).Limit(2).All(ctx)
	// 初始授权只有本账套的单一管理范围。
	if err != nil || len(scopes) != 1 {
		return FirstLink{}, err
	}
	link := FirstLink{assignment: a.ID, version: a.Version, role: a.RoleID, book: a.BookID, from: a.ValidFrom, until: a.ValidUntil,
		scope: scopes[0].ID, scopeVersion: scopes[0].Version}
	// 已预约的撤销时刻参与确认比对，不允许延长。
	if a.RevokedAt != nil {
		link.revoked = *a.RevokedAt
	}
	return link, nil
}

// attach 仅更新原分配的关联与版本，不增设角色、不改期限和范围。
func (l FirstLink) attach(ctx context.Context, tx *ent.Tx, in Input, binding int64) error {
	a, err := tx.HcmAssignment.UpdateOneID(l.assignment).Where(hcmassignment.Version(l.version), hcmassignment.BindingIDIsNil(),
		hcmassignment.TenantID(int64(in.TenantID)), hcmassignment.BookID(l.book), hcmassignment.RoleID(l.role),
		hcmassignment.MembershipID(int64(in.MembershipID)), hcmassignment.AssignedBy(int64(in.UserID)),
		hcmassignment.ValidFrom(l.from), hcmassignment.ValidUntil(l.until)).SetBindingID(binding).AddVersion(1).Save(ctx)
	// 条件不再匹配时，外层必须连同本次新增绑定一起回滚。
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	return grantbasis.Management(ctx, tx, a, in.At)
}
