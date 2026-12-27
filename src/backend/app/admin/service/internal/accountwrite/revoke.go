// 账号身份变化时同步清退当前与预约授权，保留原有效期、角色定义和历史任务。
package accountwrite

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	entViewer "go-wind-admin/pkg/entgo/viewer"
)

// revokeAccess 一次读取待终止分配，再按集合同步清退所有关联授权。
func revokeAccess(ctx context.Context, tx *ent.Tx, in Input) error {
	ids, err := tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(in.TenantID)),
		hcmassignment.MembershipID(int64(in.MembershipID)), hcmassignment.ValidUntilGT(in.At),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(in.At))).
		IDs(entViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return err
	}
	if err = revokeScopes(ctx, tx, in, ids); err != nil {
		return err
	}
	if err = revokeAssignments(ctx, tx, in, ids); err != nil {
		return err
	}
	// 分配、直授与双方委托均沿用同一身份变更时刻。
	if err = revokeMemberRoles(ctx, tx, in); err != nil {
		return err
	}
	if err = revokeDirect(ctx, tx, in); err != nil {
		return err
	}
	return revokeDelegations(ctx, tx, in)
}

// revokeScopes 终止目标分配对应的当前和预约成员范围。
func revokeScopes(ctx context.Context, tx *ent.Tx, in Input, ids []int64) error {
	// 没有待终止分配时跳过更新。
	if len(ids) == 0 {
		return nil
	}
	return tx.HcmMemberScope.Update().Where(hcmmemberscope.AssignmentIDIn(ids...), hcmmemberscope.ValidUntilGT(in.At),
		hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(in.At))).
		SetRevokedAt(in.At).AddVersion(1).Exec(ctx)
}

// revokeAssignments 终止当前、预约及没有人员绑定的目标成员分配。
func revokeAssignments(ctx context.Context, tx *ent.Tx, in Input, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	// 只缩短有效解释，不改写原预约起止时刻。
	err := tx.HcmAssignment.Update().Where(hcmassignment.IDIn(ids...), hcmassignment.ValidUntilGT(in.At),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(in.At))).
		SetRevokedAt(in.At).AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	return (grantbasis.Ending{Tenant: int64(in.TenantID), Kind: grantbasis.Assignment, Rows: ids, At: in.At}).Close(ctx, tx)
}

// revokeMemberRoles 停用成员的平台角色投影并保留关系行供追溯。
func revokeMemberRoles(ctx context.Context, tx *ent.Tx, in Input) error {
	// 已结束的投影不延后其结束时刻。
	return tx.MembershipRole.Update().Where(membershiprole.TenantID(in.TenantID), membershiprole.MembershipID(in.MembershipID),
		membershiprole.Or(membershiprole.EndAtIsNil(), membershiprole.EndAtGT(in.At))).
		SetStatus(membershiprole.StatusDisabled).SetEndAt(in.At).Exec(ctx)
}

// revokeDelegations 同步终止目标成员作为委托人或受托人的有效及预约委托。
func revokeDelegations(ctx context.Context, tx *ent.Tx, in Input) error {
	member := int64(in.MembershipID)
	bothSides := hcmdelegation.Or(hcmdelegation.PrincipalMemberID(member), hcmdelegation.DelegateMemberID(member))
	stillOpen := hcmdelegation.Or(hcmdelegation.RevokedAtIsNil(), hcmdelegation.RevokedAtGT(in.At))
	// 委托双方共用一个批量更新，已到期历史保持不变。
	ids, err := tx.HcmDelegation.Query().Where(hcmdelegation.TenantID(int64(in.TenantID)), bothSides,
		hcmdelegation.ValidUntilGT(in.At), stillOpen).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	if err = tx.HcmDelegation.Update().Where(hcmdelegation.IDIn(ids...), stillOpen).SetRevokedAt(in.At).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	return (grantbasis.Ending{Tenant: int64(in.TenantID), Kind: grantbasis.Delegation, Rows: ids, At: in.At}).Close(ctx, tx)
}

// revokeDirect 同一身份的所有账套和预约权限一起终止，账号重新启用不能复活旧直授。
func revokeDirect(ctx context.Context, tx *ent.Tx, in Input) error {
	ctx = entViewer.NewSystemViewerContext(ctx)
	ids, err := tx.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(int64(in.TenantID)), hcmdirectgrant.UserID(int64(in.UserID)),
		hcmdirectgrant.MembershipID(int64(in.MembershipID)), hcmdirectgrant.ValidUntilGT(in.At),
		hcmdirectgrant.Or(hcmdirectgrant.RevokedAtIsNil(), hcmdirectgrant.RevokedAtGT(in.At))).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	// 仅本人原件及其来源一并撤销。
	err = tx.HcmDirectGrant.Update().Where(hcmdirectgrant.IDIn(ids...)).
		SetRevokedAt(in.At).SetRevokeReason("账号身份变更自动终止 " + in.Action).AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	return (grantbasis.Ending{Tenant: int64(in.TenantID), Kind: grantbasis.Direct, Rows: ids, At: in.At}).Close(ctx, tx)
}
